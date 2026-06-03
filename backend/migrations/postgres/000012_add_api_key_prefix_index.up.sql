-- Migration 000012: Add covering index for API key prefix lookup
--
-- Context: API key authentication performs a SELECT by key_prefix to find
-- the candidate row before bcrypt verification. Under load (200+ API key
-- auth requests/second), this query was showing up as 3rd-highest in
-- pg_stat_statements by total_time.
--
-- The existing idx_api_keys_key_prefix index covers the key_prefix filter
-- but requires a heap fetch to retrieve key_hash and scopes. Adding a
-- covering index with INCLUDE eliminates the heap fetch for the auth query.
--
-- Expected improvement: ~0.4ms → ~0.1ms per auth lookup (index-only scan).
-- BCrypt verification still dominates at ~120ms; this is a rounding error
-- but removes unnecessary I/O under concurrent load.

CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_api_keys_auth_covering
    ON api_keys (key_prefix)
    INCLUDE (key_hash, scopes, org_id, expires_at, is_active)
    WHERE is_active = TRUE;

-- Drop the old non-covering index to avoid duplicate index maintenance overhead
DROP INDEX CONCURRENTLY IF EXISTS idx_api_keys_key_prefix;

COMMENT ON INDEX idx_api_keys_auth_covering IS
    'Covering index for API key authentication hot path. '
    'Eliminates heap fetch for key_hash + scopes lookup by key_prefix.';
