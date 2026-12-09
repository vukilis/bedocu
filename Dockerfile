# syntax=docker/dockerfile:1
# bedocu: one static binary (Go + embedded SPA) on distroless, ~25 MB.
#   docker build --build-arg VERSION=$(git describe --tags --abbrev=0) \
#                --build-arg BUILD_DATE=$(date -u +%Y-%m-%dT%H:%M:%SZ) \
#                --build-arg VCS_REF=$(git rev-parse HEAD) -t bedocu .
#
# Multi-arch (what CI publishes): the frontend and Go stages run on the build
# host's platform and Go cross-compiles, so no stage runs under QEMU emulation:
#   docker buildx build --platform linux/amd64,linux/arm64 -t bedocu .

# --- Stage 1: frontend (Vite) -> /src/backend/internal/web/dist -------------
# The SPA is platform-independent: build it once, natively.
FROM --platform=$BUILDPLATFORM node:24-alpine AS frontend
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
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS backend
ENV CGO_ENABLED=0 GOFLAGS=-mod=readonly
WORKDIR /src/backend
COPY backend/go.mod backend/go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY backend/ ./
COPY --from=frontend /src/backend/internal/web/dist ./internal/web/dist
ARG VERSION=dev
ARG BUILD_DATE=unknown
# Set by BuildKit from --platform; empty on the classic builder (native build).
ARG TARGETOS TARGETARCH
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH} go build -trimpath \
      -ldflags="-s -w -X main.version=${VERSION} -X main.buildDate=${BUILD_DATE}" \
      -o /out/bedocu ./cmd/bedocu
# Runtime data dirs, owned by the distroless "nonroot" user (UID/GID 65532), so
# named volumes start out writable. Bind mounts need host-side ownership (see AGENTS.md).
RUN mkdir -p /out/notes /out/data

# --- Stage 3: runtime ----------------------------------------------------------
FROM gcr.io/distroless/static:nonroot
ARG VERSION=dev
ARG BUILD_DATE=unknown
ARG VCS_REF=unknown
# CI's docker/metadata-action sets the same keys (and overrides these values).
LABEL org.opencontainers.image.title="bedocu" \
      org.opencontainers.image.description="Self-hosted Markdown documentation: notes as plain .md files, users and roles, version history" \
      org.opencontainers.image.source="https://github.com/vukilis/bedocu" \
      org.opencontainers.image.url="https://github.com/vukilis/bedocu" \
      org.opencontainers.image.documentation="https://github.com/vukilis/bedocu#readme" \
      org.opencontainers.image.licenses="MIT" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.created="${BUILD_DATE}" \
      org.opencontainers.image.revision="${VCS_REF}"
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
