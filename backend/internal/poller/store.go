package poller

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"
)

// AnomalyStore persists anomaly log entries and enforces the dedupe window.
type AnomalyStore interface {
	// Record stores anomaly unless an entry with the same fingerprint was
	// recorded within window before anomaly.RecordedAt. The returned anomaly
	// is the stored entry: the new one when created is true, otherwise the
	// entry that already covers the window.
	Record(ctx context.Context, anomaly Anomaly, window time.Duration) (Anomaly, bool, error)
	// ListRecorded returns recorded anomalies in reverse chronological order.
	// A zero since means no lower bound.
	ListRecorded(ctx context.Context, since time.Time) ([]Anomaly, error)
}

// MemoryStore is an in-memory AnomalyStore, useful for tests and as a fallback
// when no database is configured.
type MemoryStore struct {
	mu      sync.Mutex
	last    map[string]Anomaly
	records []Anomaly
}

// NewMemoryStore creates an empty in-memory anomaly store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{last: make(map[string]Anomaly)}
}

// Record implements AnomalyStore.
func (s *MemoryStore) Record(ctx context.Context, anomaly Anomaly, window time.Duration) (Anomaly, bool, error) {
	if err := ctx.Err(); err != nil {
		return Anomaly{}, false, err
	}
	if anomaly.RecordedAt.IsZero() {
		anomaly.RecordedAt = time.Now().UTC()
	}
	if anomaly.Fingerprint == "" {
		anomaly.Fingerprint = Fingerprint(anomaly.InstanceID, anomaly.Type, anomaly.SubjectType, anomaly.SubjectID)
	}
	anomaly.RecordedAt = anomaly.RecordedAt.UTC()

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.last == nil {
		s.last = make(map[string]Anomaly)
	}
	if prev, ok := s.last[anomaly.Fingerprint]; ok && window > 0 && anomaly.RecordedAt.Sub(prev.RecordedAt) < window {
		return prev.Clone(), false, nil
	}
	if anomaly.ID == "" {
		anomaly.ID = newUUID()
	}
	stored := anomaly.Clone()
	s.last[stored.Fingerprint] = stored
	s.records = append(s.records, stored.Clone())
	return stored, true, nil
}

// ListRecorded implements AnomalyStore.
func (s *MemoryStore) ListRecorded(ctx context.Context, since time.Time) ([]Anomaly, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Anomaly, 0, len(s.records))
	for i := len(s.records) - 1; i >= 0; i-- {
		rec := s.records[i]
		if !since.IsZero() && rec.RecordedAt.Before(since) {
			continue
		}
		out = append(out, rec.Clone())
	}
	return out, nil
}

const dbTimeLayout = "2006-01-02T15:04:05.000000000Z07:00"

const anomalySchema = `
CREATE TABLE IF NOT EXISTS anomaly_events (
    id             TEXT PRIMARY KEY,
    fingerprint    TEXT NOT NULL,
    instance_id    TEXT NOT NULL,
    instance_name  TEXT NOT NULL,
    type           TEXT NOT NULL,
    severity       TEXT NOT NULL,
    subject_type   TEXT NOT NULL,
    subject_id     TEXT NOT NULL,
    workspace_id   TEXT NOT NULL DEFAULT '',
    title          TEXT NOT NULL,
    detail         TEXT NOT NULL DEFAULT '',
    metadata_json  TEXT NOT NULL DEFAULT '{}',
    detected_at    TEXT NOT NULL,
    recorded_at    TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_anomaly_events_fingerprint_recorded
    ON anomaly_events (fingerprint, recorded_at DESC);
CREATE INDEX IF NOT EXISTS idx_anomaly_events_recorded_at
    ON anomaly_events (recorded_at DESC);
`

// SQLiteStore persists anomaly log entries in the Hub's SQLite database.
// It creates its own table on construction, so it can be used independently of
// the instance registry schema.
type SQLiteStore struct {
	db *sql.DB
	mu sync.Mutex
}

// NewSQLiteStore creates a SQLite-backed anomaly store and ensures its schema
// exists.
func NewSQLiteStore(db *sql.DB) (*SQLiteStore, error) {
	if db == nil {
		return nil, errors.New("poller: nil database handle")
	}
	if _, err := db.Exec(anomalySchema); err != nil {
		return nil, fmt.Errorf("poller: ensure anomaly schema: %w", err)
	}
	return &SQLiteStore{db: db}, nil
}

// Record implements AnomalyStore.
func (s *SQLiteStore) Record(ctx context.Context, anomaly Anomaly, window time.Duration) (Anomaly, bool, error) {
	if err := ctx.Err(); err != nil {
		return Anomaly{}, false, err
	}
	if anomaly.RecordedAt.IsZero() {
		anomaly.RecordedAt = time.Now().UTC()
	}
	if anomaly.Fingerprint == "" {
		anomaly.Fingerprint = Fingerprint(anomaly.InstanceID, anomaly.Type, anomaly.SubjectType, anomaly.SubjectID)
	}
	anomaly.RecordedAt = anomaly.RecordedAt.UTC()

	s.mu.Lock()
	defer s.mu.Unlock()
	if window > 0 {
		cutoff := anomaly.RecordedAt.Add(-window).Format(dbTimeLayout)
		var priorID string
		err := s.db.QueryRowContext(ctx,
			`SELECT id FROM anomaly_events WHERE fingerprint = ? AND recorded_at > ? ORDER BY recorded_at DESC LIMIT 1`,
			anomaly.Fingerprint, cutoff,
		).Scan(&priorID)
		switch {
		case err == nil:
			prev, getErr := s.getByID(ctx, priorID)
			if getErr != nil {
				return Anomaly{}, false, getErr
			}
			return prev, false, nil
		case !errors.Is(err, sql.ErrNoRows):
			return Anomaly{}, false, fmt.Errorf("poller: query anomaly dedupe window: %w", err)
		}
	}
	if anomaly.ID == "" {
		anomaly.ID = newUUID()
	}
	metaJSON := []byte("{}")
	if len(anomaly.Metadata) > 0 {
		encoded, err := json.Marshal(anomaly.Metadata)
		if err != nil {
			return Anomaly{}, false, fmt.Errorf("poller: encode anomaly metadata: %w", err)
		}
		metaJSON = encoded
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO anomaly_events (
			id, fingerprint, instance_id, instance_name, type, severity,
			subject_type, subject_id, workspace_id, title, detail,
			metadata_json, detected_at, recorded_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		anomaly.ID,
		anomaly.Fingerprint,
		anomaly.InstanceID,
		anomaly.InstanceName,
		string(anomaly.Type),
		string(anomaly.Severity),
		string(anomaly.SubjectType),
		anomaly.SubjectID,
		anomaly.WorkspaceID,
		anomaly.Title,
		anomaly.Detail,
		string(metaJSON),
		anomaly.DetectedAt.UTC().Format(dbTimeLayout),
		anomaly.RecordedAt.UTC().Format(dbTimeLayout),
	)
	if err != nil {
		return Anomaly{}, false, fmt.Errorf("poller: insert anomaly: %w", err)
	}
	return anomaly.Clone(), true, nil
}

// ListRecorded implements AnomalyStore.
func (s *SQLiteStore) ListRecorded(ctx context.Context, since time.Time) ([]Anomaly, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	query := `SELECT id, fingerprint, instance_id, instance_name, type, severity,
		subject_type, subject_id, workspace_id, title, detail, metadata_json,
		detected_at, recorded_at FROM anomaly_events`
	args := make([]any, 0, 1)
	if !since.IsZero() {
		query += ` WHERE recorded_at >= ?`
		args = append(args, since.UTC().Format(dbTimeLayout))
	}
	query += ` ORDER BY recorded_at DESC, id DESC LIMIT 1000`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("poller: list anomalies: %w", err)
	}
	defer rows.Close()
	out := make([]Anomaly, 0)
	for rows.Next() {
		anomaly, err := scanAnomaly(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, anomaly)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("poller: iterate anomalies: %w", err)
	}
	return out, nil
}

func (s *SQLiteStore) getByID(ctx context.Context, id string) (Anomaly, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, fingerprint, instance_id, instance_name, type, severity,
		subject_type, subject_id, workspace_id, title, detail, metadata_json,
		detected_at, recorded_at FROM anomaly_events WHERE id = ?`, id)
	anomaly, err := scanAnomaly(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Anomaly{}, fmt.Errorf("poller: anomaly %s not found", id)
		}
		return Anomaly{}, err
	}
	return anomaly, nil
}

func scanAnomaly(scanner interface{ Scan(dest ...any) error }) (Anomaly, error) {
	var anomaly Anomaly
	var typ, severity, subjectType, metaJSON, detectedAt, recordedAt string
	if err := scanner.Scan(
		&anomaly.ID,
		&anomaly.Fingerprint,
		&anomaly.InstanceID,
		&anomaly.InstanceName,
		&typ,
		&severity,
		&subjectType,
		&anomaly.SubjectID,
		&anomaly.WorkspaceID,
		&anomaly.Title,
		&anomaly.Detail,
		&metaJSON,
		&detectedAt,
		&recordedAt,
	); err != nil {
		return Anomaly{}, err
	}
	anomaly.Type = AnomalyType(typ)
	anomaly.Severity = Severity(severity)
	anomaly.SubjectType = SubjectType(subjectType)
	if metaJSON != "" && metaJSON != "{}" && metaJSON != "null" {
		if err := json.Unmarshal([]byte(metaJSON), &anomaly.Metadata); err != nil {
			return Anomaly{}, fmt.Errorf("poller: decode anomaly metadata: %w", err)
		}
	}
	var err error
	if anomaly.DetectedAt, err = time.Parse(time.RFC3339Nano, detectedAt); err != nil {
		return Anomaly{}, fmt.Errorf("poller: parse anomaly detected_at: %w", err)
	}
	if anomaly.RecordedAt, err = time.Parse(time.RFC3339Nano, recordedAt); err != nil {
		return Anomaly{}, fmt.Errorf("poller: parse anomaly recorded_at: %w", err)
	}
	return anomaly, nil
}

func newUUID() string {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return fmt.Sprintf("fallback-%d", time.Now().UnixNano())
	}
	raw[6] = (raw[6] & 0x0f) | 0x40
	raw[8] = (raw[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", raw[0:4], raw[4:6], raw[6:8], raw[8:10], raw[10:16])
}
