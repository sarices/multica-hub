package api

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/sarices/multica-hub/backend/internal/poller"
)

const (
	defaultIssueLimit = 50
	defaultRunLimit   = 50
	defaultSmallLimit = 200
	maxListLimit      = 500
)

// queryError is a validation failure for a single query parameter.
type queryError struct {
	Field   string
	Message string
}

func (e *queryError) Error() string {
	return e.Message
}

func newQueryError(field, format string, args ...any) *queryError {
	return &queryError{Field: field, Message: fmt.Sprintf(format, args...)}
}

type listQuery struct {
	limit         int
	offset        int
	instanceIDs   []string
	workspaceIDs  []string
	statuses      []string
	priorities    []string
	assigneeTypes []string
	assigneeIDs   []string
	autopilotIDs  []string
	providers     []string
	anomalyTypes  []string
	severities    []string
	subjectTypes  []string
	search        string
	from          time.Time
	to            time.Time
}

func parseListQuery(r *http.Request, defaultLimit int) (listQuery, error) {
	q := r.URL.Query()
	out := listQuery{limit: defaultLimit}

	if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			return out, newQueryError("limit", "limit must be a non-negative integer")
		}
		if n > 0 {
			if n > maxListLimit {
				n = maxListLimit
			}
			out.limit = n
		}
	}
	if raw := strings.TrimSpace(q.Get("offset")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			return out, newQueryError("offset", "offset must be a non-negative integer")
		}
		out.offset = n
	}
	out.instanceIDs = multiParam(q, "instance_id", "instance_ids")
	out.workspaceIDs = multiParam(q, "workspace_id", "workspace_ids")
	out.statuses = lowerAll(multiParam(q, "status", "statuses"))
	out.priorities = lowerAll(multiParam(q, "priority", "priorities"))
	out.assigneeTypes = lowerAll(multiParam(q, "assignee_type", "assignee_types"))
	out.assigneeIDs = multiParam(q, "assignee_id", "assignee_ids")
	out.autopilotIDs = multiParam(q, "autopilot_id", "autopilot_ids")
	out.providers = lowerAll(multiParam(q, "provider", "providers"))
	out.anomalyTypes = lowerAll(multiParam(q, "type", "types"))
	out.severities = lowerAll(multiParam(q, "severity", "severities"))
	out.subjectTypes = lowerAll(multiParam(q, "subject_type", "subject_types"))
	out.search = strings.ToLower(strings.TrimSpace(q.Get("q")))
	if raw := strings.TrimSpace(q.Get("from")); raw != "" {
		parsed, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			return out, newQueryError("from", "from must be an RFC3339 timestamp")
		}
		out.from = parsed
	}
	if raw := strings.TrimSpace(q.Get("to")); raw != "" {
		parsed, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			return out, newQueryError("to", "to must be an RFC3339 timestamp")
		}
		out.to = parsed
	}
	if !out.from.IsZero() && !out.to.IsZero() && !out.from.Before(out.to) {
		return out, newQueryError("to", "to must be after from")
	}
	return out, nil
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
	for i, v := range in {
		out[i] = strings.ToLower(v)
	}
	return out
}

func containsValue(filter []string, value string) bool {
	if len(filter) == 0 {
		return true
	}
	for _, item := range filter {
		if item == value {
			return true
		}
	}
	return false
}

func containsLower(filter []string, value string) bool {
	if len(filter) == 0 {
		return true
	}
	lower := strings.ToLower(value)
	for _, item := range filter {
		if item == lower {
			return true
		}
	}
	return false
}

func matchSearch(needle string, fields ...string) bool {
	if needle == "" {
		return true
	}
	for _, field := range fields {
		if strings.Contains(strings.ToLower(field), needle) {
			return true
		}
	}
	return false
}

func paginate[T any](items []T, offset, limit int) []T {
	if offset >= len(items) {
		return []T{}
	}
	end := offset + limit
	if end > len(items) {
		end = len(items)
	}
	return append([]T(nil), items[offset:end]...)
}

func priorityKey(priority string) string {
	key := strings.ToLower(strings.TrimSpace(priority))
	if key == "" {
		return "none"
	}
	return key
}

func filterIssues(all []Issue, query listQuery) (filtered []Issue, facets IssueFacets) {
	filtered = make([]Issue, 0, len(all))
	facets = IssueFacets{
		ByInstance: map[string]int{},
		ByStatus:   map[string]int{},
		ByPriority: map[string]int{},
	}
	for _, issue := range all {
		if !containsValue(query.instanceIDs, issue.InstanceID) {
			continue
		}
		if !containsValue(query.workspaceIDs, issue.WorkspaceID) {
			continue
		}
		if !containsLower(query.assigneeTypes, issue.AssigneeType) {
			continue
		}
		if !containsValue(query.assigneeIDs, issue.AssigneeID) {
			continue
		}
		if !matchSearch(query.search,
			issue.Identifier, issue.Title, issue.Description,
			issue.AssigneeName, issue.AssigneeID,
			issue.InstanceName, issue.WorkspaceName,
		) {
			continue
		}
		facets.ByInstance[issue.InstanceID]++
		facets.ByStatus[statusKey(issue.Status)]++
		facets.ByPriority[priorityKey(issue.Priority)]++
		if !containsLower(query.statuses, issue.Status) {
			continue
		}
		if !containsLower(query.priorities, priorityKey(issue.Priority)) {
			continue
		}
		filtered = append(filtered, issue)
	}
	return filtered, facets
}

func filterAutopilots(all []Autopilot, query listQuery) []Autopilot {
	out := make([]Autopilot, 0, len(all))
	for _, item := range all {
		if !containsValue(query.instanceIDs, item.InstanceID) {
			continue
		}
		if !containsValue(query.workspaceIDs, item.WorkspaceID) {
			continue
		}
		if !containsLower(query.statuses, item.Status) {
			continue
		}
		if !containsLower(query.assigneeTypes, item.AssigneeType) {
			continue
		}
		if !matchSearch(query.search, item.Title, item.Description, item.AssigneeName, item.ID) {
			continue
		}
		out = append(out, item)
	}
	return out
}

func filterRuns(all []AutopilotRun, query listQuery) []AutopilotRun {
	out := make([]AutopilotRun, 0, len(all))
	for _, item := range all {
		if !containsValue(query.instanceIDs, item.InstanceID) {
			continue
		}
		if !containsValue(query.workspaceIDs, item.WorkspaceID) {
			continue
		}
		if !containsValue(query.autopilotIDs, item.AutopilotID) {
			continue
		}
		if !containsLower(query.statuses, item.Status) {
			continue
		}
		if !inTimeRange(runStartedAt(item), query.from, query.to) {
			continue
		}
		if !matchSearch(query.search,
			item.AutopilotName, item.AutopilotID, item.FailureReason,
			item.ReasonCode, item.Status, item.Source, item.ID,
		) {
			continue
		}
		out = append(out, item)
	}
	return out
}

func runStartedAt(run AutopilotRun) time.Time {
	if !run.TriggeredAt.IsZero() {
		return run.TriggeredAt
	}
	return run.CreatedAt
}

func inTimeRange(startedAt, from, to time.Time) bool {
	if from.IsZero() && to.IsZero() {
		return true
	}
	if startedAt.IsZero() {
		return false
	}
	if !from.IsZero() && startedAt.Before(from) {
		return false
	}
	if !to.IsZero() && !startedAt.Before(to) {
		return false
	}
	return true
}

func filterRuntimes(all []Runtime, query listQuery) []Runtime {
	out := make([]Runtime, 0, len(all))
	for _, item := range all {
		if !containsValue(query.instanceIDs, item.InstanceID) {
			continue
		}
		if !containsValue(query.workspaceIDs, item.WorkspaceID) {
			continue
		}
		if !containsLower(query.statuses, item.Status) {
			continue
		}
		if !containsLower(query.providers, item.Provider) {
			continue
		}
		if !matchSearch(query.search, item.Name, item.CustomName, item.DeviceInfo, item.Provider, item.ID) {
			continue
		}
		out = append(out, item)
	}
	return out
}

func filterAgents(all []Agent, query listQuery) []Agent {
	out := make([]Agent, 0, len(all))
	for _, item := range all {
		if !containsValue(query.instanceIDs, item.InstanceID) {
			continue
		}
		if !containsValue(query.workspaceIDs, item.WorkspaceID) {
			continue
		}
		if !containsLower(query.statuses, item.Status) {
			continue
		}
		if !matchSearch(query.search, item.Name, item.Description, item.Model, item.ID) {
			continue
		}
		out = append(out, item)
	}
	return out
}

func filterInstances(all []InstanceSummary, query listQuery) []InstanceSummary {
	out := make([]InstanceSummary, 0, len(all))
	for _, item := range all {
		if !containsValue(query.instanceIDs, item.ID) {
			continue
		}
		if !containsLower(query.statuses, item.Status) {
			continue
		}
		if !matchSearch(query.search, item.Name, item.APIURL, item.Version, item.ID) {
			continue
		}
		out = append(out, item)
	}
	return out
}

func filterWorkspaces(all []Workspace, query listQuery) []Workspace {
	out := make([]Workspace, 0, len(all))
	for _, item := range all {
		if !containsValue(query.instanceIDs, item.InstanceID) {
			continue
		}
		if !containsValue(query.workspaceIDs, item.ID) {
			continue
		}
		if !matchSearch(query.search,
			item.Name, item.Slug, item.Description, item.IssuePrefix,
			item.ID, item.InstanceName,
		) {
			continue
		}
		out = append(out, item)
	}
	return out
}

func filterMembers(all []Member, query listQuery) []Member {
	out := make([]Member, 0, len(all))
	for _, item := range all {
		if !containsValue(query.instanceIDs, item.InstanceID) {
			continue
		}
		if !containsValue(query.workspaceIDs, item.WorkspaceID) {
			continue
		}
		if !matchSearch(query.search,
			item.Name, item.Email, item.Role, item.UserID, item.ID,
			item.WorkspaceName, item.InstanceName,
		) {
			continue
		}
		out = append(out, item)
	}
	return out
}

func filterAnomalies(all []poller.Anomaly, query listQuery) []poller.Anomaly {
	out := make([]poller.Anomaly, 0, len(all))
	for _, item := range all {
		if !containsValue(query.instanceIDs, item.InstanceID) {
			continue
		}
		if !containsValue(query.workspaceIDs, item.WorkspaceID) {
			continue
		}
		if !containsLower(query.anomalyTypes, string(item.Type)) {
			continue
		}
		if !containsLower(query.severities, string(item.Severity)) {
			continue
		}
		if !containsLower(query.subjectTypes, string(item.SubjectType)) {
			continue
		}
		if !matchSearch(query.search,
			item.Title, item.Detail, item.InstanceName, item.SubjectID,
			string(item.Type), string(item.Severity),
		) {
			continue
		}
		out = append(out, item)
	}
	return out
}
