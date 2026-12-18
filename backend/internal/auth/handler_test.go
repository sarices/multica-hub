package auth

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sarices/multica-hub/backend/internal/database"
)

const testToken = "test-auth-token"

type testServer struct {
	handler http.Handler
	auth    *Handler
	store   *SessionStore
	db      *sql.DB
}

func newTestServer(t *testing.T, demoMode bool, now func() time.Time) *testServer {
	t.Helper()

	store := NewSessionStore(SessionTTL)
	if now != nil {
		store.now = now
	}
	authHandler := NewHandler(testToken, store, demoMode)
	db, err := database.Open(filepath.Join(t.TempDir(), "hub.db"))
	if err != nil {
		t.Fatalf("database.Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(db); err != nil {
		t.Fatalf("database.Migrate: %v", err)
	}
	lockoutStore, err := NewSQLiteLockoutStore(db)
	if err != nil {
		t.Fatalf("NewSQLiteLockoutStore: %v", err)
	}
	authHandler.ConfigureLockout(LockoutOptions{Store: lockoutStore, Now: now})

	mux := http.NewServeMux()
	authHandler.Register(mux)
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	mux.HandleFunc("GET /api/overview", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"kpi":{}}`))
	})
	mux.HandleFunc("GET /api/unknown", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("<html>app</html>"))
	})

	return &testServer{
		handler: authHandler.Middleware(mux),
		auth:    authHandler,
		store:   store,
		db:      db,
	}
}

func login(t *testing.T, handler http.Handler, token string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(map[string]string{"token": token})
	if err != nil {
		t.Fatalf("marshal login body: %v", err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(string(body)))
	request.Header.Set("Content-Type", "application/json")
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func sessionCookieFrom(t *testing.T, response *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	cookies := response.Result().Cookies()
	for _, cookie := range cookies {
		if cookie.Name == SessionCookieName {
			return cookie
		}
	}
	t.Fatalf("response has no %s cookie; Set-Cookie = %v", SessionCookieName, response.Header().Values("Set-Cookie"))
	return nil
}

func requestWithCookie(handler http.Handler, method, path string, cookie *http.Cookie) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, nil)
	if cookie != nil {
		request.AddCookie(cookie)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func TestNonDemoRequiresLoginForAPIRoutes(t *testing.T) {
	server := newTestServer(t, false, nil)

	for _, tc := range []struct {
		path string
		want int
	}{
		{path: "/api/health", want: http.StatusOK},
		{path: "/api/overview", want: http.StatusUnauthorized},
		{path: "/api/instances", want: http.StatusUnauthorized},
		{path: "/api", want: http.StatusUnauthorized},
		{path: "/api/unknown", want: http.StatusUnauthorized},
		{path: "/api/auth/status", want: http.StatusUnauthorized},
		{path: "/api/auth/logout", want: http.StatusUnauthorized},
		{path: "/", want: http.StatusOK},
		{path: "/instances", want: http.StatusOK},
	} {
		response := requestWithCookie(server.handler, http.MethodGet, tc.path, nil)
		if response.Code != tc.want {
			t.Fatalf("%s: status = %d, want %d; body = %q", tc.path, response.Code, tc.want, response.Body.String())
		}
		if tc.want == http.StatusUnauthorized && !strings.Contains(response.Body.String(), `"code":"unauthorized"`) {
			t.Fatalf("%s: body = %q, want unauthorized envelope", tc.path, response.Body.String())
		}
	}
}

func TestLoginSuccessSetsCookieAndGrantsAccess(t *testing.T) {
	server := newTestServer(t, false, nil)

	loginResponse := login(t, server.handler, testToken, nil)
	if loginResponse.Code != http.StatusOK {
		t.Fatalf("login status = %d, want 200; body = %q", loginResponse.Code, loginResponse.Body.String())
	}
	cookie := sessionCookieFrom(t, loginResponse)
	if !cookie.HttpOnly {
		t.Fatal("session cookie is not HttpOnly")
	}
	if cookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("SameSite = %v, want Lax", cookie.SameSite)
	}
	if cookie.Path != "/" {
		t.Fatalf("Path = %q, want /", cookie.Path)
	}
	if cookie.Secure {
		t.Fatal("cookie Secure = true for plain HTTP request")
	}
	if cookie.MaxAge != 30*24*3600 {
		t.Fatalf("MaxAge = %d, want 30 days", cookie.MaxAge)
	}
	if cookie.Value == "" {
		t.Fatal("session cookie value is empty")
	}

	overview := requestWithCookie(server.handler, http.MethodGet, "/api/overview", cookie)
	if overview.Code != http.StatusOK {
		t.Fatalf("authorized /api/overview status = %d, want 200", overview.Code)
	}

	status := requestWithCookie(server.handler, http.MethodGet, "/api/auth/status", cookie)
	if status.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", status.Code)
	}
	var payload statusResponse
	if err := json.Unmarshal(status.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if !payload.Authenticated || payload.DemoMode {
		t.Fatalf("status payload = %+v, want authenticated true, demo false", payload)
	}

	// Login response also reports the authenticated state.
	var loginPayload statusResponse
	if err := json.Unmarshal(loginResponse.Body.Bytes(), &loginPayload); err != nil {
		t.Fatalf("decode login: %v", err)
	}
	if !loginPayload.Authenticated || loginPayload.DemoMode {
		t.Fatalf("login payload = %+v, want authenticated true, demo false", loginPayload)
	}
}

func TestLoginFailure(t *testing.T) {
	server := newTestServer(t, false, nil)

	wrong := login(t, server.handler, "wrong-token", nil)
	if wrong.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token status = %d, want 401", wrong.Code)
	}
	if !strings.Contains(wrong.Body.String(), `"code":"invalid_token"`) {
		t.Fatalf("wrong token body = %q", wrong.Body.String())
	}
	if len(wrong.Result().Cookies()) != 0 {
		t.Fatal("wrong token response must not set a cookie")
	}

	// Tokens of different lengths must also fail cleanly.
	long := login(t, server.handler, testToken+"extra", nil)
	if long.Code != http.StatusUnauthorized {
		t.Fatalf("long token status = %d, want 401", long.Code)
	}

	empty := login(t, server.handler, "", nil)
	if empty.Code != http.StatusUnauthorized {
		t.Fatalf("empty token status = %d, want 401", empty.Code)
	}

	malformed := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader("{"))
	malformedResponse := httptest.NewRecorder()
	server.handler.ServeHTTP(malformedResponse, malformed)
	if malformedResponse.Code != http.StatusBadRequest {
		t.Fatalf("malformed JSON status = %d, want 400", malformedResponse.Code)
	}
}

func TestLoginFailureAndLockAuditEventsNeverIncludeToken(t *testing.T) {
	now := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	server := newTestServer(t, false, func() time.Time { return now })
	var events []LoginAuditEvent
	server.auth.SetLoginAudit(LoginAuditFunc(func(_ context.Context, event LoginAuditEvent) error {
		events = append(events, event)
		return nil
	}))

	const attemptedToken = "sentinel-attempted-token-value"
	for i := 0; i < defaultMaxFailures; i++ {
		response := login(t, server.handler, attemptedToken, map[string]string{
			"User-Agent": "attacker-bot/1.0",
		})
		if response.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d status = %d, want 401", i+1, response.Code)
		}
	}

	failed, locked := 0, 0
	for _, event := range events {
		switch event.Action {
		case LoginAuditActionFailed:
			failed++
		case LoginAuditActionLocked:
			locked++
		default:
			t.Fatalf("unexpected audit action %q", event.Action)
		}
		if event.ClientIP == "" {
			t.Fatal("audit event missing client IP")
		}
		if event.UserAgent != "attacker-bot/1.0" {
			t.Fatalf("UserAgent = %q", event.UserAgent)
		}
		if !event.At.Equal(now) {
			t.Fatalf("At = %v, want %v", event.At, now)
		}
		if strings.Contains(event.ErrorSummary, attemptedToken) || strings.Contains(event.ErrorCode, attemptedToken) {
			t.Fatalf("audit event leaked attempted token: %+v", event)
		}
	}
	if failed != defaultMaxFailures {
		t.Fatalf("failed events = %d, want %d", failed, defaultMaxFailures)
	}
	if locked != 1 {
		t.Fatalf("locked events = %d, want 1", locked)
	}
}

func TestCookieSecureOnlyBehindHTTPS(t *testing.T) {
	server := newTestServer(t, false, nil)

	httpsLogin := login(t, server.handler, testToken, map[string]string{"X-Forwarded-Proto": "https"})
	httpsCookie := sessionCookieFrom(t, httpsLogin)
	if !httpsCookie.Secure {
		t.Fatal("cookie Secure = false with X-Forwarded-Proto: https; want true")
	}

	httpLogin := login(t, server.handler, testToken, map[string]string{"X-Forwarded-Proto": "http"})
	httpCookie := sessionCookieFrom(t, httpLogin)
	if httpCookie.Secure {
		t.Fatal("cookie Secure = true with X-Forwarded-Proto: http; want false")
	}

	// TLS requests are HTTPS even without the proxy header.
	request := httptest.NewRequest(http.MethodPost, "https://hub.example.com/api/auth/login", strings.NewReader(`{"token":"`+testToken+`"}`))
	response := httptest.NewRecorder()
	server.handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("TLS login status = %d, want 200", response.Code)
	}
	if cookie := sessionCookieFrom(t, response); !cookie.Secure {
		t.Fatal("cookie Secure = false for direct TLS request; want true")
	}
}

func TestLogoutInvalidatesSession(t *testing.T) {
	server := newTestServer(t, false, nil)
	loginResponse := login(t, server.handler, testToken, nil)
	cookie := sessionCookieFrom(t, loginResponse)

	logout := requestWithCookie(server.handler, http.MethodPost, "/api/auth/logout", cookie)
	if logout.Code != http.StatusOK {
		t.Fatalf("logout status = %d, want 200", logout.Code)
	}
	cleared := sessionCookieFrom(t, logout)
	if cleared.MaxAge >= 0 {
		t.Fatalf("logout cookie MaxAge = %d, want negative", cleared.MaxAge)
	}

	after := requestWithCookie(server.handler, http.MethodGet, "/api/overview", cookie)
	if after.Code != http.StatusUnauthorized {
		t.Fatalf("after logout status = %d, want 401", after.Code)
	}
}

func TestDemoModeBypassesAuth(t *testing.T) {
	server := newTestServer(t, true, nil)

	overview := requestWithCookie(server.handler, http.MethodGet, "/api/overview", nil)
	if overview.Code != http.StatusOK {
		t.Fatalf("demo /api/overview status = %d, want 200", overview.Code)
	}

	status := requestWithCookie(server.handler, http.MethodGet, "/api/auth/status", nil)
	if status.Code != http.StatusOK {
		t.Fatalf("demo /api/auth/status status = %d, want 200", status.Code)
	}
	var payload statusResponse
	if err := json.Unmarshal(status.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if !payload.Authenticated || !payload.DemoMode {
		t.Fatalf("demo status payload = %+v, want authenticated and demo_mode true", payload)
	}

	if got := requestWithCookie(server.handler, http.MethodGet, "/api/overview", nil).Code; got != http.StatusOK {
		t.Fatalf("demo /api/overview status = %d, want 200", got)
	}
}

func TestSessionExpiresAfterTTL(t *testing.T) {
	current := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	server := newTestServer(t, false, func() time.Time { return current })

	loginResponse := login(t, server.handler, testToken, nil)
	cookie := sessionCookieFrom(t, loginResponse)

	current = current.Add(SessionTTL - time.Second)
	if code := requestWithCookie(server.handler, http.MethodGet, "/api/overview", cookie).Code; code != http.StatusOK {
		t.Fatalf("before expiry status = %d, want 200", code)
	}

	current = current.Add(2 * time.Second)
	if code := requestWithCookie(server.handler, http.MethodGet, "/api/overview", cookie).Code; code != http.StatusUnauthorized {
		t.Fatalf("after expiry status = %d, want 401", code)
	}
}

func TestAuthRoutesRejectWrongMethods(t *testing.T) {
	server := newTestServer(t, false, nil)

	request := httptest.NewRequest(http.MethodGet, "/api/auth/login", nil)
	response := httptest.NewRecorder()
	server.handler.ServeHTTP(response, request)
	if response.Code == http.StatusOK || len(response.Result().Cookies()) != 0 {
		t.Fatalf("GET /api/auth/login must not log in: status = %d, cookies = %v", response.Code, response.Result().Cookies())
	}
}
