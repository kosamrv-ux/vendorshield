#!/usr/bin/env bash
# scripts/setup.sh — VendorShield development environment setup
#
# Installs all required tools for local development (without Docker).
# Run once after cloning the repository.
#
# Usage: bash scripts/setup.sh

set -euo pipefail

CYAN='\033[36m'
GREEN='\033[32m'
YELLOW='\033[33m'
RED='\033[31m'
RESET='\033[0m'

info()    { echo -e "${CYAN}[setup]${RESET} $1"; }
success() { echo -e "${GREEN}[setup]${RESET} $1"; }
warn()    { echo -e "${YELLOW}[setup]${RESET} $1"; }
error()   { echo -e "${RED}[setup]${RESET} $1" >&2; }

# ── Detect OS ────────────────────────────────────────────────────────────────

OS="$(uname -s)"
case "$OS" in
  Linux*)  PLATFORM="linux" ;;
  Darwin*) PLATFORM="macos" ;;
  *)       error "Unsupported OS: $OS"; exit 1 ;;
esac

info "Setting up VendorShield development environment on ${PLATFORM}..."

# ── Check prerequisites ──────────────────────────────────────────────────────

check_cmd() {
  if ! command -v "$1" &>/dev/null; then
    warn "$1 not found — please install it and re-run this script"
    return 1
  fi
  success "$1 found: $(command -v $1)"
  return 0
}

ALL_OK=true
for cmd in git docker go node npm python3; do
  check_cmd "$cmd" || ALL_OK=false
done

if [[ "$ALL_OK" != "true" ]]; then
  error "One or more prerequisites are missing. See README.md for installation instructions."
  exit 1
fi

# ── Check versions ───────────────────────────────────────────────────────────

GO_VERSION=$(go version | awk '{print $3}' | sed 's/go//')
NODE_VERSION=$(node --version | sed 's/v//')
PYTHON_VERSION=$(python3 --version | awk '{print $2}')

info "Go version:     ${GO_VERSION}"
info "Node version:   ${NODE_VERSION}"
info "Python version: ${PYTHON_VERSION}"

# ── Go tools ─────────────────────────────────────────────────────────────────

info "Installing Go development tools..."

go install github.com/air-verse/air@v1.61.1
success "Air hot-reload installed"

go install github.com/golangci/golangci-lint/cmd/golangci-lint@v1.61.0
success "golangci-lint installed"

# Install golang-migrate CLI
MIGRATE_VERSION="v4.17.1"
MIGRATE_BIN="${HOME}/.local/bin/migrate"
if ! command -v migrate &>/dev/null; then
  info "Installing golang-migrate ${MIGRATE_VERSION}..."
  ARCH="$(uname -m)"
  case "$ARCH" in
    x86_64)  ARCH_SUFFIX="amd64" ;;
    arm64|aarch64) ARCH_SUFFIX="arm64" ;;
    *) error "Unsupported arch: $ARCH"; exit 1 ;;
  esac
  MIGRATE_URL="https://github.com/golang-migrate/migrate/releases/download/${MIGRATE_VERSION}/migrate.${PLATFORM}-${ARCH_SUFFIX}.tar.gz"
  curl -sSL "$MIGRATE_URL" | tar xvz -C /tmp
  mkdir -p "${HOME}/.local/bin"
  mv /tmp/migrate "${MIGRATE_BIN}"
  chmod +x "${MIGRATE_BIN}"
  success "golang-migrate installed to ${MIGRATE_BIN}"
else
  success "golang-migrate already installed"
fi

# ── Backend dependencies ──────────────────────────────────────────────────────

info "Downloading Go module dependencies..."
cd "$(git rev-parse --show-toplevel)/backend"
go mod download
success "Go dependencies downloaded"
cd ..

# ── Frontend dependencies ─────────────────────────────────────────────────────

info "Installing frontend npm dependencies..."
cd frontend
npm ci
success "Frontend dependencies installed"
cd ..

# ── Python crawler dependencies ──────────────────────────────────────────────

if [[ -f "crawlers/requirements-dev.txt" ]]; then
  info "Installing Python crawler dev dependencies..."
  python3 -m pip install --user -r crawlers/requirements-dev.txt
  success "Python dependencies installed"
fi

# ── Environment file ──────────────────────────────────────────────────────────

if [[ ! -f ".env" ]]; then
  info "Creating .env from .env.example..."
  cp .env.example .env
  warn "Remember to fill in NVD_API_KEY, API_SECRET, and CRAWLER_INGEST_SECRET in .env"
else
  info ".env already exists — skipping copy"
fi

# ── Done ──────────────────────────────────────────────────────────────────────

echo ""
success "Setup complete! Next steps:"
echo "  1. Edit .env and set required secrets"
echo "  2. Run: make dev"
echo "  3. Run: make migrate"
echo "  4. Run: make seed"
echo "  5. Open: http://localhost:5173"
echo ""
