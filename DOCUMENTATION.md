# BeDocu documentation

Operating, configuring and developing BeDocu. For an overview and the quick start,
see the [README](https://github.com/vukilis/bedocu/blob/main/README.md).

## Contents

- [BeDocu documentation](#bedocu-documentation)
  - [Contents](#contents)
  - [Deploy with Docker Compose](#deploy-with-docker-compose)
    - [1. Get the compose file](#1-get-the-compose-file)
    - [2. Configure](#2-configure)
    - [3. Prepare the data directories](#3-prepare-the-data-directories)
    - [4. Start](#4-start)
    - [What lives where](#what-lives-where)
  - [Behind a reverse proxy (HTTPS)](#behind-a-reverse-proxy-https)
  - [Optional features](#optional-features)
  - [Update](#update)
    - [Upgrading to v2](#upgrading-to-v2)
  - [Back up and restore](#back-up-and-restore)
  - [Recover the admin account](#recover-the-admin-account)
  - [Without Docker](#without-docker)
  - [Development](#development)
  - [Publishing the image](#publishing-the-image)

## Deploy with Docker Compose

Requirements: Docker with the Compose plugin. Prebuilt multi-arch images
(`linux/amd64`, `linux/arm64`) are published for every release:

| Registry | Image |
| --- | --- |
| GitHub Container Registry | `ghcr.io/vukilis/bedocu` |
| Docker Hub | `docker.io/vukilis97/bedocu` |

Tags: `latest` (newest build: the last release or the `main` branch, whichever was
pushed last), `X.Y.Z` (one release), `X.Y` (newest patch of a minor version),
`edge` (the `main` branch, not a release). Pin `X.Y.Z` for a stable install.

### 1. Get the compose file

```sh
mkdir bedocu && cd bedocu
curl -fsSLO https://raw.githubusercontent.com/vukilis/bedocu/main/compose.yml
curl -fsSL -o .env https://raw.githubusercontent.com/vukilis/bedocu/main/.env.example
```

Or clone the repository (`git clone https://github.com/vukilis/bedocu.git`) and run
`cp .env.example .env`.

### 2. Configure

Edit `.env`. At minimum, set:

| Variable | What to set |
| --- | --- |
| `BEDOCU_ADMIN_USERNAME` | Username of the first admin. |
| `BEDOCU_ADMIN_PASSWORD` | A strong password, at least `BEDOCU_PASSWORD_MIN_LENGTH` (default 12) characters. |
| `BEDOCU_BASE_URL` | The URL users open, e.g. `https://docs.example.com`. Used for share links and the CSRF origin check. |
| `BEDOCU_COOKIE_SECURE` | `true` when the instance is served over HTTPS. |
| `UID`, `GID` | Optional. The user the container runs as (`id -u`, `id -g`); see step 3. |
| `TZ` | Time zone for server logs, e.g. `Europe/Belgrade`. |
| `BEDOCU_IMAGE` | Optional. The image to run; default `ghcr.io/vukilis/bedocu:latest`. Pin a release (`ghcr.io/vukilis/bedocu:0.9.0`) or use Docker Hub (`docker.io/vukilis97/bedocu:latest`). |

The admin is created only on the first start, when the database has no users.
Changing these variables later does not change an existing admin (see
[Recover the admin account](#recover-the-admin-account)).

Every other setting has a working default; `.env.example` and `config.yaml` explain
each one. Precedence is **code defaults < `config.yaml` < `.env`**. The image ships
the default `config.yaml`; to change it, put your own next to `compose.yml` and
uncomment its line under `volumes`.

### 3. Prepare the data directories

Create the bind-mounted directories before the first start; otherwise Docker
creates them as root and BeDocu cannot write to them.

The container runs as `UID`:`GID` from `.env`. Set them to your own user
(`id -u`, `id -g`) and the directories, and every file BeDocu writes, belong to
you:

```sh
mkdir -p notes data
```

Without `UID`/`GID`, the container runs as the distroless `nonroot` user
(UID/GID **65532**), and the directories must belong to it:

```sh
mkdir -p notes data
sudo chown -R 65532:65532 notes data
```

### 4. Start

```sh
docker compose up -d
```

Without Compose, the same with `docker run`:

```sh
docker run -d --name bedocu --restart unless-stopped -p 8080:8080 \
  --env-file .env -v "$PWD/notes:/app/notes" -v "$PWD/data:/app/data" \
  ghcr.io/vukilis/bedocu:latest
```

To build the image from a checkout instead of pulling it, add the build override
(it also mounts the checkout's `config.yaml`):

```sh
BEDOCU_VERSION=$(git describe --tags --abbrev=0) \
BEDOCU_BUILD_DATE=$(date -u +%Y-%m-%dT%H:%M:%SZ) \
docker compose -f compose.yml -f compose.build.yml up -d --build
```

The version is shown on the About page and by `bedocu version`.

Open `http://<host>:8080` and log in with the admin account. Check the state with:

```sh
docker compose ps        # STATUS should become "healthy"
docker compose logs -f bedocu
```

Startup stops with a clear message if the configuration is invalid or `notes/` /
`data/` are not writable.

### What lives where

| Host path | Container path | Contents |
| --- | --- | --- |
| `./notes` | `/app/notes` | Markdown files: `<project>/[<folder>/...]<doc>.md`, `_attachments/`, `.archive/` |
| `./data` | `/app/data` | `bedocu.db` (SQLite), `avatars/` |
| `./config.yaml` (optional) | `/app/config.yaml` (read-only) | App defaults; the image has a built-in copy |

## Behind a reverse proxy (HTTPS)

Terminate TLS at a reverse proxy (Caddy, nginx, Traefik) and forward to port 8080.

1. Set `BEDOCU_BASE_URL=https://docs.example.com` and `BEDOCU_COOKIE_SECURE=true`.
2. Pass the original `Host` header through. Mutating requests are accepted only when
   their `Origin` matches the request host or `BEDOCU_BASE_URL`.
3. Set `BEDOCU_TRUSTED_PROXIES` to the proxy's address or network (e.g.
   `172.16.0.0/12` for the Docker network), so login rate limiting and the session
   list see the real client IP. Without it, bedocu uses the TCP peer address.
4. Add HSTS on the proxy; bedocu sends the other security headers itself.
5. Allow large request bodies on the proxy if you use backup import
   (`BEDOCU_MAX_IMPORT_MB`, default 512 MB) or large attachments.

Caddy example:

```caddyfile
docs.example.com {
    reverse_proxy localhost:8080
}
```

nginx example:

```nginx
server {
    listen 443 ssl;
    server_name docs.example.com;
    # ssl_certificate ...; ssl_certificate_key ...;
    client_max_body_size 512m;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}
```

When the proxy runs on the host itself, you can bind bedocu to localhost only by
changing the port mapping in `compose.yml` to `"127.0.0.1:8080:8080"`.

## Optional features

- **Session locations:** download a MaxMind GeoLite2-City database, mount it into
  the container (e.g. `./GeoLite2-City.mmdb:/app/geoip.mmdb:ro` under `volumes`)
  and set `BEDOCU_GEOIP_DB=/app/geoip.mmdb`. No external geo API is ever called.
- **Public share links:** on by default; set `BEDOCU_PUBLIC_SHARING=false` to turn
  off `/s/<token>` links entirely.
- **Profiling:** `BEDOCU_PPROF=true` exposes pprof to admins at
  `/api/v1/admin/debug/pprof/`. Leave it off in normal use.

## Update

```sh
docker compose pull
docker compose up -d
```

With a pinned release, change the tag in `BEDOCU_IMAGE` first. When building from a
checkout: `git pull`, then the `compose.build.yml` command above.

Database migrations run automatically on startup. Back up `notes/` and `data/`
before updating (see below).

### Upgrading to v2

v2 renames **categories** to **projects**. The upgrade is automatic (migration
`00015`); the `notes/` directory is not touched, and the activity log is rewritten
to the new names. Scripts that use the HTTP API need changes:

- Routes: `/api/v1/categories/...` → `/api/v1/projects/...` (also under
  `/api/v1/admin/`). The old routes still answer in `v2.0.0-rc` builds with a
  `Deprecation: true` header, but are removed in v2.0.0, where `/categories` names
  a new level of the hierarchy.
- JSON fields: `category_id` → `project_id` and the like, in requests and
  responses (no fallback). Query parameters: `?project_id=`, search `?project=`.
- Error codes: `project_name_taken`, `project_not_empty`.
- Backups now write manifest version 2; older backup zips still import.

The full list is in [CHANGELOG.md](CHANGELOG.md).

## Back up and restore

Everything is in two directories. For a consistent copy, stop the container first:

```sh
docker compose stop
tar czf bedocu-backup-$(date +%F).tar.gz notes data
docker compose start
```

To restore, put `notes/` and `data/` back (owned by the container's `UID`/`GID`) and
start the container.

Users can also download a zip of every note they can read, with attachments, from
**Settings → Account**, and import such a zip on another instance. Markdown files
copied into `notes/` by hand are indexed on the next start.

## Recover the admin account

If the admin password is lost, reset it with the binary inside the container. The
password is read from `BEDOCU_ADMIN_PASSWORD` in `.env`, or from stdin:

```sh
printf '%s\n' 'new-strong-password' | \
  docker compose exec -T bedocu /app/bedocu reset-admin -username admin -password-stdin
```

This resets the password, re-enables the account, grants the `admin` role and logs
out all of its sessions. It creates the user if it does not exist.

## Without Docker

Build a static binary (needs Go and pnpm, or run inside `nix develop`):

```sh
just setup && just build      # → ./bin/bedocu
cp .env.example .env          # then edit it
set -a; . ./.env; set +a
./bin/bedocu serve
```

Or with Nix: `nix build` produces `./result/bin/bedocu`. The binary reads
`./config.yaml` (override with `BEDOCU_CONFIG`) and stores data in `./notes` and
`./data` by default. `bedocu healthcheck` checks a running instance, and
`bedocu version` prints the build version.

## Development

See [AGENTS.md](https://github.com/vukilis/bedocu/blob/main/AGENTS.md) for the
architecture and conventions and
[TODO.md](https://github.com/vukilis/bedocu/blob/main/TODO.md) for the roadmap.

```sh
nix develop      # toolchain
just setup       # frontend dependencies
just dev         # backend :8080 with hot reload + Vite :5173
just lint && just test
```

## Publishing the image

`.github/workflows/docker.yml` builds `linux/amd64` and `linux/arm64` (Go
cross-compiles, so nothing runs under emulation) and pushes to GHCR and Docker Hub,
with an SBOM and a build provenance attestation.

| Trigger | Tags pushed |
| --- | --- |
| Tag `vX.Y.Z` | `X.Y.Z`, `X.Y`, `X` (from 1.0 on), `latest` (not for pre-releases like `v1.0.0-rc.1`) |
| Push to `main` | `latest`, `edge`, `sha-<commit>` |
| Pull request | Nothing; the image is only built |

Release:

```sh
git tag -a v0.9.0 -m v0.9.0
git push origin v0.9.0
```
