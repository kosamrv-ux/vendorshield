DROP INDEX CONCURRENTLY IF EXISTS idx_api_keys_auth_covering;
-- Recreate the original index
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_api_keys_key_prefix
    ON api_keys (key_prefix)
    WHERE is_active = TRUE;
