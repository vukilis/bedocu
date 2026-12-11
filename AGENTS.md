# AGENTS.md — bedocu

Guide for AI coding agents (Claude Code, Codex, Cursor, etc.) working in this repository.
The roadmap and feature checklist live in [TODO.md](TODO.md). Read it before you start a task,
and tick items off there when you finish them.

## What bedocu is

A self-hosted web app for writing project documentation in Markdown.

- Left: a collapsible sidebar with the logo, collapsible projects that hold collections, folders and documents, and a **New Note** button at the bottom.
- Right: a top navigation bar with the user menu (avatar, username, arrow), which opens **Settings, Archive, Attachments, About, Logout**.
- Below the nav bar: opening a document shows its **read view** first (rendered Markdown with the project / collection / folder path, copy-link, version history, archive and a "Last modified · date · by user" footer). Users who can write the project get an **Edit** button (or the `E` key) that opens the editor (decided 2026-12-06).
- The editor (Monaco, Markdown) has a title, a location picker (project, collection, folder), a Markdown toolbar, fullscreen, a live preview on the right, version history, a copy-share-link button, and the same footer. **Done** saves pending changes and returns to the read view.
- Users and roles: a bootstrap admin creates users. Built-in roles are `admin` and `user`. Every user can create their own projects and documents, which are private to them. Projects owned by others stay invisible until an admin assigns a custom role bound to them, which grants read or write access.
- Documents are stored as plain `.md` files under `notes/` so they are easy to back up and move. Everything administrative (users, sessions, roles, logs, preferences, document metadata, versions) lives in SQLite.
- Ships as one container from `docker compose`, listening on port **8080**.

**Top priority: performance and a small footprint.** When two approaches are otherwise equal, pick the one with fewer processes, fewer dependencies, less JavaScript, and fewer allocations.

## Stack (decided — don't change it without asking)

| Layer | Choice | Why |
| --- | --- | --- |
| Backend | Go (latest stable), stdlib `net/http` with Go 1.22+ pattern routing | No framework overhead; one static binary |
| DB | SQLite via `modernc.org/sqlite` (pure Go, `CGO_ENABLED=0`), the default. From v2: PostgreSQL and MariaDB as options (pure-Go drivers) | Static binary, distroless image |
| SQL | `sqlc` for typed queries, `goose` for migrations (embedded with `go:embed`); from v2 one query and migration set per engine | Compile-time-checked SQL, no ORM |
| Frontend | React + TypeScript + Vite, TanStack Router + TanStack Query | SPA behind a login: SSR adds a Node process and gives nothing back |
| UI | Tailwind CSS v4 + shadcn/ui (Radix primitives) | Copy-in components, tree-shaken |
| Editor | `monaco-editor`, **self-hosted** (no CDN), Markdown language only, lazy-loaded | Biggest bundle; load it only on the editor route |
| Preview | `markdown-it` (raw HTML disabled) + DOMPurify, code highlighting with `shiki` (lazy, only the themes and languages in use) | Fast, safe |
| Package manager | `pnpm` | |
| Lint/format | Go: `gofmt` + `golangci-lint`. TS: Biome | |
| Dev env | Nix flake (`nix develop`) | Reproducible toolchain |
| Tasks | `just` | |
| Deploy | Multi-stage Dockerfile → `gcr.io/distroless/static:nonroot`, `compose.yml` | ~25 MB image, one process |

The frontend is built into `backend/internal/web/dist` and embedded into the Go binary with `go:embed`. `go:embed` cannot reach parent directories, so the Vite `outDir` **must** stay inside the Go module.

## Repository layout (target)

```text
bedocu/
├── AGENTS.md / CLAUDE.md / TODO.md
├── README.md                   # pitch + quick start (also the Docker Hub description)
├── DOCUMENTATION.md            # operations: config, proxy, backup, update, dev, publishing
├── flake.nix, flake.lock       # dev toolchain
├── justfile                    # task runner
├── compose.yml, Dockerfile     # compose.yml pulls the published image
├── compose.build.yml           # override: build the image from the checkout
├── .github/workflows/docker.yml  # multi-arch image → ghcr.io + Docker Hub
├── .env.example                # copy to .env; admin bootstrap + key settings
├── config.yaml                 # default app settings (committed)
├── notes/                      # RUNTIME DATA: <project>/[<collection>/[<folder>/...]]<doc>.md (gitignored)
├── data/                       # RUNTIME DATA: bedocu.db, avatars/ (gitignored)
├── backend/
│   ├── go.mod
│   ├── sqlc.yaml
│   ├── cmd/bedocu/main.go      # `bedocu serve`, `bedocu healthcheck`, `bedocu reset-admin`
│   └── internal/
│       ├── config/             # defaults < config.yaml < env vars
│       ├── db/                 # migrations/*.sql, queries/*.sql, gen/ (sqlc output, don't edit)
│       ├── auth/               # passwords, sessions, middleware, rate limiting
│       ├── rbac/               # roles, project permissions
│       ├── users/              # admin user management + self-service profile, avatars, account delete
│       ├── notes/              # filesystem store, versions, reconcile, backup zip
│       ├── attachments/
│       ├── shares/             # public read-only links (/s/<token>), expiry sweep
│       ├── audit/              # user activity log (async batched writer, retention, filtered list)
│       ├── prefs/              # user preferences
│       ├── httpapi/            # handlers, router, JSON helpers, errors
│       └── web/                # go:embed of dist/, static file server
└── frontend/
    ├── package.json, vite.config.ts, biome.json
    └── src/
        ├── routes/             # TanStack Router file routes
        ├── features/           # editor/, sidebar/, settings/, admin/, archive/, attachments/
        ├── components/ui/      # shadcn components
        └── lib/                # api client, query keys, date formatting, markdown
```

## Commands

Run everything inside `nix develop`, or use direnv with `use flake`.

```sh
just dev          # backend with air (hot reload, :8080) + Vite dev server (:5173, proxies /api to :8080)
just gen          # sqlc generate (run after editing backend/internal/db/queries or migrations)
just test         # go test -race ./... && pnpm -C frontend test
just lint         # golangci-lint run && pnpm -C frontend biome check
just build        # pnpm build → backend/internal/web/dist, then go build → ./bin/bedocu
just bench        # Go benchmarks: document save, document and project lists
just loadtest     # 50 editors autosaving at once (`just loadtest 200` = 200 saves each)
just lighthouse   # Lighthouse report of a running instance (`just lighthouse <url> [session-cookie]`)
just up           # docker compose (compose.yml + compose.build.yml) up --build
just image        # BuildKit image → local Docker as bedocu:<version> (`just image linux/arm64` cross-builds)
nix build         # ./result/bin/bedocu (frontend via fetchPnpmDeps + buildGoModule)
```

Until the `justfile` exists, run the underlying commands directly.
After changing `frontend/pnpm-lock.yaml` or `backend/go.sum`, update the matching hash in `flake.nix` (`fetchPnpmDeps.hash`, `vendorHash`): set it to `""`, run `nix build`, and copy the hash Nix prints.
**Before you say a task is done, run `just lint` and `just test`.** If you changed SQL, also run `just gen` and commit the generated code.

## v2.0.0 decisions (decided 2026-12-10)

Track 1 of the roadmap ([TODO.md](TODO.md)). Until each part ships, the rules below describe the v1 code; these decisions describe the v2 target. **Shipped:** the Category → Project rename and the Hierarchy (migrations `00015`, `00016`); their rules below describe the code as it is now.

- **Plain text claim:** no flat-file storage backend. The claim becomes "documents are plain Markdown files" (they live under `notes/`), and the backup zip stays the Markdown export/import format.
- **Hierarchy (shipped):** Project → Collection → Folder → Document; there is **no Category level**. Collections are rows inside a project, folders are implicit and live only inside a collection, `_attachments/` stays at the project level. Collections and folders inherit the project's permissions, and anyone with write access to the project manages collections (renaming or deleting the project stays with the owner and admins). A v1 upgrade is SQL only (`00016`): first-level folders become collections, no file moves, paths, URLs and links unchanged. Rules: Storage (**Collections**), HTTP API (**Collections API**).
- **Permissions from the side panel:** admins and the **project owner** may bind existing roles to the project and its collections. Creating and deleting roles stays admin-only.
- **Databases (approved stack change):** `database.driver` = `sqlite` (default) | `postgres` | `mariadb`. One `sqlc` query set and one `goose` migration set **per engine**, behind a shared Go interface; SQLite keeps its single-writer pool. Full-text search per engine: SQLite FTS5, PostgreSQL `tsvector` + `unaccent`, MariaDB `FULLTEXT`; the `đ`→`d` folding and Markdown stripping stay in Go (`foldText(plainText(...))`) before the text is indexed or queried, so ranking input is the same everywhere.
- **Rename Category → Project (decided 2026-12-10):** the v1 entity is a **project** in the schema, API, audit log and UI (migration `00015_rename_category_to_project.sql`); the rule sections below use the new names.
  - **Deprecated aliases:** the old `/api/v1/categories/...` aliases lived only in `-rc` builds and were removed when the Hierarchy shipped.
  - **JSON rename is breaking:** fields are renamed (`category_id` → `project_id`, etc.) **without** a request-body alias, so clients fail loudly instead of sending a stale shape. Listed under Breaking changes in [CHANGELOG.md](CHANGELOG.md).
  - **Audit history rewritten in place:** `00015` rewrites old `audit_logs` rows (area `category` → `project`, `target_type`, action `admin/category_transfer` → `admin/project_transfer`, meta keys `category_id`/`from_category_id`/`categories_transferred`/`categories` → `project_id`/`from_project_id`/`projects_transferred`/`projects`), so readers know only the new names.

## Architecture rules

### Storage: filesystem + SQLite

- **Hierarchy (decided 2026-12-10, migration `00016`):** Project → Collection → Folder → Document (`notes.Location{ProjectID, CollectionID, Folder}`). A document lives at the project root (`collection_id` NULL, `folder` `''`), at a collection root, or in a folder of a collection. A note's **dir** is `[<collection-slug>/][<folder>]`, the directory relative to the project (`notes.JoinDir`); API rows carry it as `dir`.
- **Collections (decided 2026-12-10):** rows `collections(id, project_id, name, slug, icon, color, position, created_at, updated_at)`, name (case-insensitive) and slug unique per project; each is the directory `notes/<project>/<collection>/` (and its `.archive/` mirror). Anyone with write access to the project manages them (`notes/collections.go`); the slug gets a silent suffix when taken. **Rename** moves the directories, rewrites the paths of its active and archived notes and retargets links (`retargetLinks`, `relinkSources`); no version bump, old paths resolve through `document_paths`. **Move to another project** moves the directories and every note in it (active and archived), copies linked attachments into the target's `_attachments/`, rewrites links and bumps the `version` of active notes; another user's edit lock on a note in it answers `423 document_locked`, a name the target already has `409 collection_name_taken`. **Delete** only when empty, archived notes and untracked files included (`409 collection_not_empty`). Collections inherit the project's permissions. Every collection row is created by `insertCollection` (`notes/collections.go`): the API (`CreateCollection`, name taken → error), reconcile (`adoptCollection`) and import (`importCollection`) with a fixed slug and a "(2)" name suffix.
- **Folders (decided 2026-12-06, revised 2026-12-10):** folders live only inside a collection, nested up to 8 levels (`notes.MaxFolderDepth`). `documents.folder` stores the slug path inside the collection (`''` = its root, e.g. `api/v2`). Folders are implicit: one exists while it holds a document, and emptied folder directories are removed after a move or archive (the collection directory stays while its row exists). Folder input is slugified per segment (`API docs / v2` → `api-docs/v2`). A document slug is unique per (project, collection, folder) among active notes (index `documents_location_slug`).
- **Location triggers (decided 2026-12-10):** `documents_location_insert`/`_update` abort (`invalid document location`) on a folder without a collection or a collection of another project; `notes.resolveLocation` checks the same first and returns `ErrInvalidLocation` (`400 invalid_location`).
- **The file on disk holds a document's current content.** Path: `notes/<project>/[<collection>/[<folder>/...]]<doc>.md`. The body is plain Markdown with no front matter, so files stay portable.
- **SQLite holds metadata:** `documents(id, project_id, collection_id, folder, slug, title, path, created_by, updated_by, created_at, updated_at, archived_at, content_hash, version)`.
- **Old versions** are kept in `document_versions` in SQLite. A version is created on explicit Save, and on autosave only if the last version is older than `notes.version_interval` (default 10 min). Skip the version if the content is identical to the latest version. An explicit Save records a version even when the document is unchanged since the last save, if autosave skipped making one (decided 2026-12-06). Restoring a version brings back its content and title. Each version records where it was written (`project_id`, `dir`: the dir relative to the project; migration `00009`, column renamed from `folder` by `00016`, NULL for older ones), so a restore into another dir or project rebases its attachment links and copies the linked files like a move (`UpdateInput.From`, a `notes.Origin{ProjectID, Dir}`). Old versions are pruned by `notes.max_versions_per_doc`.
- **Write files atomically:** write a temp file in the same directory, `fsync`, `rename`, then update the DB row in the same logical operation. If the DB update fails, restore the previous file.
- **Reconcile on startup:** scan `notes/` and index `.md` files that have no DB row (for example, files copied in by hand). Mark rows whose file is missing.
  - **Attachments too (decided 2026-12-07):** after the notes reconcile, `attachments.Reconcile` gives a row to every untracked file in `<project>/_attachments/` whose name is link-safe (`[A-Za-z0-9._-]`) and whose sniffed type and size pass the upload rules (others are logged and skipped). So an unzipped backup restores fully: `TestBackupRestoreRoundTrip` covers zip → fresh instance → reconcile, attachment links and search.
  - **Non-slug names are renamed to their slug (decided 2026-12-06).** A hand-made directory or file whose name is not a valid slug is renamed on disk before indexing, e.g. `Ručne Beleške/Moja Ideja.md` → `rucne-beleske/moja-ideja.md`. Each rename is logged. This keeps every path slug-safe; the original name survives as the project / collection name or document title.
  - Top-level directories are projects. A directory directly under a project is a collection: one without a row is adopted, even when empty (decided 2026-12-10). Deeper directories are its folders, walked recursively up to `MaxFolderDepth`; `*.md` files are indexed at every level (project root, collection root, folders). A known row whose `collection_id`/`folder` disagree with where its file is gets fixed: the path wins (`fixLocation`). Dotfiles (incl. `.archive`), `_*` directories (e.g. `_attachments`) and symlinks are skipped; non-slug folder names are renamed too.
  - A known file whose size/mtime changed is re-hashed; if the content changed, `content_hash`, `updated_at` and `version` are bumped so an open editor gets a `409` instead of overwriting the outside edit. Missing files get `missing_at`, cleared when the file reappears.
- **Paths:** never build a path from raw user input. Slugify (`[a-z0-9-]`), then `filepath.Join` and check that the result is still inside the notes root.
- Renaming a document, project or collection renames the file or directory on disk.
- **Moving a document (decided 2026-12-07):** the editor moves it by saving with a new `project_id`/`collection_id`/`folder` (`PUT`); the sidebar's drag and drop and its **Move to…** row menu use `POST /api/v1/documents/{id}/move` (`{project_id, collection_id, folder}` + `If-Match`), which sends no content. `notes.MoveDocument` reuses `UpdateDocument` (same link rebasing and attachment copy), and a move alone follows the autosave snapshot rule. Both need write on the source and the target project.
- **Renaming a folder (decided 2026-12-07, moved under collections 2026-12-10):** `POST /api/v1/collections/{id}/folders/rename` (`{folder, name}`, `folder` relative to the collection, write access to its project) renames the folder's last segment (slugified). `notes.RenameFolder` renames the directory and, in one statement, rewrites `folder`/`path` of every active document in it or below and bumps their `version` (so a stale editor save conflicts instead of moving the note back); no version snapshot, `updated_at` unchanged. The depth stays the same, so attachment links need no rebasing. Archived documents keep their old folder (restore recreates it). A target that holds active documents or exists on disk is `409 folder_taken`. In the sidebar, a click on a project/collection/folder name (or F2 on its row) renames it inline; a click elsewhere on the row toggles it.
- **Moving a folder (decided 2026-12-11, v2.1.0):** `POST /api/v1/collections/{id}/folders/move` (`{folder, collection_id, parent}`, write on the source and the target project) moves the folder with everything below it to `parent/<last segment>` in any collection, also of another project. `notes.MoveFolder` works like `MoveCollection`, all or nothing: checks first (into itself, same place or deeper than `MaxFolderDepth` → `400 invalid_location`, no active notes → `404`, another user's edit lock → `423 document_locked`, target holds active notes or exists on disk → `409 folder_taken`), then one directory rename and one transaction (`MoveFolderDocuments` rewrites `project_id`/`collection_id`/`folder`/`path` and bumps `version`; attachment links rebased for the new depth, linked attachments copied across projects, note links retargeted). Slugs stay, no version snapshot, archived notes keep their old folder, emptied source directories are removed. Audit `project/folder_move` (target type `folder`). Old versions keep the origin they were written in (`project_id`, `dir`), so a restore after a collection or folder move rebases from there and copies only the attachments the move didn't (decided 2026-12-11: don't rewrite version origins on moves).
- Archiving moves the file to `notes/.archive/<project>/[<collection>/[<folder>/...]]<doc>.md` (collection and folder are kept for restore) and sets `archived_at`.
  - **Restore and permanent delete (Phase 8):** both need write access to the project. Restore (`notes.RestoreDocument`) moves the file back to its location (recomputed from the current slugs); if the slug was taken meanwhile it gets a suffix (`-2`), and `version` is bumped. Only archived documents can be deleted permanently (`notes.PurgeDocument`): the row goes in one transaction (versions cascade, and anything else tied to a document must be deleted in that same transaction), then the file. Attachments stay, since other documents may link to them; their `document_id` becomes NULL.
  - **Archive retention (decided 2026-12-07):** archived documents are deleted for good `notes.archive_retention_days` (`BEDOCU_ARCHIVE_RETENTION_DAYS`, default 30, `0` = keep forever) after `archived_at`. `notes.RunArchiveRetention` runs at startup and hourly and calls `PurgeDocument` for each expired one (`ListExpiredArchivedDocuments`, index `documents_archived`); each delete is audit-logged unattributed as `document/archive_expire`. The value is in `GET /api/v1/config` so the Archive page shows "Deleted in N days".
- Attachments go in `notes/<project-slug>/_attachments/<uuid>-<name>` and are referenced with relative Markdown links, so a copied project folder still renders. A document below the project root must link with one `../` per level of its dir (e.g. `../../../_attachments/...` from collection `guides`, folder `api/v2`). Moving a document to another dir rebases those links on save (`notes.RebaseAttachmentLinks`; fenced code is left alone); moving it to another project also copies the linked files (and their rows) into the new project's `_attachments/`. The originals stay, since other documents may link to them.

### SQLite

- Open with `_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)`.
- Use **two pools:** a write pool with `SetMaxOpenConns(1)`, and a read pool with N connections. All writes go through the write pool.
- Store all timestamps as UTC unix milliseconds (`INTEGER`). The client formats them using the user's preferences.
- Every query that filters or sorts a list needs an index (logs by `user_id, created_at`; sessions by `user_id`; documents by `project_id`). Migration `00015` renamed `categories` → `projects`, `category_permissions` → `project_permissions`, every `category_id` → `project_id`, and the indexes (`documents_project_id`, `documents_project_title`, `documents_project_folder_slug` (replaced by `documents_location_slug` in `00016`), `attachments_project_created`, `document_versions_project_id`, `project_permissions_project_id`). Migration `00016` added `collections` (its `UNIQUE (project_id, slug)` serves the per-project list) and `documents_collection_folder`.
- Migrations are forward-only and numbered (`00001_init.sql`). Never edit a migration that has already been committed.

### Auth & security

- Hash passwords with argon2id (`golang.org/x/crypto/argon2`). Minimum length comes from config.
- **Sessions are server-side:** a 32-byte random token goes in an `HttpOnly`, `SameSite=Lax` cookie (`Secure` when `BEDOCU_COOKIE_SECURE=true`). Store only the token's SHA-256 hash. Each session row stores user agent, parsed OS and browser, IP, optional GeoIP location, `created_at`, and `last_seen_at`. Update `last_seen_at` at most once a minute.
- **CSRF:** mutating requests (`POST/PUT/PATCH/DELETE`) must carry `X-Requested-With: bedocu` and a matching `Origin`.
- Rate-limit login attempts per IP and per username.
- **Session probe:** the SPA asks `GET /api/v1/auth/session` (root mux, no session required) whether it is logged in: always `200`, `{"user": User|null}`, so a logged-out visit logs no failed request. `/api/v1/me` stays session-protected and answers `401` for API clients.
- Use the real client IP only from `BEDOCU_TRUSTED_PROXIES`. Otherwise use `RemoteAddr`.
- GeoIP is optional: if `BEDOCU_GEOIP_DB` points to a MaxMind `.mmdb` file, resolve the city and country. Otherwise show "Unknown". Never call an external geo API.
- **Admin bootstrap:** on startup, if the `users` table is empty, create the admin from `BEDOCU_ADMIN_USERNAME` / `BEDOCU_ADMIN_PASSWORD`. Never overwrite an existing admin from env. `bedocu reset-admin` is the recovery path.
- At least one admin must always exist: block deleting or demoting the last admin.
- The Markdown preview never renders raw HTML. Sanitize with DOMPurify anyway.
- Serve attachments with `X-Content-Type-Options: nosniff`. Serve non-images with `Content-Disposition: attachment`.
- **Security headers (Phase 10):** `securityHeaders` (`internal/httpapi/security.go`) wraps the whole router: CSP, `X-Frame-Options: DENY`, `nosniff`, `Referrer-Policy: same-origin` (public share routes tighten it to `no-referrer`), COOP/CORP `same-origin`, a restrictive `Permissions-Policy`. The CSP allows scripts only from `'self'`: never add an inline `<script>`, `eval`/`new Function`, or a WASM engine (that is why the theme bootstrap is `/theme-init.js` and shiki uses its JS regex engine). Styles keep `'unsafe-inline'` (Monaco, Radix). Images allow any `https:` origin so notes can embed external images. HSTS belongs on the TLS-terminating proxy.
- **pprof:** `BEDOCU_PPROF=true` (env-only, off by default) mounts `net/http/pprof` at `/api/v1/admin/debug/pprof/`, admins only. Never register it on `http.DefaultServeMux`.
- **Avatars:** never store the uploaded bytes. `users.ProcessAvatar` decodes (JPEG/PNG/GIF/WebP, refusing images over 40 MP), applies EXIF orientation, center-crops, scales to 256×256 and re-encodes (JPEG if opaque, else PNG), which also strips metadata. Files live in `data/avatars/` under a random name per upload, opened through `os.Root`. URLs carry `?v=` and are served `private, immutable`, only to the owner and admins (others get 404). Decoding uses `golang.org/x/image` (WebP + high-quality scaling).
- Self-service actions that need the current password (password change, account delete) go through `auth.CheckPassword`, which shares the login rate limiter. A password change revokes the user's other sessions.

### Permissions (RBAC)

- `roles(id, name, builtin)`. `admin` and `user` are built-in and cannot be deleted.
- `user_roles(user_id, role_id)` — many-to-many.
- `projects(id, name, slug, owner_id, created_at, ...)`. Every project has an **owner**: the user who created it.
- `project_permissions(role_id, project_id, can_read, can_write)`. The row itself grants **view**; `can_read = 0, can_write = 0` is a view-only binding (decided 2026-12-07, no migration needed).
- **Access rule.** A user can access project C if any of these is true:
  1. the user is an `admin`, which gives full access to everything;
  2. the user **owns** C, which gives full access: read, write, rename, delete, archive, share;
  3. one of the user's roles has a `project_permissions` row for C. The row alone gives **view** access: C and its document titles show in the sidebar and document lists, but content, versions, attachments, search hits, backup and archive stay hidden (`GET /documents/{id}` answers `403 view_only` with the document summary, and the client shows a "no access to content" screen). `can_read` adds read access and `can_write` adds create and edit access (write → read → view). Rename and delete of C stay with the owner and admins.
- **There is no other default access.** Projects owned by others are invisible (they don't appear in the sidebar, search, backup or API responses) until an admin assigns a role bound to them. A protected project returns `404`, not `403`, so its existence does not leak.
- **Every user can create their own projects and documents.** Creating a project needs no role. A new user starts with an empty sidebar and can create a project right away.
- Only admins manage roles and role ↔ project bindings. An admin can bind a role to any project, including one a user created, to share it. Owners can't grant access themselves.
- Project names are unique **per owner**. The on-disk directory slug is unique **globally**: if a slug is taken, add a suffix (`ideas-2`) and don't tell the user, so the error doesn't reveal a hidden project.
- Projects found on disk during reconcile with no DB row are owned by the first admin.
- Deleting a user account **transfers ownership** of their projects to the first admin. Their documents stay, attributed to "deleted user".
  - **Name collisions on transfer (decided 2026-12-06):** an admin's explicit ownership transfer is refused (`409 project_name_taken`) if the new owner already has a project with that name. The automatic transfer on user deletion never fails: the moved project is renamed to `<name> (<deleted username>)` (then `... 2`, `3`, ...). The directory slug never changes.
- The last active admin can't be deleted, disabled or lose the `admin` role (`409 last_admin`). Disabled admins don't count. Disabling a user deletes their sessions.
- The **visible** set (`owned ∪ any role binding`, or everything for admins) feeds the sidebar and document lists (`rbac.Visible`, `rbac.View`). The **readable** set (`owned ∪ role can_read`) feeds anything that exposes content: search, backup, archive and attachments lists (`rbac.Readable`, `ReadableIDs`, `rbac.Read`). Each is computed in one SQL fragment (`queries/permissions.sql`) and reused. A project the user can view but not act on answers `403`, a hidden one `404`.
- Check permissions in **one place** (`rbac.Can(ctx, user, action, projectID)`) and call it from handlers. Never check only in the frontend.

### Audit log (User Logs)

- `audit_logs(id, user_id, created_at, level, category, action, target_type, target_id, ip, meta_json)`.
- Levels: `info`, `warn`, `error`. Categories: `auth`, `document`, `project`, `settings`, `admin`, `attachment`, `session`. The area is the `category` column; v1 rows with area `category` were rewritten to `project` by migration `00015` (decided 2026-12-10). Collections log in area `project` with `target_type` `collection` (`collection_create`, `collection_rename`, `collection_move`, `collection_delete`; meta `name`, `old_name`, `project`, `project_id`, `from_project`, `from_project_id`); a folder rename is `project/folder_rename` with the collection in its meta (decided 2026-12-10).
- Writes go through a buffered channel and are batch-inserted every 1 s or every 100 entries, so request handlers never wait on log inserts. Flush on shutdown.
- Delete entries older than `BEDOCU_LOG_RETENTION_DAYS` in a daily background job.
- Handlers log through `record(d, r, audit.Entry{...})` (`internal/httpapi/audit.go`), which fills in the user and client IP; admin actions use `logAdmin`. Put names (old/new title, username, role) into `Meta`, since targets may be renamed or deleted later. Never log secrets or document content.
- An entry's `user_id` becomes NULL if the user no longer exists (insert is FK-safe). `audit.Anonymous` marks entries with no user (e.g. a deleted account); failed logins are attributed to the targeted account when it exists.
- The CLI (`reset-admin`) writes synchronously with `audit.Insert`, since it has no long-running writer.

### HTTP API

- JSON under `/api/v1`. Everything else falls back to the SPA's `index.html`.
- Errors use the shape `{"error": {"code": "not_found", "message": "..."}}` with the right HTTP status.
- **Request key casing (decided 2026-12-07):** JSON fields are snake_case, and responses always use it. Request bodies also accept camelCase, PascalCase, kebab-case and UPPER_SNAKE keys: `readJSONBody` (`internal/httpapi/jsonkeys.go`, used by `decodeJSON` and the preferences PATCH) rewrites every object key to snake_case before decoding (`projectId`, `ProjectID`, `project-id` → `project_id`; acronyms stay one word, `HTMLTitle` → `html_title`). Values are never touched; a snake_case body is passed through without a copy. Since keys at every depth are rewritten, a request struct must never have a map field whose keys are user data. Query parameters, `config.yaml` and env vars are not normalized.
- **Projects (v2.0.0, decided 2026-12-10):** the v1 entity lives under `/api/v1/projects/...`, `/api/v1/admin/projects/...` and `/api/v1/admin/roles/{id}/projects/{pid}`; filters are `?project_id=` (lists) and `?project=` (search); error codes `project_name_taken`, `project_not_empty`. The `/api/v1/categories/...` aliases were removed when the Hierarchy shipped; JSON fields have no `category_*` alias.
- **Collections API (decided 2026-12-10, `httpapi/collections.go`):** `GET`/`POST /api/v1/projects/{id}/collections` (view / write; `{items}` by position then name; `{name}` → `201`), `PATCH /api/v1/collections/{id}` (`{name}`), `POST /api/v1/collections/{id}/move` (`{project_id}`, write on both projects), `DELETE /api/v1/collections/{id}` (`204`), `POST /api/v1/collections/{id}/folders/rename`, `POST /api/v1/collections/{id}/folders/move`. All need write on the collection's project except the list; a hidden project's collection is `404`. Errors: `409 collection_name_taken`, `409 collection_not_empty`, `409 folder_taken`, `423 document_locked` (with `{lock}`), `400 invalid_location`.
- **Document locations (decided 2026-12-10):** `POST /api/v1/documents` takes `{project_id, collection_id, folder, ...}` (absent/null `collection_id` = project root); `PUT /documents/{id}` and `POST .../move` take the same fields, where an absent `collection_id` keeps the current one and `null` means the project root. `folder` is relative to the collection. Document, search, backlink and archive rows carry `collection_id`, `folder` and `dir`; search, backlinks and archive rows also `collection_name`.
- Lists are paginated with a cursor (`?cursor=&limit=`, max 100).
- Document saves send `If-Match: <version>`. A stale version returns `409` so the client can show a conflict instead of overwriting someone else's edit.
- **Edit locks (decided 2026-12-07):** an open editor holds a lease on its note (`internal/locks`, in memory only: one process, and a restart just drops leases that lapse anyway). The lock belongs to one editor, a random token the client makes per editor (`X-Lock-Token`), so two tabs of the same user are told apart. `PUT /api/v1/documents/{id}/lock {token, force}` (write access) takes or renews it; the editor calls it on open and every 30 s, and `locks.TTL` (2 min) lets an abandoned one lapse. Another editor's lock answers `423 document_locked` with `{lock: {user, since, expires_at}}`; `force` takes it over (audit `document/lock_takeover`). `DELETE .../lock` (token header, keepalive on `pagehide`) releases it; `GET .../lock` (view access) shows who is editing in the read view. Saves (`PUT`) are refused with `423` while another token holds the lock; requests that come from no editor (sidebar move, archive, version restore) only while another **user** holds it. Archiving drops the lock. Project document lists carry `editing` (the holder), so the sidebar locks the row (no drag, no **Move to…**) and the read view hides Archive while another user edits. The blocked editor is read-only with a banner and **Take over**, keeps retrying the lock on its heartbeat and refetches the note meanwhile; an editor that lost its lock keeps its unsaved text, and `If-Match` still catches a stale save after it takes the lock back.
- Backup (`GET /api/v1/me/backup`) **streams** a zip of every document the user can read, **plus those projects' attachments** (`<project>/[<collection>/[<folder>/...]]<doc>.md`, `<project>/_attachments/...`), straight to the response with `archive/zip`. No temp files. The last entry is `.bedocu.json` (`notes.ManifestName`, `version: 2`: `projects` maps project slug → name, `collections` maps `<project>/<collection>` → name (every collection, empty ones too; decided 2026-12-10), plus zip path → title), a dotfile so an unzipped backup still reconciles. Import reads both v1 manifests (`categories` map) and v2; a v2 manifest without `collections` reads like v1.
- **Backup import (decided 2026-12-07):** `POST /api/v1/me/backup/import?conflict=skip|overwrite|copy` takes the zip as the raw body (limit `uploads.max_import_mb`, unpacked size at most 4×; the handler extends the read/write deadlines). It is staged under `notes/.uploads/`, then `notes.ImportBackup` imports file by file and reports skipped files with a reason (`issues`, capped at 200) instead of failing the whole import. A top-level folder goes into a writable project with the same slug, else an owned one with the manifest name, else a new owned project (`Name (2)` if needed); slugs of hidden projects are never matched. A first-level folder inside a project folder is a collection (v1 zips too): the project's collection with the same slug, else the one with the manifest name, else a new one (counted in `collections_created`); deeper folders are its folders (decided 2026-12-10). A note exists when (project, collection, folder, slug of the file name) has an active document: identical content counts as unchanged; otherwise `skip` keeps it, `overwrite` saves over it (a version, so it can be undone), `copy` adds a suffixed note. Titles come from the manifest, else the first `# heading`, else the file name. Attachments keep their stored name (`[A-Za-z0-9._-]` only, so relative links still resolve) via `attachments.Import`, with the normal type and size checks; a name the project already has is skipped. Only `.md` files and `_attachments/*` are imported; dotfiles and `__MACOSX` are ignored, traversal and over-deep paths are reported. Audit: `document/backup_import`.

### Viewer insights

- **Decided 2026-12-08.** `document_views(document_id, user_id, first_viewed_at, last_viewed_at, view_count)`, one row per reader and note (migration `00010`, cascades with the document and the user). The read view (`DocumentView`, never the editor) sends `POST /api/v1/documents/{id}/views` once per opened note (read access; archived notes are not recorded). An open within `insights.ViewGap` (30 min, also a literal in `queries/views.sql`) of the user's previous one only moves `last_viewed_at`.
- `GET /api/v1/documents/{id}/views?cursor=&limit=` (write access, the same circle as share links) returns `{viewers, views, items, next_cursor}`, last view first.
- Per-user switch: the `viewer_insights` preference (default `defaults.viewer_insights`, env `BEDOCU_DEFAULT_VIEWER_INSIGHTS`). Off means the user's views are not recorded, their past views are left out of every list and total (filtered in SQL with `COALESCE(pref, default)`, so turning it back on shows them again), and they see no insights (`403 insights_disabled`, the client hides the **Viewers** button). Not audit-logged.
- **Presence (decided 2026-12-08):** who has a note's read view open right now, in memory only like edit locks (`internal/insights/presence.go`). Each open read view sends `PUT /api/v1/documents/{id}/presence {token}` (read access; a random token per view, so tabs are told apart) on open and every 30 s; `insights.PresenceTTL` (75 s) lets a closed one lapse, and `DELETE .../presence` (`X-Presence-Token`, keepalive on `pagehide`) drops it at once. Only users with viewer insights on are tracked (opting out drops them everywhere); archived notes and the editor don't count. The PUT answers the other online users to callers with write access (else `[]`), which the read view shows as avatars with a green ring; viewer list items carry `online`, shown the same way in the **Viewers** popover (refreshed every 30 s while open).

### Note links, @mentions and notifications

- **Decided 2026-12-08.** A note links to another with a **relative link to its `.md` file** (`[Plan](../api/plan.md)`), so files stay portable; `@username` mentions a user (outside code and link targets, names as `users.ValidateUsername`). Code: `internal/notes/refs.go`, migration `00011`.
- `document_links(source_id, target_path)` holds the notes/-relative path every note link resolves to; backlinks join it with `documents.path`, so a link to a note created later starts counting. A save replaces the note's rows (`syncRefs`, same transaction).
- **Links follow moves:** a save rebases the note's own links when it moves and heals links to a path some note has left (`rewriteNoteLinks` via `document_paths`). A rename or move of a note, folder, collection or project retargets the rows into it in the same transaction (`retargetLinks`) and then rewrites the linking files (`relinkSources`, best effort, **no version bump**: not an edit; a stale editor's save heals the same links).
- `document_mentions` holds a note's mentioned users. A save notifies **newly** mentioned active users who can read the note (not the author) through `notifications` (at most one unread per user and note), and a removed mention deletes its unread notification. Import and reconcile never notify (`Quiet`). `document_refs_pending` is the backfill queue reconcile drains.
- API: `GET /api/v1/documents/{id}/backlinks` (read; sources filtered to readable projects), `GET /api/v1/projects/{id}/members` (read; users who can read it, for the autocomplete and the preview's mention chips), `GET /api/v1/me/notifications` (kinds `mention` and `change`), `GET .../unread` (`{unread, unseen}`), `POST .../read {id | document_id | nothing = all}`, `POST .../seen`, `DELETE .../{id}`. **Seen vs. read (decided 2026-12-09, migration `00012`):** the bell's red badge counts notifications not seen yet and clears when the panel opens (`seen_at`); each entry keeps its unread dot until its note is opened (`read_at`). The two are independent: opening the note never clears the badge (only the panel does). The client polls `.../unread` every 15 s and on window focus. × in the panel deletes the notification. Notifications list only while the note is active and readable; `internal/notify` deletes them after 90 days.
- **Silent notifications (decided 2026-12-09, migration `00014`):** the `silent_notifications` preference (default `defaults.silent_notifications`, env `BEDOCU_DEFAULT_SILENT_NOTIFICATIONS`, off). Notifications are still created and listed with their unread dot, but `.../unread` and the list answer `unseen = 0` (`notificationCounts` in `httpapi/refs.go`), so the bell has no badge and is drawn crossed out. Changing the preference marks everything seen, so what arrived while silent never lights the bell later.
- **Following a note (decided 2026-12-09, migration `00013`):** `document_subscriptions(user_id, document_id, created_at)` (cascades with both; archiving keeps it). `GET/PUT/DELETE /api/v1/documents/{id}/subscription` (read access; an archived note can't be followed) → `{subscribed}`; the read view shows it as a bell toggle. A save whose content or title changed (`UpdateDocument`, so also restore and the editor's saves; not a move alone, not `Quiet`, not reconcile) notifies, in the same transaction (`notes/subscriptions.go`), every follower other than the author who is active and can read the note, with kind `change`. A follower keeps one unread `change` notification per note: a new one replaces it and stays seen if the previous one is younger than `notes.ChangeNotifyGap` (10 min), so an autosave session lights the bell once.
- Client: the Monaco `@` completion (`suggestController` contribution, `MarkdownEditor` `mentionSuggestions`) inserts `@name ` or `[Title](relative.md)` relative to where the content's links are written (`linkBase`). The preview turns note links into `/docs/...` links (SPA navigation) and renders them without a target on the public share page.

### Search

- SQLite FTS5 table `documents_fts(title, content)`, rowid = `documents.id`, tokenizer `unicode61 remove_diacritics 2`. Fold Serbian `đ`→`d` explicitly at both index and query time.
- Keep the index in sync **in the same transaction** as document metadata writes. Startup reconcile rebuilds entries for files changed outside the app. Archived documents are not indexed.
- Rank with `bm25()`, title weighted higher than content. Return `snippet()` excerpts. Apply the permission filter (readable project IDs) inside the SQL query, never after it. `?project=<id>` narrows the search to one project, `?collection=<id>` to one collection (a collection outside the readable projects is `404`; decided 2026-12-10). Hits carry `collection_id`, `collection_name`, `folder` and `dir`.
- **FTS statements are hand-written (decided 2026-12-07):** sqlc cannot parse FTS5 virtual tables, so they live in `internal/notes/fts.go` and `search.go`, not in `queries/`. Writers call `notes.FTSIndex` / `notes.FTSRemove` with the `*sql.Tx` from `db.WithRawTx` (same transaction as the row). Startup reconcile repairs drift (`syncFTS`), and search also filters archived/missing rows, so a stale entry is never shown.
- The index holds `foldText(plainText(content))`: `notes.plainText` blanks Markdown syntax (markers, emphasis, link/image targets, fence lines, table pipes) with spaces, so link URLs are not searchable and snippets read as text. Both steps are rune-for-rune (`đ`→`d`, `Đ`→`D`), so a snippet of the index text is mapped back to `plainText` of the file before it is returned. Changing what is indexed needs a migration that empties `documents_fts` (reconcile re-indexes). Title matches are highlighted on the client (`features/search/highlight.ts`). Queries: every word becomes a quoted prefix term (`"word"*`), all must match; the cursor is an offset.

### Public share links

- Two kinds of link: the **internal** one, which needs a login and the normal RBAC check, and the **public read-only** `/s/<token>`, which needs neither. The internal link has two forms: `/d/<id>` (stable) and the readable `/docs/<project>/[<collection>/[<folder>/...]]<doc>` that **Copy link** gives (decided 2026-12-06). The readable path mirrors the file under `notes/` (a trailing `.md` is accepted) and changes when the note, its collection or folder is renamed or moved. Old paths keep working (decided 2026-12-07): the `documents_path_history` trigger records every path change of an active note in `document_paths`, and `GET /api/v1/documents/resolve?path=` (view access, else 404) maps a path to the note there now, else the last one that left it; the client asks it when a pasted path isn't found among the visible notes.
  - **The address bar always shows the readable path (decided 2026-12-07).** `/docs/$` is the document route (read view and `?edit=true` editor). In-app links (`documentLink` in `features/documents/links.ts`) carry the note's id in history state (`HistoryState.docId`), so an entry survives a rename; a pasted URL without state is resolved on the client from the visible projects and their documents (`lib/doc-path.ts`). Once the note is loaded, the route replaces the entry with its current path (same route, so an open editor stays mounted). `/d/<id>` redirects there in its loader, and renders only notes it can't redirect (not found, load error).
- `document_shares(id, document_id, token, created_by, created_at, expires_at, revoked_at)`. The token is 32 random bytes, base64url. Only an admin, the project owner, or a user whose role grants `can_write` on the project can create or revoke a link.
- The whole feature is gated by `BEDOCU_PUBLIC_SHARING`. When it is off, public routes return 404.
- The public API lives under `/api/v1/public/...`. It is the **only** unauthenticated API besides login, logout, the session probe and `/healthz`. It is rate-limited per IP and sends `X-Robots-Tag: noindex` and `Referrer-Policy: no-referrer`. Attachments of a shared document are served only through the share token's path.
- Archiving or deleting a document makes its links stop working. The public page never loads Monaco or the app shell.
  - Archiving **revokes** the links in the same transaction (a restore does not re-publish them); a permanent delete removes them (`ON DELETE CASCADE`). A note has at most one live link. The token is stored in clear so people who may manage the link can copy it again. Expired links stop working at once; a background sweep later sets `revoked_at = expires_at` and audit-logs `share_expire` once (decided 2026-12-07).
  - Public attachments use the stored name (`/api/v1/public/shares/{token}/attachments/{name}`) and only those the document links to are served. Share events are audit-logged in category `document` (`share_create`, `share_revoke`, `share_expire`); the admin revoke is `admin/share_revoke`.
- Static assets: Vite file names are hashed, so serve them with `Cache-Control: public, max-age=31536000, immutable`. Serve `index.html` with `no-cache`. Pre-compress assets at build time (gzip and brotli) and serve the right file by `Accept-Encoding`.
- Health check: `GET /healthz`. The `bedocu healthcheck` subcommand calls it, which the distroless image needs because it has no curl.

### Frontend

- Code-split by route. Monaco, shiki, and the settings pages load lazily.
- **Bundle budget (Phase 10):** every production build walks the initial chunk graph (index.html entries + static imports) and fails above 150 KB gzipped or if a `monaco-*` chunk is part of it (`frontend/build/budget.ts`, run by the dist plugin). Don't raise the budget to make a build pass; split the code instead.
- **Chunk groups (Phase 10):** `build/chunks.ts` (rolldown `output.codeSplitting.groups`) merges what the entry imports into the entry chunk, and the icons and UI primitives (`src/components`, `src/lib`, Radix, `cn()` helpers) of the app routes into an `icons` and a `ui` chunk. Modules the cold routes need (`login`, `s/$token`) stay out of the groups. Reachability stops at the `lucide-react` and `radix-ui` barrels, so components used by the entry or by those routes must import icons and primitives by subpath (`lucide-react/icons/info`, `radix-ui/label`).
- **Sidebar and locations (decided 2026-12-10):** the sidebar nests project → collection → folders → notes (`features/sidebar/ProjectTree.tsx`, `folder-tree.ts`). Row menus: a project's **New** → Note / Collection; a collection's **New** → Note / Folder, Rename (inline), Move to project…, Delete (`CollectionActionsMenu.tsx`); a folder's **New** → Note / Subfolder, Rename, **Move to…** (`MoveFolderDialog`, lazy). A new folder is only a name until a note is saved in it: the inline row opens `/new?folder=`. Drag and drop moves notes onto any level, collections onto another writable project and folders onto a collection or folder row (decided 2026-12-11). Where a note goes is picked with `LocationPicker` (project → collection, "— Project root —" first, "+ New collection…" last for writable projects → folder input, enabled only with a collection), used by the editor, `MoveDocumentDialog`, `MoveFolderDialog` (`requireCollection`) and `/new` (`?project=&collection=&folder=`). Paths are shown as `Project / Collection / a / b` (`lib/location-label.ts`) in search, backlinks, the archive and import issues.
- Documents: `/docs/<path>` is the read view and `/docs/<path>?edit=true` the editor (`DocumentView` / `DocumentEditor` in `features/documents/`); `/d/<id>[?edit=true]` redirects there. The active note's id comes from `useActiveDocumentId()`, not route params. The read view must not load Monaco: its loader preloads only the preview chunk, and the Edit button preloads Monaco on hover/focus. Read-only users always get the read view, even from an `?edit=true` link. A newly created note stays in the editor.
- Load Monaco through `@monaco-editor/react` with `loader.config({ monaco })` pointing at the bundled package. Register only the Markdown language and the editor worker.
- **Attachments are uploaded only from the editor (decided 2026-12-07):** the toolbar paperclip, paste or drop. Images are embedded at the caret; other files are linked at the end of the note. The Attachments page has no upload.
- The live preview re-renders with a ~150 ms debounce. Move rendering to a Web Worker if large documents make typing lag.
- Autosave (on by default) uses a ~1 s debounce, and only one save request may be in flight at a time. With autosave off, save on the Save button or `Ctrl/Cmd+S`. Leaving the editor with changes nothing will save (autosave off, or an unsaved `/new`) asks first (`LeaveGuard`, `useBlocker`).
- Server state lives in TanStack Query. Keep client state small and local; no Redux.
- Theme (light/dark/system), date format, time format, first day of week, note text size, and editor syntax theme come from user preferences. Server defaults come from config.
- Use shadcn components from `components/ui` before writing new ones.

## Configuration

Precedence: **code defaults < `config.yaml` < environment (`.env`)**.

- `config.yaml` (committed) holds app defaults: paths, limits, default user preferences, version retention.
- `.env` (not committed; `.env.example` is) holds the admin bootstrap, secrets, and deployment values. All env vars use the `BEDOCU_` prefix.
- When you add a setting, add it to the config struct, `config.yaml`, and `.env.example` (if it can be overridden by env), with a comment.
- The YAML path comes from `BEDOCU_CONFIG` (default `./config.yaml`; a missing default file is fine). Unknown YAML keys are errors. Session/security settings, log level, trusted proxies and `BEDOCU_ADMIN_*` are env-only. An empty env value (`VAR=`) counts as unset.
- **Key casing (decided 2026-12-07):** names are canonically snake_case (YAML) and `BEDOCU_UPPER_SNAKE` (env), but other spellings of a **known** name are accepted: they are matched case-insensitively with `_`/`-` ignored (`foldName`, `internal/config/casing.go`), so `maxUploadMb`, `MaxUploadMB`, `max-upload-mb` mean `max_upload_mb`, and `bedocuMaxUploadMb`, `bedocu-max-upload-mb` mean `BEDOCU_MAX_UPLOAD_MB`. Matching against known names (not converting) keeps acronyms unambiguous (`bedocuGeoIPDb` = `BEDOCU_GEOIP_DB`). YAML: `normalizeYAMLKeys` rewrites matching struct keys in the source text before the strict decode, so error line numbers stay right; unknown keys are still errors and two spellings of one key are a duplicate-key error. Env: production reads through `config.EnvLookup(os.Environ())`; the exact name wins over another spelling. `TestFoldedNamesAreUnique` fails if a new setting folds onto an existing one.
- `config.Load` takes a lookup func (`os.LookupEnv` in `serve`); tests pass a map, never the process env.

## Deployment

- **Published image (decided 2026-12-08):** `.github/workflows/docker.yml` builds `linux/amd64` + `linux/arm64` and pushes to `ghcr.io/vukilis/bedocu` and `docker.io/vukilis97/bedocu` (repository variable `DOCKERHUB_IMAGE` overrides it). A `vX.Y.Z` tag publishes `X.Y.Z`, `X.Y`, `X` (from 1.0) and `latest`; `main` publishes `latest`, `edge` and `sha-<commit>` (so the GHCR package page, which shows the newest version's tag, always offers `:latest`); PRs only build. The stamped app version (About page, `bedocu version`) is the pushed tag, else the latest `vX.Y.Z` tag reachable from the commit (`git describe --tags --abbrev=0`), so it matches the latest release. The Dockerfile's frontend and Go stages run on `$BUILDPLATFORM` and Go cross-compiles (`TARGETOS`/`TARGETARCH`), so no stage runs under QEMU; keep it that way (no `RUN` in the runtime stage, no cgo). The Dockerfile needs BuildKit (cache mounts, `--platform`).
- `compose.yml` runs the published image (`BEDOCU_IMAGE`, default `ghcr.io/vukilis/bedocu:latest`) and needs only `.env` next to it; the image ships `config.yaml`, so mounting one is optional. `compose.build.yml` is the override that builds from the checkout.
- `cp .env.example .env`, edit it, then `docker compose up -d`. The image runs as distroless `nonroot` (**UID/GID 65532**), with the binary at `/app/bedocu`, data in `/app/notes` and `/app/data`.
- Bind mounts must be writable by that user: `mkdir -p notes data && sudo chown -R 65532:65532 notes data`. Or uncomment `user: "${UID:-65532}:${GID:-65532}"` in `compose.yml` and set `UID`/`GID` in `.env`.
- Startup fails fast with a clear message if the config is invalid or `notes/`/`data/` aren't writable. SIGTERM stops HTTP, runs shutdown hooks (audit flush), then closes the DB.

## Code conventions

- Go: return errors wrapped with `fmt.Errorf("...: %w", err)`. Pass `context.Context` as the first argument. No global mutable state; wire dependencies in `main.go`. Log with `log/slog` (JSON in production).
- Keep handlers thin: parse → `rbac` check → service call → JSON response.
- Tests: table-driven Go tests. Use a real SQLite DB in `t.TempDir()`, not mocks. Use `httptest` for handlers.
- TypeScript: `strict`, no `any`. Keep API types in `src/lib/api/types.ts` in sync with the Go response structs.
- Don't add a dependency when the stdlib or an existing dependency covers it. Say why in the PR or commit message when you do add one.
- Never commit `.env`, `data/`, `notes/`, `backend/internal/web/dist/` (except a `.gitkeep`), or `node_modules/`.
