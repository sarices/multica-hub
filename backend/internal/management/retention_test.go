package management

import (
	"context"
	"io"
	"log"
	"path/filepath"
	"testing"
	"time"

	"github.com/sarices/multica-hub/backend/internal/database"
)

func discardLogger() *log.Logger {
	return log.New(io.Discard, "", 0)
}

func TestAuditRetentionCleanupDeletesOnlyExpired(t *testing.T) {
	db, store := openTestDB(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	retention := 90 * 24 * time.Hour

	entries := []AuditEntry{
		{RequestID: "req-old-91d", StartedAt: now.Add(-91 * 24 * time.Hour)},
		{RequestID: "req-old-90d-1s", StartedAt: now.Add(-retention - time.Second)},
		{RequestID: "req-boundary", StartedAt: now.Add(-retention)},
		{RequestID: "req-recent-89d", StartedAt: now.Add(-89 * 24 * time.Hour)},
		{RequestID: "req-recent-1h", StartedAt: now.Add(-time.Hour)},
		{RequestID: "req-old-pending", StartedAt: now.Add(-120 * 24 * time.Hour)},
	}
	for i, entry := range entries {
		entry.Action = ActionDeleteWorkspace
		entry.Outcome = OutcomeSuccess
		entry.Operator = OperatorHub
		entry.InstanceID = "inst-" + string(rune('a'+i%2))
		entry.InstanceName = "Instance"
		entry.WorkspaceID = "ws-" + string(rune('a'+i%3))
		if entry.RequestID == "req-old-pending" {
			entry.Outcome = OutcomePending
		}
		if err := store.Insert(ctx, entry); err != nil {
			t.Fatalf("Insert %s: %v", entry.RequestID, err)
		}
	}
	_, before, err := store.List(ctx, AuditFilter{})
	if err != nil {
		t.Fatalf("List before cleanup: %v", err)
	}
	if before != len(entries) {
		t.Fatalf("before total = %d, want %d", before, len(entries))
	}

	service, err := NewRetentionService(store, RetentionOptions{
		Retention: retention,
		Interval:  24 * time.Hour,
		Logger:    discardLogger(),
		Now:       func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("NewRetentionService: %v", err)
	}
	result, err := service.Cleanup(ctx, now)
	if err != nil {
		t.Fatalf("Cleanup: %v", err)
	}
	if result.Deleted != 3 {
		t.Fatalf("deleted = %d, want 3", result.Deleted)
	}
	if !result.RunAt.Equal(now) {
		t.Fatalf("RunAt = %v, want %v", result.RunAt, now)
	}
	if !result.Cutoff.Equal(now.Add(-retention)) {
		t.Fatalf("Cutoff = %v, want %v", result.Cutoff, now.Add(-retention))
	}

	remaining, total, err := store.List(ctx, AuditFilter{})
	if err != nil {
		t.Fatalf("List after cleanup: %v", err)
	}
	if total != 3 || len(remaining) != 3 {
		t.Fatalf("after total = %d len = %d, want 3", total, len(remaining))
	}
	seen := map[string]bool{}
	for _, entry := range remaining {
		seen[entry.RequestID] = true
	}
	for _, want := range []string{"req-boundary", "req-recent-89d", "req-recent-1h"} {
		if !seen[want] {
			t.Fatalf("remaining entries %v missing %s", seen, want)
		}
	}
	for _, gone := range []string{"req-old-91d", "req-old-90d-1s", "req-old-pending"} {
		if seen[gone] {
			t.Fatalf("expired entry %s was not deleted", gone)
		}
	}
	if remaining[0].RequestID != "req-recent-1h" || remaining[1].RequestID != "req-recent-89d" || remaining[2].RequestID != "req-boundary" {
		t.Fatalf("remaining order = %s, %s, %s", remaining[0].RequestID, remaining[1].RequestID, remaining[2].RequestID)
	}

	// Cleanup must not insert audit rows: 6 before - 3 deleted == 3 after.
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM audit_log`).Scan(&count); err != nil {
		t.Fatalf("count audit_log: %v", err)
	}
	if count != 3 {
		t.Fatalf("audit_log count = %d, want 3 (cleanup must not write audit rows)", count)
	}

	// Filtering and pagination continue to work on the retained rows.
	filtered, filteredTotal, err := store.List(ctx, AuditFilter{WorkspaceID: "ws-a", Limit: 1})
	if err != nil {
		t.Fatalf("filtered list: %v", err)
	}
	if filteredTotal != 1 || len(filtered) != 1 {
		t.Fatalf("filtered total = %d len = %d, want 1", filteredTotal, len(filtered))
	}
	paged, pagedTotal, err := store.List(ctx, AuditFilter{Limit: 1, Offset: 1})
	if err != nil {
		t.Fatalf("paged list: %v", err)
	}
	if pagedTotal != 3 || len(paged) != 1 || paged[0].RequestID != "req-recent-89d" {
		t.Fatalf("paged = %+v total = %d", paged, pagedTotal)
	}
}

func TestAuditRetentionStatusPersistsAcrossServiceRecreation(t *testing.T) {
	_, store := openTestDB(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	retention := 90 * 24 * time.Hour

	service, err := NewRetentionService(store, RetentionOptions{
		Retention: retention,
		Interval:  24 * time.Hour,
		Logger:    discardLogger(),
		Now:       func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("NewRetentionService: %v", err)
	}

	initial, err := service.Status(ctx)
	if err != nil {
		t.Fatalf("Status initial: %v", err)
	}
	if !initial.LastRunAt.IsZero() || initial.LastDeleted != 0 || initial.LastError != "" {
		t.Fatalf("initial status = %+v, want empty last run", initial)
	}
	if !initial.NextRunAt.Equal(now.Add(24 * time.Hour)) {
		t.Fatalf("initial NextRunAt = %v, want %v", initial.NextRunAt, now.Add(24*time.Hour))
	}

	if err := store.Insert(ctx, sampleEntry("req-old", now.Add(-91*24*time.Hour))); err != nil {
		t.Fatalf("Insert old: %v", err)
	}
	result, err := service.Cleanup(ctx, now)
	if err != nil {
		t.Fatalf("Cleanup: %v", err)
	}
	if result.Deleted != 1 {
		t.Fatalf("deleted = %d, want 1", result.Deleted)
	}

	status, err := service.Status(ctx)
	if err != nil {
		t.Fatalf("Status after cleanup: %v", err)
	}
	if status.Retention != retention || status.Interval != 24*time.Hour {
		t.Fatalf("config = %v/%v", status.Retention, status.Interval)
	}
	if !status.LastRunAt.Equal(now) {
		t.Fatalf("LastRunAt = %v, want %v", status.LastRunAt, now)
	}
	if !status.LastCutoff.Equal(now.Add(-retention)) {
		t.Fatalf("LastCutoff = %v, want %v", status.LastCutoff, now.Add(-retention))
	}
	if status.LastDeleted != 1 || status.LastError != "" {
		t.Fatalf("LastDeleted = %d LastError = %q", status.LastDeleted, status.LastError)
	}
	if !status.NextRunAt.Equal(now.Add(24 * time.Hour)) {
		t.Fatalf("NextRunAt = %v, want %v", status.NextRunAt, now.Add(24*time.Hour))
	}

	// Recreating the service over the same SQLite database (a restart) keeps
	// the persisted last cleanup result available.
	later := now.Add(2 * time.Hour)
	recreated, err := NewRetentionService(store, RetentionOptions{
		Retention: retention,
		Interval:  12 * time.Hour,
		Logger:    discardLogger(),
		Now:       func() time.Time { return later },
	})
	if err != nil {
		t.Fatalf("NewRetentionService recreated: %v", err)
	}
	persisted, err := recreated.Status(ctx)
	if err != nil {
		t.Fatalf("Status recreated: %v", err)
	}
	if !persisted.LastRunAt.Equal(now) || !persisted.LastCutoff.Equal(now.Add(-retention)) || persisted.LastDeleted != 1 {
		t.Fatalf("persisted status = %+v", persisted)
	}
	if !persisted.NextRunAt.Equal(later.Add(12 * time.Hour)) {
		t.Fatalf("recreated NextRunAt = %v, want %v", persisted.NextRunAt, later.Add(12*time.Hour))
	}

	// A second cleanup with nothing expired records a zero deletion result.
	zeroResult, err := recreated.Cleanup(ctx, later)
	if err != nil {
		t.Fatalf("second Cleanup: %v", err)
	}
	if zeroResult.Deleted != 0 {
		t.Fatalf("second deleted = %d, want 0", zeroResult.Deleted)
	}
	zeroStatus, err := recreated.Status(ctx)
	if err != nil {
		t.Fatalf("Status after second cleanup: %v", err)
	}
	if !zeroStatus.LastRunAt.Equal(later) || zeroStatus.LastDeleted != 0 {
		t.Fatalf("zero status = %+v", zeroStatus)
	}
}

func TestAuditRetentionCustomPeriodAndBoundary(t *testing.T) {
	_, store := openTestDB(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	retention := 10 * 24 * time.Hour

	service, err := NewRetentionService(store, RetentionOptions{
		Retention: retention,
		Interval:  time.Hour,
		Logger:    discardLogger(),
	})
	if err != nil {
		t.Fatalf("NewRetentionService: %v", err)
	}
	if err := store.Insert(ctx, sampleEntry("req-old", now.Add(-11*24*time.Hour))); err != nil {
		t.Fatalf("Insert old: %v", err)
	}
	if err := store.Insert(ctx, sampleEntry("req-edge", now.Add(-retention))); err != nil {
		t.Fatalf("Insert edge: %v", err)
	}
	if err := store.Insert(ctx, sampleEntry("req-new", now.Add(-9*24*time.Hour))); err != nil {
		t.Fatalf("Insert new: %v", err)
	}

	result, err := service.Cleanup(ctx, now)
	if err != nil {
		t.Fatalf("Cleanup: %v", err)
	}
	if result.Deleted != 1 {
		t.Fatalf("deleted = %d, want 1", result.Deleted)
	}
	entries, total, err := store.List(ctx, AuditFilter{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if total != 2 || len(entries) != 2 {
		t.Fatalf("total = %d len = %d, want 2", total, len(entries))
	}
	for _, entry := range entries {
		if entry.RequestID == "req-old" {
			t.Fatal("entry older than custom retention was not deleted")
		}
	}
}

func TestAuditRetentionTriggerBlocksDeletesOutsideCleanup(t *testing.T) {
	db, store := openTestDB(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	retention := 90 * 24 * time.Hour

	old := sampleEntry("req-old", now.Add(-100*24*time.Hour))
	old.Outcome = OutcomeSuccess
	fresh := sampleEntry("req-fresh", now.Add(-time.Hour))
	fresh.Outcome = OutcomeSuccess
	for _, entry := range []AuditEntry{old, fresh} {
		if err := store.Insert(ctx, entry); err != nil {
			t.Fatalf("Insert %s: %v", entry.RequestID, err)
		}
	}

	service, err := NewRetentionService(store, RetentionOptions{Retention: retention, Interval: 24 * time.Hour, Logger: discardLogger()})
	if err != nil {
		t.Fatalf("NewRetentionService: %v", err)
	}
	if _, err := service.Cleanup(ctx, now); err != nil {
		t.Fatalf("Cleanup: %v", err)
	}

	// Even expired rows cannot be deleted outside a cleanup transaction:
	// the trigger cutoff is reset when cleanup commits.
	extraOld := sampleEntry("req-old-extra", now.Add(-120*24*time.Hour))
	extraOld.Outcome = OutcomeSuccess
	if err := store.Insert(ctx, extraOld); err != nil {
		t.Fatalf("Insert extra old: %v", err)
	}
	if _, err := db.Exec(`DELETE FROM audit_log WHERE request_id = 'req-old-extra'`); err == nil {
		t.Fatal("raw delete of an expired row outside cleanup should be rejected")
	}
	if _, err := db.Exec(`DELETE FROM audit_log WHERE request_id = 'req-fresh'`); err == nil {
		t.Fatal("raw delete of a recent row should be rejected")
	}
	if _, err := db.Exec(`UPDATE audit_log SET outcome = 'failed' WHERE request_id = 'req-fresh'`); err == nil {
		t.Fatal("updating a terminal audit row should be rejected")
	}
}

func TestAuditRetentionMigrationReplacesLegacyTrigger(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	db, err := database.Open(path)
	if err != nil {
		t.Fatalf("database.Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(db); err != nil {
		t.Fatalf("initial Migrate: %v", err)
	}
	// Simulate an existing database from M3-M5 that still has the old
	// unconditional no-delete trigger.
	if _, err := db.Exec(`
		DROP TRIGGER trg_audit_log_no_delete;
		CREATE TRIGGER trg_audit_log_no_delete
		BEFORE DELETE ON audit_log
		BEGIN
		    SELECT RAISE(ABORT, 'audit_log is append-only');
		END;
	`); err != nil {
		t.Fatalf("install legacy trigger: %v", err)
	}
	if err := database.Migrate(db); err != nil {
		t.Fatalf("re-Migrate: %v", err)
	}

	store, err := NewSQLiteStore(db)
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	if err := store.Insert(ctx, sampleEntry("req-old", now.Add(-100*24*time.Hour))); err != nil {
		t.Fatalf("Insert old: %v", err)
	}
	if err := store.Insert(ctx, sampleEntry("req-new", now.Add(-time.Hour))); err != nil {
		t.Fatalf("Insert new: %v", err)
	}

	service, err := NewRetentionService(store, RetentionOptions{Retention: 90 * 24 * time.Hour, Interval: 24 * time.Hour, Logger: discardLogger()})
	if err != nil {
		t.Fatalf("NewRetentionService: %v", err)
	}
	result, err := service.Cleanup(ctx, now)
	if err != nil {
		t.Fatalf("Cleanup after migration: %v", err)
	}
	if result.Deleted != 1 {
		t.Fatalf("deleted = %d, want 1", result.Deleted)
	}
	_, total, err := store.List(ctx, AuditFilter{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if total != 1 {
		t.Fatalf("total = %d, want 1", total)
	}
}

func TestAuditRetentionRunSchedulesCleanup(t *testing.T) {
	_, store := openTestDB(t)
	now := time.Now().UTC()
	if err := store.Insert(context.Background(), sampleEntry("req-old", now.Add(-100*24*time.Hour))); err != nil {
		t.Fatalf("Insert old: %v", err)
	}
	service, err := NewRetentionService(store, RetentionOptions{
		Retention: 90 * 24 * time.Hour,
		Interval:  20 * time.Millisecond,
		Logger:    discardLogger(),
	})
	if err != nil {
		t.Fatalf("NewRetentionService: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		service.Run(ctx)
	}()
	defer func() {
		cancel()
		<-done
	}()

	deadline := time.Now().Add(2 * time.Second)
	for {
		_, total, err := store.List(context.Background(), AuditFilter{})
		if err != nil {
			t.Fatalf("List: %v", err)
		}
		if total == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("scheduled cleanup did not remove expired row; total = %d", total)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
