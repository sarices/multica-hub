package accounts

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sarices/multica-hub/backend/internal/httpx"
	"github.com/sarices/multica-hub/backend/internal/id"
	"github.com/sarices/multica-hub/backend/internal/instance"
	"github.com/sarices/multica-hub/backend/internal/management"
	"github.com/sarices/multica-hub/backend/internal/version"
)

const (
	defaultListLimit      = 50
	maxListLimit          = 500
	maxPathIDLen          = 200
	maxAuditSummaryRunes  = 512
	maxUserAgentRunes     = 256
	maxTargetNameRunes    = 200
	maxInstanceWorkers    = 4
	defaultRequestTimeout = 15 * time.Second
)

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// InstanceProvider is the subset of the instance registry the accounts API
// needs.
type InstanceProvider interface {
	List(ctx context.Context) ([]instance.View, error)
	Get(ctx context.Context, instanceID string) (*instance.View, error)
	Credentials(ctx context.Context, instanceID string) (instance.Credentials, error)
}

// Options tunes the accounts handler.
type Options struct {
	Logger         *log.Logger
	Now            func() time.Time
	RequestTimeout time.Duration
	DemoMode       bool
	Store          AccountStore
	Audit          management.AuditStore
	Gate           func(instanceID string) GateInfo
	Refresh        func()
}

// Handler serves the P1 site-wide account list and soft-delete endpoints.
type Handler struct {
	instances      InstanceProvider
	store          AccountStore
	audit          management.AuditStore
	logger         *log.Logger
	now            func() time.Time
	requestTimeout time.Duration
	demoMode       bool
	gate           func(instanceID string) GateInfo
	refresh        func()
}

// NewHandler creates a site-wide accounts handler.
func NewHandler(instances InstanceProvider, opts Options) *Handler {
	if opts.Logger == nil {
		opts.Logger = log.Default()
	}
	if opts.Now == nil {
		opts.Now = func() time.Time { return time.Now().UTC() }
	}
	if opts.RequestTimeout <= 0 {
		opts.RequestTimeout = defaultRequestTimeout
	}
	store := opts.Store
	if store == nil {
		store = NewPGStore()
	}
	return &Handler{
		instances:      instances,
		store:          store,
		audit:          opts.Audit,
		logger:         opts.Logger,
		now:            opts.Now,
		requestTimeout: opts.RequestTimeout,
		demoMode:       opts.DemoMode,
		gate:           opts.Gate,
		refresh:        opts.Refresh,
	}
}

// Register wires the account routes.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/accounts", h.handleListAccounts)
	mux.HandleFunc("DELETE /api/instances/{instanceId}/accounts/{userId}", h.handleDeleteAccount)
}

type listAccountsResponse struct {
	Accounts       []Account       `json:"accounts"`
	Total          int             `json:"total"`
	Limit          int             `json:"limit"`
	Offset         int             `json:"offset"`
	InstanceErrors []InstanceError `json:"instance_errors"`
}

func (h *Handler) handleListAccounts(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	filter := ListFilter{
		InstanceIDs:  multiParam(q, "instance_id", "instance_ids"),
		WorkspaceIDs: multiParam(q, "workspace_id", "workspace_ids"),
		Roles:        lowerAll(multiParam(q, "role", "roles")),
		Statuses:     lowerAll(multiParam(q, "status", "statuses")),
		Search:       strings.TrimSpace(q.Get("q")),
		Limit:        defaultListLimit,
	}
	fields := map[string]string{}
	for _, status := range filter.Statuses {
		if status != "active" && status != "deleted" {
			fields["status"] = "must be one of active, deleted"
			break
		}
	}
	for _, role := range filter.Roles {
		switch role {
		case "owner", "admin", "member", "guest":
		default:
			fields["role"] = "must be one of owner, admin, member, guest"
		}
	}
	if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			fields["limit"] = "must be a non-negative integer"
		} else if n > 0 {
			if n > maxListLimit {
				n = maxListLimit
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

	views, err := h.instances.List(r.Context())
	if err != nil {
		h.logger.Printf("accounts: list instances: %v", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "internal server error", nil)
		return
	}
	instanceSet := make(map[string]struct{}, len(filter.InstanceIDs))
	for _, value := range filter.InstanceIDs {
		instanceSet[value] = struct{}{}
	}
	selected := make([]instance.View, 0, len(views))
	for _, view := range views {
		if len(instanceSet) > 0 {
			if _, ok := instanceSet[view.ID]; !ok {
				continue
			}
		}
		selected = append(selected, view)
	}

	type instanceResult struct {
		view     instance.View
		accounts []Account
		err      *InstanceError
	}
	results := make([]instanceResult, len(selected))
	sem := make(chan struct{}, maxInstanceWorkers)
	var wg sync.WaitGroup
	statusQuery := statusQueryValue(filter.Statuses)
	for i, view := range selected {
		wg.Add(1)
		go func(i int, view instance.View) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-r.Context().Done():
				results[i] = instanceResult{view: view, err: &InstanceError{
					InstanceID: view.ID, InstanceName: view.Name,
					Code: "request_cancelled", Message: "account query was cancelled",
				}}
				return
			}
			defer func() { <-sem }()
			accounts, instErr := h.fetchInstanceAccounts(r.Context(), view, filter.Search, statusQuery)
			results[i] = instanceResult{view: view, accounts: accounts, err: instErr}
		}(i, view)
	}
	wg.Wait()

	merged := make([]Account, 0)
	instanceErrors := make([]InstanceError, 0)
	for _, result := range results {
		if result.err != nil {
			instanceErrors = append(instanceErrors, *result.err)
			continue
		}
		for _, account := range result.accounts {
			if !accountMatchesFilters(account, filter) {
				continue
			}
			merged = append(merged, account)
		}
	}
	sort.Slice(merged, func(i, j int) bool {
		a, b := merged[i], merged[j]
		if !a.CreatedAt.Equal(b.CreatedAt) {
			return a.CreatedAt.After(b.CreatedAt)
		}
		if a.InstanceID != b.InstanceID {
			return a.InstanceID < b.InstanceID
		}
		return a.ID < b.ID
	})
	sort.Slice(instanceErrors, func(i, j int) bool {
		return instanceErrors[i].InstanceID < instanceErrors[j].InstanceID
	})
	total := len(merged)
	page := paginate(merged, filter.Offset, filter.Limit)
	if page == nil {
		page = []Account{}
	}
	httpx.WriteJSON(w, http.StatusOK, listAccountsResponse{
		Accounts:       page,
		Total:          total,
		Limit:          filter.Limit,
		Offset:         filter.Offset,
		InstanceErrors: instanceErrors,
	})
}

func (h *Handler) fetchInstanceAccounts(ctx context.Context, view instance.View, search, status string) ([]Account, *InstanceError) {
	fail := func(code, message string) ([]Account, *InstanceError) {
		return nil, &InstanceError{InstanceID: view.ID, InstanceName: view.Name, Code: code, Message: message}
	}
	if h.gate != nil {
		gate := h.gate(view.ID)
		if gate.Known {
			if gate.Unsupported || (gate.Err == "" && !gate.Supported) {
				return fail("version_not_supported", "instance version is not supported for account management")
			}
			if gate.Err != "" {
				return fail("instance_unavailable", "instance version gate failed; account query skipped")
			}
		}
	}
	creds, err := h.instances.Credentials(ctx, view.ID)
	if err != nil {
		h.logger.Printf("accounts: decrypt credentials for instance %s: %v", view.ID, err)
		return fail("instance_credentials_invalid", "instance database credentials could not be decrypted")
	}
	queryCtx, cancel := context.WithTimeout(ctx, h.requestTimeout)
	defer cancel()
	accounts, err := h.store.ListAccounts(queryCtx, version.DBConfig{
		Host:     view.DBHost,
		Port:     view.DBPort,
		Database: view.DBName,
		User:     view.DBUser,
		Password: creds.DBPassword,
		SSLMode:  view.DBSSLMode,
	}, AccountQuery{Search: search, Status: status})
	if err != nil {
		h.logger.Printf("accounts: list accounts for instance %s (%s): %v", view.Name, view.ID, err)
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(queryCtx.Err(), context.DeadlineExceeded) {
			return fail("instance_db_timeout", "instance database query timed out")
		}
		return fail("instance_db_unavailable", "instance database is unavailable")
	}
	for i := range accounts {
		accounts[i].InstanceID = view.ID
		accounts[i].InstanceName = view.Name
		if accounts[i].Memberships == nil {
			accounts[i].Memberships = []Membership{}
		}
	}
	return accounts, nil
}

func accountMatchesFilters(account Account, filter ListFilter) bool {
	if len(filter.WorkspaceIDs) == 0 && len(filter.Roles) == 0 {
		return true
	}
	for _, membership := range account.Memberships {
		if len(filter.WorkspaceIDs) > 0 && !containsString(filter.WorkspaceIDs, membership.WorkspaceID) {
			continue
		}
		if len(filter.Roles) > 0 && !containsString(filter.Roles, strings.ToLower(membership.Role)) {
			continue
		}
		return true
	}
	return false
}

func paginate[T any](items []T, offset, limit int) []T {
	if offset < 0 {
		offset = 0
	}
	if offset >= len(items) {
		return []T{}
	}
	end := offset + limit
	if end > len(items) {
		end = len(items)
	}
	return append([]T(nil), items[offset:end]...)
}

type deleteAccountConfirm struct {
	Action string `json:"action"`
	UserID string `json:"user_id"`
	Email  string `json:"email"`
}

type deleteAccountRequest struct {
	Confirm deleteAccountConfirm `json:"confirm"`
}

func (h *Handler) handleDeleteAccount(w http.ResponseWriter, r *http.Request) {
	requestID, ok := h.startWrite(w)
	if !ok {
		return
	}
	instanceID := r.PathValue("instanceId")
	userID := r.PathValue("userId")
	entry := management.AuditEntry{
		RequestID:  requestID,
		Action:     management.ActionDeleteAccount,
		Operator:   management.OperatorHub,
		ClientIP:   clientIP(r),
		UserAgent:  truncateRunes(strings.TrimSpace(r.Header.Get("User-Agent")), maxUserAgentRunes),
		InstanceID: instanceID,
		TargetType: "account",
		TargetID:   userID,
		StartedAt:  h.now(),
	}
	if h.demoMode {
		httpx.WriteError(w, http.StatusForbidden, "management_disabled_in_demo_mode", "management write operations are disabled in demo mode", nil)
		return
	}
	fields := map[string]string{}
	if !validPathID(instanceID) {
		fields["instance_id"] = "must be a non-empty path id"
	}
	if !uuidPattern.MatchString(userID) {
		fields["account_id"] = "must be a valid user id"
	}
	if len(fields) > 0 {
		h.failEarly(r, w, entry, http.StatusUnprocessableEntity, "validation_failed", "request validation failed", fields)
		return
	}
	var req deleteAccountRequest
	if status, code, message := httpx.DecodeJSON(w, r, &req); status != 0 {
		h.failEarly(r, w, entry, status, code, message, nil)
		return
	}
	confirm := req.Confirm
	confirmFields := map[string]string{}
	if strings.TrimSpace(confirm.Action) != management.ActionDeleteAccount {
		confirmFields["confirm.action"] = "must equal delete_account"
	}
	if strings.TrimSpace(confirm.UserID) != userID {
		confirmFields["confirm.user_id"] = "must equal the user id in the path"
	}
	confirmedEmail := strings.TrimSpace(confirm.Email)
	if confirmedEmail == "" {
		confirmFields["confirm.email"] = "must equal the account email"
	}
	if len(confirmFields) > 0 {
		h.failEarly(r, w, entry, http.StatusUnprocessableEntity, "confirmation_failed", "confirmation is required and must match the target", confirmFields)
		return
	}
	entry.TargetName = truncateRunes(confirmedEmail, maxTargetNameRunes)

	view, err := h.instances.Get(r.Context(), instanceID)
	if err != nil {
		if errors.Is(err, instance.ErrNotFound) {
			h.failEarly(r, w, entry, http.StatusNotFound, "instance_not_found", "instance not found", nil)
			return
		}
		h.logger.Printf("accounts: get instance %s: %v", instanceID, err)
		h.failEarly(r, w, entry, http.StatusInternalServerError, "internal_error", "internal server error", nil)
		return
	}
	entry.InstanceName = view.Name
	if h.gate != nil {
		gate := h.gate(view.ID)
		if gate.Known {
			if gate.Unsupported || (gate.Err == "" && !gate.Supported) {
				h.failEarly(r, w, entry, http.StatusConflict, "instance_unsupported", "instance version is not supported for account management", nil)
				return
			}
			if gate.Err != "" {
				h.failEarly(r, w, entry, http.StatusServiceUnavailable, "instance_db_unavailable", "instance database is unavailable", nil)
				return
			}
		}
	}
	creds, err := h.instances.Credentials(r.Context(), instanceID)
	if err != nil {
		h.logger.Printf("accounts: decrypt credentials for instance %s: %v", instanceID, err)
		h.failEarly(r, w, entry, http.StatusConflict, "instance_credentials_invalid", "instance database credentials could not be decrypted", nil)
		return
	}
	if h.audit == nil {
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "internal server error", nil)
		return
	}

	entry.Outcome = management.OutcomePending
	if err := h.insertAudit(r, entry); err != nil {
		h.logger.Printf("accounts: insert pending audit %s: %v", requestID, err)
		httpx.WriteError(w, http.StatusInternalServerError, "audit_unavailable", "failed to write audit log; operation was not attempted", nil)
		return
	}

	callCtx, cancel := context.WithTimeout(r.Context(), h.requestTimeout)
	_, callErr := h.store.SoftDeleteAccount(callCtx, version.DBConfig{
		Host:     view.DBHost,
		Port:     view.DBPort,
		Database: view.DBName,
		User:     view.DBUser,
		Password: creds.DBPassword,
		SSLMode:  view.DBSSLMode,
	}, userID, confirmedEmail, h.now())
	deadlineHit := errors.Is(callErr, context.DeadlineExceeded) || errors.Is(callCtx.Err(), context.DeadlineExceeded)
	cancel()

	if callErr == nil {
		h.finalizeAudit(r, requestID, management.AuditFinalize{
			Outcome:       management.OutcomeSuccess,
			HubStatusCode: http.StatusNoContent,
			FinishedAt:    h.now(),
		})
		if h.refresh != nil {
			h.refresh()
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}

	failure := classifyAccountDeleteError(callErr, deadlineHit)
	if failure.outcome == management.OutcomeUnknown {
		for key, value := range failure.fields {
			fields[key] = value
		}
		fields["outcome"] = string(management.OutcomeUnknown)
		failure.fields = fields
	}
	h.finalizeAudit(r, requestID, management.AuditFinalize{
		Outcome:       failure.outcome,
		HubStatusCode: failure.status,
		ErrorCode:     failure.code,
		ErrorSummary:  truncateRunes(failure.message, maxAuditSummaryRunes),
		FinishedAt:    h.now(),
	})
	if len(failure.fields) == 0 {
		failure.fields = nil
	}
	httpx.WriteError(w, failure.status, failure.code, failure.message, failure.fields)
}

type accountFailure struct {
	status  int
	code    string
	message string
	outcome management.AuditOutcome
	fields  map[string]string
}

func classifyAccountDeleteError(err error, deadlineHit bool) accountFailure {
	switch {
	case errors.Is(err, ErrAccountNotFound):
		return accountFailure{status: http.StatusNotFound, code: "account_not_found", message: "account not found", outcome: management.OutcomeFailed}
	case errors.Is(err, ErrAccountAlreadyDeleted):
		return accountFailure{status: http.StatusConflict, code: "account_already_deleted", message: "account is already deleted", outcome: management.OutcomeFailed}
	case errors.Is(err, ErrEmailMismatch):
		return accountFailure{
			status: http.StatusUnprocessableEntity, code: "confirmation_failed",
			message: "confirmation is required and must match the target", outcome: management.OutcomeFailed,
			fields: map[string]string{"confirm.email": "must equal the account email"},
		}
	case deadlineHit || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled):
		return accountFailure{status: http.StatusGatewayTimeout, code: "instance_db_timeout", message: "instance database request timed out; outcome is unknown, refresh and confirm before retrying", outcome: management.OutcomeUnknown}
	default:
		return accountFailure{status: http.StatusServiceUnavailable, code: "instance_db_unavailable", message: "instance database is unavailable", outcome: management.OutcomeFailed}
	}
}

func (h *Handler) startWrite(w http.ResponseWriter) (string, bool) {
	requestID, err := id.NewUUID()
	if err != nil {
		h.logger.Printf("accounts: generate request id: %v", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "internal server error", nil)
		return "", false
	}
	w.Header().Set("X-Request-ID", requestID)
	return requestID, true
}

func (h *Handler) insertAudit(r *http.Request, entry management.AuditEntry) error {
	ctx, cancel := h.auditContext(r.Context())
	defer cancel()
	return h.audit.Insert(ctx, entry)
}

func (h *Handler) finalizeAudit(r *http.Request, requestID string, update management.AuditFinalize) {
	ctx, cancel := h.auditContext(r.Context())
	defer cancel()
	if err := h.audit.Finalize(ctx, requestID, update); err != nil {
		h.logger.Printf("accounts: finalize audit %s: %v", requestID, err)
	}
}

func (h *Handler) failEarly(r *http.Request, w http.ResponseWriter, entry management.AuditEntry, status int, code, message string, fields map[string]string) {
	entry.Outcome = management.OutcomeFailed
	entry.HubStatusCode = status
	entry.ErrorCode = code
	entry.ErrorSummary = truncateRunes(message, maxAuditSummaryRunes)
	entry.FinishedAt = h.now()
	if h.audit != nil {
		if err := h.insertAudit(r, entry); err != nil {
			h.logger.Printf("accounts: insert audit %s: %v", entry.RequestID, err)
		}
	}
	httpx.WriteError(w, status, code, message, fields)
}

func (h *Handler) auditContext(parent context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(parent), 5*time.Second)
}

func validPathID(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > maxPathIDLen {
		return false
	}
	if value == "." || value == ".." {
		return false
	}
	if strings.ContainsAny(value, "/\\") {
		return false
	}
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func clientIP(r *http.Request) string {
	if forwarded := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); forwarded != "" {
		if first, _, ok := strings.Cut(forwarded, ","); ok {
			forwarded = strings.TrimSpace(first)
		}
		if net.ParseIP(forwarded) != nil {
			return forwarded
		}
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}

func multiParam(q map[string][]string, keys ...string) []string {
	seen := map[string]struct{}{}
	var out []string
	for _, key := range keys {
		for _, raw := range q[key] {
			for _, part := range strings.Split(raw, ",") {
				value := strings.TrimSpace(part)
				if value == "" {
					continue
				}
				if _, dup := seen[value]; dup {
					continue
				}
				seen[value] = struct{}{}
				out = append(out, value)
			}
		}
	}
	return out
}

func lowerAll(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, len(in))
	for i, value := range in {
		out[i] = strings.ToLower(value)
	}
	return out
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func statusQueryValue(statuses []string) string {
	if len(statuses) == 1 {
		return statuses[0]
	}
	return ""
}

func truncateRunes(value string, max int) string {
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return string(runes[:max]) + "…"
}
