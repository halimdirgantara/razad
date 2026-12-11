-- 0002_domains.down.sql
DROP INDEX IF EXISTS idx_bindings_app;
DROP INDEX IF EXISTS idx_bindings_domain;
DROP TABLE IF EXISTS domain_bindings;
DROP INDEX IF EXISTS idx_domains_org;
DROP TABLE IF EXISTS domains;
