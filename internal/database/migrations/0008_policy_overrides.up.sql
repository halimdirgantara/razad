-- 0008_policy_overrides.up.sql
-- Override kebijakan per organisasi. Nilai kosong/tidak ada berarti memakai
-- default dari konfigurasi atau konstanta kode.

CREATE TABLE IF NOT EXISTS policy_overrides (
    id              TEXT PRIMARY KEY,
    organization_id TEXT NOT NULL REFERENCES organizations(id),
    key             TEXT NOT NULL,
    value           TEXT NOT NULL,
    updated_by      TEXT NOT NULL REFERENCES users(id),
    updated_at      TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (organization_id, key)
);

CREATE INDEX IF NOT EXISTS idx_policy_overrides_org ON policy_overrides(organization_id);
