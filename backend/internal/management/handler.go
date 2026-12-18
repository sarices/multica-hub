// Package management implements the M3 write-operation proxy (delete
// workspace, remove member, change role, trigger autopilot) and its
// append-only audit log.
package management

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/sarices/multica-hub/backend/internal/httpx"
	"github.com/sarices/multica-hub/backend/internal/id"
	"github.com/sarices/multica-hub/backend/internal/instance"
	"github.com/sarices/multica-hub/backend/internal/multica"
)

const (
	defaultRequestTimeout = 15 * time.Second
	defaultAuditLimit     = 50
	maxAuditLimit         = 500
	maxAuditSummaryRunes  = 512
	maxUserAgentRunes     = 256
	maxIdempotencyKeyLen  = 255
	maxPathIDLen          = 200
)

var validMemberRoles = map[string]struct{}{
	"owner":  {},
	"admin":  {},
	"member": {},
}

var validActions = map[string]struct{}{
	ActionDeleteWorkspace:  {},
	ActionRemoveMember:     {},
	ActionChangeRole:       {},
	ActionTriggerAutopilot: {},
	ActionDeleteAccount:    {},
	ActionLoginFailed:      {},
	ActionLoginLocked:      {},
}

var validOutcomes = map[string]struct{}{
	string(OutcomePending): {},
	string(OutcomeSuccess): {},
	string(OutcomeFailed):  {},
	string(OutcomeUnknown): {},
}

// InstanceProvider is the subset of the instance registry the proxy needs.
type InstanceProvider interface {
	Get(ctx context.Context, instanceID string) (*instance.View, error)
	Credentials(ctx context.Context, instanceID string) (instance.Credentials, error)
}

// UpstreamClient is the mutating Multica client surface used by the proxy.
// *multica.Client implements it.
type UpstreamClient interface {
	DeleteWorkspace(ctx context.Context, workspaceID string) error
	UpdateMemberRole(ctx context.Context, workspaceID, memberID, role string) (*multica.Member, error)
	DeleteMember(ctx context.Context, workspaceID, memberID string) error
	TriggerAutopilot(ctx context.Context, workspaceID, autopilotID, idempotencyKey string) (*multica.AutopilotRun, error)
}

// Options tunes the management handler.
type Options struct {
	Logger         *log.Logger
	Now            func() time.Time
	RequestTimeout time.Duration
	// DemoMode rejects every management write with 403. Demo mode bypasses
	// login, so destructive routes must never be reachable through it.
	DemoMode bool
	// ClientFactory constructs an upstream client; tests inject a fake.
	ClientFactory func(cfg multica.Config) (UpstreamClient, error)
	// Refresh is called after a successful write to trigger an immediate
	// snapshot refresh for the instance. It must not block the response.
	Refresh func()
	// Retention exposes the latest audit retention cleanup result via
	// GET /api/audit-logs/retention. Nil means the endpoint is unavailable.
	Retention AuditRetentionProvider
}

// Handler serves the management write proxy and audit query endpoints.
type Handler struct {
	instances      InstanceProvider
	audit          AuditStore
	logger         *log.Logger
	now            func() time.Time
	requestTimeout time.Duration
	demoMode       bool
	clientFactory  func(cfg multica.Config) (UpstreamClient, error)
	refresh        func()
	retention      AuditRetentionProvider
}

// NewHandler creates a management Handler. A nil logger falls back to
// log.Default; a zero RequestTimeout selects 15s.
func NewHandler(instances InstanceProvider, audit AuditStore, opts Options) *Handler {
	if opts.Logger == nil {
		opts.Logger = log.Default()
	}
	if opts.Now == nil {
		opts.Now = func() time.Time { return time.Now().UTC() }
	}
	if opts.RequestTimeout <= 0 {
		opts.RequestTimeout = defaultRequestTimeout
	}
	if opts.ClientFactory == nil {
		opts.ClientFactory = func(cfg multica.Config) (UpstreamClient, error) {
			return multica.NewClient(cfg)
		}
	}
	return &Handler{
		instances:      instances,
		audit:          audit,
		logger:         opts.Logger,
		now:            opts.Now,
		requestTimeout: opts.RequestTimeout,
		demoMode:       opts.DemoMode,
		clientFactory:  opts.ClientFactory,
		refresh:        opts.Refresh,
		retention:      opts.Retention,
	}
}

// Register wires the management routes and the audit query endpoint.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("DELETE /api/instances/{instanceId}/workspaces/{workspaceId}", h.handleDeleteWorkspace)
	mux.HandleFunc("DELETE /api/instances/{instanceId}/workspaces/{workspaceId}/members/{memberId}", h.handleRemoveMember)
	mux.HandleFunc("PATCH /api/instances/{instanceId}/workspaces/{workspaceId}/members/{memberId}", h.handleChangeRole)
	mux.HandleFunc("POST /api/instances/{instanceId}/workspaces/{workspaceId}/autopilots/{autopilotId}/trigger", h.handleTriggerAutopilot)
	mux.HandleFunc("GET /api/audit-logs", h.handleListAudit)
	mux.HandleFunc("GET /api/audit-logs/retention", h.handleAuditRetention)
}

func (h *Handler) handleDeleteWorkspace(w http.ResponseWriter, r *http.Request) {
	requestID, ok := h.startWrite(w)
	if !ok {
		return
	}
	instanceID := r.PathValue("instanceId")
	workspaceID := r.PathValue("workspaceId")
	entry := h.baseEntry(r, requestID, ActionDeleteWorkspace, instanceID, workspaceID, "workspace", workspaceID)
	if h.rejectDemoMode(w) {
		return
	}
	if !validPathID(workspaceID) {
		h.failEarly(r, w, entry, http.StatusUnprocessableEntity, "validation_failed", "workspace id is invalid", map[string]string{"workspace_id": "must be a non-empty path id"})
		return
	}
	var req confirmationRequest
	if status, code, message := httpx.DecodeJSON(w, r, &req); status != 0 {
		h.failEarly(r, w, entry, status, code, message, nil)
		return
	}
	if fields := h.confirmFields(req.Confirm, ActionDeleteWorkspace, workspaceID, "", ""); len(fields) > 0 {
		h.failEarly(r, w, entry, http.StatusUnprocessableEntity, "confirmation_failed", "confirmation is required and must match the target", fields)
		return
	}
	client, secrets, ok := h.resolveInstance(r, w, &entry)
	if !ok {
		return
	}
	h.runUpstream(r, w, entry, secrets,
		func(ctx context.Context) error { return client.DeleteWorkspace(ctx, workspaceID) },
		http.StatusNoContent, http.StatusNoContent,
		func(w http.ResponseWriter) { w.WriteHeader(http.StatusNoContent) },
	)
}

func (h *Handler) handleRemoveMember(w http.ResponseWriter, r *http.Request) {
	requestID, ok := h.startWrite(w)
	if !ok {
		return
	}
	instanceID := r.PathValue("instanceId")
	workspaceID := r.PathValue("workspaceId")
	memberID := r.PathValue("memberId")
	entry := h.baseEntry(r, requestID, ActionRemoveMember, instanceID, workspaceID, "member", memberID)
	if h.rejectDemoMode(w) {
		return
	}
	fields := map[string]string{}
	if !validPathID(workspaceID) {
		fields["workspace_id"] = "must be a non-empty path id"
	}
	if !validPathID(memberID) {
		fields["member_id"] = "must be a non-empty member row id"
	}
	if len(fields) > 0 {
		h.failEarly(r, w, entry, http.StatusUnprocessableEntity, "validation_failed", "request validation failed", fields)
		return
	}
	var req confirmationRequest
	if status, code, message := httpx.DecodeJSON(w, r, &req); status != 0 {
		h.failEarly(r, w, entry, status, code, message, nil)
		return
	}
	if fields := h.confirmFields(req.Confirm, ActionRemoveMember, workspaceID, memberID, ""); len(fields) > 0 {
		h.failEarly(r, w, entry, http.StatusUnprocessableEntity, "confirmation_failed", "confirmation is required and must match the target", fields)
		return
	}
	client, secrets, ok := h.resolveInstance(r, w, &entry)
	if !ok {
		return
	}
	h.runUpstream(r, w, entry, secrets,
		func(ctx context.Context) error { return client.DeleteMember(ctx, workspaceID, memberID) },
		http.StatusNoContent, http.StatusNoContent,
		func(w http.ResponseWriter) { w.WriteHeader(http.StatusNoContent) },
	)
}

func (h *Handler) handleChangeRole(w http.ResponseWriter, r *http.Request) {
	requestID, ok := h.startWrite(w)
	if !ok {
		return
	}
	instanceID := r.PathValue("instanceId")
	workspaceID := r.PathValue("workspaceId")
	memberID := r.PathValue("memberId")
	entry := h.baseEntry(r, requestID, ActionChangeRole, instanceID, workspaceID, "member", memberID)
	if h.rejectDemoMode(w) {
		return
	}
	fields := map[string]string{}
	if !validPathID(workspaceID) {
		fields["workspace_id"] = "must be a non-empty path id"
	}
	if !validPathID(memberID) {
		fields["member_id"] = "must be a non-empty member row id"
	}
	if len(fields) > 0 {
		h.failEarly(r, w, entry, http.StatusUnprocessableEntity, "validation_failed", "request validation failed", fields)
		return
	}
	var req changeRoleRequest
	if status, code, message := httpx.DecodeJSON(w, r, &req); status != 0 {
		h.failEarly(r, w, entry, status, code, message, nil)
		return
	}
	role := strings.TrimSpace(req.Role)
	if _, allowed := validMemberRoles[role]; !allowed {
		h.failEarly(r, w, entry, http.StatusUnprocessableEntity, "validation_failed", "request validation failed", map[string]string{"role": "must be one of owner, admin, member"})
		return
	}
	entry.Role = role
	if fields := h.confirmFields(req.Confirm, ActionChangeRole, workspaceID, memberID, role); len(fields) > 0 {
		h.failEarly(r, w, entry, http.StatusUnprocessableEntity, "confirmation_failed", "confirmation is required and must match the target", fields)
		return
	}
	client, secrets, ok := h.resolveInstance(r, w, &entry)
	if !ok {
		return
	}
	var member *multica.Member
	h.runUpstream(r, w, entry, secrets,
		func(ctx context.Context) error {
			updated, err := client.UpdateMemberRole(ctx, workspaceID, memberID, role)
			if err != nil {
				return err
			}
			member = updated
			return nil
		},
		http.StatusOK, http.StatusOK,
		func(w http.ResponseWriter) {
			httpx.WriteJSON(w, http.StatusOK, changeRoleResponse{RequestID: requestID, Member: member})
		},
	)
}

func (h *Handler) handleTriggerAutopilot(w http.ResponseWriter, r *http.Request) {
	requestID, ok := h.startWrite(w)
	if !ok {
		return
	}
	instanceID := r.PathValue("instanceId")
	workspaceID := r.PathValue("workspaceId")
	autopilotID := r.PathValue("autopilotId")
	entry := h.baseEntry(r, requestID, ActionTriggerAutopilot, instanceID, workspaceID, "autopilot", autopilotID)
	if h.rejectDemoMode(w) {
		return
	}
	fields := map[string]string{}
	if !validPathID(workspaceID) {
		fields["workspace_id"] = "must be a non-empty path id"
	}
	if !validPathID(autopilotID) {
		fields["autopilot_id"] = "must be a non-empty path id"
	}
	if len(fields) > 0 {
		h.failEarly(r, w, entry, http.StatusUnprocessableEntity, "validation_failed", "request validation failed", fields)
		return
	}
	idempotencyKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if len(idempotencyKey) > maxIdempotencyKeyLen {
		h.failEarly(r, w, entry, http.StatusUnprocessableEntity, "validation_failed", "request validation failed", map[string]string{"idempotency_key": "must be at most 255 characters"})
		return
	}
	if idempotencyKey == "" {
		generated, err := id.NewUUID()
		if err != nil {
			h.logger.Printf("management: generate idempotency key: %v", err)
			httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "internal server error", nil)
			return
		}
		idempotencyKey = generated
	}
	entry.IdempotencyKey = idempotencyKey

	client, secrets, ok := h.resolveInstance(r, w, &entry)
	if !ok {
		return
	}
	var run *multica.AutopilotRun
	h.runUpstream(r, w, entry, secrets,
		func(ctx context.Context) error {
			triggered, err := client.TriggerAutopilot(ctx, workspaceID, autopilotID, idempotencyKey)
			if err != nil {
				return err
			}
			run = triggered
			return nil
		},
		http.StatusOK, http.StatusOK,
		func(w http.ResponseWriter) {
			httpx.WriteJSON(w, http.StatusOK, triggerResponse{RequestID: requestID, IdempotencyKey: idempotencyKey, Run: run})
		},
	)
}

func (h *Handler) handleListAudit(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	filter := AuditFilter{
		Action:      strings.TrimSpace(q.Get("action")),
		InstanceID:  strings.TrimSpace(q.Get("instance_id")),
		WorkspaceID: strings.TrimSpace(q.Get("workspace_id")),
		Outcome:     strings.TrimSpace(q.Get("outcome")),
		RequestID:   strings.TrimSpace(q.Get("request_id")),
		Limit:       defaultAuditLimit,
	}
	fields := map[string]string{}
	if filter.Action != "" {
		if _, ok := validActions[filter.Action]; !ok {
			fields["action"] = "must be one of delete_workspace, remove_member, change_role, trigger_autopilot, delete_account, login_failed, login_locked"
		}
	}
	if filter.Outcome != "" {
		if _, ok := validOutcomes[filter.Outcome]; !ok {
			fields["outcome"] = "must be one of pending, success, failed, unknown"
		}
	}
	if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			fields["limit"] = "must be a non-negative integer"
		} else if n > 0 {
			if n > maxAuditLimit {
				n = maxAuditLimit
			}
			filter.Limit = n
		}
	}
	if raw := strings.TrimSpace(q.Get("offset")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			fields["offset"] = "must be a non-negative integer"
		} else {
			filter.Offset = n
		}
	}
	if len(fields) > 0 {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_query", "invalid query parameters", fields)
		return
	}
	entries, total, err := h.audit.List(r.Context(), filter)
	if err != nil {
		h.logger.Printf("management: list audit entries: %v", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "internal server error", nil)
		return
	}
	if entries == nil {
		entries = []AuditEntry{}
	}
	httpx.WriteJSON(w, http.StatusOK, auditListResponse{
		Entries: entries,
		Total:   total,
		Limit:   filter.Limit,
		Offset:  filter.Offset,
	})
}

func (h *Handler) handleAuditRetention(w http.ResponseWriter, r *http.Request) {
	if h.retention == nil {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "audit retention status is not configured", nil)
		return
	}
	status, err := h.retention.Status(r.Context())
	if err != nil {
		h.logger.Printf("management: read audit retention status: %v", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "internal server error", nil)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, auditRetentionResponse{
		RetentionDays:          int64(status.Retention / (24 * time.Hour)),
		RetentionSeconds:       int64(status.Retention / time.Second),
		CleanupIntervalSeconds: int64(status.Interval / time.Second),
		LastRunAt:              formatRetentionResponseTime(status.LastRunAt),
		LastCutoff:             formatRetentionResponseTime(status.LastCutoff),
		LastDeleted:            status.LastDeleted,
		LastDurationMs:         status.LastDurationMs,
		LastError:              status.LastError,
		NextRunAt:              formatRetentionResponseTime(status.NextRunAt),
	})
}

func formatRetentionResponseTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func (h *Handler) startWrite(w http.ResponseWriter) (string, bool) {
	requestID, err := id.NewUUID()
	if err != nil {
		h.logger.Printf("management: generate request id: %v", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "internal server error", nil)
		return "", false
	}
	w.Header().Set("X-Request-ID", requestID)
	return requestID, true
}

func (h *Handler) rejectDemoMode(w http.ResponseWriter) bool {
	if !h.demoMode {
		return false
	}
	httpx.WriteError(w, http.StatusForbidden, "management_disabled_in_demo_mode", "management write operations are disabled in demo mode", nil)
	return true
}

func (h *Handler) baseEntry(r *http.Request, requestID, action, instanceID, workspaceID, targetType, targetID string) AuditEntry {
	return AuditEntry{
		RequestID:   requestID,
		Action:      action,
		Operator:    OperatorHub,
		ClientIP:    clientIP(r),
		UserAgent:   truncateRunes(strings.TrimSpace(r.Header.Get("User-Agent")), maxUserAgentRunes),
		InstanceID:  instanceID,
		WorkspaceID: workspaceID,
		TargetType:  targetType,
		TargetID:    targetID,
		StartedAt:   h.now(),
	}
}

func (h *Handler) confirmFields(confirm confirmPayload, action, workspaceID, memberID, role string) map[string]string {
	fields := map[string]string{}
	if strings.TrimSpace(confirm.Action) != action {
		fields["confirm.action"] = "must equal " + action
	}
	if strings.TrimSpace(confirm.WorkspaceID) != workspaceID {
		fields["confirm.workspace_id"] = "must equal the workspace id in the path"
	}
	if memberID != "" && strings.TrimSpace(confirm.MemberID) != memberID {
		fields["confirm.member_id"] = "must equal the member id in the path"
	}
	if role != "" && strings.TrimSpace(confirm.Role) != role {
		fields["confirm.role"] = "must equal role"
	}
	return fields
}

func (h *Handler) failEarly(r *http.Request, w http.ResponseWriter, entry AuditEntry, status int, code, message string, fields map[string]string) {
	entry.Outcome = OutcomeFailed
	entry.HubStatusCode = status
	entry.ErrorCode = code
	entry.ErrorSummary = truncateRunes(message, maxAuditSummaryRunes)
	entry.FinishedAt = h.now()
	if err := h.insertAudit(r, entry); err != nil {
		h.logger.Printf("management: insert audit %s: %v", entry.RequestID, err)
	}
	httpx.WriteError(w, status, code, message, fields)
}

func (h *Handler) resolveInstance(r *http.Request, w http.ResponseWriter, entry *AuditEntry) (UpstreamClient, []string, bool) {
	view, err := h.instances.Get(r.Context(), entry.InstanceID)
	if err != nil {
		if errors.Is(err, instance.ErrNotFound) {
			h.failEarly(r, w, *entry, http.StatusNotFound, "instance_not_found", "instance not found", nil)
			return nil, nil, false
		}
		h.logger.Printf("management: get instance %s: %v", entry.InstanceID, err)
		h.failEarly(r, w, *entry, http.StatusInternalServerError, "internal_error", "internal server error", nil)
		return nil, nil, false
	}
	entry.InstanceName = view.Name
	if !view.HasOwnerPAT {
		h.failEarly(r, w, *entry, http.StatusConflict, "instance_pat_missing", "instance has no owner PAT configured", nil)
		return nil, nil, false
	}
	creds, err := h.instances.Credentials(r.Context(), entry.InstanceID)
	if err != nil {
		h.logger.Printf("management: decrypt credentials for instance %s: %v", entry.InstanceID, err)
		h.failEarly(r, w, *entry, http.StatusConflict, "instance_credentials_invalid", "instance credentials could not be decrypted", nil)
		return nil, nil, false
	}
	if strings.TrimSpace(creds.OwnerPAT) == "" {
		h.failEarly(r, w, *entry, http.StatusConflict, "instance_pat_missing", "instance has no owner PAT configured", nil)
		return nil, nil, false
	}
	client, err := h.clientFactory(multica.Config{
		BaseURL: view.APIURL,
		Token:   creds.OwnerPAT,
		Timeout: h.requestTimeout,
	})
	if err != nil {
		h.logger.Printf("management: build upstream client for instance %s: %v", entry.InstanceID, err)
		h.failEarly(r, w, *entry, http.StatusInternalServerError, "internal_error", "internal server error", nil)
		return nil, nil, false
	}
	return client, []string{creds.OwnerPAT, creds.DBPassword}, true
}

func (h *Handler) runUpstream(
	r *http.Request,
	w http.ResponseWriter,
	entry AuditEntry,
	secrets []string,
	call func(context.Context) error,
	successHubStatus int,
	successUpstreamStatus int,
	writeSuccess func(http.ResponseWriter),
) {
	entry.Outcome = OutcomePending
	if err := h.insertAudit(r, entry); err != nil {
		h.logger.Printf("management: insert pending audit %s: %v", entry.RequestID, err)
		httpx.WriteError(w, http.StatusInternalServerError, "audit_unavailable", "failed to write audit log; operation was not attempted", nil)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), h.requestTimeout)
	defer cancel()
	callErr := call(ctx)

	if callErr == nil {
		h.finalizeAudit(r, entry.RequestID, AuditFinalize{
			Outcome:        OutcomeSuccess,
			HubStatusCode:  successHubStatus,
			UpstreamStatus: successUpstreamStatus,
			FinishedAt:     h.now(),
		})
		if h.refresh != nil {
			h.refresh()
		}
		writeSuccess(w)
		return
	}

	failure := classifyUpstreamError(callErr, secrets...)
	failure.message = truncateRunes(redactText(failure.message, secrets...), maxAuditSummaryRunes)
	failure.upstreamCode = truncateRunes(redactText(failure.upstreamCode, secrets...), 128)
	fields := map[string]string{}
	for key, value := range failure.fields {
		fields[key] = value
	}
	if failure.upstreamStatus > 0 {
		fields["upstream_status"] = strconv.Itoa(failure.upstreamStatus)
	}
	if failure.upstreamCode != "" {
		fields["upstream_code"] = failure.upstreamCode
	}
	if failure.outcome == OutcomeUnknown {
		fields["outcome"] = string(OutcomeUnknown)
	}
	if len(fields) == 0 {
		fields = nil
	}

	h.finalizeAudit(r, entry.RequestID, AuditFinalize{
		Outcome:        failure.outcome,
		HubStatusCode:  failure.hubStatus,
		UpstreamStatus: failure.upstreamStatus,
		UpstreamCode:   failure.upstreamCode,
		ErrorCode:      failure.code,
		ErrorSummary:   failure.message,
		FinishedAt:     h.now(),
	})
	if failure.outcome == OutcomeSuccess && h.refresh != nil {
		h.refresh()
	}

	if failure.retryAfter > 0 {
		seconds := int(failure.retryAfter.Seconds())
		if seconds < 1 {
			seconds = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(seconds))
	}
	httpx.WriteError(w, failure.hubStatus, failure.code, failure.message, fields)
}

func (h *Handler) insertAudit(r *http.Request, entry AuditEntry) error {
	ctx, cancel := h.auditContext(r.Context())
	defer cancel()
	return h.audit.Insert(ctx, entry)
}

func (h *Handler) finalizeAudit(r *http.Request, requestID string, update AuditFinalize) {
	ctx, cancel := h.auditContext(r.Context())
	defer cancel()
	if err := h.audit.Finalize(ctx, requestID, update); err != nil {
		h.logger.Printf("management: finalize audit %s: %v", requestID, err)
	}
}

func (h *Handler) auditContext(parent context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(parent), 5*time.Second)
}

type upstreamFailure struct {
	hubStatus      int
	code           string
	message        string
	fields         map[string]string
	outcome        AuditOutcome
	upstreamStatus int
	upstreamCode   string
	retryAfter     time.Duration
}

func classifyUpstreamError(err error, secrets ...string) upstreamFailure {
	var httpErr *multica.HTTPError
	if errors.As(err, &httpErr) {
		message := strings.TrimSpace(httpErr.Message)
		if message == "" {
			message = http.StatusText(httpErr.StatusCode)
		}
		failure := upstreamFailure{
			outcome:        OutcomeFailed,
			upstreamStatus: httpErr.StatusCode,
			upstreamCode:   httpErr.Code,
			retryAfter:     httpErr.RetryAfter,
		}
		lower := strings.ToLower(message)
		switch httpErr.StatusCode {
		case http.StatusBadRequest:
			failure.hubStatus = http.StatusBadRequest
			failure.code = "upstream_invalid_request"
			failure.message = message
		case http.StatusUnauthorized:
			failure.hubStatus = http.StatusBadGateway
			failure.code = "upstream_unauthorized"
			failure.message = "upstream rejected the instance credentials: " + message
		case http.StatusForbidden:
			failure.hubStatus = http.StatusForbidden
			failure.code = "upstream_forbidden"
			failure.message = "upstream refused the operation: " + message
		case http.StatusNotFound:
			switch {
			case httpErr.RouteNotFound:
				failure.hubStatus = http.StatusBadGateway
				failure.code = "upstream_route_not_found"
				failure.message = "upstream endpoint not found (the instance version may be unsupported): " + message
			case strings.Contains(lower, "member not found"):
				failure.hubStatus = http.StatusNotFound
				failure.code = "member_not_found"
				failure.message = message
			case strings.Contains(lower, "workspace not found"):
				failure.hubStatus = http.StatusNotFound
				failure.code = "workspace_not_found"
				failure.message = message
			case strings.Contains(lower, "autopilot not found"):
				failure.hubStatus = http.StatusNotFound
				failure.code = "autopilot_not_found"
				failure.message = message
			default:
				failure.hubStatus = http.StatusNotFound
				failure.code = "upstream_not_found"
				failure.message = message
			}
		case http.StatusConflict:
			switch {
			case httpErr.Code == "workspace_subscription_active" || strings.Contains(lower, "subscription"):
				failure.hubStatus = http.StatusConflict
				failure.code = "workspace_subscription_active"
				failure.message = message
			case strings.Contains(lower, "qoder cleanup"):
				failure.hubStatus = http.StatusConflict
				failure.code = "workspace_delete_qoder_pending"
				failure.message = message
			default:
				failure.hubStatus = http.StatusConflict
				failure.code = "upstream_conflict"
				failure.message = message
			}
		case http.StatusTooManyRequests:
			failure.hubStatus = http.StatusTooManyRequests
			if httpErr.ReasonCode == "quota_exceeded" || httpErr.Code == "quota_exceeded" {
				failure.code = "upstream_quota_exceeded"
				failure.message = "autopilot quota exceeded"
				if httpErr.Quota != nil && httpErr.Quota.ResetAt != "" {
					failure.message += "; reset_at=" + httpErr.Quota.ResetAt
				}
			} else {
				failure.code = "upstream_rate_limited"
				failure.message = "upstream rate limited the request: " + message
			}
		case http.StatusServiceUnavailable:
			if strings.Contains(lower, "subscription") {
				failure.hubStatus = http.StatusServiceUnavailable
				failure.code = "workspace_subscription_check_failed"
				failure.message = message
			} else {
				failure.hubStatus = http.StatusServiceUnavailable
				failure.code = "upstream_service_unavailable"
				failure.message = message
			}
		default:
			failure.hubStatus = http.StatusBadGateway
			failure.code = "upstream_error"
			failure.message = message
		}
		// Redact early so classification helpers never carry secrets into
		// response fields or audit rows.
		failure.upstreamCode = redactText(failure.upstreamCode, secrets...)
		failure.message = redactText(failure.message, secrets...)
		return failure
	}

	var transportErr *multica.TransportError
	if errors.As(err, &transportErr) {
		failure := upstreamFailure{
			outcome:        OutcomeUnknown,
			upstreamStatus: transportErr.StatusCode,
		}
		if isTimeoutError(transportErr) || errors.Is(transportErr, context.DeadlineExceeded) {
			failure.hubStatus = http.StatusGatewayTimeout
			failure.code = "upstream_timeout"
			failure.message = "upstream request timed out; outcome is unknown, refresh to confirm before retrying"
		} else {
			failure.hubStatus = http.StatusBadGateway
			failure.code = "upstream_unavailable"
			failure.message = "upstream request failed; outcome is unknown, refresh to confirm before retrying"
		}
		return failure
	}

	var decodeErr *multica.DecodeError
	if errors.As(err, &decodeErr) {
		return upstreamFailure{
			hubStatus:      http.StatusBadGateway,
			code:           "upstream_invalid_response",
			message:        "upstream accepted the operation but returned an invalid response; refresh to confirm the result",
			outcome:        OutcomeSuccess,
			upstreamStatus: decodeErr.StatusCode,
			upstreamCode:   "invalid_response",
		}
	}

	return upstreamFailure{
		hubStatus: http.StatusBadGateway,
		code:      "upstream_error",
		message:   "upstream request failed; outcome is unknown, refresh to confirm before retrying",
		outcome:   OutcomeUnknown,
	}
}

func isTimeoutError(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

func validPathID(raw string) bool {
	if raw == "" || raw == "." || raw == ".." || raw != strings.TrimSpace(raw) || len(raw) > maxPathIDLen {
		return false
	}
	for _, r := range raw {
		if r <= 0x20 || r == 0x7f || r == '/' || r == '\\' || r == '?' || r == '#' {
			return false
		}
	}
	return true
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}

func redactText(text string, secrets ...string) string {
	if text == "" {
		return ""
	}
	for _, secret := range secrets {
		if secret == "" {
			continue
		}
		text = strings.ReplaceAll(text, secret, "[redacted]")
	}
	return text
}

func truncateRunes(text string, limit int) string {
	text = strings.Join(strings.Fields(text), " ")
	if limit <= 0 || len([]rune(text)) <= limit {
		return text
	}
	runes := []rune(text)
	return string(runes[:limit]) + "…"
}
