# TODO — bedocu roadmap

Open work, newest release first. Rules and decisions live in [AGENTS.md](AGENTS.md); what each release shipped is in [CHANGELOG.md](CHANGELOG.md).
Legend: `- [ ]` open, `- [x]` done.
When every item of a version is done, delete its section and add one line to Shipped right away (don't wait for the tag); CHANGELOG.md has the details.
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
- **v3.0.0**: PostgreSQL and MariaDB next to SQLite (`migrate-db`, full-text search per engine, Postgres/MariaDB compose services, upgrade guide).
- **v3.1.0**: MariaDB benchmarks on durable storage, one `GetDocument` less per save.
- **v4.0.0**: workspace settings (API, admin-only), personal branding (logo, name, description), colour themes and accent colours with a contrast check, start view, recent changes, notification settings, About sponsor links.
- **v4.1.0**: redesigned login page (brand panel with the built-in logo, name and the fixed app description, password toggle), app version on the login page (`version` in `GET /api/v1/branding`), login keeps your own colour theme after logout; workspace settings removed (breaking, API only).
- **v5.0.0**: sign-in methods from env (email code, magic link, passkeys, self sign-up), SSO providers from the GUI and `.env` (GitHub, GitLab, Google, OIDC, custom; encrypted secrets), Settings → Security (verified email, linked accounts), Admin → Authentication, last login in Admin → Users, PostgreSQL/MariaDB files in `data/` (compose).
- **v5.1.0**: groups and per-user/per-group access (with Manage) on projects and collections, SSO group mapping, sign-up and content blacklists, two-factor (TOTP), QR sign-in, database on the dashboard, attachments per user, editor selection count, fullscreen hides the top bar.
- **v5.2.0**: QR sign-in approval page shows the account being signed in, with **Use another account**.
- **v6.0.0**: admin tools: user search, filters, bulk actions, details, forced password change, invites; Admin → Logs with CSV export; dashboard storage, activity and warnings; effective access check; richer Projects, Groups, Public links, Authentication tests, Blacklist hits/import/export, Emoji rename/import/usage.
- **v7.0.0**: calendar page and sidebar mini calendar (note and unread notification counts, overview), shared date picker, to-do notes with clickable task checkboxes, inline `#tags` (sidebar Tags panel, `/tags` page, chips, completion, search filter, Settings → Tags rename/merge/remove, dashboard count); live events moved to the backlog.
- **v7.1.0**: groundwork for v8: internal event bus (services and handlers publish domain events after commit) and a route registry (resource, access, session-only, naming test, golden route list).

## v8.0.0 — Track 6: Developer platform & integrations

Builds on v7.1.0 (event bus, route registry: see AGENTS.md). Migrations start at SQLite `00040`, Postgres/MariaDB `00020`; every schema change is one migration per engine + `just gen` + `just test-pg` / `just test-mariadb`. Every new user action is audit-logged.

### Decide first (record each answer in AGENTS.md, dated, before coding what depends on it)

- [ ] Decide: where the UI lives — recommend Settings → **Developer** group (API keys, Webhooks, Authorized apps) for every user, Admin → **Applications** (OAuth app registry) and Admin → **Integrations** (embeds); update `SETTINGS_NAV`
- [ ] Decide: API key format — recommend `bdk_<8-char prefix>_<32 random bytes base64url>`, store SHA-256 of the whole key + the prefix (shown in lists, used for lookup), secret shown once
- [ ] Decide: scope list — recommend `<resource>:read` / `<resource>:write` from `routes.go` resources (write implies read), `me:read|write`, no scope ever reaches `sessionOnly` routes; Admin routes: none in v8, or `admin` scope only on keys of admins?
- [ ] Decide: limits — max keys per user, max expiry (recommend 365 days, "no expiry" allowed?), per-key rate limit (recommend 600 req/min)
- [ ] Decide: webhooks scope — recommend per-user webhooks that receive only events about what the owner can view at delivery time (RBAC per event), admins may add instance-wide ones; which event types are offered (`events.Types` minus `lock.*`?)
- [ ] Decide: webhook payload — recommend the `events.Event` JSON only (ids, fields, no content; receiver fetches via API with a key), headers `X-Bedocu-Event`, `X-Bedocu-Delivery`, `X-Bedocu-Signature: sha256=<hex HMAC of timestamp.body>`, `X-Bedocu-Timestamp`
- [ ] Decide: webhook durability — the bus is in memory; recommend a subscriber that writes each matching delivery to `webhook_deliveries` (DB queue) and a worker that sends it; events still in the bus buffer at a crash are lost (document it)
- [ ] Decide: retry policy — recommend 8 attempts, exponential backoff 10 s → ~6 h, timeout 10 s, 2xx = ok, 410 = disable endpoint, auto-disable after N consecutive failures, delivery log retention 14 days
- [ ] Decide: webhook target safety (SSRF) — recommend `https://` only (http for localhost only with an env switch), block private/loopback/link-local IPs after DNS resolve unless `BEDOCU_WEBHOOK_ALLOW_PRIVATE=true`, no redirects
- [ ] Decide: OpenAPI source — recommend generated from the route registry plus per-route request/response Go types (`rt.handle(..., doc(Req{}, Resp{}))`, reflection over json tags), served at `GET /api/v1/openapi.json`; no Swagger UI (heavy, CDN/inline scripts break CSP) — own lightweight docs page or a static page?
- [ ] Decide: OAuth provider — recommend authorization code + PKCE (S256) only, no implicit/password grants, access token 1 h + rotating refresh token 30 days, tokens use the same Bearer path and scopes as API keys; who registers apps (recommend admins only); consent screen remembers the grant per user+app+scopes
- [ ] Decide: embed providers and configuration — recommend a fixed built-in list (YouTube, Vimeo, Loom, Figma, draw.io/diagrams.net, Google Docs/Sheets/Slides, CodePen) enabled through env `BEDOCU_EMBEDS=youtube,figma,…` (v4.1.0 rule: no instance-wide GUI settings layer without asking), or an admin GUI?
- [ ] Decide: embed syntax — recommend a bare provider URL alone on a line (becomes an embed) plus an `embed` fence for options; shown on the public share page or as a link only?
- [ ] Decide: plugin model — recommend out-of-process plugins over HTTP (webhooks + API keys/OAuth + embeds); Go plugins need cgo, WASM breaks the CSP

### API keys

- [ ] Migration `api_keys(id, user_id → users CASCADE, name, prefix UNIQUE, key_hash, scopes, expires_at NULL, created_at, last_used_at NULL, last_used_ip, revoked_at NULL)` (3 engines) + queries + `just gen`
- [ ] `internal/apikeys`: generate, hash, parse, lookup by prefix + constant-time hash compare, expiry/revoke checks, scope parsing/validation against `httpapi.Resources`
- [ ] `last_used_at` / `last_used_ip` updated at most once a minute per key (like sessions), off the request's critical path
- [ ] API: `GET/POST /api/v1/me/api-keys`, `PATCH /api/v1/me/api-keys/{id}` (name), `DELETE /api/v1/me/api-keys/{id}` (revoke); POST answers the key once (`Cache-Control: no-store`); all `sessionOnly`
- [ ] Admin: list/revoke any user's keys in the user detail sheet (`GET/DELETE /api/v1/admin/users/{id}/api-keys…`); disabling or deleting a user revokes their keys
- [ ] Audit `settings/api_key_create`, `api_key_rename`, `api_key_revoke`, `admin/user_api_key_revoke` (meta name, prefix, scopes; never the key)
- [ ] Settings → Developer → API keys UI: create dialog (name, scopes checklist per resource read/write, expiry), copy-once panel, list (prefix, scopes, last used, expires), revoke confirm

### Bearer authentication

- [ ] `LoadAPIKey` middleware in `protectAPI` before `auth.CSRF`: `Authorization: Bearer bdk_…` → user in context with a `Credential{Kind: api_key|oauth, ID, Scopes}`; a Bearer request skips CSRF and ignores the cookie; an invalid/expired key = `401 invalid_token` (`WWW-Authenticate: Bearer`)
- [ ] `requireScope` implemented: Bearer requests need the route's `<resource>:<read|write>` scope (`403 insufficient_scope`), refused on `sessionOnly` routes (`403 session_required`); cookie sessions unchanged
- [ ] `RequirePasswordChanged`: read the allowed routes from the registry instead of `passwordChangeAllowed`; decide whether a key of a user with `must_change_password` works (recommend: refused)
- [ ] Disabled user, deleted user, revoked or expired key → `401` on the next request (no cache longer than the request)
- [ ] Rate limit per key (`ipLimiter`-style, keyed by key id) in addition to the per-IP limits; `429` with `Retry-After`
- [ ] Audit: `record()` adds `via: api_key` + key prefix to meta for Bearer requests; failed Bearer auth `auth/api_key_failed` (rate-limited logging)
- [ ] Tests: every route in `routes.golden` × (no scope, read scope, write scope, session-only) table test; CSRF still enforced for cookies; key of a view-only user can't read content

### OpenAPI & developer docs

- [ ] Route registry: optional `doc(...)` option per route (summary, request type, response type, error codes); fill it for the public surface (documents, projects, collections, templates, tags, attachments, search, shares, notifications, me)
- [ ] Generator (`internal/httpapi/openapi.go`): OpenAPI 3.1 from the registry + reflection over json tags, Bearer security scheme with scopes, error schema `{error: {code, message}}`; `GET /api/v1/openapi.json` (public, cached by version)
- [ ] Golden test `testdata/openapi.golden.json` (`-update`) so API changes show in review; test that every documented route exists and every public route is documented
- [ ] Developer docs page (no third-party script, CSP intact): API overview, auth with keys/OAuth, scopes table, pagination/cursors, `If-Match`/409/423, rate limits, errors, link to `openapi.json`
- [ ] DOCUMENTATION.md: API keys, webhooks, OAuth apps, embeds env vars

### Webhooks

- [ ] Migrations `webhooks(id, user_id NULL = instance-wide, name, url, secret (secretbox), event_types, project_id NULL filter, enabled, failure_count, disabled_reason, created_by, created_at, updated_at)` and `webhook_deliveries(id, webhook_id CASCADE, event_seq, event_type, payload, status pending|ok|failed, attempts, next_attempt_at, last_status_code, last_error, created_at, delivered_at)` with index `(status, next_attempt_at)`
- [ ] `internal/webhooks` subscriber: `bus.Subscribe("webhooks", N)`, per event find matching enabled webhooks (cached in memory, reloaded on change), RBAC check of the owner (`rbac.CanAt`/visible set) at enqueue time, insert deliveries in batches (like audit)
- [ ] Sender worker: claims due deliveries, POSTs with HMAC signature + timestamp headers, timeout, retries with backoff, no redirects, SSRF guard (resolve + block private ranges), auto-disable after the threshold (notify the owner)
- [ ] `Seq` gap or subscriber drop → log + a `dropped` counter on the dashboard warnings
- [ ] Delivery log retention job (daily); `ping` test event
- [ ] API: `GET/POST /api/v1/me/webhooks`, `PATCH/DELETE /api/v1/me/webhooks/{id}`, `POST …/{id}/test`, `GET …/{id}/deliveries?cursor=`, `POST …/deliveries/{did}/redeliver`, `POST …/{id}/rotate-secret`; admin equivalents for instance-wide webhooks under `/api/v1/admin/webhooks`
- [ ] Audit `settings/webhook_create|update|delete|test|secret_rotate`, `admin/webhook_*`
- [ ] Settings → Developer → Webhooks UI: form (URL, events checklist, project filter, secret shown once), enable switch, delivery log with status/attempts/response code, redeliver, test button
- [ ] Docs: payload schema per event type, signature verification example (Go, Node, Python), retry policy
- [ ] Tests: signature, retries/backoff with a fake clock, auto-disable, RBAC filtering (webhook owner loses access → no deliveries), SSRF refusals, restart resumes pending deliveries

### OAuth applications

- [ ] Migrations `oauth_apps(id, name, client_id UNIQUE, client_secret_hash, redirect_uris, logo, created_by, created_at, updated_at, disabled_at)`, `oauth_grants(id, app_id, user_id, scopes, created_at, last_used_at)`, `oauth_codes(code_hash, app_id, user_id, scopes, redirect_uri, code_challenge, expires_at)`, `oauth_tokens(id, grant_id CASCADE, kind access|refresh, token_hash, expires_at, revoked_at)`
- [ ] Endpoints: `GET /oauth/authorize` (SPA consent page `/oauth/authorize`), `POST /api/v1/oauth/authorize` (session, CSRF: approve/deny), `POST /api/v1/oauth/token` (code + PKCE, refresh rotation; form-encoded, no CSRF, client auth), `POST /api/v1/oauth/revoke` (RFC 7009); metadata `/.well-known/oauth-authorization-server`
- [ ] Exact redirect URI match, state passthrough, code single-use 10 min, refresh reuse detection revokes the grant
- [ ] Bearer middleware accepts OAuth access tokens (same scopes, `via: oauth` + app name in audit)
- [ ] Admin → Applications UI: register app (name, redirect URIs, logo), secret shown once, rotate secret, disable, list of users who authorized it
- [ ] Settings → Developer → Authorized apps: list grants (app, scopes, last used), revoke
- [ ] Consent page: app name/logo, requested scopes in plain words, signed-in account, approve/deny
- [ ] Audit `admin/oauth_app_create|update|delete|secret_rotate`, `auth/oauth_grant`, `settings/oauth_grant_revoke`
- [ ] Tests: full code+PKCE flow, wrong verifier, wrong redirect URI, expired code, refresh rotation + reuse, revoked grant → 401, scope narrowing

### Embeds

- [ ] Provider registry in Go (`internal/embeds`: id, label, URL patterns, embed URL builder, frame origins) and the same rules on the client (`features/embeds/`), like tags
- [ ] Config: enabled providers (per the Decide item), exposed in `GET /api/v1/config`
- [ ] CSP: `frame-src` built from the enabled providers' origins only (`'none'` when none); test that a disabled provider's origin never appears
- [ ] Preview: markdown-it rule turns a matching URL/fence into a sandboxed `<iframe sandbox="allow-scripts allow-same-origin allow-popups" loading="lazy" referrerpolicy="no-referrer">` after DOMPurify (iframe allowed only with an enabled provider's `src`); unmatched → plain link
- [ ] Click-to-load placeholder (no third-party request until the reader clicks), per-user preference to always load?
- [ ] Editor: toolbar/completion to insert an embed; public share page behaviour per the Decide item
- [ ] Admin → Integrations: read-only list of providers and their state (if env-configured)
- [ ] Tests: URL matching per provider, sanitizer refuses other iframes, CSP header per config

### Plugins & wrap-up

- [ ] Plugin model document (DOCUMENTATION.md / developer docs): how an external service uses API keys or OAuth, webhooks and embeds; an example plugin repo or snippet
- [ ] Load test: webhook fan-out with many subscribers/deliveries, Bearer auth overhead per request (`just bench`)
- [ ] Browser check: Settings → Developer (keys, webhooks, authorized apps), Admin → Applications, consent page, embeds in read view/editor preview/public page
- [ ] AGENTS.md v8.0.0 decisions, CHANGELOG.md, README feature list

## v9.0.0 — Track 7: AI

- [ ] AI settings: workspace switch (off by default), provider/model, API key, projects AI may read
- [ ] MCP server (toggle in AI settings): search, read, create, update documents; v8 API keys + user RBAC; audit-logged
- [ ] AI Answers in search from content the user can read, linking the source notes
- [ ] Decide: AI Answers license model (key format, offline verification, expiry) and retrieval — recommend FTS-based retrieval before embeddings
- [ ] Never send content from projects the user can't read; document what leaves the server

## v10.0.0 — Track 8: Internationalization & documentation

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
- [ ] `nix build` fails in the frontend derivation (ENOENT scandir 'dist' in the bedocu:dist plugin); `vendorHash` was computed with `go mod vendor` + `nix hash path`, verify with a full build
- [ ] First release run of `.github/workflows/docker.yml`: add `DOCKERHUB_USERNAME` / `DOCKERHUB_TOKEN` secrets, push a `v*` tag, make the GHCR package public, `docker pull` from both registries on amd64 and arm64
- [ ] `docker compose` with the `data/` bind mount: `data/avatars/` is created at startup (checked only with the binary)
- [ ] Test `MaxMindGeo` against a real GeoLite2-City `.mmdb`

### Owed browser checks

- [ ] Login flow: login → redirect back, logout, expired session → `/login?redirect=…`, error messages
- [ ] v5 auth: email code + magic link (other-browser confirm), `/signup`, Continue with email + Google popup/redirect, Settings → Security (methods, email verify, password, linked accounts), Admin → Users edit, Admin → Authentication (passkeys, conditional UI and OIDC Discover were checked 2026-12-14 in headless Chromium)
- [ ] Sidebar: "shared" icon on role-granted projects and the empty state of a new user
- [ ] Editor attachments: image at caret, PDF appended at end, mixed selection, failed (too large) upload leaves no stray line
- [ ] Collection rename/delete from the row menu, breadcrumb popovers, editor header (LocationPicker) on md screens

### Authentication

- [ ] GitHub SSO template: restrict sign-in to allowed organizations (`read:org`)

### Performance

- [ ] Run `just lighthouse` on login, app shell, read view, editor and `/s/<token>`; record the scores here
- [ ] Index `attachments.uploaded_by` (per engine) if the Admin → Users attachment totals get slow; today each page scans `attachments` once
- [ ] Trim shadcn's `cn` runtime (~14 KB gz): try the `cn/vite` plugin or measure against `clsx` + `tailwind-merge`

### Editor, sidebar & documents

- [ ] Note options menu (⋮): implement Duplicate, Split view, Present and Export (Markdown, HTML, TextBundle, Print), now disabled with "Soon"
- [ ] Sidebar: keep a dragged folder's expanded state where it lands (the Move dialog already does)
- [ ] Sidebar **New** menus: create a note of a given type directly (today only the editor's Type select or `/new?type=`)
- [ ] Breadcrumb popover tree: arrow-key navigation; consider a breadcrumb in the editor header
- [ ] Edit locks: sidebar sees new locks only on list refetch; add a cheap poll if the 423 toast is common (or solve with the live events below)
- [ ] Version history preview: render an old version with its own type (store `type` in `document_versions`), not the note's current one
- [ ] Reconcile: files changed outside the app keep the old `updated_by`; show an "edited outside bedocu" marker
- [ ] Note links: a rename rewrites linking files without a version bump (invisible in their history); skip inline code spans too, not only fences
- [ ] Templates: fill `{{title}}` / `{{project}}` in the editor preview before the first save
- [ ] Templates: a note from a workspace template should rebase hand-written note links (send `template_id`); an upload into an unsaved new template should follow a scope change

### Live events (for Present)

Moved out of v7.0.0 (2026-12-20); build together with **Present** from the note options menu.

- [ ] `GET /api/v1/events`: per-user stream of events for notes the user can view; heartbeat, reconnect with `Last-Event-ID`, no write timeout on this route
- [ ] Live presence and edit locks over the stream (REST endpoints stay as fallback)
- [ ] Push sidebar changes (create/rename/move/archive), lock changes and notifications over the stream; drop the 15 s unread poll
- [ ] Load test with many open streams; record memory per connection here

### Notifications & insights

- [ ] Follow a note: auto-follow (author, after editing), list of followed notes in Settings, notify on move/rename-only saves and outside edits
- [ ] Viewer insights: optional retention for old `document_views` rows
- [ ] Audit log: newest action can be missing for ≤ 1 s; `Flush` before `GET /me/logs` if users notice
- [ ] Log filter by user lists only existing accounts; deleted users show "—"

### Users, attachments, archive, sharing

- [ ] Show other users' avatars (version history, editor footer) once a "can see this user" rule exists, e.g. shared projects
- [ ] Attachments page: list documents linking a file (`_attachments/<stored_name>`) and warn before deleting a linked one
- [ ] Archive: "Empty archive" / bulk permanent delete per project
- [ ] Public share page: server default for note text size and syntax theme
- [ ] Public API rate limiter is in memory per process; revisit only if bedocu ever runs more than one process
