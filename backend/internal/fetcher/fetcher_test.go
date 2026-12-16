package fetcher

import (
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sarices/multica-hub/backend/internal/instance"
	"github.com/sarices/multica-hub/backend/internal/multica"
	"github.com/sarices/multica-hub/backend/internal/poller"
	"github.com/sarices/multica-hub/backend/internal/version"
)

type fakeRegistry struct {
	views   []instance.View
	creds   map[string]instance.Credentials
	updated map[string]string
}

func (f *fakeRegistry) List(ctx context.Context) ([]instance.View, error) {
	return append([]instance.View(nil), f.views...), nil
}

func (f *fakeRegistry) Get(ctx context.Context, id string) (*instance.View, error) {
	for i := range f.views {
		if f.views[i].ID == id {
			view := f.views[i]
			return &view, nil
		}
	}
	return nil, instance.ErrNotFound
}

func (f *fakeRegistry) Credentials(ctx context.Context, id string) (instance.Credentials, error) {
	creds, ok := f.creds[id]
	if !ok {
		return instance.Credentials{}, errors.New("missing credentials")
	}
	return creds, nil
}

func (f *fakeRegistry) UpdateVersion(ctx context.Context, id, ver string) (*instance.View, error) {
	if f.updated == nil {
		f.updated = make(map[string]string)
	}
	f.updated[id] = ver
	for i := range f.views {
		if f.views[i].ID == id {
			f.views[i].Version = ver
			view := f.views[i]
			return &view, nil
		}
	}
	return nil, instance.ErrNotFound
}

func TestListTargets(t *testing.T) {
	registry := &fakeRegistry{views: []instance.View{
		{ID: "i-1", Name: "one"},
		{ID: "i-2", Name: "two"},
	}}
	targets, err := New(registry, nil).ListTargets(context.Background())
	if err != nil {
		t.Fatalf("ListTargets: %v", err)
	}
	if len(targets) != 2 || targets[0].ID != "i-1" || targets[1].Name != "two" {
		t.Fatalf("targets = %+v", targets)
	}
}

func TestFetchSnapshotBlocksAPIWhenPreviouslyRejected(t *testing.T) {
	var apiCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apiCalls.Add(1)
		w.Write([]byte(`[]`))
	}))
	t.Cleanup(server.Close)

	registry := &fakeRegistry{
		views: []instance.View{{ID: "i-1", Name: "demo", APIURL: server.URL, DBHost: "127.0.0.1", DBPort: 1, DBName: "multica", DBUser: "multica"}},
		creds: map[string]instance.Credentials{"i-1": {OwnerPAT: "pat", DBPassword: "secret"}},
	}
	gate := NewGate()
	gate.Reject("i-1", "unsupported Multica version v9.9.9")
	fetcher := New(registry, gate)

	_, err := fetcher.FetchSnapshot(context.Background(), poller.Target{ID: "i-1", Name: "demo"})
	if err == nil || !strings.Contains(err.Error(), "version gate") {
		t.Fatalf("FetchSnapshot error = %v", err)
	}
	if apiCalls.Load() != 0 {
		t.Fatalf("Multica API was called %d times for a rejected instance", apiCalls.Load())
	}
}

func TestFetchSnapshotBlocksAPIWhenVersionCheckFails(t *testing.T) {
	var apiCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apiCalls.Add(1)
		w.Write([]byte(`[]`))
	}))
	t.Cleanup(server.Close)

	registry := &fakeRegistry{
		views: []instance.View{{ID: "i-1", Name: "demo", APIURL: server.URL, DBHost: "127.0.0.1", DBPort: 1, DBName: "multica", DBUser: "multica"}},
		creds: map[string]instance.Credentials{"i-1": {OwnerPAT: "pat", DBPassword: "secret"}},
	}
	fetcher := New(registry, nil)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := fetcher.FetchSnapshot(ctx, poller.Target{ID: "i-1", Name: "demo"})
	if err == nil || !strings.Contains(err.Error(), "version gate") {
		t.Fatalf("FetchSnapshot error = %v", err)
	}
	if apiCalls.Load() != 0 {
		t.Fatalf("Multica API was called %d times when the version check failed", apiCalls.Load())
	}
}

func TestCheckStartupLogsAndContinuesOnUnreachableDB(t *testing.T) {
	registry := &fakeRegistry{
		views: []instance.View{{ID: "i-1", Name: "demo", DBHost: "127.0.0.1", DBPort: 1, DBName: "multica", DBUser: "multica"}},
		creds: map[string]instance.Credentials{"i-1": {DBPassword: "secret"}},
	}
	gate := NewGate()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	gate.CheckStartup(ctx, registry, log.New(io.Discard, "", 0))
	if _, rejected := gate.Rejection("i-1"); rejected {
		t.Fatal("transient connection failure must not permanently reject the instance")
	}
}

func TestIsRejection(t *testing.T) {
	if !isRejection(&version.UnsupportedError{}) {
		t.Fatal("UnsupportedError should be a rejection")
	}
	if !isRejection(&version.SchemaTableError{}) {
		t.Fatal("SchemaTableError should be a rejection")
	}
	if isRejection(errors.New("connection refused")) {
		t.Fatal("generic error should not be a permanent rejection")
	}
}

func TestMapSnapshotMapsAllSlices(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	in := &multica.Snapshot{
		Workspaces: []multica.Workspace{{ID: "ws-1", Name: "Atelier Demo", CreatedAt: now}},
		Members:    []multica.Member{{ID: "m-1", WorkspaceID: "ws-1", UserID: "u-1", Role: "owner"}},
		Issues: []multica.Issue{{
			ID: "i-1", WorkspaceID: "ws-1", Identifier: "DEMO-1", Title: "Task",
			Status: "in_progress", Priority: "high", AssigneeName: "Alice", UpdatedAt: now,
		}},
		Agents:     []multica.Agent{{ID: "a-1", WorkspaceID: "ws-1", Name: "Agent", Status: "active"}},
		Runtimes:   []multica.Runtime{{ID: "r-1", WorkspaceID: "ws-1", Name: "pi", CustomName: "Pi Runner", Status: "online"}},
		Autopilots: []multica.Autopilot{{ID: "ap-1", WorkspaceID: "ws-1", Title: "Daily", Status: "active"}},
		AutopilotRuns: []multica.AutopilotRun{{
			ID: "run-1", AutopilotID: "ap-1", AutopilotName: "Daily", WorkspaceID: "ws-1",
			Status: "failed", FailureReason: "timeout", TriggeredAt: now,
		}},
	}

	out := mapSnapshot(in)
	if len(out.Workspaces) != 1 || out.Workspaces[0].Name != "Atelier Demo" {
		t.Fatalf("workspaces = %+v", out.Workspaces)
	}
	if len(out.Members) != 1 || out.Members[0].UserID != "u-1" {
		t.Fatalf("members = %+v", out.Members)
	}
	if len(out.Issues) != 1 || out.Issues[0].Identifier != "DEMO-1" || out.Issues[0].AssigneeName != "Alice" {
		t.Fatalf("issues = %+v", out.Issues)
	}
	if len(out.Agents) != 1 || out.Agents[0].Name != "Agent" {
		t.Fatalf("agents = %+v", out.Agents)
	}
	if len(out.Runtimes) != 1 || out.Runtimes[0].Name != "Pi Runner" {
		t.Fatalf("runtimes = %+v", out.Runtimes)
	}
	if len(out.Autopilots) != 1 || out.Autopilots[0].Title != "Daily" {
		t.Fatalf("autopilots = %+v", out.Autopilots)
	}
	if len(out.AutopilotRuns) != 1 || out.AutopilotRuns[0].FailureReason != "timeout" {
		t.Fatalf("autopilot runs = %+v", out.AutopilotRuns)
	}
}
