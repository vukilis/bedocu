# TODO — bedocu roadmap

Open work, newest release first. Rules and decisions live in [AGENTS.md](AGENTS.md); what each release shipped is in [CHANGELOG.md](CHANGELOG.md).
Legend: `- [ ]` open, `- [x]` done in the current unreleased version.
When a version is tagged, delete its ticked items and add one line to Shipped; CHANGELOG.md has the details.
Roadmap: one major release per track (see AGENTS.md → Deployment → Releases). Track 4 (editor & content) shipped inside v2 as v2.3.0.

## Shipped

- **v0.1.0–v0.2.1** (Phases 0–6): skeleton, config/SQLite/Docker, auth & sessions, layout shell, categories & documents on disk, Monaco editor with preview and versions, roles & admin panel.
- **v0.3.0–v0.4.0** (Phases 7–9): audit log, settings & preferences, read view, archive, attachments, about, FTS5 search, public share links.
- **v0.5.0–v0.8.1** (Phase 10 + extras): view access level, breadcrumb, drag and drop, inline rename, backup import, security headers, bundle budget, benchmarks, edit locks, archive retention, two-way synced scroll, key casing.
- **v0.9.0**: MIT license, published multi-arch image (ghcr.io + Docker Hub), `compose.yml` pulls the image.
- **v1.0.0**: viewer insights and presence, @mentions, note links and backlinks, notifications, follow a note, silent notifications.
- **v2.0.0**: Category → Project rename (breaking), hierarchy Project → Collection → Folder → Document.
- **v2.1.0 / v2.1.1**: folder moves, folder menu, configurable container port; branding assets.
- **v2.2.0**: document types (documentation, install, diagram).
- **v2.3.0 / v2.3.1**: table of contents, templates, custom emojis, mermaid diagrams, link hover preview.
- **v2.4.0**: collection permission overrides, project/collection side panel (icon, colour, permissions), Settings → Projects / Collections / Templates managers.
- **v2.5.0**: permissions follow-ups: Templatize checks write at the note's collection, stale `?project=` dropped in Settings → Collections, attachments stay project-level (decided).
- **v2.6.0**: sidebar section navigation on /settings and /admin (Archive, Attachments, About became Settings sections), Admin → Dashboard counts, customizable keyboard shortcuts.

## v3.0.0 — Track 1: Databases and upgrade

See AGENTS.md → v2.0.0 decisions → Databases.

- [x] Config `database.driver` (`sqlite` | `postgres` | `mariadb`), `host`, `port`, `name`, `user`, `password`, `sslmode`; env `BEDOCU_DB_DRIVER`, `_HOST`, `_PORT`, `_NAME`, `_USER`, `_PASSWORD`, `_PASSWORD_FILE`, optional `BEDOCU_DB_URL` overriding the parts; SQLite stays default and needs none
- [x] Driver abstraction: read/write pools per engine (SQLite keeps one writer), transactions, error mapping (unique violation, busy/deadlock retry)
- [x] One `sqlc` query set and `goose` migration set per engine; `just test-pg` and `just test-mariadb` run the tests against all three
- [x] Full-text search per engine behind `notes.FTSIndex` / `search.go` with the same ranking and snippet API
- [x] `compose.yml`: commented-out `db` services `postgres:19-alpine` (volume `./db:/var/lib/postgresql`) and `mariadb:lts`, each with env, healthcheck, `./db` bind mount, plus commented `depends_on: db: condition: service_healthy`; `.env.example` gets a commented Database section
- [x] Startup retries the DB connection with backoff up to ~60 s (logged), so a plain `depends_on` works
- [x] Health check and startup errors name an unreachable database clearly
- [x] DOCUMENTATION.md: with Postgres/MariaDB `data/` holds only files; backup = `notes/` + `data/` + `pg_dump`/`mariadb-dump`; one bedocu process only (no replicas); Postgres major upgrade = dump → new image → restore
- [x] Run `just bench` and `just loadtest` on each engine and record the results here (2026-12-13, 24 cores, DB in local Docker):
  - DocumentSave / DocumentList / ProjectList: SQLite 0.99 / 0.70 / 0.39 ms; PostgreSQL 19 20.2 / 0.76 / 0.52 ms (3.3 ms save with `synchronous_commit=off`); MariaDB 3.8 / 1.3 / 0.87 ms (tmpfs, durability off)
  - Loadtest 50 editors × 20 saves: SQLite 857 saves/s (p95 134 ms); PostgreSQL 71 saves/s (p95 812 ms; 316 saves/s with `synchronous_commit=off`); MariaDB 222 saves/s (p95 392 ms, tmpfs)
  - PostgreSQL saves are bound by the commit fsync of this machine's Docker storage; MariaDB still needs a run on durable storage
- [x] First v3 start upgrades a v2 instance with DB migrations only; the upgrade guide recommends a backup first
- [x] `bedocu migrate-db --from sqlite --to postgres|mariadb` copies an instance to another engine
- [x] DOCUMENTATION.md upgrade guide: backup, upgrade, rollback, changed URLs/API, DB switch
- [x] Round-trip test: v2 data dir → v3; every note, version, attachment, share link, permission and old URL still works
- [ ] MariaDB bench/loadtest on durable storage (recorded numbers are tmpfs)
- [ ] Each save runs `GetDocument` 3 times; noticeable on PostgreSQL/MariaDB round trips

## v4.0.0 — Track 2: Authentication & access control

- [ ] Decide: email transport for codes and magic links — recommend SMTP from env; without SMTP those methods stay disabled
- [ ] Decide: unique, verified `users.email` (optional today) and what happens to users without one
- [ ] Decide: libraries — `go-webauthn` for passkeys, `coreos/go-oidc` + `x/oauth2` for OIDC (new deps, justify in the commit)
- [ ] Decide: groups next to custom roles — recommend groups hold people, ACL entries point at users or groups, roles stay permission presets
- [ ] Settings → Authentication (admin): a switch per sign-in method plus provider config
- [ ] Store provider settings in SQLite, secrets encrypted with a key from env; env can pin/override them
- [ ] Login page shows only enabled methods; password login can be disabled only while another method works for at least one admin
- [ ] `internal/mail`: SMTP from env, plain-text + HTML templates, async send queue, dev mode that logs mails
- [ ] Email one-time code: 6 digits, short TTL, single use, stored hashed, shares the login rate limiter
- [ ] Magic link: single-use token, same TTL/rate rules, bound to the requesting browser or a confirm step
- [ ] Passkeys (WebAuthn): Settings → Security lists them (add, rename, delete); passkey login on the login page
- [ ] OIDC provider: issuer URL, client ID/secret, scopes, claim → username/email mapping, optional user auto-create and group mapping
- [ ] Google and GitHub OAuth presets on top of the OIDC/OAuth code
- [ ] Account linking: link/unlink external identities; never auto-link by an unverified email
- [ ] Audit every sign-in (`auth/login` with `method` in meta) and every provider change
- [ ] Migration `groups`, `group_members`; Admin → Groups: create, rename, delete, add/remove members
- [ ] ACL entries per user and per group on a project or collection (view/read/write + manage), following the v2.4.0 inheritance rules
- [ ] `rbac` resolves user + group + role entries in one SQL fragment; extend the permission test matrix
- [ ] Side panel Permissions tab edits user and group entries
- [ ] Sign-up blacklist: blocked email domains/addresses and IPs for every self-sign-up path (OIDC auto-create, invites)
- [ ] Content blacklist: blocked words/patterns in documents and comments; action reject or flag for an admin
- [ ] Admin → Blacklist page; audit-log blocked attempts

## v5.0.0 — Track 3: Workspace settings & branding

- [ ] Migration `workspace_settings` (key/value, admin-only), exposed through `GET /api/v1/config`; audit every change (`settings`, old/new value in meta)
- [ ] Settings → Appearance: workspace title, description, logo, default TOC position (`left` | `right` | `off`)
- [ ] Editable logo and logo name: upload processed like avatars (no SVG unless sanitized), shown in sidebar, login page, public share page and favicon
- [ ] More themes plus custom **Accent color** / **Accent text color** with a contrast check against light and dark
- [ ] Themes as CSS variables only; keep the `/theme-init.js` bootstrap
- [ ] Behavior → Start view (last opened note, a chosen project/document, search, recent changes); users can override it in preferences
- [ ] Notification settings per user and kind (mentions, followed-note changes): in-app or email (v4 mailer), digest; workspace defaults in config
- [ ] About page: sponsor links (GitHub Sponsors, Ko-fi `vukilis`, Buy Me a Coffee `vukilis`, PayPal `vuklekic`) as plain links, no third-party scripts

## v6.0.0 — Track 5: Live collaboration

- [ ] Decide: SSE or WebSocket — recommend SSE + existing REST calls (no dependency)
- [ ] `GET /api/v1/events`: per-user stream of events for notes the user can view; heartbeat, reconnect with `Last-Event-ID`, no write timeout on this route
- [ ] Live presence and edit locks over the stream (REST endpoints stay as fallback)
- [ ] Push sidebar changes (create/rename/move/archive), lock changes and notifications over the stream; drop the 15 s unread poll
- [ ] Load test with many open streams; record memory per connection here
- [ ] Decide what the side-panel calendar shows (notes by date, followed changes, dated items), then build it honouring `first_day_of_week` (also use it in any custom date picker, e.g. the log filter)

## v7.0.0 — Track 6: Developer platform & integrations

- [ ] Personal API keys: name, scopes (read/write per resource), expiry, shown once, stored hashed, last used, revoke
- [ ] `Authorization: Bearer` key auth skips the CSRF headers, keeps RBAC and rate limits; audit-log key use
- [ ] Public API reference (OpenAPI), served with the developer docs
- [ ] Developer → Applications: OAuth apps (client ID/secret, redirect URIs) acting on behalf of a user
- [ ] Developer → Webhooks: endpoints per event type, HMAC signature, retries with backoff, delivery log, test button
- [ ] Integrations → Embeds: allow-listed providers, install flow, preview rendering; CSP `frame-src` only for enabled ones
- [ ] Decide: plugin model — recommend out-of-process plugins over HTTP (webhooks + API keys + embeds); Go plugins need cgo, WASM breaks the CSP; then implement and document it

## v8.0.0 — Track 7: AI

- [ ] AI settings: workspace switch (off by default), provider/model, API key, projects AI may read
- [ ] MCP server (toggle in AI settings): search, read, create, update documents; v7 API keys + user RBAC; audit-logged
- [ ] AI Answers in search from content the user can read, linking the source notes
- [ ] Decide: AI Answers license model (key format, offline verification, expiry) and retrieval — recommend FTS-based retrieval before embeddings
- [ ] Never send content from projects the user can't read; document what leaves the server

## v9.0.0 — Track 8: Internationalization & documentation

- [ ] Decide: i18n library (small, ICU plurals, lazy per-language chunks) and translation workflow (files in repo, contribution guide)
- [ ] Extract every UI string; server error codes stay codes, the client translates them
- [ ] 30+ languages, English and Serbian (Latin, Cyrillic) first; switcher in preferences + workspace default; RTL for Arabic/Hebrew
- [ ] Dates, numbers and relative times through `Intl` in the user's language
- [ ] Only the active language loads; the 150 KB initial-JS budget still holds
- [ ] A clean, concise description on every page and settings screen
- [ ] Full user docs for v2–v9 features and developer docs (API, webhooks, applications, plugins, MCP)

## Backlog

### Release & deploy checks

- [ ] `docker compose build` with BuildKit/buildx (cache mounts); so far checked only with the classic builder
- [ ] First release run of `.github/workflows/docker.yml`: add `DOCKERHUB_USERNAME` / `DOCKERHUB_TOKEN` secrets, push a `v*` tag, make the GHCR package public, `docker pull` from both registries on amd64 and arm64
- [ ] `docker compose` with the `data/` bind mount: `data/avatars/` is created at startup (checked only with the binary)
- [ ] Test `MaxMindGeo` against a real GeoLite2-City `.mmdb`

### Owed browser checks

- [ ] Login flow: login → redirect back, logout, expired session → `/login?redirect=…`, error messages
- [ ] Sidebar: "shared" icon on role-granted projects and the empty state of a new user
- [ ] Editor attachments: image at caret, PDF appended at end, mixed selection, failed (too large) upload leaves no stray line
- [ ] Collection rename/delete from the row menu, breadcrumb popovers, editor header (LocationPicker) on md screens

### Performance

- [ ] Run `just lighthouse` on login, app shell, read view, editor and `/s/<token>`; record the scores here
- [ ] Trim shadcn's `cn` runtime (~14 KB gz): try the `cn/vite` plugin or measure against `clsx` + `tailwind-merge`

### Editor, sidebar & documents

- [ ] Note options menu (⋮): implement Duplicate, Split view, Present and Export (Markdown, HTML, TextBundle, Print), now disabled with "Soon"
- [ ] Sidebar: keep a dragged folder's expanded state where it lands (the Move dialog already does)
- [ ] Sidebar **New** menus: create a note of a given type directly (today only the editor's Type select or `/new?type=`)
- [ ] Breadcrumb popover tree: arrow-key navigation; consider a breadcrumb in the editor header
- [ ] Edit locks: sidebar sees new locks only on list refetch; add a cheap poll if the 423 toast is common (or solve with v6 events)
- [ ] Version history preview: render an old version with its own type (store `type` in `document_versions`), not the note's current one
- [ ] Reconcile: files changed outside the app keep the old `updated_by`; show an "edited outside bedocu" marker
- [ ] Note links: a rename rewrites linking files without a version bump (invisible in their history); skip inline code spans too, not only fences
- [ ] Templates: fill `{{title}}` / `{{project}}` in the editor preview before the first save
- [ ] Templates: a note from a workspace template should rebase hand-written note links (send `template_id`); an upload into an unsaved new template should follow a scope change

### Notifications & insights

- [ ] Follow a note: auto-follow (author, after editing), list of followed notes in Settings, notify on move/rename-only saves and outside edits
- [ ] Viewer insights: optional retention for old `document_views` rows
- [ ] Audit log: newest action can be missing for ≤ 1 s; `Flush` before `GET /me/logs` if users notice
- [ ] Log filter by user lists only existing accounts; deleted users show "—"

### Users, attachments, archive, sharing

- [ ] Admin: edit a user's email and display name
- [ ] Show other users' avatars (version history, editor footer) once a "can see this user" rule exists, e.g. shared projects
- [ ] Attachments page: list documents linking a file (`_attachments/<stored_name>`) and warn before deleting a linked one
- [ ] Archive: "Empty archive" / bulk permanent delete per project
- [ ] Public share page: server default for note text size and syntax theme
- [ ] Public API rate limiter is in memory per process; revisit only if bedocu ever runs more than one process
