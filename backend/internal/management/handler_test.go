package management

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sarices/multica-hub/backend/internal/auth"
	hubcrypto "github.com/sarices/multica-hub/backend/internal/crypto"
	"github.com/sarices/multica-hub/backend/internal/database"
	"github.com/sarices/multica-hub/backend/internal/id"
	"github.com/sarices/multica-hub/backend/internal/instance"
	"github.com/sarices/multica-hub/backend/internal/multica"
)

const (
	mgmtPAT        = "mul_management_super_secret_pat_9f8e7d"
	mgmtDBPassword = "management_super_secret_db_password_123"
	hubAuthToken   = "hub-test-login-token"
)

type testEnv struct {
	t              *testing.T
	db             *sql.DB
	dbPath         string
	store          *SQLiteStore
	service        *instance.Service
	instanceID     string
	handler        *Handler
	mux            *http.ServeMux
	upstream       *httptest.Server
	upstreamCalls  atomic.Int32
	refreshCalls   atomic.Int32
	mu             sync.Mutex
	upstreamFn     http.HandlerFunc
	clockN         atomic.Int64
	requestTimeout time.Duration
	retention      *RetentionService
}

func fixedClock() time.Time {
	return time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
}

func newTestEnv(t *testing.T, configure func(*Options)) *testEnv {
	t.Helper()
	env := &testEnv{t: t, requestTimeout: 2 * time.Second}
	env.dbPath = filepath.Join(t.TempDir(), "hub.db")
	db, err := database.Open(env.dbPath)
	if err != nil {
		t.Fatalf("database.Open: %v", err)
	}
	env.db = db
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(db); err != nil {
		t.Fatalf("database.Migrate: %v", err)
	}
	store, err := NewSQLiteStore(db)
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	env.store = store
	retention, err := NewRetentionService(store, RetentionOptions{
		Retention: 90 * 24 * time.Hour,
		Interval:  24 * time.Hour,
		Logger:    log.New(io.Discard, "", 0),
		Now:       fixedClock,
	})
	if err != nil {
		t.Fatalf("NewRetentionService: %v", err)
	}
	env.retention = retention

	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(77 + i)
	}
	cipher, err := hubcrypto.NewCipher(key)
	if err != nil {
		t.Fatalf("NewCipher: %v", err)
	}
	env.service = instance.NewService(instance.NewStore(db), cipher,
		instance.WithHostValidator(func(context.Context, string) error { return nil }))

	env.upstreamFn = func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"error":"not found"}`)
	}
	env.upstream = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		env.upstreamCalls.Add(1)
		env.mu.Lock()
		fn := env.upstreamFn
		env.mu.Unlock()
		fn(w, r)
	}))
	t.Cleanup(env.upstream.Close)

	view, err := env.service.Create(context.Background(), instance.CreateInput{
		Name:       "test-instance",
		APIURL:     env.upstream.URL,
		OwnerPAT:   mgmtPAT,
		DBHost:     "127.0.0.1",
		DBPort:     5432,
		DBName:     "multica",
		DBUser:     "multica",
		DBPassword: mgmtDBPassword,
		DBSSLMode:  "disable",
		Version:    "v0.16.0",
	})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	env.instanceID = view.ID

	opts := Options{
		Logger:         log.New(io.Discard, "", 0),
		Now:            func() time.Time { return fixedClock().Add(time.Duration(env.clockN.Add(1)-1) * time.Second) },
		RequestTimeout: env.requestTimeout,
		Refresh:        func() { env.refreshCalls.Add(1) },
		Retention:      retention,
		ClientFactory: func(cfg multica.Config) (UpstreamClient, error) {
			cfg.AllowPrivateHosts = true
			return multica.NewClient(cfg)
		},
	}
	if configure != nil {
		configure(&opts)
	}
	env.requestTimeout = opts.RequestTimeout
	env.handler = NewHandler(env.service, store, opts)
	env.mux = http.NewServeMux()
	env.handler.Register(env.mux)
	return env
}

func (e *testEnv) setUpstream(fn http.HandlerFunc) {
	e.mu.Lock()
	e.upstreamFn = fn
	e.mu.Unlock()
}

func (e *testEnv) do(method, path, body string, headers map[string]string) *httptest.ResponseRecorder {
	return e.doOn(e.mux, method, path, body, headers)
}

func (e *testEnv) doOn(handler http.Handler, method, path, body string, headers map[string]string) *httptest.ResponseRecorder {
	e.t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.RemoteAddr = "192.0.2.55:12345"
	req.Header.Set("User-Agent", "hub-test-agent/1.0")
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func (e *testEnv) auditEntry(t *testing.T, rec *httptest.ResponseRecorder) AuditEntry {
	t.Helper()
	requestID := rec.Header().Get("X-Request-ID")
	if requestID == "" {
		t.Fatalf("response is missing X-Request-ID; status=%d body=%s", rec.Code, rec.Body.String())
	}
	entries, total, err := e.store.List(context.Background(), AuditFilter{RequestID: requestID})
	if err != nil {
		t.Fatalf("list audit by request id: %v", err)
	}
	if total != 1 || len(entries) != 1 {
		t.Fatalf("audit entries for %s = %d (total %d), want 1", requestID, len(entries), total)
	}
	return entries[0]
}

func (e *testEnv) allAudit(t *testing.T) []AuditEntry {
	t.Helper()
	entries, _, err := e.store.List(context.Background(), AuditFilter{Limit: 500})
	if err != nil {
		t.Fatalf("list audit: %v", err)
	}
	return entries
}

func decodeErrorEnvelope(t *testing.T, rec *httptest.ResponseRecorder) (code, message string, fields map[string]string) {
	t.Helper()
	var body struct {
		Error struct {
			Code    string            `json:"code"`
			Message string            `json:"message"`
			Fields  map[string]string `json:"fields"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode error envelope %q: %v", rec.Body.String(), err)
	}
	return body.Error.Code, body.Error.Message, body.Error.Fields
}

func deleteWorkspacePath(instanceID, workspaceID string) string {
	return "/api/instances/" + instanceID + "/workspaces/" + workspaceID
}

func deleteMemberPath(instanceID, workspaceID, memberID string) string {
	return deleteWorkspacePath(instanceID, workspaceID) + "/members/" + memberID
}

func changeRolePath(instanceID, workspaceID, memberID string) string {
	return deleteMemberPath(instanceID, workspaceID, memberID)
}

func triggerPath(instanceID, workspaceID, autopilotID string) string {
	return deleteWorkspacePath(instanceID, workspaceID) + "/autopilots/" + autopilotID + "/trigger"
}

func deleteWorkspaceBody(workspaceID string) string {
	return `{"confirm":{"action":"delete_workspace","workspace_id":"` + workspaceID + `"}}`
}

func removeMemberBody(workspaceID, memberID string) string {
	return `{"confirm":{"action":"remove_member","workspace_id":"` + workspaceID + `","member_id":"` + memberID + `"}}`
}

func changeRoleBody(workspaceID, memberID, role string) string {
	return `{"role":"` + role + `","confirm":{"action":"change_role","workspace_id":"` + workspaceID + `","member_id":"` + memberID + `","role":"` + role + `"}}`
}

func assertNoSecretInAudit(t *testing.T, env *testEnv) {
	t.Helper()
	entries := env.allAudit(t)
	payload, err := json.Marshal(entries)
	if err != nil {
		t.Fatalf("marshal audit entries: %v", err)
	}
	text := string(payload)
	for _, secret := range []string{mgmtPAT, mgmtDBPassword, "Authorization", "Bearer "} {
		if strings.Contains(text, secret) {
			t.Fatalf("audit rows leaked %q: %s", secret, text)
		}
	}
}

func TestManagementWritesSuccessAndAudit(t *testing.T) {
	env := newTestEnv(t, nil)
	var (
		mu          sync.Mutex
		seeHeaders  = map[string]http.Header{}
		seeRequests = map[string]string{}
	)
	env.setUpstream(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seeHeaders[r.Method+" "+r.URL.Path] = r.Header.Clone()
		seeRequests[r.Method+" "+r.URL.Path] = r.URL.RawQuery
		mu.Unlock()
		switch {
		case r.Method == http.MethodDelete && r.URL.Path == "/api/workspaces/ws-1":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodDelete && r.URL.Path == "/api/workspaces/ws-1/members/m-1":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPatch && r.URL.Path == "/api/workspaces/ws-1/members/m-1":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"id":"m-1","workspace_id":"ws-1","user_id":"u-1","role":"admin","name":"Alice","email":"alice@example.com","avatar_url":null,"created_at":"2026-12-16T03:19:36Z"}`)
		case r.Method == http.MethodPost && r.URL.Path == "/api/autopilots/ap-1/trigger":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"id":"run-1","autopilot_id":"ap-1","trigger_id":null,"source":"manual","status":"queued","issue_id":null,"task_id":null,"failure_reason":null,"reason_code":null,"triggered_at":"2026-12-16T03:19:36Z","completed_at":null,"created_at":"2026-12-16T03:19:36Z"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":"not found"}`)
		}
	})
	iid := env.instanceID

	// 1. Delete workspace.
	rec := env.do(http.MethodDelete, deleteWorkspacePath(iid, "ws-1"), deleteWorkspaceBody("ws-1"), nil)
	if rec.Code != http.StatusNoContent || rec.Body.Len() != 0 {
		t.Fatalf("delete workspace status=%d body=%q", rec.Code, rec.Body.String())
	}
	entry := env.auditEntry(t, rec)
	if entry.Action != ActionDeleteWorkspace || entry.Outcome != OutcomeSuccess || entry.HubStatusCode != 204 || entry.UpstreamStatus != 204 {
		t.Fatalf("delete workspace audit = %+v", entry)
	}
	if entry.Operator != OperatorHub || entry.ClientIP != "192.0.2.55" || entry.UserAgent != "hub-test-agent/1.0" {
		t.Fatalf("operator metadata = %+v", entry)
	}
	if entry.InstanceID != iid || entry.InstanceName != "test-instance" || entry.WorkspaceID != "ws-1" || entry.TargetType != "workspace" || entry.TargetID != "ws-1" {
		t.Fatalf("delete workspace audit targets = %+v", entry)
	}
	if entry.FinishedAt.IsZero() || entry.FinishedAt.Before(entry.StartedAt) {
		t.Fatalf("timestamps = %+v", entry)
	}
	if env.refreshCalls.Load() != 1 {
		t.Fatalf("refresh calls = %d, want 1", env.refreshCalls.Load())
	}

	// 2. Remove member.
	rec = env.do(http.MethodDelete, deleteMemberPath(iid, "ws-1", "m-1"), removeMemberBody("ws-1", "m-1"), nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("remove member status=%d body=%s", rec.Code, rec.Body.String())
	}
	entry = env.auditEntry(t, rec)
	if entry.Action != ActionRemoveMember || entry.Outcome != OutcomeSuccess || entry.TargetType != "member" || entry.TargetID != "m-1" {
		t.Fatalf("remove member audit = %+v", entry)
	}
	if env.refreshCalls.Load() != 2 {
		t.Fatalf("refresh calls = %d, want 2", env.refreshCalls.Load())
	}

	// 3. Change role.
	rec = env.do(http.MethodPatch, changeRolePath(iid, "ws-1", "m-1"), changeRoleBody("ws-1", "m-1", "admin"), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("change role status=%d body=%s", rec.Code, rec.Body.String())
	}
	var roleResp struct {
		RequestID string          `json:"request_id"`
		Member    *multica.Member `json:"member"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &roleResp); err != nil {
		t.Fatalf("decode change role response: %v", err)
	}
	if roleResp.RequestID != rec.Header().Get("X-Request-ID") || roleResp.Member == nil || roleResp.Member.ID != "m-1" || roleResp.Member.Role != "admin" {
		t.Fatalf("change role response = %+v", roleResp)
	}
	entry = env.auditEntry(t, rec)
	if entry.Action != ActionChangeRole || entry.Outcome != OutcomeSuccess || entry.Role != "admin" || entry.UpstreamStatus != 200 {
		t.Fatalf("change role audit = %+v", entry)
	}

	// 4. Trigger autopilot with an explicit idempotency key.
	rec = env.do(http.MethodPost, triggerPath(iid, "ws-1", "ap-1"), "", map[string]string{"Idempotency-Key": "key-1"})
	if rec.Code != http.StatusOK {
		t.Fatalf("trigger status=%d body=%s", rec.Code, rec.Body.String())
	}
	var triggerResp struct {
		RequestID      string                `json:"request_id"`
		IdempotencyKey string                `json:"idempotency_key"`
		Run            *multica.AutopilotRun `json:"run"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &triggerResp); err != nil {
		t.Fatalf("decode trigger response: %v", err)
	}
	if triggerResp.RequestID != rec.Header().Get("X-Request-ID") || triggerResp.IdempotencyKey != "key-1" || triggerResp.Run == nil || triggerResp.Run.ID != "run-1" {
		t.Fatalf("trigger response = %+v", triggerResp)
	}
	entry = env.auditEntry(t, rec)
	if entry.Action != ActionTriggerAutopilot || entry.Outcome != OutcomeSuccess || entry.IdempotencyKey != "key-1" || entry.TargetType != "autopilot" || entry.TargetID != "ap-1" {
		t.Fatalf("trigger audit = %+v", entry)
	}

	// 5. Trigger without an idempotency key generates one and forwards it.
	rec = env.do(http.MethodPost, triggerPath(iid, "ws-1", "ap-1"), "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("trigger no key status=%d body=%s", rec.Code, rec.Body.String())
	}
	triggerResp = struct {
		RequestID      string                `json:"request_id"`
		IdempotencyKey string                `json:"idempotency_key"`
		Run            *multica.AutopilotRun `json:"run"`
	}{}
	if err := json.Unmarshal(rec.Body.Bytes(), &triggerResp); err != nil {
		t.Fatalf("decode trigger response: %v", err)
	}
	if triggerResp.IdempotencyKey == "" {
		t.Fatal("generated idempotency key is empty")
	}
	entry = env.auditEntry(t, rec)
	if entry.IdempotencyKey != triggerResp.IdempotencyKey {
		t.Fatalf("audit idempotency key = %q, response = %q", entry.IdempotencyKey, triggerResp.IdempotencyKey)
	}
	if env.refreshCalls.Load() != 5 {
		t.Fatalf("refresh calls = %d, want 5", env.refreshCalls.Load())
	}

	mu.Lock()
	defer mu.Unlock()
	triggerHeaders := seeHeaders["POST /api/autopilots/ap-1/trigger"]
	if got := triggerHeaders.Get("Idempotency-Key"); got == "" {
		t.Fatal("upstream did not receive Idempotency-Key")
	}
	if got := triggerHeaders.Get("X-Workspace-ID"); got != "ws-1" {
		t.Fatalf("upstream X-Workspace-ID = %q, want ws-1", got)
	}
	if q := seeRequests["POST /api/autopilots/ap-1/trigger"]; q != "" {
		t.Fatalf("upstream trigger query = %q, want empty", q)
	}
	for key, header := range seeHeaders {
		if header.Get("Authorization") == "" {
			t.Errorf("%s missing Authorization header", key)
		}
	}
	assertNoSecretInAudit(t, env)
}

func TestConfirmationAndRequestValidationFailures(t *testing.T) {
	env := newTestEnv(t, nil)
	iid := env.instanceID
	tests := []struct {
		name       string
		method     string
		path       string
		body       string
		headers    map[string]string
		wantStatus int
		wantCode   string
		wantField  string
	}{
		{
			name:       "delete workspace missing body",
			method:     http.MethodDelete,
			path:       deleteWorkspacePath(iid, "ws-1"),
			wantStatus: http.StatusBadRequest,
			wantCode:   "invalid_json",
		},
		{
			name:       "delete workspace missing confirm",
			method:     http.MethodDelete,
			path:       deleteWorkspacePath(iid, "ws-1"),
			body:       `{}`,
			wantStatus: http.StatusUnprocessableEntity,
			wantCode:   "confirmation_failed",
			wantField:  "confirm.action",
		},
		{
			name:       "delete workspace wrong action",
			method:     http.MethodDelete,
			path:       deleteWorkspacePath(iid, "ws-1"),
			body:       `{"confirm":{"action":"remove_member","workspace_id":"ws-1"}}`,
			wantStatus: http.StatusUnprocessableEntity,
			wantCode:   "confirmation_failed",
			wantField:  "confirm.action",
		},
		{
			name:       "delete workspace wrong workspace",
			method:     http.MethodDelete,
			path:       deleteWorkspacePath(iid, "ws-1"),
			body:       deleteWorkspaceBody("ws-other"),
			wantStatus: http.StatusUnprocessableEntity,
			wantCode:   "confirmation_failed",
			wantField:  "confirm.workspace_id",
		},
		{
			name:       "remove member missing member confirm",
			method:     http.MethodDelete,
			path:       deleteMemberPath(iid, "ws-1", "m-1"),
			body:       `{"confirm":{"action":"remove_member","workspace_id":"ws-1"}}`,
			wantStatus: http.StatusUnprocessableEntity,
			wantCode:   "confirmation_failed",
			wantField:  "confirm.member_id",
		},
		{
			name:       "change role invalid guest",
			method:     http.MethodPatch,
			path:       changeRolePath(iid, "ws-1", "m-1"),
			body:       changeRoleBody("ws-1", "m-1", "guest"),
			wantStatus: http.StatusUnprocessableEntity,
			wantCode:   "validation_failed",
			wantField:  "role",
		},
		{
			name:       "change role role mismatch",
			method:     http.MethodPatch,
			path:       changeRolePath(iid, "ws-1", "m-1"),
			body:       `{"role":"admin","confirm":{"action":"change_role","workspace_id":"ws-1","member_id":"m-1","role":"member"}}`,
			wantStatus: http.StatusUnprocessableEntity,
			wantCode:   "confirmation_failed",
			wantField:  "confirm.role",
		},
		{
			name:       "trigger oversized idempotency key",
			method:     http.MethodPost,
			path:       triggerPath(iid, "ws-1", "ap-1"),
			headers:    map[string]string{"Idempotency-Key": strings.Repeat("k", 256)},
			wantStatus: http.StatusUnprocessableEntity,
			wantCode:   "validation_failed",
			wantField:  "idempotency_key",
		},
		{
			name:       "invalid target path id",
			method:     http.MethodDelete,
			path:       deleteWorkspacePath(iid, "bad%20id"),
			body:       deleteWorkspaceBody("bad id"),
			wantStatus: http.StatusUnprocessableEntity,
			wantCode:   "validation_failed",
			wantField:  "workspace_id",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := env.do(tt.method, tt.path, tt.body, tt.headers)
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body=%s", rec.Code, tt.wantStatus, rec.Body.String())
			}
			code, _, fields := decodeErrorEnvelope(t, rec)
			if code != tt.wantCode {
				t.Fatalf("code = %q, want %q", code, tt.wantCode)
			}
			if tt.wantField != "" && fields[tt.wantField] == "" {
				t.Fatalf("fields = %v, want field %q", fields, tt.wantField)
			}
			entry := env.auditEntry(t, rec)
			if entry.Outcome != OutcomeFailed || entry.ErrorCode != tt.wantCode || entry.HubStatusCode != tt.wantStatus {
				t.Fatalf("audit = %+v", entry)
			}
			if entry.UpstreamStatus != 0 {
				t.Fatalf("upstream status = %d, want 0", entry.UpstreamStatus)
			}
		})
	}
	if env.upstreamCalls.Load() != 0 {
		t.Fatalf("upstream calls = %d, want 0", env.upstreamCalls.Load())
	}
	assertNoSecretInAudit(t, env)
}

func TestInstanceResolutionFailuresAreAudited(t *testing.T) {
	env := newTestEnv(t, nil)
	validBody := deleteWorkspaceBody("ws-1")

	t.Run("instance not found", func(t *testing.T) {
		rec := env.do(http.MethodDelete, deleteWorkspacePath("missing-instance", "ws-1"), validBody, nil)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
		}
		code, _, _ := decodeErrorEnvelope(t, rec)
		if code != "instance_not_found" {
			t.Fatalf("code = %q", code)
		}
		entry := env.auditEntry(t, rec)
		if entry.Outcome != OutcomeFailed || entry.ErrorCode != "instance_not_found" {
			t.Fatalf("audit = %+v", entry)
		}
	})

	t.Run("instance without PAT", func(t *testing.T) {
		// Remove the stored PAT ciphertext to simulate an instance registered
		// without credentials.
		noPAT, err := env.service.Create(context.Background(), instance.CreateInput{
			Name:       "no-pat-instance",
			APIURL:     env.upstream.URL,
			OwnerPAT:   "temporary-pat",
			DBHost:     "127.0.0.1",
			DBPort:     5432,
			DBName:     "multica",
			DBUser:     "multica",
			DBPassword: mgmtDBPassword,
			DBSSLMode:  "disable",
		})
		if err != nil {
			t.Fatalf("create no-pat instance: %v", err)
		}
		if _, err := env.db.Exec(`UPDATE instances SET owner_pat_ciphertext = '' WHERE id = ?`, noPAT.ID); err != nil {
			t.Fatalf("clear PAT: %v", err)
		}
		rec := env.do(http.MethodDelete, deleteWorkspacePath(noPAT.ID, "ws-1"), validBody, nil)
		if rec.Code != http.StatusConflict {
			t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
		}
		code, _, _ := decodeErrorEnvelope(t, rec)
		if code != "instance_pat_missing" {
			t.Fatalf("code = %q", code)
		}
		entry := env.auditEntry(t, rec)
		if entry.Outcome != OutcomeFailed || entry.ErrorCode != "instance_pat_missing" || entry.InstanceName != "no-pat-instance" {
			t.Fatalf("audit = %+v", entry)
		}
	})

	t.Run("instance credentials corrupt", func(t *testing.T) {
		var originalCiphertext string
		if err := env.db.QueryRow(`SELECT owner_pat_ciphertext FROM instances WHERE id = ?`, env.instanceID).Scan(&originalCiphertext); err != nil {
			t.Fatalf("read original ciphertext: %v", err)
		}
		broken, err := env.db.Exec(`UPDATE instances SET owner_pat_ciphertext = 'v1:broken' WHERE id = ?`, env.instanceID)
		if err != nil {
			t.Fatalf("corrupt PAT: %v", err)
		}
		if affected, _ := broken.RowsAffected(); affected != 1 {
			t.Fatalf("affected = %d", affected)
		}
		// Restore the original ciphertext so later assertions can still use env.
		defer func() {
			if _, err := env.db.Exec(`UPDATE instances SET owner_pat_ciphertext = ? WHERE id = ?`, originalCiphertext, env.instanceID); err != nil {
				t.Errorf("restore PAT ciphertext: %v", err)
			}
		}()
		rec := env.do(http.MethodDelete, deleteWorkspacePath(env.instanceID, "ws-1"), validBody, nil)
		if rec.Code != http.StatusConflict {
			t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
		}
		code, _, _ := decodeErrorEnvelope(t, rec)
		if code != "instance_credentials_invalid" {
			t.Fatalf("code = %q", code)
		}
		entry := env.auditEntry(t, rec)
		if entry.Outcome != OutcomeFailed || entry.ErrorCode != "instance_credentials_invalid" {
			t.Fatalf("audit = %+v", entry)
		}
	})
	if env.upstreamCalls.Load() != 0 {
		t.Fatalf("upstream calls = %d, want 0", env.upstreamCalls.Load())
	}
}

func TestUpstreamErrorMappingAndAudit(t *testing.T) {
	cases := []struct {
		name            string
		op              string
		upstreamStatus  int
		upstreamBody    string
		contentType     string
		retryAfter      string
		wantStatus      int
		wantCode        string
		wantUpstream    int
		wantUpcode      string
		wantRetryHeader string
	}{
		{
			name:           "400 role required",
			op:             "change_role",
			upstreamStatus: http.StatusBadRequest,
			upstreamBody:   `{"error":"role is required"}`,
			wantStatus:     http.StatusBadRequest,
			wantCode:       "upstream_invalid_request",
			wantUpstream:   http.StatusBadRequest,
		},
		{
			name:           "400 autopilot not active",
			op:             "trigger",
			upstreamStatus: http.StatusBadRequest,
			upstreamBody:   `{"error":"autopilot is not active"}`,
			wantStatus:     http.StatusBadRequest,
			wantCode:       "upstream_invalid_request",
			wantUpstream:   http.StatusBadRequest,
		},
		{
			name:           "401 invalid PAT",
			op:             "delete_workspace",
			upstreamStatus: http.StatusUnauthorized,
			upstreamBody:   `{"error":"invalid token"}`,
			wantStatus:     http.StatusBadGateway,
			wantCode:       "upstream_unauthorized",
			wantUpstream:   http.StatusUnauthorized,
		},
		{
			name:           "403 forbidden",
			op:             "delete_workspace",
			upstreamStatus: http.StatusForbidden,
			upstreamBody:   `{"error":"insufficient permissions"}`,
			wantStatus:     http.StatusForbidden,
			wantCode:       "upstream_forbidden",
			wantUpstream:   http.StatusForbidden,
		},
		{
			name:           "404 member not found",
			op:             "remove_member",
			upstreamStatus: http.StatusNotFound,
			upstreamBody:   `{"error":"member not found"}`,
			wantStatus:     http.StatusNotFound,
			wantCode:       "member_not_found",
			wantUpstream:   http.StatusNotFound,
		},
		{
			name:           "404 workspace not found",
			op:             "delete_workspace",
			upstreamStatus: http.StatusNotFound,
			upstreamBody:   `{"error":"workspace not found"}`,
			wantStatus:     http.StatusNotFound,
			wantCode:       "workspace_not_found",
			wantUpstream:   http.StatusNotFound,
		},
		{
			name:           "404 autopilot not found",
			op:             "trigger",
			upstreamStatus: http.StatusNotFound,
			upstreamBody:   `{"error":"autopilot not found"}`,
			wantStatus:     http.StatusNotFound,
			wantCode:       "autopilot_not_found",
			wantUpstream:   http.StatusNotFound,
		},
		{
			name:           "404 plain text route missing",
			op:             "delete_workspace",
			upstreamStatus: http.StatusNotFound,
			upstreamBody:   "404 page not found\n",
			contentType:    "text/plain; charset=utf-8",
			wantStatus:     http.StatusBadGateway,
			wantCode:       "upstream_route_not_found",
			wantUpstream:   http.StatusNotFound,
		},
		{
			name:           "409 subscription active",
			op:             "delete_workspace",
			upstreamStatus: http.StatusConflict,
			upstreamBody:   `{"error":"cancel this workspace's subscription before deleting the workspace","code":"workspace_subscription_active"}`,
			wantStatus:     http.StatusConflict,
			wantCode:       "workspace_subscription_active",
			wantUpstream:   http.StatusConflict,
			wantUpcode:     "workspace_subscription_active",
		},
		{
			name:           "409 qoder cleanup pending",
			op:             "delete_workspace",
			upstreamStatus: http.StatusConflict,
			upstreamBody:   `{"error":"Qoder cleanup is pending; retry workspace deletion shortly"}`,
			wantStatus:     http.StatusConflict,
			wantCode:       "workspace_delete_qoder_pending",
			wantUpstream:   http.StatusConflict,
		},
		{
			name:           "409 other conflict",
			op:             "delete_workspace",
			upstreamStatus: http.StatusConflict,
			upstreamBody:   `{"error":"something else"}`,
			wantStatus:     http.StatusConflict,
			wantCode:       "upstream_conflict",
			wantUpstream:   http.StatusConflict,
		},
		{
			name:            "429 quota exceeded",
			op:              "trigger",
			upstreamStatus:  http.StatusTooManyRequests,
			upstreamBody:    `{"reason_code":"quota_exceeded","used":5,"reserved":0,"limit":5,"reset_at":"2026-12-18T00:00:00Z"}`,
			retryAfter:      "30",
			wantStatus:      http.StatusTooManyRequests,
			wantCode:        "upstream_quota_exceeded",
			wantUpstream:    http.StatusTooManyRequests,
			wantUpcode:      "quota_exceeded",
			wantRetryHeader: "30",
		},
		{
			name:            "429 rate limited generic",
			op:              "trigger",
			upstreamStatus:  http.StatusTooManyRequests,
			upstreamBody:    `{"error":"slow down"}`,
			retryAfter:      "7",
			wantStatus:      http.StatusTooManyRequests,
			wantCode:        "upstream_rate_limited",
			wantUpstream:    http.StatusTooManyRequests,
			wantRetryHeader: "7",
		},
		{
			name:           "503 subscription check failed",
			op:             "delete_workspace",
			upstreamStatus: http.StatusServiceUnavailable,
			upstreamBody:   `{"error":"could not check this workspace's subscription, please try again"}`,
			wantStatus:     http.StatusServiceUnavailable,
			wantCode:       "workspace_subscription_check_failed",
			wantUpstream:   http.StatusServiceUnavailable,
		},
		{
			name:           "503 generic unavailable",
			op:             "delete_workspace",
			upstreamStatus: http.StatusServiceUnavailable,
			upstreamBody:   `{"error":"database maintenance"}`,
			wantStatus:     http.StatusServiceUnavailable,
			wantCode:       "upstream_service_unavailable",
			wantUpstream:   http.StatusServiceUnavailable,
		},
		{
			name:           "500 upstream error",
			op:             "delete_workspace",
			upstreamStatus: http.StatusInternalServerError,
			upstreamBody:   `{"error":"failed to delete workspace"}`,
			wantStatus:     http.StatusBadGateway,
			wantCode:       "upstream_error",
			wantUpstream:   http.StatusInternalServerError,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t, nil)
			env.setUpstream(func(w http.ResponseWriter, r *http.Request) {
				if tc.contentType != "" {
					w.Header().Set("Content-Type", tc.contentType)
				} else {
					w.Header().Set("Content-Type", "application/json")
				}
				if tc.retryAfter != "" {
					w.Header().Set("Retry-After", tc.retryAfter)
				}
				w.WriteHeader(tc.upstreamStatus)
				_, _ = io.WriteString(w, tc.upstreamBody)
			})
			iid := env.instanceID
			var rec *httptest.ResponseRecorder
			switch tc.op {
			case "change_role":
				rec = env.do(http.MethodPatch, changeRolePath(iid, "ws-1", "m-1"), changeRoleBody("ws-1", "m-1", "admin"), nil)
			case "trigger":
				rec = env.do(http.MethodPost, triggerPath(iid, "ws-1", "ap-1"), "", map[string]string{"Idempotency-Key": "key"})
			case "remove_member":
				rec = env.do(http.MethodDelete, deleteMemberPath(iid, "ws-1", "m-1"), removeMemberBody("ws-1", "m-1"), nil)
			default:
				rec = env.do(http.MethodDelete, deleteWorkspacePath(iid, "ws-1"), deleteWorkspaceBody("ws-1"), nil)
			}
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d; body=%s", rec.Code, tc.wantStatus, rec.Body.String())
			}
			code, message, fields := decodeErrorEnvelope(t, rec)
			if code != tc.wantCode {
				t.Fatalf("code = %q, want %q (message %q)", code, tc.wantCode, message)
			}
			if fields["upstream_status"] != strconv.Itoa(tc.wantUpstream) {
				t.Fatalf("upstream_status field = %q, want %d", fields["upstream_status"], tc.wantUpstream)
			}
			if tc.wantUpcode != "" && fields["upstream_code"] != tc.wantUpcode {
				t.Fatalf("upstream_code field = %q, want %q", fields["upstream_code"], tc.wantUpcode)
			}
			if tc.wantRetryHeader != "" && rec.Header().Get("Retry-After") != tc.wantRetryHeader {
				t.Fatalf("Retry-After = %q, want %q", rec.Header().Get("Retry-After"), tc.wantRetryHeader)
			}
			if tc.wantCode == "upstream_quota_exceeded" && strings.Contains(message, `"reason_code"`) {
				t.Fatalf("quota response leaked raw JSON: %q", message)
			}
			entry := env.auditEntry(t, rec)
			if entry.Outcome != OutcomeFailed || entry.HubStatusCode != tc.wantStatus || entry.ErrorCode != tc.wantCode {
				t.Fatalf("audit = %+v", entry)
			}
			if entry.UpstreamStatus != tc.wantUpstream {
				t.Fatalf("audit upstream status = %d, want %d", entry.UpstreamStatus, tc.wantUpstream)
			}
			if tc.wantUpcode != "" && entry.UpstreamCode != tc.wantUpcode {
				t.Fatalf("audit upstream code = %q, want %q", entry.UpstreamCode, tc.wantUpcode)
			}
			if env.upstreamCalls.Load() != 1 {
				t.Fatalf("upstream calls = %d, want 1", env.upstreamCalls.Load())
			}
			if env.refreshCalls.Load() != 0 {
				t.Fatalf("refresh calls = %d, want 0 on failure", env.refreshCalls.Load())
			}
			assertNoSecretInAudit(t, env)
		})
	}
}

func TestUpstreamTimeoutIsUnknownAndNotRetried(t *testing.T) {
	env := newTestEnv(t, func(opts *Options) {
		opts.RequestTimeout = 80 * time.Millisecond
	})
	started := make(chan struct{}, 1)
	env.setUpstream(func(w http.ResponseWriter, r *http.Request) {
		select {
		case started <- struct{}{}:
		default:
		}
		<-r.Context().Done()
	})
	rec := env.do(http.MethodDelete, deleteWorkspacePath(env.instanceID, "ws-1"), deleteWorkspaceBody("ws-1"), nil)
	if rec.Code != http.StatusGatewayTimeout {
		t.Fatalf("status = %d, want 504; body=%s", rec.Code, rec.Body.String())
	}
	code, message, fields := decodeErrorEnvelope(t, rec)
	if code != "upstream_timeout" {
		t.Fatalf("code = %q", code)
	}
	if fields["outcome"] != string(OutcomeUnknown) {
		t.Fatalf("fields = %v, want outcome=unknown", fields)
	}
	if !strings.Contains(message, "unknown") || !strings.Contains(message, "refresh") {
		t.Fatalf("message = %q, want explicit unknown/refresh guidance", message)
	}
	entry := env.auditEntry(t, rec)
	if entry.Outcome != OutcomeUnknown || entry.ErrorCode != "upstream_timeout" || entry.HubStatusCode != 504 {
		t.Fatalf("audit = %+v", entry)
	}
	if entry.FinishedAt.IsZero() {
		t.Fatalf("finished_at not set: %+v", entry)
	}
	select {
	case <-started:
	default:
		t.Fatal("upstream handler was not called")
	}
	if env.upstreamCalls.Load() != 1 {
		t.Fatalf("upstream calls = %d, want 1 (no retry)", env.upstreamCalls.Load())
	}
	if env.refreshCalls.Load() != 0 {
		t.Fatalf("refresh calls = %d, want 0", env.refreshCalls.Load())
	}
}

func TestUpstreamInvalidResponseMapping(t *testing.T) {
	env := newTestEnv(t, nil)
	env.setUpstream(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"m-1","role":"admin","created_at":"not-a-time"}`)
	})
	rec := env.do(http.MethodPatch, changeRolePath(env.instanceID, "ws-1", "m-1"), changeRoleBody("ws-1", "m-1", "admin"), nil)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502; body=%s", rec.Code, rec.Body.String())
	}
	code, message, fields := decodeErrorEnvelope(t, rec)
	if code != "upstream_invalid_response" {
		t.Fatalf("code = %q, message = %q", code, message)
	}
	if fields["upstream_status"] != "200" {
		t.Fatalf("fields = %v", fields)
	}
	entry := env.auditEntry(t, rec)
	if entry.Outcome != OutcomeSuccess || entry.ErrorCode != "upstream_invalid_response" || entry.UpstreamStatus != http.StatusOK {
		t.Fatalf("audit = %+v", entry)
	}
	if env.refreshCalls.Load() != 1 {
		t.Fatalf("refresh calls = %d, want 1", env.refreshCalls.Load())
	}
}

type failingDeleteClient struct {
	err error
}

func (f failingDeleteClient) DeleteWorkspace(context.Context, string) error { return f.err }
func (f failingDeleteClient) UpdateMemberRole(context.Context, string, string, string) (*multica.Member, error) {
	return nil, f.err
}
func (f failingDeleteClient) DeleteMember(context.Context, string, string) error { return f.err }
func (f failingDeleteClient) TriggerAutopilot(context.Context, string, string, string) (*multica.AutopilotRun, error) {
	return nil, f.err
}

func TestTransportResetIsUnknown(t *testing.T) {
	env := newTestEnv(t, func(opts *Options) {
		opts.ClientFactory = func(multica.Config) (UpstreamClient, error) {
			return failingDeleteClient{err: &multica.TransportError{
				Method: http.MethodDelete,
				Path:   "/api/workspaces/ws-1",
				Err:    errors.New("connection reset by peer"),
			}}, nil
		}
	})
	rec := env.do(http.MethodDelete, deleteWorkspacePath(env.instanceID, "ws-1"), deleteWorkspaceBody("ws-1"), nil)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502; body=%s", rec.Code, rec.Body.String())
	}
	code, message, fields := decodeErrorEnvelope(t, rec)
	if code != "upstream_unavailable" || fields["outcome"] != string(OutcomeUnknown) {
		t.Fatalf("code=%q fields=%v message=%q", code, fields, message)
	}
	if !strings.Contains(message, "unknown") {
		t.Fatalf("message = %q", message)
	}
	entry := env.auditEntry(t, rec)
	if entry.Outcome != OutcomeUnknown || entry.ErrorCode != "upstream_unavailable" {
		t.Fatalf("audit = %+v", entry)
	}
}

func TestAuditFinalizedAfterClientDisconnect(t *testing.T) {
	env := newTestEnv(t, nil)
	upstreamStarted := make(chan struct{}, 1)
	env.setUpstream(func(w http.ResponseWriter, r *http.Request) {
		select {
		case upstreamStarted <- struct{}{}:
		default:
		}
		<-r.Context().Done()
	})
	server := httptest.NewServer(env.mux)
	t.Cleanup(server.Close)

	ctx, cancel := context.WithCancel(context.Background())
	body := strings.NewReader(deleteWorkspaceBody("ws-1"))
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, server.URL+deleteWorkspacePath(env.instanceID, "ws-1"), body)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	errCh := make(chan error, 1)
	go func() {
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			resp.Body.Close()
		}
		errCh <- err
	}()
	select {
	case <-upstreamStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("upstream request never started")
	}
	cancel()
	<-errCh

	deadline := time.Now().Add(2 * time.Second)
	for {
		entries := env.allAudit(t)
		if len(entries) == 1 && entries[0].Outcome != OutcomePending {
			if entries[0].Outcome != OutcomeUnknown {
				t.Fatalf("outcome = %q, want unknown", entries[0].Outcome)
			}
			if entries[0].FinishedAt.IsZero() {
				t.Fatalf("finished_at not set: %+v", entries[0])
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("audit entry did not reach a terminal state after disconnect: %+v", entries)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestSecretsAreRedactedFromResponseAndAudit(t *testing.T) {
	env := newTestEnv(t, nil)
	env.setUpstream(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"error":"denied for `+mgmtPAT+` and `+mgmtDBPassword+`"}`)
	})
	rec := env.do(http.MethodDelete, deleteWorkspacePath(env.instanceID, "ws-1"), deleteWorkspaceBody("ws-1"), nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), mgmtPAT) || strings.Contains(rec.Body.String(), mgmtDBPassword) {
		t.Fatalf("response leaked secret: %s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "[redacted]") {
		t.Fatalf("response did not redact upstream text: %s", rec.Body.String())
	}
	entry := env.auditEntry(t, rec)
	if strings.Contains(entry.ErrorSummary, mgmtPAT) || strings.Contains(entry.ErrorSummary, mgmtDBPassword) {
		t.Fatalf("audit summary leaked secret: %+v", entry)
	}
	assertNoSecretInAudit(t, env)

	// Scan raw SQLite audit rows and database files for plaintext secrets.
	rows, err := env.db.Query(`SELECT id, request_id, action, outcome, operator, client_ip, user_agent, instance_id, instance_name, workspace_id, target_type, target_id, target_name, role, idempotency_key, upstream_code, error_code, error_summary FROM audit_log`)
	if err != nil {
		t.Fatalf("query audit_log: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		cols := make([]any, 18)
		ptrs := make([]any, len(cols))
		for i := range cols {
			var s string
			cols[i] = &s
			ptrs[i] = &s
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatalf("scan audit row: %v", err)
		}
		for _, col := range cols {
			value := *(col.(*string))
			if strings.Contains(value, mgmtPAT) || strings.Contains(value, mgmtDBPassword) {
				t.Fatalf("audit column leaked secret: %q", value)
			}
		}
	}
	for _, path := range []string{env.dbPath, env.dbPath + "-wal", env.dbPath + "-shm"} {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if strings.Contains(string(data), mgmtPAT) || strings.Contains(string(data), mgmtDBPassword) {
			t.Fatalf("plaintext secret found in %s", filepath.Base(path))
		}
	}
}

func TestDemoModeRejectsWritesAndAuthRequiresLogin(t *testing.T) {
	t.Run("demo mode rejects all writes", func(t *testing.T) {
		env := newTestEnv(t, func(opts *Options) { opts.DemoMode = true })
		for _, tc := range []struct {
			method string
			path   string
			body   string
		}{
			{http.MethodDelete, deleteWorkspacePath(env.instanceID, "ws-1"), deleteWorkspaceBody("ws-1")},
			{http.MethodDelete, deleteMemberPath(env.instanceID, "ws-1", "m-1"), removeMemberBody("ws-1", "m-1")},
			{http.MethodPatch, changeRolePath(env.instanceID, "ws-1", "m-1"), changeRoleBody("ws-1", "m-1", "admin")},
			{http.MethodPost, triggerPath(env.instanceID, "ws-1", "ap-1"), ""},
		} {
			rec := env.do(tc.method, tc.path, tc.body, nil)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("%s %s status = %d, want 403", tc.method, tc.path, rec.Code)
			}
			code, _, _ := decodeErrorEnvelope(t, rec)
			if code != "management_disabled_in_demo_mode" {
				t.Fatalf("code = %q", code)
			}
		}
		if env.upstreamCalls.Load() != 0 {
			t.Fatalf("upstream calls = %d, want 0", env.upstreamCalls.Load())
		}
		if entries := env.allAudit(t); len(entries) != 0 {
			t.Fatalf("demo mode wrote audit entries: %+v", entries)
		}
	})

	t.Run("non-demo requires login", func(t *testing.T) {
		env := newTestEnv(t, nil)
		authHandler := auth.NewHandler(hubAuthToken, auth.NewSessionStore(auth.SessionTTL), false)
		authHandler.Register(env.mux)
		protected := authHandler.Middleware(env.mux)

		rec := env.doOn(protected, http.MethodDelete, deleteWorkspacePath(env.instanceID, "ws-1"), deleteWorkspaceBody("ws-1"), nil)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated write status = %d, want 401", rec.Code)
		}
		rec = env.doOn(protected, http.MethodGet, "/api/audit-logs", "", nil)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated audit query status = %d, want 401", rec.Code)
		}
		if env.upstreamCalls.Load() != 0 {
			t.Fatalf("upstream calls = %d, want 0", env.upstreamCalls.Load())
		}

		loginReq := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"token":"`+hubAuthToken+`"}`))
		loginReq.Header.Set("Content-Type", "application/json")
		loginRec := httptest.NewRecorder()
		protected.ServeHTTP(loginRec, loginReq)
		if loginRec.Code != http.StatusOK {
			t.Fatalf("login status = %d, body=%s", loginRec.Code, loginRec.Body.String())
		}
		var cookie *http.Cookie
		for _, c := range loginRec.Result().Cookies() {
			if c.Name == auth.SessionCookieName {
				cookie = c
			}
		}
		if cookie == nil {
			t.Fatal("login did not set session cookie")
		}
		env.setUpstream(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		})
		// Attach the cookie to a direct recorder request.
		req := httptest.NewRequest(http.MethodDelete, deleteWorkspacePath(env.instanceID, "ws-1"), strings.NewReader(deleteWorkspaceBody("ws-1")))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(cookie)
		rec = httptest.NewRecorder()
		protected.ServeHTTP(rec, req)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("authenticated write status = %d, body=%s", rec.Code, rec.Body.String())
		}
		req = httptest.NewRequest(http.MethodGet, "/api/audit-logs", nil)
		req.AddCookie(cookie)
		rec = httptest.NewRecorder()
		protected.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("authenticated audit query status = %d, body=%s", rec.Code, rec.Body.String())
		}
	})
}

func TestTriggerIdempotencyKeyDeduplicatesConcurrentRuns(t *testing.T) {
	env := newTestEnv(t, nil)
	type runState struct {
		mu       sync.Mutex
		runs     map[string]string
		order    []string
		dupCount int
	}
	state := &runState{runs: map[string]string{}}
	env.setUpstream(func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("Idempotency-Key")
		state.mu.Lock()
		runID, exists := state.runs[key]
		if !exists {
			runID = "run-" + key
			state.runs[key] = runID
			state.order = append(state.order, key)
		} else {
			state.dupCount++
		}
		state.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"`+runID+`","autopilot_id":"ap-1","source":"manual","status":"queued","triggered_at":"2026-12-16T03:19:36Z","created_at":"2026-12-16T03:19:36Z"}`)
	})

	const workers = 2
	results := make([]*httptest.ResponseRecorder, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i] = env.do(http.MethodPost, triggerPath(env.instanceID, "ws-1", "ap-1"), "", map[string]string{"Idempotency-Key": "same-key"})
		}(i)
	}
	wg.Wait()

	runIDs := map[string]struct{}{}
	var requestIDs []string
	for i, rec := range results {
		if rec.Code != http.StatusOK {
			t.Fatalf("worker %d status = %d, body=%s", i, rec.Code, rec.Body.String())
		}
		var body struct {
			Run *multica.AutopilotRun `json:"run"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode worker %d: %v", i, err)
		}
		if body.Run == nil {
			t.Fatalf("worker %d run is nil", i)
		}
		runIDs[body.Run.ID] = struct{}{}
		entry := env.auditEntry(t, rec)
		if entry.Outcome != OutcomeSuccess || entry.IdempotencyKey != "same-key" {
			t.Fatalf("worker %d audit = %+v", i, entry)
		}
		requestIDs = append(requestIDs, entry.RequestID)
	}
	if len(runIDs) != 1 {
		t.Fatalf("unique upstream runs = %d, want 1: %v", len(runIDs), runIDs)
	}
	if len(requestIDs) != 2 || requestIDs[0] == requestIDs[1] {
		t.Fatalf("request ids = %v, want distinct request ids", requestIDs)
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	if len(state.order) != 1 || state.order[0] != "same-key" {
		t.Fatalf("upstream keys = %v, want [same-key]", state.order)
	}
	if state.dupCount != 1 {
		t.Fatalf("upstream duplicate calls = %d, want 1", state.dupCount)
	}
}

func TestAuditQueryEndpoint(t *testing.T) {
	env := newTestEnv(t, nil)
	env.setUpstream(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPatch {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"id":"m-1","workspace_id":"ws-1","user_id":"u-1","role":"admin","created_at":"2026-12-16T03:19:36Z"}`)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	// Generate three audit rows with increasing timestamps.
	specs := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodDelete, deleteWorkspacePath(env.instanceID, "ws-1"), deleteWorkspaceBody("ws-1")},
		{http.MethodDelete, deleteMemberPath(env.instanceID, "ws-2", "m-2"), removeMemberBody("ws-2", "m-2")},
		{http.MethodPatch, changeRolePath(env.instanceID, "ws-1", "m-1"), changeRoleBody("ws-1", "m-1", "admin")},
	}
	requestIDs := make([]string, 0, len(specs))
	for _, spec := range specs {
		rec := env.do(spec.method, spec.path, spec.body, nil)
		if rec.Code >= 300 {
			t.Fatalf("%s %s status=%d body=%s", spec.method, spec.path, rec.Code, rec.Body.String())
		}
		requestIDs = append(requestIDs, rec.Header().Get("X-Request-ID"))
	}

	var body auditListResponse
	rec := env.do(http.MethodGet, "/api/audit-logs", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode audit list: %v", err)
	}
	if body.Total != 3 || len(body.Entries) != 3 || body.Limit != defaultAuditLimit || body.Offset != 0 {
		t.Fatalf("audit list = total %d len %d limit %d offset %d", body.Total, len(body.Entries), body.Limit, body.Offset)
	}
	if body.Entries[0].Action != ActionChangeRole || body.Entries[1].Action != ActionRemoveMember || body.Entries[2].Action != ActionDeleteWorkspace {
		t.Fatalf("audit order = %+v", body.Entries)
	}

	// Filters.
	rec = env.do(http.MethodGet, "/api/audit-logs?action=change_role&instance_id="+env.instanceID+"&workspace_id=ws-1&outcome=success", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("filtered list status = %d, body=%s", rec.Code, rec.Body.String())
	}
	body = auditListResponse{}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode filtered: %v", err)
	}
	if body.Total != 1 || len(body.Entries) != 1 || body.Entries[0].RequestID != requestIDs[2] {
		t.Fatalf("filtered list = %+v", body)
	}

	rec = env.do(http.MethodGet, "/api/audit-logs?request_id="+requestIDs[1], "", nil)
	body = auditListResponse{}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode request filter: %v", err)
	}
	if body.Total != 1 || len(body.Entries) != 1 || body.Entries[0].RequestID != requestIDs[1] {
		t.Fatalf("request filter = %+v", body)
	}

	// Pagination.
	rec = env.do(http.MethodGet, "/api/audit-logs?limit=1&offset=1", "", nil)
	body = auditListResponse{}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode pagination: %v", err)
	}
	if body.Total != 3 || len(body.Entries) != 1 || body.Limit != 1 || body.Offset != 1 {
		t.Fatalf("pagination = %+v", body)
	}
	if body.Entries[0].RequestID != requestIDs[1] {
		t.Fatalf("paged entry = %+v, want request %s", body.Entries[0], requestIDs[1])
	}

	// Empty result is [] not null.
	rec = env.do(http.MethodGet, "/api/audit-logs?outcome=unknown", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("empty list status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"entries":[]`) {
		t.Fatalf("empty entries body = %s", rec.Body.String())
	}

	// Invalid query params.
	for _, query := range []string{"limit=-1", "offset=x", "limit=abc", "action=unknown", "outcome=weird"} {
		rec = env.do(http.MethodGet, "/api/audit-logs?"+query, "", nil)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s status = %d, want 400", query, rec.Code)
		}
		code, _, fields := decodeErrorEnvelope(t, rec)
		if code != "invalid_query" || len(fields) == 0 {
			t.Fatalf("%s code=%q fields=%v", query, code, fields)
		}
	}

	// Audit log only exposes GET.
	rec = env.do(http.MethodPost, "/api/audit-logs", `{}`, nil)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST audit-logs status = %d, want 405", rec.Code)
	}
}

type failingAuditStore struct {
	*SQLiteStore
}

func (f failingAuditStore) Insert(context.Context, AuditEntry) error {
	return errors.New("audit storage down")
}

func TestAuditInsertFailurePreventsUpstreamWrite(t *testing.T) {
	env := newTestEnv(t, nil)
	h := NewHandler(env.service, failingAuditStore{env.store}, Options{
		Logger:  log.New(io.Discard, "", 0),
		Refresh: func() { env.refreshCalls.Add(1) },
	})
	mux := http.NewServeMux()
	h.Register(mux)
	rec := env.doOn(mux, http.MethodDelete, deleteWorkspacePath(env.instanceID, "ws-1"), deleteWorkspaceBody("ws-1"), nil)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500; body=%s", rec.Code, rec.Body.String())
	}
	code, _, _ := decodeErrorEnvelope(t, rec)
	if code != "audit_unavailable" {
		t.Fatalf("code = %q", code)
	}
	if env.upstreamCalls.Load() != 0 {
		t.Fatalf("upstream calls = %d, want 0", env.upstreamCalls.Load())
	}
}

func TestLoginAuditEventsAreFilterableAndNeverContainToken(t *testing.T) {
	env := newTestEnv(t, nil)

	authHandler := auth.NewHandler("correct-token", auth.NewSessionStore(auth.SessionTTL), false)
	lockoutStore, err := auth.NewSQLiteLockoutStore(env.db)
	if err != nil {
		t.Fatalf("NewSQLiteLockoutStore: %v", err)
	}
	authHandler.ConfigureLockout(auth.LockoutOptions{
		Store:       lockoutStore,
		MaxFailures: 2,
		Now:         fixedClock,
	})
	authHandler.SetLoginAudit(auth.LoginAuditFunc(func(ctx context.Context, event auth.LoginAuditEvent) error {
		requestID, err := id.NewUUID()
		if err != nil {
			return err
		}
		return env.store.Insert(ctx, AuditEntry{
			RequestID:     requestID,
			Action:        event.Action,
			Outcome:       OutcomeFailed,
			Operator:      OperatorAnonymous,
			ClientIP:      event.ClientIP,
			UserAgent:     event.UserAgent,
			HubStatusCode: event.HubStatus,
			ErrorCode:     event.ErrorCode,
			ErrorSummary:  event.ErrorSummary,
			StartedAt:     event.At,
			FinishedAt:    event.At,
		})
	}))

	loginMux := http.NewServeMux()
	authHandler.Register(loginMux)
	const attemptedToken = "{{SECRET_m0q3j6p5}}"
	body := `{"token":"` + attemptedToken + `"}`
	for attempt := 0; attempt < 2; attempt++ {
		rec := env.doOn(loginMux, http.MethodPost, "/api/auth/login", body, map[string]string{
			"User-Agent": "login-audit-test/1.0",
		})
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d status = %d, body=%s", attempt+1, rec.Code, rec.Body.String())
		}
	}

	failedRec := env.do(http.MethodGet, "/api/audit-logs?action=login_failed", "", nil)
	if failedRec.Code != http.StatusOK {
		t.Fatalf("list login_failed status = %d, body=%s", failedRec.Code, failedRec.Body.String())
	}
	var failedResp auditListResponse
	if err := json.Unmarshal(failedRec.Body.Bytes(), &failedResp); err != nil {
		t.Fatalf("decode login_failed response: %v", err)
	}
	if failedResp.Total != 2 || len(failedResp.Entries) != 2 {
		t.Fatalf("login_failed total=%d entries=%d, want 2", failedResp.Total, len(failedResp.Entries))
	}
	for _, entry := range failedResp.Entries {
		if entry.Action != ActionLoginFailed || entry.Outcome != OutcomeFailed {
			t.Fatalf("unexpected login_failed entry: %+v", entry)
		}
		if entry.ClientIP != "192.0.2.55" {
			t.Fatalf("ClientIP = %q, want 192.0.2.55", entry.ClientIP)
		}
	}

	lockedRec := env.do(http.MethodGet, "/api/audit-logs?action=login_locked", "", nil)
	if lockedRec.Code != http.StatusOK {
		t.Fatalf("list login_locked status = %d, body=%s", lockedRec.Code, lockedRec.Body.String())
	}
	var lockedResp auditListResponse
	if err := json.Unmarshal(lockedRec.Body.Bytes(), &lockedResp); err != nil {
		t.Fatalf("decode login_locked response: %v", err)
	}
	if lockedResp.Total != 1 || len(lockedResp.Entries) != 1 {
		t.Fatalf("login_locked total=%d entries=%d, want 1", lockedResp.Total, len(lockedResp.Entries))
	}
	if lockedResp.Entries[0].Action != ActionLoginLocked || lockedResp.Entries[0].ErrorCode != "login_locked" {
		t.Fatalf("unexpected login_locked entry: %+v", lockedResp.Entries[0])
	}

	encoded, err := json.Marshal(env.allAudit(t))
	if err != nil {
		t.Fatalf("marshal audit entries: %v", err)
	}
	if strings.Contains(string(encoded), attemptedToken) {
		t.Fatalf("audit log contains attempted token: %s", encoded)
	}
}

func TestValidPathID(t *testing.T) {
	valid := []string{"ws-1", "5b8695ab-508e-4109-a87d-16e4d604545e", "ap_123", "A.b-c_d"}
	for _, raw := range valid {
		if !validPathID(raw) {
			t.Errorf("validPathID(%q) = false, want true", raw)
		}
	}
	invalid := []string{
		"", ".", "..", " a", "a ", "a/b", `a\b`, "a?b", "a#b",
		"bad id", "tab\tid", "newline\nid", strings.Repeat("x", maxPathIDLen+1),
	}
	for _, raw := range invalid {
		if validPathID(raw) {
			t.Errorf("validPathID(%q) = true, want false", raw)
		}
	}
}

func TestAuditRetentionEndpoint(t *testing.T) {
	env := newTestEnv(t, nil)
	ctx := context.Background()
	now := fixedClock()

	old := sampleEntry("ret-old", now.Add(-91*24*time.Hour))
	old.Outcome = OutcomeSuccess
	recent := sampleEntry("ret-recent", now.Add(-time.Hour))
	recent.Outcome = OutcomeSuccess
	for _, entry := range []AuditEntry{old, recent} {
		if err := env.store.Insert(ctx, entry); err != nil {
			t.Fatalf("Insert %s: %v", entry.RequestID, err)
		}
	}
	result, err := env.retention.Cleanup(ctx, now)
	if err != nil {
		t.Fatalf("Cleanup: %v", err)
	}
	if result.Deleted != 1 {
		t.Fatalf("deleted = %d, want 1", result.Deleted)
	}

	rec := env.do(http.MethodGet, "/api/audit-logs/retention", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %q", rec.Code, rec.Body.String())
	}
	var body auditRetentionResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode retention response: %v", err)
	}
	if body.RetentionDays != 90 || body.RetentionSeconds != 90*24*3600 {
		t.Fatalf("retention = %d days / %d seconds", body.RetentionDays, body.RetentionSeconds)
	}
	if body.CleanupIntervalSeconds != 24*3600 {
		t.Fatalf("cleanup_interval_seconds = %d, want 86400", body.CleanupIntervalSeconds)
	}
	if body.LastRunAt != "2026-12-17T10:00:00Z" {
		t.Fatalf("last_run_at = %q", body.LastRunAt)
	}
	if body.LastCutoff != "2026-09-18T10:00:00Z" {
		t.Fatalf("last_cutoff = %q", body.LastCutoff)
	}
	if body.LastDeleted != 1 || body.LastError != "" {
		t.Fatalf("last_deleted = %d last_error = %q", body.LastDeleted, body.LastError)
	}
	if body.NextRunAt != "2026-12-18T10:00:00Z" {
		t.Fatalf("next_run_at = %q", body.NextRunAt)
	}

	// The regular audit list endpoint is unaffected: only the recent row
	// remains and pagination/filtering still work.
	listRec := env.do(http.MethodGet, "/api/audit-logs", "", nil)
	if listRec.Code != http.StatusOK {
		t.Fatalf("audit logs status = %d, want 200", listRec.Code)
	}
	var listBody auditListResponse
	if err := json.Unmarshal(listRec.Body.Bytes(), &listBody); err != nil {
		t.Fatalf("decode audit list: %v", err)
	}
	if listBody.Total != 1 || len(listBody.Entries) != 1 || listBody.Entries[0].RequestID != "ret-recent" {
		t.Fatalf("audit list = %+v", listBody)
	}
}
