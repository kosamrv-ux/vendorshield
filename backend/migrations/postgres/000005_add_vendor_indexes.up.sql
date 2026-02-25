-- Migration 005: Performance and constraint improvements for the vendors table
--
-- Addresses: slow vendor search queries and missing uniqueness enforcement
-- Found during Phase 2 load testing with 10k+ vendor dataset.

-- 1. Enforce slug uniqueness at the DB level (was only enforced in service layer)
--    ON CONFLICT DO NOTHING in the vendor repo relies on this.
CREATE UNIQUE INDEX IF NOT EXISTS idx_vendors_slug
    ON vendors(slug)
    WHERE is_active = TRUE;

-- 2. Full-text search index on name and primary_domain for the search endpoint
--    Supports: GET /vendors?search=<term>
CREATE INDEX IF NOT EXISTS idx_vendors_name_fts
    ON vendors USING gin(to_tsvector('english', name));

CREATE INDEX IF NOT EXISTS idx_vendors_domain_trgm
    ON vendors USING gin(primary_domain gin_trgm_ops);

-- 3. Composite index for the common listing query: is_active=true + tier + created_at
CREATE INDEX IF NOT EXISTS idx_vendors_active_tier_created
    ON vendors(is_active, tier, created_at DESC)
    WHERE is_active = TRUE;

-- 4. Index on breach_events for efficient recent-breach queries
CREATE INDEX IF NOT EXISTS idx_breach_events_vendor_disclosed
    ON breach_events(vendor_id, disclosed_at DESC);

-- 5. Partial index on alerts for the open-alerts count query
CREATE INDEX IF NOT EXISTS idx_alerts_open_by_vendor
    ON alerts(vendor_id, created_at DESC)
    WHERE status = 'open';

-- Enable the pg_trgm extension for trigram similarity search
-- (idempotent — no-ops if already enabled)
CREATE EXTENSION IF NOT EXISTS pg_trgm;
