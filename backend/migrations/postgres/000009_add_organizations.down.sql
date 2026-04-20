-- Rollback migration 000009: Remove organizations table and org_id columns
-- WARNING: This is destructive — org data will be lost.

DROP INDEX CONCURRENTLY IF EXISTS idx_users_org_id;
DROP INDEX CONCURRENTLY IF EXISTS idx_audit_log_org_id;
DROP INDEX CONCURRENTLY IF EXISTS idx_alert_policies_org_id;
DROP INDEX CONCURRENTLY IF EXISTS idx_vendors_org_id;

ALTER TABLE audit_log    DROP COLUMN IF EXISTS org_id;
ALTER TABLE alert_policies DROP COLUMN IF EXISTS org_id;
ALTER TABLE vendors      DROP COLUMN IF EXISTS org_id;
ALTER TABLE users        DROP COLUMN IF EXISTS org_id;

DROP TABLE IF EXISTS organizations;
