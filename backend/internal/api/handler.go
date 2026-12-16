// Package api exposes the read-only dashboard REST API (M1-5) on top of the
// poller cache and instance registry.
package api

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/sarices/multica-hub/backend/internal/httpx"
	"github.com/sarices/multica-hub/backend/internal/instance"
	"github.com/sarices/multica-hub/backend/internal/poller"
)

const staleTaskThreshold = 24 * time.Hour

// Registry is the subset of instance.Service used to enrich instance views.
type Registry interface {
	List(ctx context.Context) ([]instance.View, error)
}

// Handler serves dashboard queries from the poller cache.
type Handler struct {
	service  *poller.Service
	registry Registry
}

// NewHandler creates an API handler.
func NewHandler(service *poller.Service, registry Registry) *Handler {
	return &Handler{service: service, registry: registry}
}

// Register wires the API routes onto mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/overview", h.overview)
	mux.HandleFunc("GET /api/issues", h.issues)
	mux.HandleFunc("GET /api/autopilots", h.autopilots)
	mux.HandleFunc("GET /api/runtimes", h.runtimes)
	mux.HandleFunc("GET /api/anomalies", h.anomalies)
	mux.HandleFunc("GET /api/anomalies/recorded", h.recordedAnomalies)
	mux.HandleFunc("POST /api/refresh", h.refresh)
}

type instanceStatus struct {
	InstanceID          string    `json:"instance_id"`
	Name                string    `json:"name"`
	APIURL              string    `json:"api_url"`
	Version             string    `json:"version"`
	Status              string    `json:"status"`
	Error               string    `json:"error,omitempty"`
	Workspaces          int       `json:"workspaces"`
	Issues              int       `json:"issues"`
	Agents              int       `json:"agents"`
	Runtimes            int       `json:"runtimes"`
	OnlineRuntimes      int       `json:"online_runtimes"`
	Autopilots          int       `json:"autopilots"`
	AutopilotRuns       int       `json:"autopilot_runs"`
	FailedAutopilotRuns int       `json:"failed_autopilot_runs"`
	RefreshedAt         time.Time `json:"refreshed_at"`
}

type anomalyView struct {
	ID           string    `json:"id"`
	Fingerprint  string    `json:"fingerprint"`
	InstanceID   string    `json:"instance_id"`
	InstanceName string    `json:"instance_name"`
	Type         string    `json:"type"`
	Severity     string    `json:"severity"`
	Message      string    `json:"message"`
	RefType      string    `json:"ref_type,omitempty"`
	RefID        string    `json:"ref_id,omitempty"`
	DetectedAt   time.Time `json:"detected_at"`
	RecordedAt   time.Time `json:"recorded_at"`
}

type issueItem struct {
	InstanceID     string    `json:"instance_id"`
	InstanceName   string    `json:"instance_name"`
	ID             string    `json:"id"`
	Identifier     string    `json:"identifier"`
	Title          string    `json:"title"`
	Status         string    `json:"status"`
	StatusCategory string    `json:"status_category"`
	Priority       string    `json:"priority"`
	WorkspaceID    string    `json:"workspace_id"`
	UpdatedAt      time.Time `json:"updated_at"`
	Stale          bool      `json:"stale"`
}

type runtimeItem struct {
	InstanceID   string     `json:"instance_id"`
	InstanceName string     `json:"instance_name"`
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	Status       string     `json:"status"`
	Provider     string     `json:"provider"`
	RuntimeMode  string     `json:"runtime_mode"`
	Online       bool       `json:"online"`
	LastSeenAt   *time.Time `json:"last_seen_at,omitempty"`
}

type autopilotRunItem struct {
	InstanceID    string    `json:"instance_id"`
	InstanceName  string    `json:"instance_name"`
	ID            string    `json:"id"`
	AutopilotID   string    `json:"autopilot_id"`
	AutopilotName string    `json:"autopilot_name"`
	Status        string    `json:"status"`
	Failed        bool      `json:"failed"`
	FailureReason string    `json:"failure_reason,omitempty"`
	TriggeredAt   time.Time `json:"triggered_at"`
	CompletedAt   time.Time `json:"completed_at,omitempty"`
}

func (h *Handler) instancesByName() map[string]instance.View {
	out := make(map[string]instance.View)
	if h.registry == nil {
		return out
	}
	views, err := h.registry.List(context.Background())
	if err != nil {
		return out
	}
	for _, view := range views {
		out[view.ID] = view
	}
	return out
}

func (h *Handler) instanceStatuses() []instanceStatus {
	overview := h.service.Overview()
	registry := h.instancesByName()
	out := make([]instanceStatus, 0, len(overview.Instances))
	for _, item := range overview.Instances {
		meta := registry[item.InstanceID]
		status := "ok"
		if !item.Healthy || item.LastError != "" {
			status = "error"
		}
		name := item.InstanceName
		if name == "" {
			name = meta.Name
		}
		out = append(out, instanceStatus{
			InstanceID: item.InstanceID, Name: name, APIURL: meta.APIURL, Version: meta.Version,
			Status: status, Error: item.LastError,
			Workspaces: item.Workspaces, Issues: item.TasksTotal, Agents: item.Agents,
			Runtimes: item.RuntimesTotal, OnlineRuntimes: item.RuntimesOnline,
			Autopilots: item.Autopilots, AutopilotRuns: item.AutopilotRuns,
			FailedAutopilotRuns: item.AutopilotRunsFailed, RefreshedAt: item.FetchedAt,
		})
	}
	return out
}

func (h *Handler) overview(w http.ResponseWriter, r *http.Request) {
	overview := h.service.Overview()
	instances := h.instanceStatuses()
	anomalies := mapAnomalies(overview.Anomalies)
	issues := h.issueItems()
	runtimes := h.runtimeItems()
	runs := h.autopilotRunItems()
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"refreshed_at": overview.RefreshedAt,
		"generated_at": overview.GeneratedAt,
		"kpi": map[string]int{
			"instances":             overview.Summary.Instances,
			"online_instances":      countHealthy(instances),
			"workspaces":            overview.Summary.Workspaces,
			"issues":                overview.Summary.TasksTotal,
			"in_progress_issues":    overview.Summary.TasksInProgress,
			"blocked_issues":        overview.Summary.TasksBlocked,
			"agents":                overview.Summary.Agents,
			"runtimes":              overview.Summary.RuntimesTotal,
			"online_runtimes":       overview.Summary.RuntimesOnline,
			"autopilots":            overview.Summary.Autopilots,
			"autopilot_runs":        overview.Summary.AutopilotRuns,
			"failed_autopilot_runs": overview.Summary.AutopilotRunsFailed,
			"anomalies":             overview.Summary.ActiveAnomalies,
		},
		"summary":        overview.Summary,
		"instances":      instances,
		"anomalies":      anomalies,
		"issues":         issues,
		"runtimes":       runtimes,
		"autopilot_runs": runs,
	})
}

func (h *Handler) issues(w http.ResponseWriter, r *http.Request) {
	items := h.issueItems()
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"refreshed_at": h.service.RefreshedAt(),
		"issues":       items,
		"total":        len(items),
	})
}

func (h *Handler) autopilots(w http.ResponseWriter, r *http.Request) {
	items := h.autopilotRunItems()
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"refreshed_at": h.service.RefreshedAt(),
		"runs":         items,
		"total":        len(items),
	})
}

func (h *Handler) runtimes(w http.ResponseWriter, r *http.Request) {
	items := h.runtimeItems()
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"refreshed_at": h.service.RefreshedAt(),
		"runtimes":     items,
		"total":        len(items),
	})
}

func (h *Handler) anomalies(w http.ResponseWriter, r *http.Request) {
	items := mapAnomalies(h.service.Anomalies())
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"refreshed_at": h.service.RefreshedAt(),
		"anomalies":    items,
		"total":        len(items),
	})
}

func (h *Handler) recordedAnomalies(w http.ResponseWriter, r *http.Request) {
	var since time.Time
	if raw := strings.TrimSpace(r.URL.Query().Get("since")); raw != "" {
		parsed, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			httpx.WriteError(w, http.StatusUnprocessableEntity, "validation_failed", "invalid since timestamp, use RFC3339", nil)
			return
		}
		since = parsed
	}
	items, err := h.service.RecordedAnomalies(r.Context(), since)
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to list recorded anomalies", nil)
		return
	}
	views := make([]anomalyView, 0, len(items))
	for _, item := range items {
		views = append(views, toAnomalyView(item))
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"anomalies": views, "total": len(views)})
}

func (h *Handler) refresh(w http.ResponseWriter, r *http.Request) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = h.service.Refresh(ctx)
	}()
	httpx.WriteJSON(w, http.StatusAccepted, map[string]bool{"accepted": true})
}

func (h *Handler) issueItems() []issueItem {
	states := h.service.Instances()
	now := time.Now().UTC()
	out := make([]issueItem, 0)
	for _, state := range states {
		if state.Snapshot == nil {
			continue
		}
		staleAnomalies := make(map[string]bool)
		for _, anomaly := range state.Anomalies {
			if anomaly.Type == poller.AnomalyTaskStale {
				staleAnomalies[anomaly.SubjectID] = true
			}
		}
		for _, issue := range state.Snapshot.Issues {
			updated := firstNonZero(issue.LastActivityAt, issue.UpdatedAt, issue.CreatedAt)
			status := strings.ToLower(strings.TrimSpace(issue.Status))
			stale := staleAnomalies[issue.ID] || ((status == "in_progress" || status == "blocked") && !updated.IsZero() && now.Sub(updated) > staleTaskThreshold)
			out = append(out, issueItem{
				InstanceID: state.InstanceID, InstanceName: state.InstanceName,
				ID: issue.ID, Identifier: issue.Identifier, Title: issue.Title,
				Status: issue.Status, StatusCategory: status, Priority: issue.Priority,
				WorkspaceID: issue.WorkspaceID, UpdatedAt: updated, Stale: stale,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].InstanceName != out[j].InstanceName {
			return out[i].InstanceName < out[j].InstanceName
		}
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out
}

func (h *Handler) runtimeItems() []runtimeItem {
	states := h.service.Instances()
	out := make([]runtimeItem, 0)
	for _, state := range states {
		if state.Snapshot == nil {
			continue
		}
		for _, rt := range state.Snapshot.Runtimes {
			var seen *time.Time
			if !rt.LastSeenAt.IsZero() {
				t := rt.LastSeenAt
				seen = &t
			}
			out = append(out, runtimeItem{
				InstanceID: state.InstanceID, InstanceName: state.InstanceName,
				ID: rt.ID, Name: rt.Name, Status: rt.Status, Provider: rt.Provider,
				RuntimeMode: rt.RuntimeMode, Online: strings.EqualFold(strings.TrimSpace(rt.Status), "online"),
				LastSeenAt: seen,
			})
		}
	}
	return out
}

func (h *Handler) autopilotRunItems() []autopilotRunItem {
	states := h.service.Instances()
	out := make([]autopilotRunItem, 0)
	for _, state := range states {
		if state.Snapshot == nil {
			continue
		}
		for _, run := range state.Snapshot.AutopilotRuns {
			out = append(out, autopilotRunItem{
				InstanceID: state.InstanceID, InstanceName: state.InstanceName,
				ID: run.ID, AutopilotID: run.AutopilotID, AutopilotName: run.AutopilotName,
				Status: run.Status, Failed: strings.EqualFold(strings.TrimSpace(run.Status), "failed"),
				FailureReason: run.FailureReason, TriggeredAt: run.TriggeredAt, CompletedAt: run.CompletedAt,
			})
		}
	}
	return out
}

func mapAnomalies(items []poller.Anomaly) []anomalyView {
	out := make([]anomalyView, 0, len(items))
	for _, item := range items {
		out = append(out, toAnomalyView(item))
	}
	return out
}

func toAnomalyView(item poller.Anomaly) anomalyView {
	severity := "warning"
	if item.Severity == poller.SeverityError {
		severity = "critical"
	}
	message := item.Title
	if item.Detail != "" {
		message += "：" + item.Detail
	}
	return anomalyView{
		ID: item.ID, Fingerprint: item.Fingerprint,
		InstanceID: item.InstanceID, InstanceName: item.InstanceName,
		Type: string(item.Type), Severity: severity, Message: message,
		RefType: string(item.SubjectType), RefID: item.SubjectID,
		DetectedAt: item.DetectedAt, RecordedAt: item.RecordedAt,
	}
}

func countHealthy(instances []instanceStatus) int {
	count := 0
	for _, inst := range instances {
		if inst.Status == "ok" {
			count++
		}
	}
	return count
}

func firstNonZero(values ...time.Time) time.Time {
	for _, value := range values {
		if !value.IsZero() {
			return value
		}
	}
	return time.Time{}
}
