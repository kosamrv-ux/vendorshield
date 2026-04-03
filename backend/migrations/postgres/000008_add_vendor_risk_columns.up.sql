-- Migration 000008: Add risk_tier and last_scored_at columns to vendors table
--
-- Context: The vendor list endpoint currently joins ClickHouse for the latest
-- score on every page load (the N+1 fix in commit 5162847 batches this, but
-- it still requires a ClickHouse round-trip for every list query).
--
-- Solution: Denormalize the latest risk score tier and timestamp into the
-- PostgreSQL vendors table. This allows the vendor list to be served entirely
-- from PostgreSQL + Redis cache, without any ClickHouse query for the common
-- "show me my vendor list" dashboard view.
--
-- The columns are updated by the score worker after each recomputation.
-- They are intentionally not normalized (data exists in ClickHouse too)
-- because the list query latency benefit outweighs the duplication cost.

ALTER TABLE vendors
    ADD COLUMN IF NOT EXISTS risk_tier TEXT
        GENERATED ALWAYS AS (
            CASE
                WHEN last_risk_score >= 75.0 THEN 'critical'
                WHEN last_risk_score >= 50.0 THEN 'high'
                WHEN last_risk_score >= 25.0 THEN 'medium'
                WHEN last_risk_score IS NOT NULL THEN 'low'
                ELSE NULL
            END
        ) STORED,
    ADD COLUMN IF NOT EXISTS last_risk_score DOUBLE PRECISION,
    ADD COLUMN IF NOT EXISTS last_scored_at  TIMESTAMPTZ;

-- Index for sorting and filtering vendors by risk score in the list view.
-- Common query: SELECT ... FROM vendors WHERE is_active = TRUE ORDER BY last_risk_score DESC
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_vendors_last_risk_score
    ON vendors (last_risk_score DESC NULLS LAST)
    WHERE is_active = TRUE;

-- Index for "vendors not scored recently" query used by the scan scheduler
-- to prioritize which vendors to rescore.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_vendors_last_scored_at
    ON vendors (last_scored_at ASC NULLS FIRST)
    WHERE is_active = TRUE;

COMMENT ON COLUMN vendors.last_risk_score IS
    'Denormalized latest composite risk score (0–100). '
    'Updated by score worker after each recomputation. '
    'Source of truth is ClickHouse risk_scores table.';

COMMENT ON COLUMN vendors.last_scored_at IS
    'Timestamp when last_risk_score was last updated. '
    'Used by scan scheduler to prioritize stale vendors.';

COMMENT ON COLUMN vendors.risk_tier IS
    'Computed column derived from last_risk_score: '
    'critical (>=75), high (>=50), medium (>=25), low (<25), NULL (not scored).';
