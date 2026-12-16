package multica

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

func requireWorkspaceID(op string, workspaceID string) (string, error) {
	id := strings.TrimSpace(workspaceID)
	if id == "" {
		return "", fmt.Errorf("multica: workspace id is required to %s", op)
	}
	return id, nil
}

// ListWorkspaces returns all workspaces visible to the owner PAT.
func (c *Client) ListWorkspaces(ctx context.Context) ([]Workspace, error) {
	var raw []wireWorkspace
	if err := c.get(ctx, "/api/workspaces", nil, "", &raw); err != nil {
		return nil, err
	}
	return convertWorkspaces(raw)
}

// ListMembers returns the members of one workspace.
func (c *Client) ListMembers(ctx context.Context, workspaceID string) ([]Member, error) {
	id, err := requireWorkspaceID("list members", workspaceID)
	if err != nil {
		return nil, err
	}
	var raw []wireMember
	path := "/api/workspaces/" + url.PathEscape(id) + "/members"
	if err := c.get(ctx, path, nil, "", &raw, map[string]string{
		"X-Client-Capabilities": workspaceGuestsCapability,
	}); err != nil {
		return nil, err
	}
	return convertMembers(raw)
}

// ListIssues returns one page of tasks (issues) in a workspace. Statuses
// filters by status key; empty returns every status.
func (c *Client) ListIssues(ctx context.Context, workspaceID string, opts IssueListOptions) (*IssuePage, error) {
	id, err := requireWorkspaceID("list issues", workspaceID)
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	if statuses := cleanList(opts.Statuses); len(statuses) == 1 {
		query.Set("status", statuses[0])
	} else if len(statuses) > 1 {
		query.Set("statuses", strings.Join(statuses, ","))
	}
	limit := opts.Limit
	if limit > maxIssuePageSize {
		limit = maxIssuePageSize
	}
	if limit > 0 {
		query.Set("limit", strconv.Itoa(limit))
	}
	if opts.Offset > 0 {
		query.Set("offset", strconv.Itoa(opts.Offset))
	}

	var raw wireIssueList
	if err := c.get(ctx, "/api/issues", query, id, &raw); err != nil {
		return nil, err
	}
	issues, err := convertIssues(raw.Issues)
	if err != nil {
		return nil, err
	}
	return &IssuePage{Issues: issues, Total: raw.Total}, nil
}

// ListIssuesByStatus fetches every page of issues in a workspace and groups
// them by status key.
func (c *Client) ListIssuesByStatus(ctx context.Context, workspaceID string) (map[string][]Issue, error) {
	id, err := requireWorkspaceID("list issues", workspaceID)
	if err != nil {
		return nil, err
	}
	issues, err := c.listAllIssues(ctx, id, nil)
	if err != nil {
		return nil, err
	}
	return GroupIssuesByStatus(issues), nil
}

// ListAutopilots returns all autopilot definitions in a workspace.
func (c *Client) ListAutopilots(ctx context.Context, workspaceID string) ([]Autopilot, error) {
	id, err := requireWorkspaceID("list autopilots", workspaceID)
	if err != nil {
		return nil, err
	}
	var raw wireAutopilotList
	if err := c.get(ctx, "/api/autopilots", nil, id, &raw); err != nil {
		return nil, err
	}
	return convertAutopilots(raw.Autopilots)
}

// ListAutopilotRuns returns one page of run history for an autopilot. The
// returned runs carry no workspace or autopilot title; FetchSnapshot fills
// those in when it builds a snapshot.
func (c *Client) ListAutopilotRuns(ctx context.Context, workspaceID, autopilotID string, opts AutopilotRunListOptions) (*AutopilotRunPage, error) {
	id, err := requireWorkspaceID("list autopilot runs", workspaceID)
	if err != nil {
		return nil, err
	}
	apID := strings.TrimSpace(autopilotID)
	if apID == "" {
		return nil, fmt.Errorf("multica: autopilot id is required to list autopilot runs")
	}
	query := url.Values{}
	limit := opts.Limit
	if limit > maxAutopilotRunPageSize {
		limit = maxAutopilotRunPageSize
	}
	if limit > 0 {
		query.Set("limit", strconv.Itoa(limit))
	}
	if opts.Offset > 0 {
		query.Set("offset", strconv.Itoa(opts.Offset))
	}
	path := "/api/autopilots/" + url.PathEscape(apID) + "/runs"
	var raw wireAutopilotRunList
	if err := c.get(ctx, path, query, id, &raw); err != nil {
		return nil, err
	}
	runs, err := convertAutopilotRuns(raw.Runs)
	if err != nil {
		return nil, err
	}
	return &AutopilotRunPage{Runs: runs, Total: raw.Total}, nil
}

// ListRuntimes returns the agent runtimes visible to the owner PAT in a
// workspace.
func (c *Client) ListRuntimes(ctx context.Context, workspaceID string) ([]Runtime, error) {
	id, err := requireWorkspaceID("list runtimes", workspaceID)
	if err != nil {
		return nil, err
	}
	var raw []wireRuntime
	if err := c.get(ctx, "/api/runtimes", nil, id, &raw); err != nil {
		return nil, err
	}
	return convertRuntimes(raw)
}

// ListAgents returns the active agents in a workspace.
func (c *Client) ListAgents(ctx context.Context, workspaceID string) ([]Agent, error) {
	id, err := requireWorkspaceID("list agents", workspaceID)
	if err != nil {
		return nil, err
	}
	agents, err := c.listAgents(ctx, id, false)
	if err != nil {
		return nil, err
	}
	return activeAgents(agents), nil
}

// ListSquads returns the squads in a workspace, including archived ones so
// issues assigned to an archived squad can still resolve a display name.
func (c *Client) ListSquads(ctx context.Context, workspaceID string) ([]Squad, error) {
	id, err := requireWorkspaceID("list squads", workspaceID)
	if err != nil {
		return nil, err
	}
	var raw []wireSquad
	if err := c.get(ctx, "/api/squads", nil, id, &raw); err != nil {
		return nil, err
	}
	return convertSquads(raw)
}

func (c *Client) listAgents(ctx context.Context, workspaceID string, includeArchived bool) ([]Agent, error) {
	query := url.Values{}
	if includeArchived {
		query.Set("include_archived", "true")
	}
	var raw []wireAgent
	if err := c.get(ctx, "/api/agents", query, workspaceID, &raw); err != nil {
		return nil, err
	}
	return convertAgents(raw)
}

func activeAgents(agents []Agent) []Agent {
	out := make([]Agent, 0, len(agents))
	for _, agent := range agents {
		if agent.ArchivedAt.IsZero() {
			out = append(out, agent)
		}
	}
	return out
}

func (c *Client) listAllIssues(ctx context.Context, workspaceID string, statuses []string) ([]Issue, error) {
	limit := c.issuePageSize
	offset := 0
	prevFirstID := ""
	all := make([]Issue, 0)

	for page := 0; ; page++ {
		if page >= c.maxIssuePages {
			return nil, fmt.Errorf("multica: issue pagination exceeded %d pages", c.maxIssuePages)
		}
		res, err := c.ListIssues(ctx, workspaceID, IssueListOptions{
			Statuses: statuses,
			Limit:    limit,
			Offset:   offset,
		})
		if err != nil {
			return nil, err
		}
		if len(res.Issues) == 0 {
			break
		}
		if offset > 0 && res.Issues[0].ID == prevFirstID {
			return nil, fmt.Errorf("multica: issue pagination did not advance at offset %d", offset)
		}
		prevFirstID = res.Issues[0].ID
		all = append(all, res.Issues...)
		offset += len(res.Issues)
		if res.Total > 0 && offset >= res.Total {
			break
		}
		if len(res.Issues) < limit {
			break
		}
	}
	return all, nil
}

// FetchSnapshot reads every workspace visible to the PAT and returns one flat
// snapshot of workspaces, members, issues, autopilots, recent autopilot runs,
// runtimes, and agents. A failure in any workspace aborts the snapshot so the
// poller never caches a partial view as healthy.
func (c *Client) FetchSnapshot(ctx context.Context) (*Snapshot, error) {
	workspaces, err := c.ListWorkspaces(ctx)
	if err != nil {
		return nil, err
	}
	snap := &Snapshot{
		Workspaces:    workspaces,
		Members:       make([]Member, 0),
		Issues:        make([]Issue, 0),
		Autopilots:    make([]Autopilot, 0),
		AutopilotRuns: make([]AutopilotRun, 0),
		Runtimes:      make([]Runtime, 0),
		Agents:        make([]Agent, 0),
	}

	for _, workspace := range workspaces {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := c.fetchWorkspace(ctx, workspace, snap); err != nil {
			return nil, fmt.Errorf("multica: workspace %s: %w", workspace.ID, err)
		}
	}
	return snap, nil
}

func (c *Client) fetchWorkspace(ctx context.Context, workspace Workspace, snap *Snapshot) error {
	wsID := workspace.ID

	members, err := c.ListMembers(ctx, wsID)
	if err != nil {
		return fmt.Errorf("list members: %w", err)
	}

	allAgents, err := c.listAgents(ctx, wsID, true)
	if err != nil {
		return fmt.Errorf("list agents: %w", err)
	}

	squads, err := c.ListSquads(ctx, wsID)
	if err != nil {
		return fmt.Errorf("list squads: %w", err)
	}

	runtimes, err := c.ListRuntimes(ctx, wsID)
	if err != nil {
		return fmt.Errorf("list runtimes: %w", err)
	}

	issues, err := c.listAllIssues(ctx, wsID, nil)
	if err != nil {
		return fmt.Errorf("list issues: %w", err)
	}

	autopilots, err := c.ListAutopilots(ctx, wsID)
	if err != nil {
		return fmt.Errorf("list autopilots: %w", err)
	}

	memberNames := make(map[string]string, len(members))
	for _, m := range members {
		name := strings.TrimSpace(m.Name)
		if name == "" {
			name = strings.TrimSpace(m.Email)
		}
		memberNames[m.UserID] = name
	}
	agentNames := make(map[string]string, len(allAgents))
	for _, a := range allAgents {
		agentNames[a.ID] = a.Name
	}
	squadNames := make(map[string]string, len(squads))
	for _, s := range squads {
		squadNames[s.ID] = s.Name
	}
	for i := range issues {
		if issues[i].WorkspaceID == "" {
			issues[i].WorkspaceID = wsID
		}
		if issues[i].AssigneeName != "" || issues[i].AssigneeID == "" {
			continue
		}
		switch issues[i].AssigneeType {
		case "member":
			issues[i].AssigneeName = memberNames[issues[i].AssigneeID]
		case "agent":
			issues[i].AssigneeName = agentNames[issues[i].AssigneeID]
		case "squad":
			issues[i].AssigneeName = squadNames[issues[i].AssigneeID]
		}
	}

	snap.Members = append(snap.Members, members...)
	snap.Agents = append(snap.Agents, activeAgents(allAgents)...)
	snap.Runtimes = append(snap.Runtimes, runtimes...)
	snap.Issues = append(snap.Issues, issues...)
	snap.Autopilots = append(snap.Autopilots, autopilots...)

	for _, autopilot := range autopilots {
		runs, err := c.fetchAutopilotRuns(ctx, wsID, autopilot)
		if err != nil {
			return err
		}
		snap.AutopilotRuns = append(snap.AutopilotRuns, runs...)
	}
	return nil
}

func (c *Client) fetchAutopilotRuns(ctx context.Context, workspaceID string, autopilot Autopilot) ([]AutopilotRun, error) {
	limit := maxAutopilotRunPageSize
	if c.maxAutopilotRuns > 0 && c.maxAutopilotRuns < limit {
		limit = c.maxAutopilotRuns
	}

	var cutoff time.Time
	if c.autopilotRunLookback > 0 {
		cutoff = c.now().Add(-c.autopilotRunLookback)
	}

	const maxPages = 1000
	out := make([]AutopilotRun, 0)
	offset := 0
	prevFirstID := ""

	for page := 0; ; page++ {
		if page >= maxPages {
			return nil, fmt.Errorf("autopilot %s run pagination exceeded %d pages", autopilot.ID, maxPages)
		}
		pageLimit := limit
		if c.maxAutopilotRuns > 0 {
			remaining := c.maxAutopilotRuns - len(out)
			if remaining <= 0 {
				break
			}
			if remaining < pageLimit {
				pageLimit = remaining
			}
		}

		res, err := c.ListAutopilotRuns(ctx, workspaceID, autopilot.ID, AutopilotRunListOptions{
			Limit:  pageLimit,
			Offset: offset,
		})
		if err != nil {
			return nil, fmt.Errorf("list runs for autopilot %s: %w", autopilot.ID, err)
		}
		if len(res.Runs) == 0 {
			break
		}
		if offset > 0 && res.Runs[0].ID == prevFirstID {
			return nil, fmt.Errorf("autopilot %s run pagination did not advance at offset %d", autopilot.ID, offset)
		}
		prevFirstID = res.Runs[0].ID

		oldest := time.Time{}
		for _, run := range res.Runs {
			run.WorkspaceID = workspaceID
			run.AutopilotName = autopilot.Title
			out = append(out, run)
			ts := firstNonZero(run.CreatedAt, run.TriggeredAt)
			if !ts.IsZero() && (oldest.IsZero() || ts.Before(oldest)) {
				oldest = ts
			}
		}
		offset += len(res.Runs)
		if res.Total > 0 && offset >= res.Total {
			break
		}
		if len(res.Runs) < pageLimit {
			break
		}
		if !cutoff.IsZero() && !oldest.IsZero() && oldest.Before(cutoff) {
			break
		}
		if c.maxAutopilotRuns > 0 && len(out) >= c.maxAutopilotRuns {
			break
		}
	}
	return out, nil
}

func firstNonZero(times ...time.Time) time.Time {
	for _, ts := range times {
		if !ts.IsZero() {
			return ts
		}
	}
	return time.Time{}
}

func cleanList(in []string) []string {
	out := make([]string, 0, len(in))
	for _, item := range in {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
