package multica

import (
	"fmt"
	"strings"
	"time"
)

// Workspace mirrors a Multica workspace returned by GET /api/workspaces.
type Workspace struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Slug        string    `json:"slug,omitempty"`
	Description string    `json:"description,omitempty"`
	IssuePrefix string    `json:"issue_prefix,omitempty"`
	AvatarURL   string    `json:"avatar_url,omitempty"`
	CreatedAt   time.Time `json:"created_at,omitzero"`
	UpdatedAt   time.Time `json:"updated_at,omitzero"`
}

// Member mirrors a Multica workspace member with its user profile fields.
type Member struct {
	ID          string    `json:"id"`
	WorkspaceID string    `json:"workspace_id"`
	UserID      string    `json:"user_id"`
	Role        string    `json:"role,omitempty"`
	Name        string    `json:"name,omitempty"`
	Email       string    `json:"email,omitempty"`
	AvatarURL   string    `json:"avatar_url,omitempty"`
	CreatedAt   time.Time `json:"created_at,omitzero"`
}

// Issue mirrors a Multica task (issue). Status is the workspace status key
// (for example "in_progress" or "blocked"); StatusCategory is the lifecycle
// bucket when the instance resolves one.
type Issue struct {
	ID             string    `json:"id"`
	WorkspaceID    string    `json:"workspace_id"`
	Number         int       `json:"number,omitempty"`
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
	CreatorType    string    `json:"creator_type,omitempty"`
	CreatorID      string    `json:"creator_id,omitempty"`
	ProjectID      string    `json:"project_id,omitempty"`
	ParentIssueID  string    `json:"parent_issue_id,omitempty"`
	CreatedAt      time.Time `json:"created_at,omitzero"`
	UpdatedAt      time.Time `json:"updated_at,omitzero"`
	LastActivityAt time.Time `json:"last_activity_at,omitzero"`
}

// Autopilot mirrors a Multica autopilot definition.
type Autopilot struct {
	ID                 string    `json:"id"`
	WorkspaceID        string    `json:"workspace_id"`
	Title              string    `json:"title"`
	Description        string    `json:"description,omitempty"`
	ProjectID          string    `json:"project_id,omitempty"`
	AssigneeType       string    `json:"assignee_type,omitempty"`
	AssigneeID         string    `json:"assignee_id,omitempty"`
	Status             string    `json:"status"`
	PauseReason        string    `json:"pause_reason,omitempty"`
	ExecutionMode      string    `json:"execution_mode,omitempty"`
	IssueTitleTemplate string    `json:"issue_title_template,omitempty"`
	CreatedByType      string    `json:"created_by_type,omitempty"`
	CreatedByID        string    `json:"created_by_id,omitempty"`
	LastRunAt          time.Time `json:"last_run_at,omitzero"`
	LastRunStatus      string    `json:"last_run_status,omitempty"`
	NextRunAt          time.Time `json:"next_run_at,omitzero"`
	TriggerKinds       []string  `json:"trigger_kinds,omitempty"`
	CreatedAt          time.Time `json:"created_at,omitzero"`
	UpdatedAt          time.Time `json:"updated_at,omitzero"`
}

// AutopilotRun mirrors a Multica autopilot run record. WorkspaceID and
// AutopilotName are filled from the enclosing autopilot because the runs
// endpoint does not repeat them.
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
	DaemonID    string    `json:"daemon_id,omitempty"`
	Name        string    `json:"name"`
	CustomName  string    `json:"custom_name,omitempty"`
	RuntimeMode string    `json:"runtime_mode,omitempty"`
	Provider    string    `json:"provider,omitempty"`
	Status      string    `json:"status"`
	DeviceInfo  string    `json:"device_info,omitempty"`
	OwnerID     string    `json:"owner_id,omitempty"`
	Visibility  string    `json:"visibility,omitempty"`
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
	RuntimeID   string    `json:"runtime_id,omitempty"`
	RuntimeMode string    `json:"runtime_mode,omitempty"`
	Model       string    `json:"model,omitempty"`
	OwnerID     string    `json:"owner_id,omitempty"`
	AvatarURL   string    `json:"avatar_url,omitempty"`
	CreatedAt   time.Time `json:"created_at,omitzero"`
	UpdatedAt   time.Time `json:"updated_at,omitzero"`
	ArchivedAt  time.Time `json:"archived_at,omitzero"`
}

// Squad mirrors a Multica squad returned by GET /api/squads. Squads are read
// to resolve the assignee name of issues assigned to a squad.
type Squad struct {
	ID          string    `json:"id"`
	WorkspaceID string    `json:"workspace_id"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	HandoffMode string    `json:"handoff_mode,omitempty"`
	LeaderID    string    `json:"leader_id,omitempty"`
	MemberCount int       `json:"member_count,omitempty"`
	CreatedAt   time.Time `json:"created_at,omitzero"`
	UpdatedAt   time.Time `json:"updated_at,omitzero"`
	ArchivedAt  time.Time `json:"archived_at,omitzero"`
}

// Snapshot is the full read-only view of one Multica instance across all
// workspaces visible to the owner PAT. Its shape intentionally matches the
// poller snapshot so the integration layer can map the slices one-to-one.
type Snapshot struct {
	Workspaces    []Workspace    `json:"workspaces"`
	Members       []Member       `json:"members"`
	Issues        []Issue        `json:"issues"`
	Autopilots    []Autopilot    `json:"autopilots"`
	AutopilotRuns []AutopilotRun `json:"autopilot_runs"`
	Runtimes      []Runtime      `json:"runtimes"`
	Agents        []Agent        `json:"agents"`
}

// IssuesByStatus groups the snapshot's issues by their status key. Issues
// keep the order in which the instance returned them.
func (s *Snapshot) IssuesByStatus() map[string][]Issue {
	if s == nil {
		return map[string][]Issue{}
	}
	return GroupIssuesByStatus(s.Issues)
}

// GroupIssuesByStatus groups issues by their status key.
func GroupIssuesByStatus(issues []Issue) map[string][]Issue {
	groups := make(map[string][]Issue)
	for _, issue := range issues {
		groups[issue.Status] = append(groups[issue.Status], issue)
	}
	return groups
}

// IssueListOptions filters and paginates GET /api/issues.
type IssueListOptions struct {
	// Statuses restricts the result to the given status keys. Empty means all.
	Statuses []string
	// Limit is the page size (1..100). Zero selects the client default (100).
	Limit int
	// Offset skips the given number of issues.
	Offset int
}

// IssuePage is one page of issues returned by the instance.
type IssuePage struct {
	Issues []Issue
	Total  int
}

// AutopilotRunListOptions filters and paginates
// GET /api/autopilots/{id}/runs.
type AutopilotRunListOptions struct {
	// Limit is the page size (1..100). Zero uses the server default (20).
	Limit int
	// Offset skips the given number of runs.
	Offset int
}

// AutopilotRunPage is one page of autopilot runs returned by the instance.
type AutopilotRunPage struct {
	Runs  []AutopilotRun
	Total int
}

// Wire types mirror the Multica v0.16.0 JSON responses. Timestamps are
// pointers so null and absent values decode cleanly before conversion.

type wireWorkspace struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Slug        string  `json:"slug"`
	Description *string `json:"description"`
	IssuePrefix string  `json:"issue_prefix"`
	AvatarURL   *string `json:"avatar_url"`
	CreatedAt   *string `json:"created_at"`
	UpdatedAt   *string `json:"updated_at"`
}

type wireMember struct {
	ID          string  `json:"id"`
	WorkspaceID string  `json:"workspace_id"`
	UserID      string  `json:"user_id"`
	Role        string  `json:"role"`
	Name        string  `json:"name"`
	Email       string  `json:"email"`
	AvatarURL   *string `json:"avatar_url"`
	CreatedAt   *string `json:"created_at"`
}

type wireIssue struct {
	ID             string  `json:"id"`
	WorkspaceID    string  `json:"workspace_id"`
	Number         int     `json:"number"`
	Identifier     string  `json:"identifier"`
	Title          string  `json:"title"`
	Description    *string `json:"description"`
	Status         string  `json:"status"`
	StatusCategory string  `json:"status_category"`
	StatusName     string  `json:"status_name"`
	Priority       string  `json:"priority"`
	AssigneeType   *string `json:"assignee_type"`
	AssigneeID     *string `json:"assignee_id"`
	CreatorType    string  `json:"creator_type"`
	CreatorID      string  `json:"creator_id"`
	ProjectID      *string `json:"project_id"`
	ParentIssueID  *string `json:"parent_issue_id"`
	CreatedAt      *string `json:"created_at"`
	UpdatedAt      *string `json:"updated_at"`
	LastActivityAt *string `json:"last_activity_at"`
}

type wireIssueList struct {
	Issues []wireIssue `json:"issues"`
	Total  int         `json:"total"`
}

type wireAutopilot struct {
	ID                 string   `json:"id"`
	WorkspaceID        string   `json:"workspace_id"`
	Title              string   `json:"title"`
	Description        *string  `json:"description"`
	ProjectID          *string  `json:"project_id"`
	AssigneeType       string   `json:"assignee_type"`
	AssigneeID         string   `json:"assignee_id"`
	Status             string   `json:"status"`
	PauseReason        *string  `json:"pause_reason"`
	ExecutionMode      string   `json:"execution_mode"`
	IssueTitleTemplate *string  `json:"issue_title_template"`
	CreatedByType      string   `json:"created_by_type"`
	CreatedByID        string   `json:"created_by_id"`
	LastRunAt          *string  `json:"last_run_at"`
	LastRunStatus      *string  `json:"last_run_status"`
	NextRunAt          *string  `json:"next_run_at"`
	TriggerKinds       []string `json:"trigger_kinds"`
	CreatedAt          *string  `json:"created_at"`
	UpdatedAt          *string  `json:"updated_at"`
}

type wireAutopilotList struct {
	Autopilots []wireAutopilot `json:"autopilots"`
	Total      int             `json:"total"`
}

type wireAutopilotRun struct {
	ID            string  `json:"id"`
	AutopilotID   string  `json:"autopilot_id"`
	TriggerID     *string `json:"trigger_id"`
	Source        string  `json:"source"`
	Status        string  `json:"status"`
	IssueID       *string `json:"issue_id"`
	TaskID        *string `json:"task_id"`
	TriggeredAt   *string `json:"triggered_at"`
	CompletedAt   *string `json:"completed_at"`
	FailureReason *string `json:"failure_reason"`
	ReasonCode    *string `json:"reason_code"`
	CreatedAt     *string `json:"created_at"`
}

type wireAutopilotRunList struct {
	Runs  []wireAutopilotRun `json:"runs"`
	Total int                `json:"total"`
}

type wireRuntime struct {
	ID          string  `json:"id"`
	WorkspaceID string  `json:"workspace_id"`
	DaemonID    *string `json:"daemon_id"`
	Name        string  `json:"name"`
	CustomName  *string `json:"custom_name"`
	RuntimeMode string  `json:"runtime_mode"`
	Provider    string  `json:"provider"`
	Status      string  `json:"status"`
	DeviceInfo  string  `json:"device_info"`
	OwnerID     *string `json:"owner_id"`
	Visibility  string  `json:"visibility"`
	LastSeenAt  *string `json:"last_seen_at"`
	CreatedAt   *string `json:"created_at"`
	UpdatedAt   *string `json:"updated_at"`
}

type wireAgent struct {
	ID          string  `json:"id"`
	WorkspaceID string  `json:"workspace_id"`
	Name        string  `json:"name"`
	Description string  `json:"description"`
	Status      string  `json:"status"`
	RuntimeID   string  `json:"runtime_id"`
	RuntimeMode string  `json:"runtime_mode"`
	Model       string  `json:"model"`
	OwnerID     *string `json:"owner_id"`
	AvatarURL   *string `json:"avatar_url"`
	CreatedAt   *string `json:"created_at"`
	UpdatedAt   *string `json:"updated_at"`
	ArchivedAt  *string `json:"archived_at"`
}

type wireSquad struct {
	ID          string  `json:"id"`
	WorkspaceID string  `json:"workspace_id"`
	Name        string  `json:"name"`
	Description string  `json:"description"`
	HandoffMode string  `json:"handoff_mode"`
	LeaderID    string  `json:"leader_id"`
	MemberCount int     `json:"member_count"`
	CreatedAt   *string `json:"created_at"`
	UpdatedAt   *string `json:"updated_at"`
	ArchivedAt  *string `json:"archived_at"`
}

func convertWorkspaces(raw []wireWorkspace) ([]Workspace, error) {
	out := make([]Workspace, 0, len(raw))
	for _, w := range raw {
		created, err := parseTimePtr(w.CreatedAt, "workspace.created_at")
		if err != nil {
			return nil, err
		}
		updated, err := parseTimePtr(w.UpdatedAt, "workspace.updated_at")
		if err != nil {
			return nil, err
		}
		out = append(out, Workspace{
			ID:          w.ID,
			Name:        w.Name,
			Slug:        w.Slug,
			Description: deref(w.Description),
			IssuePrefix: w.IssuePrefix,
			AvatarURL:   deref(w.AvatarURL),
			CreatedAt:   created,
			UpdatedAt:   updated,
		})
	}
	return out, nil
}

func convertMembers(raw []wireMember) ([]Member, error) {
	out := make([]Member, 0, len(raw))
	for _, m := range raw {
		created, err := parseTimePtr(m.CreatedAt, "member.created_at")
		if err != nil {
			return nil, err
		}
		out = append(out, Member{
			ID:          m.ID,
			WorkspaceID: m.WorkspaceID,
			UserID:      m.UserID,
			Role:        m.Role,
			Name:        m.Name,
			Email:       m.Email,
			AvatarURL:   deref(m.AvatarURL),
			CreatedAt:   created,
		})
	}
	return out, nil
}

func convertIssues(raw []wireIssue) ([]Issue, error) {
	out := make([]Issue, 0, len(raw))
	for _, i := range raw {
		created, err := parseTimePtr(i.CreatedAt, "issue.created_at")
		if err != nil {
			return nil, fmt.Errorf("issue %s: %w", i.ID, err)
		}
		updated, err := parseTimePtr(i.UpdatedAt, "issue.updated_at")
		if err != nil {
			return nil, fmt.Errorf("issue %s: %w", i.ID, err)
		}
		lastActivity, err := parseTimePtr(i.LastActivityAt, "issue.last_activity_at")
		if err != nil {
			return nil, fmt.Errorf("issue %s: %w", i.ID, err)
		}
		out = append(out, Issue{
			ID:             i.ID,
			WorkspaceID:    i.WorkspaceID,
			Number:         i.Number,
			Identifier:     i.Identifier,
			Title:          i.Title,
			Description:    deref(i.Description),
			Status:         i.Status,
			StatusCategory: i.StatusCategory,
			StatusName:     i.StatusName,
			Priority:       i.Priority,
			AssigneeType:   deref(i.AssigneeType),
			AssigneeID:     deref(i.AssigneeID),
			CreatorType:    i.CreatorType,
			CreatorID:      i.CreatorID,
			ProjectID:      deref(i.ProjectID),
			ParentIssueID:  deref(i.ParentIssueID),
			CreatedAt:      created,
			UpdatedAt:      updated,
			LastActivityAt: lastActivity,
		})
	}
	return out, nil
}

func convertAutopilots(raw []wireAutopilot) ([]Autopilot, error) {
	out := make([]Autopilot, 0, len(raw))
	for _, a := range raw {
		lastRun, err := parseTimePtr(a.LastRunAt, "autopilot.last_run_at")
		if err != nil {
			return nil, fmt.Errorf("autopilot %s: %w", a.ID, err)
		}
		nextRun, err := parseTimePtr(a.NextRunAt, "autopilot.next_run_at")
		if err != nil {
			return nil, fmt.Errorf("autopilot %s: %w", a.ID, err)
		}
		created, err := parseTimePtr(a.CreatedAt, "autopilot.created_at")
		if err != nil {
			return nil, fmt.Errorf("autopilot %s: %w", a.ID, err)
		}
		updated, err := parseTimePtr(a.UpdatedAt, "autopilot.updated_at")
		if err != nil {
			return nil, fmt.Errorf("autopilot %s: %w", a.ID, err)
		}
		assigneeType := a.AssigneeType
		if assigneeType == "" {
			assigneeType = "agent"
		}
		out = append(out, Autopilot{
			ID:                 a.ID,
			WorkspaceID:        a.WorkspaceID,
			Title:              a.Title,
			Description:        deref(a.Description),
			ProjectID:          deref(a.ProjectID),
			AssigneeType:       assigneeType,
			AssigneeID:         a.AssigneeID,
			Status:             a.Status,
			PauseReason:        deref(a.PauseReason),
			ExecutionMode:      a.ExecutionMode,
			IssueTitleTemplate: deref(a.IssueTitleTemplate),
			CreatedByType:      a.CreatedByType,
			CreatedByID:        a.CreatedByID,
			LastRunAt:          lastRun,
			LastRunStatus:      deref(a.LastRunStatus),
			NextRunAt:          nextRun,
			TriggerKinds:       a.TriggerKinds,
			CreatedAt:          created,
			UpdatedAt:          updated,
		})
	}
	return out, nil
}

func convertAutopilotRuns(raw []wireAutopilotRun) ([]AutopilotRun, error) {
	out := make([]AutopilotRun, 0, len(raw))
	for _, r := range raw {
		triggered, err := parseTimePtr(r.TriggeredAt, "autopilot_run.triggered_at")
		if err != nil {
			return nil, fmt.Errorf("autopilot run %s: %w", r.ID, err)
		}
		completed, err := parseTimePtr(r.CompletedAt, "autopilot_run.completed_at")
		if err != nil {
			return nil, fmt.Errorf("autopilot run %s: %w", r.ID, err)
		}
		created, err := parseTimePtr(r.CreatedAt, "autopilot_run.created_at")
		if err != nil {
			return nil, fmt.Errorf("autopilot run %s: %w", r.ID, err)
		}
		out = append(out, AutopilotRun{
			ID:            r.ID,
			AutopilotID:   r.AutopilotID,
			TriggerID:     deref(r.TriggerID),
			Source:        r.Source,
			Status:        r.Status,
			IssueID:       deref(r.IssueID),
			TaskID:        deref(r.TaskID),
			FailureReason: deref(r.FailureReason),
			ReasonCode:    deref(r.ReasonCode),
			TriggeredAt:   triggered,
			CompletedAt:   completed,
			CreatedAt:     created,
		})
	}
	return out, nil
}

func convertRuntimes(raw []wireRuntime) ([]Runtime, error) {
	out := make([]Runtime, 0, len(raw))
	for _, r := range raw {
		lastSeen, err := parseTimePtr(r.LastSeenAt, "runtime.last_seen_at")
		if err != nil {
			return nil, fmt.Errorf("runtime %s: %w", r.ID, err)
		}
		created, err := parseTimePtr(r.CreatedAt, "runtime.created_at")
		if err != nil {
			return nil, fmt.Errorf("runtime %s: %w", r.ID, err)
		}
		updated, err := parseTimePtr(r.UpdatedAt, "runtime.updated_at")
		if err != nil {
			return nil, fmt.Errorf("runtime %s: %w", r.ID, err)
		}
		out = append(out, Runtime{
			ID:          r.ID,
			WorkspaceID: r.WorkspaceID,
			DaemonID:    deref(r.DaemonID),
			Name:        r.Name,
			CustomName:  deref(r.CustomName),
			RuntimeMode: r.RuntimeMode,
			Provider:    r.Provider,
			Status:      r.Status,
			DeviceInfo:  r.DeviceInfo,
			OwnerID:     deref(r.OwnerID),
			Visibility:  r.Visibility,
			LastSeenAt:  lastSeen,
			CreatedAt:   created,
			UpdatedAt:   updated,
		})
	}
	return out, nil
}

func convertAgents(raw []wireAgent) ([]Agent, error) {
	out := make([]Agent, 0, len(raw))
	for _, a := range raw {
		created, err := parseTimePtr(a.CreatedAt, "agent.created_at")
		if err != nil {
			return nil, fmt.Errorf("agent %s: %w", a.ID, err)
		}
		updated, err := parseTimePtr(a.UpdatedAt, "agent.updated_at")
		if err != nil {
			return nil, fmt.Errorf("agent %s: %w", a.ID, err)
		}
		archived, err := parseTimePtr(a.ArchivedAt, "agent.archived_at")
		if err != nil {
			return nil, fmt.Errorf("agent %s: %w", a.ID, err)
		}
		out = append(out, Agent{
			ID:          a.ID,
			WorkspaceID: a.WorkspaceID,
			Name:        a.Name,
			Description: a.Description,
			Status:      a.Status,
			RuntimeID:   a.RuntimeID,
			RuntimeMode: a.RuntimeMode,
			Model:       a.Model,
			OwnerID:     deref(a.OwnerID),
			AvatarURL:   deref(a.AvatarURL),
			CreatedAt:   created,
			UpdatedAt:   updated,
			ArchivedAt:  archived,
		})
	}
	return out, nil
}

func convertSquads(raw []wireSquad) ([]Squad, error) {
	out := make([]Squad, 0, len(raw))
	for _, s := range raw {
		created, err := parseTimePtr(s.CreatedAt, "squad.created_at")
		if err != nil {
			return nil, fmt.Errorf("squad %s: %w", s.ID, err)
		}
		updated, err := parseTimePtr(s.UpdatedAt, "squad.updated_at")
		if err != nil {
			return nil, fmt.Errorf("squad %s: %w", s.ID, err)
		}
		archived, err := parseTimePtr(s.ArchivedAt, "squad.archived_at")
		if err != nil {
			return nil, fmt.Errorf("squad %s: %w", s.ID, err)
		}
		out = append(out, Squad{
			ID:          s.ID,
			WorkspaceID: s.WorkspaceID,
			Name:        s.Name,
			Description: s.Description,
			HandoffMode: s.HandoffMode,
			LeaderID:    s.LeaderID,
			MemberCount: s.MemberCount,
			CreatedAt:   created,
			UpdatedAt:   updated,
			ArchivedAt:  archived,
		})
	}
	return out, nil
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

var timeLayouts = []string{
	time.RFC3339Nano,
	"2006-01-02T15:04:05.999999999Z0700",
	"2006-01-02 15:04:05.999999999Z07:00",
	"2006-01-02 15:04:05.999999999",
	"2006-01-02T15:04:05.999999999",
	"2006-01-02",
}

func parseTimePtr(raw *string, field string) (time.Time, error) {
	if raw == nil {
		return time.Time{}, nil
	}
	s := strings.TrimSpace(*raw)
	if s == "" {
		return time.Time{}, nil
	}
	for _, layout := range timeLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid %s timestamp %q", field, s)
}
