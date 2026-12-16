package multica

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestClientReadsInstanceData(t *testing.T) {
	var authHeader string
	mux := http.NewServeMux()
	mux.HandleFunc("/api/config", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"server_version":"v0.16.0","allow_signup":true}`))
	})
	mux.HandleFunc("/api/workspaces", func(w http.ResponseWriter, r *http.Request) {
		authHeader = r.Header.Get("Authorization")
		w.Write([]byte(`[{"id":"ws-1","name":"Demo","slug":"demo","issue_prefix":"DEMO"}]`))
	})
	mux.HandleFunc("/api/workspaces/ws-1/members", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[{"id":"m-1","workspace_id":"ws-1","user_id":"u-1","role":"owner"}]`))
	})
	mux.HandleFunc("/api/issues", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("workspace_id") != "ws-1" {
			t.Errorf("workspace_id query = %q", r.URL.Query().Get("workspace_id"))
		}
		w.Write([]byte(`{"issues":[{"id":"i-1","workspace_id":"ws-1","identifier":"DEMO-1","title":"Task","status":"in_progress"}],"total":1}`))
	})
	mux.HandleFunc("/api/agents", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[{"id":"a-1","workspace_id":"ws-1","name":"Agent"}]`))
	})
	mux.HandleFunc("/api/runtimes", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[{"id":"r-1","workspace_id":"ws-1","name":"Runtime","status":"online"}]`))
	})
	mux.HandleFunc("/api/autopilots", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"autopilots":[{"id":"ap-1","workspace_id":"ws-1","title":"Daily"}],"total":1}`))
	})
	mux.HandleFunc("/api/autopilots/ap-1/runs", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("workspace_id") != "ws-1" {
			t.Errorf("runs workspace_id query = %q", r.URL.Query().Get("workspace_id"))
		}
		w.Write([]byte(`{"runs":[{"id":"run-1","autopilot_id":"ap-1","status":"failed","failure_reason":"timeout"}],"total":1}`))
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	client := New(server.URL, "test-pat")
	ctx := context.Background()
	cfg, err := client.Config(ctx)
	if err != nil || cfg.ServerVersion != "v0.16.0" {
		t.Fatalf("Config = %+v, %v", cfg, err)
	}
	workspaces, err := client.ListWorkspaces(ctx)
	if err != nil || len(workspaces) != 1 || workspaces[0].ID != "ws-1" {
		t.Fatalf("ListWorkspaces = %+v, %v", workspaces, err)
	}
	if authHeader != "Bearer test-pat" {
		t.Fatalf("Authorization = %q", authHeader)
	}
	members, err := client.ListMembers(ctx, "ws-1")
	if err != nil || len(members) != 1 || members[0].Role != "owner" {
		t.Fatalf("ListMembers = %+v, %v", members, err)
	}
	issues, total, err := client.ListIssues(ctx, "ws-1")
	if err != nil || total != 1 || len(issues) != 1 || issues[0].Identifier != "DEMO-1" {
		t.Fatalf("ListIssues = %+v, total=%d, %v", issues, total, err)
	}
	agents, err := client.ListAgents(ctx, "ws-1")
	if err != nil || len(agents) != 1 || agents[0].Name != "Agent" {
		t.Fatalf("ListAgents = %+v, %v", agents, err)
	}
	runtimes, err := client.ListRuntimes(ctx, "ws-1")
	if err != nil || len(runtimes) != 1 || runtimes[0].Status != "online" {
		t.Fatalf("ListRuntimes = %+v, %v", runtimes, err)
	}
	autopilots, err := client.ListAutopilots(ctx, "ws-1")
	if err != nil || len(autopilots) != 1 || autopilots[0].Title != "Daily" {
		t.Fatalf("ListAutopilots = %+v, %v", autopilots, err)
	}
	runs, err := client.ListAutopilotRuns(ctx, "ws-1", "ap-1")
	if err != nil || len(runs) != 1 || runs[0].Status != "failed" {
		t.Fatalf("ListAutopilotRuns = %+v, %v", runs, err)
	}
}

func TestClientRetriesOnceOn5xx(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			http.Error(w, "temporary", http.StatusBadGateway)
			return
		}
		w.Write([]byte(`[]`))
	}))
	t.Cleanup(server.Close)

	workspaces, err := New(server.URL, "").ListWorkspaces(context.Background())
	if err != nil {
		t.Fatalf("ListWorkspaces after retry: %v", err)
	}
	if len(workspaces) != 0 || calls.Load() != 2 {
		t.Fatalf("workspaces=%v calls=%d", workspaces, calls.Load())
	}
}

func TestClientDoesNotRetry4xx(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Error(w, "unauthorized", http.StatusUnauthorized)
	}))
	t.Cleanup(server.Close)

	if _, err := New(server.URL, "bad").ListWorkspaces(context.Background()); err == nil {
		t.Fatal("expected error for 401")
	}
	if calls.Load() != 1 {
		t.Fatalf("calls = %d, want 1", calls.Load())
	}
}
