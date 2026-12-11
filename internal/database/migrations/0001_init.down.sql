-- 0001_init.down.sql
DROP INDEX IF EXISTS idx_db_owner;
DROP TABLE IF EXISTS database_instances;
DROP INDEX IF EXISTS idx_audit_action;
DROP INDEX IF EXISTS idx_audit_actor;
DROP INDEX IF EXISTS idx_audit_created;
DROP TABLE IF EXISTS audit_events;
DROP TABLE IF EXISTS app_env_vars;
DROP TABLE IF EXISTS app_deployments;
DROP TABLE IF EXISTS apps;
DROP TABLE IF EXISTS projects;
DROP TABLE IF EXISTS organization_members;
DROP TABLE IF EXISTS organizations;
DROP TABLE IF EXISTS sessions;
DROP TABLE IF EXISTS users;
