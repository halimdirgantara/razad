-- 0003_certificates.down.sql
DROP INDEX IF EXISTS idx_certs_expiry;
DROP INDEX IF EXISTS idx_certs_domain;
DROP TABLE IF EXISTS certificates;
