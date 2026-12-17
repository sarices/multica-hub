package alert

import (
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/sarices/multica-hub/backend/internal/httpx"
)

const (
	defaultListLimit = 50
	maxListLimit     = 500
)

// HandlerOptions tunes the alert HTTP handler.
type HandlerOptions struct {
	Logger   *log.Logger
	DemoMode bool
}

// Handler serves alert event/incident queries and the channel test endpoint.
type Handler struct {
	service  *Service
	logger   *log.Logger
	demoMode bool
}

// NewHandler creates an alert HTTP handler.
func NewHandler(service *Service, opts HandlerOptions) *Handler {
	if opts.Logger == nil {
		opts.Logger = log.Default()
	}
	return &Handler{service: service, logger: opts.Logger, demoMode: opts.DemoMode}
}

// Register wires the alert routes.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/alerts", h.handleListEvents)
	mux.HandleFunc("GET /api/alert-incidents", h.handleListIncidents)
	mux.HandleFunc("POST /api/alerts/test", h.handleSendTest)
}

type listEventsResponse struct {
	Events   []AlertEvent   `json:"events"`
	Total    int            `json:"total"`
	Limit    int            `json:"limit"`
	Offset   int            `json:"offset"`
	Channels ChannelsStatus `json:"channels"`
}

type listIncidentsResponse struct {
	Incidents []AlertIncident `json:"incidents"`
	Total     int             `json:"total"`
	Limit     int             `json:"limit"`
	Offset    int             `json:"offset"`
}

func (h *Handler) handleListEvents(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	filter := EventFilter{
		InstanceID: strings.TrimSpace(q.Get("instance_id")),
		Kind:       strings.ToLower(strings.TrimSpace(q.Get("kind"))),
		Channel:    strings.ToLower(strings.TrimSpace(q.Get("channel"))),
		Status:     strings.ToLower(strings.TrimSpace(q.Get("status"))),
		Limit:      defaultListLimit,
	}
	fields := map[string]string{}
	if filter.Kind != "" && filter.Kind != EventTriggered && filter.Kind != EventTest {
		fields["kind"] = "must be one of triggered, test"
	}
	if filter.Channel != "" && !ValidChannel(filter.Channel) {
		fields["channel"] = "must be one of side_chat, email"
	}
	if filter.Status != "" {
		switch filter.Status {
		case DeliveryPending, DeliverySent, DeliveryFailed, DeliverySkipped:
		default:
			fields["status"] = "must be one of pending, sent, failed, skipped"
		}
	}
	if status, code, message := parsePagination(q, &filter.Limit, &filter.Offset, fields); status != 0 {
		httpx.WriteError(w, status, code, message, fields)
		return
	}
	if len(fields) > 0 {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_query", "invalid query parameters", fields)
		return
	}
	events, total, err := h.service.ListEvents(r.Context(), filter)
	if err != nil {
		h.logger.Printf("alert: list events: %v", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "internal server error", nil)
		return
	}
	if events == nil {
		events = []AlertEvent{}
	}
	httpx.WriteJSON(w, http.StatusOK, listEventsResponse{
		Events:   events,
		Total:    total,
		Limit:    filter.Limit,
		Offset:   filter.Offset,
		Channels: h.service.ChannelsStatus(),
	})
}

func (h *Handler) handleListIncidents(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	filter := IncidentFilter{
		InstanceID: strings.TrimSpace(q.Get("instance_id")),
		Type:       strings.ToLower(strings.TrimSpace(q.Get("type"))),
		Severity:   strings.ToLower(strings.TrimSpace(q.Get("severity"))),
		Limit:      defaultListLimit,
	}
	fields := map[string]string{}
	if filter.Type != "" {
		switch filter.Type {
		case "autopilot_run_failed", "runtime_offline", "task_stale":
		default:
			fields["type"] = "must be one of autopilot_run_failed, runtime_offline, task_stale"
		}
	}
	if filter.Severity != "" && filter.Severity != "error" && filter.Severity != "warning" {
		fields["severity"] = "must be one of error, warning"
	}
	if raw := strings.ToLower(strings.TrimSpace(q.Get("active"))); raw != "" {
		switch raw {
		case "true", "1":
			value := true
			filter.Active = &value
		case "false", "0":
			value := false
			filter.Active = &value
		default:
			fields["active"] = "must be true or false"
		}
	}
	if status, code, message := parsePagination(q, &filter.Limit, &filter.Offset, fields); status != 0 {
		httpx.WriteError(w, status, code, message, fields)
		return
	}
	if len(fields) > 0 {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_query", "invalid query parameters", fields)
		return
	}
	incidents, total, err := h.service.ListIncidents(r.Context(), filter)
	if err != nil {
		h.logger.Printf("alert: list incidents: %v", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "internal server error", nil)
		return
	}
	if incidents == nil {
		incidents = []AlertIncident{}
	}
	httpx.WriteJSON(w, http.StatusOK, listIncidentsResponse{
		Incidents: incidents,
		Total:     total,
		Limit:     filter.Limit,
		Offset:    filter.Offset,
	})
}

type testAlertRequest struct {
	Channels []string `json:"channels,omitempty"`
	Title    string   `json:"title,omitempty"`
	Detail   string   `json:"detail,omitempty"`
}

type testAlertResponse struct {
	OK      bool         `json:"ok"`
	Event   AlertEvent   `json:"event"`
	Results []TestResult `json:"results"`
}

func (h *Handler) handleSendTest(w http.ResponseWriter, r *http.Request) {
	if h.demoMode {
		httpx.WriteError(w, http.StatusForbidden, "alerts_test_disabled_in_demo_mode", "sending test alerts is disabled in demo mode", nil)
		return
	}
	var req testAlertRequest
	if r.ContentLength != 0 {
		if status, code, message := httpx.DecodeJSON(w, r, &req); status != 0 {
			httpx.WriteError(w, status, code, message, nil)
			return
		}
	}
	if len([]rune(req.Title)) > 200 {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "validation_failed", "request validation failed",
			map[string]string{"title": "must be at most 200 characters"})
		return
	}
	if len([]rune(req.Detail)) > 2000 {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "validation_failed", "request validation failed",
			map[string]string{"detail": "must be at most 2000 characters"})
		return
	}
	event, results, err := h.service.SendTest(r.Context(), req.Title, req.Detail, req.Channels)
	if err != nil {
		var validation *ValidationError
		if errors.As(err, &validation) {
			httpx.WriteError(w, http.StatusUnprocessableEntity, "validation_failed", "request validation failed",
				map[string]string{validation.Field: validation.Message})
			return
		}
		if errors.Is(err, ErrNoChannels) {
			httpx.WriteError(w, http.StatusConflict, "alert_channels_not_configured", "no alert channel is configured", nil)
			return
		}
		h.logger.Printf("alert: send test notification: %v", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "internal server error", nil)
		return
	}
	ok := true
	for _, result := range results {
		if result.Status != DeliverySent {
			ok = false
			break
		}
	}
	if results == nil {
		results = []TestResult{}
	}
	httpx.WriteJSON(w, http.StatusOK, testAlertResponse{OK: ok, Event: event, Results: results})
}

func parsePagination(q map[string][]string, limit, offset *int, fields map[string]string) (int, string, string) {
	if raw := strings.TrimSpace(firstQueryValue(q, "limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			fields["limit"] = "must be a non-negative integer"
		} else if n > 0 {
			if n > maxListLimit {
				n = maxListLimit
			}
			*limit = n
		}
	}
	if raw := strings.TrimSpace(firstQueryValue(q, "offset")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			fields["offset"] = "must be a non-negative integer"
		} else {
			*offset = n
		}
	}
	if len(fields) > 0 {
		return http.StatusBadRequest, "invalid_query", "invalid query parameters"
	}
	return 0, "", ""
}

func firstQueryValue(q map[string][]string, key string) string {
	values := q[key]
	if len(values) == 0 {
		return ""
	}
	return values[0]
}
