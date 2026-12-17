package alert

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/sarices/multica-hub/backend/internal/id"
	"github.com/sarices/multica-hub/backend/internal/poller"
)

const timeLayout = "2006-01-02T15:04:05.000000000Z07:00"

const (
	instanceAlertSettingPrefix = "instance_alerts:"
	instanceAlertEnabledValue  = "enabled"
	instanceAlertDisabledValue = "disabled"
	disabledInstanceReason     = "alerts are disabled for this instance"
)

const alertSchema = `
CREATE TABLE IF NOT EXISTS alert_incidents (
    fingerprint     TEXT PRIMARY KEY,
    instance_id     TEXT NOT NULL,
    instance_name   TEXT NOT NULL,
    anomaly_type    TEXT NOT NULL,
    severity        TEXT NOT NULL,
    subject_type    TEXT NOT NULL,
    subject_id      TEXT NOT NULL,
    workspace_id    TEXT NOT NULL DEFAULT '',
    title           TEXT NOT NULL,
    detail          TEXT NOT NULL DEFAULT '',
    metadata_json   TEXT NOT NULL DEFAULT '{}',
    active          INTEGER NOT NULL DEFAULT 1,
    first_seen_at   TEXT NOT NULL,
    last_seen_at    TEXT NOT NULL,
    resolved_at     TEXT NOT NULL DEFAULT '',
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_alert_incidents_active
    ON alert_incidents (active, last_seen_at DESC);
CREATE INDEX IF NOT EXISTS idx_alert_incidents_instance
    ON alert_incidents (instance_id, first_seen_at DESC);

CREATE TABLE IF NOT EXISTS alert_events (
    id                    TEXT PRIMARY KEY,
    incident_fingerprint  TEXT NOT NULL DEFAULT '',
    kind                  TEXT NOT NULL CHECK (kind IN ('triggered', 'test')),
    instance_id           TEXT NOT NULL DEFAULT '',
    instance_name         TEXT NOT NULL DEFAULT '',
    anomaly_type          TEXT NOT NULL DEFAULT '',
    severity              TEXT NOT NULL DEFAULT '',
    subject_type          TEXT NOT NULL DEFAULT '',
    subject_id            TEXT NOT NULL DEFAULT '',
    workspace_id          TEXT NOT NULL DEFAULT '',
    title                 TEXT NOT NULL,
    detail                TEXT NOT NULL DEFAULT '',
    metadata_json         TEXT NOT NULL DEFAULT '{}',
    created_at            TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_alert_events_created_at
    ON alert_events (created_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_alert_events_instance
    ON alert_events (instance_id, created_at DESC);

CREATE TABLE IF NOT EXISTS alert_deliveries (
    id              TEXT PRIMARY KEY,
    event_id        TEXT NOT NULL,
    channel         TEXT NOT NULL CHECK (channel IN ('side_chat', 'email')),
    status          TEXT NOT NULL CHECK (status IN ('pending', 'sent', 'failed', 'skipped')),
    attempts        INTEGER NOT NULL DEFAULT 0,
    last_error      TEXT NOT NULL DEFAULT '',
    next_attempt_at TEXT NOT NULL DEFAULT '',
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL,
    sent_at         TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_alert_deliveries_event
    ON alert_deliveries (event_id);
CREATE INDEX IF NOT EXISTS idx_alert_deliveries_due
    ON alert_deliveries (status, next_attempt_at);

CREATE TABLE IF NOT EXISTS alert_settings (
    key        TEXT PRIMARY KEY,
    value      TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL
);
`

// SQLiteStore persists alert incidents, events, deliveries and channel
// settings in the Hub's SQLite database.
type SQLiteStore struct {
	db *sql.DB
}

// NewSQLiteStore creates an alert store and ensures its schema exists.
func NewSQLiteStore(db *sql.DB) (*SQLiteStore, error) {
	if db == nil {
		return nil, errors.New("alert: nil database handle")
	}
	if _, err := db.Exec(alertSchema); err != nil {
		return nil, fmt.Errorf("alert: ensure schema: %w", err)
	}
	return &SQLiteStore{db: db}, nil
}

// Reconcile compares the currently active anomalies with the persisted
// incident state. Newly active (or re-activated) incidents create one event
// with pending deliveries for every channel. Active incidents that are no
// longer present are marked resolved. It returns the number of events created.
func (s *SQLiteStore) Reconcile(ctx context.Context, active []poller.Anomaly, channels []string, now time.Time) (int, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	now = now.UTC()
	stamp := now.Format(timeLayout)
	channelList := uniqueChannels(channels)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("alert: begin reconcile tx: %w", err)
	}
	defer tx.Rollback()

	type incidentState struct {
		active bool
	}
	states := make(map[string]incidentState)
	rows, err := tx.QueryContext(ctx, `SELECT fingerprint, active FROM alert_incidents`)
	if err != nil {
		return 0, fmt.Errorf("alert: load incidents: %w", err)
	}
	for rows.Next() {
		var fingerprint string
		var activeInt int
		if err := rows.Scan(&fingerprint, &activeInt); err != nil {
			rows.Close()
			return 0, fmt.Errorf("alert: scan incident: %w", err)
		}
		states[fingerprint] = incidentState{active: activeInt != 0}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, fmt.Errorf("alert: iterate incidents: %w", err)
	}
	rows.Close()

	createdEvents := 0
	seen := make(map[string]struct{}, len(active))
	for _, anomaly := range active {
		fingerprint := anomaly.Fingerprint
		if fingerprint == "" {
			fingerprint = poller.Fingerprint(anomaly.InstanceID, anomaly.Type, anomaly.SubjectType, anomaly.SubjectID)
		}
		if _, dup := seen[fingerprint]; dup {
			continue
		}
		seen[fingerprint] = struct{}{}
		metaJSON := encodeMetadata(anomaly.Metadata)

		state, exists := states[fingerprint]
		switch {
		case !exists:
			_, err := tx.ExecContext(ctx, `
				INSERT INTO alert_incidents (
					fingerprint, instance_id, instance_name, anomaly_type, severity,
					subject_type, subject_id, workspace_id, title, detail, metadata_json,
					active, first_seen_at, last_seen_at, resolved_at, created_at, updated_at
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?, '', ?, ?)`,
				fingerprint, anomaly.InstanceID, anomaly.InstanceName, string(anomaly.Type),
				string(anomaly.Severity), string(anomaly.SubjectType), anomaly.SubjectID,
				anomaly.WorkspaceID, anomaly.Title, anomaly.Detail, metaJSON,
				stamp, stamp, stamp, stamp,
			)
			if err != nil {
				return 0, fmt.Errorf("alert: insert incident: %w", err)
			}
			if err := createEventTx(ctx, tx, notificationFromAnomaly(anomaly, fingerprint, now), channelList, stamp); err != nil {
				return 0, err
			}
			createdEvents++
		case !state.active:
			_, err := tx.ExecContext(ctx, `
				UPDATE alert_incidents SET
					instance_name = ?, anomaly_type = ?, severity = ?, subject_type = ?,
					subject_id = ?, workspace_id = ?, title = ?, detail = ?, metadata_json = ?,
					active = 1, first_seen_at = ?, last_seen_at = ?, resolved_at = '', updated_at = ?
				WHERE fingerprint = ?`,
				anomaly.InstanceName, string(anomaly.Type), string(anomaly.Severity),
				string(anomaly.SubjectType), anomaly.SubjectID, anomaly.WorkspaceID,
				anomaly.Title, anomaly.Detail, metaJSON, stamp, stamp, stamp, fingerprint,
			)
			if err != nil {
				return 0, fmt.Errorf("alert: reactivate incident: %w", err)
			}
			if err := createEventTx(ctx, tx, notificationFromAnomaly(anomaly, fingerprint, now), channelList, stamp); err != nil {
				return 0, err
			}
			createdEvents++
		default:
			_, err := tx.ExecContext(ctx, `
				UPDATE alert_incidents SET
					instance_name = ?, anomaly_type = ?, severity = ?, subject_type = ?,
					subject_id = ?, workspace_id = ?, title = ?, detail = ?, metadata_json = ?,
					last_seen_at = ?, updated_at = ?
				WHERE fingerprint = ?`,
				anomaly.InstanceName, string(anomaly.Type), string(anomaly.Severity),
				string(anomaly.SubjectType), anomaly.SubjectID, anomaly.WorkspaceID,
				anomaly.Title, anomaly.Detail, metaJSON, stamp, stamp, fingerprint,
			)
			if err != nil {
				return 0, fmt.Errorf("alert: update incident: %w", err)
			}
		}
	}

	for fingerprint, state := range states {
		if !state.active {
			continue
		}
		if _, stillActive := seen[fingerprint]; stillActive {
			continue
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE alert_incidents SET active = 0, resolved_at = ?, updated_at = ? WHERE fingerprint = ?`,
			stamp, stamp, fingerprint,
		); err != nil {
			return 0, fmt.Errorf("alert: resolve incident: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("alert: commit reconcile: %w", err)
	}
	return createdEvents, nil
}

// CreateTestEvent records an operator-requested test event with one pending
// delivery per requested channel.
func (s *SQLiteStore) CreateTestEvent(ctx context.Context, n Notification, channels []string, now time.Time) (AlertEvent, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	now = now.UTC()
	stamp := now.Format(timeLayout)
	channelList := uniqueChannels(channels)
	eventID, err := id.NewUUID()
	if err != nil {
		return AlertEvent{}, fmt.Errorf("alert: generate event id: %w", err)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return AlertEvent{}, fmt.Errorf("alert: begin test event tx: %w", err)
	}
	defer tx.Rollback()
	event := AlertEvent{
		ID:                  eventID,
		IncidentFingerprint: n.IncidentFingerprint,
		Kind:                EventTest,
		InstanceID:          n.InstanceID,
		InstanceName:        n.InstanceName,
		AnomalyType:         n.AnomalyType,
		Severity:            n.Severity,
		SubjectType:         n.SubjectType,
		SubjectID:           n.SubjectID,
		WorkspaceID:         n.WorkspaceID,
		Title:               n.Title,
		Detail:              n.Detail,
		Metadata:            n.Metadata,
		CreatedAt:           now,
		Deliveries:          make([]AlertDelivery, 0, len(channelList)),
	}
	if err := insertEventTx(ctx, tx, event.ID, n, stamp); err != nil {
		return AlertEvent{}, err
	}
	for _, channel := range channelList {
		delivery, err := insertDeliveryTx(ctx, tx, event.ID, channel, stamp)
		if err != nil {
			return AlertEvent{}, err
		}
		event.Deliveries = append(event.Deliveries, delivery)
	}
	if err := tx.Commit(); err != nil {
		return AlertEvent{}, fmt.Errorf("alert: commit test event: %w", err)
	}
	return event, nil
}

func createEventTx(ctx context.Context, tx *sql.Tx, n Notification, channels []string, stamp string) error {
	eventID, err := id.NewUUID()
	if err != nil {
		return fmt.Errorf("alert: generate event id: %w", err)
	}
	if err := insertEventTx(ctx, tx, eventID, n, stamp); err != nil {
		return err
	}
	for _, channel := range channels {
		if _, err := insertDeliveryTx(ctx, tx, eventID, channel, stamp); err != nil {
			return err
		}
	}
	return nil
}

func insertEventTx(ctx context.Context, tx *sql.Tx, eventID string, n Notification, stamp string) error {
	metaJSON := encodeMetadata(n.Metadata)
	_, err := tx.ExecContext(ctx, `
		INSERT INTO alert_events (
			id, incident_fingerprint, kind, instance_id, instance_name,
			anomaly_type, severity, subject_type, subject_id, workspace_id,
			title, detail, metadata_json, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		eventID, n.IncidentFingerprint, n.Kind, n.InstanceID, n.InstanceName,
		n.AnomalyType, n.Severity, n.SubjectType, n.SubjectID, n.WorkspaceID,
		n.Title, n.Detail, metaJSON, stamp,
	)
	if err != nil {
		return fmt.Errorf("alert: insert event: %w", err)
	}
	return nil
}

func insertDeliveryTx(ctx context.Context, tx *sql.Tx, eventID, channel, stamp string) (AlertDelivery, error) {
	deliveryID, err := id.NewUUID()
	if err != nil {
		return AlertDelivery{}, fmt.Errorf("alert: generate delivery id: %w", err)
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO alert_deliveries (
			id, event_id, channel, status, attempts, last_error,
			next_attempt_at, created_at, updated_at, sent_at
		) VALUES (?, ?, ?, ?, 0, '', ?, ?, ?, '')`,
		deliveryID, eventID, channel, DeliveryPending, stamp, stamp, stamp,
	)
	if err != nil {
		return AlertDelivery{}, fmt.Errorf("alert: insert delivery: %w", err)
	}
	created, err := time.Parse(timeLayout, stamp)
	if err != nil {
		return AlertDelivery{}, fmt.Errorf("alert: parse timestamp: %w", err)
	}
	return AlertDelivery{
		ID:            deliveryID,
		EventID:       eventID,
		Channel:       channel,
		Status:        DeliveryPending,
		NextAttemptAt: created,
		CreatedAt:     created,
		UpdatedAt:     created,
	}, nil
}

// ListEvents returns alert events newest first with their deliveries.
func (s *SQLiteStore) ListEvents(ctx context.Context, filter EventFilter) ([]AlertEvent, int, error) {
	where := make([]string, 0, 4)
	args := make([]any, 0, 4)
	if v := strings.TrimSpace(filter.InstanceID); v != "" {
		where = append(where, "e.instance_id = ?")
		args = append(args, v)
	}
	if v := strings.TrimSpace(filter.Kind); v != "" {
		where = append(where, "e.kind = ?")
		args = append(args, v)
	}
	channel := strings.TrimSpace(filter.Channel)
	status := strings.TrimSpace(filter.Status)
	switch {
	case channel != "" && status != "":
		where = append(where, "EXISTS (SELECT 1 FROM alert_deliveries d WHERE d.event_id = e.id AND d.channel = ? AND d.status = ?)")
		args = append(args, channel, status)
	case channel != "":
		where = append(where, "EXISTS (SELECT 1 FROM alert_deliveries d WHERE d.event_id = e.id AND d.channel = ?)")
		args = append(args, channel)
	case status != "":
		where = append(where, "EXISTS (SELECT 1 FROM alert_deliveries d WHERE d.event_id = e.id AND d.status = ?)")
		args = append(args, status)
	}
	clause := ""
	if len(where) > 0 {
		clause = " WHERE " + strings.Join(where, " AND ")
	}
	var total int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM alert_events e"+clause, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("alert: count events: %w", err)
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT e.id, e.incident_fingerprint, e.kind, e.instance_id, e.instance_name,
		       e.anomaly_type, e.severity, e.subject_type, e.subject_id, e.workspace_id,
		       e.title, e.detail, e.metadata_json, e.created_at
		FROM alert_events e`+clause+`
		ORDER BY e.created_at DESC, e.id DESC
		LIMIT ? OFFSET ?`, append(args, limit, maxInt(filter.Offset, 0))...)
	if err != nil {
		return nil, 0, fmt.Errorf("alert: list events: %w", err)
	}
	events := make([]AlertEvent, 0)
	for rows.Next() {
		event, err := scanEvent(rows)
		if err != nil {
			rows.Close()
			return nil, 0, err
		}
		events = append(events, event)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, 0, fmt.Errorf("alert: iterate events: %w", err)
	}
	rows.Close()
	for i := range events {
		deliveries, err := s.listDeliveries(ctx, events[i].ID)
		if err != nil {
			return nil, 0, err
		}
		events[i].Deliveries = deliveries
	}
	return events, total, nil
}

func (s *SQLiteStore) listDeliveries(ctx context.Context, eventID string) ([]AlertDelivery, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, event_id, channel, status, attempts, last_error,
		       next_attempt_at, created_at, updated_at, sent_at
		FROM alert_deliveries WHERE event_id = ?
		ORDER BY CASE channel WHEN 'side_chat' THEN 0 ELSE 1 END, id ASC`, eventID)
	if err != nil {
		return nil, fmt.Errorf("alert: list deliveries: %w", err)
	}
	defer rows.Close()
	out := make([]AlertDelivery, 0)
	for rows.Next() {
		delivery, err := scanDelivery(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, delivery)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("alert: iterate deliveries: %w", err)
	}
	return out, nil
}

// ListIncidents returns incident state newest first.
func (s *SQLiteStore) ListIncidents(ctx context.Context, filter IncidentFilter) ([]AlertIncident, int, error) {
	where := make([]string, 0, 4)
	args := make([]any, 0, 4)
	if v := strings.TrimSpace(filter.InstanceID); v != "" {
		where = append(where, "instance_id = ?")
		args = append(args, v)
	}
	if v := strings.TrimSpace(filter.Type); v != "" {
		where = append(where, "anomaly_type = ?")
		args = append(args, v)
	}
	if v := strings.TrimSpace(filter.Severity); v != "" {
		where = append(where, "severity = ?")
		args = append(args, v)
	}
	if filter.Active != nil {
		where = append(where, "active = ?")
		if *filter.Active {
			args = append(args, 1)
		} else {
			args = append(args, 0)
		}
	}
	clause := ""
	if len(where) > 0 {
		clause = " WHERE " + strings.Join(where, " AND ")
	}
	var total int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM alert_incidents"+clause, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("alert: count incidents: %w", err)
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT fingerprint, instance_id, instance_name, anomaly_type, severity,
		       subject_type, subject_id, workspace_id, title, detail, metadata_json,
		       active, first_seen_at, last_seen_at, resolved_at, created_at, updated_at
		FROM alert_incidents`+clause+`
		ORDER BY first_seen_at DESC, fingerprint ASC
		LIMIT ? OFFSET ?`, append(args, limit, maxInt(filter.Offset, 0))...)
	if err != nil {
		return nil, 0, fmt.Errorf("alert: list incidents: %w", err)
	}
	defer rows.Close()
	out := make([]AlertIncident, 0)
	for rows.Next() {
		incident, err := scanIncident(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, incident)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("alert: iterate incidents: %w", err)
	}
	return out, total, nil
}

// ListDueDeliveries returns pending deliveries whose retry time has arrived.
func (s *SQLiteStore) ListDueDeliveries(ctx context.Context, now time.Time, limit int) ([]DeliveryTask, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if limit <= 0 {
		limit = 20
	}
	stamp := now.UTC().Format(timeLayout)
	rows, err := s.db.QueryContext(ctx, `
		SELECT d.id, d.event_id, d.channel, d.status, d.attempts, d.last_error,
		       d.next_attempt_at, d.created_at, d.updated_at, d.sent_at,
		       e.incident_fingerprint, e.kind, e.instance_id, e.instance_name,
		       e.anomaly_type, e.severity, e.subject_type, e.subject_id,
		       e.workspace_id, e.title, e.detail, e.metadata_json, e.created_at
		FROM alert_deliveries d
		JOIN alert_events e ON e.id = d.event_id
		WHERE d.status = 'pending' AND (d.next_attempt_at = '' OR d.next_attempt_at <= ?)
		ORDER BY d.created_at ASC, d.id ASC
		LIMIT ?`, stamp, limit)
	if err != nil {
		return nil, fmt.Errorf("alert: list due deliveries: %w", err)
	}
	defer rows.Close()
	out := make([]DeliveryTask, 0)
	for rows.Next() {
		var task DeliveryTask
		var dNextAttempt, dCreated, dUpdated, dSent string
		var eMeta, eCreated string
		if err := rows.Scan(
			&task.Delivery.ID, &task.Delivery.EventID, &task.Delivery.Channel,
			&task.Delivery.Status, &task.Delivery.Attempts, &task.Delivery.LastError,
			&dNextAttempt, &dCreated, &dUpdated, &dSent,
			&task.Notification.IncidentFingerprint, &task.Notification.Kind,
			&task.Notification.InstanceID, &task.Notification.InstanceName,
			&task.Notification.AnomalyType, &task.Notification.Severity,
			&task.Notification.SubjectType, &task.Notification.SubjectID,
			&task.Notification.WorkspaceID, &task.Notification.Title,
			&task.Notification.Detail, &eMeta, &eCreated,
		); err != nil {
			return nil, fmt.Errorf("alert: scan due delivery: %w", err)
		}
		task.Notification.EventID = task.Delivery.EventID
		task.Notification.Metadata = decodeMetadata(eMeta)
		var parseErr error
		if task.Delivery.NextAttemptAt, parseErr = parseOptionalTime(dNextAttempt); parseErr != nil {
			return nil, parseErr
		}
		if task.Delivery.CreatedAt, parseErr = time.Parse(timeLayout, dCreated); parseErr != nil {
			return nil, fmt.Errorf("alert: parse delivery created_at: %w", parseErr)
		}
		if task.Delivery.UpdatedAt, parseErr = time.Parse(timeLayout, dUpdated); parseErr != nil {
			return nil, fmt.Errorf("alert: parse delivery updated_at: %w", parseErr)
		}
		if task.Delivery.SentAt, parseErr = parseOptionalTime(dSent); parseErr != nil {
			return nil, parseErr
		}
		if task.Notification.OccurredAt, parseErr = time.Parse(timeLayout, eCreated); parseErr != nil {
			return nil, fmt.Errorf("alert: parse event created_at: %w", parseErr)
		}
		out = append(out, task)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("alert: iterate due deliveries: %w", err)
	}
	return out, nil
}

// UpdateDelivery writes the final or retry state of one delivery row.
func (s *SQLiteStore) UpdateDelivery(ctx context.Context, deliveryID string, upd DeliveryUpdate) error {
	if upd.UpdatedAt.IsZero() {
		upd.UpdatedAt = time.Now().UTC()
	}
	next := ""
	if !upd.NextAttemptAt.IsZero() {
		next = upd.NextAttemptAt.UTC().Format(timeLayout)
	}
	sentAt := ""
	if !upd.SentAt.IsZero() {
		sentAt = upd.SentAt.UTC().Format(timeLayout)
	}
	_, err := s.db.ExecContext(ctx, `
		UPDATE alert_deliveries SET
			status = ?, attempts = ?, last_error = ?, next_attempt_at = ?,
			updated_at = ?, sent_at = ?
		WHERE id = ?`,
		upd.Status, upd.Attempts, upd.LastError, next,
		upd.UpdatedAt.UTC().Format(timeLayout), sentAt, deliveryID,
	)
	if err != nil {
		return fmt.Errorf("alert: update delivery: %w", err)
	}
	return nil
}

// GetSetting returns a persisted alert setting and whether it exists.
func (s *SQLiteStore) GetSetting(ctx context.Context, key string) (string, bool, error) {
	var value string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM alert_settings WHERE key = ?`, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("alert: get setting %q: %w", key, err)
	}
	return value, true, nil
}

// SetSetting stores an alert setting.
func (s *SQLiteStore) SetSetting(ctx context.Context, key, value string, now time.Time) error {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO alert_settings (key, value, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		key, value, now.UTC().Format(timeLayout),
	)
	if err != nil {
		return fmt.Errorf("alert: set setting %q: %w", key, err)
	}
	return nil
}

// DeleteSetting removes an alert setting.
func (s *SQLiteStore) DeleteSetting(ctx context.Context, key string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM alert_settings WHERE key = ?`, key); err != nil {
		return fmt.Errorf("alert: delete setting %q: %w", key, err)
	}
	return nil
}

func instanceAlertSettingKey(instanceID string) string {
	return instanceAlertSettingPrefix + normalizeInstanceKey(instanceID)
}

// SetInstanceAlertsEnabled persists the per-instance alert switch.
func (s *SQLiteStore) SetInstanceAlertsEnabled(ctx context.Context, instanceID string, enabled bool, now time.Time) error {
	value := instanceAlertDisabledValue
	if enabled {
		value = instanceAlertEnabledValue
	}
	return s.SetSetting(ctx, instanceAlertSettingKey(instanceID), value, now)
}

// InstanceAlertsEnabled returns the persisted per-instance alert switch.
// Instances without a stored setting are enabled by default.
func (s *SQLiteStore) InstanceAlertsEnabled(ctx context.Context, instanceID string) (bool, error) {
	if strings.TrimSpace(instanceID) == "" {
		return true, nil
	}
	value, ok, err := s.GetSetting(ctx, instanceAlertSettingKey(instanceID))
	if err != nil {
		return true, err
	}
	if !ok {
		return true, nil
	}
	return value != instanceAlertDisabledValue, nil
}

// DisabledInstanceAlertIDs returns the normalized IDs of instances whose
// persisted alert switch is off.
func (s *SQLiteStore) DisabledInstanceAlertIDs(ctx context.Context) (map[string]struct{}, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT key, value FROM alert_settings WHERE key GLOB ?`,
		instanceAlertSettingPrefix+"*",
	)
	if err != nil {
		return nil, fmt.Errorf("alert: list instance alert settings: %w", err)
	}
	defer rows.Close()
	out := make(map[string]struct{})
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return nil, fmt.Errorf("alert: scan instance alert setting: %w", err)
		}
		if value != instanceAlertDisabledValue {
			continue
		}
		instanceID := strings.TrimPrefix(key, instanceAlertSettingPrefix)
		if instanceID == "" {
			continue
		}
		out[instanceID] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("alert: iterate instance alert settings: %w", err)
	}
	return out, nil
}

// ResolveInstanceIncidents marks every active incident of instanceID resolved
// without emitting a recovery notification.
func (s *SQLiteStore) ResolveInstanceIncidents(ctx context.Context, instanceID string, now time.Time) (int, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	stamp := now.UTC().Format(timeLayout)
	result, err := s.db.ExecContext(ctx, `
		UPDATE alert_incidents SET active = 0, resolved_at = ?, updated_at = ?
		WHERE instance_id = ? AND active = 1`,
		stamp, stamp, strings.TrimSpace(instanceID),
	)
	if err != nil {
		return 0, fmt.Errorf("alert: resolve instance incidents: %w", err)
	}
	affected, _ := result.RowsAffected()
	return int(affected), nil
}

// SkipPendingDeliveriesForInstance marks pending deliveries of instanceID as
// skipped so a disabled instance never sends queued alerts.
func (s *SQLiteStore) SkipPendingDeliveriesForInstance(ctx context.Context, instanceID, reason string, now time.Time) (int, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	stamp := now.UTC().Format(timeLayout)
	if strings.TrimSpace(reason) == "" {
		reason = disabledInstanceReason
	}
	result, err := s.db.ExecContext(ctx, `
		UPDATE alert_deliveries SET
			status = ?, last_error = ?, next_attempt_at = '', updated_at = ?
		WHERE status = ? AND event_id IN (
			SELECT id FROM alert_events WHERE instance_id = ?
		)`,
		DeliverySkipped, reason, stamp, DeliveryPending, strings.TrimSpace(instanceID),
	)
	if err != nil {
		return 0, fmt.Errorf("alert: skip instance deliveries: %w", err)
	}
	affected, _ := result.RowsAffected()
	return int(affected), nil
}

func notificationFromAnomaly(anomaly poller.Anomaly, fingerprint string, now time.Time) Notification {
	return Notification{
		Kind:                EventTriggered,
		IncidentFingerprint: fingerprint,
		InstanceID:          anomaly.InstanceID,
		InstanceName:        anomaly.InstanceName,
		AnomalyType:         string(anomaly.Type),
		Severity:            string(anomaly.Severity),
		SubjectType:         string(anomaly.SubjectType),
		SubjectID:           anomaly.SubjectID,
		WorkspaceID:         anomaly.WorkspaceID,
		Title:               anomaly.Title,
		Detail:              anomaly.Detail,
		Metadata:            anomaly.Metadata,
		OccurredAt:          now,
	}
}

func encodeMetadata(meta map[string]any) string {
	if len(meta) == 0 {
		return "{}"
	}
	encoded, err := json.Marshal(meta)
	if err != nil {
		return "{}"
	}
	return string(encoded)
}

func decodeMetadata(raw string) map[string]any {
	if raw == "" || raw == "{}" || raw == "null" {
		return nil
	}
	var meta map[string]any
	if err := json.Unmarshal([]byte(raw), &meta); err != nil {
		return nil
	}
	return meta
}

func uniqueChannels(channels []string) []string {
	seen := make(map[string]struct{}, len(channels))
	out := make([]string, 0, len(channels))
	for _, channel := range channels {
		channel = strings.TrimSpace(channel)
		if !ValidChannel(channel) {
			continue
		}
		if _, dup := seen[channel]; dup {
			continue
		}
		seen[channel] = struct{}{}
		out = append(out, channel)
	}
	return out
}

func scanEvent(scanner interface{ Scan(dest ...any) error }) (AlertEvent, error) {
	var event AlertEvent
	var meta, created string
	if err := scanner.Scan(
		&event.ID, &event.IncidentFingerprint, &event.Kind, &event.InstanceID,
		&event.InstanceName, &event.AnomalyType, &event.Severity, &event.SubjectType,
		&event.SubjectID, &event.WorkspaceID, &event.Title, &event.Detail, &meta, &created,
	); err != nil {
		return AlertEvent{}, fmt.Errorf("alert: scan event: %w", err)
	}
	event.Metadata = decodeMetadata(meta)
	parsed, err := time.Parse(timeLayout, created)
	if err != nil {
		return AlertEvent{}, fmt.Errorf("alert: parse event created_at: %w", err)
	}
	event.CreatedAt = parsed
	event.Deliveries = []AlertDelivery{}
	return event, nil
}

func scanDelivery(scanner interface{ Scan(dest ...any) error }) (AlertDelivery, error) {
	var delivery AlertDelivery
	var nextAttempt, created, updated, sent string
	if err := scanner.Scan(
		&delivery.ID, &delivery.EventID, &delivery.Channel, &delivery.Status,
		&delivery.Attempts, &delivery.LastError, &nextAttempt, &created, &updated, &sent,
	); err != nil {
		return AlertDelivery{}, fmt.Errorf("alert: scan delivery: %w", err)
	}
	var err error
	if delivery.NextAttemptAt, err = parseOptionalTime(nextAttempt); err != nil {
		return AlertDelivery{}, err
	}
	if delivery.CreatedAt, err = time.Parse(timeLayout, created); err != nil {
		return AlertDelivery{}, fmt.Errorf("alert: parse delivery created_at: %w", err)
	}
	if delivery.UpdatedAt, err = time.Parse(timeLayout, updated); err != nil {
		return AlertDelivery{}, fmt.Errorf("alert: parse delivery updated_at: %w", err)
	}
	if delivery.SentAt, err = parseOptionalTime(sent); err != nil {
		return AlertDelivery{}, err
	}
	return delivery, nil
}

func scanIncident(scanner interface{ Scan(dest ...any) error }) (AlertIncident, error) {
	var incident AlertIncident
	var meta, firstSeen, lastSeen, resolved, created, updated string
	var activeInt int
	if err := scanner.Scan(
		&incident.Fingerprint, &incident.InstanceID, &incident.InstanceName,
		&incident.AnomalyType, &incident.Severity, &incident.SubjectType,
		&incident.SubjectID, &incident.WorkspaceID, &incident.Title, &incident.Detail,
		&meta, &activeInt, &firstSeen, &lastSeen, &resolved, &created, &updated,
	); err != nil {
		return AlertIncident{}, fmt.Errorf("alert: scan incident: %w", err)
	}
	incident.Metadata = decodeMetadata(meta)
	incident.Active = activeInt != 0
	var err error
	if incident.FirstSeenAt, err = time.Parse(timeLayout, firstSeen); err != nil {
		return AlertIncident{}, fmt.Errorf("alert: parse first_seen_at: %w", err)
	}
	if incident.LastSeenAt, err = time.Parse(timeLayout, lastSeen); err != nil {
		return AlertIncident{}, fmt.Errorf("alert: parse last_seen_at: %w", err)
	}
	if incident.ResolvedAt, err = parseOptionalTime(resolved); err != nil {
		return AlertIncident{}, err
	}
	if incident.CreatedAt, err = time.Parse(timeLayout, created); err != nil {
		return AlertIncident{}, fmt.Errorf("alert: parse incident created_at: %w", err)
	}
	if incident.UpdatedAt, err = time.Parse(timeLayout, updated); err != nil {
		return AlertIncident{}, fmt.Errorf("alert: parse incident updated_at: %w", err)
	}
	return incident, nil
}

func parseOptionalTime(raw string) (time.Time, error) {
	if raw == "" {
		return time.Time{}, nil
	}
	parsed, err := time.Parse(timeLayout, raw)
	if err != nil {
		return time.Time{}, fmt.Errorf("alert: parse timestamp: %w", err)
	}
	return parsed, nil
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
