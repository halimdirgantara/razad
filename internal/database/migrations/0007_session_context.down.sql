-- 0007_session_context.down.sql
DROP INDEX IF EXISTS idx_sessions_user_id;

ALTER TABLE sessions DROP COLUMN user_agent;
ALTER TABLE sessions DROP COLUMN ip;
