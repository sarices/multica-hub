package management

import (
	"time"

	"github.com/sarices/multica-hub/backend/internal/multica"
)

const (
	ActionDeleteWorkspace  = "delete_workspace"
	ActionRemoveMember     = "remove_member"
	ActionChangeRole       = "change_role"
	ActionTriggerAutopilot = "trigger_autopilot"
	ActionDeleteAccount    = "delete_account"
	ActionLoginFailed      = "login_failed"
	ActionLoginLocked      = "login_locked"

	OperatorHub       = "hub"
	OperatorAnonymous = "anonymous"
)

// AuditOutcome is the terminal state of an audited management operation.
type AuditOutcome string

const (
	OutcomePending AuditOutcome = "pending"
	OutcomeSuccess AuditOutcome = "success"
	OutcomeFailed  AuditOutcome = "failed"
	// OutcomeUnknown means the request was sent to the upstream instance but
	// no complete response was received (timeout, connection interruption,
	// client cancellation, or a crash before finalization). Operators must
	// refresh and confirm upstream state before retrying.
	OutcomeUnknown AuditOutcome = "unknown"
)

// AuditEntry is one append-only row of the management audit log.
type AuditEntry struct {
	ID             string       `json:"id"`
	RequestID      string       `json:"request_id"`
	Action         string       `json:"action"`
	Outcome        AuditOutcome `json:"outcome"`
	Operator       string       `json:"operator"`
	ClientIP       string       `json:"client_ip"`
	UserAgent      string       `json:"user_agent"`
	InstanceID     string       `json:"instance_id"`
	InstanceName   string       `json:"instance_name"`
	WorkspaceID    string       `json:"workspace_id,omitempty"`
	TargetType     string       `json:"target_type,omitempty"`
	TargetID       string       `json:"target_id,omitempty"`
	TargetName     string       `json:"target_name,omitempty"`
	Role           string       `json:"role,omitempty"`
	IdempotencyKey string       `json:"idempotency_key,omitempty"`
	HubStatusCode  int          `json:"hub_status_code,omitempty"`
	UpstreamStatus int          `json:"upstream_status,omitempty"`
	UpstreamCode   string       `json:"upstream_code,omitempty"`
	ErrorCode      string       `json:"error_code,omitempty"`
	ErrorSummary   string       `json:"error_summary,omitempty"`
	StartedAt      time.Time    `json:"started_at"`
	FinishedAt     time.Time    `json:"finished_at,omitempty"`
}

// AuditFinalize carries the pending -> terminal transition fields.
type AuditFinalize struct {
	Outcome        AuditOutcome
	HubStatusCode  int
	UpstreamStatus int
	UpstreamCode   string
	ErrorCode      string
	ErrorSummary   string
	FinishedAt     time.Time
}

// AuditFilter filters and paginates the audit log query.
type AuditFilter struct {
	Action      string
	InstanceID  string
	WorkspaceID string
	Outcome     string
	RequestID   string
	Limit       int
	Offset      int
}

type confirmPayload struct {
	Action      string `json:"action"`
	WorkspaceID string `json:"workspace_id"`
	MemberID    string `json:"member_id,omitempty"`
	Role        string `json:"role,omitempty"`
}

type confirmationRequest struct {
	Confirm confirmPayload `json:"confirm"`
}

type changeRoleRequest struct {
	Role    string         `json:"role"`
	Confirm confirmPayload `json:"confirm"`
}

type changeRoleResponse struct {
	RequestID string          `json:"request_id"`
	Member    *multica.Member `json:"member"`
}

type triggerResponse struct {
	RequestID      string                `json:"request_id"`
	IdempotencyKey string                `json:"idempotency_key"`
	Run            *multica.AutopilotRun `json:"run"`
}

type auditListResponse struct {
	Entries []AuditEntry `json:"entries"`
	Total   int          `json:"total"`
	Limit   int          `json:"limit"`
	Offset  int          `json:"offset"`
}

type auditRetentionResponse struct {
	RetentionDays          int64  `json:"retention_days"`
	RetentionSeconds       int64  `json:"retention_seconds"`
	CleanupIntervalSeconds int64  `json:"cleanup_interval_seconds"`
	LastRunAt              string `json:"last_run_at"`
	LastCutoff             string `json:"last_cutoff"`
	LastDeleted            int64  `json:"last_deleted"`
	LastDurationMs         int64  `json:"last_duration_ms"`
	LastError              string `json:"last_error"`
	NextRunAt              string `json:"next_run_at"`
}
