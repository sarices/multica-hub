package api

import (
	"time"

	"github.com/sarices/multica-hub/backend/internal/instance"
	"github.com/sarices/multica-hub/backend/internal/poller"
)

// InstanceCounts is the live KPI block for one registered instance.
type InstanceCounts struct {
	Workspaces          int `json:"workspaces"`
	Members             int `json:"members"`
	Agents              int `json:"agents"`
	Issues              int `json:"issues"`
	IssuesInProgress    int `json:"issues_in_progress"`
	IssuesBlocked       int `json:"issues_blocked"`
	Autopilots          int `json:"autopilots"`
	AutopilotsActive    int `json:"autopilots_active"`
	AutopilotsPaused    int `json:"autopilots_paused"`
	AutopilotRuns       int `json:"autopilot_runs"`
	AutopilotRunsFailed int `json:"autopilot_runs_failed"`
	Runtimes            int `json:"runtimes"`
	RuntimesOnline      int `json:"runtimes_online"`
	RuntimesOffline     int `json:"runtimes_offline"`
}

// InstanceSummary is the frontend instance view: the registry's sanitized
// fields (never secrets) plus live poll/version status and KPI counts.
type InstanceSummary struct {
	instance.View
	Status           string         `json:"status"`
	Healthy          bool           `json:"healthy"`
	Error            string         `json:"error,omitempty"`
	VersionSupported bool           `json:"version_supported"`
	VersionError     string         `json:"version_error,omitempty"`
	FetchedAt        time.Time      `json:"fetched_at,omitzero"`
	AttemptedAt      time.Time      `json:"attempted_at,omitzero"`
	Counts           InstanceCounts `json:"counts"`
	ActiveAnomalies  int            `json:"active_anomalies"`
}

// Workspace is one Multica workspace enriched with its instance identity.
type Workspace struct {
	ID           string    `json:"id"`
	InstanceID   string    `json:"instance_id"`
	InstanceName string    `json:"instance_name"`
	Name         string    `json:"name"`
	Slug         string    `json:"slug,omitempty"`
	Description  string    `json:"description,omitempty"`
	IssuePrefix  string    `json:"issue_prefix,omitempty"`
	MemberCount  int       `json:"member_count"`
	CreatedAt    time.Time `json:"created_at,omitzero"`
	UpdatedAt    time.Time `json:"updated_at,omitzero"`
}

// Member is one Multica workspace membership enriched with its workspace and
// instance. ID is the member row id required by the M3 write proxy; it is not
// the same as UserID.
type Member struct {
	ID            string    `json:"id"`
	InstanceID    string    `json:"instance_id"`
	InstanceName  string    `json:"instance_name"`
	WorkspaceID   string    `json:"workspace_id"`
	WorkspaceName string    `json:"workspace_name,omitempty"`
	UserID        string    `json:"user_id"`
	Role          string    `json:"role"`
	Name          string    `json:"name,omitempty"`
	Email         string    `json:"email,omitempty"`
	CreatedAt     time.Time `json:"created_at,omitzero"`
}

// Issue is one Multica task enriched with its instance and workspace names.
type Issue struct {
	ID             string    `json:"id"`
	InstanceID     string    `json:"instance_id"`
	InstanceName   string    `json:"instance_name"`
	WorkspaceID    string    `json:"workspace_id"`
	WorkspaceName  string    `json:"workspace_name,omitempty"`
	Identifier     string    `json:"identifier,omitempty"`
	Title          string    `json:"title"`
	Description    string    `json:"description,omitempty"`
	Status         string    `json:"status"`
	StatusCategory string    `json:"status_category,omitempty"`
	StatusName     string    `json:"status_name,omitempty"`
	Priority       string    `json:"priority,omitempty"`
	AssigneeType   string    `json:"assignee_type,omitempty"`
	AssigneeID     string    `json:"assignee_id,omitempty"`
	AssigneeName   string    `json:"assignee_name,omitempty"`
	ProjectID      string    `json:"project_id,omitempty"`
	ParentIssueID  string    `json:"parent_issue_id,omitempty"`
	CreatedAt      time.Time `json:"created_at,omitzero"`
	UpdatedAt      time.Time `json:"updated_at,omitzero"`
	LastActivityAt time.Time `json:"last_activity_at,omitzero"`
	Stale          bool      `json:"stale"`
}

// Autopilot is one autopilot definition enriched with latest run info.
type Autopilot struct {
	ID              string    `json:"id"`
	InstanceID      string    `json:"instance_id"`
	InstanceName    string    `json:"instance_name"`
	WorkspaceID     string    `json:"workspace_id"`
	WorkspaceName   string    `json:"workspace_name,omitempty"`
	ProjectID       string    `json:"project_id,omitempty"`
	Title           string    `json:"title"`
	Description     string    `json:"description,omitempty"`
	Status          string    `json:"status"`
	PauseReason     string    `json:"pause_reason,omitempty"`
	AssigneeType    string    `json:"assignee_type,omitempty"`
	AssigneeID      string    `json:"assignee_id,omitempty"`
	AssigneeName    string    `json:"assignee_name,omitempty"`
	ExecutionMode   string    `json:"execution_mode,omitempty"`
	LastRunAt       time.Time `json:"last_run_at,omitzero"`
	LastRunStatus   string    `json:"last_run_status,omitempty"`
	NextRunAt       time.Time `json:"next_run_at,omitzero"`
	TriggerKinds    []string  `json:"trigger_kinds,omitempty"`
	LatestRunID     string    `json:"latest_run_id,omitempty"`
	LatestRunStatus string    `json:"latest_run_status,omitempty"`
	LatestRunAt     time.Time `json:"latest_run_at,omitzero"`
	RecentRunCount  int       `json:"recent_run_count"`
	CreatedAt       time.Time `json:"created_at,omitzero"`
	UpdatedAt       time.Time `json:"updated_at,omitzero"`
}

// AutopilotRun is one autopilot run enriched with instance/workspace names.
type AutopilotRun struct {
	ID            string    `json:"id"`
	InstanceID    string    `json:"instance_id"`
	InstanceName  string    `json:"instance_name"`
	WorkspaceID   string    `json:"workspace_id"`
	WorkspaceName string    `json:"workspace_name,omitempty"`
	AutopilotID   string    `json:"autopilot_id"`
	AutopilotName string    `json:"autopilot_name,omitempty"`
	TriggerID     string    `json:"trigger_id,omitempty"`
	Source        string    `json:"source,omitempty"`
	Status        string    `json:"status"`
	IssueID       string    `json:"issue_id,omitempty"`
	TaskID        string    `json:"task_id,omitempty"`
	FailureReason string    `json:"failure_reason,omitempty"`
	ReasonCode    string    `json:"reason_code,omitempty"`
	TriggeredAt   time.Time `json:"triggered_at,omitzero"`
	CompletedAt   time.Time `json:"completed_at,omitzero"`
	CreatedAt     time.Time `json:"created_at,omitzero"`
	DurationMS    int64     `json:"duration_ms,omitempty"`
	Failed        bool      `json:"failed"`
}

// Runtime is one agent runtime enriched with instance/workspace names.
type Runtime struct {
	ID            string    `json:"id"`
	InstanceID    string    `json:"instance_id"`
	InstanceName  string    `json:"instance_name"`
	WorkspaceID   string    `json:"workspace_id"`
	WorkspaceName string    `json:"workspace_name,omitempty"`
	Name          string    `json:"name"`
	CustomName    string    `json:"custom_name,omitempty"`
	Status        string    `json:"status"`
	Online        bool      `json:"online"`
	RuntimeMode   string    `json:"runtime_mode,omitempty"`
	Provider      string    `json:"provider,omitempty"`
	DaemonID      string    `json:"daemon_id,omitempty"`
	DeviceInfo    string    `json:"device_info,omitempty"`
	LastSeenAt    time.Time `json:"last_seen_at,omitzero"`
	CreatedAt     time.Time `json:"created_at,omitzero"`
	UpdatedAt     time.Time `json:"updated_at,omitzero"`
	AgentCount    int       `json:"agent_count"`
	AgentNames    []string  `json:"agent_names"`
}

// Agent is one Multica agent enriched with instance/workspace names.
type Agent struct {
	ID            string    `json:"id"`
	InstanceID    string    `json:"instance_id"`
	InstanceName  string    `json:"instance_name"`
	WorkspaceID   string    `json:"workspace_id"`
	WorkspaceName string    `json:"workspace_name,omitempty"`
	Name          string    `json:"name"`
	Description   string    `json:"description,omitempty"`
	Status        string    `json:"status"`
	RuntimeID     string    `json:"runtime_id,omitempty"`
	RuntimeMode   string    `json:"runtime_mode,omitempty"`
	Model         string    `json:"model,omitempty"`
	CreatedAt     time.Time `json:"created_at,omitzero"`
	UpdatedAt     time.Time `json:"updated_at,omitzero"`
}

// KPI is the overview's headline metric block.
type KPI struct {
	Instances            int `json:"instances"`
	OnlineInstances      int `json:"online_instances"`
	ErrorInstances       int `json:"error_instances"`
	UnsupportedInstances int `json:"unsupported_instances"`
	PendingInstances     int `json:"pending_instances"`
	Workspaces           int `json:"workspaces"`
	Members              int `json:"members"`
	Agents               int `json:"agents"`
	Issues               int `json:"issues"`
	TodoIssues           int `json:"todo_issues"`
	InProgressIssues     int `json:"in_progress_issues"`
	BlockedIssues        int `json:"blocked_issues"`
	InReviewIssues       int `json:"in_review_issues"`
	DoneIssues           int `json:"done_issues"`
	CancelledIssues      int `json:"cancelled_issues"`
	Autopilots           int `json:"autopilots"`
	AutopilotRuns        int `json:"autopilot_runs"`
	FailedAutopilotRuns  int `json:"failed_autopilot_runs"`
	Runtimes             int `json:"runtimes"`
	OnlineRuntimes       int `json:"online_runtimes"`
	OfflineRuntimes      int `json:"offline_runtimes"`
	Anomalies            int `json:"anomalies"`
	ErrorAnomalies       int `json:"error_anomalies"`
	WarningAnomalies     int `json:"warning_anomalies"`
}

// Overview is the dashboard payload for the overview page.
type Overview struct {
	GeneratedAt            time.Time         `json:"generated_at"`
	RefreshedAt            time.Time         `json:"refreshed_at"`
	RefreshIntervalSeconds int               `json:"refresh_interval_seconds"`
	KPI                    KPI               `json:"kpi"`
	Instances              []InstanceSummary `json:"instances"`
	Anomalies              []poller.Anomaly  `json:"anomalies"`
	AnomaliesByType        map[string]int    `json:"anomalies_by_type"`
	IssuesByStatus         map[string]int    `json:"issues_by_status"`
	RecentIssues           []Issue           `json:"recent_issues"`
}

type InstancesResponse struct {
	RefreshedAt time.Time         `json:"refreshed_at"`
	Instances   []InstanceSummary `json:"instances"`
	Total       int               `json:"total"`
	Limit       int               `json:"limit"`
	Offset      int               `json:"offset"`
}

type WorkspacesResponse struct {
	RefreshedAt time.Time   `json:"refreshed_at"`
	Workspaces  []Workspace `json:"workspaces"`
	Total       int         `json:"total"`
	Limit       int         `json:"limit"`
	Offset      int         `json:"offset"`
}

type MembersResponse struct {
	RefreshedAt time.Time `json:"refreshed_at"`
	Members     []Member  `json:"members"`
	Total       int       `json:"total"`
	Limit       int       `json:"limit"`
	Offset      int       `json:"offset"`
}

type IssueFacets struct {
	ByInstance map[string]int `json:"by_instance"`
	ByStatus   map[string]int `json:"by_status"`
	ByPriority map[string]int `json:"by_priority"`
}

type IssuesResponse struct {
	RefreshedAt time.Time   `json:"refreshed_at"`
	Issues      []Issue     `json:"issues"`
	Total       int         `json:"total"`
	Limit       int         `json:"limit"`
	Offset      int         `json:"offset"`
	Facets      IssueFacets `json:"facets"`
}

type AutopilotsResponse struct {
	RefreshedAt time.Time   `json:"refreshed_at"`
	Autopilots  []Autopilot `json:"autopilots"`
	Total       int         `json:"total"`
	Limit       int         `json:"limit"`
	Offset      int         `json:"offset"`
}

type AutopilotRunsResponse struct {
	RefreshedAt time.Time      `json:"refreshed_at"`
	Runs        []AutopilotRun `json:"runs"`
	Total       int            `json:"total"`
	Limit       int            `json:"limit"`
	Offset      int            `json:"offset"`
}

type RuntimesResponse struct {
	RefreshedAt time.Time `json:"refreshed_at"`
	Runtimes    []Runtime `json:"runtimes"`
	Total       int       `json:"total"`
	Limit       int       `json:"limit"`
	Offset      int       `json:"offset"`
}

type AgentsResponse struct {
	RefreshedAt time.Time `json:"refreshed_at"`
	Agents      []Agent   `json:"agents"`
	Total       int       `json:"total"`
	Limit       int       `json:"limit"`
	Offset      int       `json:"offset"`
}

type AnomaliesResponse struct {
	RefreshedAt time.Time        `json:"refreshed_at"`
	Anomalies   []poller.Anomaly `json:"anomalies"`
	Total       int              `json:"total"`
	Limit       int              `json:"limit"`
	Offset      int              `json:"offset"`
}

// SearchCounts reports the full match count per result group before the
// per-group limit is applied.
type SearchCounts struct {
	Tasks      int `json:"tasks"`
	Members    int `json:"members"`
	Workspaces int `json:"workspaces"`
	Total      int `json:"total"`
}

// SearchResponse is the grouped global search payload across all instances.
type SearchResponse struct {
	Query       string       `json:"query"`
	RefreshedAt time.Time    `json:"refreshed_at"`
	Tasks       []Issue      `json:"tasks"`
	Members     []Member     `json:"members"`
	Workspaces  []Workspace  `json:"workspaces"`
	Counts      SearchCounts `json:"counts"`
	Limit       int          `json:"limit"`
}
