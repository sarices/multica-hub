package alert

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sarices/multica-hub/backend/internal/poller"
)

type fakeChannel struct {
	mu         sync.Mutex
	name       string
	configured bool
	failures   int
	sent       []Notification
	calls      int
}

func (f *fakeChannel) Name() string     { return f.name }
func (f *fakeChannel) Configured() bool { return f.configured }
func (f *fakeChannel) Send(ctx context.Context, n Notification) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.failures > 0 {
		f.failures--
		return errors.New("temporary channel failure")
	}
	f.sent = append(f.sent, n)
	return nil
}

func TestServiceEvaluateProcessDueAndRetry(t *testing.T) {
	store := newTestStore(t)
	now := time.Date(2026, 12, 17, 4, 0, 0, 0, time.UTC)
	side := &fakeChannel{name: ChannelSideChat, configured: true}
	email := &fakeChannel{name: ChannelEmail, configured: true, failures: 2}
	service := NewService(store, Options{
		Now:         func() time.Time { return now },
		MaxAttempts: 3,
		RetryBase:   time.Millisecond,
		Channels:    []Channel{side, email},
	})
	ctx := context.Background()

	if got := service.ConfiguredChannels(); len(got) != 2 || got[0] != ChannelSideChat || got[1] != ChannelEmail {
		t.Fatalf("configured channels = %v", got)
	}
	service.Evaluate(ctx, sampleAnomalies(now))
	service.ProcessDue(ctx)
	if len(side.sent) != 2 {
		t.Fatalf("side chat sent = %d, want 2", len(side.sent))
	}
	if len(email.sent) != 0 || email.calls != 2 {
		t.Fatalf("email calls = %d sent = %d, want 2/0", email.calls, len(email.sent))
	}

	now = now.Add(2 * time.Millisecond)
	service.ProcessDue(ctx)
	if len(email.sent) != 2 {
		t.Fatalf("email sent after retry = %d, want 2", len(email.sent))
	}
	if side.sent[0].Kind != EventTriggered || side.sent[0].InstanceID != "inst-1" {
		t.Fatalf("notification = %+v", side.sent[0])
	}

	events, _, err := store.ListEvents(ctx, EventFilter{})
	if err != nil {
		t.Fatalf("ListEvents: %v", err)
	}
	for _, event := range events {
		for _, delivery := range event.Deliveries {
			wantAttempts := 1
			if delivery.Channel == ChannelEmail {
				wantAttempts = 2
			}
			if delivery.Status != DeliverySent || delivery.Attempts != wantAttempts {
				t.Fatalf("delivery = %+v", delivery)
			}
		}
	}
}

func TestServicePermanentFailureAndUnconfiguredChannel(t *testing.T) {
	store := newTestStore(t)
	now := time.Date(2026, 12, 17, 4, 0, 0, 0, time.UTC)
	side := &fakeChannel{name: ChannelSideChat, configured: true}
	email := &fakeChannel{name: ChannelEmail, configured: true, failures: 10}
	service := NewService(store, Options{
		Now:         func() time.Time { return now },
		MaxAttempts: 2,
		RetryBase:   time.Millisecond,
		Channels:    []Channel{side, email},
	})
	ctx := context.Background()
	service.Evaluate(ctx, sampleAnomalies(now)[:1])
	service.ProcessDue(ctx)
	now = now.Add(2 * time.Millisecond)
	service.ProcessDue(ctx)

	events, _, _ := store.ListEvents(ctx, EventFilter{})
	if len(events) != 1 {
		t.Fatalf("events = %d, want 1", len(events))
	}
	byChannel := map[string]AlertDelivery{}
	for _, delivery := range events[0].Deliveries {
		byChannel[delivery.Channel] = delivery
	}
	if byChannel[ChannelSideChat].Status != DeliverySent {
		t.Fatalf("side chat delivery = %+v", byChannel[ChannelSideChat])
	}
	if byChannel[ChannelEmail].Status != DeliveryFailed ||
		byChannel[ChannelEmail].Attempts != 2 ||
		!strings.Contains(byChannel[ChannelEmail].LastError, "temporary channel failure") {
		t.Fatalf("email delivery = %+v", byChannel[ChannelEmail])
	}

	// Only configured channels receive deliveries.
	side.configured = false
	service = NewService(store, Options{
		Now:      func() time.Time { return now },
		Channels: []Channel{side, email},
	})
	if len(service.ConfiguredChannels()) != 1 || service.ConfiguredChannels()[0] != ChannelEmail {
		t.Fatalf("configured channels = %v", service.ConfiguredChannels())
	}
	status := service.ChannelsStatus()
	if status.SideChat.Configured || !status.Email.Configured {
		t.Fatalf("channels status = %+v", status)
	}
}

func TestServiceSendTest(t *testing.T) {
	store := newTestStore(t)
	now := time.Date(2026, 12, 17, 4, 0, 0, 0, time.UTC)
	side := &fakeChannel{name: ChannelSideChat, configured: true}
	email := &fakeChannel{name: ChannelEmail, configured: true}
	service := NewService(store, Options{
		Now:      func() time.Time { return now },
		Channels: []Channel{side, email},
	})
	ctx := context.Background()

	event, results, err := service.SendTest(ctx, "", "", nil)
	if err != nil {
		t.Fatalf("SendTest: %v", err)
	}
	if event.Kind != EventTest || len(results) != 2 {
		t.Fatalf("event = %+v results = %+v", event, results)
	}
	for _, result := range results {
		if result.Status != DeliverySent {
			t.Fatalf("result = %+v", result)
		}
	}
	if len(side.sent) != 1 || len(email.sent) != 1 || side.sent[0].Kind != EventTest {
		t.Fatalf("sent side=%+v email=%+v", side.sent, email.sent)
	}

	// A failing configured channel reports failed and ok=false.
	email.failures = 1
	event, results, err = service.SendTest(ctx, "自定义标题", "详情", []string{ChannelEmail})
	if err != nil {
		t.Fatalf("SendTest email: %v", err)
	}
	if len(results) != 1 || results[0].Status != DeliveryFailed || !strings.Contains(results[0].Error, "temporary") {
		t.Fatalf("results = %+v", results)
	}
	if len(event.Deliveries) != 1 {
		t.Fatalf("event deliveries = %+v", event.Deliveries)
	}

	// Explicitly requested but unconfigured channel is recorded as skipped.
	side.configured = false
	_, results, err = service.SendTest(ctx, "", "", []string{ChannelSideChat})
	if err != nil {
		t.Fatalf("SendTest skipped: %v", err)
	}
	if len(results) != 1 || results[0].Status != DeliverySkipped {
		t.Fatalf("skipped results = %+v", results)
	}

	if _, _, err := service.SendTest(ctx, "", "", []string{"sms"}); err == nil {
		t.Fatal("SendTest accepted unsupported channel")
	}
	side.configured = false
	email.configured = false
	if _, _, err := service.SendTest(ctx, "", "", nil); !errors.Is(err, ErrNoChannels) {
		t.Fatalf("SendTest no channels err = %v", err)
	}
}

func TestSendTestWaitsForDeliveryLockBeforeCreatingEvent(t *testing.T) {
	store := newTestStore(t)
	now := time.Date(2026, 12, 17, 4, 0, 0, 0, time.UTC)
	side := &fakeChannel{name: ChannelSideChat, configured: true}
	service := NewService(store, Options{
		Now:      func() time.Time { return now },
		Channels: []Channel{side},
	})
	ctx := context.Background()

	service.retryMu.Lock()
	errCh := make(chan error, 1)
	go func() {
		_, _, err := service.SendTest(ctx, "", "", []string{ChannelSideChat})
		errCh <- err
	}()
	time.Sleep(30 * time.Millisecond)
	if _, total, err := store.ListEvents(ctx, EventFilter{}); err != nil || total != 0 {
		service.retryMu.Unlock()
		t.Fatalf("test event created while delivery worker held lock: total=%d err=%v", total, err)
	}
	service.retryMu.Unlock()

	if err := <-errCh; err != nil {
		t.Fatalf("SendTest: %v", err)
	}
	if _, total, _ := store.ListEvents(ctx, EventFilter{Kind: EventTest}); total != 1 {
		t.Fatalf("test events = %d, want 1", total)
	}
	if side.calls != 1 {
		t.Fatalf("side chat calls = %d, want 1", side.calls)
	}
}

func TestHandlerEndpoints(t *testing.T) {
	store := newTestStore(t)
	now := time.Date(2026, 12, 17, 4, 0, 0, 0, time.UTC)
	side := &fakeChannel{name: ChannelSideChat, configured: true}
	email := &fakeChannel{name: ChannelEmail, configured: true}
	service := NewService(store, Options{
		Now:      func() time.Time { return now },
		Channels: []Channel{side, email},
	})
	ctx := context.Background()
	service.Evaluate(ctx, sampleAnomalies(now))
	service.ProcessDue(ctx)

	mux := http.NewServeMux()
	NewHandler(service, HandlerOptions{}).Register(mux)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/alerts?limit=1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/alerts status = %d body=%s", rec.Code, rec.Body.String())
	}
	var list listEventsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if list.Total != 2 || len(list.Events) != 1 || list.Limit != 1 || len(list.Events[0].Deliveries) != 2 {
		t.Fatalf("list = %+v", list)
	}
	if !list.Channels.SideChat.Configured || !list.Channels.Email.Configured {
		t.Fatalf("channels = %+v", list.Channels)
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/alerts?limit=bad", nil))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid_query") {
		t.Fatalf("invalid query = %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/alert-incidents?active=true&type=task_stale", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET incidents status = %d", rec.Code)
	}
	var incidents listIncidentsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &incidents); err != nil {
		t.Fatalf("decode incidents: %v", err)
	}
	if incidents.Total != 1 || incidents.Incidents[0].AnomalyType != "task_stale" {
		t.Fatalf("incidents = %+v", incidents)
	}

	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/alerts/test", strings.NewReader(`{"channels":["email"],"title":"测试"}`))
	req.Header.Set("Content-Type", "application/json")
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST test status = %d body=%s", rec.Code, rec.Body.String())
	}
	var testResp testAlertResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &testResp); err != nil {
		t.Fatalf("decode test response: %v", err)
	}
	if !testResp.OK || len(testResp.Results) != 1 || testResp.Results[0].Channel != ChannelEmail {
		t.Fatalf("test response = %+v", testResp)
	}

	demoMux := http.NewServeMux()
	NewHandler(service, HandlerOptions{DemoMode: true}).Register(demoMux)
	rec = httptest.NewRecorder()
	demoMux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/alerts/test", strings.NewReader(`{}`)))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("demo test status = %d, want 403", rec.Code)
	}
}

func TestFormatText(t *testing.T) {
	n := Notification{
		Kind:         EventTriggered,
		InstanceID:   "inst-1",
		InstanceName: "demo",
		AnomalyType:  string(poller.AnomalyTaskStale),
		Severity:     string(poller.SeverityWarning),
		SubjectType:  string(poller.SubjectTask),
		SubjectID:    "issue-1",
		Title:        "任务超时未更新：BLUE-1",
		Detail:       "状态为 in_progress",
		Metadata:     map[string]any{"stale_hours": 25},
		OccurredAt:   time.Date(2026, 12, 17, 4, 0, 0, 0, time.UTC),
	}
	text := FormatText(n, "https://hub.example.com/")
	for _, want := range []string{
		"Multica Hub 告警通知",
		"[警告] 任务超时未更新",
		"实例：demo (inst-1)",
		"标题：任务超时未更新：BLUE-1",
		"详情：状态为 in_progress",
		"stale_hours=25",
		"控制台：https://hub.example.com",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("text missing %q:\n%s", want, text)
		}
	}
}
