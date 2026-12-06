# bedocu task runner. Run inside `nix develop` (or with direnv's `use flake`).

set shell := ["bash", "-euo", "pipefail", "-c"]

# List recipes.
default:
    @just --list

# Install frontend dependencies (needed once before `dev`/`build`).
setup:
    pnpm -C frontend install --frozen-lockfile

# Backend with hot reload (air, :8080) + Vite dev server (:5173, proxies /api and /healthz). Ctrl-C stops both.
dev:
    #!/usr/bin/env bash
    set -euo pipefail
    # Kill the whole process group (air, the server, vite) on exit or Ctrl-C.
    trap 'trap - EXIT INT TERM; kill 0 2>/dev/null' EXIT INT TERM
    air -c backend/.air.toml &
    pnpm -C frontend dev &
    wait -n

# Generate typed SQL code (run after editing backend/internal/db/queries or migrations).
gen:
    cd backend && sqlc generate

# Run all tests. -race needs cgo; the Nix shell ships a C compiler, so enable it just for tests
# (the shipped binary stays CGO_ENABLED=0).
test:
    cd backend && CGO_ENABLED=1 go test -race ./...
    pnpm -C frontend test

# Lint and type-check backend and frontend.
lint:
    cd backend && golangci-lint run ./...
    pnpm -C frontend exec biome check
    pnpm -C frontend typecheck

# Format Go and TS sources in place.
fmt:
    cd backend && golangci-lint fmt ./...
    pnpm -C frontend exec biome check --write

# Version stamped into the binary (same -X flags as the Dockerfile).
version := `git describe --tags --always --dirty 2>/dev/null || echo dev`
build_date := `date -u +%Y-%m-%dT%H:%M:%SZ`

# Build the SPA into backend/internal/web/dist, then a static binary at ./bin/bedocu.
build:
    pnpm -C frontend build
    cd backend && go build -trimpath -ldflags="-s -w -X main.version={{version}} -X main.buildDate={{build_date}}" -o ../bin/bedocu ./cmd/bedocu

# Build and start the container.
up:
    docker compose up --build
