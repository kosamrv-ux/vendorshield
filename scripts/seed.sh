#!/usr/bin/env bash
# scripts/seed.sh — Populate the development database with realistic fixture data.
#
# Creates a set of representative vendors across all tiers, sample alert policies,
# and synthetic risk scores for UI development and manual testing.
#
# Usage: make seed (or) bash scripts/seed.sh
# Prerequisites: Docker services must be running (make dev)

set -euo pipefail

CYAN='\033[36m'
GREEN='\033[32m'
RESET='\033[0m'

info()    { echo -e "${CYAN}[seed]${RESET} $1"; }
success() { echo -e "${GREEN}[seed]${RESET} $1"; }

# Use DATABASE_URL from environment or fall back to local default
DB_URL="${DATABASE_URL:-postgres://vendorshield:vendorshield@localhost:5432/vendorshield?sslmode=disable}"
PSQL="psql $DB_URL"

# ── Verify connection ─────────────────────────────────────────────────────────
info "Connecting to database..."
$PSQL -c "SELECT version();" > /dev/null
success "Database connection OK"

# ── Clear existing seed data ──────────────────────────────────────────────────
info "Clearing existing seed data..."
$PSQL <<'SQL'
-- Delete in reverse FK order
DELETE FROM breach_events WHERE vendor_id IN (
  SELECT id FROM vendors WHERE slug LIKE 'seed-%'
);
DELETE FROM alerts WHERE vendor_id IN (
  SELECT id FROM vendors WHERE slug LIKE 'seed-%'
);
DELETE FROM alert_policies WHERE vendor_id IN (
  SELECT id FROM vendors WHERE slug LIKE 'seed-%'
);
DELETE FROM vendors WHERE slug LIKE 'seed-%';
SQL
success "Cleared existing seed vendors"

# ── Seed vendors ──────────────────────────────────────────────────────────────
info "Seeding vendors..."

$PSQL <<'SQL'
INSERT INTO vendors (name, slug, website_url, primary_domain, product_names, tier, tags, notes)
VALUES
  -- Tier 1 — Critical suppliers
  (
    'HashiCorp',
    'seed-hashicorp',
    'https://www.hashicorp.com',
    'hashicorp.com',
    ARRAY['Vault','Terraform','Consul','Nomad','Boundary'],
    1,
    ARRAY['infrastructure','iac','secrets-management'],
    'Primary infrastructure tooling provider. Vault is used for secrets management across all environments.'
  ),
  (
    'Datadog',
    'seed-datadog',
    'https://www.datadoghq.com',
    'datadoghq.com',
    ARRAY['Datadog','Datadog Agent','Datadog APM'],
    1,
    ARRAY['observability','monitoring','apm'],
    'Production APM and logging. Agent runs on all ECS tasks and EC2 instances.'
  ),
  (
    'Okta',
    'seed-okta',
    'https://www.okta.com',
    'okta.com',
    ARRAY['Okta','Okta Workforce','Okta Customer Identity'],
    1,
    ARRAY['identity','sso','mfa'],
    'Identity provider for employee SSO. Auth0 (Okta subsidiary) used for customer-facing apps.'
  ),

  -- Tier 2 — Important suppliers
  (
    'PagerDuty',
    'seed-pagerduty',
    'https://www.pagerduty.com',
    'pagerduty.com',
    ARRAY['PagerDuty'],
    2,
    ARRAY['alerting','on-call'],
    'On-call alerting platform. Receives alerts from VendorShield itself.'
  ),
  (
    'Twilio',
    'seed-twilio',
    'https://www.twilio.com',
    'twilio.com',
    ARRAY['Twilio','Twilio SendGrid','Twilio Flex'],
    2,
    ARRAY['communications','sms','email'],
    'Used for SMS notifications and SendGrid for transactional email.'
  ),
  (
    'Elastic',
    'seed-elastic',
    'https://www.elastic.co',
    'elastic.co',
    ARRAY['Elasticsearch','Kibana','Elastic APM','Elastic SIEM'],
    2,
    ARRAY['search','logging','siem'],
    'Log aggregation and SIEM capabilities for security event correlation.'
  ),
  (
    'Snyk',
    'seed-snyk',
    'https://snyk.io',
    'snyk.io',
    ARRAY['Snyk Open Source','Snyk Container','Snyk Code'],
    2,
    ARRAY['security','sca','container-scanning'],
    'Dependency vulnerability scanning integrated into CI pipeline.'
  ),

  -- Tier 3 — Standard vendors
  (
    'Atlassian',
    'seed-atlassian',
    'https://www.atlassian.com',
    'atlassian.com',
    ARRAY['Jira','Confluence','Bitbucket','Trello'],
    3,
    ARRAY['project-management','documentation'],
    NULL
  ),
  (
    'GitHub',
    'seed-github',
    'https://github.com',
    'github.com',
    ARRAY['GitHub','GitHub Actions','GitHub Packages','Dependabot'],
    3,
    ARRAY['source-control','ci','devtools'],
    NULL
  ),
  (
    'Stripe',
    'seed-stripe',
    'https://stripe.com',
    'stripe.com',
    ARRAY['Stripe','Stripe Connect','Stripe Billing'],
    3,
    ARRAY['payments','billing'],
    'Payment processing for subscription billing. PCI DSS Level 1 certified.'
  );
SQL

success "Seeded 10 vendors"

# ── Seed alert policies ───────────────────────────────────────────────────────
info "Seeding alert policies..."

$PSQL <<'SQL'
-- Global policy: alert on any critical CVE appearing for any vendor
INSERT INTO alert_policies (vendor_id, name, policy_type, metric, threshold_value, channels, is_enabled)
VALUES (
  NULL,
  'Global: Critical CVE First Occurrence',
  'first_occurrence',
  'cve_critical',
  NULL,
  '[{"type": "slack", "webhook_url": "https://hooks.slack.com/placeholder"}]'::jsonb,
  TRUE
);

-- Global policy: alert when any vendor's risk score exceeds 75
INSERT INTO alert_policies (vendor_id, name, policy_type, metric, threshold_value, channels, is_enabled)
VALUES (
  NULL,
  'Global: High Risk Score Threshold',
  'threshold',
  'risk_score',
  75.0,
  '[{"type": "slack", "webhook_url": "https://hooks.slack.com/placeholder"}]'::jsonb,
  TRUE
);

-- Tier-1 specific: alert HashiCorp if score exceeds 50 (lower threshold for critical vendors)
INSERT INTO alert_policies (vendor_id, name, policy_type, metric, threshold_value, channels, is_enabled)
SELECT
  v.id,
  'HashiCorp: Elevated Risk Alert',
  'threshold',
  'risk_score',
  50.0,
  '[{"type": "pagerduty", "routing_key": "placeholder_key"}]'::jsonb,
  TRUE
FROM vendors v WHERE v.slug = 'seed-hashicorp';

-- SSL expiry warning for all vendors
INSERT INTO alert_policies (vendor_id, name, policy_type, metric, threshold_value, channels, is_enabled)
VALUES (
  NULL,
  'Global: SSL Certificate Expiring Soon',
  'threshold',
  'ssl_expiry_days',
  30.0,
  '[{"type": "slack", "webhook_url": "https://hooks.slack.com/placeholder"}]'::jsonb,
  TRUE
);
SQL

success "Seeded 4 alert policies"

# ── Seed a breach event ───────────────────────────────────────────────────────
info "Seeding sample breach event..."

$PSQL <<'SQL'
INSERT INTO breach_events (vendor_id, source_url, breach_date, disclosed_at, record_count, data_types, severity, raw_summary)
SELECT
  v.id,
  'https://www.example-breach-disclosure.com/2025-sample',
  '2025-09-01',
  '2025-10-15T12:00:00Z',
  142000,
  ARRAY['email', 'hashed_password', 'api_key'],
  'high',
  'Sample breach event for development: a simulated credential exposure affecting API key data. Used for UI and alert policy testing only.'
FROM vendors v WHERE v.slug = 'seed-twilio';
SQL

success "Seeded sample breach event"

# ── Summary ───────────────────────────────────────────────────────────────────
echo ""
$PSQL -c "SELECT COUNT(*) AS vendor_count FROM vendors WHERE slug LIKE 'seed-%';"
$PSQL -c "SELECT COUNT(*) AS policy_count FROM alert_policies;"
echo ""
success "Seed complete. Open http://localhost:5173 to explore the data."
