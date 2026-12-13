-- 0011_ai_org_history.up.sql
-- Pengaturan asisten per organisasi dan riwayat percakapan per pengguna.

CREATE TABLE IF NOT EXISTS ai_org_settings (
    organization_id TEXT PRIMARY KEY REFERENCES organizations(id),
    provider        TEXT NOT NULL,
    base_url        TEXT NOT NULL,
    model           TEXT NOT NULL,
    api_key_enc     TEXT NOT NULL DEFAULT '',
    enabled         INTEGER NOT NULL DEFAULT 1,
    updated_at      TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- Carry existing personal settings into the personal organization when it
-- already exists; nobody has to retype a key after upgrading.
INSERT OR IGNORE INTO ai_org_settings
    (organization_id, provider, base_url, model, api_key_enc, enabled, updated_at)
SELECT 'org-' || user_id, provider, base_url, model, api_key_enc, enabled, updated_at
FROM ai_settings
WHERE EXISTS (SELECT 1 FROM organizations WHERE id = 'org-' || ai_settings.user_id);

CREATE TABLE IF NOT EXISTS ai_messages (
    id              TEXT PRIMARY KEY,
    user_id         TEXT NOT NULL REFERENCES users(id),
    organization_id TEXT NOT NULL REFERENCES organizations(id),
    role            TEXT NOT NULL,
    text            TEXT NOT NULL DEFAULT '',
    tools_json      TEXT NOT NULL DEFAULT '[]',
    created_at      TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_ai_messages_scope
    ON ai_messages (user_id, organization_id, created_at);
