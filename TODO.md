# TODO — bedocu roadmap

Work through the phases in order; each phase should end with a working, testable app.
Conventions and architecture: [AGENTS.md](AGENTS.md). Tick items with `[x]` when done.

---

## Phase 0 — Project skeleton

- [x] `flake.nix` dev shell (go, gopls, golangci-lint, sqlc, goose, air, delve, sqlite, node 24, pnpm, just)
- [x] `AGENTS.md`, `CLAUDE.md`, `TODO.md`
- [x] `git init`, `.gitignore` (`.env`, `data/`, `notes/`, `.go/`, `bin/`, `node_modules/`, `backend/internal/web/dist/*` except `.gitkeep`, `.direnv/`)
- [x] `.envrc` with `use flake` (optional, for direnv users)
- [x] `backend/go.mod` (module `github.com/<owner>/bedocu`), `cmd/bedocu/main.go` with subcommands `serve`, `healthcheck`, `reset-admin`
- [x] `frontend/`: Vite + React + TS (`strict`), TanStack Router + Query, Tailwind v4, shadcn/ui init, Biome
- [x] Vite `outDir` → `backend/internal/web/dist`; dev proxy `/api` → `:8080`
- [x] `justfile`: `dev`, `gen`, `test`, `lint`, `build`, `up`
- [x] `backend/internal/web`: `go:embed` SPA, SPA fallback to `index.html`, immutable caching for hashed assets, precompressed `.br`/`.gz` serving
- [x] `GET /healthz`
- [x] CI-free sanity: `just lint && just test && just build` pass on empty app
- [ ] Optional bundle trim: shadcn's `cn` runtime is ~14 KB gz (engine + full class tables). Try the `cn/vite` build plugin (tables for used classes only), or measure against `clsx` + `tailwind-merge`

## Phase 1 — Config, DB, Docker

- [x] `config.yaml` in repo root with defaults (see "Config reference" below)
- [x] `internal/config`: load defaults → `config.yaml` → `BEDOCU_*` env; validate on startup, fail fast with clear messages
- [x] `.env.example` with every env var, commented
- [x] SQLite open with WAL pragmas; separate write pool (1 conn) and read pool
- [x] goose migrations embedded; run on startup
- [x] `00001_init.sql`: `users`, `roles`, `user_roles`, `categories`, `category_permissions`, `documents`, `document_versions`, `attachments`, `sessions`, `audit_logs`, `user_preferences` (+ indexes). `document_shares` and `documents_fts` come in their own migrations in Phase 9
- [x] sqlc setup (`sqlc.yaml`, `queries/`, `gen/`)
- [x] `Dockerfile`: stage 1 `node:24-alpine` (pnpm build) → stage 2 `golang:1.27-alpine` (`CGO_ENABLED=0`, `-trimpath -ldflags="-s -w"`) → `gcr.io/distroless/static:nonroot`
- [x] `compose.yml`: service `bedocu`, `ports: ["8080:8080"]`, `env_file: .env`, volumes `./notes:/app/notes`, `./data:/app/data`, `./config.yaml:/app/config.yaml:ro`, healthcheck `["/app/bedocu","healthcheck"]`, `restart: unless-stopped`
- [x] Document bind-mount ownership (distroless nonroot = UID 65532) or make UID configurable via `user:` in compose
- [x] Graceful shutdown (SIGTERM): stop HTTP, flush audit log buffer, close DB
- [ ] Verify `docker compose build` on a host with BuildKit/buildx (cache mounts). Checked here only with the classic builder and the `--mount` flags stripped: build OK, image 26.9 MB, runs as 65532, healthcheck OK
- [x] Publish the image (2026-12-08): multi-arch Dockerfile (`$BUILDPLATFORM` stages, Go cross-compile, OCI labels), `.github/workflows/docker.yml` → ghcr.io + Docker Hub (semver/`latest`/`edge` tags, SBOM, provenance), `compose.yml` pulls the image and `compose.build.yml` builds from source, `just image`, `docker-buildx` in the dev shell. Checked locally with buildx 0.38: amd64 image builds (12.3 MB compressed), arm64 cross-build gives an aarch64 static binary, compose with only `compose.yml` + `.env` comes up healthy
- [ ] First release run of `docker.yml`: add `DOCKERHUB_USERNAME` / `DOCKERHUB_TOKEN` secrets, push a `v*` tag, make the GHCR package public, check `docker pull` of both registries on amd64 and arm64
- [x] LICENSE: MIT (2026-12-08), `org.opencontainers.image.licenses=MIT` label

## Phase 2 — Auth, users, sessions

- [x] argon2id password hashing, min length from config
- [x] Admin bootstrap from `BEDOCU_ADMIN_*` when `users` is empty (never overwrite later)
- [x] `bedocu reset-admin` CLI recovery
- [x] Login / logout endpoints, session cookie, session middleware, `last_seen_at` throttled update
- [x] CSRF guard (`X-Requested-With` + `Origin` check) on mutating requests
- [x] Login rate limiting (per IP + per username)
- [x] Session metadata: user agent → OS + browser parsing, IP (honoring `BEDOCU_TRUSTED_PROXIES`), optional GeoIP (`BEDOCU_GEOIP_DB`)
- [x] Session TTL + idle timeout + max sessions per user (oldest evicted)
- [x] Frontend: login page, auth guard on routes, `/me` query
- [ ] Verify the login flow in a browser (`just dev`): login → redirect back, logout, expired session → `/login?redirect=…`, error messages. So far checked only by typecheck, unit tests, build and curl against the binary
- [ ] Test `MaxMindGeo` against a real GeoLite2-City `.mmdb` (only the no-DB path and formatting are unit-tested)
- [x] Audit-log auth events (login ok/failed/rate-limited, logout, reset-admin, bootstrap) once the audit writer exists (Phase 7)

## Phase 3 — Layout shell

- [x] Left collapsible sidebar: logo, collapsible categories stacked vertically, documents inside each, **New Note** button at the bottom → opens empty editor
- [x] Sidebar collapsed state persisted (localStorage)
- [x] Top nav bar on the right: user button (avatar + username + arrow icon) → dropdown **Settings, Archive, Attachments, About, Logout**
- [x] Theme provider (light / dark / system) driven by user preference
- [x] Responsive behavior: sidebar as overlay on narrow screens
- [x] Responsive Settings, Admin, Archive and Attachments pages (375 px without horizontal scroll): page tab strips show only the active tab's label below `sm` (`TAB_LIST`/`TAB_LABEL` in `components/ui/tabs.tsx`); hidden table columns move into the first cell; cards use `px-4` below `sm`
- [x] Avatar image in the top nav once `GET /me` returns the avatar URL (Phase 7). `UserAvatar` already takes `src`
- [x] Phase 5: if the editor binds Ctrl/Cmd+B to bold, call `preventDefault()` in that handler. The sidebar toggle skips events that were already handled
- [x] Phase 7: extend `PATCH /api/v1/me/preferences` (today it accepts only `theme`) and use `useThemePreference` on the settings page
- [x] Phase 10 (CSP): `public/theme-init.js` is a blocking `<script src>`, so no `'unsafe-inline'` is needed for scripts

## Phase 4 — Categories & documents (core)

- [x] Categories CRUD (create/rename/delete-if-empty), slug ↔ directory under `notes/`. **Any user can create a category** and becomes its owner (`categories.owner_id`)
- [x] Name unique per owner; directory slug unique globally with a silent `-2` suffix on collision (no leak of hidden categories)
- [x] Only the owner or an admin can rename or delete a category
- [x] Documents CRUD; filesystem store with atomic write (temp + fsync + rename) + DB metadata
- [x] Path safety: slugify, `filepath.Join`, assert inside notes root (tests for `../` etc.)
- [x] Startup reconcile: index untracked `.md` files, flag missing files
- [x] Migration `00002`: `documents` has no column for the "file missing" flag yet. Add one (e.g. `missing_at INTEGER`) for reconcile
- [x] Optimistic concurrency: `If-Match: <version>` → `409` on conflict; UI conflict dialog
- [x] Edit locks (2026-12-07): in-memory lease per open editor (`internal/locks`, 2 min TTL, 30 s heartbeat, token per editor/tab); `GET/PUT/DELETE /api/v1/documents/{id}/lock`, `423 document_locked` on saves/moves/archive/restore while another editor holds it; editor banner with **Take over** (audit `document/lock_takeover`), "<user> is editing" in the read view. Tests: `locks` unit tests, `TestDocumentLocks`, `TestDocumentLockAccess`, `lib/api/locks.test.ts`; verified in the browser with two users
- [x] Edit locks in the sidebar and read view (2026-12-07): category document lists carry `editing` (lock holder); a note another user is editing shows a lock icon, can't be dragged, and its **Move to…** is disabled; the Move dialog checks the lock when it opens; the read view hides Archive. A stale list still gets the 423 toast, after which the list is refetched
- [ ] Edit locks: the sidebar learns about a new lock only when its document lists refetch (window focus, any move); consider a cheap poll if users hit the 423 toast often
- [x] Sidebar shows only readable categories = **owned ∪ role-granted** (admin: all). Owned categories come first. Role-granted ones get a small "shared" icon. A new user sees an empty state with a **Create category** button
- [x] Inaccessible categories and documents return `404` (not `403`)
- [x] **New Note** is always enabled. The category select lists writable categories (owned plus role `can_write`) and ends with a "+ New category…" option, so a user with no categories can create one inline
- [x] Reconcile renames hand-made directories/files with non-slug names to their slug (`My Notes/Plan A.md` → `my-notes/plan-a.md`, logged). Decided 2026-12-06: keep it, documented in AGENTS.md
- [x] Folders inside a category (2026-12-06): migration `00003` (`documents.folder`, slug unique per category+folder), recursive reconcile (max depth 8, non-slug folders renamed), API `folder` on create/update/list, sidebar folder tree (expanded state per category in localStorage, auto-expands to the active document), folder field with suggestions in the editor, `/new?folder=`
- [x] Read view location breadcrumb (2026-12-07): each segment (category, folder) opens a popover tree of that category/folder (`DocumentBreadcrumb`), the note's folders pre-expanded and the note focused; the category popover also lists the other visible categories (documents load on expand), so notes can be browsed with the sidebar hidden. Also on the view-only screen
- [ ] Breadcrumb tree: arrow-key navigation (today Tab/Enter/Escape); the editor's header has no breadcrumb (it has the category/folder pickers)
- [ ] Sidebar: "New note here" action on a folder row (links to `/new?category=&folder=`); folder move as a whole (to another parent or category)
- [x] Inline rename in the sidebar (2026-12-07): a click on the name text of a category or folder row (or F2, or the category's ⋯ → Rename) swaps the name for an input; a click elsewhere on the row (chevron, icon, empty space) still toggles it; Enter or blur saves, Escape cancels, a failed Enter keeps the input open with a toast. Folders: `POST /api/v1/categories/{id}/folders/rename` (`{folder, name}` → `{folder}`, write access; `notes.RenameFolder` moves the directory and every active document in it or below, bumps their version, `409 folder_taken` if the target exists; archived notes keep their old folder; audit `category/folder_rename`). The expanded-folder state and an open note's URL follow the rename
- [x] Sidebar drag and drop (2026-12-07): drag a note onto a category (→ its root) or a folder (the innermost one under the pointer wins); collapsed targets open after ~600 ms, read-only categories and the note's own place don't accept the drop. Native HTML5 DnD, no library (`features/sidebar/document-dnd.tsx`). `POST /api/v1/documents/{id}/move` (`{category_id, folder}` + `If-Match`) moves without sending content (`notes.MoveDocument`; a move alone doesn't force a version snapshot); a stale version is retried once on the client. An open read view/editor follows the move (URL, pickers)
- [x] Sidebar move without a mouse (2026-12-07): document rows in writable categories have a "⋯" menu with **Move to…** (`MoveDocumentDialog`: category select + folder input with suggestions, `POST /documents/{id}/move`), so moving works on touch screens and from the keyboard. `FolderInput` moved out of the editor into `features/documents/FolderInput.tsx`
- [ ] Files changed outside the app keep the previous `updated_by` (reconcile only bumps `updated_at`/version); consider an "edited outside bedocu" marker
- [x] Max document size is configurable: `notes.max_document_mb` / `BEDOCU_MAX_DOCUMENT_MB` (default 5, 1–64); applies to API saves and to files indexed by reconcile
- [ ] Phase 3 sidebar: visually verify the "shared" icon for role-granted categories and the empty state (checked here only: owned-first order, rename/delete menu, document links, via headless Chrome)

## Phase 5 — Editor

- [x] Monaco (self-hosted, Markdown only, lazy-loaded route chunk)
- [x] Header: document title input + category select
- [x] Toolbar: bold, italic, strikethrough, H1–H3, link, image, inline code, code block, quote, bullet / numbered / task list, table, horizontal rule — each wraps selection via Monaco edits; keyboard shortcuts
- [x] Fullscreen toggle (editor + preview fill the viewport, Esc exits)
- [x] **Preview** toggle: split view, live markdown-it render (debounced ~150 ms), DOMPurify, shiki highlighting, synced scroll (nice-to-have)
- [x] Autosave (pref, default on, ~1 s debounce, single in-flight request) / manual Save button + `Ctrl/Cmd+S` when off; "Saving… / Saved" indicator
- [x] Note text size from preferences (applies to editor and preview)
- [x] Editor syntax theme from preferences (Monaco theme + matching shiki theme)
- [x] **Version history**: list versions (date, author), view a version read-only, diff against current (Monaco diff editor), restore
- [x] **Copy link**: copies `BEDOCU_BASE_URL/d/<doc-id>` to clipboard + toast (public link option comes in Phase 9)
- [x] Footer: "Last modified — <date per user prefs> — by <username>"
- [x] Footer stats on the right (read view and editor): words, characters, paragraphs, reading time (`features/editor/stats.ts`, Markdown syntax not counted, ~220 words/min)
- [x] Image paste / drag-drop in editor → upload as attachment → insert a relative Markdown link (`../` per folder level of the document, see AGENTS.md)
- [x] Editor toolbar **Attach files** button (paperclip, multiple files, `accept` = allowed upload types). Placement rule for picked, pasted and dropped files (decided 2026-12-07): images are embedded at the caret (current line), other files are linked as a paragraph at the end of the note; a failed upload removes its placeholder line
- [ ] Verify in a browser: attach image at caret, attach PDF → appended at end, mixed selection, failed upload (too large) leaves no stray line
- [x] Trim the Monaco chunk, keeping the diff editor (decided 2026-12-06). Measured per feature: the optional contributions are only ~3% of the chunk; folding and links were dropped (788 → ~775 KB gz). The rest is Monaco core (`editor.api` statically includes the diff editor, lists, quick input), so a real cut would mean replacing Monaco (a stack change)
- [x] Rewrite attachment links when a document moves to another folder or category: the server rebases relative `_attachments/` links on save and, on a category move, copies the linked files and rows into the new category (decided 2026-12-06). The editor adopts the rebased content; the preview and uploads resolve against the saved location until the move is saved
- [x] Restoring a version written in another folder or category rebases its attachment links (2026-12-07): migration `00009` adds `document_versions.category_id`/`folder` (where the content was written; NULL for older versions, which restore as written). `RestoreVersion` passes it as `UpdateInput.From`, so `UpdateDocument` rebases from there and, for another category, copies the linked attachments as on a move
- [x] Syntax themes and fenced-code languages are a curated list (`features/editor/highlight.ts`: 20 themes, ~37 grammars); the Settings page (Phase 7) should offer exactly `SYNTAX_THEMES`, and the backend could validate `syntax_theme` against it
- [x] Line-anchored synced scroll (2026-12-07): with a synced preview, markdown-it marks blocks with `data-line` (`createMarkdown(_, { sourceLines: true })`); the editor reports its top source line (with the fraction of a wrapped line) and the preview interpolates between the blocks around it (`features/editor/scroll-sync.ts`). Both ends follow the scroll ratio; block positions are re-measured after a render or resize (images loading). Highlighted fences have no anchor and are interpolated
- [x] Two-way synced scroll (2026-12-07): scrolling the preview scrolls the editor too. `editorLineAt` (`scroll-sync.ts`) inverts `previewScrollTop` by block offset, Preview reports it through `onScrollSync`, and the editor applies it with `EditorHandle.scrollTo`. A scroll one side sets programmatically is not echoed back (the editor skips its own `setScrollTop`, the preview skips the scrollTop it was set to).
- [x] Restore brings back both content and title (renames the file). Decided 2026-12-06: keep it
- [x] Version history: show a title diff when the version's title differs from the current one
- [x] Read view by default (decided 2026-12-06): `/d/<id>` shows the rendered note (no Monaco); **Edit** / `E` opens `/d/<id>?edit=true` for writers; **Done** saves pending changes and returns. Read-only users never get the editor
- [x] **Copy link** gives the readable path `/docs/<category>/[<folder>/...]<doc>` (decided 2026-12-06); `/d/<id>` keeps working
- [x] The address bar shows the full path `/docs/<category>/[<folder>/...]<doc>` for the open note, in the read view and the editor (decided 2026-12-07). The id rides in history state; a rename or move replaces the URL without remounting the editor; `/d/<id>` redirects to the path
- [x] Fix: leaving an open note (logo, sidebar, any other page) bounced back to the note. The URL sync ran against the router's next location while the old match was still on screen; it now only follows the entry its own match renders (`useEntryDocId` in `routes/_app/docs/$.tsx`)
- [x] Old readable `/docs/...` links keep working (2026-12-07): migration `00007` adds `document_paths` (old path → document) filled by the `documents_path_history` trigger on any path change of an active note (rename, move, folder or category rename). `GET /api/v1/documents/resolve?path=` (view access, else 404) prefers the note at the path now; the client asks it when a pasted path isn't found locally, then the URL follows the note to its current path. Archived notes don't resolve
- [x] **Close** button and `Esc` leave the editor without saving (Esc exits fullscreen first; dialogs, menus and Monaco widgets keep their own Esc). Unsaved changes ask "Discard?" first, and autosave pauses while asking; what autosave already saved stays
- [x] Leaving the editor with unsaved changes asks first (2026-12-07): `LeaveGuard` (TanStack Router `useBlocker`) shows "Discard unsaved changes?" on in-app navigation when autosave is off (autosave flushes on the way out), and on `/new` with unsaved text. The URL following the note after a save (rename/move) is not blocked
- [x] `/new` has the same header actions as the editor of a saved note (2026-12-07): **Close** (or Esc) goes back without saving (asks first when there is text), **Done** creates the note and opens its read view, **Save** creates it and keeps editing; share, version history and archive show disabled until the first save

## Phase 6 — Roles & admin

- [x] Built-in roles `admin`, `user` (non-deletable, non-renamable); custom roles CRUD (**New Role** button). `rbac.Manager`, `/api/v1/admin/roles`
- [x] Assign roles to categories with `can_read` / `can_write` (any category, including user-created ones; this is how a private category gets shared). `can_write` implies read; both off removes the binding. The `admin` role can't be bound (it already sees everything); binding the built-in `user` role shares a category with every user
- [x] **View** access level (decided 2026-12-07): a role binding with neither `can_read` nor `can_write` is view-only. The user sees the category and its document titles (sidebar eye icon), but opening a note shows a lock screen (`403 view_only` + summary); content, versions, attachments, search, backup and archive are excluded. Admin roles table has View / Read / Write columns and a "View (titles only)" option; `PUT /admin/roles/{id}/categories/{cid}` accepts `can_view`. Tests: `rbac` (view cases), `TestViewOnlyAccess`, admin share flow
- [x] Admin: list all categories with owner, transfer ownership. Transfer is refused with `409 category_name_taken` when the new owner already has a category with that name (rename first); the directory slug never changes
- [x] `rbac.Can()` single check point; tests for every action × (admin | owner | role view | role read | role write | no access), plus bindings managed through `rbac.Manager` driving `Can`
- [x] Admin panel (`/admin`, lazy route chunk, "Admin" in the user menu for admins only): users list, create user (username, email, display name, generated temp password, roles), edit roles, disable/enable, reset password, delete. Disabling revokes the user's sessions in the same transaction; login answers `account_disabled`. Deleting moves owned categories to the first remaining admin (a name the admin already uses gets ` (<username>)` appended), documents/versions/attachments keep their rows with `created_by`/`updated_by` = NULL ("deleted user"). Admins can't disable or delete their own account from the panel
- [x] Guard: last admin cannot be deleted / demoted / disabled (`409 last_admin`; counts only active admins; checked inside the write transaction)
- [x] Admin can view and revoke any user's sessions (single + all; revoking your own "all" keeps the current session)
- [x] Admin UI: binding the built-in `user` role asks for confirmation ("Share … with every user?") and its card shows a warning (decided 2026-12-06: allowed, with a warning)
- [ ] Admin: edit a user's email / display name (create sets them; Phase 7 profile covers self-service)
- [x] Show "deleted user" for documents whose `created_by`/`updated_by` is NULL wherever authors are displayed (API already returns `null`; check the editor footer and version list once Phase 5 lands)

## Phase 7 — Settings

### Profile

- [x] Change avatar (upload, size/type limit, resized to e.g. 256×256 server-side; default generated avatar from initials)
- [x] Profile information (display name, email)
- [x] Change username (unique, audit-logged)
- [x] Change password (requires current password; revokes other sessions)

### Sessions

- [x] Active sessions list: OS, browser, IP, location, "signed in X ago", "last active X ago", current session badge
- [x] Revoke single session / revoke all others

### User Logs

- [x] Async batched audit writer + retention job
- [x] Log every meaningful action (login/logout/failed login, doc create/update/archive/restore/delete, category/role/user changes, settings changes, backup download, attachment upload/delete)
- [x] Table with cursor pagination; filters: date range, level (`info|warn|error`), category (`auth|document|category|settings|admin|attachment|session`)
- [x] Admin can view logs of all users (extra user filter)
- [x] Audit-log the Phase 6 admin actions (category `admin`): user create / roles change / disable / enable / password reset / delete (with categories transferred), session revoke (single, all), role create / rename / delete, role-category binding set / remove, category ownership transfer. Handlers are in `internal/httpapi/admin_users.go` and `admin_roles.go` (done: `logAdmin` in both files)

### User Preferences

- [x] **General:** preferred theme (light/dark/system), date format (e.g. `DD.MM.YYYY`, `YYYY-MM-DD`, `MM/DD/YYYY`), time format (24h/12h), first day of week (Monday/Sunday)
- [x] **Notes:** autosave toggle (default on — "saves your note as you type; turn off to save only when you press Save"), note text size, Markdown syntax theme
- [x] **Account management:** Delete account (password confirmation; owned categories transfer to the first admin; documents stay, attributed to "deleted user"; last admin blocked), **Backup** → streams a zip of all readable `.md` files **and their attachments** (`<category>/[<folder>/]<doc>.md`, `<category>/_attachments/...`) and triggers the browser download
- [x] **Backup import** (Settings → Account → Import backup): `POST /api/v1/me/backup/import` restores a backup zip (own or from another instance) into matching writable categories or new owned ones, with a conflict mode (keep mine / replace / keep both) and a per-file report. Backup zips now carry a `.bedocu.json` manifest so names and titles survive. Tests: `TestBackupImportRoundTrip`, `TestBackupImportForeignZip`, `TestBackupImportRejects`, `notes` import tests
- [x] Preferences defaults come from server config; stored per user in `user_preferences`
- [x] **Viewer insights** (2026-12-08): the read view records who read a note (`document_views`, migration `00010`; reopening within 30 min counts once) and writers see a **Viewers** popover (views, readers, per user last read and count; `GET/POST /api/v1/documents/{id}/views`, `internal/insights`). Settings → Preferences → Privacy → **Viewer insights** (`viewer_insights`, default `defaults.viewer_insights` / `BEDOCU_DEFAULT_VIEWER_INSIGHTS`) opts a user out: their views are not recorded, past ones are hidden, and they see no insights. Tests: `TestViewerInsightsAPI`, `TestViewerInsightsDefaultOff`, `TestRecordCountsAfterGap`
- [x] **Viewer presence** (2026-12-08): read view heartbeats `PUT /api/v1/documents/{id}/presence` (30 s, lease 75 s, in memory); writers see who is reading the note right now as avatars with a green ring in the toolbar and "Viewing now" + ring in the Viewers popover. Opted-out users are never shown. Tests: `TestPresenceAPI`, `TestPresenceLapses`
- [x] **@mentions, note links, backlinks, notifications** (2026-12-08): `@` in the editor (Monaco suggest) offers the category's readers (`GET /api/v1/categories/{id}/members`) and notes; a note is inserted as a relative `.md` link. Links follow renames/moves of notes, folders and categories (`document_links`, files rewritten) and saves heal stale ones (`document_paths`). Read view: in-app note links, mention chips, **Linked from** (`GET /api/v1/documents/{id}/backlinks`). Bell in the top bar (`/api/v1/me/notifications`, `internal/notify`, 90-day retention). Migration `00011`. 2026-12-09: red "new" badge cleared by opening the panel (`seen_at`, `POST .../seen`, migration `00012`) and × to dismiss (`DELETE .../{id}`). Tests: `TestLinksFollowMoves`, `TestMentionNotifications`, `TestReconcileIndexesRefs`, `TestBacklinksAndMembersAPI`, `TestNotificationsAPI`, `mentions.test.ts`
- [x] **Follow a note** (2026-12-09): bell toggle in the read view (`GET/PUT/DELETE /api/v1/documents/{id}/subscription`, read access); a save by someone else that changes content or title notifies followers who can read it (kind `change`, one unread per user and note, `notes.ChangeNotifyGap`). Migration `00013`. Tests: `TestSubscriptionNotifications`, `TestSubscriptionAPI`
- [x] **Silent notifications** (2026-12-09): preference `silent_notifications` (default `defaults.silent_notifications`, env `BEDOCU_DEFAULT_SILENT_NOTIFICATIONS`, migration `00014`). Notifications are still recorded and listed, but `unseen` is reported as 0 (no badge, crossed-out bell); changing the preference marks everything seen. Tests: `TestSilentNotificationsAPI`
- [x] **Note options menu (⋮)** (2026-12-09): `DocumentMenu` in the read view and editor header lists Duplicate, Subscribe, Templatize, Split view, Present and Export (Markdown, HTML, TextBundle, Print). Only Subscribe works; the rest are disabled with "Soon". On phones (< md) the header keeps only Share and Viewers (plus Edit / Done / Save); Linked from, Version history and Archive move into the menu (`ArchiveDialog` is controlled for that). Nothing opens sideways on phones: Export is listed inline and Linked from opens a bottom sheet

### Follow-ups found in Phase 7

- [ ] "First day of the week" is stored but not used yet: the log filter uses native `<input type="date">`, whose calendar follows the browser locale. Use it once a custom date picker or calendar view exists
- [ ] Audit entries are written in batches (≤ 1 s), so the newest action can be missing from the log table right after it happens. Consider a `Flush` before `GET /me/logs` if users notice
- [ ] Avatars are served only to their owner and admins (`GET /api/v1/users/{id}/avatar`). Show other users' avatars (version history, editor footer) once there is a "can see this user" rule, e.g. shared categories
- [ ] Log filter by user shows only accounts that still exist; entries of deleted users show "—" (anonymous failed sign-ins show the attempted username from `meta`)
- [ ] Mentions: notifications are in-app only (no e-mail); there is no per-user opt-out yet
- [ ] Follow a note: no auto-follow (e.g. for the author or after editing) and no list of followed notes in Settings; a moved/renamed-only save and outside edits (reconcile) notify nobody
- [ ] Note options menu: implement Duplicate, Templatize, Split view, Present and Export (Markdown, HTML, TextBundle, Print); they are listed but disabled
- [ ] Note links: a rename rewrites linking files without a version bump, so it does not show in their history; links inside inline code spans are rewritten too (only fenced code is skipped)
- [ ] Viewer insights: no retention yet (one row per reader and note, so it stays small); add a cleanup if old reads should expire
- [ ] Verify `docker compose` with the avatars volume: `data/avatars/` is created at startup inside the `data/` bind mount (checked only with the binary)

## Phase 8 — Archive, Attachments, About

- [x] **Archive:** archived documents list, restore, permanent delete (admin or write permission)
- [x] **Attachments:** list of uploaded files (name, size, document, uploader, date), preview images, download, delete; size limit from config
- [x] Audit-log archive restore, permanent delete and attachment delete when those endpoints land (`record(d, r, audit.Entry{...})` in `internal/httpapi/audit.go`; categories `document` / `attachment`)
- [x] **About:** app version (injected via `-ldflags`), build date, Go version, links
- [ ] Attachments page: show which documents link to a file (scan document content for `_attachments/<stored_name>`) and warn before deleting one that is still linked; today the dialog only gives a generic broken-link warning
- [x] Archive retention (2026-12-07): archived documents are deleted for good after `notes.archive_retention_days` (`BEDOCU_ARCHIVE_RETENTION_DAYS`, default 30, 0 = keep forever); hourly job `notes.RunArchiveRetention`, audit `document/archive_expire`, the Archive page shows "Deleted in N days". Test: `TestPurgeExpired`
- [ ] Archive: "Empty archive" / bulk permanent delete for a category (today one document at a time)
- [x] ~~Attachments page: upload needs a specific writable category picked in the filter~~ Obsolete (decided 2026-12-07): uploads happen only in the editor; the Attachments page lists, previews, downloads and deletes

## Phase 9 — Search & public sharing

### Search (SQLite FTS5)

- [x] Migration: FTS5 table `documents_fts(title, content)` keyed by `documents.id` (rowid), tokenizer `unicode61 remove_diacritics 2` (`00004_documents_fts.sql`, plus `prefix='2 3'` for short prefixes)
- [x] Update the FTS row in the same transaction as the document's metadata on create, update and rename. Delete it on permanent delete. Exclude archived documents (archive removes the row, restore re-indexes; `notes.FTSIndex` / `notes.FTSRemove`)
- [x] Rebuild the index during startup reconcile (covers `.md` files edited outside the app): new and changed files are indexed inline; a final pass (`syncFTS`) drops stale entries and indexes active documents without one (e.g. first start after the migration)
- [x] `GET /api/v1/search?q=&category=&cursor=&limit=`: prefix matching (`term*`), ranked by `bm25()` with title weighted higher than content, `snippet()` with highlighted matches (returned as `[{text, match}]` parts; offset cursor because bm25 ranks can shift between pages)
- [x] Filter results with the RBAC readable-category set **in SQL**, not after the query, so pagination stays correct (`rbac.ReadableIDs` → `json_each` inside the FTS query)
- [x] Test Serbian Latin diacritics: `čćšžđ` ↔ `ccszd`. `đ` is folded explicitly at index and query time; snippets are mapped back to the original spelling
- [x] UI: search field in the top nav bar plus a `Ctrl/Cmd+K` command palette. Debounce ~200 ms, keyboard navigation, result → open document, show the category and a snippet (inside the editor `Ctrl/Cmd+K` stays "insert link")
- [x] Benchmark: under 50 ms for 10k documents (`BenchmarkSearch10k`: 0.07–5.3 ms per query on an i7-13700K, worst case a term in every document)
- [x] Snippets show raw Markdown syntax (`#`, ```` ``` ````, link URLs) and link targets are indexed: the index now holds `foldText(plainText(content))` (`notes/plaintext.go` blanks syntax rune-for-rune, so snippets still map back to the original spelling); migration `00008_fts_plain_text.sql` empties the index so startup reconcile re-indexes everything
- [x] Search results don't show which words matched in the title: highlighted client-side (`features/search/highlight.ts`, same folding and prefix rule as the backend)

### Public read-only links

- [x] Migration: `document_shares(id, document_id, token, created_by, created_at, expires_at NULL, revoked_at NULL)`. Token is 32 random bytes, base64url (`00005_document_shares.sql`; the token is stored in clear so managers can copy the link again)
- [x] Global switch `BEDOCU_PUBLIC_SHARING=true|false`. When off, every `/s/*` returns 404 and the UI hides the option (also `/api/v1/public/*` and the share management routes)
- [x] Only the category owner, users with role `can_write` on it, or an admin can create or revoke a public link
- [x] Editor "Share" menu: **Copy internal link** (`/d/<id>`, needs login) and **Create / copy / revoke public link**, with optional expiry (never, 1 day, 7 days, 30 days). In both the read view and the editor (`features/documents/ShareMenu.tsx`); the internal link is the readable `/docs/...` path. One live public link per note (`409 share_exists`)
- [x] `GET /api/v1/public/shares/{token}` (no auth): title, rendered-ready Markdown, last modified. Rate-limited per IP (`sharing.public_rate_limit_per_min`)
- [x] Attachments of a shared document are reachable only through `/api/v1/public/shares/{token}/attachments/{name}` (stored name, like the authenticated route), never through the authenticated attachment URL. Only attachments the document links to (outside fenced code) are served
- [x] SPA route `/s/:token`: minimal read-only page with the same markdown-it, DOMPurify, and shiki pipeline. No sidebar and **no Monaco chunk** (checked in headless Chrome: no `/me` call, no Monaco request)
- [x] Headers on public responses: `X-Robots-Tag: noindex`, `Referrer-Policy: no-referrer` (API and the `/s/` page)
- [x] Archiving or deleting a document disables its shares. Audit-log share create, revoke, and expiry (archive revokes in the same transaction, a restore does not re-publish; permanent delete cascades; a 10-minute sweep marks expired links and logs `share_expire`)
- [x] Admin view: list of all active public links, with revoke (Admin → Public links)
- [ ] The public page uses the default note text size and a light/dark GitHub syntax theme (no user preferences without a login); consider a server default
- [ ] Rate limiter for the public API is in memory per process (fine for the single-container deploy)

## Phase 10 — Performance & hardening

- [x] Bundle budget check: initial JS (without Monaco) < 150 KB gzipped; Monaco chunk loaded only on editor route (`build/budget.ts`, enforced by every `pnpm build`; now 118.9 KB)
- [x] Lighthouse / web-perf pass on login, sidebar, editor (headless Chrome over CDP, slow 4G + 4× CPU: login cold FCP/LCP 1.46 s with 123 KB JS; app shell FCP 1.18 s; read view LCP 1.63 s without Monaco; editor ready 4.0 s; public page LCP 0.72 s without Monaco; no CSP violations or errors)
- [x] Go benchmarks for document save + list endpoints (`just bench`); `pprof` behind admin-only flag (`BEDOCU_PPROF`)
- [x] Security headers (CSP without `unsafe-inline` for scripts, `Referrer-Policy`, `X-Frame-Options: DENY`)
- [x] Load test: 50 concurrent editors autosaving (`just loadtest`; 1000 saves in ~0.7 s, p99 ~60 ms, no errors)
- [x] Backup/restore round-trip test (zip → fresh instance → reconcile; attachment links still resolve; search index rebuilt)
  - [x] Startup reconcile indexes untracked `_attachments/` files (before, restored attachments answered 404)
- [x] `packages.default` in `flake.nix` (`buildGoModule` + pnpm deps) so `nix build` produces the binary
- [x] The first visit to the app shell fetches ~33 small route chunks (TanStack `autoCodeSplitting`); group the shared UI chunks or add modulepreload so slow links pay fewer round trips (`build/chunks.ts`: app shell 26 → 15 chunks, editor 36 → 19, initial JS 2 chunks; login and public page +0.5 KB. Measured: shell requests 33 → 22, FCP 1.18 → 0.92 s)
- [x] The login page logs a `401 /api/v1/me` console error (the session probe); answer the anonymous probe without an error status, or skip it when no session cookie hint exists (`GET /api/v1/auth/session` → `{"user": null}`)
- [x] Optional camelCase support for API request bodies: keys in camelCase, PascalCase, kebab-case or UPPER_SNAKE are rewritten to snake_case before decoding (`internal/httpapi/jsonkeys.go`; 0 allocs for snake_case bodies)
  - [x] Same for `config.yaml` keys and `BEDOCU_*` env names: other spellings of a known name are matched case-insensitively with `_`/`-` ignored (`internal/config/casing.go`); YAML error line numbers are kept
- [ ] Run a real Lighthouse audit and record the scores here. `just lighthouse <url> [session]` is ready (Lighthouse 13.7.0 via `pnpm dlx`, since nixpkgs has no package for it; system Chrome); it still has to be run on login, app shell, read view, editor and `/s/<token>`

## Roadmap after v1.0.0 — one major release per track

v1.0.0 is the current release (Phases 0–10). Each track below is **one major release**, worked through in order and shipped as `vN.0.0` when every unchecked item in it is done:

| Track | Release | Theme |
| --- | --- | --- |
| 1 | **v2.0.0** | Data & content structure |
| 2 | **v3.0.0** | Authentication & access control |
| 3 | **v4.0.0** | Workspace settings & branding |
| 4 | **v5.0.0** | Editor & content features (moved into v2.0.0 → v2.3.0) |
| 5 | **v6.0.0** | Live collaboration |
| 6 | **v7.0.0** | Developer platform & integrations |
| 7 | **v8.0.0** | AI |
| 8 | **v9.0.0** | Internationalization & documentation polish |

**End state: v9.0.0.** Rules for every track:

- Start a track with its **decisions** (the `Decide:` items). Record each answer in AGENTS.md (dated, like the existing "decided" notes) before writing code that depends on it.
- Work on `main`; tag `vN.0.0-rc.1`, `-rc.2`, … for testing, and `vN.0.0` once the track is done, `just lint` + `just test` pass and the docs are updated. Fixes after the release ship as `vN.0.x`; small extras that don't belong to the next track as `vN.x.0`.
- Every new setting goes into the config struct, `config.yaml` and `.env.example`; every new table into a new numbered migration; every new user action into the audit log.
- Keep the performance rules: new UI is lazy-loaded per route, the 150 KB initial-JS budget stays, and any frontend dependency over ~50 KB gzipped needs approval first.

### v2.0.0 — Track 1: Data & content structure

The foundation: everything after this depends on the new hierarchy and the database options.

**Decisions first**

- [x] Decide: the "No database required (plain text files)" claim conflicts with SQLite/PostgreSQL/MariaDB. Options: (a) drop the claim, (b) offer an optional flat-file storage backend, (c) keep it only as a Markdown export/import format. Recommendation: (a) + (c): documents already live as plain `.md` files under `notes/` and the backup zip is already a Markdown export/import, so reword the claim to "documents are plain Markdown files" instead of building a third storage backend
- [x] Decide: how the existing nested **folders** (up to 8 levels) fit into Project → Collection → Category. Options: keep folders inside a category, or replace folders with the new levels. Recommendation: keep folders inside a category, so a v1 category with folders migrates without losing structure
- [x] Decide: the v2 on-disk layout (needs approval, it changes `notes/`). Proposal: `notes/<project>/<collection>/<category>/[<folder>/...]<doc>.md`, with `_attachments/` at the project level so links survive moves inside a project
- [x] Decide: where a v1 category lands. Proposal: each v1 category becomes a project with one default collection and one default category; its folders move under that category
- [x] **Revised 2026-12-10:** the hierarchy is Project → Collection → Folder → Document, with no Category level. Folders live inside a collection, documents may sit at any level, and a v1 first-level folder becomes a collection in SQL, so no file moves (supersedes the three items above)
- [x] Decide: who may edit permissions from the side panel (today only admins manage roles). Proposal: admins and the project owner
- [x] Decide: PostgreSQL/MariaDB is a stack change (needs approval). Settle the approach: one `sqlc` query set per engine vs. portable SQL, `goose` dialects, and the full-text search per engine (SQLite FTS5 / PostgreSQL `tsvector` + `unaccent` / MariaDB `FULLTEXT`), including the `đ`→`d` folding

**Rename Category → Project**

- [x] Migration: rename `categories` → `projects` and every `category_id` column/index/FK → `project_id` (new migration; old ones stay untouched)
- [x] Backend: rename packages, types, queries, `rbac` actions, error codes (`category_name_taken` → `project_name_taken`), audit categories (`category` → `project`; keep reading old log entries)
- [x] API: `/api/v1/categories/...` → `/api/v1/projects/...`; keep the old routes as deprecated aliases until the Hierarchy section ships (decided 2026-12-10)
- [x] Frontend: routes, query keys, types in `src/lib/api/types.ts`, every UI string ("Category" → "Project")
- [x] Backup manifest (`.bedocu.json`) and import: read both v1 and v2 manifests
- [x] Update AGENTS.md, README.md, DOCUMENTATION.md

**Hierarchy Project → Collection → Folder → Document** (revised 2026-12-10: no Category level; documents may live at the project root, a collection root or in a folder; folders only inside a collection)

- [x] Migration `00016`: `collections(id, project_id, name, slug, icon, color, position, created_at, updated_at)`, `projects.icon/color`, `documents.collection_id` (nullable; `folder` must be `''` without a collection), `document_versions.folder` → `dir`; v1 data converted in SQL: each first-level folder becomes a collection, no file moves
- [x] Collection slugs unique per project, names unique per project; renaming a collection renames its directory (same atomic rules as today)
- [x] Reconcile walks the new layout (project/collection/folders) and adopts hand-made directories as collections
- [x] Moves: document between projects/collections/folders (link rebasing, attachment copy, lock and `If-Match` rules as in v1); move a whole collection to another project (`POST /collections/{id}/move`, 423 if another user edits a note in it)
- [x] Move a folder as a whole (to another collection or project)
- [x] Readable document paths (`/docs/<project>/<collection>/<folder>/...`) keep resolving through `document_paths`
- [x] Sidebar: tree with a type icon per level (project, collection, folder), drag and drop, inline rename, **New** menu for each level
- [x] Search, backlinks, backup and the Archive page show the full path (`lib/location-label.ts`; backup manifest v2 gains a `collections` map; search `?collection=`)
- [x] Remove the deprecated /api/v1/categories aliases
- [x] Docs: AGENTS.md rules, DOCUMENTATION.md "Upgrading from v1", CHANGELOG v2.0.0 (breaking + added), README describe the hierarchy
- [x] Browser check of the hierarchy UI: sidebar New submenu and inline new-collection row, collection rename/move/delete, drag a collection onto another project, LocationPicker in the editor header (four fields on md screens), Move dialog, breadcrumb popovers
- [x] Collection select in the LocationPicker: "+ New collection…" option like the project select
- [x] Merge the three collection-creating helpers (`notes.CreateCollection`, `createDirCollection`, `createImportCollection`) into one
- [x] Version history: snapshots taken before a collection move keep the old project; a restore copies attachments back from it (works, but consider rebasing). Decided 2026-12-11: keep the origin, links are relative to where the version was written (`TestRestoreVersionAfterCollectionChanges`)
- [ ] Sidebar: keep a dragged folder's expanded state where it lands (the Move dialog already does)
- [ ] Browser check not yet done for collection rename/delete from the row menu, the breadcrumb popovers and the editor header on md screens

**Document types**

- [x] Migration: `documents.type` (`documentation` | `install` | `diagram`, default `documentation`); type is chosen on create and shown as an icon
- [x] Install procedure: command blocks (shell fences) with a copy button per block, optional step numbering and an OS/shell label
- [x] Schema/diagram document: stored as Markdown with a diagram fence; v2 renders the source as code, the real renderer comes in v5 (see Track 4)
- [x] Filter by type in the sidebar and in search
- [ ] Version history preview renders an old version with the note's current type (versions don't store the type)
- [ ] Sidebar **New** menus: create a note of a given type directly (today: pick it in the editor or `/new?type=`)

**Editor & content features**

- [x] Decide: diagram renderer = `pele` (MIT, Mermaid syntax → SVG, ~230 KB gzipped), lazy-loaded only for notes with a mermaid fence; approved 2026-12-11
- [x] Decide: templates are `.md` files (`notes/_templates/` workspace-wide, `notes/<project>/_templates/` per project) with a metadata row in SQLite; approved layout change 2026-12-11
- [x] Decide: TOC position is a user preference `toc_position` (`right` | `left` | `off`) until v4 adds a workspace default
- [x] Decide: comments and reactions don't exist yet; custom emojis render only in documents for now
- [x] Automatic table of contents from headings, in the read view (and optionally the editor preview), placed left/right per the v4 setting; active heading highlighted while scrolling; off for short notes
- [x] Templates: "Help your team create consistent, accurate documentation." Template documents per workspace/project, **New from template**, placeholders (title, date, author), and the existing disabled **Templatize** menu item
- [x] Templates in the sidebar: a **Templates** section to create, edit and delete templates, and **New from template** in the sidebar's **New** menu next to **New Note**
- [x] Custom emojis: admin upload (processed like avatars), `:name:` completion in Monaco, rendered in documents; usable in comments and reactions once those exist
- [x] Diagrams: evaluate https://pele.run/ (license, size, self-hosting, CSP: no `eval`/WASM) against alternatives; lazy-load the renderer only for notes that contain a diagram; render the v2 diagram document type
- [x] Link hover preview: popup with the target note's title, path and the first lines of its content (read access checked, cached by TanStack Query, delay before showing, works for note links and `/docs/...` links)
- [x] Table of contents in the editor's live preview (skipped for now: the split view is crowded) and an "On this page" button on narrow screens
- [x] Diagrams re-layout when only the note text size preference changes (today on the next render)
- [x] Browser check: TOC (left/right/off, active heading, #hash), mermaid diagrams in light/dark and the Source toggle, link hover card, Templates section and New menus, `/templates/new` → Save, `/new?template=` placeholders, Templatize, Admin → Emojis upload, `:name` completion and rendering (editor, read view, public share)
- [x] Templates: change an existing template's scope (PATCH has no `project_id`); keyboard search in the template picker; attachments and fullscreen in the template editor
- [x] Custom emojis: `:30:`-style names match anywhere outside code and links; names may no longer be only digits (v2.3.1)
- [ ] Templates: show `{{title}}`/`{{project}}` filled in the editor preview before the first save (today filled on save)
- [ ] Templates: a note from a workspace template doesn't rebase hand-written note links (no `template_id` sent); an upload into a brand-new template stays in the first project if its scope changes before the first save

**Permissions inherit downward**

- [ ] Model: a role binding on a project applies to its collections unless a binding on the collection overrides it (override can narrow or widen); folders keep inheriting from their collection
- [ ] `rbac.Can` / `Visible` / `Readable` resolve the effective permission in one SQL fragment (closest binding wins); keep the 404-for-hidden rule
- [ ] Tests: table-driven matrix of project/collection bindings × view/read/write

**Side panel: icon, color, permissions**

- [ ] Side panel (sheet) for a project or collection: name, icon (picker from the lucide set already bundled), color, permissions
- [ ] Permissions tab: inherited bindings (read-only, with their source) and overrides on this level
- [ ] Audit-log icon/color/permission changes

**Databases: SQLite, PostgreSQL, MariaDB**

- [ ] `database.driver` (`sqlite` | `postgres` | `mariadb`) + `database.url` in config / `BEDOCU_DB_DRIVER`, `BEDOCU_DB_URL`; SQLite stays the default
- [ ] Driver abstraction: write/read pools per engine (SQLite keeps its single-writer pool), transactions, error mapping (unique violations, busy/deadlock retries)
- [ ] Migrations and queries for each engine; CI runs `just test` against all three (containers in the test job)
- [ ] Full-text search per engine with the same ranking/snippet API (`notes.FTSIndex`, `search.go`)
- [ ] `compose.yml` profiles / overrides: `compose.postgres.yml`, `compose.mariadb.yml` with a DB service, healthcheck and volume
- [ ] Health check and startup error messages cover an unreachable database
- [ ] Benchmarks (`just bench`, `just loadtest`) on each engine; record the results here

**Upgrade from v1**

- [ ] Automatic upgrade on first v2 start: DB migrations only (the hierarchy needs no on-disk move, see `00016`); recommend a backup in the upgrade guide
- [ ] `bedocu migrate-db --from sqlite --to postgres|mariadb` to copy an existing instance to another engine
- [ ] Upgrade guide in DOCUMENTATION.md (backup, upgrade, rollback, changed URLs/API, DB switch)
- [ ] Round-trip test: v1 data dir → v2 → every note, version, attachment, share link, permission and old URL still works

### v3.0.0 — Track 2: Authentication & access control

**Decisions first**

- [ ] Decide: the email transport for codes and magic links (SMTP settings in env; without SMTP those sign-in methods stay disabled)
- [ ] Decide: emails become unique and verified per user (today `users.email` is optional); how existing users without an email are handled
- [ ] Decide: which libraries (WebAuthn: e.g. `go-webauthn`; OIDC: `coreos/go-oidc` + `x/oauth2`) — each is a new dependency, say why in the commit
- [ ] Decide: whether "Groups" replace or sit next to custom roles (proposal: groups hold people, ACL entries point at users or groups, roles stay as permission presets)

**Authentication settings page**

- [ ] Settings → Authentication (admin): "Manage how members sign in to your workspace and which authentication providers are enabled." One switch per method, plus provider config
- [ ] Store provider settings in SQLite (secrets encrypted at rest with a key from env); env can pin/override them
- [ ] Login page shows only the enabled methods; password login can be disabled only if another method works for at least one admin

**Sign-in methods**

- [ ] Mailer (`internal/mail`): SMTP from env, plain-text + HTML templates, async send queue, dev mode that logs mails instead
- [ ] Email + one-time code: 6-digit code, short TTL, single use, stored hashed, shares the login rate limiter
- [ ] Magic link (passwordless): single-use token link, same TTL/rate rules, works only in the browser that asked for it or with a confirm step
- [ ] Passkeys (WebAuthn): Settings → Security lists passkeys with **+ Add passkey**, rename and delete; passkey login on the login page
- [ ] OIDC provider: issuer URL, client ID/secret, scopes, claim → username/email mapping, optional auto-create of users and group mapping
- [ ] Optional Google and GitHub OAuth (presets on top of the OIDC/OAuth code)
- [ ] Account linking: an existing user can link/unlink external identities; never auto-link by an unverified email
- [ ] Audit-log every sign-in method (`auth/login` with `method` in meta) and every provider change

**Groups**

- [ ] Admin → Groups: "Organize and manage the people on your team." Create, rename, delete, add/remove members
- [ ] Migration: `groups`, `group_members`

**Extended access control lists**

- [ ] ACL entries per user **and** per group on a project or collection (view/read/write, plus manage), using the v2 inheritance rules
- [ ] `rbac` resolves user + group + role entries in one SQL fragment; extend the permission test matrix
- [ ] Side panel Permissions tab (from v2) edits these entries

**Spam blacklist**

- [ ] Sign-up filtering: blocked email domains/addresses and IPs, for any self-sign-up path (OIDC auto-create, invites)
- [ ] Content filtering: blocked words/patterns for documents and comments, configurable action (reject / flag for an admin)
- [ ] Admin → Blacklist page; audit-log blocked attempts

### v4.0.0 — Track 3: Workspace settings & branding

- [ ] Migration: `workspace_settings` (key/value, admin-only), exposed through `GET /api/v1/config`
- [ ] Settings → Appearance: workspace title, description, logo, table of contents position (left/right)
- [ ] Editable logo and logo name: upload processed like avatars (re-encoded, no SVG unless sanitized), shown in the sidebar, login page, public share page and favicon
- [ ] More themes, plus a custom color picker for **Accent color** and **Accent text color** (contrast check against both light and dark backgrounds)
- [ ] Themes are CSS variables only, so no extra JS ships; keep the `/theme-init.js` bootstrap (CSP, no inline script)
- [ ] Behavior → Start view: "The screen workspace members see first when they sign in." (e.g. last opened note, a chosen project/document, search, recent changes); users may override it in preferences
- [ ] Notification settings: per-user switches per kind (mentions, followed-note changes), delivery (in-app, email via the v3 mailer), digest; workspace defaults in config. Closes the Phase 7 follow-up "no per-user opt-out"
- [ ] Audit-log every workspace setting change (`settings` category, old/new value in meta)
- [ ] About page: sponsor links (GitHub Sponsors, Ko-fi `vukilis`, Buy Me a Coffee `vukilis`, PayPal `vuklekic`), plain links with no third-party scripts or widgets (CSP)

### v5.0.0 — Track 4: Editor & content features

Moved into v2.0.0 (shipped as v2.3.0, decided 2026-12-11): see **Editor & content features** under Track 1.

### v6.0.0 — Track 5: Live collaboration

- [ ] Decide: SSE (one direction, simplest with `net/http`) or WebSocket (needs a dependency or hand-written framing). Recommendation: SSE + the existing REST calls
- [ ] Event stream endpoint (`/api/v1/events`): per-user stream, only events for notes the user can view; heartbeat, reconnect with `Last-Event-ID`; no write timeout on this route
- [ ] Live presence: who is viewing/editing a note appears without a reload (replaces polling of presence and edit locks; keep the REST endpoints as fallback)
- [ ] Push sidebar changes (new/renamed/moved/archived notes), lock changes and notifications over the same stream (replaces the 15 s unread poll)
- [ ] Load test with many open streams; memory per connection recorded here
- [ ] Decide: what the side panel calendar shows (notes by created/updated date, followed changes, dated items in notes); then build it using the stored "first day of week" preference (closes the Phase 7 follow-up)

### v7.0.0 — Track 6: Developer platform & integrations

- [ ] API & Access: personal API keys ("call the API and control workspace data programmatically"): **+ New API Key**, name, scopes (read/write per resource), expiry, shown once, stored hashed, last used; revoke; link to the developer docs
- [ ] API key auth (`Authorization: Bearer`) skips the CSRF headers, keeps RBAC and rate limits; audit-log key use
- [ ] Public API reference (OpenAPI spec generated or hand-kept, served with the developer docs)
- [ ] Developer → Applications: register OAuth apps (client ID/secret, redirect URIs) so third parties can act on behalf of a user
- [ ] Developer → Webhooks: endpoints per event type (document created/updated/archived, share, user), HMAC signature, retries with backoff, delivery log, test button
- [ ] Integrations → Embeds: allow-list of embed providers (e.g. video, Figma, Git hosting), install flow per integration, rendering in the preview; CSP `frame-src` extended only for enabled ones
- [ ] Decide: plugin model. Go plugins need cgo and WASM is excluded by the CSP rule, so options are out-of-process plugins over HTTP (webhooks + API keys + embeds) or a declarative manifest. Then implement and document it

### v8.0.0 — Track 7: AI

- [ ] AI settings: "Control how AI features are used in the workspace." Workspace switch (off by default), provider/model and API key, which projects AI may read
- [ ] MCP server: toggle in AI settings; tools for search, read, create and update documents; authenticated with v7 API keys and the user's RBAC; audit-logged
- [ ] AI Answers: generated answers in search based on workspace content the user can read, with links to the source notes
- [ ] Decide: the paid license model for AI Answers (license key format, offline verification, what happens on expiry) and the retrieval approach (FTS-based retrieval first vs. embeddings)
- [ ] Privacy: never send content from categories the user can't read; document what leaves the server

### v9.0.0 — Track 8: Internationalization & documentation polish

- [ ] Decide: i18n library (small, ICU plural support, lazy per-language chunks) and the translation workflow (files in the repo, contribution guide)
- [ ] Extract every UI string into translation files; server error codes stay codes and the client translates them
- [ ] 30+ languages, English and Serbian (Latin, and Cyrillic) first; language switcher in preferences plus a workspace default; RTL layout for Arabic/Hebrew
- [ ] Dates, numbers and relative times through `Intl` with the user's language
- [ ] Bundle budget: only the active language loads; check the 150 KB limit still holds
- [ ] Clean, concise description for every page and settings screen
- [ ] Full user documentation for every feature from v2–v9, and developer documentation (API, webhooks, applications, plugins, MCP)

---

## Decisions (answered open questions, 2026-12-06)

- **Share links:** both. The internal link (`/d/<id>`) needs a login. A **public read-only link** (`/s/<token>`) is optional per document and can be revoked → Phase 9.
- **Backup:** includes attachments (`<category>/_attachments/...`) as well as `.md` files, so relative image links keep working after unzip.
- **Category visibility:** every user can **create their own categories and documents** (owner = full access). Categories owned by others are **invisible** until an admin gives the user a role bound to them (`can_read` / `can_write`). Admins see everything.
- **Search:** yes, full-text search with SQLite FTS5 → Phase 9.
- **Explicit Save** (button / `Ctrl/Cmd+S`) records a version even when the content is unchanged, if autosave skipped one, so the user can mark a point in history while autosave is on.
- **Version restore** restores both content and title.
- **Attachment links** are rewritten when a document moves (folder or category) → Phase 5 follow-up.
- **Monaco:** trim unused features, keep the diff editor → Phase 5 follow-up.
- **Ownership transfer by an admin** to a user who already has a category with that name is refused (`409`); the admin renames first. Only user deletion auto-renames (`<name> (<username>)`).
- **Default role:** a new user with no roles selected gets the built-in `user` role.
- **Binding the `user` role** to a category is allowed (shares it with everyone), with a warning in the UI.
- **Self-management:** admins can't disable or delete their own account from the admin panel; that goes through Settings → Delete account (Phase 7).

---

## Config reference (proposal for Phase 1)

### `.env.example`

```dotenv
# --- Admin bootstrap (used only when the database has no users) ---
BEDOCU_ADMIN_USERNAME=admin
BEDOCU_ADMIN_PASSWORD=change-me-now-please
BEDOCU_ADMIN_EMAIL=admin@example.com

# --- Server ---
BEDOCU_PORT=8080
BEDOCU_BASE_URL=http://localhost:8080      # used for share links
BEDOCU_LOG_LEVEL=info                      # debug|info|warn|error
BEDOCU_TRUSTED_PROXIES=                    # comma-separated CIDRs, e.g. 172.16.0.0/12
TZ=Europe/Belgrade

# --- Sessions & security ---
BEDOCU_COOKIE_SECURE=false                 # true behind HTTPS
BEDOCU_SESSION_TTL=720h                    # absolute lifetime (30 days)
BEDOCU_SESSION_IDLE_TIMEOUT=168h           # logout after 7 days inactive
BEDOCU_MAX_SESSIONS_PER_USER=10
BEDOCU_PASSWORD_MIN_LENGTH=12
BEDOCU_LOGIN_MAX_ATTEMPTS=5                # per 15 minutes
BEDOCU_GEOIP_DB=                           # optional path to GeoLite2-City.mmdb
BEDOCU_PUBLIC_SHARING=true                 # allow public read-only document links (/s/<token>)

# --- Retention & limits ---
BEDOCU_LOG_RETENTION_DAYS=90
BEDOCU_MAX_VERSIONS_PER_DOC=50
BEDOCU_MAX_DOCUMENT_MB=5
BEDOCU_MAX_UPLOAD_MB=25
BEDOCU_MAX_AVATAR_KB=1024

# --- Default user preferences (users can override in Settings) ---
BEDOCU_DEFAULT_THEME=system                # light|dark|system
BEDOCU_DEFAULT_DATE_FORMAT=DD.MM.YYYY
BEDOCU_DEFAULT_TIME_FORMAT=24h             # 24h|12h
BEDOCU_DEFAULT_FIRST_DAY_OF_WEEK=monday    # monday|sunday
BEDOCU_DEFAULT_AUTOSAVE=true
BEDOCU_DEFAULT_NOTE_TEXT_SIZE=16           # px
BEDOCU_DEFAULT_SYNTAX_THEME=github-dark
```

### `config.yaml`

```yaml
server:
  port: 8080
  base_url: http://localhost:8080
paths:
  notes: ./notes
  data: ./data            # bedocu.db, avatars/
notes:
  version_interval: 10m   # min gap between autosave-created versions
  max_versions_per_doc: 50
  max_document_mb: 5
  autosave_debounce_ms: 1000
sharing:
  public_links: true      # allow public read-only links (/s/<token>)
  public_rate_limit_per_min: 60
search:
  max_results: 50
uploads:
  max_upload_mb: 25
  max_avatar_kb: 1024
  allowed_types: [image/png, image/jpeg, image/webp, image/gif, application/pdf, text/plain, application/zip]
logs:
  retention_days: 90
defaults:
  theme: system
  date_format: DD.MM.YYYY
  time_format: 24h
  first_day_of_week: monday
  autosave: true
  viewer_insights: true
  note_text_size: 16
  syntax_theme: github-dark
```
