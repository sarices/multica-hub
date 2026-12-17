package management

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/sarices/multica-hub/backend/internal/id"
)

const auditTimeLayout = "2006-01-02T15:04:05.000000000Z07:00"

// ErrNotPending is returned when finalizing an audit entry that is no longer
// pending (or does not exist).
var ErrNotPending = errors.New("audit entry is not pending")

// AuditStore persists management audit entries. The table is append-only:
// entries can be inserted, a pending entry can transition once to a terminal
// outcome, and entries can be queried; there is no update or delete API.
type AuditStore interface {
	Insert(ctx context.Context, entry AuditEntry) error
	Finalize(ctx context.Context, requestID string, update AuditFinalize) error
	List(ctx context.Context, filter AuditFilter) ([]AuditEntry, int, error)
	MarkPendingUnknown(ctx context.Context, now time.Time) (int64, error)
}

// SQLiteStore stores audit entries in the Hub's SQLite database. The schema
// (table, indexes and immutability triggers) is created by database.Migrate.
type SQLiteStore struct {
	db *sql.DB
}

// NewSQLiteStore creates an audit store backed by db.
func NewSQLiteStore(db *sql.DB) (*SQLiteStore, error) {
	if db == nil {
		return nil, errors.New("management: nil database handle")
	}
	return &SQLiteStore{db: db}, nil
}

// Insert appends an audit entry. A missing ID is generated.
func (s *SQLiteStore) Insert(ctx context.Context, entry AuditEntry) error {
	if entry.ID == "" {
		generated, err := id.NewUUID()
		if err != nil {
			return fmt.Errorf("management: generate audit id: %w", err)
		}
		entry.ID = generated
	}
	if entry.StartedAt.IsZero() {
		entry.StartedAt = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO audit_log (
			id, request_id, action, outcome, operator, client_ip, user_agent,
			instance_id, instance_name, workspace_id, target_type, target_id,
			target_name, role, idempotency_key, hub_status_code, upstream_status,
			upstream_code, error_code, error_summary, started_at, finished_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		entry.ID,
		entry.RequestID,
		entry.Action,
		string(entry.Outcome),
		entry.Operator,
		entry.ClientIP,
		entry.UserAgent,
		entry.InstanceID,
		entry.InstanceName,
		entry.WorkspaceID,
		entry.TargetType,
		entry.TargetID,
		entry.TargetName,
		entry.Role,
		entry.IdempotencyKey,
		entry.HubStatusCode,
		entry.UpstreamStatus,
		entry.UpstreamCode,
		entry.ErrorCode,
		entry.ErrorSummary,
		formatAuditTime(entry.StartedAt),
		formatAuditTime(entry.FinishedAt),
	)
	if err != nil {
		return fmt.Errorf("management: insert audit entry: %w", err)
	}
	return nil
}

// Finalize moves a pending entry to its terminal outcome. Terminal entries
// are immutable, so finalizing twice returns ErrNotPending.
func (s *SQLiteStore) Finalize(ctx context.Context, requestID string, update AuditFinalize) error {
	finished := update.FinishedAt
	if finished.IsZero() {
		finished = time.Now().UTC()
	}
	result, err := s.db.ExecContext(ctx, `
		UPDATE audit_log
		SET outcome = ?, hub_status_code = ?, upstream_status = ?,
		    upstream_code = ?, error_code = ?, error_summary = ?, finished_at = ?
		WHERE request_id = ? AND outcome = 'pending'`,
		string(update.Outcome),
		update.HubStatusCode,
		update.UpstreamStatus,
		update.UpstreamCode,
		update.ErrorCode,
		update.ErrorSummary,
		formatAuditTime(finished),
		requestID,
	)
	if err != nil {
		return fmt.Errorf("management: finalize audit entry: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("management: finalize audit entry rows: %w", err)
	}
	if affected == 0 {
		return ErrNotPending
	}
	return nil
}

// MarkPendingUnknown marks every entry left pending by a previous process as
// unknown. It is called once at startup so crashes never leave silent pending
// rows.
func (s *SQLiteStore) MarkPendingUnknown(ctx context.Context, now time.Time) (int64, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	result, err := s.db.ExecContext(ctx, `
		UPDATE audit_log
		SET outcome = 'unknown', finished_at = ?, error_code = 'process_restarted',
		    error_summary = 'Hub restarted before the operation finished; outcome unknown'
		WHERE outcome = 'pending'`, formatAuditTime(now))
	if err != nil {
		return 0, fmt.Errorf("management: recover pending audit entries: %w", err)
	}
	return result.RowsAffected()
}

// List returns audit entries newest first plus the total matching count.
func (s *SQLiteStore) List(ctx context.Context, filter AuditFilter) ([]AuditEntry, int, error) {
	where := make([]string, 0, 5)
	args := make([]any, 0, 5)
	add := func(column, value string) {
		value = strings.TrimSpace(value)
		if value == "" {
			return
		}
		where = append(where, column+" = ?")
		args = append(args, value)
	}
	add("action", filter.Action)
	add("instance_id", filter.InstanceID)
	add("workspace_id", filter.WorkspaceID)
	add("outcome", filter.Outcome)
	add("request_id", filter.RequestID)

	clause := ""
	if len(where) > 0 {
		clause = " WHERE " + strings.Join(where, " AND ")
	}

	var total int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM audit_log"+clause, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("management: count audit entries: %w", err)
	}

	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}
	queryArgs := append(append([]any(nil), args...), limit, offset)
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, request_id, action, outcome, operator, client_ip, user_agent,
		       instance_id, instance_name, workspace_id, target_type, target_id,
		       target_name, role, idempotency_key, hub_status_code, upstream_status,
		       upstream_code, error_code, error_summary, started_at, finished_at
		FROM audit_log`+clause+`
		ORDER BY started_at DESC, id DESC
		LIMIT ? OFFSET ?`, queryArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("management: list audit entries: %w", err)
	}
	defer rows.Close()

	entries := make([]AuditEntry, 0)
	for rows.Next() {
		var entry AuditEntry
		var outcome, startedAt, finishedAt string
		if err := rows.Scan(
			&entry.ID,
			&entry.RequestID,
			&entry.Action,
			&outcome,
			&entry.Operator,
			&entry.ClientIP,
			&entry.UserAgent,
			&entry.InstanceID,
			&entry.InstanceName,
			&entry.WorkspaceID,
			&entry.TargetType,
			&entry.TargetID,
			&entry.TargetName,
			&entry.Role,
			&entry.IdempotencyKey,
			&entry.HubStatusCode,
			&entry.UpstreamStatus,
			&entry.UpstreamCode,
			&entry.ErrorCode,
			&entry.ErrorSummary,
			&startedAt,
			&finishedAt,
		); err != nil {
			return nil, 0, fmt.Errorf("management: scan audit entry: %w", err)
		}
		entry.Outcome = AuditOutcome(outcome)
		entry.StartedAt = parseAuditTime(startedAt)
		entry.FinishedAt = parseAuditTime(finishedAt)
		entries = append(entries, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("management: iterate audit entries: %w", err)
	}
	return entries, total, nil
}

func formatAuditTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(auditTimeLayout)
}

func parseAuditTime(raw string) time.Time {
	if raw == "" {
		return time.Time{}
	}
	parsed, err := time.Parse(auditTimeLayout, raw)
	if err != nil {
		return time.Time{}
	}
	return parsed.UTC()
}
