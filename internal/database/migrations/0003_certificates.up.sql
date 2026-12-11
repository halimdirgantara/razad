-- 0003_certificates.up.sql
-- SSL certificate tracking per domain.

CREATE TABLE IF NOT EXISTS certificates (
    id TEXT PRIMARY KEY,
    domain_id TEXT NOT NULL REFERENCES domains(id),
    issuer TEXT NOT NULL DEFAULT 'letsencrypt',
    status TEXT NOT NULL DEFAULT 'pending',
    common_name TEXT NOT NULL,
    serial TEXT,
    issued_at TIMESTAMP,
    expires_at TIMESTAMP,
    renewed_at TIMESTAMP,
    last_error TEXT,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_certs_domain ON certificates(domain_id);
CREATE INDEX IF NOT EXISTS idx_certs_expiry ON certificates(expires_at);
