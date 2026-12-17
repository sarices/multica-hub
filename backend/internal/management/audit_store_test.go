package management

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/sarices/multica-hub/backend/internal/database"
)

func openTestDB(t *testing.T) (*sql.DB, *SQLiteStore) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "hub.db")
	db, err := database.Open(path)
	if err != nil {
		t.Fatalf("database.Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(db); err != nil {
		t.Fatalf("database.Migrate: %v", err)
	}
	store, err := NewSQLiteStore(db)
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	return db, store
}

func sampleEntry(requestID string, startedAt time.Time) AuditEntry {
	return AuditEntry{
		RequestID:    requestID,
		Action:       ActionDeleteWorkspace,
		Outcome:      OutcomePending,
		Operator:     OperatorHub,
		ClientIP:     "192.0.2.10",
		UserAgent:    "test-agent",
		InstanceID:   "inst-1",
		InstanceName: "Demo",
		WorkspaceID:  "ws-1",
		TargetType:   "workspace",
		TargetID:     "ws-1",
		StartedAt:    startedAt,
	}
}

func TestMigrateCreatesAuditLogOnLegacyDB(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	db, err := database.Open(path)
	if err != nil {
		t.Fatalf("database.Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	// Simulate an M1/M2 database created before audit_log existed.
	if _, err := db.Exec(`
		CREATE TABLE instances (id TEXT PRIMARY KEY, name TEXT NOT NULL UNIQUE);
		CREATE TABLE anomaly_events (id TEXT PRIMARY KEY);
	`); err != nil {
		t.Fatalf("seed legacy schema: %v", err)
	}
	if err := database.Migrate(db); err != nil {
		t.Fatalf("Migrate on legacy db: %v", err)
	}
	// Migrate is idempotent.
	if err := database.Migrate(db); err != nil {
		t.Fatalf("second Migrate: %v", err)
	}
	store, err := NewSQLiteStore(db)
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	if err := store.Insert(context.Background(), sampleEntry("req-1", now)); err != nil {
		t.Fatalf("insert into migrated audit_log: %v", err)
	}
	entries, total, err := store.List(context.Background(), AuditFilter{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if total != 1 || len(entries) != 1 || entries[0].RequestID != "req-1" {
		t.Fatalf("entries = %+v total=%d", entries, total)
	}
}

func TestAuditStoreLifecycleImmutabilityAndRecovery(t *testing.T) {
	db, store := openTestDB(t)
	ctx := context.Background()
	start := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)

	// Pending -> success.
	if err := store.Insert(ctx, sampleEntry("req-success", start)); err != nil {
		t.Fatalf("Insert: %v", err)
	}
	finish := start.Add(2 * time.Second)
	if err := store.Finalize(ctx, "req-success", AuditFinalize{
		Outcome:        OutcomeSuccess,
		HubStatusCode:  204,
		UpstreamStatus: 204,
		FinishedAt:     finish,
	}); err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	// Terminal entries cannot be finalized again.
	if err := store.Finalize(ctx, "req-success", AuditFinalize{Outcome: OutcomeFailed}); !errors.Is(err, ErrNotPending) {
		t.Fatalf("second Finalize error = %v, want ErrNotPending", err)
	}
	// SQL-level immutability: terminal rows cannot be updated or deleted.
	if _, err := db.Exec(`UPDATE audit_log SET outcome = 'failed' WHERE request_id = 'req-success'`); err == nil {
		t.Fatal("updating a terminal audit row should be rejected")
	}
	if _, err := db.Exec(`DELETE FROM audit_log WHERE request_id = 'req-success'`); err == nil {
		t.Fatal("deleting an audit row should be rejected")
	}
	// Pending -> pending is not allowed either.
	if err := store.Insert(ctx, sampleEntry("req-pending", start.Add(time.Second))); err != nil {
		t.Fatalf("Insert pending: %v", err)
	}
	if _, err := db.Exec(`UPDATE audit_log SET error_summary = 'x' WHERE request_id = 'req-pending'`); err == nil {
		t.Fatal("pending -> pending update should be rejected")
	}

	// Crash recovery marks leftover pending rows unknown and never touches
	// terminal rows.
	recoverAt := start.Add(10 * time.Second)
	recovered, err := store.MarkPendingUnknown(ctx, recoverAt)
	if err != nil {
		t.Fatalf("MarkPendingUnknown: %v", err)
	}
	if recovered != 1 {
		t.Fatalf("recovered = %d, want 1", recovered)
	}
	entries, total, err := store.List(ctx, AuditFilter{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if total != 2 {
		t.Fatalf("total = %d, want 2", total)
	}
	byRequest := map[string]AuditEntry{}
	for _, entry := range entries {
		byRequest[entry.RequestID] = entry
	}
	if got := byRequest["req-success"].Outcome; got != OutcomeSuccess {
		t.Fatalf("terminal outcome changed to %q", got)
	}
	pending := byRequest["req-pending"]
	if pending.Outcome != OutcomeUnknown || pending.ErrorCode != "process_restarted" || pending.FinishedAt.IsZero() {
		t.Fatalf("recovered entry = %+v", pending)
	}
}

func TestAuditListFilteringPaginationAndOrder(t *testing.T) {
	_, store := openTestDB(t)
	ctx := context.Background()
	base := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)

	makeEntry := func(requestID, action, instanceID, workspaceID string, outcome AuditOutcome, offset time.Duration) AuditEntry {
		entry := AuditEntry{
			RequestID:    requestID,
			Action:       action,
			Outcome:      outcome,
			Operator:     OperatorHub,
			InstanceID:   instanceID,
			InstanceName: "Instance " + instanceID,
			WorkspaceID:  workspaceID,
			StartedAt:    base.Add(offset),
			FinishedAt:   base.Add(offset + time.Second),
		}
		return entry
	}
	entries := []AuditEntry{
		makeEntry("req-1", ActionDeleteWorkspace, "inst-a", "ws-1", OutcomeSuccess, 0),
		makeEntry("req-2", ActionRemoveMember, "inst-a", "ws-1", OutcomeFailed, time.Minute),
		makeEntry("req-3", ActionChangeRole, "inst-b", "ws-2", OutcomeSuccess, 2*time.Minute),
		makeEntry("req-4", ActionTriggerAutopilot, "inst-a", "ws-2", OutcomeUnknown, 3*time.Minute),
		makeEntry("req-5", ActionChangeRole, "inst-a", "ws-1", OutcomeSuccess, 4*time.Minute),
	}
	for _, entry := range entries {
		if err := store.Insert(ctx, entry); err != nil {
			t.Fatalf("Insert %s: %v", entry.RequestID, err)
		}
	}

	got, total, err := store.List(ctx, AuditFilter{})
	if err != nil {
		t.Fatalf("List all: %v", err)
	}
	if total != 5 || len(got) != 5 {
		t.Fatalf("total=%d len=%d, want 5", total, len(got))
	}
	wantOrder := []string{"req-5", "req-4", "req-3", "req-2", "req-1"}
	for i, want := range wantOrder {
		if got[i].RequestID != want {
			t.Fatalf("order[%d] = %s, want %s", i, got[i].RequestID, want)
		}
	}

	got, total, err = store.List(ctx, AuditFilter{InstanceID: "inst-a", Outcome: "success"})
	if err != nil {
		t.Fatalf("List filtered: %v", err)
	}
	if total != 2 || len(got) != 2 || got[0].RequestID != "req-5" || got[1].RequestID != "req-1" {
		t.Fatalf("filtered = %+v total=%d", got, total)
	}

	got, total, err = store.List(ctx, AuditFilter{Action: ActionChangeRole, Limit: 1, Offset: 1})
	if err != nil {
		t.Fatalf("List paged: %v", err)
	}
	if total != 2 || len(got) != 1 || got[0].RequestID != "req-3" {
		t.Fatalf("paged = %+v total=%d", got, total)
	}

	got, total, err = store.List(ctx, AuditFilter{WorkspaceID: "ws-2"})
	if err != nil {
		t.Fatalf("List workspace: %v", err)
	}
	if total != 2 || len(got) != 2 {
		t.Fatalf("workspace filter = %+v total=%d", got, total)
	}

	got, total, err = store.List(ctx, AuditFilter{RequestID: "req-3"})
	if err != nil {
		t.Fatalf("List request id: %v", err)
	}
	if total != 1 || len(got) != 1 || got[0].RequestID != "req-3" {
		t.Fatalf("request id filter = %+v total=%d", got, total)
	}

	got, total, err = store.List(ctx, AuditFilter{Outcome: "failed"})
	if err != nil {
		t.Fatalf("List failed: %v", err)
	}
	if total != 1 || len(got) != 1 || got[0].RequestID != "req-2" {
		t.Fatalf("failed filter = %+v total=%d", got, total)
	}

	got, total, err = store.List(ctx, AuditFilter{Offset: 100})
	if err != nil {
		t.Fatalf("List offset beyond: %v", err)
	}
	if total != 5 || len(got) != 0 || got == nil {
		t.Fatalf("offset beyond = %#v total=%d, want empty non-nil slice", got, total)
	}
}
