package management

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"
)

const (
	defaultAuditRetention        = 90 * 24 * time.Hour
	defaultAuditCleanupInterval  = 24 * time.Hour
	retentionCleanupWriteTimeout = 5 * time.Second
)

// RetentionOptions tunes the audit log retention cleanup job.
type RetentionOptions struct {
	Retention time.Duration
	Interval  time.Duration
	Logger    *log.Logger
	Now       func() time.Time
}

// AuditCleanupResult describes one completed retention cleanup run.
type AuditCleanupResult struct {
	RunAt      time.Time
	Cutoff     time.Time
	Deleted    int64
	DurationMs int64
	Retention  time.Duration
}

// AuditRetentionStatus is the persisted outcome of the latest cleanup plus
// the active retention configuration.
type AuditRetentionStatus struct {
	Retention      time.Duration
	Interval       time.Duration
	LastRunAt      time.Time
	LastCutoff     time.Time
	LastDeleted    int64
	LastDurationMs int64
	LastError      string
	NextRunAt      time.Time
}

// AuditRetentionProvider exposes the latest retention cleanup result.
type AuditRetentionProvider interface {
	Status(ctx context.Context) (AuditRetentionStatus, error)
}

// RetentionService deletes audit_log rows older than the configured
// retention period. Cleanup never writes to audit_log itself (so retention
// never extends its own data), but records its latest result in
// audit_retention_state for the startup log and the management API.
type RetentionService struct {
	db        *sql.DB
	retention time.Duration
	interval  time.Duration
	logger    *log.Logger
	now       func() time.Time

	mu        sync.Mutex
	nextRunAt time.Time
}

// NewRetentionService creates a RetentionService backed by the audit store's
// SQLite database.
func NewRetentionService(store *SQLiteStore, opts RetentionOptions) (*RetentionService, error) {
	if store == nil || store.db == nil {
		return nil, errors.New("management: nil audit store")
	}
	if opts.Retention <= 0 {
		opts.Retention = defaultAuditRetention
	}
	if opts.Interval <= 0 {
		opts.Interval = defaultAuditCleanupInterval
	}
	if opts.Now == nil {
		opts.Now = func() time.Time { return time.Now().UTC() }
	}
	service := &RetentionService{
		db:        store.db,
		retention: opts.Retention,
		interval:  opts.Interval,
		logger:    opts.Logger,
		now:       opts.Now,
	}
	service.nextRunAt = opts.Now().UTC().Add(opts.Interval)
	return service, nil
}

// Cleanup deletes audit_log rows with started_at strictly older than
// now-retention and persists the result. The temporary cutoff is scoped to
// the cleanup transaction so raw deletes stay blocked outside cleanup.
func (s *RetentionService) Cleanup(ctx context.Context, now time.Time) (AuditCleanupResult, error) {
	if now.IsZero() {
		now = s.now()
	}
	now = now.UTC()
	cutoff := now.Add(-s.retention)
	started := time.Now()

	deleted, err := s.runCleanupTx(ctx, now, cutoff, started)
	durationMs := time.Since(started).Milliseconds()
	s.setNextRun(now)
	if err != nil {
		s.recordFailure(ctx, now, cutoff, durationMs, err)
		if s.logger != nil {
			s.logger.Printf("management: audit retention cleanup failed: %v", err)
		}
		return AuditCleanupResult{
			RunAt:      now,
			Cutoff:     cutoff,
			DurationMs: durationMs,
			Retention:  s.retention,
		}, err
	}

	result := AuditCleanupResult{
		RunAt:      now,
		Cutoff:     cutoff,
		Deleted:    deleted,
		DurationMs: durationMs,
		Retention:  s.retention,
	}
	if s.logger != nil {
		s.logger.Printf(
			"management: audit retention cleanup completed: deleted=%d cutoff=%s retention=%s",
			deleted,
			formatAuditTime(cutoff),
			s.retention,
		)
	}
	return result, nil
}

func (s *RetentionService) runCleanupTx(
	ctx context.Context,
	now time.Time,
	cutoff time.Time,
	started time.Time,
) (int64, error) {
	runAtStr := formatAuditTime(now)
	cutoffStr := formatAuditTime(cutoff)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin audit retention tx: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO audit_retention_state (id, cutoff, updated_at)
		 VALUES (1, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET
		     cutoff = excluded.cutoff,
		     updated_at = excluded.updated_at`,
		cutoffStr,
		runAtStr,
	); err != nil {
		return 0, fmt.Errorf("stage audit retention cutoff: %w", err)
	}

	deletedResult, err := tx.ExecContext(ctx, `DELETE FROM audit_log WHERE started_at < ?`, cutoffStr)
	if err != nil {
		return 0, fmt.Errorf("delete expired audit rows: %w", err)
	}
	deleted, err := deletedResult.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("count deleted audit rows: %w", err)
	}
	durationMs := time.Since(started).Milliseconds()

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO audit_retention_state (
		     id, cutoff, last_run_at, last_cutoff, last_deleted, last_duration_ms,
		     last_error, retention_seconds, updated_at
		 ) VALUES (1, '', ?, ?, ?, ?, '', ?, ?)
		 ON CONFLICT(id) DO UPDATE SET
		     cutoff = '',
		     last_run_at = excluded.last_run_at,
		     last_cutoff = excluded.last_cutoff,
		     last_deleted = excluded.last_deleted,
		     last_duration_ms = excluded.last_duration_ms,
		     last_error = '',
		     retention_seconds = excluded.retention_seconds,
		     updated_at = excluded.updated_at`,
		runAtStr,
		cutoffStr,
		deleted,
		durationMs,
		int64(s.retention/time.Second),
		runAtStr,
	); err != nil {
		return 0, fmt.Errorf("record audit retention result: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit audit retention cleanup: %w", err)
	}
	return deleted, nil
}

func (s *RetentionService) recordFailure(ctx context.Context, now, cutoff time.Time, durationMs int64, cause error) {
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), retentionCleanupWriteTimeout)
	defer cancel()
	runAtStr := formatAuditTime(now)
	cutoffStr := formatAuditTime(cutoff)
	_, err := s.db.ExecContext(
		writeCtx,
		`INSERT INTO audit_retention_state (
		     id, cutoff, last_run_at, last_cutoff, last_deleted, last_duration_ms,
		     last_error, retention_seconds, updated_at
		 ) VALUES (1, '', ?, ?, 0, ?, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET
		     cutoff = '',
		     last_run_at = excluded.last_run_at,
		     last_cutoff = excluded.last_cutoff,
		     last_deleted = excluded.last_deleted,
		     last_duration_ms = excluded.last_duration_ms,
		     last_error = excluded.last_error,
		     retention_seconds = excluded.retention_seconds,
		     updated_at = excluded.updated_at`,
		runAtStr,
		cutoffStr,
		durationMs,
		truncateRunes(cause.Error(), maxAuditSummaryRunes),
		int64(s.retention/time.Second),
		runAtStr,
	)
	if err != nil && s.logger != nil {
		s.logger.Printf("management: record audit retention failure: %v", err)
	}
}

// Status returns the persisted latest cleanup result and retention settings.
func (s *RetentionService) Status(ctx context.Context) (AuditRetentionStatus, error) {
	s.mu.Lock()
	nextRunAt := s.nextRunAt
	s.mu.Unlock()

	status := AuditRetentionStatus{
		Retention: s.retention,
		Interval:  s.interval,
		NextRunAt: nextRunAt,
	}
	var lastRunAt, lastCutoff, lastError string
	var deleted, durationMs, retentionSeconds int64
	err := s.db.QueryRowContext(
		ctx,
		`SELECT last_run_at, last_cutoff, last_deleted, last_duration_ms, last_error, retention_seconds
		 FROM audit_retention_state WHERE id = 1`,
	).Scan(&lastRunAt, &lastCutoff, &deleted, &durationMs, &lastError, &retentionSeconds)
	if errors.Is(err, sql.ErrNoRows) {
		return status, nil
	}
	if err != nil {
		return AuditRetentionStatus{}, fmt.Errorf("management: read audit retention state: %w", err)
	}
	status.LastRunAt = parseAuditTime(lastRunAt)
	status.LastCutoff = parseAuditTime(lastCutoff)
	status.LastDeleted = deleted
	status.LastDurationMs = durationMs
	status.LastError = lastError
	return status, nil
}

// Run executes Cleanup once per interval until ctx is canceled. Callers
// typically run Cleanup once synchronously at startup so the result is logged
// before serving traffic, then start Run for scheduled daily runs.
func (s *RetentionService) Run(ctx context.Context) {
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cleanupCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
			_, _ = s.Cleanup(cleanupCtx, s.now())
			cancel()
		}
	}
}

func (s *RetentionService) setNextRun(runAt time.Time) {
	s.mu.Lock()
	s.nextRunAt = runAt.UTC().Add(s.interval)
	s.mu.Unlock()
}
