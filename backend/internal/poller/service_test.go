package poller

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

type stubTargets struct {
	mu   sync.Mutex
	list []Target
	err  error
}

func (s *stubTargets) ListTargets(ctx context.Context) ([]Target, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return nil, s.err
	}
	return append([]Target(nil), s.list...), nil
}

func (s *stubTargets) Set(list []Target, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.list = list
	s.err = err
}

type stubFetcher struct {
	mu        sync.Mutex
	fn        func(ctx context.Context, target Target) (Snapshot, error)
	calls     map[string]int
	active    int
	maxActive int
}

func newStubFetcher(fn func(ctx context.Context, target Target) (Snapshot, error)) *stubFetcher {
	return &stubFetcher{fn: fn, calls: make(map[string]int)}
}

func (f *stubFetcher) FetchSnapshot(ctx context.Context, target Target) (Snapshot, error) {
	f.mu.Lock()
	f.calls[target.ID]++
	f.active++
	if f.active > f.maxActive {
		f.maxActive = f.active
	}
	fn := f.fn
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		f.active--
		f.mu.Unlock()
	}()
	if fn == nil {
		return Snapshot{}, nil
	}
	return fn(ctx, target)
}

func (f *stubFetcher) Calls(id string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[id]
}

func (f *stubFetcher) TotalCalls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	total := 0
	for _, count := range f.calls {
		total += count
	}
	return total
}

func (f *stubFetcher) MaxActive() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.maxActive
}

func (f *stubFetcher) SetFn(fn func(ctx context.Context, target Target) (Snapshot, error)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fn = fn
}

func quietLogger() *log.Logger {
	return log.New(io.Discard, "", 0)
}

func snapshotWithAnomalies(t0 time.Time) Snapshot {
	return Snapshot{
		Workspaces: []Workspace{{ID: "ws-1", Name: "demo"}},
		Members:    []Member{{ID: "m-1", WorkspaceID: "ws-1", UserID: "u-1", Role: "owner"}},
		Issues: []Issue{
			{ID: "iss-stale", WorkspaceID: "ws-1", Identifier: "BLUE-10", Title: "卡住的任务", Status: "in_progress", UpdatedAt: t0.Add(-25 * time.Hour)},
			{ID: "iss-fresh", WorkspaceID: "ws-1", Identifier: "BLUE-11", Title: "进行中", Status: "in_progress", UpdatedAt: t0.Add(-time.Hour)},
			{ID: "iss-done", WorkspaceID: "ws-1", Identifier: "BLUE-12", Title: "已完成", Status: "done", UpdatedAt: t0.Add(-30 * time.Hour)},
		},
		Autopilots: []Autopilot{{ID: "ap-1", WorkspaceID: "ws-1", Title: "每日巡检", Status: "active"}},
		AutopilotRuns: []AutopilotRun{
			{ID: "run-failed", AutopilotID: "ap-1", Status: "failed", FailureReason: "timeout", CompletedAt: t0.Add(-time.Hour)},
			{ID: "run-ok", AutopilotID: "ap-1", Status: "completed", CompletedAt: t0.Add(-time.Hour)},
		},
		Runtimes: []Runtime{
			{ID: "rt-offline", WorkspaceID: "ws-1", Name: "atelier", Status: "offline", LastSeenAt: t0.Add(-time.Hour)},
			{ID: "rt-online", WorkspaceID: "ws-1", Name: "laptop", Status: "online"},
		},
		Agents: []Agent{{ID: "agent-1", WorkspaceID: "ws-1", Name: "cici", Status: "idle"}},
	}
}

func cleanSnapshot(t0 time.Time) Snapshot {
	return Snapshot{
		Workspaces: []Workspace{{ID: "ws-1", Name: "demo"}},
		Issues: []Issue{
			{ID: "iss-fresh", WorkspaceID: "ws-1", Identifier: "BLUE-11", Title: "进行中", Status: "in_progress", UpdatedAt: t0.Add(-time.Hour)},
		},
		Runtimes: []Runtime{
			{ID: "rt-online", WorkspaceID: "ws-1", Name: "laptop", Status: "online"},
		},
	}
}

func findBySubject(t *testing.T, anomalies []Anomaly, subjectID string) Anomaly {
	t.Helper()
	for _, a := range anomalies {
		if a.SubjectID == subjectID {
			return a
		}
	}
	t.Fatalf("anomaly %s not found in %+v", subjectID, anomalies)
	return Anomaly{}
}

func TestServiceDefaults(t *testing.T) {
	if DefaultInterval != 60*time.Second {
		t.Fatalf("DefaultInterval = %s, want 60s", DefaultInterval)
	}
	if DefaultStaleTaskThreshold != 24*time.Hour {
		t.Fatalf("DefaultStaleTaskThreshold = %s, want 24h", DefaultStaleTaskThreshold)
	}
	if DefaultDedupeWindow != time.Hour {
		t.Fatalf("DefaultDedupeWindow = %s, want 1h", DefaultDedupeWindow)
	}
	svc := NewService(Config{}, &stubTargets{}, newStubFetcher(nil), nil)
	if svc.cfg.Interval != 60*time.Second {
		t.Errorf("Interval = %s, want 60s", svc.cfg.Interval)
	}
	if svc.cfg.StaleTaskThreshold != 24*time.Hour {
		t.Errorf("StaleTaskThreshold = %s, want 24h", svc.cfg.StaleTaskThreshold)
	}
	if svc.cfg.DedupeWindow != time.Hour {
		t.Errorf("DedupeWindow = %s, want 1h", svc.cfg.DedupeWindow)
	}
	if svc.cfg.FetchTimeout != DefaultFetchTimeout {
		t.Errorf("FetchTimeout = %s, want %s", svc.cfg.FetchTimeout, DefaultFetchTimeout)
	}
	if svc.failureWindow != 24*time.Hour {
		t.Errorf("failureWindow = %s, want 24h", svc.failureWindow)
	}
	if _, ok := svc.store.(*MemoryStore); !ok {
		t.Errorf("nil store should fall back to MemoryStore, got %T", svc.store)
	}
}

func TestRefreshPopulatesCacheAndOverview(t *testing.T) {
	t0 := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	clock := &fakeClock{t: t0}
	targets := &stubTargets{list: []Target{{ID: "inst-b", Name: "beta"}, {ID: "inst-a", Name: "alpha"}}}
	fetcher := newStubFetcher(func(ctx context.Context, target Target) (Snapshot, error) {
		if target.ID == "inst-a" {
			return snapshotWithAnomalies(t0), nil
		}
		return Snapshot{Workspaces: []Workspace{{ID: "ws-2", Name: "other"}}}, nil
	})
	svc := NewService(Config{Now: clock.Now, Logger: quietLogger()}, targets, fetcher, nil)

	if err := svc.Refresh(context.Background()); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if !svc.RefreshedAt().Equal(t0) {
		t.Fatalf("RefreshedAt = %s, want %s", svc.RefreshedAt(), t0)
	}

	states := svc.Instances()
	if len(states) != 2 {
		t.Fatalf("expected 2 instances, got %d", len(states))
	}
	if states[0].InstanceID != "inst-a" || states[1].InstanceID != "inst-b" {
		t.Fatalf("instances not sorted by name: %s, %s", states[0].InstanceID, states[1].InstanceID)
	}
	alpha := states[0]
	if alpha.Snapshot == nil || len(alpha.Snapshot.Issues) != 3 {
		t.Fatalf("alpha snapshot not cached: %+v", alpha.Snapshot)
	}
	if !alpha.FetchedAt.Equal(t0) || !alpha.AttemptedAt.Equal(t0) {
		t.Fatalf("alpha timestamps = (%s, %s), want %s", alpha.FetchedAt, alpha.AttemptedAt, t0)
	}
	if alpha.LastError != "" {
		t.Fatalf("alpha LastError = %q", alpha.LastError)
	}
	if len(alpha.Anomalies) != 3 {
		t.Fatalf("alpha active anomalies = %d, want 3", len(alpha.Anomalies))
	}
	if _, ok := svc.Snapshot("inst-b"); !ok {
		t.Fatal("inst-b not cached")
	}
	if _, ok := svc.Snapshot("missing"); ok {
		t.Fatal("missing instance should not be cached")
	}

	overview := svc.Overview()
	if !overview.GeneratedAt.Equal(t0) || !overview.RefreshedAt.Equal(t0) {
		t.Fatalf("overview timestamps = (%s, %s)", overview.GeneratedAt, overview.RefreshedAt)
	}
	if len(overview.Instances) != 2 || len(overview.Anomalies) != 3 {
		t.Fatalf("overview instances=%d anomalies=%d", len(overview.Instances), len(overview.Anomalies))
	}
	var alphaOverview InstanceOverview
	for _, item := range overview.Instances {
		if item.InstanceID == "inst-a" {
			alphaOverview = item
		}
	}
	if !alphaOverview.Healthy {
		t.Error("alpha should be healthy")
	}
	if alphaOverview.Workspaces != 1 || alphaOverview.Members != 1 || alphaOverview.Agents != 1 {
		t.Errorf("alpha entity counts = %+v", alphaOverview)
	}
	if alphaOverview.TasksTotal != 3 || alphaOverview.TasksInProgress != 2 || alphaOverview.TasksBlocked != 0 {
		t.Errorf("alpha task counts = %+v", alphaOverview)
	}
	if alphaOverview.TasksByStatus["in_progress"] != 2 || alphaOverview.TasksByStatus["done"] != 1 {
		t.Errorf("alpha tasks_by_status = %+v", alphaOverview.TasksByStatus)
	}
	if alphaOverview.Autopilots != 1 || alphaOverview.AutopilotRuns != 2 || alphaOverview.AutopilotRunsFailed != 1 {
		t.Errorf("alpha autopilot counts = %+v", alphaOverview)
	}
	if alphaOverview.RuntimesTotal != 2 || alphaOverview.RuntimesOnline != 1 || alphaOverview.RuntimesOffline != 1 {
		t.Errorf("alpha runtime counts = %+v", alphaOverview)
	}
	if alphaOverview.ActiveAnomalies != 3 {
		t.Errorf("alpha active anomalies = %d, want 3", alphaOverview.ActiveAnomalies)
	}

	summary := overview.Summary
	if summary.Instances != 2 || summary.InstancesWithErrors != 0 {
		t.Errorf("summary instances = %+v", summary)
	}
	if summary.Workspaces != 2 || summary.TasksTotal != 3 || summary.TasksInProgress != 2 {
		t.Errorf("summary totals = %+v", summary)
	}
	if summary.RuntimesTotal != 2 || summary.RuntimesOnline != 1 || summary.RuntimesOffline != 1 {
		t.Errorf("summary runtimes = %+v", summary)
	}
	if summary.AutopilotRunsFailed != 1 || summary.ActiveAnomalies != 3 {
		t.Errorf("summary anomalies = %+v", summary)
	}
	if summary.AnomaliesByType[string(AnomalyAutopilotRunFailed)] != 1 ||
		summary.AnomaliesByType[string(AnomalyRuntimeOffline)] != 1 ||
		summary.AnomaliesByType[string(AnomalyTaskStale)] != 1 {
		t.Errorf("summary anomalies_by_type = %+v", summary.AnomaliesByType)
	}
	// Errors sort before warnings in the overview anomaly area.
	if overview.Anomalies[0].Severity != SeverityError || overview.Anomalies[1].Severity != SeverityError || overview.Anomalies[2].Severity != SeverityWarning {
		t.Errorf("anomaly severity order = %s, %s, %s", overview.Anomalies[0].Severity, overview.Anomalies[1].Severity, overview.Anomalies[2].Severity)
	}
	if len(svc.Anomalies()) != 3 || len(svc.InstanceAnomalies("inst-a")) != 3 || len(svc.InstanceAnomalies("inst-b")) != 0 {
		t.Errorf("anomaly accessors mismatch")
	}
}

func TestTriggerRefreshRunsImmediateCycle(t *testing.T) {
	t0 := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	clock := &fakeClock{t: t0}
	targets := &stubTargets{list: []Target{{ID: "inst-a", Name: "alpha"}}}
	fetched := make(chan struct{}, 1)
	release := make(chan struct{})
	fetcher := newStubFetcher(func(ctx context.Context, target Target) (Snapshot, error) {
		select {
		case fetched <- struct{}{}:
		default:
		}
		<-release
		return cleanSnapshot(t0), nil
	})
	svc := NewService(Config{Now: clock.Now, Logger: quietLogger()}, targets, fetcher, nil)

	svc.TriggerRefresh()
	// Coalesce multiple triggers while a refresh is pending/running.
	svc.TriggerRefresh()
	svc.TriggerRefresh()

	select {
	case <-fetched:
	case <-time.After(2 * time.Second):
		t.Fatal("immediate refresh was not triggered")
	}
	close(release)
	deadline := time.Now().Add(2 * time.Second)
	for {
		if states := svc.Instances(); len(states) == 1 && states[0].InstanceID == "inst-a" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("immediate refresh did not populate the cache")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if fetcher.Calls("inst-a") != 1 {
		t.Fatalf("fetch calls = %d, want 1 (coalesced triggers)", fetcher.Calls("inst-a"))
	}
}

func TestAnomalyDedupeWithinHourAndReRecordAfter(t *testing.T) {
	t0 := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	clock := &fakeClock{t: t0}
	targets := &stubTargets{list: []Target{{ID: "inst-a", Name: "alpha"}}}
	fetcher := newStubFetcher(func(ctx context.Context, target Target) (Snapshot, error) {
		return snapshotWithAnomalies(t0), nil
	})
	svc := NewService(Config{Now: clock.Now, Logger: quietLogger()}, targets, fetcher, nil)
	ctx := context.Background()

	if err := svc.Refresh(ctx); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	firstActive := svc.Anomalies()
	if len(firstActive) != 3 {
		t.Fatalf("expected 3 active anomalies, got %d", len(firstActive))
	}
	firstIDs := make(map[string]string, 3)
	for _, a := range firstActive {
		firstIDs[a.SubjectID] = a.ID
		if !a.DetectedAt.Equal(t0) || !a.RecordedAt.Equal(t0) {
			t.Errorf("%s timestamps = (%s, %s), want %s", a.SubjectID, a.DetectedAt, a.RecordedAt, t0)
		}
	}
	recorded, err := svc.RecordedAnomalies(ctx, time.Time{})
	if err != nil {
		t.Fatalf("recorded: %v", err)
	}
	if len(recorded) != 3 {
		t.Fatalf("expected 3 recorded anomalies, got %d", len(recorded))
	}

	// 30 minutes later: same anomalies stay active but are not logged again.
	clock.Advance(30 * time.Minute)
	if err := svc.Refresh(ctx); err != nil {
		t.Fatalf("refresh 2: %v", err)
	}
	recorded, _ = svc.RecordedAnomalies(ctx, time.Time{})
	if len(recorded) != 3 {
		t.Fatalf("within 1h dedupe window expected 3 records, got %d", len(recorded))
	}
	for _, a := range svc.Anomalies() {
		if a.ID != firstIDs[a.SubjectID] {
			t.Errorf("%s id changed while deduped: %s -> %s", a.SubjectID, firstIDs[a.SubjectID], a.ID)
		}
		if !a.DetectedAt.Equal(t0) || !a.RecordedAt.Equal(t0) {
			t.Errorf("%s timestamps changed while deduped: (%s, %s)", a.SubjectID, a.DetectedAt, a.RecordedAt)
		}
	}

	// 61 minutes after the first record: the same anomalies are logged once more.
	clock.Advance(31 * time.Minute)
	if err := svc.Refresh(ctx); err != nil {
		t.Fatalf("refresh 3: %v", err)
	}
	recorded, _ = svc.RecordedAnomalies(ctx, time.Time{})
	if len(recorded) != 6 {
		t.Fatalf("after 1h expected 6 records, got %d", len(recorded))
	}
	activeAfter := svc.Anomalies()
	if len(activeAfter) != 3 {
		t.Fatalf("overview anomaly area should show 3 active anomalies, got %d", len(activeAfter))
	}
	for _, a := range activeAfter {
		if !a.DetectedAt.Equal(t0) {
			t.Errorf("%s DetectedAt = %s, want episode start %s", a.SubjectID, a.DetectedAt, t0)
		}
		if !a.RecordedAt.Equal(t0.Add(61 * time.Minute)) {
			t.Errorf("%s RecordedAt = %s, want %s", a.SubjectID, a.RecordedAt, t0.Add(61*time.Minute))
		}
		if a.ID == firstIDs[a.SubjectID] {
			t.Errorf("%s should carry the new record id after re-recording", a.SubjectID)
		}
	}
	// Each fingerprint appears exactly twice in the log.
	counts := make(map[string]int)
	for _, rec := range recorded {
		counts[rec.Fingerprint]++
	}
	for fp, count := range counts {
		if count != 2 {
			t.Errorf("fingerprint %s recorded %d times, want 2", fp, count)
		}
	}
}

func TestAnomalyClearedAndReappearsWithinWindow(t *testing.T) {
	t0 := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	clock := &fakeClock{t: t0}
	current := snapshotWithAnomalies(t0)
	targets := &stubTargets{list: []Target{{ID: "inst-a", Name: "alpha"}}}
	fetcher := newStubFetcher(func(ctx context.Context, target Target) (Snapshot, error) {
		return current, nil
	})
	svc := NewService(Config{Now: clock.Now, Logger: quietLogger()}, targets, fetcher, nil)
	ctx := context.Background()

	if err := svc.Refresh(ctx); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	firstIDs := make(map[string]string)
	for _, a := range svc.Anomalies() {
		firstIDs[a.SubjectID] = a.ID
	}
	if len(firstIDs) != 3 {
		t.Fatalf("expected 3 anomalies, got %d", len(firstIDs))
	}

	// Anomalies resolve: active area empties, log keeps history.
	clock.Advance(10 * time.Minute)
	current = cleanSnapshot(t0)
	if err := svc.Refresh(ctx); err != nil {
		t.Fatalf("refresh clean: %v", err)
	}
	if got := svc.Anomalies(); len(got) != 0 {
		t.Fatalf("expected active anomalies to clear, got %d", len(got))
	}
	overview := svc.Overview()
	if overview.Summary.ActiveAnomalies != 0 || len(overview.Anomalies) != 0 {
		t.Fatalf("overview should show no active anomalies: %+v", overview.Summary)
	}
	recorded, _ := svc.RecordedAnomalies(ctx, time.Time{})
	if len(recorded) != 3 {
		t.Fatalf("history should keep 3 records, got %d", len(recorded))
	}

	// Anomalies reappear 20 minutes after the first record: new active episode,
	// but the log is deduplicated (same anomaly within 1h).
	clock.Advance(10 * time.Minute)
	current = snapshotWithAnomalies(t0)
	if err := svc.Refresh(ctx); err != nil {
		t.Fatalf("refresh reappear: %v", err)
	}
	reappeared := svc.Anomalies()
	if len(reappeared) != 3 {
		t.Fatalf("expected 3 active anomalies after reappearing, got %d", len(reappeared))
	}
	for _, a := range reappeared {
		if !a.DetectedAt.Equal(t0.Add(20 * time.Minute)) {
			t.Errorf("%s DetectedAt = %s, want %s", a.SubjectID, a.DetectedAt, t0.Add(20*time.Minute))
		}
		if a.ID != firstIDs[a.SubjectID] {
			t.Errorf("%s should reuse the covering record id while deduped", a.SubjectID)
		}
		if !a.RecordedAt.Equal(t0) {
			t.Errorf("%s RecordedAt = %s, want %s", a.SubjectID, a.RecordedAt, t0)
		}
	}
	recorded, _ = svc.RecordedAnomalies(ctx, time.Time{})
	if len(recorded) != 3 {
		t.Fatalf("reappearance within 1h should not add records, got %d", len(recorded))
	}
}

func TestFetchFailureKeepsPreviousCacheAndRecovers(t *testing.T) {
	t0 := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	clock := &fakeClock{t: t0}
	targets := &stubTargets{list: []Target{{ID: "inst-a", Name: "alpha"}, {ID: "inst-b", Name: "beta"}}}
	alphaSnap := snapshotWithAnomalies(t0)
	betaSnap := Snapshot{Workspaces: []Workspace{{ID: "ws-2", Name: "beta-ws"}}}
	fetcher := newStubFetcher(func(ctx context.Context, target Target) (Snapshot, error) {
		if target.ID == "inst-a" {
			return alphaSnap, nil
		}
		return betaSnap, nil
	})
	svc := NewService(Config{Now: clock.Now, Logger: quietLogger()}, targets, fetcher, nil)
	ctx := context.Background()

	if err := svc.Refresh(ctx); err != nil {
		t.Fatalf("first refresh: %v", err)
	}
	alphaBefore, _ := svc.Snapshot("inst-a")
	if len(alphaBefore.Anomalies) != 3 {
		t.Fatalf("expected 3 alpha anomalies, got %d", len(alphaBefore.Anomalies))
	}

	// Instance A fails, instance B returns new data.
	clock.Advance(time.Minute)
	betaSnap = Snapshot{Workspaces: []Workspace{{ID: "ws-2", Name: "beta-ws"}, {ID: "ws-3", Name: "beta-ws-2"}}}
	fetcher.SetFn(func(ctx context.Context, target Target) (Snapshot, error) {
		if target.ID == "inst-a" {
			return Snapshot{}, errors.New("connection refused")
		}
		return betaSnap, nil
	})
	err := svc.Refresh(ctx)
	if err == nil || !strings.Contains(err.Error(), "alpha") || !strings.Contains(err.Error(), "connection refused") {
		t.Fatalf("refresh error = %v, want alpha connection refused", err)
	}

	alphaAfter, _ := svc.Snapshot("inst-a")
	if alphaAfter.Snapshot == nil || len(alphaAfter.Snapshot.Issues) != 3 {
		t.Fatalf("alpha previous snapshot should be retained: %+v", alphaAfter.Snapshot)
	}
	if !alphaAfter.FetchedAt.Equal(t0) || !alphaAfter.AttemptedAt.Equal(t0.Add(time.Minute)) {
		t.Errorf("alpha timestamps = (%s, %s), want (%s, %s)", alphaAfter.FetchedAt, alphaAfter.AttemptedAt, t0, t0.Add(time.Minute))
	}
	if alphaAfter.LastError != "connection refused" {
		t.Errorf("alpha LastError = %q", alphaAfter.LastError)
	}
	if len(alphaAfter.Anomalies) != 3 {
		t.Errorf("alpha active anomalies should be retained, got %d", len(alphaAfter.Anomalies))
	}
	betaAfter, _ := svc.Snapshot("inst-b")
	if len(betaAfter.Snapshot.Workspaces) != 2 || !betaAfter.FetchedAt.Equal(t0.Add(time.Minute)) || betaAfter.LastError != "" {
		t.Errorf("beta should be refreshed independently: %+v", betaAfter)
	}
	overview := svc.Overview()
	if overview.Summary.InstancesWithErrors != 1 || overview.Summary.ActiveAnomalies != 3 {
		t.Errorf("overview summary = %+v", overview.Summary)
	}
	for _, item := range overview.Instances {
		if item.InstanceID == "inst-a" && item.Healthy {
			t.Error("failed alpha should not be healthy")
		}
		if item.InstanceID == "inst-b" && !item.Healthy {
			t.Error("refreshed beta should be healthy")
		}
	}

	// Recovery clears LastError and keeps the same anomaly episode.
	clock.Advance(time.Minute)
	fetcher.SetFn(func(ctx context.Context, target Target) (Snapshot, error) {
		if target.ID == "inst-a" {
			return alphaSnap, nil
		}
		return betaSnap, nil
	})
	if err := svc.Refresh(ctx); err != nil {
		t.Fatalf("recovery refresh: %v", err)
	}
	recovered, _ := svc.Snapshot("inst-a")
	if recovered.LastError != "" {
		t.Errorf("LastError should clear after recovery: %q", recovered.LastError)
	}
	if !recovered.FetchedAt.Equal(t0.Add(2 * time.Minute)) {
		t.Errorf("FetchedAt after recovery = %s", recovered.FetchedAt)
	}
	anomalies := svc.InstanceAnomalies("inst-a")
	if len(anomalies) != 3 {
		t.Fatalf("expected 3 anomalies after recovery, got %d", len(anomalies))
	}
	for _, a := range anomalies {
		if !a.DetectedAt.Equal(t0) {
			t.Errorf("%s DetectedAt reset after recovery: %s", a.SubjectID, a.DetectedAt)
		}
	}
	recorded, _ := svc.RecordedAnomalies(ctx, time.Time{})
	if len(recorded) != 3 {
		t.Fatalf("recovery within 1h should not duplicate log entries, got %d", len(recorded))
	}
}

func TestRefreshListTargetsErrorKeepsCache(t *testing.T) {
	t0 := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	clock := &fakeClock{t: t0}
	targets := &stubTargets{list: []Target{{ID: "inst-a", Name: "alpha"}}}
	fetcher := newStubFetcher(func(ctx context.Context, target Target) (Snapshot, error) {
		return snapshotWithAnomalies(t0), nil
	})
	svc := NewService(Config{Now: clock.Now, Logger: quietLogger()}, targets, fetcher, nil)
	ctx := context.Background()
	if err := svc.Refresh(ctx); err != nil {
		t.Fatalf("refresh: %v", err)
	}

	clock.Advance(time.Minute)
	targets.Set(nil, errors.New("registry unavailable"))
	if err := svc.Refresh(ctx); err == nil || !strings.Contains(err.Error(), "registry unavailable") {
		t.Fatalf("expected registry error, got %v", err)
	}
	state, ok := svc.Snapshot("inst-a")
	if !ok || state.Snapshot == nil {
		t.Fatal("cache should survive list failure")
	}
	if !svc.RefreshedAt().Equal(t0) {
		t.Errorf("RefreshedAt changed on failed list: %s", svc.RefreshedAt())
	}
	if svc.InstanceAnomalies("inst-a") == nil || len(svc.InstanceAnomalies("inst-a")) != 3 {
		t.Errorf("active anomalies should survive list failure")
	}
}

func TestRefreshEvictsRemovedInstancesAndDedupesTargets(t *testing.T) {
	t0 := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	clock := &fakeClock{t: t0}
	targets := &stubTargets{list: []Target{
		{ID: "inst-a", Name: "alpha"},
		{ID: "inst-a", Name: "alpha"}, // duplicate
		{ID: "inst-b", Name: "beta"},
	}}
	fetcher := newStubFetcher(func(ctx context.Context, target Target) (Snapshot, error) {
		return Snapshot{}, nil
	})
	svc := NewService(Config{Now: clock.Now, Logger: quietLogger()}, targets, fetcher, nil)
	ctx := context.Background()

	if err := svc.Refresh(ctx); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if fetcher.Calls("inst-a") != 1 {
		t.Errorf("duplicate target should be fetched once, got %d", fetcher.Calls("inst-a"))
	}
	if len(svc.Instances()) != 2 {
		t.Fatalf("expected 2 instances, got %d", len(svc.Instances()))
	}

	targets.Set([]Target{{ID: "inst-a", Name: "alpha"}}, nil)
	if err := svc.Refresh(ctx); err != nil {
		t.Fatalf("refresh after removal: %v", err)
	}
	if _, ok := svc.Snapshot("inst-b"); ok {
		t.Error("removed instance should be evicted from cache")
	}
	if len(svc.Instances()) != 1 {
		t.Errorf("expected 1 instance after removal, got %d", len(svc.Instances()))
	}
}

func TestFetchTimeoutDoesNotBlockOtherInstances(t *testing.T) {
	targets := &stubTargets{list: []Target{{ID: "slow", Name: "slow"}, {ID: "fast", Name: "fast"}}}
	fetcher := newStubFetcher(func(ctx context.Context, target Target) (Snapshot, error) {
		if target.ID == "slow" {
			<-ctx.Done()
			return Snapshot{}, ctx.Err()
		}
		return snapshotWithAnomalies(time.Now().UTC()), nil
	})
	svc := NewService(Config{
		FetchTimeout:   30 * time.Millisecond,
		MaxConcurrency: 4,
		Logger:         quietLogger(),
	}, targets, fetcher, nil)

	start := time.Now()
	err := svc.Refresh(context.Background())
	elapsed := time.Since(start)
	if err == nil || !strings.Contains(err.Error(), "slow") {
		t.Fatalf("expected slow instance error, got %v", err)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("refresh took %s, timeout was not enforced", elapsed)
	}
	slow, ok := svc.Snapshot("slow")
	if !ok || !strings.Contains(slow.LastError, "deadline exceeded") {
		t.Fatalf("slow last error = %q", slow.LastError)
	}
	fast, ok := svc.Snapshot("fast")
	if !ok || fast.LastError != "" || fast.Snapshot == nil || len(fast.Anomalies) != 3 {
		t.Fatalf("fast instance not cached properly: %+v", fast)
	}
}

func TestRefreshBoundedConcurrency(t *testing.T) {
	targets := &stubTargets{}
	for i := 0; i < 9; i++ {
		targets.list = append(targets.list, Target{ID: fmt.Sprintf("inst-%d", i), Name: fmt.Sprintf("inst-%d", i)})
	}
	fetcher := newStubFetcher(func(ctx context.Context, target Target) (Snapshot, error) {
		time.Sleep(15 * time.Millisecond)
		return Snapshot{}, nil
	})
	svc := NewService(Config{MaxConcurrency: 3, Logger: quietLogger()}, targets, fetcher, nil)
	if err := svc.Refresh(context.Background()); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if total := fetcher.TotalCalls(); total != 9 {
		t.Errorf("total calls = %d, want 9", total)
	}
	maxActive := fetcher.MaxActive()
	if maxActive > 3 {
		t.Errorf("max concurrency = %d, want <= 3", maxActive)
	}
	if maxActive < 2 {
		t.Errorf("expected concurrent fetches, max concurrency = %d", maxActive)
	}
}

func TestRunPollsImmediatelyRepeatedlyAndStops(t *testing.T) {
	targets := &stubTargets{list: []Target{{ID: "inst-a", Name: "alpha"}}}
	fetcher := newStubFetcher(func(ctx context.Context, target Target) (Snapshot, error) {
		return Snapshot{Workspaces: []Workspace{{ID: "ws-1", Name: "demo"}}}, nil
	})
	svc := NewService(Config{
		Interval:     25 * time.Millisecond,
		FetchTimeout: time.Second,
		Logger:       quietLogger(),
	}, targets, fetcher, nil)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	start := time.Now()
	go func() {
		svc.Run(ctx)
		close(done)
	}()

	deadline := time.Now().Add(2 * time.Second)
	for fetcher.TotalCalls() < 3 {
		if time.Now().After(deadline) {
			cancel()
			<-done
			t.Fatalf("poller did not refresh repeatedly: calls=%d", fetcher.TotalCalls())
		}
		time.Sleep(5 * time.Millisecond)
	}
	if time.Since(start) > 2*time.Second {
		t.Error("initial poll was not immediate")
	}
	if _, ok := svc.Snapshot("inst-a"); !ok {
		t.Fatal("instance not cached by Run")
	}
	if max := fetcher.MaxActive(); max != 1 {
		t.Errorf("cycles overlapped: max active fetches = %d", max)
	}

	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not stop after context cancellation")
	}
	callsAfterStop := fetcher.TotalCalls()
	time.Sleep(60 * time.Millisecond)
	if got := fetcher.TotalCalls(); got != callsAfterStop {
		t.Errorf("poller kept running after cancellation: %d -> %d", callsAfterStop, got)
	}
}

func TestAccessorsReturnCopies(t *testing.T) {
	t0 := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	clock := &fakeClock{t: t0}
	targets := &stubTargets{list: []Target{{ID: "inst-a", Name: "alpha"}}}
	fetcher := newStubFetcher(func(ctx context.Context, target Target) (Snapshot, error) {
		return snapshotWithAnomalies(t0), nil
	})
	svc := NewService(Config{Now: clock.Now, Logger: quietLogger()}, targets, fetcher, nil)
	if err := svc.Refresh(context.Background()); err != nil {
		t.Fatalf("refresh: %v", err)
	}

	state, _ := svc.Snapshot("inst-a")
	state.Snapshot.Issues[0].Title = "mutated"
	state.Anomalies[0].Title = "mutated"
	state.Anomalies[0].Metadata["status"] = "mutated"

	fresh, _ := svc.Snapshot("inst-a")
	if fresh.Snapshot.Issues[0].Title == "mutated" {
		t.Error("snapshot accessor leaked internal slice")
	}
	if fresh.Anomalies[0].Title == "mutated" {
		t.Error("anomaly accessor leaked internal slice")
	}
	if fresh.Anomalies[0].Metadata["status"] == "mutated" {
		t.Error("anomaly accessor leaked internal metadata map")
	}

	overview := svc.Overview()
	overview.Anomalies[0].Metadata["status"] = "mutated"
	again := svc.Overview()
	if again.Anomalies[0].Metadata["status"] == "mutated" {
		t.Error("overview leaked internal metadata map")
	}
}

func TestRefreshRequiresTargetsAndFetcher(t *testing.T) {
	svc := NewService(Config{Logger: quietLogger()}, nil, nil, nil)
	if err := svc.Refresh(context.Background()); err == nil {
		t.Fatal("expected error without target source")
	}
	svc = NewService(Config{Logger: quietLogger()}, &stubTargets{}, nil, nil)
	if err := svc.Refresh(context.Background()); err == nil {
		t.Fatal("expected error without fetcher")
	}
}
