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
- Read replica support for ClickHouse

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
