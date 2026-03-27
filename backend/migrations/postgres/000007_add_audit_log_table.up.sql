-- Migration 000007: Add audit_log table for compliance and incident investigation
-- Audit events from the AuditHTTP middleware are stored in PostgreSQL (not
-- ClickHouse) because they need strong consistency and are queried by compliance
-- tools that speak SQL, not ClickHouse dialect.

CREATE TABLE IF NOT EXISTS audit_log (
    id              UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    event_id        UUID        NOT NULL UNIQUE,
    timestamp       TIMESTAMPTZ NOT NULL DEFAULT now(),
    actor_user_id   UUID        REFERENCES users(id) ON DELETE SET NULL,
    actor_email     TEXT,
    actor_role      TEXT,
    actor_service   TEXT,
    action          TEXT        NOT NULL,   -- e.g. 'vendor.create', 'alert.acknowledge'
    resource_type   TEXT        NOT NULL,   -- e.g. 'vendor', 'alert', 'policy'
    resource_id     TEXT,
    resource_name   TEXT,
    outcome         TEXT        NOT NULL CHECK (outcome IN ('success', 'failure')),
    status_code     SMALLINT,
    request_id      TEXT,
    ip_address      INET,
    user_agent      TEXT,
    details         JSONB,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Index for compliance queries: "all actions by user X in date range"
CREATE INDEX idx_audit_log_actor_user_id
    ON audit_log (actor_user_id, timestamp DESC)
    WHERE actor_user_id IS NOT NULL;

-- Index for resource audit trail: "all changes to vendor Y"
CREATE INDEX idx_audit_log_resource
    ON audit_log (resource_type, resource_id, timestamp DESC)
    WHERE resource_id IS NOT NULL;

-- Index for action-type queries: "all vendor.delete events"
CREATE INDEX idx_audit_log_action_timestamp
    ON audit_log (action, timestamp DESC);

-- Index for recent events dashboard (last 24h)
CREATE INDEX idx_audit_log_timestamp
    ON audit_log (timestamp DESC);

-- GIN index for JSONB detail search (optional, for ad-hoc investigation)
CREATE INDEX idx_audit_log_details_gin
    ON audit_log USING GIN (details jsonb_path_ops);

-- Prevent direct deletion from application role (audit log is append-only).
-- Application role: vendorshield_app (has SELECT, INSERT on audit_log only)
-- Rotation and archival are handled by a separate DBA role.
REVOKE DELETE ON audit_log FROM vendorshield_app;
REVOKE UPDATE ON audit_log FROM vendorshield_app;

COMMENT ON TABLE audit_log IS
    'Append-only audit trail for all mutating API operations. '
    'Managed by AuditHTTP middleware. Application role has INSERT/SELECT only.';

COMMENT ON COLUMN audit_log.details IS
    'JSON bag of action-specific metadata. Schema varies by action type. '
    'Sensitive fields (passwords, tokens) must never appear here.';
