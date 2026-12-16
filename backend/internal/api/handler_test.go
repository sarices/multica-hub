package api

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/sarices/multica-hub/backend/internal/instance"
	"github.com/sarices/multica-hub/backend/internal/poller"
)

type fakeRegistry struct {
	views []instance.View
}

func (f fakeRegistry) List(ctx context.Context) ([]instance.View, error) {
	return append([]instance.View(nil), f.views...), nil
}

func newTestAPI(t *testing.T) (*poller.Service, *httptest.Server) {
	t.Helper()
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	staleAt := now.Add(-25 * time.Hour)
	snapshot := poller.Snapshot{
		Workspaces: []poller.Workspace{{ID: "ws-1", Name: "Atelier Demo"}},
		Members:    []poller.Member{{ID: "m-1", WorkspaceID: "ws-1", UserID: "u-1", Role: "owner"}},
		Issues: []poller.Issue{
			{ID: "i-1", WorkspaceID: "ws-1", Identifier: "DEMO-1", Title: "Stale task", Status: "in_progress", Priority: "high", UpdatedAt: staleAt, LastActivityAt: staleAt},
			{ID: "i-2", WorkspaceID: "ws-1", Identifier: "DEMO-2", Title: "Fresh block", Status: "blocked", Priority: "medium", UpdatedAt: now},
		},
		Agents:     []poller.Agent{{ID: "a-1", WorkspaceID: "ws-1", Name: "Agent"}},
		Runtimes:   []poller.Runtime{{ID: "r-1", WorkspaceID: "ws-1", Name: "Pi", Status: "offline"}},
		Autopilots: []poller.Autopilot{{ID: "ap-1", WorkspaceID: "ws-1", Title: "Daily", Status: "active"}},
		AutopilotRuns: []poller.AutopilotRun{
			{ID: "run-1", AutopilotID: "ap-1", AutopilotName: "Daily", WorkspaceID: "ws-1", Status: "failed", FailureReason: "timeout", TriggeredAt: now},
			{ID: "run-2", AutopilotID: "ap-1", AutopilotName: "Daily", WorkspaceID: "ws-1", Status: "succeeded", TriggeredAt: now},
		},
	}
	targets := poller.TargetSourceFunc(func(context.Context) ([]poller.Target, error) {
		return []poller.Target{{ID: "inst-1", Name: "atelier-demo"}}, nil
	})
	fetcher := poller.SnapshotFetcherFunc(func(context.Context, poller.Target) (poller.Snapshot, error) {
		return snapshot, nil
	})
	svc := poller.NewService(poller.Config{
		Now:    func() time.Time { return now },
		Logger: log.New(io.Discard, "", 0),
	}, targets, fetcher, poller.NewMemoryStore())
	if err := svc.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	registry := fakeRegistry{views: []instance.View{{
		ID: "inst-1", Name: "atelier-demo", APIURL: "http://100.79.24.69:8080", Version: "v0.16.0",
	}}}
	mux := http.NewServeMux()
	NewHandler(svc, registry).Register(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return svc, server
}

func getJSON(t *testing.T, url string) map[string]any {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("GET %s status = %d body=%s", url, resp.StatusCode, body)
	}
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode %s: %v", url, err)
	}
	return out
}

func TestOverviewMapping(t *testing.T) {
	_, server := newTestAPI(t)
	out := getJSON(t, server.URL+"/api/overview")

	kpi := out["kpi"].(map[string]any)
	expected := map[string]float64{
		"instances": 1, "online_instances": 1, "workspaces": 1, "issues": 2,
		"in_progress_issues": 1, "blocked_issues": 1, "agents": 1,
		"runtimes": 1, "online_runtimes": 0, "autopilots": 1, "autopilot_runs": 2,
		"failed_autopilot_runs": 1, "anomalies": 3,
	}
	for key, want := range expected {
		if got := kpi[key].(float64); got != want {
			t.Errorf("kpi[%s] = %v, want %v", key, got, want)
		}
	}

	instances := out["instances"].([]any)
	inst := instances[0].(map[string]any)
	if inst["name"] != "atelier-demo" || inst["api_url"] != "http://100.79.24.69:8080" || inst["version"] != "v0.16.0" || inst["status"] != "ok" {
		t.Fatalf("unexpected instance view: %v", inst)
	}
	anomalies := out["anomalies"].([]any)
	if len(anomalies) != 3 {
		t.Fatalf("anomalies = %v", anomalies)
	}
	types := map[string]bool{}
	for _, raw := range anomalies {
		item := raw.(map[string]any)
		types[item["type"].(string)] = true
		if item["message"] == "" {
			t.Errorf("anomaly missing message: %v", item)
		}
	}
	for _, want := range []string{"task_stale", "runtime_offline", "autopilot_run_failed"} {
		if !types[want] {
			t.Errorf("missing anomaly type %s in %v", want, types)
		}
	}
}

func TestListEndpointsAndRecordedAnomalies(t *testing.T) {
	svc, server := newTestAPI(t)
	issues := getJSON(t, server.URL+"/api/issues")
	if issues["total"].(float64) != 2 {
		t.Fatalf("issues total = %v", issues["total"])
	}
	for _, raw := range issues["issues"].([]any) {
		item := raw.(map[string]any)
		if item["identifier"] == "DEMO-1" && item["stale"] != true {
			t.Fatalf("DEMO-1 should be stale: %v", item)
		}
		if item["identifier"] == "DEMO-2" && item["stale"] != false {
			t.Fatalf("DEMO-2 should not be stale: %v", item)
		}
	}
	runtimes := getJSON(t, server.URL+"/api/runtimes")
	if runtimes["total"].(float64) != 1 {
		t.Fatalf("runtimes total = %v", runtimes["total"])
	}
	autopilots := getJSON(t, server.URL+"/api/autopilots")
	if autopilots["total"].(float64) != 2 {
		t.Fatalf("autopilot runs total = %v", autopilots["total"])
	}
	anomalies := getJSON(t, server.URL+"/api/anomalies")
	if anomalies["total"].(float64) != 3 {
		t.Fatalf("active anomalies = %v", anomalies["total"])
	}
	recorded := getJSON(t, server.URL+"/api/anomalies/recorded")
	if recorded["total"].(float64) != 3 {
		t.Fatalf("recorded anomalies = %v", recorded["total"])
	}
	if err := svc.Refresh(context.Background()); err != nil {
		t.Fatalf("second Refresh: %v", err)
	}
	recorded = getJSON(t, server.URL+"/api/anomalies/recorded")
	if recorded["total"].(float64) != 3 {
		t.Fatalf("recorded anomalies after duplicate detection = %v, want 3", recorded["total"])
	}
}

func TestRefreshEndpoint(t *testing.T) {
	_, server := newTestAPI(t)
	resp, err := http.Post(server.URL+"/api/refresh", "application/json", nil)
	if err != nil {
		t.Fatalf("POST /api/refresh: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("refresh status = %d", resp.StatusCode)
	}
}

func TestRecordedAnomaliesRejectsBadSince(t *testing.T) {
	_, server := newTestAPI(t)
	resp, err := http.Get(server.URL + "/api/anomalies/recorded?since=not-a-date")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("bad since status = %d", resp.StatusCode)
	}
}
