package auth

import (
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"log"
	"math"
	"net/http"
	"net/netip"
	"strconv"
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
	lockout   *lockoutSettings
}

type lockoutSettings struct {
	store          LockoutStore
	maxFailures    int
	lockDuration   time.Duration
	failureWindow  time.Duration
	trustedProxies []netip.Prefix
	allowlist      []netip.Prefix
	now            func() time.Time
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

// ConfigureLockout enables per-IP login failure lockout. A nil Store disables
// lockout (tests that only exercise session auth leave it unconfigured); the
// server always passes the SQLite-backed store. Demo mode never enforces
// lockout because it skips login entirely.
func (h *Handler) ConfigureLockout(opts LockoutOptions) {
	if opts.Store == nil {
		h.lockout = nil
		return
	}
	if opts.MaxFailures <= 0 {
		opts.MaxFailures = defaultMaxFailures
	}
	if opts.LockDuration <= 0 {
		opts.LockDuration = defaultLockDuration
	}
	if opts.FailureWindow <= 0 {
		opts.FailureWindow = opts.LockDuration
	}
	if opts.Now == nil {
		opts.Now = func() time.Time { return time.Now().UTC() }
	}
	h.lockout = &lockoutSettings{
		store:          opts.Store,
		maxFailures:    opts.MaxFailures,
		lockDuration:   opts.LockDuration,
		failureWindow:  opts.FailureWindow,
		trustedProxies: append([]netip.Prefix(nil), opts.TrustedProxies...),
		allowlist:      append([]netip.Prefix(nil), opts.Allowlist...),
		now:            opts.Now,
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

	var lockKey string
	var lockNow time.Time
	lockEnabled := false
	if h.lockout != nil && h.lockout.store != nil && !h.demoMode {
		lockNow = h.lockout.now().UTC()
		addr := resolveClientAddr(r, h.lockout.trustedProxies)
		if !addrInPrefixes(addr, h.lockout.allowlist) {
			lockKey = lockoutKey(addr)
			lockEnabled = true
			status, err := h.lockout.store.Status(r.Context(), lockKey, lockNow)
			if err != nil {
				h.logger.Printf("auth: read login lockout failed: %v", err)
				httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "internal server error", nil)
				return
			}
			if status.Locked {
				h.writeLockedError(w, lockNow, status)
				return
			}
		}
	}

	if !h.matchesToken(input.Token) {
		if lockEnabled {
			if _, err := h.lockout.store.RecordFailure(
				r.Context(),
				lockKey,
				lockNow,
				h.lockout.maxFailures,
				h.lockout.lockDuration,
				h.lockout.failureWindow,
			); err != nil {
				h.logger.Printf("auth: record login failure failed: %v", err)
			}
		}
		httpx.WriteError(w, http.StatusUnauthorized, "invalid_token", "invalid token", nil)
		return
	}
	if lockEnabled {
		if err := h.lockout.store.Clear(r.Context(), lockKey); err != nil {
			h.logger.Printf("auth: clear login failures failed: %v", err)
		}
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

func (h *Handler) writeLockedError(w http.ResponseWriter, now time.Time, status LockoutStatus) {
	remaining := status.Remaining(now)
	seconds := int64(math.Ceil(remaining.Seconds()))
	if seconds < 1 {
		seconds = 1
	}
	w.Header().Set("Retry-After", strconv.FormatInt(seconds, 10))
	httpx.WriteError(
		w,
		http.StatusTooManyRequests,
		"login_locked",
		fmt.Sprintf("登录失败次数过多，请在 %s后重试", formatRemaining(remaining)),
		map[string]string{
			"retry_after_seconds": strconv.FormatInt(seconds, 10),
			"locked_until":        status.LockedUntil.UTC().Format(time.RFC3339),
		},
	)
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
