# syntax=docker/dockerfile:1
# bedocu: one static binary (Go + embedded SPA) on distroless, ~25 MB.
#   docker build --build-arg VERSION=$(git describe --tags --always) \
#                --build-arg BUILD_DATE=$(date -u +%Y-%m-%dT%H:%M:%SZ) -t bedocu .

# --- Stage 1: frontend (Vite) -> /src/backend/internal/web/dist -------------
FROM node:24-alpine AS frontend
ARG PNPM_VERSION=12.9.0
ENV PNPM_HOME=/pnpm PATH=/pnpm:$PATH
RUN corepack enable && corepack prepare "pnpm@${PNPM_VERSION}" --activate
WORKDIR /src/frontend
# Dependencies first, so source edits don't invalidate the install layer.
COPY frontend/package.json frontend/pnpm-lock.yaml ./
RUN --mount=type=cache,id=pnpm-store,target=/pnpm/store \
    pnpm config set store-dir /pnpm/store && \
    pnpm install --frozen-lockfile
COPY frontend/ ./
# Vite outDir is ../backend/internal/web/dist (go:embed can't reach outside the module).
RUN pnpm build

# --- Stage 2: backend (static Go binary) ---------------------------------------
FROM golang:1.27-alpine AS backend
ENV CGO_ENABLED=0 GOFLAGS=-mod=readonly
WORKDIR /src/backend
COPY backend/go.mod backend/go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY backend/ ./
COPY --from=frontend /src/backend/internal/web/dist ./internal/web/dist
ARG VERSION=dev
ARG BUILD_DATE=unknown
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    go build -trimpath \
      -ldflags="-s -w -X main.version=${VERSION} -X main.buildDate=${BUILD_DATE}" \
      -o /out/bedocu ./cmd/bedocu
# Runtime data dirs, owned by the distroless "nonroot" user (UID/GID 65532), so
# named volumes start out writable. Bind mounts need host-side ownership (see AGENTS.md).
RUN mkdir -p /out/notes /out/data

# --- Stage 3: runtime ----------------------------------------------------------
FROM gcr.io/distroless/static:nonroot
WORKDIR /app
COPY --from=backend /out/bedocu /app/bedocu
COPY --from=backend --chown=65532:65532 /out/notes /app/notes
COPY --from=backend --chown=65532:65532 /out/data /app/data
COPY config.yaml /app/config.yaml
USER 65532:65532
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD ["/app/bedocu", "healthcheck"]
ENTRYPOINT ["/app/bedocu"]
CMD ["serve"]
