DROP INDEX CONCURRENTLY IF EXISTS idx_vendors_last_scored_at;
DROP INDEX CONCURRENTLY IF EXISTS idx_vendors_last_risk_score;

ALTER TABLE vendors
    DROP COLUMN IF EXISTS risk_tier,
    DROP COLUMN IF EXISTS last_risk_score,
    DROP COLUMN IF EXISTS last_scored_at;
