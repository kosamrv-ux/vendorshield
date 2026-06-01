# Contributing to VendorShield

Thank you for contributing. This guide covers the development workflow, coding
standards, and submission process.

---

## Table of Contents

1. [Development Environment](#development-environment)
2. [Project Structure](#project-structure)
3. [Working on the Backend (Go)](#working-on-the-backend-go)
4. [Working on the Frontend (React/TypeScript)](#working-on-the-frontend)
5. [Working on Crawlers (Python)](#working-on-crawlers)
6. [Database Migrations](#database-migrations)
7. [Testing](#testing)
8. [Commit Message Conventions](#commit-message-conventions)
9. [Pull Request Process](#pull-request-process)
10. [Architecture Decision Records](#architecture-decision-records)

---

## Development Environment

**Requirements:**
- Go 1.22+
- Node.js 20+ (for frontend)
- Python 3.11+ (for crawlers)
- Docker + Docker Compose

**Setup:**

```bash
# Clone the repository
git clone https://github.com/kosamrv-ux/vendorshield.git
cd vendorshield

# Start all services (PostgreSQL, ClickHouse, Redis)
docker compose up -d

# Run database migrations
make migrate-up

# Start the backend
make run-api

# Start the frontend (separate terminal)
cd frontend && npm install && npm run dev
```

Environment variables are documented in `.env.example`. Copy it to `.env`:
```bash
cp .env.example .env
```

---

## Project Structure

```
vendorshield/
├── backend/
│   ├── cmd/api/          — API server entry point (main.go, wire.go)
│   ├── config/           — Configuration loading
│   ├── internal/
│   │   ├── domain/       — Core business types (no external dependencies)
│   │   ├── handler/      — HTTP handlers (one file per resource)
│   │   │   └── v2/       — API v2 handlers
│   │   ├── middleware/   — HTTP middleware chain
│   │   ├── repository/   — Data access layer (PostgreSQL + ClickHouse)
│   │   ├── service/      — Business logic
│   │   └── worker/       — Background job workers
│   └── migrations/
│       ├── postgres/     — PostgreSQL migrations (golang-migrate)
│       └── clickhouse/   — ClickHouse migrations
├── crawlers/             — Python data collection scripts
├── docs/
│   ├── adrs/             — Architecture Decision Records
│   ├── api/              — OpenAPI spec and migration guides
│   └── *.md              — Architecture, deployment, security docs
├── frontend/src/
│   ├── api/              — API client functions
│   ├── components/       — Shared UI components
│   ├── contexts/         — React context providers
│   ├── hooks/            — Custom React hooks
│   └── pages/            — Page-level components
├── infra/                — Terraform infrastructure code
└── tests/                — Integration and load tests
```

---

## Working on the Backend (Go)

### Code organization

- Each HTTP resource has its own handler file (`vendor_handler.go`, `alert_handler.go`)
- Service interfaces are defined in the handler file that uses them — not in the service package
- Domain types in `internal/domain/` must not import any other internal package
- Repository functions must accept `context.Context` as the first parameter

### Adding a new endpoint

1. Add the domain type to `internal/domain/` if needed
2. Add the repository method to the appropriate `internal/repository/*.go` file
3. Add the service method to `internal/service/*.go`
4. Add the handler in `internal/handler/<resource>_handler.go`
5. Register the route in `cmd/api/main.go`
6. Add a test in `internal/handler/<resource>_handler_test.go`

### Linting and formatting

```bash
make lint   # runs golangci-lint
make fmt    # runs gofmt
```

The project uses `golangci-lint` with the configuration in `.golangci.yml`.
PRs must pass lint before merge.

---

## Working on the Frontend

```bash
cd frontend
npm install
npm run dev      # development server
npm run test     # unit tests (vitest)
npm run build    # production build
npm run lint     # ESLint
```

### Conventions

- Component files use `.tsx` extension
- Styles use CSS Modules (`.module.css`) co-located with the component
- API calls go in `src/api/` — do not call `fetch` directly from components
- Use `useQuery`-style custom hooks in `src/hooks/` for data fetching

---

## Working on Crawlers

```bash
cd crawlers
python -m venv .venv
source .venv/bin/activate
pip install -r requirements.txt
python nvd_crawler_v2.py  # runs with environment variables
```

Set `NVD_API_KEY` for production rate limits (50 req/10s vs 5 req/10s without key).

---

## Database Migrations

VendorShield uses `golang-migrate` for PostgreSQL migrations and manual SQL
for ClickHouse (no migration tool supports CH well).

```bash
make migrate-up    # apply all pending migrations
make migrate-down  # roll back the last migration
make migrate-new NAME=add_something  # create a new migration pair
```

**Migration rules:**
- Every migration must have a `.up.sql` and `.down.sql`
- Never modify a committed migration file — create a new migration instead
- Add `CONCURRENTLY` to index creation where possible to avoid table locks
- Include a comment at the top explaining the business reason for the change

---

## Testing

```bash
make test           # all Go tests
make test-unit      # unit tests only (no external services)
make test-int       # integration tests (requires Docker)
make test-coverage  # coverage report
```

**Test requirements:**
- New services and handlers must have unit tests
- New repository methods must have integration tests using testcontainers
- Bug fixes must include a test that would have caught the bug

### Test organization

- Unit tests: `*_test.go` in the same package as the code under test
- Integration tests: `internal/repository/` (use testcontainers)
- Handler tests: use `httptest.NewRecorder()` with mocked service interfaces
- Load tests: `tests/k6/` (k6 scripts, run manually before major releases)

---

## Commit Message Conventions

We follow [Conventional Commits](https://www.conventionalcommits.org/):

```
<type>(<scope>): <short summary>

[optional body]
```

**Types:** `feat`, `fix`, `perf`, `refactor`, `test`, `docs`, `chore`, `ci`

**Scopes:** `api`, `frontend`, `scoring`, `worker`, `auth`, `webhooks`, `crawlers`,
`infra`, `docs`, `deps`

**Examples:**
```
feat(api): add v2 vendor list endpoint with cursor pagination
fix(scoring): fix SSL score false positive for wildcard certs
perf(cache): add Redis score cache reducing CH queries by 85%
docs(api): add OpenAPI 3.0 spec for all v1 and v2 endpoints
```

---

## Pull Request Process

1. Create a branch from `main`: `git checkout -b feat/your-feature`
2. Make your changes with appropriate tests
3. Ensure `make lint test` passes
4. Open a PR against `main` with:
   - Clear description of the change and why
   - Link to the issue if applicable
   - Screenshots for frontend changes
5. Two approvals required for merging
6. Squash merge to keep main history clean

---

## Architecture Decision Records

Significant architectural decisions are documented as ADRs in `docs/adrs/`.

When to write an ADR:
- Choosing between two or more non-trivial approaches
- Accepting a technical trade-off that should be documented
- Overriding a previous ADR decision

Use the template in `docs/adrs/ADR-000-template.md` (if it exists) or follow
the format of existing ADRs.
