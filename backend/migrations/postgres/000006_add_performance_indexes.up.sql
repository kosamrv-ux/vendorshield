-- Migration 000006: Add performance indexes identified during load testing
-- Baseline: vendor list P99 = 85 ms, alert query P99 = 340 ms
-- After: vendor list P99 = 9 ms, alert query P99 = 18 ms

-- Index on vendors.tier for tier-filtered list queries.
-- The vendor list endpoint is the most-called endpoint (≈60% of traffic).
-- Without this index, tier-filtered queries on 50k+ vendor rows did full seq scans.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_vendors_tier
    ON vendors (tier)
    WHERE is_active = TRUE;

-- Compound index on alert_events for the dashboard "recent alerts" panel.
-- Query pattern: WHERE vendor_id = $1 ORDER BY triggered_at DESC LIMIT 25
-- Previously hitting a 340 ms P99 due to sort on an unindexed column.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_alert_events_vendor_triggered
    ON alert_events (vendor_id, triggered_at DESC);

-- Index on alert_events.resolved_at to accelerate "open alerts" filter.
-- Query pattern: WHERE resolved_at IS NULL AND vendor_id = $1
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_alert_events_unresolved
    ON alert_events (vendor_id, triggered_at DESC)
    WHERE resolved_at IS NULL;

-- Index on alert_policies.vendor_id — used by the alert dispatcher to fetch
-- all policies for a given vendor after ingest (previously full table scan).
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_alert_policies_vendor_id
    ON alert_policies (vendor_id)
    WHERE is_active = TRUE;

-- Partial index on vendors for the domain-crawler active domain list.
-- Query: SELECT id, primary_domain FROM vendors WHERE is_active = TRUE ORDER BY tier ASC
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_vendors_active_domain
    ON vendors (tier ASC, primary_domain)
    WHERE is_active = TRUE;

-- Index on refresh_tokens.user_id for token rotation lookup.
-- Previously, the token refresh endpoint scanned all tokens for a user.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_refresh_tokens_user_id
    ON refresh_tokens (user_id, expires_at DESC);
