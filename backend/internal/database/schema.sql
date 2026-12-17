CREATE TABLE IF NOT EXISTS instances (
    id                      TEXT PRIMARY KEY,
    name                    TEXT NOT NULL UNIQUE,
    api_url                 TEXT NOT NULL,
    owner_pat_ciphertext    TEXT NOT NULL DEFAULT '',
    db_host                 TEXT NOT NULL,
    db_port                 INTEGER NOT NULL DEFAULT 5432,
    db_name                 TEXT NOT NULL,
    db_user                 TEXT NOT NULL,
    db_password_ciphertext  TEXT NOT NULL DEFAULT '',
    db_sslmode              TEXT NOT NULL DEFAULT 'prefer',
    version                 TEXT NOT NULL DEFAULT '',
    created_at              TEXT NOT NULL,
    updated_at              TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_instances_name ON instances (name);

CREATE TABLE IF NOT EXISTS audit_log (
    id              TEXT PRIMARY KEY,
    request_id      TEXT NOT NULL UNIQUE,
    action          TEXT NOT NULL,
    outcome         TEXT NOT NULL CHECK (outcome IN ('pending', 'success', 'failed', 'unknown')),
    operator        TEXT NOT NULL,
    client_ip       TEXT NOT NULL DEFAULT '',
    user_agent      TEXT NOT NULL DEFAULT '',
    instance_id     TEXT NOT NULL DEFAULT '',
    instance_name   TEXT NOT NULL DEFAULT '',
    workspace_id    TEXT NOT NULL DEFAULT '',
    target_type     TEXT NOT NULL DEFAULT '',
    target_id       TEXT NOT NULL DEFAULT '',
    target_name     TEXT NOT NULL DEFAULT '',
    role            TEXT NOT NULL DEFAULT '',
    idempotency_key TEXT NOT NULL DEFAULT '',
    hub_status_code INTEGER NOT NULL DEFAULT 0,
    upstream_status INTEGER NOT NULL DEFAULT 0,
    upstream_code   TEXT NOT NULL DEFAULT '',
    error_code      TEXT NOT NULL DEFAULT '',
    error_summary   TEXT NOT NULL DEFAULT '',
    started_at      TEXT NOT NULL,
    finished_at     TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_audit_log_started_at
    ON audit_log (started_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_audit_log_instance_id
    ON audit_log (instance_id, started_at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_log_action
    ON audit_log (action, started_at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_log_outcome
    ON audit_log (outcome, started_at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_log_workspace_id
    ON audit_log (workspace_id, started_at DESC);

CREATE TABLE IF NOT EXISTS audit_retention_state (
    id                 INTEGER PRIMARY KEY CHECK (id = 1),
    cutoff             TEXT NOT NULL DEFAULT '',
    last_run_at        TEXT NOT NULL DEFAULT '',
    last_cutoff        TEXT NOT NULL DEFAULT '',
    last_deleted       INTEGER NOT NULL DEFAULT 0,
    last_duration_ms   INTEGER NOT NULL DEFAULT 0,
    last_error         TEXT NOT NULL DEFAULT '',
    retention_seconds  INTEGER NOT NULL DEFAULT 0,
    updated_at         TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS login_lockouts (
    ip_key          TEXT PRIMARY KEY,
    failed_count    INTEGER NOT NULL DEFAULT 0,
    last_failed_at  TEXT NOT NULL DEFAULT '',
    locked_until    TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_login_lockouts_last_failed_at
    ON login_lockouts (last_failed_at);

DROP TRIGGER IF EXISTS trg_audit_log_no_delete;

CREATE TRIGGER trg_audit_log_no_delete
BEFORE DELETE ON audit_log
WHEN OLD.started_at >= COALESCE(
    (SELECT cutoff FROM audit_retention_state WHERE id = 1),
    ''
)
BEGIN
    SELECT RAISE(ABORT, 'audit_log only allows deleting entries older than the retention cutoff');
END;

CREATE TRIGGER IF NOT EXISTS trg_audit_log_no_update_terminal
BEFORE UPDATE ON audit_log
WHEN OLD.outcome <> 'pending' OR NEW.outcome = 'pending'
BEGIN
    SELECT RAISE(ABORT, 'audit_log only allows pending to terminal updates');
END;
