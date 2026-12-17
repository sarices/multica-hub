// Package api exposes the read-only dashboard REST API for the frontend.
package api

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/sarices/multica-hub/backend/internal/httpx"
	"github.com/sarices/multica-hub/backend/internal/hub"
	"github.com/sarices/multica-hub/backend/internal/instance"
	"github.com/sarices/multica-hub/backend/internal/poller"
)

const (
	defaultRefreshInterval = 60 * time.Second
	defaultRecentIssues    = 10
)

// Registry is the read-only subset of the instance registry needed by the API.
type Registry interface {
	List(ctx context.Context) ([]instance.View, error)
	Get(ctx context.Context, instanceID string) (*instance.View, error)
}

// CacheSource is the poller cache surface consumed by the API.
type CacheSource interface {
	Instances() []poller.InstanceState
	RefreshedAt() time.Time
	Anomalies() []poller.Anomaly
}

// GateSource exposes the latest schema version gate result per instance.
type GateSource interface {
	Gate(instanceID string) (hub.GateRecord, bool)
}

// Options tunes the read-only API handler.
type Options struct {
	Logger            *log.Logger
	Now               func() time.Time
	RefreshInterval   time.Duration
	RecentIssuesLimit int
}

// Handler serves the read-only dashboard query endpoints.
type Handler struct {
	registry          Registry
	poller            CacheSource
	gates             GateSource
	logger            *log.Logger
	now               func() time.Time
	refreshInterval   time.Duration
	recentIssuesLimit int
}

// NewHandler creates the query handler. Only GET endpoints are registered.
func NewHandler(registry Registry, cache CacheSource, gates GateSource, opts Options) *Handler {
	if opts.Logger == nil {
		opts.Logger = log.Default()
	}
	if opts.Now == nil {
		opts.Now = func() time.Time { return time.Now().UTC() }
	}
	if opts.RefreshInterval <= 0 {
		opts.RefreshInterval = defaultRefreshInterval
	}
	if opts.RecentIssuesLimit <= 0 {
		opts.RecentIssuesLimit = defaultRecentIssues
	}
	return &Handler{
		registry:          registry,
		poller:            cache,
		gates:             gates,
		logger:            opts.Logger,
		now:               opts.Now,
		refreshInterval:   opts.RefreshInterval,
		recentIssuesLimit: opts.RecentIssuesLimit,
	}
}

// Register wires all read-only API routes onto mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/overview", h.handleOverview)
	mux.HandleFunc("GET /api/instances", h.handleInstances)
	mux.HandleFunc("GET /api/instances/{id}", h.handleInstance)

	mux.HandleFunc("GET /api/workspaces", h.handleWorkspaces)
	mux.HandleFunc("GET /api/members", h.handleMembers)
	mux.HandleFunc("GET /api/search", h.handleSearch)

	mux.HandleFunc("GET /api/tasks", h.handleIssues)
	mux.HandleFunc("GET /api/tasks/export", h.handleExportIssues)
	mux.HandleFunc("GET /api/issues", h.handleIssues)

	mux.HandleFunc("GET /api/autopilots", h.handleAutopilots)
	mux.HandleFunc("GET /api/autopilots/{id}/runs", h.handleAutopilotRuns)
	mux.HandleFunc("GET /api/autopilot-runs", h.handleAutopilotRuns)
	mux.HandleFunc("GET /api/autopilot-runs/export", h.handleExportAutopilotRuns)

	mux.HandleFunc("GET /api/runtimes", h.handleRuntimes)
	mux.HandleFunc("GET /api/agents", h.handleAgents)
	mux.HandleFunc("GET /api/anomalies", h.handleAnomalies)
}

func (h *Handler) handleOverview(w http.ResponseWriter, r *http.Request) {
	ds, err := h.loadDataset(r.Context())
	if err != nil {
		h.internalError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, buildOverview(ds, h.refreshInterval, h.recentIssuesLimit))
}

func (h *Handler) handleInstances(w http.ResponseWriter, r *http.Request) {
	query, err := parseListQuery(r, defaultSmallLimit)
	if err != nil {
		h.queryError(w, err)
		return
	}
	ds, err := h.loadDataset(r.Context())
	if err != nil {
		h.internalError(w, err)
		return
	}
	filtered := filterInstances(ds.summaries, query)
	httpx.WriteJSON(w, http.StatusOK, InstancesResponse{
		RefreshedAt: ds.refreshedAt,
		Instances:   paginate(filtered, query.offset, query.limit),
		Total:       len(filtered),
		Limit:       query.limit,
		Offset:      query.offset,
	})
}

func (h *Handler) handleInstance(w http.ResponseWriter, r *http.Request) {
	ds, err := h.loadDataset(r.Context())
	if err != nil {
		h.internalError(w, err)
		return
	}
	summary, ok := ds.summaryByID[r.PathValue("id")]
	if !ok {
		httpx.WriteError(w, http.StatusNotFound, "instance_not_found", "instance not found", nil)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, summary)
}

func (h *Handler) handleWorkspaces(w http.ResponseWriter, r *http.Request) {
	query, err := parseListQuery(r, defaultSmallLimit)
	if err != nil {
		h.queryError(w, err)
		return
	}
	ds, err := h.loadDataset(r.Context())
	if err != nil {
		h.internalError(w, err)
		return
	}
	filtered := filterWorkspaces(ds.workspaces, query)
	httpx.WriteJSON(w, http.StatusOK, WorkspacesResponse{
		RefreshedAt: ds.refreshedAt,
		Workspaces:  paginate(filtered, query.offset, query.limit),
		Total:       len(filtered),
		Limit:       query.limit,
		Offset:      query.offset,
	})
}

func (h *Handler) handleMembers(w http.ResponseWriter, r *http.Request) {
	query, err := parseListQuery(r, defaultSmallLimit)
	if err != nil {
		h.queryError(w, err)
		return
	}
	ds, err := h.loadDataset(r.Context())
	if err != nil {
		h.internalError(w, err)
		return
	}
	filtered := filterMembers(ds.members, query)
	httpx.WriteJSON(w, http.StatusOK, MembersResponse{
		RefreshedAt: ds.refreshedAt,
		Members:     paginate(filtered, query.offset, query.limit),
		Total:       len(filtered),
		Limit:       query.limit,
		Offset:      query.offset,
	})
}

func (h *Handler) handleIssues(w http.ResponseWriter, r *http.Request) {
	query, err := parseListQuery(r, defaultIssueLimit)
	if err != nil {
		h.queryError(w, err)
		return
	}
	ds, err := h.loadDataset(r.Context())
	if err != nil {
		h.internalError(w, err)
		return
	}
	filtered, facets := filterIssues(ds.issues, query)
	httpx.WriteJSON(w, http.StatusOK, IssuesResponse{
		RefreshedAt: ds.refreshedAt,
		Issues:      paginate(filtered, query.offset, query.limit),
		Total:       len(filtered),
		Limit:       query.limit,
		Offset:      query.offset,
		Facets:      facets,
	})
}

func (h *Handler) handleAutopilots(w http.ResponseWriter, r *http.Request) {
	query, err := parseListQuery(r, defaultSmallLimit)
	if err != nil {
		h.queryError(w, err)
		return
	}
	ds, err := h.loadDataset(r.Context())
	if err != nil {
		h.internalError(w, err)
		return
	}
	filtered := filterAutopilots(ds.autopilots, query)
	httpx.WriteJSON(w, http.StatusOK, AutopilotsResponse{
		RefreshedAt: ds.refreshedAt,
		Autopilots:  paginate(filtered, query.offset, query.limit),
		Total:       len(filtered),
		Limit:       query.limit,
		Offset:      query.offset,
	})
}

func (h *Handler) handleAutopilotRuns(w http.ResponseWriter, r *http.Request) {
	query, err := parseListQuery(r, defaultRunLimit)
	if err != nil {
		h.queryError(w, err)
		return
	}
	if autopilotID := r.PathValue("id"); autopilotID != "" {
		query.autopilotIDs = []string{autopilotID}
	}
	ds, err := h.loadDataset(r.Context())
	if err != nil {
		h.internalError(w, err)
		return
	}
	filtered := filterRuns(ds.runs, query)
	httpx.WriteJSON(w, http.StatusOK, AutopilotRunsResponse{
		RefreshedAt: ds.refreshedAt,
		Runs:        paginate(filtered, query.offset, query.limit),
		Total:       len(filtered),
		Limit:       query.limit,
		Offset:      query.offset,
	})
}

func (h *Handler) handleRuntimes(w http.ResponseWriter, r *http.Request) {
	query, err := parseListQuery(r, defaultSmallLimit)
	if err != nil {
		h.queryError(w, err)
		return
	}
	ds, err := h.loadDataset(r.Context())
	if err != nil {
		h.internalError(w, err)
		return
	}
	filtered := filterRuntimes(ds.runtimes, query)
	httpx.WriteJSON(w, http.StatusOK, RuntimesResponse{
		RefreshedAt: ds.refreshedAt,
		Runtimes:    paginate(filtered, query.offset, query.limit),
		Total:       len(filtered),
		Limit:       query.limit,
		Offset:      query.offset,
	})
}

func (h *Handler) handleAgents(w http.ResponseWriter, r *http.Request) {
	query, err := parseListQuery(r, defaultSmallLimit)
	if err != nil {
		h.queryError(w, err)
		return
	}
	ds, err := h.loadDataset(r.Context())
	if err != nil {
		h.internalError(w, err)
		return
	}
	filtered := filterAgents(ds.agents, query)
	httpx.WriteJSON(w, http.StatusOK, AgentsResponse{
		RefreshedAt: ds.refreshedAt,
		Agents:      paginate(filtered, query.offset, query.limit),
		Total:       len(filtered),
		Limit:       query.limit,
		Offset:      query.offset,
	})
}

func (h *Handler) handleAnomalies(w http.ResponseWriter, r *http.Request) {
	query, err := parseListQuery(r, defaultSmallLimit)
	if err != nil {
		h.queryError(w, err)
		return
	}
	ds, err := h.loadDataset(r.Context())
	if err != nil {
		h.internalError(w, err)
		return
	}
	filtered := filterAnomalies(ds.anomalies, query)
	httpx.WriteJSON(w, http.StatusOK, AnomaliesResponse{
		RefreshedAt: ds.refreshedAt,
		Anomalies:   paginate(filtered, query.offset, query.limit),
		Total:       len(filtered),
		Limit:       query.limit,
		Offset:      query.offset,
	})
}

func (h *Handler) queryError(w http.ResponseWriter, err error) {
	var qerr *queryError
	if errors.As(err, &qerr) {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_query", "request query validation failed", map[string]string{
			qerr.Field: qerr.Message,
		})
		return
	}
	h.internalError(w, err)
}

func (h *Handler) internalError(w http.ResponseWriter, err error) {
	h.logger.Printf("query API request failed: %v", err)
	httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "internal server error", nil)
}
