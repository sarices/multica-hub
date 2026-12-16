// Package poller periodically pulls data snapshots from every registered
// Multica instance, keeps the latest snapshot cached in memory, and detects
// anomalies that should surface in the overview anomaly area.
package poller

import (
	"context"
	"time"
)

// Target identifies a registered Multica instance to poll.
type Target struct {
	ID   string
	Name string
}

// TargetSource lists the instances that should be polled. It is consulted on
// every cycle so newly registered or removed instances are picked up without a
// restart.
type TargetSource interface {
	ListTargets(ctx context.Context) ([]Target, error)
}

// TargetSourceFunc adapts a function to a TargetSource.
type TargetSourceFunc func(ctx context.Context) ([]Target, error)

// ListTargets implements TargetSource.
func (f TargetSourceFunc) ListTargets(ctx context.Context) ([]Target, error) {
	return f(ctx)
}

// SnapshotFetcher fetches a complete, read-only snapshot of one instance.
// Implementations are expected to talk to the Multica HTTP API.
type SnapshotFetcher interface {
	FetchSnapshot(ctx context.Context, target Target) (Snapshot, error)
}

// SnapshotFetcherFunc adapts a function to a SnapshotFetcher.
type SnapshotFetcherFunc func(ctx context.Context, target Target) (Snapshot, error)

// FetchSnapshot implements SnapshotFetcher.
func (f SnapshotFetcherFunc) FetchSnapshot(ctx context.Context, target Target) (Snapshot, error) {
	return f(ctx, target)
}

// Snapshot is the full set of instance data cached by the poller.
type Snapshot struct {
	Workspaces    []Workspace    `json:"workspaces"`
	Members       []Member       `json:"members"`
	Issues        []Issue        `json:"issues"`
	Autopilots    []Autopilot    `json:"autopilots"`
	AutopilotRuns []AutopilotRun `json:"autopilot_runs"`
	Runtimes      []Runtime      `json:"runtimes"`
	Agents        []Agent        `json:"agents"`
}

// Clone returns a deep copy of the snapshot.
func (s *Snapshot) Clone() *Snapshot {
	if s == nil {
		return nil
	}
	out := &Snapshot{
		Workspaces:    append([]Workspace(nil), s.Workspaces...),
		Members:       append([]Member(nil), s.Members...),
		Issues:        append([]Issue(nil), s.Issues...),
		Autopilots:    append([]Autopilot(nil), s.Autopilots...),
		AutopilotRuns: append([]AutopilotRun(nil), s.AutopilotRuns...),
		Runtimes:      append([]Runtime(nil), s.Runtimes...),
		Agents:        append([]Agent(nil), s.Agents...),
	}
	return out
}

// Workspace mirrors a Multica workspace.
type Workspace struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Slug        string    `json:"slug,omitempty"`
	Description string    `json:"description,omitempty"`
	IssuePrefix string    `json:"issue_prefix,omitempty"`
	CreatedAt   time.Time `json:"created_at,omitzero"`
	UpdatedAt   time.Time `json:"updated_at,omitzero"`
}

// Member mirrors a Multica workspace membership.
type Member struct {
	ID          string    `json:"id"`
	WorkspaceID string    `json:"workspace_id"`
	UserID      string    `json:"user_id"`
	Role        string    `json:"role,omitempty"`
	Name        string    `json:"name,omitempty"`
	Email       string    `json:"email,omitempty"`
	CreatedAt   time.Time `json:"created_at,omitzero"`
}

// Issue mirrors a Multica task (issue).
type Issue struct {
	ID             string    `json:"id"`
	WorkspaceID    string    `json:"workspace_id"`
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
}

// Autopilot mirrors a Multica autopilot definition.
type Autopilot struct {
	ID            string    `json:"id"`
	WorkspaceID   string    `json:"workspace_id"`
	ProjectID     string    `json:"project_id,omitempty"`
	Title         string    `json:"title"`
	Description   string    `json:"description,omitempty"`
	Status        string    `json:"status"`
	PauseReason   string    `json:"pause_reason,omitempty"`
	AssigneeType  string    `json:"assignee_type,omitempty"`
	AssigneeID    string    `json:"assignee_id,omitempty"`
	AssigneeName  string    `json:"assignee_name,omitempty"`
	ExecutionMode string    `json:"execution_mode,omitempty"`
	LastRunAt     time.Time `json:"last_run_at,omitzero"`
	LastRunStatus string    `json:"last_run_status,omitempty"`
	NextRunAt     time.Time `json:"next_run_at,omitzero"`
	TriggerKinds  []string  `json:"trigger_kinds,omitempty"`
	CreatedAt     time.Time `json:"created_at,omitzero"`
	UpdatedAt     time.Time `json:"updated_at,omitzero"`
}

// AutopilotRun mirrors a Multica autopilot run record.
type AutopilotRun struct {
	ID            string    `json:"id"`
	AutopilotID   string    `json:"autopilot_id"`
	AutopilotName string    `json:"autopilot_title,omitempty"`
	WorkspaceID   string    `json:"workspace_id,omitempty"`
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
}

// Runtime mirrors a Multica agent runtime.
type Runtime struct {
	ID          string    `json:"id"`
	WorkspaceID string    `json:"workspace_id"`
	Name        string    `json:"name"`
	CustomName  string    `json:"custom_name,omitempty"`
	Status      string    `json:"status"`
	RuntimeMode string    `json:"runtime_mode,omitempty"`
	Provider    string    `json:"provider,omitempty"`
	DaemonID    string    `json:"daemon_id,omitempty"`
	DeviceInfo  string    `json:"device_info,omitempty"`
	LastSeenAt  time.Time `json:"last_seen_at,omitzero"`
	CreatedAt   time.Time `json:"created_at,omitzero"`
	UpdatedAt   time.Time `json:"updated_at,omitzero"`
}

// Agent mirrors a Multica agent.
type Agent struct {
	ID          string    `json:"id"`
	WorkspaceID string    `json:"workspace_id"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	Status      string    `json:"status"`
	RuntimeMode string    `json:"runtime_mode,omitempty"`
	RuntimeID   string    `json:"runtime_id,omitempty"`
	Model       string    `json:"model,omitempty"`
	CreatedAt   time.Time `json:"created_at,omitzero"`
	UpdatedAt   time.Time `json:"updated_at,omitzero"`
}

// AnomalyType enumerates the anomalies the poller detects.
type AnomalyType string

const (
	// AnomalyAutopilotRunFailed is raised for each failed autopilot run.
	AnomalyAutopilotRunFailed AnomalyType = "autopilot_run_failed"
	// AnomalyRuntimeOffline is raised for each offline runtime.
	AnomalyRuntimeOffline AnomalyType = "runtime_offline"
	// AnomalyTaskStale is raised for in_progress/blocked tasks that have not
	// been updated for longer than the configured threshold (24h by default).
	AnomalyTaskStale AnomalyType = "task_stale"
)

// SubjectType identifies the entity an anomaly refers to.
type SubjectType string

const (
	// SubjectAutopilotRun refers to an autopilot run record.
	SubjectAutopilotRun SubjectType = "autopilot_run"
	// SubjectRuntime refers to an agent runtime.
	SubjectRuntime SubjectType = "runtime"
	// SubjectTask refers to an issue (task).
	SubjectTask SubjectType = "task"
)

// Severity is the display severity of an anomaly.
type Severity string

const (
	// SeverityError marks a hard failure (failed run, offline runtime).
	SeverityError Severity = "error"
	// SeverityWarning marks an anomaly that needs attention but is not a hard
	// failure (stale task).
	SeverityWarning Severity = "warning"
)

// Anomaly describes a single detected anomaly.
//
// Fingerprint uniquely identifies the anomaly within an instance across poll
// cycles. It is also the deduplication key for the anomaly log: the same
// fingerprint is recorded at most once per dedupe window (1h by default).
type Anomaly struct {
	ID           string         `json:"id"`
	Fingerprint  string         `json:"fingerprint"`
	InstanceID   string         `json:"instance_id"`
	InstanceName string         `json:"instance_name"`
	Type         AnomalyType    `json:"type"`
	Severity     Severity       `json:"severity"`
	SubjectType  SubjectType    `json:"subject_type"`
	SubjectID    string         `json:"subject_id"`
	WorkspaceID  string         `json:"workspace_id,omitempty"`
	Title        string         `json:"title"`
	Detail       string         `json:"detail,omitempty"`
	Metadata     map[string]any `json:"metadata,omitempty"`
	// DetectedAt is when the current active episode was first observed.
	DetectedAt time.Time `json:"detected_at"`
	// RecordedAt is when this anomaly was last written to the anomaly log.
	// While the dedupe window suppresses a repeat, it stays at the time of the
	// recorded entry.
	RecordedAt time.Time `json:"recorded_at"`
}

// Clone returns a deep copy of the anomaly.
func (a Anomaly) Clone() Anomaly {
	out := a
	if a.Metadata != nil {
		out.Metadata = make(map[string]any, len(a.Metadata))
		for k, v := range a.Metadata {
			out.Metadata[k] = v
		}
	}
	return out
}

// Fingerprint builds the stable anomaly identity.
func Fingerprint(instanceID string, typ AnomalyType, subjectType SubjectType, subjectID string) string {
	return instanceID + "|" + string(typ) + "|" + string(subjectType) + "|" + subjectID
}

// InstanceState is the cached state of one instance.
type InstanceState struct {
	InstanceID   string    `json:"instance_id"`
	InstanceName string    `json:"instance_name"`
	Snapshot     *Snapshot `json:"snapshot,omitempty"`
	// FetchedAt is the time of the last successful fetch. Zero if the instance
	// has never been fetched successfully.
	FetchedAt time.Time `json:"fetched_at"`
	// AttemptedAt is the time of the last fetch attempt (success or failure).
	AttemptedAt time.Time `json:"attempted_at"`
	LastError   string    `json:"last_error,omitempty"`
	// Anomalies holds the anomalies currently active for this instance, based
	// on the most recent successful snapshot.
	Anomalies []Anomaly `json:"anomalies"`
}

// Clone returns a deep copy of the cached instance state.
func (s InstanceState) Clone() InstanceState {
	out := s
	out.Snapshot = s.Snapshot.Clone()
	out.Anomalies = cloneAnomalies(s.Anomalies)
	return out
}

// InstanceOverview is the per-instance KPI block of the overview.
type InstanceOverview struct {
	InstanceID          string         `json:"instance_id"`
	InstanceName        string         `json:"instance_name"`
	FetchedAt           time.Time      `json:"fetched_at"`
	AttemptedAt         time.Time      `json:"attempted_at"`
	LastError           string         `json:"last_error,omitempty"`
	Healthy             bool           `json:"healthy"`
	Workspaces          int            `json:"workspaces"`
	Members             int            `json:"members"`
	Agents              int            `json:"agents"`
	TasksTotal          int            `json:"tasks_total"`
	TasksByStatus       map[string]int `json:"tasks_by_status"`
	TasksInProgress     int            `json:"tasks_in_progress"`
	TasksBlocked        int            `json:"tasks_blocked"`
	Autopilots          int            `json:"autopilots"`
	AutopilotRuns       int            `json:"autopilot_runs"`
	AutopilotRunsFailed int            `json:"autopilot_runs_failed"`
	RuntimesTotal       int            `json:"runtimes_total"`
	RuntimesOnline      int            `json:"runtimes_online"`
	RuntimesOffline     int            `json:"runtimes_offline"`
	ActiveAnomalies     int            `json:"active_anomalies"`
}

// OverviewSummary aggregates KPIs across all instances.
type OverviewSummary struct {
	Instances           int            `json:"instances"`
	InstancesWithErrors int            `json:"instances_with_errors"`
	Workspaces          int            `json:"workspaces"`
	Members             int            `json:"members"`
	Agents              int            `json:"agents"`
	TasksTotal          int            `json:"tasks_total"`
	TasksByStatus       map[string]int `json:"tasks_by_status"`
	TasksInProgress     int            `json:"tasks_in_progress"`
	TasksBlocked        int            `json:"tasks_blocked"`
	Autopilots          int            `json:"autopilots"`
	AutopilotRuns       int            `json:"autopilot_runs"`
	AutopilotRunsFailed int            `json:"autopilot_runs_failed"`
	RuntimesTotal       int            `json:"runtimes_total"`
	RuntimesOnline      int            `json:"runtimes_online"`
	RuntimesOffline     int            `json:"runtimes_offline"`
	ActiveAnomalies     int            `json:"active_anomalies"`
	AnomaliesByType     map[string]int `json:"anomalies_by_type"`
}

// Overview is the cached dashboard view served by the REST API: per-instance
// KPIs, aggregated KPIs and the currently active anomalies ("异常区").
type Overview struct {
	GeneratedAt time.Time          `json:"generated_at"`
	RefreshedAt time.Time          `json:"refreshed_at"`
	Instances   []InstanceOverview `json:"instances"`
	Anomalies   []Anomaly          `json:"anomalies"`
	Summary     OverviewSummary    `json:"summary"`
}

// RecordedAnomaly is one row of the persisted anomaly log.
type RecordedAnomaly = Anomaly

func cloneAnomalies(in []Anomaly) []Anomaly {
	if in == nil {
		return nil
	}
	out := make([]Anomaly, len(in))
	for i := range in {
		out[i] = in[i].Clone()
	}
	return out
}
