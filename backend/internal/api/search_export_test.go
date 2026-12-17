package api

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/sarices/multica-hub/backend/internal/auth"
	"github.com/sarices/multica-hub/backend/internal/poller"
)

func addSupportedInstance(env *testEnv, id, name string, snapshot *poller.Snapshot) {
	var viewIndex int
	for i, view := range env.registry.views {
		if view.ID == "inst-alpha" {
			viewIndex = i
			break
		}
	}
	view := env.registry.views[viewIndex]
	view.ID = id
	view.Name = name
	view.APIURL = "http://" + id + ".example"
	env.registry.views = append(env.registry.views, view)

	gate := env.gates.records["inst-alpha"]
	gate.InstanceID = id
	gate.Supported = true
	gate.Unsupported = false
	gate.Err = ""
	env.gates.records[id] = gate

	env.cache.states = append(env.cache.states, poller.InstanceState{
		InstanceID:   id,
		InstanceName: name,
		Snapshot:     snapshot,
		FetchedAt:    env.now.Add(-time.Minute),
		AttemptedAt:  env.now.Add(-time.Minute),
	})
}

func readCSVResponse(t *testing.T, rec *httptest.ResponseRecorder) [][]string {
	t.Helper()
	body := rec.Body.Bytes()
	if !bytes.HasPrefix(body, utf8BOM) {
		t.Fatalf("CSV response does not start with UTF-8 BOM: % x", body[:min(len(body), 8)])
	}
	rows, err := csv.NewReader(bytes.NewReader(body[len(utf8BOM):])).ReadAll()
	if err != nil {
		t.Fatalf("parse CSV: %v\nbody: %q", err, rec.Body.String())
	}
	return rows
}

func TestSearchEndpointGroupsRanksAndFindsAcrossInstances(t *testing.T) {
	env := newTestEnv(t, Options{})
	zSnapshot := &poller.Snapshot{
		Workspaces: []poller.Workspace{
			{ID: "z-ws", Name: "Blue Workspace", Slug: "blue-team"},
		},
		Members: []poller.Member{
			{ID: "z-m", WorkspaceID: "z-ws", UserID: "z-u", Name: "Cara Blue", Email: "cara@blue.example"},
		},
		Issues: []poller.Issue{
			{
				ID: "z-i", WorkspaceID: "z-ws", Identifier: "BLUE-340", Title: "Older exact identifier",
				Status: "in_progress", UpdatedAt: env.now.Add(-4 * time.Hour),
			},
			{
				ID: "z-title", WorkspaceID: "z-ws", Identifier: "BLUE-341", Title: "BLUE-340 mentioned in title",
				Status: "todo", UpdatedAt: env.now.Add(-time.Hour),
			},
		},
	}
	addSupportedInstance(env, "inst-zeta", "Zeta", zSnapshot)

	rec := env.get(t, "/api/search?q=BLUE-340")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	assertNoSecretKeys(t, rec.Body.Bytes())
	body := decodeJSON[SearchResponse](t, rec)
	if body.Query != "BLUE-340" || body.Counts.Tasks != 2 || body.Counts.Total != 2 {
		t.Fatalf("search response = %+v", body)
	}
	if len(body.Tasks) != 2 || body.Tasks[0].ID != "z-i" || body.Tasks[0].InstanceName != "Zeta" ||
		body.Tasks[0].WorkspaceName != "Blue Workspace" {
		t.Fatalf("exact identifier should rank first across instances: %+v", body.Tasks)
	}
	if len(body.Members) != 0 || len(body.Workspaces) != 0 {
		t.Fatalf("unexpected non-task results: members=%v workspaces=%v", body.Members, body.Workspaces)
	}

	limited := decodeJSON[SearchResponse](t, env.get(t, "/api/search?q=BLUE-340&limit=1"))
	if limited.Counts.Tasks != 2 || len(limited.Tasks) != 1 || limited.Tasks[0].ID != "z-i" || limited.Limit != 1 {
		t.Fatalf("limited search = %+v", limited)
	}

	memberByEmail := decodeJSON[SearchResponse](t, env.get(t, "/api/search?q=bob@example.com"))
	if memberByEmail.Counts.Members != 1 || len(memberByEmail.Members) != 1 ||
		memberByEmail.Members[0].ID != "m-2" || memberByEmail.Members[0].WorkspaceName != "Core" {
		t.Fatalf("email search = %+v", memberByEmail)
	}
	memberByName := decodeJSON[SearchResponse](t, env.get(t, "/api/search?q=cara"))
	if memberByName.Counts.Members != 1 || memberByName.Members[0].InstanceName != "Zeta" {
		t.Fatalf("member name search = %+v", memberByName)
	}

	workspaceBySlug := decodeJSON[SearchResponse](t, env.get(t, "/api/search?q=core-team"))
	if workspaceBySlug.Counts.Workspaces != 1 || len(workspaceBySlug.Workspaces) != 1 ||
		workspaceBySlug.Workspaces[0].ID != "ws-1" || workspaceBySlug.Workspaces[0].InstanceName != "Alpha" {
		t.Fatalf("workspace slug search = %+v", workspaceBySlug)
	}

	grouped := decodeJSON[SearchResponse](t, env.get(t, "/api/search?q=blue"))
	if grouped.Counts.Tasks < 2 || grouped.Counts.Members < 1 || grouped.Counts.Workspaces < 1 {
		t.Fatalf("blue should group task/member/workspace hits: %+v", grouped)
	}
	if len(grouped.Tasks) == 0 || len(grouped.Members) == 0 || len(grouped.Workspaces) == 0 {
		t.Fatalf("grouped arrays missing hits: %+v", grouped)
	}

	emptyRec := env.get(t, "/api/search?q=no-such-record")
	empty := decodeJSON[SearchResponse](t, emptyRec)
	if empty.Counts.Total != 0 || len(empty.Tasks) != 0 || len(empty.Members) != 0 || len(empty.Workspaces) != 0 {
		t.Fatalf("empty search = %+v", empty)
	}
	if bytes.Contains(emptyRec.Body.Bytes(), []byte(`"tasks":null`)) ||
		bytes.Contains(emptyRec.Body.Bytes(), []byte(`"members":null`)) ||
		bytes.Contains(emptyRec.Body.Bytes(), []byte(`"workspaces":null`)) {
		t.Fatalf("empty arrays must be encoded as []: %s", emptyRec.Body.String())
	}

	assertQueryErrorOn(t, env.get(t, "/api/search"), 400, "q")
	assertQueryErrorOn(t, env.get(t, "/api/search?q=blue&limit=-1"), 400, "limit")
}

func TestTaskExportHonorsFiltersBOMAndLocalTime(t *testing.T) {
	clock := time.Date(2026, 12, 16, 23, 30, 0, 0, time.UTC)
	env := newTestEnv(t, Options{Now: func() time.Time { return clock }})
	env.cache.states[0].Snapshot.Issues[0].Title = `修复"认证",流程`

	rec := env.get(t, "/api/tasks/export?status=in_progress&workspace_id=ws-1&assignee_type=agent&assignee_id=a-1&tz=Asia/Shanghai")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "text/csv; charset=utf-8" {
		t.Fatalf("Content-Type = %q", got)
	}
	if got := rec.Header().Get("Content-Disposition"); got != `attachment; filename="tasks-2026-12-17.csv"` {
		t.Fatalf("Content-Disposition = %q", got)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q", got)
	}

	rows := readCSVResponse(t, rec)
	if len(rows) != 2 {
		t.Fatalf("CSV rows = %d, want header + 1: %+v", len(rows), rows)
	}
	wantHeader := []string{"任务", "工作区", "实例", "负责人", "状态", "更新时间"}
	for i := range wantHeader {
		if rows[0][i] != wantHeader[i] {
			t.Fatalf("header = %+v, want %+v", rows[0], wantHeader)
		}
	}
	wantRow := []string{
		`修复"认证",流程 (CORE-1)`,
		"Core",
		"Alpha",
		"Coder",
		"进行中",
		"2026-12-16 18:00",
	}
	for i := range wantRow {
		if rows[1][i] != wantRow[i] {
			t.Fatalf("row = %+v, want %+v", rows[1], wantRow)
		}
	}

	assertQueryErrorOn(t, env.get(t, "/api/tasks/export?tz=Not/A_Zone"), 400, "tz")
}

func TestTaskExportDoesNotTruncateLargeResultSets(t *testing.T) {
	env := newTestEnv(t, Options{})
	snapshot := env.cache.states[0].Snapshot
	for i := 0; i < 1200; i++ {
		snapshot.Issues = append(snapshot.Issues, poller.Issue{
			ID:          fmt.Sprintf("bulk-%04d", i),
			WorkspaceID: "ws-1",
			Identifier:  fmt.Sprintf("BULK-%d", i),
			Title:       fmt.Sprintf("批量任务 %d", i),
			Status:      "done",
			UpdatedAt:   env.now.Add(-time.Duration(i) * time.Minute),
		})
	}

	rec := env.get(t, "/api/tasks/export?limit=1&offset=1&tz=Asia/Shanghai")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	rows := readCSVResponse(t, rec)
	if len(rows) != 1206 {
		t.Fatalf("CSV rows = %d, want 1206 (header + all 1205 tasks)", len(rows))
	}
}

func TestAutopilotRunExportHonorsAutopilotAndTimeRange(t *testing.T) {
	clock := time.Date(2026, 12, 16, 23, 30, 0, 0, time.UTC)
	env := newTestEnv(t, Options{Now: func() time.Time { return clock }})

	rec := env.get(t, "/api/autopilot-runs/export?autopilot_id=ap-1&from=2026-12-16T08:00:00Z&to=2026-12-16T11:00:00Z&tz=Asia/Shanghai")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "text/csv; charset=utf-8" {
		t.Fatalf("Content-Type = %q", got)
	}
	if got := rec.Header().Get("Content-Disposition"); got != `attachment; filename="autopilot-runs-2026-12-17.csv"` {
		t.Fatalf("Content-Disposition = %q", got)
	}
	rows := readCSVResponse(t, rec)
	if len(rows) != 2 {
		t.Fatalf("CSV rows = %d, want header + 1: %+v", len(rows), rows)
	}
	wantHeader := []string{"运行 ID", "Autopilot 名称", "触发方式", "状态", "开始时间", "耗时", "失败原因"}
	for i := range wantHeader {
		if rows[0][i] != wantHeader[i] {
			t.Fatalf("header = %+v, want %+v", rows[0], wantHeader)
		}
	}
	wantRow := []string{
		"run-1",
		"Daily triage",
		"定时调度",
		"失败",
		"2026-12-16 18:00:00",
		"1m 30s",
		"runtime offline (runtime_offline)",
	}
	for i := range wantRow {
		if rows[1][i] != wantRow[i] {
			t.Fatalf("row = %+v, want %+v", rows[1], wantRow)
		}
	}

	rangeRec := env.get(t, "/api/autopilot-runs/export?from=2026-12-16T08:00:00Z&to=2026-12-16T11:00:00Z&tz=Asia/Shanghai")
	rangeRows := readCSVResponse(t, rangeRec)
	if len(rangeRows) != 3 || rangeRows[1][0] != "run-1" || rangeRows[2][0] != "run-3" {
		t.Fatalf("time range export = %+v", rangeRows)
	}

	exclusiveTo := readCSVResponse(t, env.get(t, "/api/autopilot-runs/export?from=2026-12-16T08:00:00Z&to=2026-12-16T10:00:00Z&tz=Asia/Shanghai"))
	if len(exclusiveTo) != 2 || exclusiveTo[1][0] != "run-3" {
		t.Fatalf("to should be exclusive: %+v", exclusiveTo)
	}

	list := decodeJSON[AutopilotRunsResponse](t, env.get(t, "/api/autopilot-runs?from=2026-12-16T08:00:00Z&to=2026-12-16T11:00:00Z"))
	if list.Total != 2 {
		t.Fatalf("regular run list should honor from/to: %+v", list)
	}

	assertQueryErrorOn(t, env.get(t, "/api/autopilot-runs/export?from=bad"), 400, "from")
	assertQueryErrorOn(t, env.get(t, "/api/autopilot-runs/export?from=2026-12-16T11:00:00Z&to=2026-12-16T10:00:00Z"), 400, "to")
}

func TestTaskAssigneeFilterSupportsSingleAndMultipleIDs(t *testing.T) {
	env := newTestEnv(t, Options{})
	single := decodeJSON[IssuesResponse](t, env.get(t, "/api/tasks?assignee_id=a-1"))
	if single.Total != 2 {
		t.Fatalf("assignee_id=a-1 total = %d, want 2", single.Total)
	}
	multi := decodeJSON[IssuesResponse](t, env.get(t, "/api/tasks?assignee_ids=user-1,a-1"))
	if multi.Total != 3 {
		t.Fatalf("assignee_ids=user-1,a-1 total = %d, want 3", multi.Total)
	}
}

func TestSearchAndExportRequireLoginButRemainReadOnlyInDemoMode(t *testing.T) {
	env := newTestEnv(t, Options{})
	mux := http.NewServeMux()
	NewHandler(env.registry, env.cache, env.gates, Options{Logger: testLogger(t), Now: func() time.Time { return env.now }}).Register(mux)

	authHandler := auth.NewHandler("secret-token", nil, false)
	authHandler.SetLogger(testLogger(t))
	guarded := authHandler.Middleware(mux)

	for _, path := range []string{"/api/search?q=auth", "/api/tasks/export", "/api/autopilot-runs/export"} {
		rec := httptest.NewRecorder()
		guarded.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s without login status = %d, want 401", path, rec.Code)
		}
	}

	demoHandler := auth.NewHandler("secret-token", nil, true)
	demoHandler.SetLogger(testLogger(t))
	demo := demoHandler.Middleware(mux)
	rec := httptest.NewRecorder()
	demo.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/tasks/export", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("demo GET export status = %d, want 200", rec.Code)
	}
	rec = httptest.NewRecorder()
	demo.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/tasks/export", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("demo POST export status = %d, want 405", rec.Code)
	}
}

func assertQueryErrorOn(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int, wantField string) {
	t.Helper()
	if rec.Code != wantStatus {
		t.Fatalf("status = %d, want %d (body: %s)", rec.Code, wantStatus, rec.Body.String())
	}
	assertQueryError(t, rec, wantField)
}
