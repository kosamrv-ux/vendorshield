.PHONY: dev stop build test test-backend test-front lint migrate migrate-down seed air clean help

# Default target
.DEFAULT_GOAL := help

# ── Colors ────────────────────────────────────────────────────────────────────
CYAN  := \033[36m
RESET := \033[0m

# ── Variables ─────────────────────────────────────────────────────────────────
COMPOSE := docker compose
GO      := go
GODIR   := ./backend
FEDIR   := ./frontend

## dev: Start all Docker services in dev mode (with hot-reload)
dev:
	@echo "$(CYAN)Starting VendorShield dev stack...$(RESET)"
	$(COMPOSE) up --build -d
	@echo "$(CYAN)Services started. API: http://localhost:8080 | UI: http://localhost:5173$(RESET)"

## stop: Stop all Docker services
stop:
	@echo "$(CYAN)Stopping services...$(RESET)"
	$(COMPOSE) down

## build: Build production Docker images
build:
	@echo "$(CYAN)Building production images...$(RESET)"
	$(COMPOSE) build

## logs: Tail logs from all services (or pass SERVICE=api to filter)
logs:
	$(COMPOSE) logs -f $(SERVICE)

## migrate: Run all pending PostgreSQL and ClickHouse migrations (up)
migrate:
	@echo "$(CYAN)Running PostgreSQL migrations...$(RESET)"
	$(COMPOSE) exec api sh -c "migrate -path /app/migrations/postgres -database \"$$DATABASE_URL\" up"
	@echo "$(CYAN)Running ClickHouse migrations...$(RESET)"
	$(COMPOSE) exec api sh -c "migrate -path /app/migrations/clickhouse -database \"$$CLICKHOUSE_DSN\" up"

## migrate-down: Roll back the last migration
migrate-down:
	@echo "$(CYAN)Rolling back last PostgreSQL migration...$(RESET)"
	$(COMPOSE) exec api sh -c "migrate -path /app/migrations/postgres -database \"$$DATABASE_URL\" down 1"

## seed: Populate the database with development fixtures
seed:
	@echo "$(CYAN)Seeding development data...$(RESET)"
	bash scripts/seed.sh

## test: Run the full test suite (backend + frontend)
test: test-backend test-front

## test-backend: Run Go tests with race detector and coverage report
test-backend:
	@echo "$(CYAN)Running backend tests...$(RESET)"
	cd $(GODIR) && $(GO) test -race -coverprofile=coverage.out -covermode=atomic ./...
	cd $(GODIR) && $(GO) tool cover -html=coverage.out -o coverage.html
	@echo "$(CYAN)Coverage report: backend/coverage.html$(RESET)"

## test-front: Run Vitest unit tests
test-front:
	@echo "$(CYAN)Running frontend tests...$(RESET)"
	cd $(FEDIR) && npm run test

## lint: Run all linters (golangci-lint + ESLint + ruff)
lint: lint-backend lint-front lint-crawlers

## lint-backend: Run golangci-lint on the Go backend
lint-backend:
	@echo "$(CYAN)Linting backend...$(RESET)"
	cd $(GODIR) && golangci-lint run ./...

## lint-front: Run ESLint on the React frontend
lint-front:
	@echo "$(CYAN)Linting frontend...$(RESET)"
	cd $(FEDIR) && npm run lint

## lint-crawlers: Run ruff on Python crawlers
lint-crawlers:
	@echo "$(CYAN)Linting crawlers...$(RESET)"
	cd crawlers && ruff check . && black --check .

## air: Run the API server locally with Air hot-reload (no Docker)
air:
	@echo "$(CYAN)Starting API with Air hot-reload...$(RESET)"
	cd $(GODIR) && air

## ps: Show running Docker service status
ps:
	$(COMPOSE) ps

## clean: Remove all containers, volumes, and build caches
clean:
	@echo "$(CYAN)Removing containers and volumes...$(RESET)"
	$(COMPOSE) down -v --remove-orphans
	cd $(GODIR) && $(GO) clean -cache
	@echo "$(CYAN)Clean complete.$(RESET)"

## help: Show this help message
help:
	@echo "VendorShield — available make targets:"
	@echo ""
	@grep -E '^## ' Makefile | sed 's/## /  /' | column -t -s ':'
