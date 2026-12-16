package poller

import (
	"context"
	"database/sql"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func testAnomaly(fingerprint, instanceID, subjectID string, at time.Time) Anomaly {
	return Anomaly{
		Fingerprint:  fingerprint,
		InstanceID:   instanceID,
		InstanceName: "demo",
		Type:         AnomalyAutopilotRunFailed,
		Severity:     SeverityError,
		SubjectType:  SubjectAutopilotRun,
		SubjectID:    subjectID,
		WorkspaceID:  "ws-1",
		Title:        "Autopilot 运行失败：每日巡检",
		Detail:       "timeout",
		Metadata:     map[string]any{"autopilot_id": "ap-1", "attempt": 2.0},
		DetectedAt:   at,
		RecordedAt:   at,
	}
}

func openTestSQLite(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestMemoryStoreDedupe(t *testing.T) {
	t0 := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	ctx := context.Background()
	store := NewMemoryStore()
	fp := Fingerprint("inst-1", AnomalyAutopilotRunFailed, SubjectAutopilotRun, "run-1")

	first, created, err := store.Record(ctx, testAnomaly(fp, "inst-1", "run-1", t0), time.Hour)
	if err != nil || !created {
		t.Fatalf("first record: created=%v err=%v", created, err)
	}
	if first.ID == "" || !first.RecordedAt.Equal(t0) {
		t.Fatalf("first record not populated: %+v", first)
	}

	dup, created, err := store.Record(ctx, testAnomaly(fp, "inst-1", "run-1", t0.Add(30*time.Minute)), time.Hour)
	if err != nil || created {
		t.Fatalf("duplicate within window: created=%v err=%v", created, err)
	}
	if dup.ID != first.ID || !dup.RecordedAt.Equal(t0) {
		t.Fatalf("duplicate should return original entry, got %+v", dup)
	}

	// A different fingerprint is never deduplicated.
	otherFP := Fingerprint("inst-1", AnomalyRuntimeOffline, SubjectRuntime, "rt-1")
	if _, created, err := store.Record(ctx, testAnomaly(otherFP, "inst-1", "rt-1", t0.Add(10*time.Minute)), time.Hour); err != nil || !created {
		t.Fatalf("different fingerprint: created=%v err=%v", created, err)
	}

	// Exactly one hour after the last record the anomaly is recorded again.
	again, created, err := store.Record(ctx, testAnomaly(fp, "inst-1", "run-1", t0.Add(time.Hour)), time.Hour)
	if err != nil || !created {
		t.Fatalf("record at window boundary: created=%v err=%v", created, err)
	}
	if again.ID == first.ID {
		t.Fatalf("new record should have a new id")
	}

	all, err := store.ListRecorded(ctx, time.Time{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(all) != 3 {
		t.Fatalf("expected 3 records, got %d", len(all))
	}
	if !all[0].RecordedAt.Equal(t0.Add(time.Hour)) || !all[2].RecordedAt.Equal(t0) {
		t.Fatalf("records not newest-first: %s .. %s", all[0].RecordedAt, all[2].RecordedAt)
	}

	filtered, err := store.ListRecorded(ctx, t0.Add(45*time.Minute))
	if err != nil {
		t.Fatalf("list since: %v", err)
	}
	for _, rec := range filtered {
		if rec.RecordedAt.Before(t0.Add(45 * time.Minute)) {
			t.Fatalf("record before since: %s", rec.RecordedAt)
		}
	}
}

func TestMemoryStoreConcurrentRecord(t *testing.T) {
	t0 := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	store := NewMemoryStore()
	fp := Fingerprint("inst-1", AnomalyTaskStale, SubjectTask, "iss-1")
	var createdCount atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, created, err := store.Record(context.Background(), testAnomaly(fp, "inst-1", "iss-1", t0), time.Hour); err == nil && created {
				createdCount.Add(1)
			}
		}()
	}
	wg.Wait()
	if got := createdCount.Load(); got != 1 {
		t.Fatalf("expected exactly 1 created record, got %d", got)
	}
}

func TestSQLiteStoreDedupeAndPersistence(t *testing.T) {
	t0 := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "hub.db")
	fp := Fingerprint("inst-1", AnomalyAutopilotRunFailed, SubjectAutopilotRun, "run-1")

	db := openTestSQLite(t, path)
	store, err := NewSQLiteStore(db)
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	// Schema creation must be idempotent.
	if _, err := NewSQLiteStore(db); err != nil {
		t.Fatalf("second new store: %v", err)
	}

	first, created, err := store.Record(ctx, testAnomaly(fp, "inst-1", "run-1", t0), time.Hour)
	if err != nil || !created {
		t.Fatalf("first record: created=%v err=%v", created, err)
	}
	dup, created, err := store.Record(ctx, testAnomaly(fp, "inst-1", "run-1", t0.Add(59*time.Minute+59*time.Second)), time.Hour)
	if err != nil || created {
		t.Fatalf("duplicate within window: created=%v err=%v", created, err)
	}
	if dup.ID != first.ID || !dup.RecordedAt.Equal(t0) {
		t.Fatalf("duplicate returned %+v, want original id=%s recorded=%s", dup, first.ID, t0)
	}
	if _, created, err := store.Record(ctx, testAnomaly(fp, "inst-1", "run-1", t0.Add(time.Hour)), time.Hour); err != nil || !created {
		t.Fatalf("record at window boundary: created=%v err=%v", created, err)
	}

	// Reopen the database: the dedupe state must survive a restart.
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	db2 := openTestSQLite(t, path)
	store2, err := NewSQLiteStore(db2)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	suppressed, created, err := store2.Record(ctx, testAnomaly(fp, "inst-1", "run-1", t0.Add(90*time.Minute)), time.Hour)
	if err != nil || created {
		t.Fatalf("record after restart within window: created=%v err=%v", created, err)
	}
	if !suppressed.RecordedAt.Equal(t0.Add(time.Hour)) {
		t.Fatalf("suppressed recorded_at = %s, want %s", suppressed.RecordedAt, t0.Add(time.Hour))
	}
	if _, created, err := store2.Record(ctx, testAnomaly(fp, "inst-1", "run-1", t0.Add(2*time.Hour+time.Minute)), time.Hour); err != nil || !created {
		t.Fatalf("record after window and restart: created=%v err=%v", created, err)
	}

	all, err := store2.ListRecorded(ctx, time.Time{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(all) != 3 {
		t.Fatalf("expected 3 persisted records, got %d", len(all))
	}
	if !all[0].RecordedAt.Equal(t0.Add(2*time.Hour+time.Minute)) || !all[2].RecordedAt.Equal(t0) {
		t.Fatalf("records not newest-first: first=%s last=%s", all[0].RecordedAt, all[2].RecordedAt)
	}
	last := all[0]
	if last.Type != AnomalyAutopilotRunFailed || last.SubjectType != SubjectAutopilotRun || last.SubjectID != "run-1" {
		t.Fatalf("persisted identity mismatch: %+v", last)
	}
	if last.Metadata["autopilot_id"] != "ap-1" || last.Metadata["attempt"] != 2.0 {
		t.Fatalf("persisted metadata mismatch: %+v", last.Metadata)
	}
	if last.Title == "" || last.InstanceName != "demo" || last.WorkspaceID != "ws-1" {
		t.Fatalf("persisted fields mismatch: %+v", last)
	}

	since := t0.Add(time.Hour)
	recent, err := store2.ListRecorded(ctx, since)
	if err != nil {
		t.Fatalf("list since: %v", err)
	}
	if len(recent) != 2 {
		t.Fatalf("expected 2 records since %s, got %d", since, len(recent))
	}
	for _, rec := range recent {
		if rec.RecordedAt.Before(since) {
			t.Fatalf("record %s before since %s", rec.RecordedAt, since)
		}
	}
}

func TestSQLiteStoreNilDBAndCanceledContext(t *testing.T) {
	if _, err := NewSQLiteStore(nil); err == nil {
		t.Fatal("expected error for nil db")
	}
	db := openTestSQLite(t, filepath.Join(t.TempDir(), "hub.db"))
	store, err := NewSQLiteStore(db)
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := store.Record(ctx, testAnomaly("fp", "inst-1", "run-1", time.Now().UTC()), time.Hour); err == nil {
		t.Fatal("expected error for canceled context")
	}
}
