package accounts

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sarices/multica-hub/backend/internal/database"
	"github.com/sarices/multica-hub/backend/internal/instance"
	"github.com/sarices/multica-hub/backend/internal/management"
	"github.com/sarices/multica-hub/backend/internal/version"
)

type fakeInstances struct {
	views map[string]instance.View
	creds map[string]instance.Credentials
}

func (f *fakeInstances) List(ctx context.Context) ([]instance.View, error) {
	out := make([]instance.View, 0, len(f.views))
	for _, view := range f.views {
		out = append(out, view)
	}
	return out, nil
}

func (f *fakeInstances) Get(ctx context.Context, id string) (*instance.View, error) {
	view, ok := f.views[id]
	if !ok {
		return nil, instance.ErrNotFound
	}
	return &view, nil
}

func (f *fakeInstances) Credentials(ctx context.Context, id string) (instance.Credentials, error) {
	creds, ok := f.creds[id]
	if !ok {
		return instance.Credentials{}, errors.New("missing credentials")
	}
	return creds, nil
}

type fakeAccountStore struct {
	mu          sync.Mutex
	listFn      func(ctx context.Context, cfg version.DBConfig, query AccountQuery) ([]Account, error)
	deleteFn    func(ctx context.Context, cfg version.DBConfig, userID, email string, now time.Time) (Account, error)
	listQueries []AccountQuery
	deleteCalls int
	deleteEmail string
}

func (f *fakeAccountStore) ListAccounts(ctx context.Context, cfg version.DBConfig, query AccountQuery) ([]Account, error) {
	f.mu.Lock()
	f.listQueries = append(f.listQueries, query)
	f.mu.Unlock()
	if f.listFn != nil {
		return f.listFn(ctx, cfg, query)
	}
	return []Account{}, nil
}

func (f *fakeAccountStore) SoftDeleteAccount(ctx context.Context, cfg version.DBConfig, userID, email string, now time.Time) (Account, error) {
	f.mu.Lock()
	f.deleteCalls++
	f.deleteEmail = email
	f.mu.Unlock()
	if f.deleteFn != nil {
		return f.deleteFn(ctx, cfg, userID, email, now)
	}
	return Account{ID: userID, Status: "deleted", DeletedAt: now}, nil
}

func (f *fakeAccountStore) queries() []AccountQuery {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]AccountQuery(nil), f.listQueries...)
}

func (f *fakeAccountStore) resetQueries() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listQueries = nil
}

func (f *fakeAccountStore) deleted() (int, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.deleteCalls, f.deleteEmail
}

func newTestAuditStore(t *testing.T) (*management.SQLiteStore, *sql.DB) {
	t.Helper()
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	store, err := management.NewSQLiteStore(db)
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	return store, db
}

func testViews() map[string]instance.View {
	return map[string]instance.View{
		"inst-1": {ID: "inst-1", Name: "demo", DBHost: "db1", DBName: "multica", DBUser: "multica", Version: "v0.16.0", HasDBPassword: true},
		"inst-2": {ID: "inst-2", Name: "old", DBHost: "db2", DBName: "multica", DBUser: "multica", Version: "v0.15.1", HasDBPassword: true},
		"inst-3": {ID: "inst-3", Name: "broken", DBHost: "db3", DBName: "multica", DBUser: "multica", Version: "v0.16.0", HasDBPassword: true},
	}
}

func TestListAccountsMergesFiltersAndReportsInstanceErrors(t *testing.T) {
	audit, _ := newTestAuditStore(t)
	views := testViews()
	views["inst-4"] = instance.View{ID: "inst-4", Name: "future", DBHost: "db4", DBName: "multica", DBUser: "multica", Version: "v0.17.0", HasDBPassword: true}
	instances := &fakeInstances{
		views: views,
		creds: map[string]instance.Credentials{
			"inst-1": {DBPassword: "pw1"},
			"inst-2": {DBPassword: "pw2"},
			"inst-3": {DBPassword: "pw3"},
			"inst-4": {DBPassword: "pw4"},
		},
	}
	t0 := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	store := &fakeAccountStore{}
	store.listFn = func(ctx context.Context, cfg version.DBConfig, query AccountQuery) ([]Account, error) {
		switch cfg.Host {
		case "db1":
			return []Account{
				{
					ID: "u-alice", Name: "Alice", Email: "alice@example.com", Status: "active",
					CreatedAt: t0.Add(2 * time.Hour), UpdatedAt: t0,
					Memberships: []Membership{{MemberID: "m-alice", WorkspaceID: "ws-1", WorkspaceName: "Demo", Role: "owner", CreatedAt: t0}},
				},
				{
					ID: "u-carol", Name: "Carol", Email: "carol@example.com", Status: "active",
					CreatedAt: t0.Add(1 * time.Hour), UpdatedAt: t0,
					Memberships: []Membership{},
				},
			}, nil
		case "db3":
			return nil, context.DeadlineExceeded
		default:
			return []Account{
				{
					ID: "u-bob", Name: "Bob", Email: "bob@example.com", Status: "deleted",
					CreatedAt: t0.Add(3 * time.Hour), UpdatedAt: t0, DeletedAt: t0,
					Memberships: []Membership{{MemberID: "m-bob", WorkspaceID: "ws-2", WorkspaceName: "Prod", Role: "member", CreatedAt: t0}},
				},
			}, nil
		}
	}
	handler := NewHandler(instances, Options{
		Audit: audit,
		Store: store,
		Gate: func(id string) GateInfo {
			if id == "inst-4" {
				return GateInfo{Known: true, Unsupported: true, Err: "unsupported schema"}
			}
			return GateInfo{Known: true, Supported: true}
		},
	})
	mux := http.NewServeMux()
	handler.Register(mux)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/accounts", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var resp listAccountsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Total != 3 || len(resp.Accounts) != 3 {
		t.Fatalf("total=%d accounts=%d", resp.Total, len(resp.Accounts))
	}
	if resp.Accounts[0].ID != "u-bob" || resp.Accounts[1].ID != "u-alice" || resp.Accounts[2].ID != "u-carol" {
		t.Fatalf("order = %v %v %v", resp.Accounts[0].ID, resp.Accounts[1].ID, resp.Accounts[2].ID)
	}
	if resp.Accounts[0].InstanceName != "old" || resp.Accounts[0].Status != "deleted" {
		t.Fatalf("first account = %+v", resp.Accounts[0])
	}
	if len(resp.InstanceErrors) != 2 {
		t.Fatalf("instance errors = %+v", resp.InstanceErrors)
	}
	codes := map[string]string{}
	for _, item := range resp.InstanceErrors {
		codes[item.InstanceID] = item.Code
	}
	if codes["inst-3"] != "instance_db_timeout" || codes["inst-4"] != "version_not_supported" {
		t.Fatalf("instance error codes = %v", codes)
	}

	// Filters are applied across memberships and status/search reach the store.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/accounts?workspace_id=ws-1&role=owner&status=active&q=ali&limit=1&offset=0", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("filtered status = %d body=%s", rec.Code, rec.Body.String())
	}
	var filtered listAccountsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &filtered); err != nil {
		t.Fatalf("decode filtered: %v", err)
	}
	if filtered.Total != 1 || len(filtered.Accounts) != 1 || filtered.Accounts[0].ID != "u-alice" {
		t.Fatalf("filtered = %+v", filtered)
	}
	foundQuery := false
	for _, query := range store.queries() {
		if query.Search == "ali" && query.Status == "active" {
			foundQuery = true
		}
	}
	if !foundQuery {
		t.Fatalf("store queries = %+v", store.queries())
	}

	// Both statuses means no SQL status filter.
	store.resetQueries()
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/accounts?status=active&status=deleted", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("both statuses = %d", rec.Code)
	}
	for _, query := range store.queries() {
		if query.Status != "" {
			t.Fatalf("status query = %q, want empty", query.Status)
		}
	}

	// Pagination and validation.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/accounts?limit=1&offset=1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("page status = %d", rec.Code)
	}
	var page listAccountsResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &page)
	if page.Total != 3 || len(page.Accounts) != 1 || page.Accounts[0].ID != "u-alice" {
		t.Fatalf("page = %+v", page)
	}
	for _, target := range []string{
		"/api/accounts?limit=-1",
		"/api/accounts?offset=x",
		"/api/accounts?status=weird",
		"/api/accounts?role=superadmin",
	} {
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid_query") {
			t.Fatalf("%s => %d %s", target, rec.Code, rec.Body.String())
		}
	}
}

const testUserID = "11111111-1111-4111-8111-111111111111"

func newDeleteTestFixture(t *testing.T, store *fakeAccountStore, demo bool, gate GateInfo) (*http.ServeMux, *management.SQLiteStore, *int) {
	t.Helper()
	audit, _ := newTestAuditStore(t)
	instances := &fakeInstances{
		views: testViews(),
		creds: map[string]instance.Credentials{"inst-1": {DBPassword: "pw1"}},
	}
	refreshCount := 0
	handler := NewHandler(instances, Options{
		Audit:    audit,
		Store:    store,
		DemoMode: demo,
		Gate:     func(id string) GateInfo { return gate },
		Refresh:  func() { refreshCount++ },
	})
	mux := http.NewServeMux()
	handler.Register(mux)
	return mux, audit, &refreshCount
}

func deleteRequest(body string) *http.Request {
	req := httptest.NewRequest(http.MethodDelete, "/api/instances/inst-1/accounts/"+testUserID, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "hub-test")
	req.RemoteAddr = "203.0.113.5:4321"
	return req
}

func TestDeleteAccountSuccessAndAudit(t *testing.T) {
	store := &fakeAccountStore{}
	mux, audit, refresh := newDeleteTestFixture(t, store, false, GateInfo{Known: true, Supported: true})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, deleteRequest(`{"confirm":{"action":"delete_account","user_id":"`+testUserID+`","email":"alice@example.com"}}`))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("X-Request-ID") == "" {
		t.Fatal("missing X-Request-ID")
	}
	if calls, email := store.deleted(); calls != 1 || email != "alice@example.com" {
		t.Fatalf("store calls=%d email=%q", calls, email)
	}
	if *refresh != 1 {
		t.Fatalf("refresh = %d, want 1", *refresh)
	}
	entries, total, err := audit.List(context.Background(), management.AuditFilter{Action: management.ActionDeleteAccount, Limit: 10})
	if err != nil {
		t.Fatalf("audit list: %v", err)
	}
	if total != 1 || len(entries) != 1 {
		t.Fatalf("audit entries = %d", total)
	}
	entry := entries[0]
	if entry.Outcome != management.OutcomeSuccess || entry.HubStatusCode != http.StatusNoContent ||
		entry.TargetID != testUserID || entry.TargetName != "alice@example.com" ||
		entry.InstanceID != "inst-1" || entry.InstanceName != "demo" ||
		entry.Operator != management.OperatorHub || entry.ClientIP != "203.0.113.5" {
		t.Fatalf("audit entry = %+v", entry)
	}
	if entry.ErrorSummary != "" && strings.Contains(entry.ErrorSummary, "pw1") {
		t.Fatalf("audit leaked password: %+v", entry)
	}
}

func TestDeleteAccountConfirmationAndValidation(t *testing.T) {
	cases := []struct {
		name           string
		body           string
		pathUser       string
		wantStatus     int
		wantCode       string
		wantTargetName string
	}{
		{name: "wrong action", body: `{"confirm":{"action":"delete_workspace","user_id":"` + testUserID + `","email":"a@example.com"}}`, pathUser: testUserID, wantStatus: 422, wantCode: "confirmation_failed", wantTargetName: "a@example.com"},
		{name: "wrong user id", body: `{"confirm":{"action":"delete_account","user_id":"22222222-2222-4222-8222-222222222222","email":"a@example.com"}}`, pathUser: testUserID, wantStatus: 422, wantCode: "confirmation_failed", wantTargetName: "a@example.com"},
		{name: "missing email", body: `{"confirm":{"action":"delete_account","user_id":"` + testUserID + `"}}`, pathUser: testUserID, wantStatus: 422, wantCode: "confirmation_failed"},
		{name: "invalid user id", body: `{"confirm":{"action":"delete_account","user_id":"nope","email":"a@example.com"}}`, pathUser: "nope", wantStatus: 422, wantCode: "validation_failed"},
		{name: "invalid json", body: `{`, pathUser: testUserID, wantStatus: 400, wantCode: "invalid_json"},
		{name: "unknown field", body: `{"confirm":{"action":"delete_account","user_id":"` + testUserID + `","email":"a@example.com"},"extra":1}`, pathUser: testUserID, wantStatus: 400, wantCode: "invalid_json"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeAccountStore{}
			mux, audit, _ := newDeleteTestFixture(t, store, false, GateInfo{Known: true, Supported: true})
			req := httptest.NewRequest(http.MethodDelete, "/api/instances/inst-1/accounts/"+tc.pathUser, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			if rec.Code != tc.wantStatus || !strings.Contains(rec.Body.String(), tc.wantCode) {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
			}
			if calls, _ := store.deleted(); calls != 0 {
				t.Fatalf("store called %d times", calls)
			}
			entries, total, _ := audit.List(context.Background(), management.AuditFilter{Action: management.ActionDeleteAccount})
			if total != 1 {
				t.Fatalf("audit rows = %d, want 1", total)
			}
			if entries[0].TargetName != tc.wantTargetName {
				t.Fatalf("audit target_name = %q, want %q", entries[0].TargetName, tc.wantTargetName)
			}
		})
	}
}

func TestDeleteAccountErrorMapping(t *testing.T) {
	cases := []struct {
		name        string
		err         error
		gate        GateInfo
		wantStatus  int
		wantCode    string
		wantOutcome management.AuditOutcome
	}{
		{name: "email mismatch", err: ErrEmailMismatch, gate: GateInfo{Known: true, Supported: true}, wantStatus: 422, wantCode: "confirmation_failed", wantOutcome: management.OutcomeFailed},
		{name: "not found", err: ErrAccountNotFound, gate: GateInfo{Known: true, Supported: true}, wantStatus: 404, wantCode: "account_not_found", wantOutcome: management.OutcomeFailed},
		{name: "already deleted", err: ErrAccountAlreadyDeleted, gate: GateInfo{Known: true, Supported: true}, wantStatus: 409, wantCode: "account_already_deleted", wantOutcome: management.OutcomeFailed},
		{name: "timeout unknown", err: context.DeadlineExceeded, gate: GateInfo{Known: true, Supported: true}, wantStatus: 504, wantCode: "instance_db_timeout", wantOutcome: management.OutcomeUnknown},
		{name: "db unavailable", err: errors.New("connection refused"), gate: GateInfo{Known: true, Supported: true}, wantStatus: 503, wantCode: "instance_db_unavailable", wantOutcome: management.OutcomeFailed},
		{name: "unsupported", err: nil, gate: GateInfo{Known: true, Unsupported: true, Err: "unsupported schema"}, wantStatus: 409, wantCode: "instance_unsupported", wantOutcome: management.OutcomeFailed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeAccountStore{deleteFn: func(ctx context.Context, cfg version.DBConfig, userID, email string, now time.Time) (Account, error) {
				if tc.err == nil {
					return Account{}, errors.New("should not be called")
				}
				return Account{}, tc.err
			}}
			mux, audit, refresh := newDeleteTestFixture(t, store, false, tc.gate)
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, deleteRequest(`{"confirm":{"action":"delete_account","user_id":"`+testUserID+`","email":"alice@example.com"}}`))
			if rec.Code != tc.wantStatus || !strings.Contains(rec.Body.String(), tc.wantCode) {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
			}
			if tc.wantOutcome == management.OutcomeUnknown && !strings.Contains(rec.Body.String(), `"outcome":"unknown"`) {
				t.Fatalf("unknown outcome missing from body: %s", rec.Body.String())
			}
			if *refresh != 0 {
				t.Fatalf("refresh called on error")
			}
			entries, total, _ := audit.List(context.Background(), management.AuditFilter{Action: management.ActionDeleteAccount})
			if total != 1 || entries[0].Outcome != tc.wantOutcome || entries[0].HubStatusCode != tc.wantStatus {
				t.Fatalf("audit entries = %+v", entries)
			}
			if entries[0].ErrorCode != tc.wantCode {
				t.Fatalf("audit error code = %q, want %q", entries[0].ErrorCode, tc.wantCode)
			}
		})
	}
}

func TestDeleteAccountDemoModeAndMissingInstance(t *testing.T) {
	store := &fakeAccountStore{}
	mux, audit, _ := newDeleteTestFixture(t, store, true, GateInfo{Known: true, Supported: true})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, deleteRequest(`{"confirm":{"action":"delete_account","user_id":"`+testUserID+`","email":"alice@example.com"}}`))
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "management_disabled_in_demo_mode") {
		t.Fatalf("demo response = %d %s", rec.Code, rec.Body.String())
	}
	if calls, _ := store.deleted(); calls != 0 {
		t.Fatalf("store called in demo mode")
	}
	if _, total, _ := audit.List(context.Background(), management.AuditFilter{}); total != 0 {
		t.Fatalf("audit rows in demo mode = %d", total)
	}

	store = &fakeAccountStore{}
	audit, _ = newTestAuditStore(t)
	instances := &fakeInstances{views: testViews(), creds: map[string]instance.Credentials{}}
	handler := NewHandler(instances, Options{Audit: audit, Store: store})
	mux = http.NewServeMux()
	handler.Register(mux)
	req := httptest.NewRequest(http.MethodDelete, "/api/instances/nope/accounts/"+testUserID, strings.NewReader(`{"confirm":{"action":"delete_account","user_id":"`+testUserID+`","email":"a@example.com"}}`))
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "instance_not_found") {
		t.Fatalf("missing instance = %d %s", rec.Code, rec.Body.String())
	}
	entries, total, _ := audit.List(context.Background(), management.AuditFilter{Action: management.ActionDeleteAccount})
	if total != 1 || entries[0].Outcome != management.OutcomeFailed || entries[0].ErrorCode != "instance_not_found" {
		t.Fatalf("missing instance audit = %+v", entries)
	}
}

func TestManagementAuditQueryAcceptsDeleteAccountAction(t *testing.T) {
	audit, _ := newTestAuditStore(t)
	mux := http.NewServeMux()
	management.NewHandler(nil, audit, management.Options{}).Register(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/audit-logs?action=delete_account", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("audit query status = %d body=%s", rec.Code, rec.Body.String())
	}
}
