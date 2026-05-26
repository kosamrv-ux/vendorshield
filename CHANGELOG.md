# Changelog

All notable changes to VendorShield are documented here.
Format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

---

## [1.0.0] - 2026-06-14 — Enterprise & Ship

### Enterprise Features
- Multi-tenancy: organization/workspace isolation with org_id scoping on all resources
- Schema migrations 000009–000011: organizations, webhook_subscriptions, api_keys tables
- SSO stub: Google Workspace OAuth2 (functional), Okta SAML (planned v1.1)
- Webhook delivery system: outbox-based fan-out with HMAC-SHA256 signing, exponential backoff
- API key management: create/rotate/revoke scoped machine credentials (bcrypt hash storage)
- Audit log viewer: paginated query endpoint + CSV export for enterprise compliance
- Organization settings page: React UI for API keys, webhooks, SSO, and plan info

### API
- `/api/v2/` namespace: data-envelope responses, flattened risk fields, cursor pagination
- OpenAPI 3.0 spec (`docs/api/openapi.yaml`) covering all v1 and v2 endpoints
- v1→v2 migration guide (`docs/api/MIGRATION_v1_to_v2.md`)
- RFC 7807 Problem Details error format in v2 endpoints

### Integrations
- PagerDuty Events API v2: trigger/resolve incidents with dedup key per vendor+policy
- Slack Incoming Webhooks: Block Kit risk cards with severity colors and resolve notifications
- NVD Incoming Webhook: real-time CVE change events (sub-minute latency vs 5-minute poll)
- API key authentication middleware: `vs_`-prefixed Bearer tokens for M2M integrations
- NVD crawler v2: migrated from retired legacy feeds to REST API v2.0 (startIndex pagination)

### Bug Fixes
- Empty ClickHouse results returned JSON null instead of `[]` (client parse errors)
- Vendor search with non-UTF-8 query string caused silent panic on some encodings
- Audit log timestamps inconsistent between staging (UTC) and local dev (America/Chicago)
- Rate-limited responses missing `Retry-After` header (caused client retry storms)
- Vendor queries missing `org_id` filter after multi-tenancy migration (data isolation risk)
- `RiskScoreBadge` null score crash in Safari 17 (`toFixed` on null)
- AlertsPage: mobile layout badge overlap, dark mode contrast, dismiss animation jump
- Portfolio summary division by zero for new orgs with 0 vendors
- Score history timezone bug: `time.Now()` captured at init instead of request time
- Breach score overflow > 100 when multiple high-severity breaches combined
- SSL score: wildcard cert matching too permissive (multi-level subdomain false positives)
- SSL score: only leaf cert expiry checked; intermediate CA near-expiry now included
- NVD crawler silently returning empty results since NVD retired legacy feeds (Dec 2023)
- Score worker goroutine accumulation and PostgreSQL connection pool exhaustion under load

### Performance
- Redis score cache with batch ClickHouse lookup: vendor list P99 38ms → 12ms
- Score cache invalidation after recomputation (no stale scores served)
- Score worker semaphore (cap=10) prevents runaway goroutine growth

### Documentation
- `docs/adrs/ADR-008-multitenancy-design.md`: shared-schema multi-tenancy decision
- `docs/adrs/ADR-006.md`: final architecture decision record for Enterprise phase
- `docs/CONTRIBUTING.md`: contribution guide
- `README.md`: production deployment notes
- `CHANGELOG.md`: complete version history

---

## [0.4.0] - 2026-04-17 — Scale & Security

### Performance
- Redis cache layer for vendor list (30 s TTL), by-ID (60 s), and portfolio stats (2 min)
- Fix N+1 query in vendor list score loading — batch ClickHouse query reduces P99 640 ms → 38 ms
- Missing PostgreSQL indexes on alert_events, alert_policies, vendors (tier, active domain)
- Vendor list P99: 85 ms → 9 ms; Alert list P99: 340 ms → 18 ms (measured in staging at 50 req/s)
- VendorCacheService decorator wraps VendorService with read-through cache + prefix invalidation
- Bounded WorkerPool with configurable concurrency (default 5), exponential backoff (2 s base, 5 min cap), and dead-letter queue
- Pagination helpers with cursor support, MaxPerPage=100 hard cap, ParseTimeRange with RFC3339 hints

### Infrastructure
- ECS Fargate service Terraform module (ALB, rolling deployment, circuit breaker, CPU/memory auto-scaling)
- GitHub Actions deploy workflow: build → Trivy CVE scan → staging → production with smoke test and rollback
- ECS task definition JSON for API (read-only rootfs, SSM secrets) and score worker
- Disaster Recovery runbook: per-component RTO/RPO, automated restore scripts for all failure domains

### Security
- HTTP security headers middleware: HSTS (1 year), CSP (default-src 'none', API-only), X-Content-Type-Options, X-Frame-Options, Permissions-Policy
- Environment-specific CORS: production locks to single origin; staging adds Vercel PR preview glob
- Input validation library: URL/domain/slug/email/UUID validators, SanitizeSearchQuery (LIKE wildcard escaping)
- Tiered rate limiting: unauthenticated 60/min, analyst 120/min+burst, admin writes 30/min, ingest 1000/min, export 5/min
- HMAC-SHA256 ingest endpoint — replace timing-vulnerable string comparison with subtle.ConstantTimeCompare and 5-minute replay window
- Secrets rotation strategy with JWTKeySet (15-min overlap), RotatingSecret SSM hot-reload
- Audit log table (migration 000007) and AuditHTTP middleware writing structured JSON events
- Request ID injection (X-Request-ID) with log-injection prevention, per-endpoint timeout middleware

### Refactoring
- ScanDispatcher service decouples ingest routing from HTTP handler
- Denormalized risk columns on vendors table (migration 000008): last_risk_score, last_scored_at, risk_tier (generated)
- ADR-007: ClickHouse HA strategy — incremental EC2 hardening now, Cloud migration Q2 2026

---

## [0.3.0] - 2026-03-14 — Observability & Testing

### Observability
- Prometheus metrics endpoint (/metrics): request latency histograms, score computation duration, cache hit rates
- Structured JSON logging (zap) with correlation ID propagation
- Health and readiness endpoints with component-level checks

### Testing
- Unit test coverage: score engine, alert service, ingest service
- Integration test suite with testcontainers (PostgreSQL + ClickHouse)
- k6 soak test (2-hour, 200 VU) for memory leak and connection pool detection

---

## [0.2.0] - 2026-02-07 — Scoring Engine

### Features
- Composite risk score (0–100): weighted CVE, SSL, DNS, and breach sub-scores
- Score history storage in ClickHouse (time-series)
- Alert policy evaluation: threshold and delta-change triggers
- Score explanation endpoint (/scores/{id}/explain)
- ADR-005: Scoring engine design decision (weighted composite with exponential decay)

---

## [0.1.0] - 2026-01-10 — Foundation

### Features
- Vendor CRUD (Go + Chi + PostgreSQL)
- JWT authentication with refresh tokens
- CVE scanning via NVD API (polling)
- SSL certificate monitoring
- DNS change detection
- Breach event ingestion endpoint
- React 18 + TypeScript + Vite frontend
- ClickHouse 24 for time-series storage
- Docker Compose for local development
- Makefile with lint, test, build, migrate targets
