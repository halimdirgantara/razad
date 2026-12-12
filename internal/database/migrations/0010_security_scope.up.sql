-- Security scope: operator flag, tenant-owned certificates, audit tenancy, and
-- hashed session tokens. Existing sessions are intentionally invalidated by the
-- sessions rebuild; every user signs in again after the upgrade.

ALTER TABLE users ADD COLUMN is_operator INTEGER NOT NULL DEFAULT 0;
UPDATE users SET is_operator = 1 WHERE email = 'admin@razad.local';

ALTER TABLE certificates ADD COLUMN organization_id TEXT REFERENCES organizations(id);
UPDATE certificates
   SET organization_id = (SELECT d.organization_id FROM domains d WHERE d.id = certificates.domain_id)
 WHERE organization_id IS NULL;
CREATE INDEX IF NOT EXISTS idx_certificates_organization ON certificates(organization_id);

ALTER TABLE audit_events ADD COLUMN organization_id TEXT;
CREATE INDEX IF NOT EXISTS idx_audit_events_organization ON audit_events(organization_id);

CREATE TABLE sessions_baru (
    id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL REFERENCES users(id),
    token_hash TEXT NOT NULL UNIQUE,
    ip TEXT NOT NULL DEFAULT '',
    user_agent TEXT NOT NULL DEFAULT '',
    expires_at TIMESTAMP NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);
DROP TABLE sessions;
ALTER TABLE sessions_baru RENAME TO sessions;
