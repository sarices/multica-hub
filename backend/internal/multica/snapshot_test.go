package multica

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type recordedRequest struct {
	Method       string
	Path         string
	RawQuery     string
	Query        map[string]string
	WorkspaceID  string
	Capabilities string
	Auth         string
}

func writeJSONString(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "application/json")
	io.WriteString(w, body)
}

func writeJSONStatus(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	io.WriteString(w, body)
}

const workspacesFixture = `[
  {"id":"ws-1","name":"Demo","slug":"demo","description":"Demo ws","issue_prefix":"DEMO","avatar_url":null,"created_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-02T00:00:00Z"},
  {"id":"ws-2","name":"Second","slug":"second","description":null,"issue_prefix":"TWO","avatar_url":null,"created_at":"2026-12-03T00:00:00Z","updated_at":"2026-12-04T00:00:00Z"}
]`

const membersWS1Fixture = `[
  {"id":"mem-1","workspace_id":"ws-1","user_id":"user-1","role":"owner","created_at":"2026-12-01T00:00:00Z","name":"Alice","email":"alice@example.com","avatar_url":null},
  {"id":"mem-2","workspace_id":"ws-1","user_id":"user-2","role":"member","created_at":"2026-12-01T00:00:00Z","name":"","email":"bob@example.com","avatar_url":null}
]`

const membersWS2Fixture = `[
  {"id":"mem-3","workspace_id":"ws-2","user_id":"user-3","role":"owner","created_at":"2026-12-03T00:00:00Z","name":"Carol","email":"carol@example.com","avatar_url":null}
]`

const agentsWS1Fixture = `[
  {"id":"agent-1","workspace_id":"ws-1","runtime_id":"rt-1","runtime_bound":true,"name":"Coder","description":"codes","instructions":"...","conversation_starters":[],"avatar_url":null,"runtime_mode":"daemon","runtime_config":{},"custom_args":[],"mcp_config":{},"has_custom_env":false,"custom_env_key_count":0,"mcp_config_redacted":false,"visibility":"workspace","permission_mode":"workspace","invocation_targets":[],"status":"active","max_concurrent_tasks":1,"model":"","thinking_level":"","service_tier":"","tool_details_visibility":"everyone","owner_id":"user-1","skills":[],"disabled_runtime_skills":[],"created_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-01T00:00:00Z","archived_at":null,"archived_by":null},
  {"id":"agent-archived","workspace_id":"ws-1","runtime_id":"rt-1","runtime_bound":true,"name":"OldBot","description":"","status":"archived","owner_id":"user-1","created_at":"2026-11-01T00:00:00Z","updated_at":"2026-11-02T00:00:00Z","archived_at":"2026-11-02T00:00:00Z"}
]`

const agentsWS1ActiveFixture = `[
  {"id":"agent-1","workspace_id":"ws-1","runtime_id":"rt-1","runtime_bound":true,"name":"Coder","description":"codes","status":"active","owner_id":"user-1","created_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-01T00:00:00Z","archived_at":null}
]`

const agentsWS2Fixture = `[
  {"id":"agent-3","workspace_id":"ws-2","runtime_id":"rt-3","runtime_bound":true,"name":"Helper","description":"helps","status":"active","owner_id":"user-3","created_at":"2026-12-03T00:00:00Z","updated_at":"2026-12-03T00:00:00Z","archived_at":null}
]`

const squadsWS1Fixture = `[
  {"id":"squad-1","workspace_id":"ws-1","name":"Ops Squad","description":"runs ops","instructions":"","handoff_mode":"mention","avatar_url":null,"leader_id":"agent-1","creator_id":"user-1","created_at":"2026-12-02T00:00:00Z","updated_at":"2026-12-02T00:00:00Z","archived_at":null,"archived_by":null,"member_count":2,"member_preview":[]},
  {"id":"squad-archived","workspace_id":"ws-1","name":"Retired Squad","description":"","instructions":"","handoff_mode":"mention","avatar_url":null,"leader_id":"agent-1","creator_id":"user-1","created_at":"2026-11-01T00:00:00Z","updated_at":"2026-11-02T00:00:00Z","archived_at":"2026-11-02T00:00:00Z","archived_by":null,"member_count":1,"member_preview":[]}
]`

const issuesWS1Fixture = `[
  {"id":"issue-1","workspace_id":"ws-1","number":1,"identifier":"DEMO-1","title":"Fix auth","description":"desc 1","status":"in_progress","status_category":"started","status_name":"","priority":"high","assignee_type":"member","assignee_id":"user-1","creator_type":"member","creator_id":"user-1","project_id":null,"parent_issue_id":null,"created_at":"2026-12-15T01:00:00Z","updated_at":"2026-12-16T01:00:00Z","last_activity_at":"2026-12-16T00:30:00Z"},
  {"id":"issue-2","workspace_id":"ws-1","number":2,"identifier":"DEMO-2","title":"Blocked work","description":null,"status":"blocked","status_category":"started","status_name":"","priority":"urgent","assignee_type":"agent","assignee_id":"agent-archived","creator_type":"member","creator_id":"user-1","project_id":null,"parent_issue_id":null,"created_at":"2026-12-14T01:00:00Z","updated_at":"2026-12-15T01:00:00Z","last_activity_at":null},
  {"id":"issue-3","workspace_id":"ws-1","number":3,"identifier":"DEMO-3","title":"Done work","description":null,"status":"done","status_category":"done","status_name":"","priority":"none","assignee_type":null,"assignee_id":null,"creator_type":"member","creator_id":"user-1","project_id":null,"parent_issue_id":null,"created_at":"2026-12-13T01:00:00Z","updated_at":"2026-12-14T01:00:00Z","last_activity_at":"2026-12-14T00:00:00Z"},
  {"id":"issue-4","workspace_id":"ws-1","number":4,"identifier":"DEMO-4","title":"Coder task","description":null,"status":"in_progress","status_category":"started","status_name":"","priority":"medium","assignee_type":"agent","assignee_id":"agent-1","creator_type":"member","creator_id":"user-1","project_id":null,"parent_issue_id":null,"created_at":"2026-12-12T01:00:00Z","updated_at":"2026-12-13T01:00:00Z","last_activity_at":null},
  {"id":"issue-5","workspace_id":"ws-1","number":5,"identifier":"DEMO-5","title":"Bob task","description":null,"status":"todo","status_category":"unstarted","status_name":"","priority":"low","assignee_type":"member","assignee_id":"user-2","creator_type":"member","creator_id":"user-1","project_id":null,"parent_issue_id":null,"created_at":"2026-12-11T01:00:00Z","updated_at":"2026-12-12T01:00:00Z","last_activity_at":null},
  {"id":"issue-7","workspace_id":"ws-1","number":7,"identifier":"DEMO-7","title":"Squad task","description":null,"status":"todo","status_category":"unstarted","status_name":"","priority":"none","assignee_type":"squad","assignee_id":"squad-1","creator_type":"member","creator_id":"user-1","project_id":null,"parent_issue_id":null,"created_at":"2026-12-10T01:00:00Z","updated_at":"2026-12-11T01:00:00Z","last_activity_at":null}
]`

const issuesWS2Fixture = `[
  {"id":"issue-6","workspace_id":"ws-2","number":1,"identifier":"TWO-1","title":"Second ws work","description":null,"status":"blocked","status_category":"started","status_name":"","priority":"high","assignee_type":"member","assignee_id":"user-3","creator_type":"member","creator_id":"user-3","project_id":null,"parent_issue_id":null,"created_at":"2026-12-15T01:00:00Z","updated_at":"2026-12-15T02:00:00Z","last_activity_at":null}
]`

const autopilotsWS1Fixture = `{"autopilots":[
  {"id":"ap-1","workspace_id":"ws-1","title":"Daily triage","description":"triage","project_id":null,"assignee_type":"agent","assignee_id":"agent-1","status":"active","pause_reason":null,"execution_mode":"create_issue","issue_title_template":null,"created_by_type":"member","created_by_id":"user-1","last_run_at":"2026-12-16T02:00:00Z","created_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-16T02:00:00Z","trigger_kinds":["schedule"],"next_run_at":"2026-12-17T00:00:00Z","last_run_status":"failed","subscribers":[]},
  {"id":"ap-2","workspace_id":"ws-1","title":"Nightly","description":null,"project_id":null,"assignee_type":"","assignee_id":"agent-1","status":"paused","pause_reason":"manual","execution_mode":"run_only","issue_title_template":null,"created_by_type":"member","created_by_id":"user-1","last_run_at":null,"created_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-02T00:00:00Z","subscribers":[]}
],"total":2}`

const autopilotsWS2Fixture = `{"autopilots":[
  {"id":"ap-3","workspace_id":"ws-2","title":"Weekly","description":null,"project_id":null,"assignee_type":"agent","assignee_id":"agent-3","status":"active","pause_reason":null,"execution_mode":"create_issue","issue_title_template":null,"created_by_type":"member","created_by_id":"user-3","last_run_at":null,"created_at":"2026-12-03T00:00:00Z","updated_at":"2026-12-03T00:00:00Z","subscribers":[]}
],"total":1}`

const runsAP1Fixture = `{"runs":[
  {"id":"run-1","autopilot_id":"ap-1","trigger_id":"trig-1","source":"schedule","status":"failed","issue_id":null,"task_id":null,"triggered_at":"2026-12-16T02:00:00Z","completed_at":"2026-12-16T02:01:00Z","failure_reason":"runtime offline","reason_code":"runtime_offline","created_at":"2026-12-16T02:00:00Z"},
  {"id":"run-2","autopilot_id":"ap-1","trigger_id":null,"source":"manual","status":"completed","issue_id":"issue-1","task_id":"task-1","triggered_at":"2026-12-15T02:00:00Z","completed_at":"2026-12-15T02:01:00Z","failure_reason":null,"created_at":"2026-12-15T02:00:00Z"}
],"total":2}`

const runsAP2Fixture = `{"runs":[
  {"id":"run-3","autopilot_id":"ap-2","trigger_id":null,"source":"manual","status":"completed","issue_id":"issue-4","task_id":"task-4","triggered_at":"2026-12-14T02:00:00Z","completed_at":"2026-12-14T02:01:00Z","failure_reason":null,"created_at":"2026-12-14T02:00:00Z"}
],"total":1}`

const runsAP3Fixture = `{"runs":[
  {"id":"run-4","autopilot_id":"ap-3","trigger_id":"trig-3","source":"webhook","status":"failed","issue_id":null,"task_id":null,"triggered_at":"2026-12-13T02:00:00Z","completed_at":"2026-12-13T02:01:00Z","failure_reason":"Webhook failed","reason_code":null,"created_at":"2026-12-13T02:00:00Z"}
],"total":1}`

const runtimesWS1Fixture = `[
  {"id":"rt-1","workspace_id":"ws-1","daemon_id":"daemon-1","name":"mac-mini","custom_name":null,"runtime_mode":"daemon","provider":"claude_code","launch_header":"Claude","status":"online","device_info":"Mac mini","metadata":{},"owner_id":"user-1","visibility":"private","shared_with":[],"profile_id":null,"max_concurrent_tasks":null,"last_seen_at":"2026-12-16T03:00:00Z","created_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-16T03:00:00Z"},
  {"id":"rt-2","workspace_id":"ws-1","daemon_id":null,"name":"atelier","custom_name":"Atelier GPU","runtime_mode":"daemon","provider":"codex","launch_header":"Codex","status":"offline","device_info":"Linux","metadata":{},"owner_id":"user-1","visibility":"public","shared_with":[],"profile_id":null,"max_concurrent_tasks":2,"last_seen_at":null,"created_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-02T00:00:00Z"}
]`

const runtimesWS2Fixture = `[
  {"id":"rt-3","workspace_id":"ws-2","daemon_id":"daemon-3","name":"cloud","custom_name":null,"runtime_mode":"daemon","provider":"claude_code","launch_header":"Claude","status":"online","device_info":"Linux","metadata":{},"owner_id":"user-3","visibility":"public","shared_with":[],"profile_id":null,"max_concurrent_tasks":null,"last_seen_at":"2026-12-16T03:00:00Z","created_at":"2026-12-03T00:00:00Z","updated_at":"2026-12-16T03:00:00Z"}
]`

func TestFetchSnapshot(t *testing.T) {
	var mu sync.Mutex
	var requests []recordedRequest

	var ws1Issues, ws2Issues []json.RawMessage
	if err := json.Unmarshal([]byte(issuesWS1Fixture), &ws1Issues); err != nil {
		t.Fatalf("unmarshal ws1 issues: %v", err)
	}
	if err := json.Unmarshal([]byte(issuesWS2Fixture), &ws2Issues); err != nil {
		t.Fatalf("unmarshal ws2 issues: %v", err)
	}

	serveIssues := func(w http.ResponseWriter, r *http.Request, all []json.RawMessage) {
		limit := 100
		if raw := r.URL.Query().Get("limit"); raw != "" {
			if v, err := strconv.Atoi(raw); err == nil && v > 0 {
				limit = v
			}
		}
		offset := 0
		if raw := r.URL.Query().Get("offset"); raw != "" {
			if v, err := strconv.Atoi(raw); err == nil && v >= 0 {
				offset = v
			}
		}
		if offset > len(all) {
			offset = len(all)
		}
		end := offset + limit
		if end > len(all) {
			end = len(all)
		}
		page := all[offset:end]
		body, _ := json.Marshal(map[string]any{
			"created_by_user_id": "",
			"issues":             page,
			"total":              len(all),
		})
		writeJSONString(w, string(body))
	}

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := recordedRequest{
			Method:       r.Method,
			Path:         r.URL.Path,
			RawQuery:     r.URL.RawQuery,
			Query:        map[string]string{},
			WorkspaceID:  r.Header.Get("X-Workspace-ID"),
			Capabilities: r.Header.Get("X-Client-Capabilities"),
			Auth:         r.Header.Get("Authorization"),
		}
		for key, values := range r.URL.Query() {
			if len(values) > 0 {
				rec.Query[key] = values[0]
			}
		}
		mu.Lock()
		requests = append(requests, rec)
		mu.Unlock()

		if r.Method != http.MethodGet {
			writeJSONStatus(w, http.StatusMethodNotAllowed, `{"error":"method not allowed"}`)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+testToken {
			writeJSONStatus(w, http.StatusUnauthorized, `{"error":"invalid token"}`)
			return
		}

		switch r.URL.Path {
		case "/api/workspaces":
			writeJSONString(w, workspacesFixture)
		case "/api/workspaces/ws-1/members":
			writeJSONString(w, membersWS1Fixture)
		case "/api/workspaces/ws-2/members":
			writeJSONString(w, membersWS2Fixture)
		case "/api/agents":
			switch r.Header.Get("X-Workspace-ID") {
			case "ws-1":
				if r.URL.Query().Get("include_archived") == "true" {
					writeJSONString(w, agentsWS1Fixture)
				} else {
					writeJSONString(w, agentsWS1ActiveFixture)
				}
			case "ws-2":
				writeJSONString(w, agentsWS2Fixture)
			default:
				writeJSONStatus(w, http.StatusBadRequest, `{"error":"missing workspace"}`)
			}
		case "/api/issues":
			switch r.Header.Get("X-Workspace-ID") {
			case "ws-1":
				serveIssues(w, r, ws1Issues)
			case "ws-2":
				serveIssues(w, r, ws2Issues)
			default:
				writeJSONStatus(w, http.StatusBadRequest, `{"error":"missing workspace"}`)
			}
		case "/api/squads":
			switch r.Header.Get("X-Workspace-ID") {
			case "ws-1":
				writeJSONString(w, squadsWS1Fixture)
			case "ws-2":
				writeJSONString(w, `[]`)
			default:
				writeJSONStatus(w, http.StatusBadRequest, `{"error":"missing workspace"}`)
			}
		case "/api/runtimes":
			switch r.Header.Get("X-Workspace-ID") {
			case "ws-1":
				writeJSONString(w, runtimesWS1Fixture)
			case "ws-2":
				writeJSONString(w, runtimesWS2Fixture)
			default:
				writeJSONStatus(w, http.StatusBadRequest, `{"error":"missing workspace"}`)
			}
		case "/api/autopilots":
			switch r.Header.Get("X-Workspace-ID") {
			case "ws-1":
				writeJSONString(w, autopilotsWS1Fixture)
			case "ws-2":
				writeJSONString(w, autopilotsWS2Fixture)
			default:
				writeJSONStatus(w, http.StatusBadRequest, `{"error":"missing workspace"}`)
			}
		case "/api/autopilots/ap-1/runs":
			writeJSONString(w, runsAP1Fixture)
		case "/api/autopilots/ap-2/runs":
			writeJSONString(w, runsAP2Fixture)
		case "/api/autopilots/ap-3/runs":
			writeJSONString(w, runsAP3Fixture)
		default:
			writeJSONStatus(w, http.StatusNotFound, `{"error":"not found"}`)
		}
	})

	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client, err := NewClient(Config{
		BaseURL:           server.URL,
		Token:             testToken,
		RetryDelay:        -1,
		IssuePageSize:     2,
		AllowPrivateHosts: true,
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	snap, err := client.FetchSnapshot(context.Background())
	if err != nil {
		t.Fatalf("FetchSnapshot: %v", err)
	}

	// Top-level counts.
	if len(snap.Workspaces) != 2 || len(snap.Members) != 3 || len(snap.Issues) != 7 ||
		len(snap.Autopilots) != 3 || len(snap.AutopilotRuns) != 4 ||
		len(snap.Runtimes) != 3 || len(snap.Agents) != 2 {
		t.Fatalf("unexpected snapshot counts: workspaces=%d members=%d issues=%d autopilots=%d runs=%d runtimes=%d agents=%d",
			len(snap.Workspaces), len(snap.Members), len(snap.Issues), len(snap.Autopilots),
			len(snap.AutopilotRuns), len(snap.Runtimes), len(snap.Agents))
	}

	// Workspaces.
	ws1 := snap.Workspaces[0]
	if ws1.ID != "ws-1" || ws1.Name != "Demo" || ws1.Slug != "demo" || ws1.Description != "Demo ws" ||
		ws1.IssuePrefix != "DEMO" || !ws1.CreatedAt.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("unexpected workspace: %+v", ws1)
	}
	if snap.Workspaces[1].Description != "" {
		t.Fatalf("null description should decode as empty, got %q", snap.Workspaces[1].Description)
	}

	// Members, including email fallback when name is empty.
	if snap.Members[0].UserID != "user-1" || snap.Members[0].Name != "Alice" || snap.Members[0].Role != "owner" {
		t.Fatalf("unexpected member: %+v", snap.Members[0])
	}
	if snap.Members[1].Email != "bob@example.com" || snap.Members[1].Name != "" {
		t.Fatalf("unexpected member: %+v", snap.Members[1])
	}

	// Issues and assignee name enrichment across members, active agents, and
	// archived agents (fetched for lookup but excluded from snapshot.Agents).
	byID := map[string]Issue{}
	for _, issue := range snap.Issues {
		byID[issue.ID] = issue
	}
	wantNames := map[string]string{
		"issue-1": "Alice",
		"issue-2": "OldBot",
		"issue-3": "",
		"issue-4": "Coder",
		"issue-5": "bob@example.com",
		"issue-6": "Carol",
		"issue-7": "Ops Squad",
	}
	for id, want := range wantNames {
		if got := byID[id].AssigneeName; got != want {
			t.Errorf("%s assignee name = %q, want %q", id, got, want)
		}
	}
	issue1 := byID["issue-1"]
	if issue1.Description != "desc 1" || issue1.Status != "in_progress" || issue1.Priority != "high" ||
		issue1.AssigneeType != "member" || issue1.AssigneeID != "user-1" || issue1.Identifier != "DEMO-1" ||
		!issue1.CreatedAt.Equal(time.Date(2026, 12, 15, 1, 0, 0, 0, time.UTC)) ||
		!issue1.UpdatedAt.Equal(time.Date(2026, 12, 16, 1, 0, 0, 0, time.UTC)) ||
		!issue1.LastActivityAt.Equal(time.Date(2026, 12, 16, 0, 30, 0, 0, time.UTC)) {
		t.Fatalf("unexpected issue-1: %+v", issue1)
	}
	if !byID["issue-2"].LastActivityAt.IsZero() {
		t.Fatalf("null last_activity_at should be zero, got %v", byID["issue-2"].LastActivityAt)
	}
	if got := byID["issue-1"].WorkspaceID; got != "ws-1" {
		t.Fatalf("issue workspace = %q", got)
	}

	// Grouping by status.
	groups := snap.IssuesByStatus()
	if len(groups["in_progress"]) != 2 || len(groups["blocked"]) != 2 ||
		len(groups["done"]) != 1 || len(groups["todo"]) != 2 {
		t.Fatalf("unexpected status grouping: %v", groupCounts(groups))
	}

	// Agents exclude the archived one.
	for _, agent := range snap.Agents {
		if agent.ID == "agent-archived" || !agent.ArchivedAt.IsZero() {
			t.Fatalf("archived agent leaked into snapshot: %+v", agent)
		}
	}

	// Autopilots default missing assignee_type to "agent".
	if snap.Autopilots[1].ID != "ap-2" || snap.Autopilots[1].AssigneeType != "agent" {
		t.Fatalf("unexpected autopilot: %+v", snap.Autopilots[1])
	}
	if snap.Autopilots[0].LastRunStatus != "failed" || snap.Autopilots[0].NextRunAt.IsZero() ||
		len(snap.Autopilots[0].TriggerKinds) != 1 {
		t.Fatalf("unexpected autopilot list fields: %+v", snap.Autopilots[0])
	}

	// Autopilot runs get workspace + autopilot title filled in.
	runsByID := map[string]AutopilotRun{}
	for _, run := range snap.AutopilotRuns {
		runsByID[run.ID] = run
	}
	if run := runsByID["run-1"]; run.WorkspaceID != "ws-1" || run.AutopilotName != "Daily triage" ||
		run.Status != "failed" || run.FailureReason != "runtime offline" || run.ReasonCode != "runtime_offline" ||
		run.TriggerID != "trig-1" || run.Source != "schedule" ||
		!run.CompletedAt.Equal(time.Date(2026, 12, 16, 2, 1, 0, 0, time.UTC)) {
		t.Fatalf("unexpected run-1: %+v", run)
	}
	if run := runsByID["run-4"]; run.WorkspaceID != "ws-2" || run.AutopilotName != "Weekly" {
		t.Fatalf("unexpected run-4: %+v", run)
	}

	// Runtimes.
	rtByID := map[string]Runtime{}
	for _, rt := range snap.Runtimes {
		rtByID[rt.ID] = rt
	}
	if rt := rtByID["rt-1"]; rt.Status != "online" || rt.Name != "mac-mini" || rt.DaemonID != "daemon-1" ||
		rt.Provider != "claude_code" || rt.DeviceInfo != "Mac mini" || rt.OwnerID != "user-1" ||
		!rt.LastSeenAt.Equal(time.Date(2026, 12, 16, 3, 0, 0, 0, time.UTC)) {
		t.Fatalf("unexpected rt-1: %+v", rt)
	}
	if rt := rtByID["rt-2"]; rt.Status != "offline" || rt.CustomName != "Atelier GPU" || !rt.LastSeenAt.IsZero() {
		t.Fatalf("unexpected rt-2: %+v", rt)
	}

	// Request logging: only GETs, authorization everywhere, workspace headers
	// on workspace-scoped endpoints, and correct issue pagination offsets.
	mu.Lock()
	defer mu.Unlock()
	if len(requests) == 0 {
		t.Fatal("no requests recorded")
	}
	issueOffsetsByWS := map[string][]string{}
	for _, req := range requests {
		if req.Method != http.MethodGet {
			t.Errorf("non-GET request: %s %s", req.Method, req.Path)
		}
		if req.Auth != "Bearer "+testToken {
			t.Errorf("missing bearer token on %s", req.Path)
		}
		switch req.Path {
		case "/api/workspaces", "/api/workspaces/ws-1/members", "/api/workspaces/ws-2/members":
			if req.WorkspaceID != "" {
				t.Errorf("%s should not send X-Workspace-ID, got %q", req.Path, req.WorkspaceID)
			}
			if strings.HasSuffix(req.Path, "/members") && req.Capabilities != workspaceGuestsCapability {
				t.Errorf("%s capabilities = %q, want %q", req.Path, req.Capabilities, workspaceGuestsCapability)
			}
		case "/api/issues":
			if req.WorkspaceID == "" {
				t.Errorf("/api/issues missing X-Workspace-ID")
			}
			issueOffsetsByWS[req.WorkspaceID] = append(issueOffsetsByWS[req.WorkspaceID], req.Query["offset"])
		default:
			if req.WorkspaceID == "" {
				t.Errorf("%s missing X-Workspace-ID", req.Path)
			}
			if req.Path == "/api/agents" && req.Query["include_archived"] != "true" {
				t.Errorf("/api/agents should request include_archived=true during snapshot")
			}
		}
	}
	if got := strings.Join(issueOffsetsByWS["ws-1"], ","); got != ",2,4" {
		t.Errorf("ws-1 issue offsets = %q, want empty,2,4", got)
	}
	if got := strings.Join(issueOffsetsByWS["ws-2"], ","); got != "" {
		t.Errorf("ws-2 issue offsets = %q, want single request without offset", got)
	}
}

func groupCounts(groups map[string][]Issue) map[string]int {
	out := make(map[string]int, len(groups))
	for key, issues := range groups {
		out[key] = len(issues)
	}
	return out
}

func TestFetchSnapshotEmptyInstance(t *testing.T) {
	var calls int
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/api/workspaces" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		writeJSONString(w, `[]`)
	})
	client, _ := newTestClient(t, handler)
	snap, err := client.FetchSnapshot(context.Background())
	if err != nil {
		t.Fatalf("FetchSnapshot: %v", err)
	}
	if calls != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}
	if snap == nil || snap.Workspaces == nil || snap.Issues == nil || snap.Agents == nil {
		t.Fatalf("snapshot slices should be non-nil: %+v", snap)
	}
	if len(snap.Workspaces) != 0 || len(snap.Issues) != 0 {
		t.Fatalf("expected empty snapshot, got %+v", snap)
	}
}

func TestFetchSnapshotErrorIncludesWorkspaceAndRetries(t *testing.T) {
	var issueCalls int
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/workspaces":
			writeJSONString(w, `[{"id":"ws-1","name":"Demo","created_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-01T00:00:00Z"}]`)
		case "/api/workspaces/ws-1/members":
			writeJSONString(w, `[]`)
		case "/api/agents":
			writeJSONString(w, `[]`)
		case "/api/runtimes":
			writeJSONString(w, `[]`)
		case "/api/squads":
			writeJSONString(w, `[]`)
		case "/api/issues":
			issueCalls++
			writeJSONStatus(w, http.StatusInternalServerError, `{"error":"boom"}`)
		default:
			writeJSONStatus(w, http.StatusNotFound, `{"error":"not found"}`)
		}
	})
	client, _ := newTestClient(t, handler)
	_, err := client.FetchSnapshot(context.Background())
	if err == nil {
		t.Fatal("expected error")
	}
	if issueCalls != 2 {
		t.Fatalf("issue calls = %d, want 2 (one retry)", issueCalls)
	}
	if !strings.Contains(err.Error(), "workspace ws-1") || !strings.Contains(err.Error(), "list issues") {
		t.Fatalf("error lacks context: %v", err)
	}
	var httpErr *HTTPError
	if !errors.As(err, &httpErr) || httpErr.StatusCode != http.StatusInternalServerError {
		t.Fatalf("error should unwrap to *HTTPError 500: %v", err)
	}
}

func TestListIssuesPaginationGuard(t *testing.T) {
	t.Run("page cap", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			writeJSONString(w, `{"issues":[
				{"id":"i-1","workspace_id":"ws-1","title":"one","status":"todo","created_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-01T00:00:00Z"},
				{"id":"i-2","workspace_id":"ws-1","title":"two","status":"todo","created_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-01T00:00:00Z"}
			],"total":50}`)
		})
		server := httptest.NewServer(handler)
		t.Cleanup(server.Close)
		client, err := NewClient(Config{
			BaseURL:           server.URL,
			Token:             testToken,
			RetryDelay:        -1,
			IssuePageSize:     2,
			MaxIssuePages:     1,
			AllowPrivateHosts: true,
		})
		if err != nil {
			t.Fatalf("NewClient: %v", err)
		}
		_, err = client.ListIssuesByStatus(context.Background(), "ws-1")
		if err == nil || !strings.Contains(err.Error(), "exceeded 1 pages") {
			t.Fatalf("error = %v, want page cap error", err)
		}
	})

	t.Run("pagination did not advance", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			writeJSONString(w, `{"issues":[
				{"id":"same","workspace_id":"ws-1","title":"one","status":"todo","created_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-01T00:00:00Z"},
				{"id":"other","workspace_id":"ws-1","title":"two","status":"todo","created_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-01T00:00:00Z"}
			],"total":50}`)
		})
		server := httptest.NewServer(handler)
		t.Cleanup(server.Close)
		client, err := NewClient(Config{
			BaseURL:           server.URL,
			Token:             testToken,
			RetryDelay:        -1,
			IssuePageSize:     2,
			AllowPrivateHosts: true,
		})
		if err != nil {
			t.Fatalf("NewClient: %v", err)
		}
		_, err = client.ListIssuesByStatus(context.Background(), "ws-1")
		if err == nil || !strings.Contains(err.Error(), "did not advance") {
			t.Fatalf("error = %v, want pagination stall error", err)
		}
	})
}

// runsTestHandler serves one workspace, one autopilot, and a configurable
// number of runs ordered newest first. It records the run request queries.
func runsTestHandler(t *testing.T, runs []map[string]any, runRequests *[]string) http.Handler {
	t.Helper()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/workspaces":
			writeJSONString(w, `[{"id":"ws-1","name":"Demo","created_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-01T00:00:00Z"}]`)
		case "/api/workspaces/ws-1/members":
			writeJSONString(w, `[]`)
		case "/api/agents":
			writeJSONString(w, `[]`)
		case "/api/runtimes":
			writeJSONString(w, `[]`)
		case "/api/squads":
			writeJSONString(w, `[]`)
		case "/api/issues":
			writeJSONString(w, `{"issues":[],"total":0}`)
		case "/api/autopilots":
			writeJSONString(w, `{"autopilots":[{"id":"ap-1","workspace_id":"ws-1","title":"Busy","status":"active","assignee_type":"agent","assignee_id":"a1","created_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-01T00:00:00Z"}],"total":1}`)
		case "/api/autopilots/ap-1/runs":
			limit := 20
			if raw := r.URL.Query().Get("limit"); raw != "" {
				limit, _ = strconv.Atoi(raw)
			}
			offset := 0
			if raw := r.URL.Query().Get("offset"); raw != "" {
				offset, _ = strconv.Atoi(raw)
			}
			*runRequests = append(*runRequests, fmt.Sprintf("limit=%d&offset=%d", limit, offset))
			if offset > len(runs) {
				offset = len(runs)
			}
			end := offset + limit
			if end > len(runs) {
				end = len(runs)
			}
			body, _ := json.Marshal(map[string]any{"runs": runs[offset:end], "total": len(runs)})
			writeJSONString(w, string(body))
		default:
			writeJSONStatus(w, http.StatusNotFound, `{"error":"not found"}`)
		}
	})
}

func makeRuns(count int, start time.Time, step time.Duration) []map[string]any {
	runs := make([]map[string]any, 0, count)
	for i := 0; i < count; i++ {
		ts := start.Add(-time.Duration(i) * step).UTC().Format(time.RFC3339)
		runs = append(runs, map[string]any{
			"id":             fmt.Sprintf("run-%03d", i),
			"autopilot_id":   "ap-1",
			"source":         "schedule",
			"status":         "completed",
			"triggered_at":   ts,
			"completed_at":   ts,
			"created_at":     ts,
			"failure_reason": nil,
		})
	}
	return runs
}

func TestFetchSnapshotAutopilotRunPagination(t *testing.T) {
	now := time.Now().UTC()

	t.Run("unbounded fetches all pages", func(t *testing.T) {
		var runRequests []string
		handler := runsTestHandler(t, makeRuns(150, now.Add(-time.Minute), time.Minute), &runRequests)
		server := httptest.NewServer(handler)
		t.Cleanup(server.Close)
		client, err := NewClient(Config{
			BaseURL:                      server.URL,
			Token:                        testToken,
			RetryDelay:                   -1,
			MaxAutopilotRunsPerAutopilot: -1,
			AutopilotRunLookback:         -1,
			AllowPrivateHosts:            true,
		})
		if err != nil {
			t.Fatalf("NewClient: %v", err)
		}
		snap, err := client.FetchSnapshot(context.Background())
		if err != nil {
			t.Fatalf("FetchSnapshot: %v", err)
		}
		if len(snap.AutopilotRuns) != 150 {
			t.Fatalf("runs = %d, want 150", len(snap.AutopilotRuns))
		}
		if got := strings.Join(runRequests, ","); got != "limit=100&offset=0,limit=100&offset=100" {
			t.Fatalf("run requests = %q", got)
		}
	})

	t.Run("per-autopilot cap", func(t *testing.T) {
		var runRequests []string
		handler := runsTestHandler(t, makeRuns(150, now.Add(-time.Minute), time.Minute), &runRequests)
		server := httptest.NewServer(handler)
		t.Cleanup(server.Close)
		client, err := NewClient(Config{
			BaseURL:                      server.URL,
			Token:                        testToken,
			RetryDelay:                   -1,
			MaxAutopilotRunsPerAutopilot: 120,
			AutopilotRunLookback:         -1,
			AllowPrivateHosts:            true,
		})
		if err != nil {
			t.Fatalf("NewClient: %v", err)
		}
		snap, err := client.FetchSnapshot(context.Background())
		if err != nil {
			t.Fatalf("FetchSnapshot: %v", err)
		}
		if len(snap.AutopilotRuns) != 120 {
			t.Fatalf("runs = %d, want 120", len(snap.AutopilotRuns))
		}
		if got := strings.Join(runRequests, ","); got != "limit=100&offset=0,limit=20&offset=100" {
			t.Fatalf("run requests = %q", got)
		}
	})

	t.Run("lookback stops old history", func(t *testing.T) {
		var runRequests []string
		// Everything is older than the default 7-day lookback window.
		handler := runsTestHandler(t, makeRuns(150, now.Add(-30*24*time.Hour), time.Minute), &runRequests)
		server := httptest.NewServer(handler)
		t.Cleanup(server.Close)
		client, err := NewClient(Config{
			BaseURL:                      server.URL,
			Token:                        testToken,
			RetryDelay:                   -1,
			MaxAutopilotRunsPerAutopilot: -1,
			AllowPrivateHosts:            true,
		})
		if err != nil {
			t.Fatalf("NewClient: %v", err)
		}
		snap, err := client.FetchSnapshot(context.Background())
		if err != nil {
			t.Fatalf("FetchSnapshot: %v", err)
		}
		if len(snap.AutopilotRuns) != 100 {
			t.Fatalf("runs = %d, want 100 (first page only)", len(snap.AutopilotRuns))
		}
		if got := strings.Join(runRequests, ","); got != "limit=100&offset=0" {
			t.Fatalf("run requests = %q, want a single page", got)
		}
	})

	t.Run("lookback inside window keeps paginating", func(t *testing.T) {
		var runRequests []string
		// 150 minutes of history is inside the default 7-day lookback.
		handler := runsTestHandler(t, makeRuns(150, now.Add(-time.Minute), time.Minute), &runRequests)
		server := httptest.NewServer(handler)
		t.Cleanup(server.Close)
		client, err := NewClient(Config{
			BaseURL:                      server.URL,
			Token:                        testToken,
			RetryDelay:                   -1,
			MaxAutopilotRunsPerAutopilot: -1,
			AllowPrivateHosts:            true,
		})
		if err != nil {
			t.Fatalf("NewClient: %v", err)
		}
		snap, err := client.FetchSnapshot(context.Background())
		if err != nil {
			t.Fatalf("FetchSnapshot: %v", err)
		}
		if len(snap.AutopilotRuns) != 150 {
			t.Fatalf("runs = %d, want 150", len(snap.AutopilotRuns))
		}
		if got := strings.Join(runRequests, ","); got != "limit=100&offset=0,limit=100&offset=100" {
			t.Fatalf("run requests = %q", got)
		}
	})
}

func TestListAutopilotRunsPaginationGuard(t *testing.T) {
	var calls int
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		limit := 20
		if raw := r.URL.Query().Get("limit"); raw != "" {
			limit, _ = strconv.Atoi(raw)
		}
		runs := make([]map[string]any, 0, limit)
		for i := 0; i < limit; i++ {
			id := fmt.Sprintf("run-%03d", i)
			if i == 0 {
				// Every page starts with the same run, simulating an instance
				// that ignores the offset parameter.
				id = "same"
			}
			runs = append(runs, map[string]any{
				"id":           id,
				"autopilot_id": "ap-1",
				"status":       "completed",
				"triggered_at": "2026-12-01T00:00:00Z",
				"created_at":   "2026-12-01T00:00:00Z",
			})
		}
		body, _ := json.Marshal(map[string]any{"runs": runs, "total": 500})
		writeJSONString(w, string(body))
	})
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client, err := NewClient(Config{
		BaseURL:                      server.URL,
		Token:                        testToken,
		RetryDelay:                   -1,
		MaxAutopilotRunsPerAutopilot: -1,
		AutopilotRunLookback:         -1,
		AllowPrivateHosts:            true,
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	// Drive fetchAutopilotRuns directly to isolate the stall guard.
	_, err = client.fetchAutopilotRuns(context.Background(), "ws-1", Autopilot{ID: "ap-1", Title: "Busy"})
	if err == nil || !strings.Contains(err.Error(), "did not advance") {
		t.Fatalf("error = %v, want pagination stall error", err)
	}
	if calls != 2 {
		t.Fatalf("calls = %d, want 2", calls)
	}
}

func TestListIssuesByStatus(t *testing.T) {
	issues, _ := json.Marshal([]json.RawMessage{
		json.RawMessage(`{"id":"i-1","workspace_id":"ws-1","title":"a","status":"in_progress","created_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-01T00:00:00Z"}`),
		json.RawMessage(`{"id":"i-2","workspace_id":"ws-1","title":"b","status":"blocked","created_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-01T00:00:00Z"}`),
		json.RawMessage(`{"id":"i-3","workspace_id":"ws-1","title":"c","status":"in_progress","created_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-01T00:00:00Z"}`),
	})
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"issues":`+string(issues)+`,"total":3}`)
	})
	client, _ := newTestClient(t, handler)
	groups, err := client.ListIssuesByStatus(context.Background(), "ws-1")
	if err != nil {
		t.Fatalf("ListIssuesByStatus: %v", err)
	}
	if len(groups["in_progress"]) != 2 || len(groups["blocked"]) != 1 {
		t.Fatalf("unexpected groups: %v", groupCounts(groups))
	}
	if groups["in_progress"][0].ID != "i-1" || groups["in_progress"][1].ID != "i-3" {
		t.Fatalf("group order changed: %+v", groups["in_progress"])
	}
}
