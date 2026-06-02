# VendorShield

![CI](https://github.com/kosamrv-ux/vendorshield/workflows/CI/badge.svg)
![Go](https://img.shields.io/badge/Go-1.22-00ADD8?logo=go)
![React](https://img.shields.io/badge/React-18-61DAFB?logo=react)
![ClickHouse](https://img.shields.io/badge/ClickHouse-24-FFCC01?logo=clickhouse)
![License](https://img.shields.io/badge/license-MIT-green)

**VendorShield** is a cybersecurity vendor risk monitoring and scoring platform. It continuously tracks your third-party software vendors for CVE disclosures, DNS anomalies, SSL certificate health, and known data breaches — then aggregates those signals into a real-time risk score with configurable alerting.

---

## Features

- **CVE Monitoring** — polls the NVD API for new CVEs matching vendor product names; enriches with CVSS severity and exploit availability
- **DNS Surveillance** — detects nameserver changes, MX record mutations, and subdomain takeover indicators on a configurable schedule
- **SSL Certificate Tracking** — alerts on expiring certs, weak cipher suites, certificate mis-issuance, and chain errors
- **Breach Intelligence** — ingests breach disclosures from curated feeds and correlates them against your vendor list
- **Risk Scoring Engine** — composite risk score (0–100) per vendor, updated on every scan cycle; breakdown by CVE, DNS, SSL, and breach sub-scores
- **Alert Policies** — rule-based alert policies (threshold, delta, first-occurrence) with Slack / PagerDuty / email delivery
- **Historical Trending** — ClickHouse-backed time-series storage for score history and scan result analytics

---

## Architecture

```
┌─────────────────────────────────────────────────────────────────┐
│                        VendorShield                              │
│                                                                  │
│  ┌──────────────┐     ┌───────────────────────────────────────┐ │
│  │   React UI   │────▶│          Go API (Chi)                 │ │
│  │  (Vite/TS)   │     │  /api/v1/vendors   /api/v1/scores     │ │
│  └──────────────┘     │  /api/v1/alerts    /api/v1/scans      │ │
│                        └──────────────┬────────────────────────┘ │
│                                        │                          │
│              ┌─────────────────────────┼────────────────┐        │
│              │                         │                │        │
│        ┌─────▼──────┐         ┌────────▼──────┐  ┌─────▼─────┐ │
│        │ ClickHouse │         │     Redis     │  │  Postgres  │ │
│        │ (analytics)│         │   (cache /    │  │  (config / │ │
│        │            │         │    queues)    │  │   vendors) │ │
│        └────────────┘         └───────────────┘  └───────────┘ │
│                                                                  │
│  ┌──────────────────────────────────────────────────────────┐   │
│  │            AWS Lambda Crawlers (Python 3.11)              │   │
│  │  ┌──────────┐  ┌──────────┐  ┌──────────┐  ┌─────────┐ │   │
│  │  │ NVD CVE  │  │   DNS    │  │   SSL    │  │ Breach  │ │   │
│  │  │  Poller  │  │ Monitor  │  │ Checker  │  │  Feed   │ │   │
│  │  └──────────┘  └──────────┘  └──────────┘  └─────────┘ │   │
│  └──────────────────────────────────────────────────────────┘   │
│              Triggered by EventBridge on configurable schedule    │
└─────────────────────────────────────────────────────────────────┘
```

---

## Local Development

### Prerequisites

- Docker 24+ and Docker Compose V2
- Go 1.22+
- Node 20+ (for frontend)
- Python 3.11+ (for crawlers, optional locally)
- `make`

### Quick Start

```bash
# 1. Clone the repo
git clone https://github.com/kosamrv-ux/vendorshield.git
cd vendorshield

# 2. Copy and edit env file
cp .env.example .env
# Edit .env — at minimum set NVD_API_KEY

# 3. Start all services via Docker Compose
make dev

# 4. Run database migrations
make migrate

# 5. Seed development data
make seed

# 6. Open the UI
open http://localhost:5173

# 7. API is available at
open http://localhost:8080/api/v1
```

### Docker Compose Services

| Service       | Port  | Description                          |
|---------------|-------|--------------------------------------|
| `api`         | 8080  | Go API server (with Air hot-reload)  |
| `frontend`    | 5173  | Vite dev server                      |
| `clickhouse`  | 8123  | ClickHouse HTTP interface            |
| `clickhouse`  | 9000  | ClickHouse native protocol           |
| `redis`       | 6379  | Redis (cache + job queues)           |
| `postgres`    | 5432  | PostgreSQL (vendor config store)     |

---

## Environment Variables

See [`.env.example`](.env.example) for a fully commented reference. Key variables:

| Variable             | Default              | Description                                  |
|----------------------|----------------------|----------------------------------------------|
| `NVD_API_KEY`        | —                    | **Required.** NVD API v2 key (free at nvd.nist.gov) |
| `DATABASE_URL`       | `postgres://...`     | PostgreSQL DSN                               |
| `CLICKHOUSE_DSN`     | `clickhouse://...`   | ClickHouse connection string                 |
| `REDIS_URL`          | `redis://localhost:6379` | Redis connection                         |
| `API_SECRET`         | —                    | JWT signing secret (min 32 chars)            |
| `SLACK_WEBHOOK_URL`  | —                    | Optional Slack alert webhook                 |
| `PAGERDUTY_KEY`      | —                    | Optional PagerDuty routing key               |

---

## Makefile Commands

```
make dev          Start all Docker services in dev mode (with hot-reload)
make stop         Stop all Docker services
make migrate      Run pending database migrations (up)
make migrate-down Roll back the last migration
make seed         Populate the database with development fixtures
make test         Run the full test suite (backend + frontend)
make test-backend Run Go tests with race detector and coverage
make test-front   Run Vitest unit tests
make lint         Run golangci-lint (backend) and ESLint (frontend)
make build        Build production Docker images
make air          Run the API server with Air hot-reload (no Docker)
```

---

## API Overview

All endpoints are prefixed with `/api/v1`. Authentication uses JWT Bearer tokens obtained from `POST /api/v1/auth/login`.

```
POST   /api/v1/auth/login           Obtain JWT
GET    /api/v1/vendors              List monitored vendors (paginated)
POST   /api/v1/vendors              Register a new vendor
GET    /api/v1/vendors/:id          Get vendor detail
PUT    /api/v1/vendors/:id          Update vendor metadata
DELETE /api/v1/vendors/:id          Remove vendor from monitoring

GET    /api/v1/vendors/:id/score    Current risk score + breakdown
GET    /api/v1/vendors/:id/history  Score history (time-range params)
GET    /api/v1/vendors/:id/scans    Paginated scan results

GET    /api/v1/cves                 Query CVE records (vendor, severity, date)
GET    /api/v1/alerts               List active alerts (filter by vendor, status)
GET    /api/v1/alerts/policies      List alert policies
POST   /api/v1/alerts/:id/acknowledge  Acknowledge an alert

POST   /api/v1/ingest               Ingest scan result (HMAC-signed, crawler-only)

GET    /api/v1/health               Health check (liveness)
GET    /api/v1/ready                Readiness check (all deps)
```

---

## Project Structure

```
vendorshield/
├── backend/                 Go API service
│   ├── cmd/api/             main.go — entry point
│   ├── internal/
│   │   ├── handler/         HTTP handlers (Chi)
│   │   ├── service/         Business logic layer
│   │   ├── repository/      Data access (Postgres + ClickHouse)
│   │   ├── domain/          Domain models and types
│   │   └── middleware/      Auth, logging, rate-limiting
│   ├── migrations/          golang-migrate SQL files
│   └── config/              Viper configuration loader
├── frontend/                React + TypeScript SPA
│   ├── src/
│   │   ├── api/             Typed API client (Axios)
│   │   ├── components/      Reusable UI components
│   │   ├── pages/           Route-level page components
│   │   └── hooks/           Custom React hooks
│   └── public/
├── crawlers/                Python Lambda crawlers
│   ├── nvd/                 NVD CVE poller
│   ├── dns/                 DNS change monitor
│   ├── ssl/                 SSL certificate checker
│   └── breach/              Breach disclosure feed
├── infra/
│   └── terraform/           AWS infrastructure (VPC, RDS, ECS, Lambda)
├── docs/
│   ├── adrs/                Architecture Decision Records
│   ├── rfcs/                Design RFCs
│   └── DEPLOYMENT.md        Production deployment guide
├── scripts/                 Dev setup and seed scripts
├── .github/workflows/       CI pipeline
├── docker-compose.yml
├── Makefile
└── .env.example
```

---

## Enterprise Features (v1.0)

- **Multi-tenancy** — organization-scoped data isolation; each tenant's vendors, alerts, and audit logs are logically separated
- **SSO** — Google Workspace OAuth2 (Okta SAML planned v1.1)
- **API Keys** — scoped machine credentials for CI/CD and integrations (create/rotate/revoke)
- **Webhooks** — register HTTP endpoints to receive real-time risk events with HMAC-SHA256 signing
- **Audit Log** — complete audit trail of all mutating operations; CSV export for compliance

## Production Deployment

See [docs/DEPLOYMENT.md](docs/DEPLOYMENT.md) for the full production guide.

**Quick reference:**

```bash
# Build production images
make build

# Run database migrations
make migrate

# Set required environment variables (see .env.example):
# DATABASE_URL, CLICKHOUSE_DSN, REDIS_URL, API_SECRET, NVD_API_KEY
```

**Infrastructure:** AWS ECS Fargate (API + score worker), RDS PostgreSQL 15,
EC2 ClickHouse 24 (t3.large), ElastiCache Redis 7. Terraform modules in `infra/terraform/`.

**CI/CD:** GitHub Actions workflow in `.github/workflows/` runs:
build → Trivy CVE scan → staging deploy → smoke test → production deploy.

**Health endpoints:**
- `GET /health` — liveness probe (always returns 200 if process is alive)
- `GET /ready` — readiness probe (checks PostgreSQL, ClickHouse, Redis connectivity)

---

## Contributing

See [docs/CONTRIBUTING.md](docs/CONTRIBUTING.md) for the full contribution guide.

**Quick start:**
1. Fork the repository and create a feature branch: `git checkout -b feat/your-feature`
2. Follow the commit convention: `type(scope): description` (e.g., `feat(api): add vendor bulk import`)
3. Run `make lint` and `make test` before opening a PR — the CI will enforce this
4. Open a pull request against `main`; 2 approvals required

### Code Style

- **Go**: `gofmt` + `golangci-lint` with the config in `.golangci.yml`
- **TypeScript**: ESLint with flat config (config in `frontend/eslint.config.js`)
- **Python**: `ruff` + `black` (config in `crawlers/pyproject.toml`)
- **SQL migrations**: lowercase keywords, snake_case identifiers, explicit column types

---

## License

MIT © 2025 Kostiantyn Amurov
