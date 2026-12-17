package auth

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sarices/multica-hub/backend/internal/database"
)

type lockoutTestServer struct {
	handler http.Handler
	auth    *Handler
	db      *sql.DB
}

type lockoutErrorEnvelope struct {
	Error struct {
		Code    string            `json:"code"`
		Message string            `json:"message"`
		Fields  map[string]string `json:"fields"`
	} `json:"error"`
}

func openAuthTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := database.Open(filepath.Join(t.TempDir(), "hub.db"))
	if err != nil {
		t.Fatalf("database.Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(db); err != nil {
		t.Fatalf("database.Migrate: %v", err)
	}
	return db
}

func newLockoutServer(
	t *testing.T,
	db *sql.DB,
	demoMode bool,
	now func() time.Time,
	configure func(*LockoutOptions),
) *lockoutTestServer {
	t.Helper()
	if db == nil {
		db = openAuthTestDB(t)
	}
	sessions := NewSessionStore(SessionTTL)
	if now != nil {
		sessions.now = now
	}
	h := NewHandler(testToken, sessions, demoMode)
	if configure == nil {
		configure = func(*LockoutOptions) {}
	}
	lockoutStore, err := NewSQLiteLockoutStore(db)
	if err != nil {
		t.Fatalf("NewSQLiteLockoutStore: %v", err)
	}
	opts := LockoutOptions{Store: lockoutStore, Now: now}
	configure(&opts)
	h.ConfigureLockout(opts)

	mux := http.NewServeMux()
	h.Register(mux)
	mux.HandleFunc("GET /api/overview", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	return &lockoutTestServer{handler: h.Middleware(mux), auth: h, db: db}
}

func loginFrom(
	t *testing.T,
	handler http.Handler,
	token string,
	remoteAddr string,
	headers map[string]string,
) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(map[string]string{"token": token})
	if err != nil {
		t.Fatalf("marshal login body: %v", err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(string(body)))
	request.Header.Set("Content-Type", "application/json")
	if remoteAddr != "" {
		request.RemoteAddr = remoteAddr
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func decodeLockoutError(t *testing.T, response *httptest.ResponseRecorder) lockoutErrorEnvelope {
	t.Helper()
	var payload lockoutErrorEnvelope
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode error body %q: %v", response.Body.String(), err)
	}
	return payload
}

func TestLoginLockoutAfterFiveFailures(t *testing.T) {
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	server := newLockoutServer(t, nil, false, func() time.Time { return now }, nil)
	const ip = "203.0.113.10:4000"

	for i := 1; i <= 5; i++ {
		response := loginFrom(t, server.handler, "wrong-token", ip, nil)
		if response.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d status = %d, want 401; body = %q", i, response.Code, response.Body.String())
		}
		if !strings.Contains(response.Body.String(), `"code":"invalid_token"`) {
			t.Fatalf("attempt %d body = %q, want invalid_token", i, response.Body.String())
		}
	}

	locked := loginFrom(t, server.handler, testToken, ip, nil)
	if locked.Code != http.StatusTooManyRequests {
		t.Fatalf("6th attempt status = %d, want 429; body = %q", locked.Code, locked.Body.String())
	}
	if got := locked.Header().Get("Retry-After"); got != "900" {
		t.Fatalf("Retry-After = %q, want 900", got)
	}
	payload := decodeLockoutError(t, locked)
	if payload.Error.Code != "login_locked" {
		t.Fatalf("error.code = %q, want login_locked", payload.Error.Code)
	}
	if !strings.Contains(payload.Error.Message, "请在 15 分钟后重试") {
		t.Fatalf("lock message = %q, want remaining time 15 分钟", payload.Error.Message)
	}
	if payload.Error.Fields["retry_after_seconds"] != "900" {
		t.Fatalf("fields.retry_after_seconds = %q, want 900", payload.Error.Fields["retry_after_seconds"])
	}
	if payload.Error.Fields["locked_until"] != "2026-12-17T10:15:00Z" {
		t.Fatalf("fields.locked_until = %q", payload.Error.Fields["locked_until"])
	}
	if len(locked.Result().Cookies()) != 0 {
		t.Fatal("locked login response must not set a cookie")
	}

	// Wrong tokens during the lock are rejected the same way.
	wrongDuringLock := loginFrom(t, server.handler, "wrong-again", ip, nil)
	if wrongDuringLock.Code != http.StatusTooManyRequests {
		t.Fatalf("wrong token during lock status = %d, want 429", wrongDuringLock.Code)
	}
}

func TestLockoutRejectsCorrectTokenUntilExpiry(t *testing.T) {
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	server := newLockoutServer(t, nil, false, func() time.Time { return now }, nil)
	const ip = "203.0.113.11:4000"

	for i := 0; i < 5; i++ {
		if code := loginFrom(t, server.handler, "wrong-token", ip, nil).Code; code != http.StatusUnauthorized {
			t.Fatalf("failure %d status = %d, want 401", i+1, code)
		}
	}

	now = now.Add(14*time.Minute + 30*time.Second)
	during := loginFrom(t, server.handler, testToken, ip, nil)
	if during.Code != http.StatusTooManyRequests {
		t.Fatalf("correct token 30s before expiry status = %d, want 429", during.Code)
	}
	payload := decodeLockoutError(t, during)
	if !strings.Contains(payload.Error.Message, "请在 30 秒后重试") {
		t.Fatalf("message = %q, want remaining 30 秒", payload.Error.Message)
	}
	if got := during.Header().Get("Retry-After"); got != "30" {
		t.Fatalf("Retry-After = %q, want 30", got)
	}
	if payload.Error.Fields["retry_after_seconds"] != "30" {
		t.Fatalf("fields.retry_after_seconds = %q, want 30", payload.Error.Fields["retry_after_seconds"])
	}

	now = now.Add(29 * time.Second)
	if code := loginFrom(t, server.handler, testToken, ip, nil).Code; code != http.StatusTooManyRequests {
		t.Fatalf("correct token 1s before expiry status = %d, want 429", code)
	}

	now = now.Add(time.Second)
	recovered := loginFrom(t, server.handler, testToken, ip, nil)
	if recovered.Code != http.StatusOK {
		t.Fatalf("correct token after expiry status = %d, want 200; body = %q", recovered.Code, recovered.Body.String())
	}
	if cookie := sessionCookieFrom(t, recovered); cookie.Value == "" {
		t.Fatal("recovered login did not set a session cookie")
	}
}

func TestLockoutExpiredLockResetsFailureCount(t *testing.T) {
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	server := newLockoutServer(t, nil, false, func() time.Time { return now }, nil)
	const ip = "203.0.113.12:4000"

	for i := 0; i < 5; i++ {
		loginFrom(t, server.handler, "wrong-token", ip, nil)
	}
	now = now.Add(15 * time.Minute)
	// One failure after the expired lock starts a fresh count, so it must not
	// immediately lock again.
	first := loginFrom(t, server.handler, "wrong-token", ip, nil)
	if first.Code != http.StatusUnauthorized {
		t.Fatalf("first failure after expiry status = %d, want 401", first.Code)
	}
	for i := 0; i < 3; i++ {
		if code := loginFrom(t, server.handler, "wrong-token", ip, nil).Code; code != http.StatusUnauthorized {
			t.Fatalf("fresh failure %d status = %d, want 401", i+2, code)
		}
	}
	fifth := loginFrom(t, server.handler, "wrong-token", ip, nil)
	if fifth.Code != http.StatusUnauthorized {
		t.Fatalf("fifth fresh failure status = %d, want 401", fifth.Code)
	}
	if code := loginFrom(t, server.handler, testToken, ip, nil).Code; code != http.StatusTooManyRequests {
		t.Fatalf("login after fifth fresh failure status = %d, want 429", code)
	}
}

func TestSuccessfulLoginResetsFailureCount(t *testing.T) {
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	server := newLockoutServer(t, nil, false, func() time.Time { return now }, nil)
	const ip = "203.0.113.13:4000"

	for i := 0; i < 4; i++ {
		if code := loginFrom(t, server.handler, "wrong-token", ip, nil).Code; code != http.StatusUnauthorized {
			t.Fatalf("pre-success failure %d status = %d, want 401", i+1, code)
		}
	}
	if code := loginFrom(t, server.handler, testToken, ip, nil).Code; code != http.StatusOK {
		t.Fatalf("successful login status = %d, want 200", code)
	}
	for i := 0; i < 5; i++ {
		if code := loginFrom(t, server.handler, "wrong-token", ip, nil).Code; code != http.StatusUnauthorized {
			t.Fatalf("post-reset failure %d status = %d, want 401", i+1, code)
		}
	}
	if code := loginFrom(t, server.handler, testToken, ip, nil).Code; code != http.StatusTooManyRequests {
		t.Fatalf("login after five post-reset failures status = %d, want 429", code)
	}
}

func TestLockoutPerIPAndSameIPDifferentPorts(t *testing.T) {
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	server := newLockoutServer(t, nil, false, func() time.Time { return now }, nil)

	for i := 0; i < 5; i++ {
		loginFrom(t, server.handler, "wrong-token", "203.0.113.20:4000", nil)
	}
	if code := loginFrom(t, server.handler, testToken, "203.0.113.20:5555", nil).Code; code != http.StatusTooManyRequests {
		t.Fatalf("same IP different port status = %d, want 429", code)
	}
	if code := loginFrom(t, server.handler, testToken, "203.0.113.21:4000", nil).Code; code != http.StatusOK {
		t.Fatalf("different IP status = %d, want 200", code)
	}
}

func TestLockoutPersistsAcrossRestart(t *testing.T) {
	db := openAuthTestDB(t)
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	first := newLockoutServer(t, db, false, clock, nil)
	const ip = "203.0.113.30:4000"
	for i := 0; i < 5; i++ {
		loginFrom(t, first.handler, "wrong-token", ip, nil)
	}

	// A new handler/store over the same SQLite database simulates a restart.
	second := newLockoutServer(t, db, false, clock, nil)
	response := loginFrom(t, second.handler, testToken, ip, nil)
	if response.Code != http.StatusTooManyRequests {
		t.Fatalf("login after restart status = %d, want 429; body = %q", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), `"code":"login_locked"`) {
		t.Fatalf("body = %q, want login_locked", response.Body.String())
	}
}

func TestLockoutIgnoresSpoofedForwardedForWithoutTrustedProxy(t *testing.T) {
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	server := newLockoutServer(t, nil, false, func() time.Time { return now }, nil)
	const peer = "198.51.100.7:1234"

	for i := 1; i <= 5; i++ {
		headers := map[string]string{"X-Forwarded-For": "203.0.113." + strconv.Itoa(i)}
		if code := loginFrom(t, server.handler, "wrong-token", peer, headers).Code; code != http.StatusUnauthorized {
			t.Fatalf("failure %d status = %d, want 401", i, code)
		}
	}
	spoofed := loginFrom(t, server.handler, testToken, peer, map[string]string{
		"X-Forwarded-For": "203.0.113.200",
	})
	if spoofed.Code != http.StatusTooManyRequests {
		t.Fatalf("spoofed X-Forwarded-For bypassed lock: status = %d, want 429", spoofed.Code)
	}
}

func TestLockoutUsesTrustedProxyClientIP(t *testing.T) {
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	trusted := []netip.Prefix{netip.MustParsePrefix("198.51.100.0/24")}
	server := newLockoutServer(t, nil, false, func() time.Time { return now }, func(opts *LockoutOptions) {
		opts.TrustedProxies = trusted
	})
	const proxyPeer = "198.51.100.5:5000"

	for i := 0; i < 5; i++ {
		headers := map[string]string{"X-Forwarded-For": "203.0.113.40"}
		if code := loginFrom(t, server.handler, "wrong-token", proxyPeer, headers).Code; code != http.StatusUnauthorized {
			t.Fatalf("failure %d status = %d, want 401", i+1, code)
		}
	}
	// Spoofing a different leftmost address while the proxy appends the real
	// client must not bypass the lock.
	spoofedChain := loginFrom(t, server.handler, testToken, proxyPeer, map[string]string{
		"X-Forwarded-For": "6.6.6.6, 203.0.113.40",
	})
	if spoofedChain.Code != http.StatusTooManyRequests {
		t.Fatalf("spoofed leftmost X-Forwarded-For status = %d, want 429", spoofedChain.Code)
	}
	// A trusted proxy hop to the right still resolves to the same client.
	withTrustedHop := loginFrom(t, server.handler, testToken, proxyPeer, map[string]string{
		"X-Forwarded-For": "203.0.113.40, 198.51.100.6",
	})
	if withTrustedHop.Code != http.StatusTooManyRequests {
		t.Fatalf("trusted hop X-Forwarded-For status = %d, want 429", withTrustedHop.Code)
	}
	// Another real client behind the same proxy is unaffected.
	otherClient := loginFrom(t, server.handler, testToken, proxyPeer, map[string]string{
		"X-Forwarded-For": "203.0.113.41",
	})
	if otherClient.Code != http.StatusOK {
		t.Fatalf("other client behind same proxy status = %d, want 200", otherClient.Code)
	}
}

func TestLockoutIPv6UsesSlash64Bucket(t *testing.T) {
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	server := newLockoutServer(t, nil, false, func() time.Time { return now }, nil)
	for i := 0; i < 5; i++ {
		loginFrom(t, server.handler, "wrong-token", "[2001:db8:1:2::10]:4000", nil)
	}
	if code := loginFrom(t, server.handler, testToken, "[2001:db8:1:2::20]:4000", nil).Code; code != http.StatusTooManyRequests {
		t.Fatalf("rotated IPv6 in same /64 status = %d, want 429", code)
	}
	if code := loginFrom(t, server.handler, testToken, "[2001:db8:1:3::10]:4000", nil).Code; code != http.StatusOK {
		t.Fatalf("different IPv6 /64 status = %d, want 200", code)
	}
}

func TestLockoutAllowlistExemptsAdminIP(t *testing.T) {
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	// Allowlisted IP: never locks, even after repeated failures.
	server := newLockoutServer(t, nil, false, func() time.Time { return now }, func(opts *LockoutOptions) {
		opts.Allowlist = []netip.Prefix{netip.MustParsePrefix("203.0.113.50/32")}
	})
	const adminIP = "203.0.113.50:4000"
	for i := 0; i < 7; i++ {
		if code := loginFrom(t, server.handler, "wrong-token", adminIP, nil).Code; code != http.StatusUnauthorized {
			t.Fatalf("allowlisted failure %d status = %d, want 401", i+1, code)
		}
	}
	if code := loginFrom(t, server.handler, testToken, adminIP, nil).Code; code != http.StatusOK {
		t.Fatalf("allowlisted correct login status = %d, want 200", code)
	}
	var rows int
	if err := server.db.QueryRow(`SELECT COUNT(*) FROM login_lockouts`).Scan(&rows); err != nil {
		t.Fatalf("count lockouts: %v", err)
	}
	if rows != 0 {
		t.Fatalf("allowlisted IP recorded %d lockout rows, want 0", rows)
	}

	// A non-allowlisted IP still locks normally.
	const otherIP = "203.0.113.51:4000"
	for i := 0; i < 5; i++ {
		loginFrom(t, server.handler, "wrong-token", otherIP, nil)
	}
	if code := loginFrom(t, server.handler, testToken, otherIP, nil).Code; code != http.StatusTooManyRequests {
		t.Fatalf("non-allowlisted login status = %d, want 429", code)
	}
}

func TestDemoModeSkipsLockout(t *testing.T) {
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	server := newLockoutServer(t, nil, true, func() time.Time { return now }, nil)
	const ip = "203.0.113.60:4000"
	for i := 0; i < 8; i++ {
		response := loginFrom(t, server.handler, "wrong-token", ip, nil)
		if response.Code != http.StatusUnauthorized {
			t.Fatalf("demo failure %d status = %d, want 401; body = %q", i+1, response.Code, response.Body.String())
		}
		if strings.Contains(response.Body.String(), "login_locked") {
			t.Fatalf("demo mode must not lock: %q", response.Body.String())
		}
	}
	if code := loginFrom(t, server.handler, testToken, ip, nil).Code; code != http.StatusOK {
		t.Fatalf("demo correct login status = %d, want 200", code)
	}
	var rows int
	if err := server.db.QueryRow(`SELECT COUNT(*) FROM login_lockouts`).Scan(&rows); err != nil {
		t.Fatalf("count lockouts: %v", err)
	}
	if rows != 0 {
		t.Fatalf("demo mode recorded %d lockout rows, want 0", rows)
	}
}

func TestLockoutFailureWindowResetsStaleCount(t *testing.T) {
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	server := newLockoutServer(t, nil, false, func() time.Time { return now }, nil)
	const ip = "203.0.113.70:4000"

	for i := 0; i < 4; i++ {
		loginFrom(t, server.handler, "wrong-token", ip, nil)
	}
	now = now.Add(16 * time.Minute)
	for i := 0; i < 4; i++ {
		if code := loginFrom(t, server.handler, "wrong-token", ip, nil).Code; code != http.StatusUnauthorized {
			t.Fatalf("post-window failure %d status = %d, want 401", i+1, code)
		}
	}
	// The 5th failure since the window reset triggers the lock.
	if code := loginFrom(t, server.handler, "wrong-token", ip, nil).Code; code != http.StatusUnauthorized {
		t.Fatalf("fifth post-window failure status = %d, want 401", code)
	}
	if code := loginFrom(t, server.handler, testToken, ip, nil).Code; code != http.StatusTooManyRequests {
		t.Fatalf("login after five post-window failures status = %d, want 429", code)
	}
}

func TestLockoutConcurrentFailures(t *testing.T) {
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	server := newLockoutServer(t, nil, false, func() time.Time { return now }, nil)
	const ip = "203.0.113.80:4000"

	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			loginFrom(t, server.handler, "wrong-token", ip, nil)
		}()
	}
	wg.Wait()

	if code := loginFrom(t, server.handler, testToken, ip, nil).Code; code != http.StatusTooManyRequests {
		t.Fatalf("login after concurrent failures status = %d, want 429", code)
	}
}

func TestFormatRemaining(t *testing.T) {
	cases := []struct {
		in   time.Duration
		want string
	}{
		{in: 15 * time.Minute, want: "15 分钟"},
		{in: 14*time.Minute + 59*time.Second, want: "14 分 59 秒"},
		{in: 59 * time.Second, want: "59 秒"},
		{in: 500 * time.Millisecond, want: "1 秒"},
	}
	for _, tc := range cases {
		if got := formatRemaining(tc.in); got != tc.want {
			t.Fatalf("formatRemaining(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
