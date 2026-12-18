package httpapi

import (
	"encoding/json"
	"net/http"

	"github.com/sarices/multica-hub/backend/internal/httpx"
)

type Options struct {
	Version   string
	StaticDir string
	// Register optionally mounts additional API routes on the server mux.
	// Specific route patterns take precedence over the /api 404 fallback.
	Register func(mux *http.ServeMux)
}

type Server struct {
	version  string
	static   http.Handler
	register func(mux *http.ServeMux)
}

type healthResponse struct {
	Status  string `json:"status"`
	Service string `json:"service"`
}

type versionResponse struct {
	Version string `json:"version"`
}

type errorEnvelope struct {
	Error apiError `json:"error"`
}

type apiError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func New(options Options) (*Server, error) {
	static, err := newStaticHandler(options.StaticDir)
	if err != nil {
		return nil, err
	}

	version := options.Version
	if version == "" {
		version = "dev"
	}

	return &Server{
		version:  version,
		static:   static,
		register: options.Register,
	}, nil
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/health", s.handleHealth)
	mux.HandleFunc("/api/version", s.handleVersion)
	mux.HandleFunc("/api", s.handleAPINotFound)
	mux.HandleFunc("/api/", s.handleAPINotFound)

	if s.static != nil {
		mux.Handle("/", s.static)
	} else {
		mux.HandleFunc("/", s.handleMissingFrontend)
	}
	if s.register != nil {
		s.register(mux)
	}

	return httpx.SecurityHeaders()(mux)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		writeError(w, r, http.StatusMethodNotAllowed, "method_not_allowed", "only GET and HEAD are supported")
		return
	}

	writeJSON(w, r, http.StatusOK, healthResponse{
		Status:  "ok",
		Service: "multica-hub",
	})
}

func (s *Server) handleVersion(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		writeError(w, r, http.StatusMethodNotAllowed, "method_not_allowed", "only GET and HEAD are supported")
		return
	}
	writeJSON(w, r, http.StatusOK, versionResponse{Version: s.version})
}

func (s *Server) handleAPINotFound(w http.ResponseWriter, r *http.Request) {
	writeError(w, r, http.StatusNotFound, "not_found", "API endpoint not found")
}

func (s *Server) handleMissingFrontend(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		writeError(w, r, http.StatusMethodNotAllowed, "method_not_allowed", "only GET and HEAD are supported")
		return
	}

	writeError(
		w,
		r,
		http.StatusNotFound,
		"frontend_not_built",
		"frontend assets are not configured; build web/dist and set HUB_STATIC_DIR",
	)
}

func writeError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	writeJSON(w, r, status, errorEnvelope{
		Error: apiError{
			Code:    code,
			Message: message,
		},
	})
}

func writeJSON(w http.ResponseWriter, r *http.Request, status int, payload any) {
	body, err := json.Marshal(payload)
	if err != nil {
		http.Error(w, `{"error":{"code":"internal_error","message":"failed to encode response"}}`, http.StatusInternalServerError)
		return
	}
	body = append(body, '\n')

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)

	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(body)
}
