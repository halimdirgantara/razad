DROP INDEX IF EXISTS idx_audit_events_organization;
ALTER TABLE audit_events DROP COLUMN organization_id;

DROP INDEX IF EXISTS idx_certificates_organization;
ALTER TABLE certificates DROP COLUMN organization_id;

CREATE TABLE sessions_lama (
    id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL REFERENCES users(id),
    token TEXT NOT NULL UNIQUE,
    ip TEXT NOT NULL DEFAULT '',
    user_agent TEXT NOT NULL DEFAULT '',
    expires_at TIMESTAMP NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);
DROP TABLE sessions;
ALTER TABLE sessions_lama RENAME TO sessions;

ALTER TABLE users DROP COLUMN is_operator;
