package instance

import (
	"context"
	"errors"
	"log"
	"net/http"

	"github.com/sarices/multica-hub/backend/internal/httpx"
)

// Handler exposes the instance registry REST API.
type Handler struct {
	service         *Service
	logger          *log.Logger
	onChange        func()
	createValidator func(ctx context.Context, input CreateInput) (string, error)
	updateValidator func(ctx context.Context, instanceID string, input UpdateInput) (string, error)
}

// NewHandler creates an instance Handler. A nil logger falls back to log.Default.
func NewHandler(service *Service, logger *log.Logger) *Handler {
	if logger == nil {
		logger = log.Default()
	}
	return &Handler{service: service, logger: logger}
}

// SetOnChange registers a callback invoked after an instance is created,
// updated, or deleted so the poller can refresh immediately.
func (h *Handler) SetOnChange(fn func()) {
	h.onChange = fn
}

// SetCreateValidator registers a version-gate callback run before a new
// instance is stored. It returns the detected version or a *VersionError.
func (h *Handler) SetCreateValidator(fn func(ctx context.Context, input CreateInput) (string, error)) {
	h.createValidator = fn
}

// SetUpdateValidator registers a version-gate callback run before an instance
// update is stored. It returns the detected version or a *VersionError.
func (h *Handler) SetUpdateValidator(fn func(ctx context.Context, instanceID string, input UpdateInput) (string, error)) {
	h.updateValidator = fn
}

func (h *Handler) notifyChange() {
	if h.onChange != nil {
		go h.onChange()
	}
}

// Register wires the instance routes onto mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/instances", h.list)
	mux.HandleFunc("POST /api/instances", h.create)
	mux.HandleFunc("GET /api/instances/{id}", h.get)
	mux.HandleFunc("PUT /api/instances/{id}", h.update)
	mux.HandleFunc("PATCH /api/instances/{id}", h.update)
	mux.HandleFunc("DELETE /api/instances/{id}", h.delete)
}

type listResponse struct {
	Instances []View `json:"instances"`
	Total     int    `json:"total"`
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	views, err := h.service.List(r.Context())
	if err != nil {
		h.writeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, listResponse{Instances: views, Total: len(views)})
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	var input CreateInput
	if status, code, message := httpx.DecodeJSON(w, r, &input); status != 0 {
		httpx.WriteError(w, status, code, message, nil)
		return
	}
	if h.createValidator != nil {
		detected, err := h.createValidator(r.Context(), input)
		if err != nil {
			h.writeError(w, err)
			return
		}
		if detected != "" {
			input.Version = detected
		}
	}
	view, err := h.service.Create(r.Context(), input)
	if err != nil {
		h.writeError(w, err)
		return
	}
	w.Header().Set("Location", "/api/instances/"+view.ID)
	httpx.WriteJSON(w, http.StatusCreated, view)
	h.notifyChange()
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	view, err := h.service.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		h.writeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
	var input UpdateInput
	if status, code, message := httpx.DecodeJSON(w, r, &input); status != 0 {
		httpx.WriteError(w, status, code, message, nil)
		return
	}
	if h.updateValidator != nil {
		detected, err := h.updateValidator(r.Context(), r.PathValue("id"), input)
		if err != nil {
			h.writeError(w, err)
			return
		}
		if detected != "" && input.Version == nil {
			input.Version = &detected
		}
	}
	view, err := h.service.Update(r.Context(), r.PathValue("id"), input)
	if err != nil {
		h.writeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
	h.notifyChange()
}

func (h *Handler) delete(w http.ResponseWriter, r *http.Request) {
	if err := h.service.Delete(r.Context(), r.PathValue("id")); err != nil {
		h.writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
	h.notifyChange()
}

func (h *Handler) writeError(w http.ResponseWriter, err error) {
	var validationErr *ValidationError
	var versionErr *VersionError
	switch {
	case errors.As(err, &validationErr):
		httpx.WriteError(w, http.StatusUnprocessableEntity, "validation_failed", "request validation failed", validationErr.Fields)
	case errors.As(err, &versionErr):
		httpx.WriteError(w, http.StatusUnprocessableEntity, versionErr.Code, versionErr.Message, nil)
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "instance_not_found", "instance not found", nil)
	case errors.Is(err, ErrNameConflict):
		httpx.WriteError(w, http.StatusConflict, "instance_name_conflict", "an instance with this name already exists", nil)
	default:
		h.logger.Printf("instance request failed: %v", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "internal server error", nil)
	}
}
