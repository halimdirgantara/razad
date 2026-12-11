-- 0002_domains.up.sql
-- Domain names bound to projects, with optional per-app binding for proxy
-- routing and SSL issuance.

CREATE TABLE IF NOT EXISTS domains (
    id TEXT PRIMARY KEY,
    organization_id TEXT NOT NULL REFERENCES organizations(id),
    name TEXT NOT NULL UNIQUE,
    target_port INTEGER NOT NULL DEFAULT 0,
    tls_enabled INTEGER NOT NULL DEFAULT 0,
    status TEXT NOT NULL DEFAULT 'pending',
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_domains_org ON domains(organization_id);

CREATE TABLE IF NOT EXISTS domain_bindings (
    id TEXT PRIMARY KEY,
    domain_id TEXT NOT NULL REFERENCES domains(id),
    app_id TEXT NOT NULL REFERENCES apps(id),
    port INTEGER NOT NULL,
    path_prefix TEXT NOT NULL DEFAULT '/',
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(domain_id, app_id)
);

CREATE INDEX IF NOT EXISTS idx_bindings_domain ON domain_bindings(domain_id);
CREATE INDEX IF NOT EXISTS idx_bindings_app ON domain_bindings(app_id);
