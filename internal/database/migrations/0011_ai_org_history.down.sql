-- 0011_ai_org_history.down.sql
DROP INDEX IF EXISTS idx_ai_messages_scope;
DROP TABLE IF EXISTS ai_messages;
DROP TABLE IF EXISTS ai_org_settings;
