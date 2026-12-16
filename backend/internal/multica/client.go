// Package multica is a small read-only client for the Multica instance HTTP API.
// It is used by the Hub poller to collect workspaces, issues, agents, runtimes
// and autopilot run state for each registered instance.
package multica

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Client talks to a single Multica instance using an owner personal access token.
type Client struct {
	baseURL string
	token   string
	http    *http.Client
}

// New creates a client for baseURL authenticated with token.
func New(baseURL, token string) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		token:   token,
		http:    &http.Client{Timeout: 12 * time.Second},
	}
}

// ServerConfig is the subset of GET /api/config used by the Hub.
type ServerConfig struct {
	ServerVersion string `json:"server_version"`
	AllowSignup   bool   `json:"allow_signup"`
}

// Workspace is a Multica workspace.
type Workspace struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	Description string `json:"description"`
	IssuePrefix string `json:"issue_prefix"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

// Member is a workspace membership.
type Member struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspace_id"`
	UserID      string `json:"user_id"`
	Role        string `json:"role"`
	CreatedAt   string `json:"created_at"`
}

// Issue is a Multica issue/task.
type Issue struct {
	ID             string `json:"id"`
	WorkspaceID    string `json:"workspace_id"`
	Identifier     string `json:"identifier"`
	Title          string `json:"title"`
	Description    string `json:"description"`
	Status         string `json:"status"`
	StatusCategory string `json:"status_category"`
	Priority       string `json:"priority"`
	AssigneeType   string `json:"assignee_type"`
	AssigneeID     string `json:"assignee_id"`
	ProjectID      string `json:"project_id"`
	ParentIssueID  string `json:"parent_issue_id"`
	CreatedAt      string `json:"created_at"`
	UpdatedAt      string `json:"updated_at"`
	LastActivityAt string `json:"last_activity_at"`
}

// Agent is a Multica agent.
type Agent struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspace_id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Status      string `json:"status"`
	RuntimeMode string `json:"runtime_mode"`
	RuntimeID   string `json:"runtime_id"`
	Model       string `json:"model"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

// Runtime is a Multica agent runtime.
type Runtime struct {
	ID          string  `json:"id"`
	WorkspaceID string  `json:"workspace_id"`
	Name        string  `json:"name"`
	CustomName  *string `json:"custom_name"`
	Status      string  `json:"status"`
	Provider    string  `json:"provider"`
	RuntimeMode string  `json:"runtime_mode"`
	DaemonID    string  `json:"daemon_id"`
	DeviceInfo  string  `json:"device_info"`
	LastSeenAt  *string `json:"last_seen_at"`
	CreatedAt   string  `json:"created_at"`
	UpdatedAt   string  `json:"updated_at"`
}

// Autopilot is a Multica autopilot definition.
type Autopilot struct {
	ID            string  `json:"id"`
	WorkspaceID   string  `json:"workspace_id"`
	Title         string  `json:"title"`
	Description   string  `json:"description"`
	Status        string  `json:"status"`
	AssigneeType  string  `json:"assignee_type"`
	AssigneeID    string  `json:"assignee_id"`
	ExecutionMode string  `json:"execution_mode"`
	LastRunAt     *string `json:"last_run_at"`
	LastRunStatus *string `json:"last_run_status"`
	CreatedAt     string  `json:"created_at"`
	UpdatedAt     string  `json:"updated_at"`
}

// AutopilotRun is one autopilot execution record.
type AutopilotRun struct {
	ID            string  `json:"id"`
	AutopilotID   string  `json:"autopilot_id"`
	AutopilotName string  `json:"autopilot_title"`
	WorkspaceID   string  `json:"workspace_id"`
	TriggerID     string  `json:"trigger_id"`
	Source        string  `json:"source"`
	Status        string  `json:"status"`
	IssueID       *string `json:"issue_id"`
	TaskID        *string `json:"task_id"`
	TriggeredAt   string  `json:"triggered_at"`
	CompletedAt   *string `json:"completed_at"`
	FailureReason *string `json:"failure_reason"`
	ReasonCode    string  `json:"reason_code"`
	CreatedAt     string  `json:"created_at"`
}

type issuesResponse struct {
	Issues []Issue `json:"issues"`
	Total  int     `json:"total"`
}

type autopilotsResponse struct {
	Autopilots []Autopilot `json:"autopilots"`
	Total      int         `json:"total"`
}

type autopilotRunsResponse struct {
	Runs  []AutopilotRun `json:"runs"`
	Total int            `json:"total"`
}

// Config reads the unauthenticated instance configuration.
func (c *Client) Config(ctx context.Context) (*ServerConfig, error) {
	var out ServerConfig
	if err := c.get(ctx, "/api/config", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListWorkspaces returns the workspaces visible to the owner token.
func (c *Client) ListWorkspaces(ctx context.Context) ([]Workspace, error) {
	var out []Workspace
	if err := c.get(ctx, "/api/workspaces", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// ListMembers returns workspace memberships for one workspace.
func (c *Client) ListMembers(ctx context.Context, workspaceID string) ([]Member, error) {
	var out []Member
	if err := c.get(ctx, "/api/workspaces/"+url.PathEscape(workspaceID)+"/members", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// ListIssues returns issues for one workspace.
func (c *Client) ListIssues(ctx context.Context, workspaceID string) ([]Issue, int, error) {
	var out issuesResponse
	if err := c.get(ctx, "/api/issues", url.Values{"workspace_id": {workspaceID}}, &out); err != nil {
		return nil, 0, err
	}
	total := out.Total
	if total == 0 {
		total = len(out.Issues)
	}
	return out.Issues, total, nil
}

// ListAgents returns agents for one workspace.
func (c *Client) ListAgents(ctx context.Context, workspaceID string) ([]Agent, error) {
	var out []Agent
	if err := c.get(ctx, "/api/agents", url.Values{"workspace_id": {workspaceID}}, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// ListRuntimes returns runtimes for one workspace.
func (c *Client) ListRuntimes(ctx context.Context, workspaceID string) ([]Runtime, error) {
	var out []Runtime
	if err := c.get(ctx, "/api/runtimes", url.Values{"workspace_id": {workspaceID}}, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// ListAutopilots returns autopilots for one workspace.
func (c *Client) ListAutopilots(ctx context.Context, workspaceID string) ([]Autopilot, error) {
	var out autopilotsResponse
	if err := c.get(ctx, "/api/autopilots", url.Values{"workspace_id": {workspaceID}}, &out); err != nil {
		return nil, err
	}
	return out.Autopilots, nil
}

// ListAutopilotRuns returns execution records for one autopilot.
func (c *Client) ListAutopilotRuns(ctx context.Context, workspaceID, autopilotID string) ([]AutopilotRun, error) {
	var out autopilotRunsResponse
	path := "/api/autopilots/" + url.PathEscape(autopilotID) + "/runs"
	if err := c.get(ctx, path, url.Values{"workspace_id": {workspaceID}}, &out); err != nil {
		return nil, err
	}
	return out.Runs, nil
}

func (c *Client) get(ctx context.Context, path string, query url.Values, out any) error {
	target := c.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(300 * time.Millisecond):
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			return fmt.Errorf("build request: %w", err)
		}
		if c.token != "" {
			req.Header.Set("Authorization", "Bearer "+c.token)
		}
		req.Header.Set("Accept", "application/json")
		resp, err := c.http.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("request %s: %w", path, err)
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if readErr != nil {
			lastErr = fmt.Errorf("read %s: %w", path, readErr)
			continue
		}
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			if err := json.Unmarshal(body, out); err != nil {
				return fmt.Errorf("decode %s: %w", path, err)
			}
			return nil
		}
		lastErr = fmt.Errorf("%s returned HTTP %d: %s", path, resp.StatusCode, truncate(string(body), 200))
		if resp.StatusCode < 500 && resp.StatusCode != http.StatusTooManyRequests {
			return lastErr
		}
	}
	if lastErr == nil {
		lastErr = errors.New("request failed")
	}
	return lastErr
}

func truncate(value string, max int) string {
	value = strings.TrimSpace(value)
	if len(value) <= max {
		return value
	}
	return value[:max] + "..."
}
