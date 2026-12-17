package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sarices/multica-hub/backend/internal/hub"
	"github.com/sarices/multica-hub/backend/internal/instance"
	"github.com/sarices/multica-hub/backend/internal/poller"
)

type fakeRegistry struct {
	views []instance.View
	err   error
}

func (f *fakeRegistry) List(context.Context) ([]instance.View, error) {
	if f.err != nil {
		return nil, f.err
	}
	return append([]instance.View(nil), f.views...), nil
}

func (f *fakeRegistry) Get(_ context.Context, id string) (*instance.View, error) {
	if f.err != nil {
		return nil, f.err
	}
	for _, view := range f.views {
		if view.ID == id {
			copied := view
			return &copied, nil
		}
	}
	return nil, errors.New("not found")
}

type fakeCache struct {
	states      []poller.InstanceState
	refreshedAt time.Time
	anomalies   []poller.Anomaly
}

func (f *fakeCache) Instances() []poller.InstanceState {
	out := make([]poller.InstanceState, 0, len(f.states))
	for _, state := range f.states {
		out = append(out, state.Clone())
	}
	return out
}

func (f *fakeCache) RefreshedAt() time.Time { return f.refreshedAt }

func (f *fakeCache) Anomalies() []poller.Anomaly {
	out := make([]poller.Anomaly, 0, len(f.anomalies))
	for _, anomaly := range f.anomalies {
		out = append(out, anomaly.Clone())
	}
	return out
}

type fakeGates struct {
	records map[string]hub.GateRecord
}

func (f *fakeGates) Gate(instanceID string) (hub.GateRecord, bool) {
	record, ok := f.records[instanceID]
	return record, ok
}

type testEnv struct {
	handler  http.Handler
	registry *fakeRegistry
	cache    *fakeCache
	gates    *fakeGates
	now      time.Time
}

func newTestEnv(t *testing.T, opts Options) *testEnv {
	t.Helper()
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	if opts.Now == nil {
		opts.Now = func() time.Time { return now }
	}
	if opts.Logger == nil {
		opts.Logger = testLogger(t)
	}

	alpha := instance.View{
		ID:            "inst-alpha",
		Name:          "Alpha",
		APIURL:        "http://alpha.example",
		DBHost:        "127.0.0.1",
		DBPort:        5432,
		DBName:        "multica",
		DBUser:        "multica",
		DBSSLMode:     "disable",
		Version:       "v0.16.0",
		HasOwnerPAT:   true,
		HasDBPassword: true,
		CreatedAt:     now.Add(-72 * time.Hour),
		UpdatedAt:     now.Add(-24 * time.Hour),
	}
	beta := instance.View{
		ID:        "inst-beta",
		Name:      "Beta",
		APIURL:    "http://beta.example",
		Version:   "v0.15.1",
		DBHost:    "127.0.0.1",
		DBPort:    5432,
		DBName:    "multica",
		DBUser:    "multica",
		DBSSLMode: "disable",
	}
	gamma := instance.View{
		ID:        "inst-gamma",
		Name:      "Gamma",
		APIURL:    "http://gamma.example",
		Version:   "v0.16.0",
		DBHost:    "127.0.0.1",
		DBPort:    5432,
		DBName:    "multica",
		DBUser:    "multica",
		DBSSLMode: "disable",
	}
	delta := instance.View{
		ID:        "inst-delta",
		Name:      "Delta",
		APIURL:    "http://delta.example",
		Version:   "v0.16.0",
		DBHost:    "127.0.0.1",
		DBPort:    5432,
		DBName:    "multica",
		DBUser:    "multica",
		DBSSLMode: "disable",
	}

	alphaSnapshot := &poller.Snapshot{
		Workspaces: []poller.Workspace{
			{ID: "ws-1", Name: "Core", Slug: "core-team", Description: "Core workspace", IssuePrefix: "CORE"},
			{ID: "ws-2", Name: "Ops", Slug: "ops"},
		},
		Members: []poller.Member{
			{ID: "m-1", WorkspaceID: "ws-1", UserID: "user-1", Role: "owner", Name: "Alice"},
			{ID: "m-2", WorkspaceID: "ws-1", UserID: "user-2", Role: "member", Email: "bob@example.com"},
		},
		Agents: []poller.Agent{
			{ID: "a-1", WorkspaceID: "ws-1", Name: "Coder", Status: "active", RuntimeID: "rt-1", RuntimeMode: "daemon"},
			{ID: "a-2", WorkspaceID: "ws-1", Name: "Helper", Status: "active", RuntimeID: "rt-2", RuntimeMode: "daemon"},
		},
		Issues: []poller.Issue{
			{
				ID: "i-1", WorkspaceID: "ws-1", Identifier: "CORE-1", Title: "Fix auth",
				Status: "in_progress", StatusCategory: "started", StatusName: "In Progress",
				Priority: "high", AssigneeType: "agent", AssigneeID: "a-1",
				CreatedAt: now.Add(-72 * time.Hour), UpdatedAt: now.Add(-2 * time.Hour),
			},
			{
				ID: "i-2", WorkspaceID: "ws-1", Identifier: "CORE-2", Title: "Blocked work",
				Status: "blocked", StatusCategory: "started", Priority: "urgent",
				AssigneeType: "member", AssigneeID: "user-2",
				CreatedAt: now.Add(-72 * time.Hour), UpdatedAt: now.Add(-30 * time.Hour),
			},
			{
				ID: "i-3", WorkspaceID: "ws-2", Identifier: "OPS-1", Title: "Done work",
				Status: "done", StatusCategory: "done", Priority: "none",
				CreatedAt: now.Add(-72 * time.Hour), UpdatedAt: now.Add(-time.Hour),
			},
			{
				ID: "i-4", WorkspaceID: "ws-2", Identifier: "OPS-2", Title: "Todo work",
				Status: "todo", StatusCategory: "unstarted", Priority: "low",
				AssigneeType: "member", AssigneeID: "user-1",
				CreatedAt: now.Add(-72 * time.Hour), UpdatedAt: now.Add(-48 * time.Hour),
			},
			{
				ID: "i-5", WorkspaceID: "ws-1", Identifier: "CORE-3", Title: "Review work",
				Status: "in_review", StatusCategory: "started", Priority: "medium",
				AssigneeType: "agent", AssigneeID: "a-1",
				CreatedAt: now.Add(-72 * time.Hour), UpdatedAt: now.Add(-3 * time.Hour),
			},
		},
		Autopilots: []poller.Autopilot{
			{
				ID: "ap-1", WorkspaceID: "ws-1", Title: "Daily triage", Description: "triage",
				Status: "active", AssigneeType: "agent", AssigneeID: "a-1",
				ExecutionMode: "create_issue", LastRunAt: now.Add(-time.Hour),
				LastRunStatus: "failed", TriggerKinds: []string{"schedule"},
			},
			{
				ID: "ap-2", WorkspaceID: "ws-1", Title: "Nightly", Status: "paused",
				PauseReason: "manual", AssigneeType: "agent", AssigneeID: "a-2",
				ExecutionMode: "run_only", LastRunAt: now.Add(-3 * time.Hour),
			},
		},
		AutopilotRuns: []poller.AutopilotRun{
			{
				ID: "run-1", AutopilotID: "ap-1", AutopilotName: "Daily triage",
				WorkspaceID: "ws-1", Source: "schedule", Status: "failed",
				FailureReason: "runtime offline", ReasonCode: "runtime_offline",
				TriggeredAt: now.Add(-2 * time.Hour), CompletedAt: now.Add(-2*time.Hour + 90*time.Second),
			},
			{
				ID: "run-2", AutopilotID: "ap-1", AutopilotName: "Daily triage",
				WorkspaceID: "ws-1", Source: "manual", Status: "completed",
				TriggeredAt: now.Add(-26 * time.Hour), CompletedAt: now.Add(-26*time.Hour + 30*time.Second),
			},
			{
				ID: "run-3", AutopilotID: "ap-2", AutopilotName: "Nightly",
				WorkspaceID: "ws-1", Source: "manual", Status: "completed",
				TriggeredAt: now.Add(-3 * time.Hour), CompletedAt: now.Add(-3*time.Hour + 45*time.Second),
			},
		},
		Runtimes: []poller.Runtime{
			{
				ID: "rt-1", WorkspaceID: "ws-1", Name: "mac-mini", CustomName: "Mac Mini",
				Status: "online", RuntimeMode: "daemon", Provider: "claude_code",
				DeviceInfo: "Mac mini", DaemonID: "daemon-1", LastSeenAt: now.Add(-time.Minute),
			},
			{
				ID: "rt-2", WorkspaceID: "ws-1", Name: "atelier", Status: "offline",
				RuntimeMode: "daemon", Provider: "codex", DeviceInfo: "Linux",
			},
		},
	}

	errorAnomaly := poller.Anomaly{
		ID: "an-1", Fingerprint: "inst-alpha|autopilot_run_failed|autopilot_run|run-1",
		InstanceID: "inst-alpha", InstanceName: "Alpha",
		Type: poller.AnomalyAutopilotRunFailed, Severity: poller.SeverityError,
		SubjectType: poller.SubjectAutopilotRun, SubjectID: "run-1", WorkspaceID: "ws-1",
		Title: "Autopilot 运行失败：Daily triage", Detail: "runtime offline",
		DetectedAt: now.Add(-time.Hour), RecordedAt: now.Add(-time.Hour),
	}
	warningAnomaly := poller.Anomaly{
		ID: "an-2", Fingerprint: "inst-alpha|task_stale|task|i-2",
		InstanceID: "inst-alpha", InstanceName: "Alpha",
		Type: poller.AnomalyTaskStale, Severity: poller.SeverityWarning,
		SubjectType: poller.SubjectTask, SubjectID: "i-2", WorkspaceID: "ws-1",
		Title: "任务超时未更新：CORE-2 Blocked work", Detail: "状态为 blocked，已 30 小时未更新",
		DetectedAt: now.Add(-time.Hour), RecordedAt: now.Add(-time.Hour),
	}
	betaAnomaly := poller.Anomaly{
		ID: "an-beta", Fingerprint: "inst-beta|runtime_offline|runtime|brt",
		InstanceID: "inst-beta", InstanceName: "Beta",
		Type: poller.AnomalyRuntimeOffline, Severity: poller.SeverityError,
		SubjectType: poller.SubjectRuntime, SubjectID: "brt",
		Title: "运行时离线：Beta Runtime", DetectedAt: now.Add(-time.Hour), RecordedAt: now.Add(-time.Hour),
	}

	betaSnapshot := &poller.Snapshot{
		Workspaces: []poller.Workspace{{ID: "b-ws", Name: "Beta WS"}},
		Issues:     []poller.Issue{{ID: "b-i", WorkspaceID: "b-ws", Title: "Hidden", Status: "in_progress"}},
		Runtimes:   []poller.Runtime{{ID: "brt", WorkspaceID: "b-ws", Name: "Beta Runtime", Status: "offline"}},
	}

	registry := &fakeRegistry{views: []instance.View{gamma, alpha, delta, beta}}
	cache := &fakeCache{
		refreshedAt: now.Add(-2 * time.Minute),
		states: []poller.InstanceState{
			{
				InstanceID: "inst-alpha", InstanceName: "Alpha",
				Snapshot: alphaSnapshot, FetchedAt: now.Add(-time.Minute), AttemptedAt: now.Add(-time.Minute),
				Anomalies: []poller.Anomaly{errorAnomaly, warningAnomaly},
			},
			{
				InstanceID: "inst-beta", InstanceName: "Beta",
				Snapshot: betaSnapshot, FetchedAt: now.Add(-time.Minute), AttemptedAt: now.Add(-time.Minute),
				Anomalies: []poller.Anomaly{betaAnomaly},
			},
			{
				InstanceID: "inst-gamma", InstanceName: "Gamma",
				AttemptedAt: now.Add(-time.Minute), LastError: "multica api 401 unauthorized",
			},
		},
		anomalies: []poller.Anomaly{errorAnomaly, warningAnomaly, betaAnomaly},
	}
	gates := &fakeGates{records: map[string]hub.GateRecord{
		"inst-alpha": {
			InstanceID: "inst-alpha", CheckedAt: now.Add(-time.Minute), Version: "v0.16.0",
			Known: true, Supported: true, Migrations: 855, LatestMigration: "831_cli_login_code_consumed_idx",
		},
		"inst-beta": {
			InstanceID: "inst-beta", CheckedAt: now.Add(-time.Minute), Version: "v0.15.1",
			Known: true, Supported: false, Unsupported: true, Migrations: 842,
			Err: "unsupported Multica version v0.15.1: this hub supports v0.16.0; upgrade the instance or add support for v0.15.1",
		},
		"inst-gamma": {
			InstanceID: "inst-gamma", CheckedAt: now.Add(-time.Minute), Version: "v0.16.0",
			Known: true, Supported: true, Migrations: 855,
		},
	}}

	mux := http.NewServeMux()
	NewHandler(registry, cache, gates, opts).Register(mux)
	return &testEnv{handler: mux, registry: registry, cache: cache, gates: gates, now: now}
}

func testLogger(t *testing.T) *log.Logger {
	t.Helper()
	return log.New(io.Discard, "", 0)
}

func (e *testEnv) get(t *testing.T, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	return rec
}

func decodeJSON[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode JSON (status %d): %v\nbody: %s", rec.Code, err, rec.Body.String())
	}
	return out
}

func findSummary(t *testing.T, items []InstanceSummary, id string) InstanceSummary {
	t.Helper()
	for _, item := range items {
		if item.ID == id {
			return item
		}
	}
	t.Fatalf("instance %q not found", id)
	return InstanceSummary{}
}

func assertNoSecretKeys(t *testing.T, body []byte) {
	t.Helper()
	var decoded any
	if err := json.Unmarshal(body, &decoded); err != nil {
		t.Fatalf("decode body for secret check: %v", err)
	}
	var walk func(any)
	walk = func(value any) {
		switch typed := value.(type) {
		case map[string]any:
			for key, child := range typed {
				if key == "owner_pat" || key == "db_password" {
					t.Errorf("response leaked secret field %q", key)
				}
				walk(child)
			}
		case []any:
			for _, child := range typed {
				walk(child)
			}
		}
	}
	walk(decoded)
}

func TestOverviewAggregatesLiveDataAndExcludesUnsupported(t *testing.T) {
	env := newTestEnv(t, Options{RecentIssuesLimit: 3})
	rec := env.get(t, "/api/overview")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	assertNoSecretKeys(t, rec.Body.Bytes())

	overview := decodeJSON[Overview](t, rec)
	if overview.RefreshIntervalSeconds != 60 {
		t.Fatalf("refresh_interval_seconds = %d, want 60", overview.RefreshIntervalSeconds)
	}
	if !overview.GeneratedAt.Equal(env.now) {
		t.Fatalf("generated_at = %v, want %v", overview.GeneratedAt, env.now)
	}
	if !overview.RefreshedAt.Equal(env.now.Add(-2 * time.Minute)) {
		t.Fatalf("refreshed_at = %v, want %v", overview.RefreshedAt, env.now.Add(-2*time.Minute))
	}
	kpi := overview.KPI
	if kpi.Instances != 4 || kpi.OnlineInstances != 1 || kpi.ErrorInstances != 1 ||
		kpi.UnsupportedInstances != 1 || kpi.PendingInstances != 1 {
		t.Fatalf("instance KPI = %+v", kpi)
	}
	if kpi.Workspaces != 2 || kpi.Members != 2 || kpi.Agents != 2 {
		t.Fatalf("entity KPI = %+v", kpi)
	}
	if kpi.Issues != 5 || kpi.TodoIssues != 1 || kpi.InProgressIssues != 1 ||
		kpi.InReviewIssues != 1 || kpi.BlockedIssues != 1 || kpi.DoneIssues != 1 || kpi.CancelledIssues != 0 {
		t.Fatalf("issue KPI = %+v", kpi)
	}
	if kpi.Autopilots != 2 || kpi.AutopilotRuns != 3 || kpi.FailedAutopilotRuns != 1 {
		t.Fatalf("autopilot KPI = %+v", kpi)
	}
	if kpi.Runtimes != 2 || kpi.OnlineRuntimes != 1 || kpi.OfflineRuntimes != 1 {
		t.Fatalf("runtime KPI = %+v", kpi)
	}
	if kpi.Anomalies != 2 || kpi.ErrorAnomalies != 1 || kpi.WarningAnomalies != 1 {
		t.Fatalf("anomaly KPI = %+v", kpi)
	}

	wantStatuses := map[string]int{
		"todo": 1, "in_progress": 1, "in_review": 1, "blocked": 1, "done": 1, "cancelled": 0,
	}
	for status, want := range wantStatuses {
		if got := overview.IssuesByStatus[status]; got != want {
			t.Errorf("issues_by_status[%q] = %d, want %d", status, got, want)
		}
	}
	if overview.AnomaliesByType[string(poller.AnomalyAutopilotRunFailed)] != 1 ||
		overview.AnomaliesByType[string(poller.AnomalyTaskStale)] != 1 {
		t.Fatalf("anomalies_by_type = %v", overview.AnomaliesByType)
	}
	if len(overview.Anomalies) != 2 {
		t.Fatalf("anomalies = %d, want 2 (unsupported instance anomalies hidden)", len(overview.Anomalies))
	}
	for _, anomaly := range overview.Anomalies {
		if anomaly.InstanceID == "inst-beta" {
			t.Fatalf("unsupported instance anomaly leaked: %+v", anomaly)
		}
	}

	if len(overview.RecentIssues) != 3 {
		t.Fatalf("recent_issues = %d, want 3", len(overview.RecentIssues))
	}
	wantRecent := []string{"i-3", "i-1", "i-5"}
	for i, want := range wantRecent {
		if overview.RecentIssues[i].ID != want {
			t.Errorf("recent_issues[%d] = %s, want %s", i, overview.RecentIssues[i].ID, want)
		}
	}
	if got := overview.RecentIssues[1]; got.AssigneeName != "Coder" || got.StatusCategory != "started" {
		t.Fatalf("recent issue enrichment = %+v", got)
	}

	alpha := findSummary(t, overview.Instances, "inst-alpha")
	if alpha.Status != "ok" || !alpha.Healthy || !alpha.VersionSupported || alpha.Error != "" {
		t.Fatalf("alpha summary = %+v", alpha)
	}
	if alpha.ActiveAnomalies != 2 {
		t.Fatalf("alpha active anomalies = %d, want 2", alpha.ActiveAnomalies)
	}
	if alpha.Counts.Workspaces != 2 || alpha.Counts.Members != 2 || alpha.Counts.Agents != 2 ||
		alpha.Counts.Issues != 5 || alpha.Counts.IssuesInProgress != 1 || alpha.Counts.IssuesBlocked != 1 ||
		alpha.Counts.Autopilots != 2 || alpha.Counts.AutopilotsActive != 1 || alpha.Counts.AutopilotsPaused != 1 ||
		alpha.Counts.AutopilotRuns != 3 || alpha.Counts.AutopilotRunsFailed != 1 ||
		alpha.Counts.Runtimes != 2 || alpha.Counts.RuntimesOnline != 1 || alpha.Counts.RuntimesOffline != 1 {
		t.Fatalf("alpha counts = %+v", alpha.Counts)
	}
	if !alpha.FetchedAt.Equal(env.now.Add(-time.Minute)) {
		t.Fatalf("alpha fetched_at = %v", alpha.FetchedAt)
	}

	beta := findSummary(t, overview.Instances, "inst-beta")
	if beta.Status != "unsupported" || beta.Healthy || beta.VersionSupported || beta.Error == "" {
		t.Fatalf("beta summary = %+v", beta)
	}
	if beta.Counts != (InstanceCounts{}) || beta.ActiveAnomalies != 0 {
		t.Fatalf("unsupported beta should not expose counts/anomalies: %+v", beta)
	}
	if beta.Version != "v0.15.1" {
		t.Fatalf("beta version = %q, want gate version v0.15.1", beta.Version)
	}

	gamma := findSummary(t, overview.Instances, "inst-gamma")
	if gamma.Status != "error" || gamma.Healthy || gamma.Error != "multica api 401 unauthorized" || !gamma.VersionSupported {
		t.Fatalf("gamma summary = %+v", gamma)
	}

	delta := findSummary(t, overview.Instances, "inst-delta")
	if delta.Status != "pending" || delta.Healthy || !delta.VersionSupported {
		t.Fatalf("delta summary = %+v", delta)
	}
}

func TestInstancesQueries(t *testing.T) {
	env := newTestEnv(t, Options{})
	rec := env.get(t, "/api/instances")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	assertNoSecretKeys(t, rec.Body.Bytes())
	all := decodeJSON[InstancesResponse](t, rec)
	if all.Total != 4 || len(all.Instances) != 4 || all.Limit != defaultSmallLimit || all.Offset != 0 {
		t.Fatalf("instances response = total %d len %d limit %d offset %d", all.Total, len(all.Instances), all.Limit, all.Offset)
	}
	wantOrder := []string{"Alpha", "Beta", "Delta", "Gamma"}
	for i, want := range wantOrder {
		if all.Instances[i].Name != want {
			t.Errorf("instances[%d].Name = %q, want %q", i, all.Instances[i].Name, want)
		}
	}

	okResp := decodeJSON[InstancesResponse](t, env.get(t, "/api/instances?status=ok"))
	if okResp.Total != 1 || len(okResp.Instances) != 1 || okResp.Instances[0].ID != "inst-alpha" {
		t.Fatalf("status=ok filtered = %+v", okResp)
	}

	byID := decodeJSON[InstancesResponse](t, env.get(t, "/api/instances?instance_id=inst-alpha"))
	if byID.Total != 1 || len(byID.Instances) != 1 || byID.Instances[0].ID != "inst-alpha" {
		t.Fatalf("instance_id filtered = %+v", byID)
	}

	byIDs := decodeJSON[InstancesResponse](t, env.get(t, "/api/instances?instance_ids=inst-gamma,inst-alpha"))
	if byIDs.Total != 2 || len(byIDs.Instances) != 2 ||
		byIDs.Instances[0].ID != "inst-alpha" || byIDs.Instances[1].ID != "inst-gamma" {
		t.Fatalf("instance_ids filtered = %+v", byIDs)
	}

	combinedIDs := decodeJSON[InstancesResponse](t, env.get(t, "/api/instances?instance_id=inst-alpha&instance_ids=inst-delta,inst-gamma"))
	if combinedIDs.Total != 3 {
		t.Fatalf("combined instance_id/instance_ids total = %d, want 3", combinedIDs.Total)
	}

	byIDsAndStatus := decodeJSON[InstancesResponse](t, env.get(t, "/api/instances?instance_ids=inst-alpha,inst-gamma&status=ok"))
	if byIDsAndStatus.Total != 1 || byIDsAndStatus.Instances[0].ID != "inst-alpha" {
		t.Fatalf("instance_ids+status filtered = %+v", byIDsAndStatus)
	}

	noInstances := decodeJSON[InstancesResponse](t, env.get(t, "/api/instances?instance_id=nonexistent"))
	if noInstances.Total != 0 || len(noInstances.Instances) != 0 || noInstances.Instances == nil {
		t.Fatalf("nonexistent instance_id filtered = %+v", noInstances)
	}

	search := decodeJSON[InstancesResponse](t, env.get(t, "/api/instances?q=gamma"))
	if search.Total != 1 || search.Instances[0].ID != "inst-gamma" {
		t.Fatalf("q=gamma filtered = %+v", search)
	}

	page := decodeJSON[InstancesResponse](t, env.get(t, "/api/instances?limit=2&offset=1"))
	if page.Total != 4 || len(page.Instances) != 2 || page.Limit != 2 || page.Offset != 1 {
		t.Fatalf("pagination = %+v", page)
	}
	if page.Instances[0].Name != "Beta" || page.Instances[1].Name != "Delta" {
		t.Fatalf("pagination order = %v, %v", page.Instances[0].Name, page.Instances[1].Name)
	}

	single := env.get(t, "/api/instances/inst-alpha")
	if single.Code != http.StatusOK {
		t.Fatalf("single status = %d", single.Code)
	}
	assertNoSecretKeys(t, single.Body.Bytes())
	summary := decodeJSON[InstanceSummary](t, single)
	if summary.ID != "inst-alpha" || summary.Status != "ok" || summary.Counts.Issues != 5 {
		t.Fatalf("single summary = %+v", summary)
	}

	missing := env.get(t, "/api/instances/missing")
	if missing.Code != http.StatusNotFound {
		t.Fatalf("missing status = %d, want 404", missing.Code)
	}
	assertErrorCode(t, missing, "instance_not_found")
}

func TestWorkspaceAndMemberEndpoints(t *testing.T) {
	env := newTestEnv(t, Options{})

	rec := env.get(t, "/api/workspaces")
	if rec.Code != http.StatusOK {
		t.Fatalf("workspaces status = %d, body = %s", rec.Code, rec.Body.String())
	}
	assertNoSecretKeys(t, rec.Body.Bytes())
	all := decodeJSON[WorkspacesResponse](t, rec)
	if all.Total != 2 || len(all.Workspaces) != 2 || all.Limit != defaultSmallLimit || all.Offset != 0 {
		t.Fatalf("workspaces response = total %d len %d limit %d offset %d", all.Total, len(all.Workspaces), all.Limit, all.Offset)
	}
	if all.RefreshedAt.IsZero() {
		t.Fatalf("workspaces refreshed_at is zero")
	}
	core := all.Workspaces[0]
	if core.ID != "ws-1" || core.Name != "Core" || core.Slug != "core-team" ||
		core.Description != "Core workspace" || core.IssuePrefix != "CORE" ||
		core.InstanceID != "inst-alpha" || core.InstanceName != "Alpha" || core.MemberCount != 2 {
		t.Fatalf("workspace ws-1 = %+v", core)
	}
	ops := all.Workspaces[1]
	if ops.ID != "ws-2" || ops.Name != "Ops" || ops.Slug != "ops" ||
		ops.InstanceID != "inst-alpha" || ops.InstanceName != "Alpha" || ops.MemberCount != 0 {
		t.Fatalf("workspace ws-2 = %+v", ops)
	}
	for _, item := range all.Workspaces {
		if item.ID == "b-ws" {
			t.Fatalf("workspace from unsupported instance leaked: %+v", item)
		}
	}

	byInstance := decodeJSON[WorkspacesResponse](t, env.get(t, "/api/workspaces?instance_id=inst-alpha"))
	if byInstance.Total != 2 || len(byInstance.Workspaces) != 2 {
		t.Fatalf("workspaces instance_id=inst-alpha = %+v", byInstance)
	}
	byWorkspace := decodeJSON[WorkspacesResponse](t, env.get(t, "/api/workspaces?workspace_id=ws-2"))
	if byWorkspace.Total != 1 || len(byWorkspace.Workspaces) != 1 || byWorkspace.Workspaces[0].ID != "ws-2" {
		t.Fatalf("workspaces workspace_id=ws-2 = %+v", byWorkspace)
	}
	bySlug := decodeJSON[WorkspacesResponse](t, env.get(t, "/api/workspaces?q=core-team"))
	if bySlug.Total != 1 || bySlug.Workspaces[0].ID != "ws-1" {
		t.Fatalf("workspaces q=core-team = %+v", bySlug)
	}
	for _, raw := range []string{
		"/api/workspaces?instance_id=inst-gamma",
		"/api/workspaces?instance_id=inst-delta",
		"/api/workspaces?instance_id=inst-beta",
		"/api/workspaces?instance_id=nonexistent",
	} {
		empty := decodeJSON[WorkspacesResponse](t, env.get(t, raw))
		if empty.Total != 0 || len(empty.Workspaces) != 0 || empty.Workspaces == nil {
			t.Fatalf("%s = %+v, want empty non-nil workspaces", raw, empty)
		}
	}
	wsPage := decodeJSON[WorkspacesResponse](t, env.get(t, "/api/workspaces?limit=1&offset=1"))
	if wsPage.Total != 2 || len(wsPage.Workspaces) != 1 || wsPage.Limit != 1 || wsPage.Offset != 1 || wsPage.Workspaces[0].ID != "ws-2" {
		t.Fatalf("workspaces pagination = %+v", wsPage)
	}
	wsBad := env.get(t, "/api/workspaces?limit=abc")
	if wsBad.Code != http.StatusBadRequest {
		t.Fatalf("workspaces invalid limit status = %d, want 400", wsBad.Code)
	}
	assertQueryError(t, wsBad, "limit")

	membersRec := env.get(t, "/api/members")
	if membersRec.Code != http.StatusOK {
		t.Fatalf("members status = %d, body = %s", membersRec.Code, membersRec.Body.String())
	}
	assertNoSecretKeys(t, membersRec.Body.Bytes())
	members := decodeJSON[MembersResponse](t, membersRec)
	if members.Total != 2 || len(members.Members) != 2 || members.Limit != defaultSmallLimit || members.Offset != 0 {
		t.Fatalf("members response = total %d len %d limit %d offset %d", members.Total, len(members.Members), members.Limit, members.Offset)
	}
	alice := members.Members[0]
	if alice.ID != "m-1" || alice.UserID != "user-1" || alice.Role != "owner" || alice.Name != "Alice" ||
		alice.WorkspaceID != "ws-1" || alice.WorkspaceName != "Core" ||
		alice.InstanceID != "inst-alpha" || alice.InstanceName != "Alpha" {
		t.Fatalf("member m-1 = %+v", alice)
	}
	if alice.ID == alice.UserID {
		t.Fatalf("member id must be the member row id, not user_id: %+v", alice)
	}
	bob := members.Members[1]
	if bob.ID != "m-2" || bob.UserID != "user-2" || bob.Role != "member" || bob.Email != "bob@example.com" ||
		bob.WorkspaceID != "ws-1" || bob.WorkspaceName != "Core" {
		t.Fatalf("member m-2 = %+v", bob)
	}

	byMemberInstance := decodeJSON[MembersResponse](t, env.get(t, "/api/members?instance_id=inst-alpha"))
	if byMemberInstance.Total != 2 || len(byMemberInstance.Members) != 2 {
		t.Fatalf("members instance_id=inst-alpha = %+v", byMemberInstance)
	}
	byWorkspaceFilter := decodeJSON[MembersResponse](t, env.get(t, "/api/members?instance_id=inst-alpha&workspace_id=ws-1"))
	if byWorkspaceFilter.Total != 2 || len(byWorkspaceFilter.Members) != 2 {
		t.Fatalf("members workspace_id=ws-1 = %+v", byWorkspaceFilter)
	}
	noMembers := decodeJSON[MembersResponse](t, env.get(t, "/api/members?workspace_id=ws-2"))
	if noMembers.Total != 0 || len(noMembers.Members) != 0 || noMembers.Members == nil {
		t.Fatalf("members workspace_id=ws-2 = %+v, want empty non-nil members", noMembers)
	}
	bySearch := decodeJSON[MembersResponse](t, env.get(t, "/api/members?q=bob"))
	if bySearch.Total != 1 || bySearch.Members[0].ID != "m-2" {
		t.Fatalf("members q=bob = %+v", bySearch)
	}
	byRole := decodeJSON[MembersResponse](t, env.get(t, "/api/members?q=owner"))
	if byRole.Total != 1 || byRole.Members[0].ID != "m-1" {
		t.Fatalf("members q=owner = %+v", byRole)
	}
	for _, raw := range []string{
		"/api/members?instance_id=inst-gamma",
		"/api/members?instance_id=inst-delta",
		"/api/members?instance_id=inst-beta",
		"/api/members?instance_id=nonexistent",
	} {
		empty := decodeJSON[MembersResponse](t, env.get(t, raw))
		if empty.Total != 0 || len(empty.Members) != 0 || empty.Members == nil {
			t.Fatalf("%s = %+v, want empty non-nil members", raw, empty)
		}
	}
	memberPage := decodeJSON[MembersResponse](t, env.get(t, "/api/members?limit=1&offset=1"))
	if memberPage.Total != 2 || len(memberPage.Members) != 1 || memberPage.Limit != 1 || memberPage.Offset != 1 || memberPage.Members[0].ID != "m-2" {
		t.Fatalf("members pagination = %+v", memberPage)
	}
	memberBad := env.get(t, "/api/members?offset=-1")
	if memberBad.Code != http.StatusBadRequest {
		t.Fatalf("members invalid offset status = %d, want 400", memberBad.Code)
	}
	assertQueryError(t, memberBad, "offset")
}

func TestTasksQueriesFiltersFacetsAndPagination(t *testing.T) {
	env := newTestEnv(t, Options{})
	rec := env.get(t, "/api/tasks")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	all := decodeJSON[IssuesResponse](t, rec)
	if all.Total != 5 || len(all.Issues) != 5 || all.Limit != defaultIssueLimit || all.Offset != 0 {
		t.Fatalf("tasks response = %+v", all)
	}
	if all.Issues[0].ID != "i-3" || all.Issues[1].ID != "i-1" || all.Issues[2].ID != "i-5" ||
		all.Issues[3].ID != "i-2" || all.Issues[4].ID != "i-4" {
		t.Fatalf("unexpected task order: %+v", all.Issues)
	}
	if all.Issues[1].StatusCategory != "started" || all.Issues[1].AssigneeName != "Coder" ||
		all.Issues[1].WorkspaceName != "Core" || all.Issues[1].InstanceName != "Alpha" {
		t.Fatalf("task enrichment = %+v", all.Issues[1])
	}
	if all.Issues[3].AssigneeName != "bob@example.com" || !all.Issues[3].Stale {
		t.Fatalf("blocked task enrichment = %+v", all.Issues[3])
	}
	if all.Facets.ByInstance["inst-alpha"] != 5 || all.Facets.ByStatus["done"] != 1 ||
		all.Facets.ByPriority["none"] != 1 || all.Facets.ByPriority["urgent"] != 1 {
		t.Fatalf("unfiltered facets = %+v", all.Facets)
	}

	progress := decodeJSON[IssuesResponse](t, env.get(t, "/api/tasks?status=in_progress"))
	if progress.Total != 1 || len(progress.Issues) != 1 || progress.Issues[0].ID != "i-1" {
		t.Fatalf("status=in_progress = %+v", progress)
	}
	if progress.Facets.ByStatus["done"] != 1 || progress.Facets.ByStatus["in_progress"] != 1 {
		t.Fatalf("facets should be computed before status filter: %+v", progress.Facets)
	}

	multi := decodeJSON[IssuesResponse](t, env.get(t, "/api/tasks?statuses=in_progress,blocked"))
	if multi.Total != 2 {
		t.Fatalf("multi status total = %d, want 2", multi.Total)
	}

	urgent := decodeJSON[IssuesResponse](t, env.get(t, "/api/tasks?priority=urgent"))
	if urgent.Total != 1 || urgent.Issues[0].ID != "i-2" {
		t.Fatalf("priority=urgent = %+v", urgent)
	}

	agents := decodeJSON[IssuesResponse](t, env.get(t, "/api/tasks?assignee_type=agent"))
	if agents.Total != 2 {
		t.Fatalf("assignee_type=agent total = %d, want 2", agents.Total)
	}

	search := decodeJSON[IssuesResponse](t, env.get(t, "/api/tasks?q=blocked"))
	if search.Total != 1 || search.Issues[0].ID != "i-2" {
		t.Fatalf("q=blocked = %+v", search)
	}

	unsupported := decodeJSON[IssuesResponse](t, env.get(t, "/api/tasks?instance_id=inst-beta"))
	if unsupported.Total != 0 || len(unsupported.Issues) != 0 {
		t.Fatalf("unsupported instance tasks = %+v", unsupported)
	}

	workspace := decodeJSON[IssuesResponse](t, env.get(t, "/api/tasks?workspace_id=ws-2"))
	if workspace.Total != 2 || workspace.Issues[0].ID != "i-3" || workspace.Issues[1].ID != "i-4" {
		t.Fatalf("workspace filter = %+v", workspace)
	}

	page := decodeJSON[IssuesResponse](t, env.get(t, "/api/tasks?limit=2&offset=1"))
	if page.Total != 5 || len(page.Issues) != 2 || page.Issues[0].ID != "i-1" || page.Issues[1].ID != "i-5" {
		t.Fatalf("task pagination = %+v", page)
	}

	alias := decodeJSON[IssuesResponse](t, env.get(t, "/api/issues"))
	if alias.Total != 5 {
		t.Fatalf("/api/issues alias total = %d, want 5", alias.Total)
	}

	badLimit := env.get(t, "/api/tasks?limit=abc")
	if badLimit.Code != http.StatusBadRequest {
		t.Fatalf("invalid limit status = %d, want 400", badLimit.Code)
	}
	assertQueryError(t, badLimit, "limit")

	negOffset := env.get(t, "/api/tasks?offset=-1")
	if negOffset.Code != http.StatusBadRequest {
		t.Fatalf("invalid offset status = %d, want 400", negOffset.Code)
	}
	assertQueryError(t, negOffset, "offset")
}

func TestAutopilotAndRunEndpoints(t *testing.T) {
	env := newTestEnv(t, Options{})
	autopilotsRec := env.get(t, "/api/autopilots")
	if autopilotsRec.Code != http.StatusOK {
		t.Fatalf("autopilots status = %d, body = %s", autopilotsRec.Code, autopilotsRec.Body.String())
	}
	autopilots := decodeJSON[AutopilotsResponse](t, autopilotsRec)
	if autopilots.Total != 2 || len(autopilots.Autopilots) != 2 {
		t.Fatalf("autopilots = %+v", autopilots)
	}
	ap1 := autopilots.Autopilots[0]
	if ap1.ID != "ap-1" || ap1.AssigneeName != "Coder" || ap1.LastRunStatus != "failed" ||
		ap1.LatestRunID != "run-1" || ap1.LatestRunStatus != "failed" || ap1.RecentRunCount != 2 ||
		len(ap1.TriggerKinds) != 1 || ap1.TriggerKinds[0] != "schedule" {
		t.Fatalf("ap-1 = %+v", ap1)
	}
	ap2 := autopilots.Autopilots[1]
	if ap2.ID != "ap-2" || ap2.Status != "paused" || ap2.PauseReason != "manual" ||
		ap2.LatestRunID != "run-3" || ap2.RecentRunCount != 1 {
		t.Fatalf("ap-2 = %+v", ap2)
	}

	paused := decodeJSON[AutopilotsResponse](t, env.get(t, "/api/autopilots?status=paused"))
	if paused.Total != 1 || paused.Autopilots[0].ID != "ap-2" {
		t.Fatalf("status=paused = %+v", paused)
	}
	search := decodeJSON[AutopilotsResponse](t, env.get(t, "/api/autopilots?q=nightly"))
	if search.Total != 1 || search.Autopilots[0].ID != "ap-2" {
		t.Fatalf("q=nightly = %+v", search)
	}

	runsRec := env.get(t, "/api/autopilot-runs")
	if runsRec.Code != http.StatusOK {
		t.Fatalf("runs status = %d, body = %s", runsRec.Code, runsRec.Body.String())
	}
	runs := decodeJSON[AutopilotRunsResponse](t, runsRec)
	if runs.Total != 3 || len(runs.Runs) != 3 || runs.Runs[0].ID != "run-1" ||
		runs.Runs[1].ID != "run-3" || runs.Runs[2].ID != "run-2" {
		t.Fatalf("runs order = %+v", runs.Runs)
	}
	if runs.Runs[0].AutopilotName != "Daily triage" || runs.Runs[0].WorkspaceName != "Core" ||
		!runs.Runs[0].Failed || runs.Runs[0].DurationMS != 90000 || runs.Runs[0].FailureReason != "runtime offline" {
		t.Fatalf("run-1 = %+v", runs.Runs[0])
	}
	if runs.Runs[1].DurationMS != 45000 || runs.Runs[2].DurationMS != 30000 {
		t.Fatalf("durations = %d, %d", runs.Runs[1].DurationMS, runs.Runs[2].DurationMS)
	}

	failed := decodeJSON[AutopilotRunsResponse](t, env.get(t, "/api/autopilot-runs?status=failed"))
	if failed.Total != 1 || failed.Runs[0].ID != "run-1" {
		t.Fatalf("status=failed = %+v", failed)
	}
	byAutopilot := decodeJSON[AutopilotRunsResponse](t, env.get(t, "/api/autopilot-runs?autopilot_id=ap-2"))
	if byAutopilot.Total != 1 || byAutopilot.Runs[0].ID != "run-3" {
		t.Fatalf("autopilot_id=ap-2 = %+v", byAutopilot)
	}
	pathRuns := decodeJSON[AutopilotRunsResponse](t, env.get(t, "/api/autopilots/ap-1/runs"))
	if pathRuns.Total != 2 || pathRuns.Runs[0].ID != "run-1" || pathRuns.Runs[1].ID != "run-2" {
		t.Fatalf("autopilots/ap-1/runs = %+v", pathRuns)
	}
	page := decodeJSON[AutopilotRunsResponse](t, env.get(t, "/api/autopilot-runs?limit=1&offset=1"))
	if page.Total != 3 || len(page.Runs) != 1 || page.Runs[0].ID != "run-3" {
		t.Fatalf("run pagination = %+v", page)
	}
}

func TestRuntimesAgentsAndAnomaliesEndpoints(t *testing.T) {
	env := newTestEnv(t, Options{})
	runtimesRec := env.get(t, "/api/runtimes")
	if runtimesRec.Code != http.StatusOK {
		t.Fatalf("runtimes status = %d, body = %s", runtimesRec.Code, runtimesRec.Body.String())
	}
	runtimes := decodeJSON[RuntimesResponse](t, runtimesRec)
	if runtimes.Total != 2 || len(runtimes.Runtimes) != 2 {
		t.Fatalf("runtimes = %+v", runtimes)
	}
	if runtimes.Runtimes[0].ID != "rt-2" || runtimes.Runtimes[1].ID != "rt-1" {
		t.Fatalf("runtime order = %+v", runtimes.Runtimes)
	}
	rt1 := runtimes.Runtimes[1]
	if !rt1.Online || rt1.CustomName != "Mac Mini" || rt1.AgentCount != 1 ||
		len(rt1.AgentNames) != 1 || rt1.AgentNames[0] != "Coder" || rt1.WorkspaceName != "Core" {
		t.Fatalf("runtime rt-1 = %+v", rt1)
	}
	if runtimes.Runtimes[0].Online || runtimes.Runtimes[0].AgentCount != 1 ||
		runtimes.Runtimes[0].AgentNames[0] != "Helper" {
		t.Fatalf("runtime rt-2 = %+v", runtimes.Runtimes[0])
	}

	online := decodeJSON[RuntimesResponse](t, env.get(t, "/api/runtimes?status=online"))
	if online.Total != 1 || online.Runtimes[0].ID != "rt-1" {
		t.Fatalf("status=online = %+v", online)
	}
	provider := decodeJSON[RuntimesResponse](t, env.get(t, "/api/runtimes?provider=codex"))
	if provider.Total != 1 || provider.Runtimes[0].ID != "rt-2" {
		t.Fatalf("provider=codex = %+v", provider)
	}
	search := decodeJSON[RuntimesResponse](t, env.get(t, "/api/runtimes?q=mac"))
	if search.Total != 1 || search.Runtimes[0].ID != "rt-1" {
		t.Fatalf("q=mac = %+v", search)
	}

	agents := decodeJSON[AgentsResponse](t, env.get(t, "/api/agents"))
	if agents.Total != 2 || len(agents.Agents) != 2 || agents.Agents[0].Name != "Coder" || agents.Agents[1].Name != "Helper" {
		t.Fatalf("agents = %+v", agents)
	}
	if agents.Agents[0].RuntimeID != "rt-1" || agents.Agents[0].InstanceName != "Alpha" {
		t.Fatalf("agent enrichment = %+v", agents.Agents[0])
	}
	wsAgents := decodeJSON[AgentsResponse](t, env.get(t, "/api/agents?workspace_id=ws-1"))
	if wsAgents.Total != 2 {
		t.Fatalf("agents workspace filter total = %d, want 2", wsAgents.Total)
	}

	anomaliesRec := env.get(t, "/api/anomalies")
	if anomaliesRec.Code != http.StatusOK {
		t.Fatalf("anomalies status = %d, body = %s", anomaliesRec.Code, anomaliesRec.Body.String())
	}
	anomalies := decodeJSON[AnomaliesResponse](t, anomaliesRec)
	if anomalies.Total != 2 || len(anomalies.Anomalies) != 2 {
		t.Fatalf("anomalies = %+v", anomalies)
	}
	for _, anomaly := range anomalies.Anomalies {
		if anomaly.InstanceID == "inst-beta" {
			t.Fatalf("unsupported anomaly leaked: %+v", anomaly)
		}
	}
	if anomalies.Anomalies[0].Severity != poller.SeverityError || anomalies.Anomalies[1].Severity != poller.SeverityWarning {
		t.Fatalf("anomaly order = %+v", anomalies.Anomalies)
	}
	warnings := decodeJSON[AnomaliesResponse](t, env.get(t, "/api/anomalies?severity=warning"))
	if warnings.Total != 1 || warnings.Anomalies[0].ID != "an-2" {
		t.Fatalf("severity=warning = %+v", warnings)
	}
	byType := decodeJSON[AnomaliesResponse](t, env.get(t, "/api/anomalies?type=runtime_offline"))
	if byType.Total != 0 {
		t.Fatalf("type=runtime_offline (only on unsupported instance) total = %d, want 0", byType.Total)
	}
	wsAnomalies := decodeJSON[AnomaliesResponse](t, env.get(t, "/api/anomalies?workspace_id=ws-1"))
	if wsAnomalies.Total != 2 || len(wsAnomalies.Anomalies) != 2 {
		t.Fatalf("workspace_id=ws-1 = %+v", wsAnomalies)
	}
	wsMissing := decodeJSON[AnomaliesResponse](t, env.get(t, "/api/anomalies?workspace_id=ws-2"))
	if wsMissing.Total != 0 || len(wsMissing.Anomalies) != 0 || wsMissing.Anomalies == nil {
		t.Fatalf("workspace_id=ws-2 = %+v", wsMissing)
	}
	wsMulti := decodeJSON[AnomaliesResponse](t, env.get(t, "/api/anomalies?workspace_ids=ws-2,ws-1"))
	if wsMulti.Total != 2 || len(wsMulti.Anomalies) != 2 {
		t.Fatalf("workspace_ids=ws-2,ws-1 = %+v", wsMulti)
	}
	stale := decodeJSON[AnomaliesResponse](t, env.get(t, "/api/anomalies?q=stale"))
	if stale.Total != 1 || stale.Anomalies[0].ID != "an-2" {
		t.Fatalf("q=stale = %+v", stale)
	}
	page := decodeJSON[AnomaliesResponse](t, env.get(t, "/api/anomalies?limit=1&offset=1"))
	if page.Total != 2 || len(page.Anomalies) != 1 || page.Anomalies[0].ID != "an-2" {
		t.Fatalf("anomaly pagination = %+v", page)
	}
}

func TestFilterAnomaliesHonorsWorkspaceFilter(t *testing.T) {
	items := []poller.Anomaly{
		{ID: "a1", InstanceID: "inst-alpha", WorkspaceID: "ws-1", Type: poller.AnomalyTaskStale, Severity: poller.SeverityWarning, SubjectType: poller.SubjectTask},
		{ID: "a2", InstanceID: "inst-alpha", WorkspaceID: "ws-2", Type: poller.AnomalyTaskStale, Severity: poller.SeverityWarning, SubjectType: poller.SubjectTask},
		{ID: "a3", InstanceID: "inst-alpha", WorkspaceID: "ws-2", Type: poller.AnomalyRuntimeOffline, Severity: poller.SeverityError, SubjectType: poller.SubjectRuntime},
	}
	cases := []struct {
		raw  string
		want []string
	}{
		{"workspace_id=ws-1", []string{"a1"}},
		{"workspace_ids=ws-1,ws-2&type=task_stale", []string{"a1", "a2"}},
		{"workspace_id=ws-2&workspace_id=ws-1", []string{"a1", "a2", "a3"}},
		{"workspace_id=missing", []string{}},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodGet, "/api/anomalies?"+tc.raw, nil)
		query, err := parseListQuery(req, defaultSmallLimit)
		if err != nil {
			t.Fatalf("parseListQuery(%q): %v", tc.raw, err)
		}
		got := filterAnomalies(items, query)
		if len(got) != len(tc.want) {
			t.Fatalf("filterAnomalies(%q) len = %d, want %d (%+v)", tc.raw, len(got), len(tc.want), got)
		}
		for i, wantID := range tc.want {
			if got[i].ID != wantID {
				t.Fatalf("filterAnomalies(%q)[%d] = %q, want %q", tc.raw, i, got[i].ID, wantID)
			}
		}
	}
}

func TestInternalErrorEnvelope(t *testing.T) {
	env := newTestEnv(t, Options{})
	env.registry.err = errors.New("sqlite is locked")
	failed := env.get(t, "/api/overview")
	if failed.Code != http.StatusInternalServerError {
		t.Fatalf("registry error status = %d, want 500", failed.Code)
	}
	assertErrorCode(t, failed, "internal_error")
	if strings.Contains(failed.Body.String(), "sqlite is locked") {
		t.Fatalf("internal error detail leaked: %s", failed.Body.String())
	}
}

func assertErrorCode(t *testing.T, rec *httptest.ResponseRecorder, wantCode string) {
	t.Helper()
	body := decodeJSON[struct {
		Error struct {
			Code    string            `json:"code"`
			Message string            `json:"message"`
			Fields  map[string]string `json:"fields"`
		} `json:"error"`
	}](t, rec)
	if body.Error.Code != wantCode {
		t.Fatalf("error.code = %q, want %q (body: %s)", body.Error.Code, wantCode, rec.Body.String())
	}
	if body.Error.Message == "" {
		t.Fatalf("error.message is empty: %s", rec.Body.String())
	}
}

func assertQueryError(t *testing.T, rec *httptest.ResponseRecorder, wantField string) {
	t.Helper()
	body := decodeJSON[struct {
		Error struct {
			Code    string            `json:"code"`
			Message string            `json:"message"`
			Fields  map[string]string `json:"fields"`
		} `json:"error"`
	}](t, rec)
	if body.Error.Code != "invalid_query" {
		t.Fatalf("error.code = %q, want invalid_query", body.Error.Code)
	}
	if body.Error.Fields[wantField] == "" {
		t.Fatalf("error.fields[%q] missing: %+v", wantField, body.Error.Fields)
	}
}
