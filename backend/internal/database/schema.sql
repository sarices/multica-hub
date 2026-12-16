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
