-- Outbound notification channels (webhooks) and their last delivery state.
-- The URL is encrypted at rest because webhook URLs usually embed a secret.
CREATE TABLE IF NOT EXISTS notification_channels (
    id            TEXT PRIMARY KEY,
    name          TEXT NOT NULL,
    kind          TEXT NOT NULL DEFAULT 'webhook',
    url_encrypted TEXT NOT NULL,
    url_hint      TEXT NOT NULL,
    events        TEXT NOT NULL DEFAULT 'job_failed',
    enabled       INTEGER NOT NULL DEFAULT 1,
    last_status   TEXT,
    last_sent_at  INTEGER,
    created_at    INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_notification_channels_created ON notification_channels(created_at DESC);
