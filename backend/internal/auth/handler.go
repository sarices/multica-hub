package auth

import (
	"crypto/sha256"
	"crypto/subtle"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/sarices/multica-hub/backend/internal/httpx"
)

// Handler exposes login, logout and session status endpoints and provides the
// API authentication middleware.
type Handler struct {
	tokenHash [sha256.Size]byte
	sessions  *SessionStore
	demoMode  bool
	logger    *log.Logger
}

// NewHandler creates an auth Handler. A nil sessions store uses the default
// 30-day TTL.
func NewHandler(token string, sessions *SessionStore, demoMode bool) *Handler {
	if sessions == nil {
		sessions = NewSessionStore(SessionTTL)
	}
	return &Handler{
		tokenHash: sha256.Sum256([]byte(strings.TrimSpace(token))),
		sessions:  sessions,
		demoMode:  demoMode,
		logger:    log.Default(),
	}
}

// SetLogger overrides the logger used for internal errors.
func (h *Handler) SetLogger(logger *log.Logger) {
	if logger != nil {
		h.logger = logger
	}
}

// Register wires the auth routes onto mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/auth/login", h.handleLogin)
	mux.HandleFunc("POST /api/auth/logout", h.handleLogout)
	mux.HandleFunc("GET /api/auth/status", h.handleStatus)
}

type loginRequest struct {
	Token string `json:"token"`
}

type statusResponse struct {
	Authenticated bool `json:"authenticated"`
	DemoMode      bool `json:"demo_mode"`
}

// Middleware enforces login on /api/* in non-demo mode, except /api/health and
// /api/auth/login. Non-API requests pass through so the frontend can route to
// its login page.
func (h *Handler) Middleware(next http.Handler) http.Handler {
	if h.demoMode {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isAPIPath(r.URL.Path) || r.URL.Path == "/api/health" || r.URL.Path == "/api/auth/login" {
			next.ServeHTTP(w, r)
			return
		}
		if !h.authenticated(r) {
			httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required", nil)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isAPIPath(path string) bool {
	return path == "/api" || strings.HasPrefix(path, "/api/")
}

func (h *Handler) handleLogin(w http.ResponseWriter, r *http.Request) {
	var input loginRequest
	if status, code, message := httpx.DecodeJSON(w, r, &input); status != 0 {
		httpx.WriteError(w, status, code, message, nil)
		return
	}
	if !h.matchesToken(input.Token) {
		httpx.WriteError(w, http.StatusUnauthorized, "invalid_token", "invalid token", nil)
		return
	}
	sessionID, expires, err := h.sessions.Create()
	if err != nil {
		h.logger.Printf("create session failed: %v", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "internal server error", nil)
		return
	}
	http.SetCookie(w, h.newSessionCookie(r, sessionID, expires))
	httpx.WriteJSON(w, http.StatusOK, statusResponse{
		Authenticated: true,
		DemoMode:      h.demoMode,
	})
}

func (h *Handler) handleLogout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(SessionCookieName); err == nil {
		h.sessions.Delete(cookie.Value)
	}
	http.SetCookie(w, h.expiredSessionCookie(r))
	httpx.WriteJSON(w, http.StatusOK, statusResponse{
		Authenticated: h.demoMode,
		DemoMode:      h.demoMode,
	})
}

func (h *Handler) handleStatus(w http.ResponseWriter, r *http.Request) {
	if h.demoMode {
		httpx.WriteJSON(w, http.StatusOK, statusResponse{Authenticated: true, DemoMode: true})
		return
	}
	if !h.authenticated(r) {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required", nil)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, statusResponse{Authenticated: true, DemoMode: false})
}

func (h *Handler) matchesToken(candidate string) bool {
	candidateHash := sha256.Sum256([]byte(candidate))
	return subtle.ConstantTimeCompare(candidateHash[:], h.tokenHash[:]) == 1
}

func (h *Handler) authenticated(r *http.Request) bool {
	cookie, err := r.Cookie(SessionCookieName)
	if err != nil {
		return false
	}
	return h.sessions.Valid(cookie.Value)
}

func (h *Handler) newSessionCookie(r *http.Request, value string, expires time.Time) *http.Cookie {
	return &http.Cookie{
		Name:     SessionCookieName,
		Value:    value,
		Path:     "/",
		HttpOnly: true,
		Secure:   isHTTPS(r),
		SameSite: http.SameSiteLaxMode,
		Expires:  expires,
		MaxAge:   int(h.sessions.TTL() / time.Second),
	}
}

func (h *Handler) expiredSessionCookie(r *http.Request) *http.Cookie {
	return &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   isHTTPS(r),
		SameSite: http.SameSiteLaxMode,
		Expires:  time.Unix(0, 0),
		MaxAge:   -1,
	}
}

func isHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	proto := r.Header.Get("X-Forwarded-Proto")
	if idx := strings.IndexByte(proto, ','); idx >= 0 {
		proto = proto[:idx]
	}
	return strings.EqualFold(strings.TrimSpace(proto), "https")
}
