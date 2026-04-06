# Changelog

All notable changes to VendorShield are documented here.
Format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

---

## [Unreleased]

### Planned
- PagerDuty alert channel delivery
- Email (AWS SES) alert channel delivery
- SSL/DNS sub-score full implementation (currently returns placeholder 0)
- Breach score integration from PostgreSQL breach_events table
- Vendor bulk import via CSV
- ClickHouse Cloud migration (ADR-007, Q2 2026)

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

### Testing
- k6 baseline load test: ramp/steady/spike scenarios, P99 thresholds per endpoint family
- k6 ingest stress test: HMAC-signed concurrent ingest with simultaneous analyst traffic
- Middleware unit tests: security headers, input validation, CORS origin glob, RotatingSecret

---

## [0.3.0] - 2025-12-26

### Added
- Breach disclosure crawler (`crawlers/breach/handler.py`) with HIBP Enterprise API and RSS/Atom feed polling
- `ScoreBreakdownChart` radar chart component integrated into Vendor Detail page
- `VendorCard` grid component for compact vendor list views
- `AlertsPage` with severity filter, acknowledge action, and 30-second auto-refresh
- Alert routes wired into Chi router: `GET /alerts`, `GET /alerts/policies`, `POST /alerts/{id}/acknowledge`
- Ingest route wired at `/api/v1/ingest` with HMAC-SHA256 authentication
- Terraform infrastructure for VPC, RDS PostgreSQL 16, ElastiCache Redis 7, ECR, ECS Fargate cluster
- Terraform Lambda functions and EventBridge schedules for all four crawlers
- Production deployment guide (`docs/DEPLOYMENT.md`)
- ESLint flat config for frontend (`eslint.config.js`)
- Unit tests: alert service, ingest service, VendorCard component

### Fixed
- `main.go` wires all services correctly: `alertRepo`, `userRepo`, `ingestSvc` with vendor repo
- Score sub-scores properly mapped to `RiskScore.Score` field in ClickHouse domain model

### Changed
- golangci-lint updated to Go 1.22, added `testifylint`, `godox`; tuned `dupl` threshold

---

## [0.2.0] - 2025-12-08

### Added
- Full Go REST API with Chi v5: vendor CRUD, score endpoints, auth, health/readiness
- JWT Bearer authentication with role-based access (viewer / analyst / admin)
- Redis-backed rate limiter with sliding window, standard rate limit headers
- ClickHouse migrations for `scan_results`, `cve_records`, `dns_records`, `ssl_certs`, `risk_scores`
- PostgreSQL migrations for `vendors`, `users`, `alert_policies`, `alerts`, `breach_events`
- Risk scoring engine with diminishing-returns CVE formula (`1 - e^(-count/k)`)
- Score caching in Redis (5-minute TTL) with cache-aside pattern
- Alert policy evaluation with threshold and first-occurrence conditions
- Slack webhook notification delivery for alerts
- `IngestHandler` with HMAC-SHA256 signature verification for crawler payloads
- Frontend: React 18 + TypeScript + Vite SPA
- Pages: Login, Dashboard (vendor list), Vendor Detail (score + 30-day history chart), Alerts
- Tanstack Query v5 for data fetching and cache invalidation
- Recharts LineChart for score history, RadarChart for sub-score breakdown
- Test suite: vendor service, score service, ingest handler, RiskScoreBadge component
- NVD CVE Lambda crawler with pagination and SSM-based vendor config
- SSL certificate checker Lambda (async, semaphore-limited)
- DNS change monitor Lambda with S3-backed change detection

### Changed
- Switched to two-database architecture: PostgreSQL for mutable config, ClickHouse for time-series

---

## [0.1.0] - 2025-11-21

### Added
- Repository initialization with `.gitignore`, `.editorconfig`, `.gitattributes`
- Architecture Decision Records: Go API (ADR-001), ClickHouse (ADR-002), Python crawlers (ADR-003)
- RFCs: database schema (RFC-001), API design (RFC-002)
- Docker Compose dev stack with postgres, clickhouse, redis, api (Air), frontend (Vite)
- Makefile with dev, test, migrate, seed, lint, build targets
- GitHub Actions CI: lint + test for backend, frontend, and crawlers; Docker build; security scan
- Go module (`go.mod`) with all production dependencies pinned
- Python crawler infrastructure: shared `lib/models.py` and `lib/ingest_client.py`
- Domain models: `Vendor`, `RiskScore`, `AlertPolicy`, `Alert`, `BreachEvent`, `User`
- Seed script with 10 realistic vendor fixtures across 3 tiers

[Unreleased]: https://github.com/kosamrv-ux/vendorshield/compare/v0.3.0...HEAD
[0.3.0]: https://github.com/kosamrv-ux/vendorshield/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/kosamrv-ux/vendorshield/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/kosamrv-ux/vendorshield/releases/tag/v0.1.0
