-- Backups of the database and the data directory.
-- created_at/finished_at are unix seconds, like the job tables.
CREATE TABLE IF NOT EXISTS backups (
    id          TEXT PRIMARY KEY,
    kind        TEXT NOT NULL,
    filename    TEXT NOT NULL,
    size_bytes  INTEGER NOT NULL DEFAULT 0,
    status      TEXT NOT NULL DEFAULT 'running',
    created_at  INTEGER NOT NULL,
    finished_at INTEGER,
    error       TEXT
);

CREATE INDEX IF NOT EXISTS idx_backups_created ON backups(created_at DESC);
