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

# Generate typed SQL code for every engine (run after editing backend/internal/db/{,postgres/,mariadb/}{queries,migrations}).
gen:
    cd backend && sqlc generate -f sqlc.yaml && sqlc generate -f sqlc.postgres.yaml && sqlc generate -f sqlc.mariadb.yaml
    cd backend && go run ./internal/db/internal/adaptgen -engine postgres -strict
    cd backend && go run ./internal/db/internal/adaptgen -engine mariadb -strict

# Run all tests. -race needs cgo; the Nix shell ships a C compiler, so enable it just for tests
# (the shipped binary stays CGO_ENABLED=0).
test:
    cd backend && CGO_ENABLED=1 go test -race ./...
    pnpm -C frontend test

# Backend tests against a throwaway PostgreSQL container (each test gets its own database).
test-pg *args:
    #!/usr/bin/env bash
    set -euo pipefail
    name=bedocu-test-pg-$$
    trap 'docker rm -f "$name" >/dev/null 2>&1 || true' EXIT INT TERM
    docker run -d --rm --name "$name" -e POSTGRES_PASSWORD=bedocu -p 127.0.0.1::5432 postgres:19-alpine >/dev/null
    port=$(docker port "$name" 5432/tcp | head -n1 | sed 's/.*://')
    # pg_isready over TCP: the image's init phase only listens on the socket.
    for _ in $(seq 1 60); do
      docker exec "$name" pg_isready -h 127.0.0.1 -U postgres >/dev/null 2>&1 && break
      sleep 1
    done
    cd backend && BEDOCU_TEST_DB="postgres://postgres:bedocu@127.0.0.1:$port/postgres?sslmode=disable" go test {{args}} ./...

# Backend tests against a throwaway MariaDB container (each test gets its own database).
test-mariadb *args:
    #!/usr/bin/env bash
    set -euo pipefail
    name=bedocu-test-mariadb-$$
    trap 'docker rm -f "$name" >/dev/null 2>&1 || true' EXIT INT TERM
    # Data on tmpfs and no durability: each test creates and migrates its own
    # database, which takes minutes per package on disk.
    docker run -d --rm --name "$name" --tmpfs /var/lib/mysql -e MARIADB_ROOT_PASSWORD=bedocu -p 127.0.0.1::3306 mariadb:lts \
      --innodb-ft-min-token-size=1 --innodb-ft-enable-stopword=0 \
      --innodb-flush-log-at-trx-commit=0 --innodb-doublewrite=0 --skip-log-bin >/dev/null
    port=$(docker port "$name" 3306/tcp | head -n1 | sed 's/.*://')
    # healthcheck.sh --connect uses TCP, so it fails during the init phase.
    for _ in $(seq 1 90); do
      docker exec "$name" healthcheck.sh --connect --innodb_initialized >/dev/null 2>&1 && break
      sleep 1
    done
    cd backend && BEDOCU_TEST_DB="mariadb://root:bedocu@127.0.0.1:$port/" go test {{args}} ./...

# Lint and type-check backend and frontend.
lint:
    cd backend && golangci-lint run ./...
    pnpm -C frontend exec biome check
    pnpm -C frontend typecheck

# Format Go and TS sources in place.
fmt:
    cd backend && golangci-lint fmt ./...
    pnpm -C frontend exec biome check --write

# Version stamped into the binary: the latest release tag, as in CI (same -X flags as the Dockerfile).
version := `git describe --tags --abbrev=0 --match 'v*.*.*' 2>/dev/null || echo dev`
build_date := `date -u +%Y-%m-%dT%H:%M:%SZ`

# Build the SPA into backend/internal/web/dist, then a static binary at ./bin/bedocu.
build:
    pnpm -C frontend build
    cd backend && go build -trimpath -ldflags="-s -w -X main.version={{version}} -X main.buildDate={{build_date}}" -o ../bin/bedocu ./cmd/bedocu

# Build the container image from this checkout and start it.
up:
    BEDOCU_VERSION={{version}} BEDOCU_BUILD_DATE={{build_date}} BEDOCU_VCS_REF=$(git rev-parse HEAD) docker compose -f compose.yml -f compose.build.yml up --build

# Publishing (multi-arch, ghcr.io + Docker Hub) is done by .github/workflows/docker.yml on a v* tag.
# `just image linux/arm64` cross-builds another platform (written to tmp/image-<arch>.tar).
# Build the image with BuildKit and load it into the local Docker as bedocu:<version>.
image platform="":
    #!/usr/bin/env bash
    set -euo pipefail
    bx=(docker buildx); docker buildx version >/dev/null 2>&1 || bx=(docker-buildx)
    args=(--build-arg VERSION={{version}} --build-arg BUILD_DATE={{build_date}} --build-arg VCS_REF=$(git rev-parse HEAD))
    if [ -z "{{platform}}" ]; then
      "${bx[@]}" build "${args[@]}" --load -t bedocu:{{version}} -t bedocu:local .
    else
      mkdir -p tmp; arch=$(basename "{{platform}}")
      "${bx[@]}" build "${args[@]}" --platform {{platform}} -o type=docker,dest=tmp/image-$arch.tar -t bedocu:{{version}}-$arch .
      echo "docker load -i tmp/image-$arch.tar"
    fi

# Go benchmarks for the hot endpoints (document save, document and project lists).
bench:
    cd backend && go test ./internal/httpapi -run '^$' -bench . -benchmem

# Load test: 50 editors autosaving at once. `just loadtest 200` for 200 saves each.
loadtest saves="20":
    cd backend && BEDOCU_LOAD_SAVES={{saves}} go test ./internal/httpapi -run TestLoadConcurrentAutosave -count=1 -v

# Load test of the live event stream: open N SSE streams, fan out events, log memory and goroutines per stream.
loadtest-events streams="1000":
    cd backend && BEDOCU_LOAD_STREAMS={{streams}} go test ./internal/httpapi -run TestLoadEventStreams -count=1 -v

# Lighthouse audit (mobile profile) of a running instance: `just lighthouse http://localhost:8080/login`.
# Pages behind the login need a session cookie value: `just lighthouse http://localhost:8080/ <session>`.
# Lighthouse is not in nixpkgs; pnpm fetches the pinned version once, and Chrome
# comes from the system (or CHROME_PATH). Reports go to tmp/lighthouse/.
lighthouse url="http://localhost:8080/login" session="":
    #!/usr/bin/env bash
    set -euo pipefail
    mkdir -p tmp/lighthouse
    name=$(printf '%s' "{{url}}" | sed -E 's#^https?://[^/]+##; s#[^A-Za-z0-9]+#_#g; s#^_##; s#_$##'); name=${name:-root}
    headers=()
    if [ -n "{{session}}" ]; then headers=(--extra-headers "{\"Cookie\":\"bedocu_session={{session}}\"}"); fi
    pnpm dlx lighthouse@13.7.0 "{{url}}" "${headers[@]}" --chrome-flags="--headless=new" \
      --only-categories=performance,accessibility,best-practices,seo \
      --output=json --output=html --output-path="tmp/lighthouse/$name" --quiet
    node -e 'const r=require(process.argv[1]);const s=Object.values(r.categories).map(c=>`${c.title} ${Math.round(c.score*100)}`).join(", ");const a=r.audits;console.log(`${r.finalDisplayedUrl}: ${s}; FCP ${a["first-contentful-paint"].displayValue}, LCP ${a["largest-contentful-paint"].displayValue}, TBT ${a["total-blocking-time"].displayValue}, CLS ${a["cumulative-layout-shift"].displayValue}`)' "$PWD/tmp/lighthouse/$name.report.json"
