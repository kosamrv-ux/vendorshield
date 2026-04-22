-- Migration 000010: Add webhook subscriptions and delivery log tables
--
-- VendorShield needs to push risk events to customer systems (Slack, PagerDuty,
-- SIEM, custom HTTP endpoints). Rather than tightly coupling delivery logic to
-- alert processing, we use an outbox pattern:
--   1. A webhook_subscriptions table records customer endpoints + event filters.
--   2. A webhook_deliveries table acts as the outbox — each alert event fans out
--      to one row per matching subscription.
--   3. A background worker reads pending deliveries, POSTs to the endpoint, and
--      records the result with exponential backoff on failure.

CREATE TABLE IF NOT EXISTS webhook_subscriptions (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id        UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    name          TEXT NOT NULL,
    url           TEXT NOT NULL,
    secret        TEXT NOT NULL,           -- HMAC-SHA256 signing secret (encrypted at rest)
    events        TEXT[] NOT NULL,         -- e.g. {'risk_score_changed', 'cve_detected'}
    is_active     BOOLEAN NOT NULL DEFAULT TRUE,
    created_by    UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS webhook_deliveries (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    subscription_id   UUID NOT NULL REFERENCES webhook_subscriptions(id) ON DELETE CASCADE,
    org_id            UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    event_type        TEXT NOT NULL,
    payload           JSONB NOT NULL,
    status            TEXT NOT NULL DEFAULT 'pending'
                          CHECK (status IN ('pending', 'delivered', 'failed', 'retrying')),
    attempt_count     INT NOT NULL DEFAULT 0,
    next_attempt_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_attempt_at   TIMESTAMPTZ,
    last_status_code  INT,
    last_error        TEXT,
    delivered_at      TIMESTAMPTZ,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Indexes for the delivery worker polling query
CREATE INDEX IF NOT EXISTS idx_webhook_deliveries_pending
    ON webhook_deliveries (next_attempt_at ASC)
    WHERE status IN ('pending', 'retrying');

CREATE INDEX IF NOT EXISTS idx_webhook_deliveries_org
    ON webhook_deliveries (org_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_webhook_subscriptions_org
    ON webhook_subscriptions (org_id, is_active);

COMMENT ON TABLE webhook_subscriptions IS
    'Customer HTTP endpoints subscribed to VendorShield risk events.';

COMMENT ON TABLE webhook_deliveries IS
    'Outbox table for webhook delivery. Worker reads pending rows, delivers, '
    'and updates status with backoff on failure (2s, 4s, 8s … 1h cap, 10 attempts max).';
