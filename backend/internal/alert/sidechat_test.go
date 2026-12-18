package alert

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sarices/multica-hub/backend/internal/config"
	"github.com/sarices/multica-hub/backend/internal/instance"
	"github.com/sarices/multica-hub/backend/internal/multica"
)

type fakeInstanceProvider struct {
	views map[string]instance.View
	creds map[string]instance.Credentials
}

func (f *fakeInstanceProvider) Get(ctx context.Context, id string) (*instance.View, error) {
	view, ok := f.views[id]
	if !ok {
		return nil, instance.ErrNotFound
	}
	return &view, nil
}

func (f *fakeInstanceProvider) Credentials(ctx context.Context, id string) (instance.Credentials, error) {
	creds, ok := f.creds[id]
	if !ok {
		return instance.Credentials{}, errors.New("missing credentials")
	}
	return creds, nil
}

func allowPrivateTestHosts(notifier *SideChatNotifier) *SideChatNotifier {
	notifier.newClient = func(cfg multica.Config) (ChatClient, error) {
		cfg.AllowPrivateHosts = true
		return multica.NewClient(cfg)
	}
	return notifier
}

type sideChatServerState struct {
	mu             sync.Mutex
	sessionCreates int
	messages       []string
	sessions       []string
	failSession1   bool
}

func newSideChatTestServer(t *testing.T, state *sideChatServerState) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Workspace-ID") != "ws-1" || r.Header.Get("Authorization") != "Bearer mul_pat" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"bad auth"}`))
			return
		}
		state.mu.Lock()
		defer state.mu.Unlock()
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/chat/sessions":
			state.sessionCreates++
			id := "sess-" + string(rune('0'+state.sessionCreates))
			state.sessions = append(state.sessions, id)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"` + id + `","workspace_id":"ws-1","agent_id":"agent-1","title":"告警","status":"active"}`))
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/chat/sessions/") && strings.HasSuffix(r.URL.Path, "/messages"):
			sessionID := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/chat/sessions/"), "/messages")
			if state.failSession1 && sessionID == "sess-1" {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"error":"chat session not found"}`))
				return
			}
			state.messages = append(state.messages, sessionID)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"message_id":"msg-1","task_id":"task-1","queued":true}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"not found"}`))
		}
	}))
}

func TestSideChatNotifierReusesAndRecreatesSession(t *testing.T) {
	state := &sideChatServerState{}
	server := newSideChatTestServer(t, state)
	defer server.Close()
	store := newTestStore(t)
	instances := &fakeInstanceProvider{
		views: map[string]instance.View{
			"inst-1": {ID: "inst-1", Name: "demo", APIURL: server.URL},
		},
		creds: map[string]instance.Credentials{
			"inst-1": {OwnerPAT: "mul_pat"},
		},
	}
	cfg := config.SideChatConfig{
		InstanceID:  "inst-1",
		WorkspaceID: "ws-1",
		AgentID:     "agent-1",
		Title:       "Multica Hub 告警",
	}
	notifier := allowPrivateTestHosts(NewSideChatNotifier(cfg, instances, store, 5*time.Second, "https://hub.example.com"))
	if !notifier.Configured() || !notifier.ChannelStatus().Configured {
		t.Fatalf("notifier should be configured")
	}
	ctx := context.Background()
	n := Notification{
		Kind:         EventTriggered,
		InstanceName: "demo",
		Severity:     "error",
		Title:        "Autopilot 运行失败",
		Detail:       "timeout",
		OccurredAt:   time.Date(2026, 12, 17, 4, 0, 0, 0, time.UTC),
	}

	if err := notifier.Send(ctx, n); err != nil {
		t.Fatalf("first Send: %v", err)
	}
	if state.sessionCreates != 1 || len(state.messages) != 1 || state.messages[0] != "sess-1" {
		t.Fatalf("after first send: creates=%d messages=%v", state.sessionCreates, state.messages)
	}
	key := notifier.sessionKey()
	if stored, ok, err := store.GetSetting(ctx, key); err != nil || !ok || stored != "sess-1" {
		t.Fatalf("stored session = %q %v %v", stored, ok, err)
	}

	if err := notifier.Send(ctx, n); err != nil {
		t.Fatalf("second Send: %v", err)
	}
	if state.sessionCreates != 1 || len(state.messages) != 2 {
		t.Fatalf("after second send: creates=%d messages=%v", state.sessionCreates, state.messages)
	}

	// Upstream lost the cached session; the notifier recreates it and retries.
	state.failSession1 = true
	if err := notifier.Send(ctx, n); err != nil {
		t.Fatalf("third Send: %v", err)
	}
	if state.sessionCreates != 2 || len(state.sessions) != 2 || state.sessions[1] != "sess-2" {
		t.Fatalf("after recreate: creates=%d sessions=%v", state.sessionCreates, state.sessions)
	}
	if stored, _, _ := store.GetSetting(ctx, key); stored != "sess-2" {
		t.Fatalf("recreated session = %q, want sess-2", stored)
	}
}

func TestSideChatNotifierExplicitSessionAndErrors(t *testing.T) {
	state := &sideChatServerState{}
	server := newSideChatTestServer(t, state)
	defer server.Close()
	store := newTestStore(t)
	instances := &fakeInstanceProvider{
		views: map[string]instance.View{"inst-1": {ID: "inst-1", Name: "demo", APIURL: server.URL}},
		creds: map[string]instance.Credentials{"inst-1": {OwnerPAT: "mul_pat"}},
	}
	notifier := allowPrivateTestHosts(NewSideChatNotifier(config.SideChatConfig{
		InstanceID: "inst-1", WorkspaceID: "ws-1", AgentID: "agent-1", SessionID: "explicit-1",
	}, instances, store, 5*time.Second, ""))
	if err := notifier.Send(context.Background(), Notification{Kind: EventTest, Title: "t"}); err != nil {
		t.Fatalf("Send explicit: %v", err)
	}
	if state.sessionCreates != 0 || len(state.messages) != 1 || state.messages[0] != "explicit-1" {
		t.Fatalf("explicit session: creates=%d messages=%v", state.sessionCreates, state.messages)
	}

	noPAT := NewSideChatNotifier(config.SideChatConfig{
		InstanceID: "inst-1", WorkspaceID: "ws-1", AgentID: "agent-1",
	}, &fakeInstanceProvider{
		views: map[string]instance.View{"inst-1": {ID: "inst-1", Name: "demo", APIURL: server.URL}},
		creds: map[string]instance.Credentials{"inst-1": {OwnerPAT: ""}},
	}, store, 5*time.Second, "")
	if err := noPAT.Send(context.Background(), Notification{Kind: EventTest, Title: "t"}); err == nil {
		t.Fatal("Send succeeded without owner PAT")
	}
	missing := NewSideChatNotifier(config.SideChatConfig{
		InstanceID: "missing", WorkspaceID: "ws-1", AgentID: "agent-1",
	}, instances, store, 5*time.Second, "")
	if err := missing.Send(context.Background(), Notification{Kind: EventTest, Title: "t"}); err == nil {
		t.Fatal("Send succeeded with missing instance")
	}
	unconfigured := NewSideChatNotifier(config.SideChatConfig{}, instances, store, 5*time.Second, "")
	if unconfigured.Configured() {
		t.Fatal("empty config should not be configured")
	}
	if err := unconfigured.Send(context.Background(), Notification{Kind: EventTest, Title: "t"}); err == nil {
		t.Fatal("unconfigured Send succeeded")
	}
}

func TestDescribeSideChatErrorAddsRuntimeHint(t *testing.T) {
	err := describeSideChatError(&multica.HTTPError{
		StatusCode: http.StatusConflict,
		Code:       "agent_runtime_required",
		Message:    "the target needs a runtime",
	})
	if !strings.Contains(err.Error(), "bind a runtime") {
		t.Fatalf("error = %v", err)
	}
	plain := errors.New("boom")
	if got := describeSideChatError(plain); !errors.Is(got, plain) {
		t.Fatalf("plain error = %v", got)
	}
}
