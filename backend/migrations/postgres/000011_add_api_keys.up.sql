-- Migration 000011: Add API keys table for machine-to-machine authentication
--
-- Enterprise customers need long-lived credentials for CI/CD pipelines and
-- monitoring integrations without involving user sessions. API keys are
-- separate from JWT access tokens:
--   - No expiry by default (set explicit expiry for compliance)
--   - Scoped to specific permissions (read-only vs read-write)
--   - Can be revoked individually without affecting other keys or users
--   - Key material is stored as bcrypt hash — the plaintext is returned once

CREATE TABLE IF NOT EXISTS api_keys (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id         UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    created_by     UUID REFERENCES users(id) ON DELETE SET NULL,
    name           TEXT NOT NULL,
    key_prefix     TEXT NOT NULL,                  -- first 8 chars of plaintext, for display
    key_hash       TEXT NOT NULL,                  -- bcrypt hash of full plaintext key
    scopes         TEXT[] NOT NULL DEFAULT '{}',   -- e.g. {'vendors:read', 'alerts:read'}
    last_used_at   TIMESTAMPTZ,
    expires_at     TIMESTAMPTZ,                    -- NULL = no expiry
    is_active      BOOLEAN NOT NULL DEFAULT TRUE,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    revoked_at     TIMESTAMPTZ,
    revoked_by     UUID REFERENCES users(id) ON DELETE SET NULL
);

CREATE INDEX IF NOT EXISTS idx_api_keys_org_id
    ON api_keys (org_id, is_active, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_api_keys_key_prefix
    ON api_keys (key_prefix)
    WHERE is_active = TRUE;

COMMENT ON TABLE api_keys IS
    'Machine-to-machine API credentials scoped to an organization. '
    'Key material is bcrypt-hashed; plaintext returned to caller once at creation. '
    'Use key_prefix for display; look up by prefix then verify hash on each request.';

COMMENT ON COLUMN api_keys.key_prefix IS
    'First 8 characters of the plaintext key, used for display and initial lookup. '
    'Format: vs_<prefix>_<random_suffix> where vs_ identifies VendorShield keys.';
