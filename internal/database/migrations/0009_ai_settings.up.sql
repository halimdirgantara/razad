-- 0009_ai_settings.up.sql
-- Kredensial provider AI per pengguna; kunci API disimpan terenkripsi.

CREATE TABLE IF NOT EXISTS ai_settings (
    user_id      TEXT PRIMARY KEY REFERENCES users(id),
    provider     TEXT NOT NULL,
    base_url     TEXT NOT NULL,
    model        TEXT NOT NULL,
    api_key_enc  TEXT NOT NULL DEFAULT '',
    enabled      INTEGER NOT NULL DEFAULT 1,
    updated_at   TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);
