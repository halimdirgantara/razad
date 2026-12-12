-- 0007_session_context.up.sql
-- Menyimpan asal sesi supaya halaman Settings bisa menampilkan dan mencabut
-- sesi per perangkat, bukan hanya satu sesi yang sedang dipakai.

ALTER TABLE sessions ADD COLUMN ip TEXT NOT NULL DEFAULT '';
ALTER TABLE sessions ADD COLUMN user_agent TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_sessions_user_id ON sessions(user_id);
