-- Migration 000009: Add organizations table for multi-tenancy
--
-- Context: VendorShield is expanding to enterprise customers who require
-- tenant isolation. Each organization gets its own logical namespace for
-- vendors, alert policies, and audit logs. A single deployment serves
-- multiple tenants with row-level security enforced at the repository layer.
--
-- Design decisions:
--   - org_id added as a non-nullable FK to vendors, alert_policies, and audit_log
--   - Existing rows are assigned to a default "system" organization
--   - All list queries gain a mandatory org_id filter (enforced in service layer)
--   - UUID org IDs prevent enumeration attacks

CREATE TABLE IF NOT EXISTS organizations (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name        TEXT NOT NULL,
    slug        TEXT NOT NULL UNIQUE,
    plan        TEXT NOT NULL DEFAULT 'starter'
                    CHECK (plan IN ('starter', 'growth', 'enterprise')),
    is_active   BOOLEAN NOT NULL DEFAULT TRUE,
    settings    JSONB NOT NULL DEFAULT '{}',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Each user belongs to exactly one org (workspace model).
-- Future: org_memberships junction table for multi-org users.
ALTER TABLE users
    ADD COLUMN IF NOT EXISTS org_id UUID REFERENCES organizations(id) ON DELETE RESTRICT;

-- Insert the default system org so existing rows can reference it.
INSERT INTO organizations (id, name, slug, plan)
VALUES ('00000000-0000-0000-0000-000000000001', 'Default', 'default', 'enterprise')
ON CONFLICT (slug) DO NOTHING;

UPDATE users SET org_id = '00000000-0000-0000-0000-000000000001' WHERE org_id IS NULL;

ALTER TABLE users ALTER COLUMN org_id SET NOT NULL;

-- Vendors: scoped to org
ALTER TABLE vendors
    ADD COLUMN IF NOT EXISTS org_id UUID REFERENCES organizations(id) ON DELETE CASCADE;

UPDATE vendors SET org_id = '00000000-0000-0000-0000-000000000001' WHERE org_id IS NULL;

ALTER TABLE vendors ALTER COLUMN org_id SET NOT NULL;

-- Alert policies: scoped to org
ALTER TABLE alert_policies
    ADD COLUMN IF NOT EXISTS org_id UUID REFERENCES organizations(id) ON DELETE CASCADE;

UPDATE alert_policies SET org_id = '00000000-0000-0000-0000-000000000001' WHERE org_id IS NULL;

ALTER TABLE alert_policies ALTER COLUMN org_id SET NOT NULL;

-- Audit log: scoped to org
ALTER TABLE audit_log
    ADD COLUMN IF NOT EXISTS org_id UUID REFERENCES organizations(id) ON DELETE SET NULL;

UPDATE audit_log SET org_id = '00000000-0000-0000-0000-000000000001' WHERE org_id IS NULL;

-- Indexes for tenant-scoped list queries
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_vendors_org_id
    ON vendors (org_id, is_active, created_at DESC);

CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_alert_policies_org_id
    ON alert_policies (org_id);

CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_audit_log_org_id
    ON audit_log (org_id, created_at DESC);

CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_users_org_id
    ON users (org_id);

COMMENT ON TABLE organizations IS
    'Top-level tenant entity. Each org is an isolated workspace for vendors, '
    'alert policies, and audit logs. Used for multi-tenant SaaS isolation.';
