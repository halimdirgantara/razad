-- Background jobs and their run history.
-- Timestamps are unix seconds (UTC) so scheduling comparisons do not depend on
-- the driver's date parsing.
CREATE TABLE IF NOT EXISTS background_jobs (
    id               TEXT PRIMARY KEY,
    name             TEXT NOT NULL,
    kind             TEXT NOT NULL,
    interval_seconds INTEGER NOT NULL,
    enabled          INTEGER NOT NULL DEFAULT 1,
    last_run_at      INTEGER,
    next_run_at      INTEGER NOT NULL,
    created_at       INTEGER NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_background_jobs_kind ON background_jobs(kind);

CREATE TABLE IF NOT EXISTS job_runs (
    id          TEXT PRIMARY KEY,
    job_id      TEXT NOT NULL REFERENCES background_jobs(id) ON DELETE CASCADE,
    status      TEXT NOT NULL DEFAULT 'running',
    started_at  INTEGER NOT NULL,
    finished_at INTEGER,
    output      TEXT,
    error       TEXT
);

CREATE INDEX IF NOT EXISTS idx_job_runs_job ON job_runs(job_id, started_at DESC);
