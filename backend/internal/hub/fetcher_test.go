package hub

import (
	"context"
	"errors"
	"io"
	"log"
	"strings"
	"testing"
	"time"

	"github.com/sarices/multica-hub/backend/internal/instance"
	"github.com/sarices/multica-hub/backend/internal/multica"
	"github.com/sarices/multica-hub/backend/internal/poller"
	"github.com/sarices/multica-hub/backend/internal/version"
)

type fakeRegistry struct {
	views      []instance.View
	creds      map[string]instance.Credentials
	listErr    error
	getErr     error
	credsErr   error
	versionErr error
	updates    map[string]string
}

func (f *fakeRegistry) List(context.Context) ([]instance.View, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return append([]instance.View(nil), f.views...), nil
}

func (f *fakeRegistry) Get(_ context.Context, id string) (*instance.View, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	for _, view := range f.views {
		if view.ID == id {
			copied := view
			return &copied, nil
		}
	}
	return nil, errors.New("instance not found")
}

func (f *fakeRegistry) Credentials(_ context.Context, id string) (instance.Credentials, error) {
	if f.credsErr != nil {
		return instance.Credentials{}, f.credsErr
	}
	return f.creds[id], nil
}

func (f *fakeRegistry) UpdateVersion(_ context.Context, id, ver string) (*instance.View, error) {
	if f.versionErr != nil {
		return nil, f.versionErr
	}
	if f.updates == nil {
		f.updates = make(map[string]string)
	}
	f.updates[id] = ver
	for i := range f.views {
		if f.views[i].ID == id {
			f.views[i].Version = ver
			copied := f.views[i]
			return &copied, nil
		}
	}
	return nil, errors.New("instance not found")
}

type fakeClient struct {
	snapshot *multica.Snapshot
	err      error
}

func (f *fakeClient) FetchSnapshot(context.Context) (*multica.Snapshot, error) {
	return f.snapshot, f.err
}

func discardLogger() *log.Logger {
	return log.New(io.Discard, "", 0)
}

func testView() instance.View {
	return instance.View{
		ID:        "inst-1",
		Name:      "Demo",
		APIURL:    "http://demo.example",
		DBHost:    "db.example",
		DBPort:    5432,
		DBName:    "multica",
		DBUser:    "multica",
		DBSSLMode: "disable",
	}
}

func TestFetchSnapshotGatesVersionAndConvertsSnapshot(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	registry := &fakeRegistry{
		views: []instance.View{testView()},
		creds: map[string]instance.Credentials{
			"inst-1": {OwnerPAT: "mul_test_token", DBPassword: "fixture-password"},
		},
	}
	var checkedDB version.DBConfig
	checkCalls := 0
	var clientCfg multica.Config
	clientCalls := 0

	snapshot := &multica.Snapshot{
		Workspaces: []multica.Workspace{
			{ID: "ws-1", Name: "Core", Slug: "core", IssuePrefix: "CORE", CreatedAt: now.Add(-48 * time.Hour), UpdatedAt: now.Add(-time.Hour)},
		},
		Members: []multica.Member{
			{ID: "m-1", WorkspaceID: "ws-1", UserID: "user-1", Role: "owner", Name: "Alice", Email: "alice@example.com"},
			{ID: "m-2", WorkspaceID: "ws-1", UserID: "user-2", Role: "member", Email: "bob@example.com"},
		},
		Agents: []multica.Agent{
			{ID: "a-1", WorkspaceID: "ws-1", Name: "Coder", Description: "codes", Status: "active", RuntimeID: "rt-1", RuntimeMode: "daemon", Model: "model-x"},
		},
		Issues: []multica.Issue{
			{
				ID: "i-1", WorkspaceID: "ws-1", Identifier: "CORE-1", Title: "Agent task",
				Status: "in_progress", StatusCategory: "started", StatusName: "In Progress",
				Priority: "high", AssigneeType: "agent", AssigneeID: "a-1",
				CreatedAt: now.Add(-24 * time.Hour), UpdatedAt: now.Add(-time.Hour),
			},
			{
				ID: "i-2", WorkspaceID: "ws-1", Identifier: "CORE-2", Title: "Member task",
				Status: "blocked", StatusCategory: "started", Priority: "urgent",
				AssigneeType: "member", AssigneeID: "user-2",
			},
			{
				ID: "i-3", WorkspaceID: "ws-1", Identifier: "CORE-3", Title: "Explicit assignee",
				Status: "todo", AssigneeType: "agent", AssigneeID: "a-1", AssigneeName: "Provided Name",
			},
		},
		Autopilots: []multica.Autopilot{
			{
				ID: "ap-1", WorkspaceID: "ws-1", ProjectID: "proj-1", Title: "Daily triage",
				Description: "triage", Status: "active", PauseReason: "", AssigneeType: "agent",
				AssigneeID: "a-1", ExecutionMode: "create_issue", LastRunAt: now.Add(-time.Hour),
				LastRunStatus: "failed", NextRunAt: now.Add(time.Hour), TriggerKinds: []string{"schedule"},
				CreatedAt: now.Add(-48 * time.Hour), UpdatedAt: now.Add(-time.Hour),
			},
		},
		AutopilotRuns: []multica.AutopilotRun{
			{
				ID: "run-1", AutopilotID: "ap-1", AutopilotName: "Daily triage", WorkspaceID: "ws-1",
				TriggerID: "trig-1", Source: "schedule", Status: "failed", IssueID: "i-1", TaskID: "task-1",
				FailureReason: "runtime offline", ReasonCode: "runtime_offline",
				TriggeredAt: now.Add(-time.Hour), CompletedAt: now.Add(-time.Hour + time.Minute),
				CreatedAt: now.Add(-time.Hour),
			},
		},
		Runtimes: []multica.Runtime{
			{ID: "rt-1", WorkspaceID: "ws-1", DaemonID: "daemon-1", Name: "mac-mini", CustomName: "Mac Mini", Status: "online", RuntimeMode: "daemon", Provider: "claude_code", DeviceInfo: "Mac mini", LastSeenAt: now.Add(-time.Minute)},
		},
	}

	adapter := NewFetchAdapter(registry, Options{
		Logger:               discardLogger(),
		RequestTimeout:       12 * time.Second,
		VersionCheckTimeout:  5 * time.Second,
		MaxAutopilotRuns:     25,
		AutopilotRunLookback: 48 * time.Hour,
		Now:                  func() time.Time { return now },
		CheckVersion: func(_ context.Context, cfg version.DBConfig) (version.Result, error) {
			checkCalls++
			checkedDB = cfg
			return version.Result{
				Version: "v0.16.0", Known: true, Supported: true,
				Migrations: 855, LatestMigration: "831_cli_login_code_consumed_idx",
			}, nil
		},
		NewClient: func(cfg multica.Config) (SnapshotClient, error) {
			clientCalls++
			clientCfg = cfg
			return &fakeClient{snapshot: snapshot}, nil
		},
	})

	got, err := adapter.FetchSnapshot(context.Background(), poller.Target{ID: "inst-1", Name: "Demo"})
	if err != nil {
		t.Fatalf("FetchSnapshot error: %v", err)
	}
	if checkCalls != 1 || clientCalls != 1 {
		t.Fatalf("checkCalls=%d clientCalls=%d, want 1/1", checkCalls, clientCalls)
	}
	if checkedDB.Host != "db.example" || checkedDB.Port != 5432 || checkedDB.Database != "multica" ||
		checkedDB.User != "multica" || checkedDB.Password != "fixture-password" || checkedDB.SSLMode != "disable" {
		t.Fatalf("version DBConfig = %+v", checkedDB)
	}
	if clientCfg.BaseURL != "http://demo.example" || clientCfg.Token != "mul_test_token" ||
		clientCfg.Timeout != 12*time.Second || clientCfg.MaxAutopilotRunsPerAutopilot != 25 ||
		clientCfg.AutopilotRunLookback != 48*time.Hour {
		t.Fatalf("multica.Config = %+v", clientCfg)
	}
	if gotUpdate := registry.updates["inst-1"]; gotUpdate != "v0.16.0" {
		t.Fatalf("UpdateVersion = %q, want v0.16.0", gotUpdate)
	}
	gate, ok := adapter.Gate("inst-1")
	if !ok {
		t.Fatal("gate record missing")
	}
	if !gate.Supported || gate.Unsupported || gate.Err != "" || gate.Version != "v0.16.0" ||
		gate.Migrations != 855 || gate.LatestMigration != "831_cli_login_code_consumed_idx" ||
		!gate.CheckedAt.Equal(now) {
		t.Fatalf("gate = %+v", gate)
	}

	if len(got.Workspaces) != 1 || got.Workspaces[0].Name != "Core" || got.Workspaces[0].IssuePrefix != "CORE" {
		t.Fatalf("converted workspaces = %+v", got.Workspaces)
	}
	if len(got.Members) != 2 || got.Members[0].Name != "Alice" || got.Members[1].Email != "bob@example.com" {
		t.Fatalf("converted members = %+v", got.Members)
	}
	if len(got.Issues) != 3 {
		t.Fatalf("converted issues = %d, want 3", len(got.Issues))
	}
	if got.Issues[0].StatusCategory != "started" || got.Issues[0].StatusName != "In Progress" ||
		got.Issues[0].AssigneeName != "Coder" {
		t.Fatalf("converted issue 0 = %+v", got.Issues[0])
	}
	if got.Issues[1].AssigneeName != "bob@example.com" {
		t.Fatalf("member assignee name = %q, want bob@example.com", got.Issues[1].AssigneeName)
	}
	if got.Issues[2].AssigneeName != "Provided Name" {
		t.Fatalf("explicit assignee name overwritten: %q", got.Issues[2].AssigneeName)
	}
	if len(got.Autopilots) != 1 {
		t.Fatalf("converted autopilots = %d, want 1", len(got.Autopilots))
	}
	ap := got.Autopilots[0]
	if ap.ProjectID != "proj-1" || ap.AssigneeName != "Coder" || ap.LastRunStatus != "failed" ||
		!ap.NextRunAt.Equal(now.Add(time.Hour)) || len(ap.TriggerKinds) != 1 || ap.TriggerKinds[0] != "schedule" {
		t.Fatalf("converted autopilot = %+v", ap)
	}
	if len(got.AutopilotRuns) != 1 || got.AutopilotRuns[0].AutopilotName != "Daily triage" ||
		got.AutopilotRuns[0].FailureReason != "runtime offline" || got.AutopilotRuns[0].WorkspaceID != "ws-1" {
		t.Fatalf("converted runs = %+v", got.AutopilotRuns)
	}
	if len(got.Runtimes) != 1 || got.Runtimes[0].CustomName != "Mac Mini" || got.Runtimes[0].Provider != "claude_code" {
		t.Fatalf("converted runtimes = %+v", got.Runtimes)
	}
	if len(got.Agents) != 1 || got.Agents[0].Name != "Coder" || got.Agents[0].RuntimeID != "rt-1" || got.Agents[0].Model != "model-x" {
		t.Fatalf("converted agents = %+v", got.Agents)
	}
}

func TestFetchSnapshotRejectsUnsupportedVersionBeforeHTTP(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	registry := &fakeRegistry{
		views: []instance.View{testView()},
		creds: map[string]instance.Credentials{"inst-1": {OwnerPAT: "mul_test_token"}},
	}
	unsupported := &version.UnsupportedError{
		Result: version.Result{
			Version: "v0.15.1", Known: true, Supported: false,
			Migrations: 842, LatestMigration: "818_lark_app_connection_auth_version",
		},
		Supported: []string{"v0.16.0"},
	}
	clientCalls := 0
	adapter := NewFetchAdapter(registry, Options{
		Logger: discardLogger(),
		Now:    func() time.Time { return now },
		CheckVersion: func(context.Context, version.DBConfig) (version.Result, error) {
			return unsupported.Result, unsupported
		},
		NewClient: func(multica.Config) (SnapshotClient, error) {
			clientCalls++
			return &fakeClient{}, nil
		},
	})
	_, err := adapter.FetchSnapshot(context.Background(), poller.Target{ID: "inst-1", Name: "Demo"})
	if err == nil {
		t.Fatal("FetchSnapshot succeeded for unsupported version")
	}
	var gotUnsupported *version.UnsupportedError
	if !errors.As(err, &gotUnsupported) {
		t.Fatalf("error type = %T, want *version.UnsupportedError: %v", err, err)
	}
	if clientCalls != 0 {
		t.Fatalf("multica client was called %d times for unsupported version", clientCalls)
	}
	if len(registry.updates) != 0 {
		t.Fatalf("registry version updated for unsupported instance: %v", registry.updates)
	}
	gate, ok := adapter.Gate("inst-1")
	if !ok || !gate.Unsupported || gate.Supported || gate.Version != "v0.15.1" || gate.Err == "" {
		t.Fatalf("gate = %+v (ok=%v)", gate, ok)
	}
}

func TestFetchSnapshotHandlesFailures(t *testing.T) {
	t.Run("version check error", func(t *testing.T) {
		registry := &fakeRegistry{
			views: []instance.View{testView()},
			creds: map[string]instance.Credentials{"inst-1": {OwnerPAT: "mul_test_token"}},
		}
		clientCalls := 0
		adapter := NewFetchAdapter(registry, Options{
			Logger: discardLogger(),
			CheckVersion: func(context.Context, version.DBConfig) (version.Result, error) {
				return version.Result{}, errors.New("connect to postgres database: dial tcp: refused")
			},
			NewClient: func(multica.Config) (SnapshotClient, error) {
				clientCalls++
				return &fakeClient{}, nil
			},
		})
		if _, err := adapter.FetchSnapshot(context.Background(), poller.Target{ID: "inst-1"}); err == nil {
			t.Fatal("FetchSnapshot succeeded after version check error")
		}
		if clientCalls != 0 {
			t.Fatalf("client called %d times after version check error", clientCalls)
		}
		gate, _ := adapter.Gate("inst-1")
		if gate.Supported || gate.Unsupported || !strings.Contains(gate.Err, "refused") {
			t.Fatalf("gate = %+v", gate)
		}
	})

	t.Run("credentials error", func(t *testing.T) {
		registry := &fakeRegistry{
			views:    []instance.View{testView()},
			credsErr: errors.New("decrypt failed"),
		}
		checkCalls := 0
		adapter := NewFetchAdapter(registry, Options{
			Logger: discardLogger(),
			CheckVersion: func(context.Context, version.DBConfig) (version.Result, error) {
				checkCalls++
				return version.Result{}, nil
			},
		})
		if _, err := adapter.FetchSnapshot(context.Background(), poller.Target{ID: "inst-1"}); err == nil {
			t.Fatal("FetchSnapshot succeeded after credentials error")
		}
		if checkCalls != 0 {
			t.Fatalf("version check called %d times after credentials error", checkCalls)
		}
		gate, ok := adapter.Gate("inst-1")
		if !ok || !strings.Contains(gate.Err, "load database credentials") {
			t.Fatalf("gate = %+v (ok=%v)", gate, ok)
		}
	})

	t.Run("multica client error", func(t *testing.T) {
		registry := &fakeRegistry{
			views: []instance.View{testView()},
			creds: map[string]instance.Credentials{"inst-1": {OwnerPAT: "mul_test_token"}},
		}
		adapter := NewFetchAdapter(registry, Options{
			Logger: discardLogger(),
			CheckVersion: func(context.Context, version.DBConfig) (version.Result, error) {
				return version.Result{Version: "v0.16.0", Known: true, Supported: true, Migrations: 855}, nil
			},
			NewClient: func(multica.Config) (SnapshotClient, error) {
				return &fakeClient{err: errors.New("HTTP 401: unauthorized")}, nil
			},
		})
		_, err := adapter.FetchSnapshot(context.Background(), poller.Target{ID: "inst-1"})
		if err == nil || !strings.Contains(err.Error(), "inst-1") || !strings.Contains(err.Error(), "401") {
			t.Fatalf("error = %v", err)
		}
		gate, _ := adapter.Gate("inst-1")
		if !gate.Supported || gate.Err != "" {
			t.Fatalf("version gate should still be supported: %+v", gate)
		}
	})

	t.Run("missing instance", func(t *testing.T) {
		registry := &fakeRegistry{}
		adapter := NewFetchAdapter(registry, Options{Logger: discardLogger()})
		if _, err := adapter.FetchSnapshot(context.Background(), poller.Target{ID: "gone"}); err == nil {
			t.Fatal("FetchSnapshot succeeded for missing instance")
		}
	})
}

func TestPreflightRecordsGatesAndPrunesRemovedInstances(t *testing.T) {
	view := testView()
	view.Version = "v0.16.0"
	registry := &fakeRegistry{
		views: []instance.View{view},
		creds: map[string]instance.Credentials{"inst-1": {OwnerPAT: "mul_test_token"}},
	}
	adapter := NewFetchAdapter(registry, Options{
		Logger: discardLogger(),
		CheckVersion: func(context.Context, version.DBConfig) (version.Result, error) {
			return version.Result{
				Version: "v0.16.0", Known: true, Supported: true,
				Migrations: 855, LatestMigration: "831_cli_login_code_consumed_idx",
			}, nil
		},
	})
	records := adapter.Preflight(context.Background())
	if len(records) != 1 || !records[0].Supported || records[0].Version != "v0.16.0" {
		t.Fatalf("preflight records = %+v", records)
	}
	if len(registry.updates) != 0 {
		t.Fatalf("UpdateVersion called when stored version already matched: %v", registry.updates)
	}
	if _, ok := adapter.Gate("inst-1"); !ok {
		t.Fatal("gate record not stored for inst-1")
	}

	registry.views = nil
	if records := adapter.Preflight(context.Background()); len(records) != 0 {
		t.Fatalf("preflight after removal = %+v", records)
	}
	if _, ok := adapter.Gate("inst-1"); ok {
		t.Fatal("gate record for removed instance was not pruned")
	}
}

func TestPreflightUsesBatchCheckAll(t *testing.T) {
	view := testView()
	view.Version = "v0.16.0"
	registry := &fakeRegistry{
		views: []instance.View{view},
		creds: map[string]instance.Credentials{"inst-1": {DBPassword: "secret"}},
	}
	var gotTargets []version.Target
	adapter := NewFetchAdapter(registry, Options{
		Logger: discardLogger(),
		CheckAll: func(_ context.Context, targets []version.Target) []version.Outcome {
			gotTargets = append([]version.Target(nil), targets...)
			return []version.Outcome{{
				Target: targets[0],
				Result: version.Result{
					Version: "v0.16.0", Known: true, Supported: true, Migrations: 855,
				},
			}}
		},
	})
	records := adapter.Preflight(context.Background())
	if len(gotTargets) != 1 || gotTargets[0].InstanceID != "inst-1" || gotTargets[0].DB.Password != "secret" {
		t.Fatalf("batch check targets = %+v", gotTargets)
	}
	if len(records) != 1 || !records[0].Supported || records[0].Version != "v0.16.0" {
		t.Fatalf("preflight records = %+v", records)
	}
	gate, ok := adapter.Gate("inst-1")
	if !ok || !gate.Supported || gate.Version != "v0.16.0" {
		t.Fatalf("gate = %+v, ok = %v", gate, ok)
	}
}
