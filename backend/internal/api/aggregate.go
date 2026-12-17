package api

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/sarices/multica-hub/backend/internal/hub"
	"github.com/sarices/multica-hub/backend/internal/instance"
	"github.com/sarices/multica-hub/backend/internal/poller"
	"github.com/sarices/multica-hub/backend/internal/version"
)

const defaultStaleAfter = 24 * time.Hour

// dataset is a consistent view of every registered instance assembled from the
// registry, the poller cache and the version gate.
type dataset struct {
	now         time.Time
	refreshedAt time.Time
	summaries   []InstanceSummary
	summaryByID map[string]InstanceSummary
	workspaces  []Workspace
	members     []Member
	issues      []Issue
	autopilots  []Autopilot
	runs        []AutopilotRun
	runtimes    []Runtime
	agents      []Agent
	anomalies   []poller.Anomaly
}

func (h *Handler) loadDataset(ctx context.Context) (*dataset, error) {
	views, err := h.registry.List(ctx)
	if err != nil {
		return nil, err
	}
	states := h.poller.Instances()
	stateByID := make(map[string]poller.InstanceState, len(states))
	for _, state := range states {
		stateByID[state.InstanceID] = state
	}

	ds := &dataset{
		now:         h.now(),
		refreshedAt: h.poller.RefreshedAt(),
		summaries:   make([]InstanceSummary, 0, len(views)),
		summaryByID: make(map[string]InstanceSummary, len(views)),
		workspaces:  make([]Workspace, 0),
		members:     make([]Member, 0),
		issues:      make([]Issue, 0),
		autopilots:  make([]Autopilot, 0),
		runs:        make([]AutopilotRun, 0),
		runtimes:    make([]Runtime, 0),
		agents:      make([]Agent, 0),
		anomalies:   make([]poller.Anomaly, 0),
	}

	registryIDs := make(map[string]struct{}, len(views))
	for _, view := range views {
		registryIDs[view.ID] = struct{}{}
		state, hasState := stateByID[view.ID]
		var gate hub.GateRecord
		var hasGate bool
		if h.gates != nil {
			gate, hasGate = h.gates.Gate(view.ID)
		}
		summary := buildInstanceSummary(view, gate, hasGate, state, hasState)
		ds.summaries = append(ds.summaries, summary)
	}
	sort.SliceStable(ds.summaries, func(i, j int) bool {
		if ds.summaries[i].Name != ds.summaries[j].Name {
			return ds.summaries[i].Name < ds.summaries[j].Name
		}
		return ds.summaries[i].ID < ds.summaries[j].ID
	})
	for _, summary := range ds.summaries {
		ds.summaryByID[summary.ID] = summary
	}

	statusByID := make(map[string]string, len(ds.summaries))
	for _, summary := range ds.summaries {
		statusByID[summary.ID] = summary.Status
	}

	for _, summary := range ds.summaries {
		if summary.Status == "unsupported" {
			continue
		}
		state, ok := stateByID[summary.ID]
		if !ok || state.Snapshot == nil {
			continue
		}
		ds.collectInstance(state)
	}

	sortIssues(ds.issues)
	sortAutopilots(ds.autopilots)
	sortRuns(ds.runs)
	sortRuntimes(ds.runtimes)
	sortAgents(ds.agents)
	sortWorkspaces(ds.workspaces)
	sortMembers(ds.members)

	all := h.poller.Anomalies()
	for _, anomaly := range all {
		if _, ok := registryIDs[anomaly.InstanceID]; !ok {
			continue
		}
		if statusByID[anomaly.InstanceID] == "unsupported" {
			continue
		}
		ds.anomalies = append(ds.anomalies, anomaly)
	}
	return ds, nil
}

func (ds *dataset) collectInstance(state poller.InstanceState) {
	snap := state.Snapshot
	wsNames := make(map[string]string, len(snap.Workspaces))
	for _, ws := range snap.Workspaces {
		wsNames[ws.ID] = ws.Name
	}
	memberNames := make(map[string]string, len(snap.Members))
	for _, m := range snap.Members {
		name := strings.TrimSpace(m.Name)
		if name == "" {
			name = strings.TrimSpace(m.Email)
		}
		if name != "" {
			memberNames[m.UserID] = name
		}
	}
	memberCountByWorkspace := make(map[string]int, len(snap.Members))
	for _, m := range snap.Members {
		memberCountByWorkspace[m.WorkspaceID]++
	}
	agentNamesByID := make(map[string]string, len(snap.Agents))
	agentCountByRuntime := make(map[string]int, len(snap.Agents))
	agentNamesByRuntime := make(map[string][]string, len(snap.Agents))
	for _, a := range snap.Agents {
		if a.Name != "" {
			agentNamesByID[a.ID] = a.Name
		}
		if a.RuntimeID != "" {
			agentCountByRuntime[a.RuntimeID]++
			if a.Name != "" {
				agentNamesByRuntime[a.RuntimeID] = append(agentNamesByRuntime[a.RuntimeID], a.Name)
			}
		}
	}
	for runtimeID := range agentNamesByRuntime {
		sort.Strings(agentNamesByRuntime[runtimeID])
	}

	latestRunByAutopilot := make(map[string]poller.AutopilotRun, len(snap.Autopilots))
	runCountByAutopilot := make(map[string]int, len(snap.Autopilots))
	for _, run := range snap.AutopilotRuns {
		runCountByAutopilot[run.AutopilotID]++
		prev, ok := latestRunByAutopilot[run.AutopilotID]
		if !ok || run.TriggeredAt.After(prev.TriggeredAt) {
			latestRunByAutopilot[run.AutopilotID] = run
		}
	}

	instID := state.InstanceID
	instName := state.InstanceName

	for _, ws := range snap.Workspaces {
		ds.workspaces = append(ds.workspaces, Workspace{
			ID:           ws.ID,
			InstanceID:   instID,
			InstanceName: instName,
			Name:         ws.Name,
			Slug:         ws.Slug,
			Description:  ws.Description,
			IssuePrefix:  ws.IssuePrefix,
			MemberCount:  memberCountByWorkspace[ws.ID],
			CreatedAt:    ws.CreatedAt,
			UpdatedAt:    ws.UpdatedAt,
		})
	}

	for _, m := range snap.Members {
		ds.members = append(ds.members, Member{
			ID:            m.ID,
			InstanceID:    instID,
			InstanceName:  instName,
			WorkspaceID:   m.WorkspaceID,
			WorkspaceName: wsNames[m.WorkspaceID],
			UserID:        m.UserID,
			Role:          m.Role,
			Name:          m.Name,
			Email:         m.Email,
			CreatedAt:     m.CreatedAt,
		})
	}

	for _, issue := range snap.Issues {
		assigneeName := issue.AssigneeName
		if assigneeName == "" {
			switch issue.AssigneeType {
			case "member":
				assigneeName = memberNames[issue.AssigneeID]
			case "agent":
				assigneeName = agentNamesByID[issue.AssigneeID]
			}
		}
		ds.issues = append(ds.issues, Issue{
			ID:             issue.ID,
			InstanceID:     instID,
			InstanceName:   instName,
			WorkspaceID:    issue.WorkspaceID,
			WorkspaceName:  wsNames[issue.WorkspaceID],
			Identifier:     issue.Identifier,
			Title:          issue.Title,
			Description:    issue.Description,
			Status:         issue.Status,
			StatusCategory: issue.StatusCategory,
			StatusName:     issue.StatusName,
			Priority:       issue.Priority,
			AssigneeType:   issue.AssigneeType,
			AssigneeID:     issue.AssigneeID,
			AssigneeName:   assigneeName,
			ProjectID:      issue.ProjectID,
			ParentIssueID:  issue.ParentIssueID,
			CreatedAt:      issue.CreatedAt,
			UpdatedAt:      issue.UpdatedAt,
			LastActivityAt: issue.LastActivityAt,
			Stale:          isStaleIssue(issue.Status, issue.UpdatedAt, ds.now),
		})
	}

	for _, ap := range snap.Autopilots {
		assigneeName := ap.AssigneeName
		if assigneeName == "" {
			switch ap.AssigneeType {
			case "member":
				assigneeName = memberNames[ap.AssigneeID]
			case "agent":
				assigneeName = agentNamesByID[ap.AssigneeID]
			}
		}
		item := Autopilot{
			ID:             ap.ID,
			InstanceID:     instID,
			InstanceName:   instName,
			WorkspaceID:    ap.WorkspaceID,
			WorkspaceName:  wsNames[ap.WorkspaceID],
			ProjectID:      ap.ProjectID,
			Title:          ap.Title,
			Description:    ap.Description,
			Status:         ap.Status,
			PauseReason:    ap.PauseReason,
			AssigneeType:   ap.AssigneeType,
			AssigneeID:     ap.AssigneeID,
			AssigneeName:   assigneeName,
			ExecutionMode:  ap.ExecutionMode,
			LastRunAt:      ap.LastRunAt,
			LastRunStatus:  ap.LastRunStatus,
			NextRunAt:      ap.NextRunAt,
			TriggerKinds:   append([]string(nil), ap.TriggerKinds...),
			RecentRunCount: runCountByAutopilot[ap.ID],
			CreatedAt:      ap.CreatedAt,
			UpdatedAt:      ap.UpdatedAt,
		}
		if latest, ok := latestRunByAutopilot[ap.ID]; ok {
			item.LatestRunID = latest.ID
			item.LatestRunStatus = latest.Status
			item.LatestRunAt = latest.TriggeredAt
		}
		ds.autopilots = append(ds.autopilots, item)
	}

	for _, run := range snap.AutopilotRuns {
		var durationMS int64
		if !run.TriggeredAt.IsZero() && !run.CompletedAt.IsZero() && !run.CompletedAt.Before(run.TriggeredAt) {
			durationMS = run.CompletedAt.Sub(run.TriggeredAt).Milliseconds()
		}
		ds.runs = append(ds.runs, AutopilotRun{
			ID:            run.ID,
			InstanceID:    instID,
			InstanceName:  instName,
			WorkspaceID:   run.WorkspaceID,
			WorkspaceName: wsNames[run.WorkspaceID],
			AutopilotID:   run.AutopilotID,
			AutopilotName: run.AutopilotName,
			TriggerID:     run.TriggerID,
			Source:        run.Source,
			Status:        run.Status,
			IssueID:       run.IssueID,
			TaskID:        run.TaskID,
			FailureReason: run.FailureReason,
			ReasonCode:    run.ReasonCode,
			TriggeredAt:   run.TriggeredAt,
			CompletedAt:   run.CompletedAt,
			CreatedAt:     run.CreatedAt,
			DurationMS:    durationMS,
			Failed:        strings.EqualFold(strings.TrimSpace(run.Status), "failed"),
		})
	}

	for _, rt := range snap.Runtimes {
		agentNames := agentNamesByRuntime[rt.ID]
		if agentNames == nil {
			agentNames = []string{}
		}
		ds.runtimes = append(ds.runtimes, Runtime{
			ID:            rt.ID,
			InstanceID:    instID,
			InstanceName:  instName,
			WorkspaceID:   rt.WorkspaceID,
			WorkspaceName: wsNames[rt.WorkspaceID],
			Name:          rt.Name,
			CustomName:    rt.CustomName,
			Status:        rt.Status,
			Online:        strings.EqualFold(strings.TrimSpace(rt.Status), "online"),
			RuntimeMode:   rt.RuntimeMode,
			Provider:      rt.Provider,
			DaemonID:      rt.DaemonID,
			DeviceInfo:    rt.DeviceInfo,
			LastSeenAt:    rt.LastSeenAt,
			CreatedAt:     rt.CreatedAt,
			UpdatedAt:     rt.UpdatedAt,
			AgentCount:    agentCountByRuntime[rt.ID],
			AgentNames:    agentNames,
		})
	}

	for _, a := range snap.Agents {
		ds.agents = append(ds.agents, Agent{
			ID:            a.ID,
			InstanceID:    instID,
			InstanceName:  instName,
			WorkspaceID:   a.WorkspaceID,
			WorkspaceName: wsNames[a.WorkspaceID],
			Name:          a.Name,
			Description:   a.Description,
			Status:        a.Status,
			RuntimeID:     a.RuntimeID,
			RuntimeMode:   a.RuntimeMode,
			Model:         a.Model,
			CreatedAt:     a.CreatedAt,
			UpdatedAt:     a.UpdatedAt,
		})
	}
}

func buildInstanceSummary(view instance.View, gate hub.GateRecord, hasGate bool, state poller.InstanceState, hasState bool) InstanceSummary {
	summary := InstanceSummary{
		View:    view,
		Counts:  InstanceCounts{},
		Healthy: false,
	}
	status, errMsg, versionSupported, versionErr := deriveInstanceStatus(view, gate, hasGate, state, hasState)
	if hasGate && gate.Version != "" {
		summary.View.Version = gate.Version
	}
	summary.Status = status
	summary.Healthy = status == "ok"
	summary.Error = errMsg
	summary.VersionSupported = versionSupported
	summary.VersionError = versionErr
	if hasState {
		summary.FetchedAt = state.FetchedAt
		summary.AttemptedAt = state.AttemptedAt
		if status != "unsupported" {
			summary.ActiveAnomalies = len(state.Anomalies)
		}
		if status != "unsupported" && state.Snapshot != nil {
			summary.Counts = countsFromSnapshot(state.Snapshot)
		}
	}
	return summary
}

func buildOverview(ds *dataset, refreshInterval time.Duration, recentLimit int) Overview {
	issuesByStatus := map[string]int{
		"todo":        0,
		"in_progress": 0,
		"in_review":   0,
		"blocked":     0,
		"done":        0,
		"cancelled":   0,
	}
	anomaliesByType := make(map[string]int)
	kpi := KPI{}

	for _, summary := range ds.summaries {
		kpi.Instances++
		switch summary.Status {
		case "ok":
			kpi.OnlineInstances++
		case "error":
			kpi.ErrorInstances++
		case "unsupported":
			kpi.UnsupportedInstances++
		case "pending":
			kpi.PendingInstances++
		}
		counts := summary.Counts
		kpi.Workspaces += counts.Workspaces
		kpi.Members += counts.Members
		kpi.Agents += counts.Agents
		kpi.Autopilots += counts.Autopilots
		kpi.AutopilotRuns += counts.AutopilotRuns
		kpi.FailedAutopilotRuns += counts.AutopilotRunsFailed
		kpi.Runtimes += counts.Runtimes
		kpi.OnlineRuntimes += counts.RuntimesOnline
		kpi.OfflineRuntimes += counts.RuntimesOffline
	}

	for _, issue := range ds.issues {
		issuesByStatus[statusKey(issue.Status)]++
	}
	kpi.Issues = len(ds.issues)
	kpi.TodoIssues = issuesByStatus["todo"]
	kpi.InProgressIssues = issuesByStatus["in_progress"]
	kpi.InReviewIssues = issuesByStatus["in_review"]
	kpi.BlockedIssues = issuesByStatus["blocked"]
	kpi.DoneIssues = issuesByStatus["done"]
	kpi.CancelledIssues = issuesByStatus["cancelled"]

	for _, anomaly := range ds.anomalies {
		anomaliesByType[string(anomaly.Type)]++
		switch anomaly.Severity {
		case poller.SeverityError:
			kpi.ErrorAnomalies++
		case poller.SeverityWarning:
			kpi.WarningAnomalies++
		}
	}
	kpi.Anomalies = len(ds.anomalies)

	recentCount := recentLimit
	if recentCount > len(ds.issues) {
		recentCount = len(ds.issues)
	}
	recent := make([]Issue, 0, recentCount)
	if recentCount > 0 {
		recent = append(recent, ds.issues[:recentCount]...)
	}

	return Overview{
		GeneratedAt:            ds.now,
		RefreshedAt:            ds.refreshedAt,
		RefreshIntervalSeconds: int(refreshInterval.Seconds()),
		KPI:                    kpi,
		Instances:              ds.summaries,
		Anomalies:              ds.anomalies,
		AnomaliesByType:        anomaliesByType,
		IssuesByStatus:         issuesByStatus,
		RecentIssues:           recent,
	}
}

func deriveInstanceStatus(view instance.View, gate hub.GateRecord, hasGate bool, state poller.InstanceState, hasState bool) (status, errMsg string, versionSupported bool, versionErr string) {
	if hasGate {
		versionSupported = gate.Supported
		versionErr = gate.Err
		if gate.Unsupported {
			return "unsupported", gate.Err, false, versionErr
		}
		if gate.Err != "" {
			return "error", gate.Err, false, versionErr
		}
	} else {
		versionSupported = isSupportedVersion(view.Version)
	}
	if !hasState {
		return "pending", "", versionSupported, versionErr
	}
	if state.LastError != "" {
		return "error", state.LastError, versionSupported, versionErr
	}
	if state.AttemptedAt.IsZero() || state.FetchedAt.IsZero() {
		return "pending", "", versionSupported, versionErr
	}
	return "ok", "", versionSupported, versionErr
}

func isSupportedVersion(v string) bool {
	for _, supported := range version.SupportedVersions() {
		if supported == v {
			return true
		}
	}
	return false
}

func countsFromSnapshot(snap *poller.Snapshot) InstanceCounts {
	counts := InstanceCounts{
		Workspaces: len(snap.Workspaces),
		Members:    len(snap.Members),
		Agents:     len(snap.Agents),
		Issues:     len(snap.Issues),
		Autopilots: len(snap.Autopilots),
		Runtimes:   len(snap.Runtimes),
	}
	for _, issue := range snap.Issues {
		switch statusKey(issue.Status) {
		case "in_progress":
			counts.IssuesInProgress++
		case "blocked":
			counts.IssuesBlocked++
		}
	}
	for _, run := range snap.AutopilotRuns {
		counts.AutopilotRuns++
		if strings.EqualFold(strings.TrimSpace(run.Status), "failed") {
			counts.AutopilotRunsFailed++
		}
	}
	for _, ap := range snap.Autopilots {
		switch strings.ToLower(strings.TrimSpace(ap.Status)) {
		case "active":
			counts.AutopilotsActive++
		case "paused":
			counts.AutopilotsPaused++
		}
	}
	for _, rt := range snap.Runtimes {
		switch {
		case strings.EqualFold(strings.TrimSpace(rt.Status), "online"):
			counts.RuntimesOnline++
		case strings.EqualFold(strings.TrimSpace(rt.Status), "offline"):
			counts.RuntimesOffline++
		}
	}
	return counts
}

func statusKey(status string) string {
	key := strings.ToLower(strings.TrimSpace(status))
	if key == "" {
		return "unknown"
	}
	return key
}

func isStaleIssue(status string, updatedAt, now time.Time) bool {
	key := statusKey(status)
	if key != "in_progress" && key != "blocked" {
		return false
	}
	if updatedAt.IsZero() {
		return false
	}
	return now.Sub(updatedAt) > defaultStaleAfter
}

func sortIssues(items []Issue) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if !a.UpdatedAt.Equal(b.UpdatedAt) {
			if a.UpdatedAt.IsZero() {
				return false
			}
			if b.UpdatedAt.IsZero() {
				return true
			}
			return a.UpdatedAt.After(b.UpdatedAt)
		}
		if a.Identifier != b.Identifier {
			return a.Identifier < b.Identifier
		}
		return a.ID < b.ID
	})
}

func sortAutopilots(items []Autopilot) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.InstanceName != b.InstanceName {
			return a.InstanceName < b.InstanceName
		}
		if a.Title != b.Title {
			return a.Title < b.Title
		}
		return a.ID < b.ID
	})
}

func sortRuns(items []AutopilotRun) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if !a.TriggeredAt.Equal(b.TriggeredAt) {
			if a.TriggeredAt.IsZero() {
				return false
			}
			if b.TriggeredAt.IsZero() {
				return true
			}
			return a.TriggeredAt.After(b.TriggeredAt)
		}
		return a.ID < b.ID
	})
}

func sortRuntimes(items []Runtime) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.InstanceName != b.InstanceName {
			return a.InstanceName < b.InstanceName
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.ID < b.ID
	})
}

func sortAgents(items []Agent) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.InstanceName != b.InstanceName {
			return a.InstanceName < b.InstanceName
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.ID < b.ID
	})
}

func sortWorkspaces(items []Workspace) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.InstanceName != b.InstanceName {
			return a.InstanceName < b.InstanceName
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.ID < b.ID
	})
}

func sortMembers(items []Member) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.InstanceName != b.InstanceName {
			return a.InstanceName < b.InstanceName
		}
		if a.WorkspaceName != b.WorkspaceName {
			return a.WorkspaceName < b.WorkspaceName
		}
		aName, bName := memberSortName(a), memberSortName(b)
		if aName != bName {
			return aName < bName
		}
		if a.Email != b.Email {
			return a.Email < b.Email
		}
		return a.ID < b.ID
	})
}

func memberSortName(m Member) string {
	if name := strings.TrimSpace(m.Name); name != "" {
		return name
	}
	return strings.TrimSpace(m.Email)
}
