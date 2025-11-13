-- Migration: 000003 Create alert policies, alert events, and breach events

-- ── Alert Policies ─────────────────────────────────────────────────────────
-- Policies define the conditions under which alerts are triggered.
-- A policy with vendor_id IS NULL applies to ALL vendors (global policy).
CREATE TABLE alert_policies (
  id              UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
  -- NULL = global policy; non-null = vendor-specific override
  vendor_id       UUID        REFERENCES vendors(id) ON DELETE CASCADE,
  name            TEXT        NOT NULL,
  policy_type     TEXT        NOT NULL,
  metric          TEXT        NOT NULL,
  -- For threshold/delta types: the value to compare against
  threshold_value NUMERIC(8, 3),
  -- For delta type: the time window over which to measure change (stored as seconds)
  delta_window_seconds BIGINT,
  -- JSONB array of delivery channels: [{type,webhook_url,...}]
  channels        JSONB       NOT NULL DEFAULT '[]',
  is_enabled      BOOLEAN     NOT NULL DEFAULT TRUE,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),

  CONSTRAINT alert_policies_type_valid CHECK (
    policy_type IN ('threshold', 'delta', 'first_occurrence')
  ),
  CONSTRAINT alert_policies_metric_valid CHECK (
    metric IN ('risk_score', 'cve_critical', 'cve_high', 'ssl_expiry_days', 'breach')
  ),
  CONSTRAINT alert_policies_name_nonempty CHECK (char_length(name) > 0),
  -- threshold and delta types must have a threshold_value
  CONSTRAINT alert_policies_threshold_required CHECK (
    policy_type = 'first_occurrence' OR threshold_value IS NOT NULL
  )
);

CREATE INDEX idx_alert_policies_vendor  ON alert_policies (vendor_id) WHERE vendor_id IS NOT NULL;
CREATE INDEX idx_alert_policies_enabled ON alert_policies (is_enabled) WHERE is_enabled = TRUE;
CREATE INDEX idx_alert_policies_global  ON alert_policies (policy_type) WHERE vendor_id IS NULL;

CREATE TRIGGER alert_policies_set_updated_at
  BEFORE UPDATE ON alert_policies
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- ── Alert Events ───────────────────────────────────────────────────────────
-- Individual alert instances triggered by policy evaluation.
CREATE TABLE alerts (
  id                UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
  vendor_id         UUID        NOT NULL REFERENCES vendors(id) ON DELETE CASCADE,
  policy_id         UUID        NOT NULL REFERENCES alert_policies(id) ON DELETE CASCADE,
  severity          TEXT        NOT NULL,
  status            TEXT        NOT NULL DEFAULT 'open',
  title             TEXT        NOT NULL,
  message           TEXT        NOT NULL,
  -- The metric value that triggered this alert (e.g., score=87.5, ssl_days=12)
  trigger_value     NUMERIC(8, 3),
  acknowledged_at   TIMESTAMPTZ,
  acknowledged_by   UUID        REFERENCES users(id),
  ack_note          TEXT,
  resolved_at       TIMESTAMPTZ,
  created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),

  CONSTRAINT alerts_severity_valid CHECK (severity IN ('critical', 'high', 'medium', 'low')),
  CONSTRAINT alerts_status_valid   CHECK (status   IN ('open', 'acknowledged', 'resolved')),
  -- Acknowledged alerts must have an acknowledged_by user
  CONSTRAINT alerts_ack_user_required CHECK (
    acknowledged_at IS NULL OR acknowledged_by IS NOT NULL
  )
);

CREATE INDEX idx_alerts_vendor_status ON alerts (vendor_id, status, created_at DESC);
CREATE INDEX idx_alerts_open          ON alerts (created_at DESC) WHERE status = 'open';
CREATE INDEX idx_alerts_policy        ON alerts (policy_id);

-- ── Breach Events ──────────────────────────────────────────────────────────
CREATE TABLE breach_events (
  id              UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
  vendor_id       UUID        NOT NULL REFERENCES vendors(id) ON DELETE CASCADE,
  source_url      TEXT        NOT NULL,
  breach_date     DATE,
  disclosed_at    TIMESTAMPTZ NOT NULL,
  record_count    BIGINT,
  data_types      TEXT[]      NOT NULL DEFAULT '{}',
  severity        TEXT        NOT NULL,
  raw_summary     TEXT,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),

  CONSTRAINT breach_events_severity_valid CHECK (severity IN ('low', 'medium', 'high', 'critical')),
  CONSTRAINT breach_events_source_nonempty CHECK (char_length(source_url) > 0)
);

CREATE INDEX idx_breach_events_vendor     ON breach_events (vendor_id, disclosed_at DESC);
CREATE INDEX idx_breach_events_disclosed  ON breach_events (disclosed_at DESC);
CREATE INDEX idx_breach_events_severity   ON breach_events (severity);

COMMENT ON TABLE alert_policies IS 'Rules defining when alerts are triggered; NULL vendor_id = global';
COMMENT ON TABLE alerts          IS 'Individual alert events triggered by policy evaluation';
COMMENT ON TABLE breach_events   IS 'Known data breach disclosures associated with vendors';
COMMENT ON COLUMN alerts.trigger_value IS 'The metric value that caused this alert to fire';
