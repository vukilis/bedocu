# Changelog

All notable changes to BeDocu are documented here.
The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and the project uses [Semantic Versioning](https://semver.org/) (pre-1.0: a minor
version may contain breaking changes).

## [v4.1.0]

### Added

- `GET /api/v1/branding` answers the app `version` (`dev` for unstamped
  builds), shown on the login page.

### Changed

- **Redesigned login page:** a split layout with the workspace logo, name and
  description in a large brand panel (soft glow and dot grid in the accent
  colour), a form with field icons, a show/hide password toggle, a loading
  state on **Sign in**, and the app version as a badge. On small screens the
  brand sits above the form.
- The login page always shows the built-in logo, the name "bedocu" and the
  fixed app description ("BeDocu is a self-hosted web app for writing project
  documentation in Markdown"). Your own logo, name and description are still
  set inside the app (Settings → Preferences) and shown only to you.

### Fixed

- Logging out no longer resets this browser's colour theme and accent colours
  to the defaults: the login page keeps showing your own palette, and the
  login and public share pages no longer overwrite it.

### Removed

- **Workspace settings** (added in v4.0.0, API only, no screen): the
  workspace name, description, logo and the workspace defaults for colour
  theme, accent colours, table of contents position and start view. Defaults
  now come only from the server config (`BEDOCU_DEFAULT_*`), and each user's
  own preferences override them as before. The `workspace_settings` table is
  dropped and an uploaded workspace logo file is deleted at startup.

### Breaking changes

- Removed `PATCH /api/v1/admin/workspace`, `POST`/`DELETE
  /api/v1/admin/workspace/logo` and `GET /api/v1/branding/logo`.
  `GET /api/v1/config` no longer has `workspace`; `GET /api/v1/branding`
  answers `{name, color_theme, accent_color, accent_text_color, version}`
  (no `description`, no `logo_url`). Settings changed through the removed API
  are lost on upgrade.

## [v4.0.0]

### Added

- **Personal branding** (Settings → Preferences → Appearance, every user): your
  own logo (PNG/JPEG/WebP/GIF, resized to 256 px; also the favicon), name and
  description, shown only to you in the sidebar, the browser tab and under the
  welcome line on Home. An empty name or logo falls back to the workspace's; an
  empty description shows a short line about the app. New
  `POST`/`GET`/`DELETE /api/v1/me/logo`; changes are audit-logged
  (`settings/brand_update`, `brand_logo_update`, `brand_logo_delete`).
- **Workspace settings** (admins, API only: `PATCH /api/v1/admin/workspace`,
  `POST`/`DELETE /api/v1/admin/workspace/logo`; there is no screen for them):
  workspace name, description and logo, shown on the login page and on public
  share pages (name and logo are also every user's default), plus workspace
  defaults for colour theme, accent colours, table of contents position and
  start view. Every change is audit-logged (`settings/workspace_update`,
  `workspace_logo_update`, `workspace_logo_delete`). Without a workspace
  description, the login page shows a short line about the app.
- **Reset to defaults** in Settings → Preferences: puts every preference on
  the page back to its default and removes your own logo, name and
  description. New `DELETE /api/v1/me/preferences`; audit-logged as
  `settings/preferences_reset`.
- **Colour themes** Neutral, Slate, Ocean, Forest, Rose, Amber and Violet, each
  with a light and dark variant, plus custom **accent** and **accent text**
  colours with a contrast check (too little contrast between accent and accent
  text blocks saving). Users can override the workspace defaults.
- **Start view**: what `/` opens (home, last opened note, search, recent
  changes, a chosen project or note), with a workspace default and a user
  override. New `GET /api/v1/documents/recent`.
- **Notification settings** per kind (mentions, followed-note changes): in-app
  on or off; digest and email are marked "Soon".
- Settings → Preferences is grouped into Appearance, Behavior and
  Notifications.
- About page: sponsor links (GitHub Sponsors, Ko-fi, Buy Me a Coffee, PayPal).
- New settings `BEDOCU_DEFAULT_COLOR_THEME`, `BEDOCU_DEFAULT_START_VIEW`,
  `BEDOCU_DEFAULT_NOTIFY_MENTION`, `BEDOCU_DEFAULT_NOTIFY_CHANGE`,
  `BEDOCU_MAX_LOGO_KB` (workspace and personal logos).
- Unauthenticated `GET /api/v1/branding` and `/api/v1/branding/logo` for the
  login and public share pages; `GET /api/v1/config` carries the effective
  `workspace` values and `max_logo_kb`.

### Changed

- Migrations `00023`, `00024` (SQLite) / `00003`, `00004` (PostgreSQL,
  MariaDB): table `workspace_settings` and new `user_preferences` columns
  (`color_theme`, `accent_color`, `accent_text_color`, `start_view`,
  `notify_mention`, `notify_change`, `brand_name`, `brand_description`,
  `brand_logo`).

## [v3.1.0]

### Changed

- A document save no longer reads its row back after writing it: the response
  is built from the values the save wrote (one read less per save, on every
  engine). The response is unchanged.

## [v3.0.0]

### Added

- **PostgreSQL and MariaDB** as database options next to SQLite (still the
  default). Choose with `BEDOCU_DB_DRIVER` (`sqlite` | `postgres` | `mariadb`)
  and `BEDOCU_DB_HOST`, `_PORT`, `_NAME`, `_USER`, `_PASSWORD` (or
  `_PASSWORD_FILE`), `_SSLMODE`, or one `BEDOCU_DB_URL`. The chosen engine holds
  everything `bedocu.db` held; notes stay Markdown files in `notes/`.
  Supported: PostgreSQL 15+ (with `unaccent`), MariaDB 10.11+.
- Full-text search on every engine with the same results shape: PostgreSQL
  `tsvector` + `unaccent`, MariaDB `FULLTEXT` (needs
  `--innodb-ft-min-token-size=1 --innodb-ft-enable-stopword=0`).
- `bedocu migrate-db --from sqlite --to postgres|mariadb` copies an instance
  into an empty PostgreSQL or MariaDB database in one transaction and rebuilds
  the search index.
- `compose.yml` carries commented-out `db` services (`postgres:19-alpine`,
  `mariadb:lts`) with health checks and a `./db` bind mount; `.env.example` a
  commented Database section.
- Startup waits for the database with backoff (up to 60 s,
  `BEDOCU_DB_CONNECT_TIMEOUT`) and logs each attempt; `/healthz` answers `503`
  with `"database": "unreachable"` when the database is down.
- The Go tests run against SQLite, PostgreSQL and MariaDB: `just test-pg` and
  `just test-mariadb` start a throwaway container for each.
- Settings that had only a `config.yaml` key now have an environment variable:
  `BEDOCU_NOTES_DIR`, `BEDOCU_DATA_DIR`, `BEDOCU_VERSION_INTERVAL`,
  `BEDOCU_AUTOSAVE_DEBOUNCE_MS`, `BEDOCU_PUBLIC_RATE_LIMIT_PER_MIN`,
  `BEDOCU_SEARCH_MAX_RESULTS` and `BEDOCU_ALLOWED_TYPES` (comma-separated).

### Removed

- The committed `config.yaml`: the image no longer ships one and compose no
  longer mounts it. All settings come from `.env`; defaults are unchanged.

### Changed

- Nothing for existing instances: v3 adds no SQLite migration, and URLs and the
  HTTP API are unchanged. See the Database section of DOCUMENTATION.md.

## [v2.6.0]

### Added

- **Admin → Dashboard**, the first and default admin section: tiles with the
  number of users (and how many are disabled), roles, projects, collections,
  folders, documents, live public links, attachments and archived documents,
  each linking to where it is managed. Backed by the admin-only
  `GET /api/v1/admin/stats`.
- **Settings → Shortcuts**: every keyboard shortcut (search, sidebar toggle,
  Edit in the read view, rename in the sidebar, Save and the editor's
  formatting keys) with its default; click one and press new keys to change it,
  Backspace turns it off, and each can be reset (or all at once). Clashes within
  one area and plain keys where you type are refused. The choice is the
  `shortcuts` preference (migration `00022`), so it follows the user to every
  device; the editor toolbar, search field and Edit button show the user's keys.

### Changed

- On **/settings** and **/admin** the sidebar lists the page's sections instead
  of the project tree, with **Back to notes** and, for admins, a Settings ↔
  Admin jump. Settings groups them as **Settings** (Profile, Preferences,
  Shortcuts, Sessions, Logs, Account) and **Content** (Projects, Collections,
  Templates, Archive, Attachments), with About on its own. The in-page tab
  strips are gone at every width; each section is a `?tab=` of its page.
- **Archive**, **Attachments** and **About** are now Settings sections
  (`/settings?tab=archive|attachments|about`); `/archive`, `/attachments` and
  `/about` redirect there, and the three entries left the avatar menu.
- The production build fails when the lazy `icons` or `ui` chunk ends up in the
  initial JS (it would make the page blank), next to the 150 KB budget check.

## [v2.5.0]

### Changed

- **Templatize** checks write access at the note's own location: a collection
  override that narrows a role to read there now hides the action, and the
  server refuses it. `POST /api/v1/templates` takes an optional `collection_id`
  (the source note's collection); the user needs write there as well as at the
  project root (`403`; a collection of another project is `400 invalid_location`).
- Settings → Collections drops a stale `?project=` (deleted, hidden or unknown
  project) from the URL when it falls back to another project.

## [v2.4.0]

### Added

- **Permissions inherit downward:** a role's access to a project applies to its
  collections, and a collection can override it for a role (view, read or write),
  narrowing or widening it (migration `00021`). An override counts only while the
  role is bound to the project; folders follow their collection. A user's access
  is the highest any of their roles gives.
- **Side panel** for a project or collection (**Settings…** in its row menu):
  name, icon, colour and permissions. Admins and the project owner bind roles to
  the project and set collection overrides; the panel shows inherited access with
  its source. API: `GET`/`PUT`/`DELETE /api/v1/projects/{id}/permissions[/{role_id}]`
  and `/api/v1/collections/{id}/permissions[/{role_id}]` (`400 role_not_bound`);
  `PATCH` of a project or collection takes `icon` and `color`
  (`400 invalid_icon`, `400 invalid_color`).
- Project rows carry `icon`, `color`, `can_read_any`, `can_write_any`; collection
  rows `icon`, `color`, `can_read`, `can_write`; document rows `can_write`.
  `GET /api/v1/projects/{id}/members` takes `?collection_id=`.
- Audit: `project/permission_set`, `project/permission_delete`,
  `project/appearance_update`.
- **Settings managers:** Settings → **Projects**, **Collections** and **Templates**
  list what the user can see, with a name filter and per-row actions: create,
  rename, settings (side panel), move a collection or a template's scope, delete.

### Changed

- Project owners may now share their projects by binding existing roles
  (creating and deleting roles stays admin-only).
- The location picker (editor, **Move to…**, new note) calls the project root
  **No collection** instead of "— Project root —".

## [v2.3.1]

### Added

- **Table of contents** on narrow screens and in the editor: an **On this page**
  button in the header opens the list. A note needs only 2 headings for it now.
- **Templates:** move a template to another project or to the workspace
  (`PATCH /api/v1/templates/{id}` takes `project_id`); attachments (project
  templates) and fullscreen in the template editor; keyboard search in the
  template picker. A note created from a template sends `template_id`
  (`POST /api/v1/documents`), so its attachment links are rebased for where it
  lands and linked files are copied into another project.

### Fixed

- Diagrams are laid out again when only the note text size changes.
- **Templatize** rebases the note's attachment links for the template folder.

### Changed

- Custom emoji names may no longer be only digits (`:30:` in `10:30:45` is never an emoji).

## [v2.3.0]

### Added

- **Table of contents** beside the read view, built from the note's headings
  (h2–h4), with the current heading highlighted while scrolling. New preference
  `toc_position` (`right` | `left` | `off`; default `BEDOCU_DEFAULT_TOC_POSITION`,
  migration `00018`). Headings get ids in every preview, so `#heading` links work.
- **Templates:** workspace templates (admins) and project templates (anyone with
  write access), stored as plain Markdown in `notes/_templates/` and
  `notes/<project>/_templates/` (migration `00019`). A **Templates** section in the
  sidebar, **New from template…** in the **New** menus, a template editor,
  placeholders `{{title}}`, `{{date}}`, `{{time}}`, `{{author}}`, `{{project}}`, and
  **Templatize** to save a note as a template. API: `/api/v1/templates`
  (`409 template_name_taken`). Backups include templates (manifest `templates`
  map); import reports `templates_created`.
- **Custom emojis:** admins upload images (re-encoded to PNG, at most 128×128,
  limit `uploads.max_emoji_kb` / `BEDOCU_MAX_EMOJI_KB`, default 256; migration
  `00020`); `:name:` renders in notes and on public share pages, and the editor
  completes `:name`. API: `GET /api/v1/emojis`, `POST`/`DELETE /api/v1/admin/emojis`.
- **Diagrams:** `mermaid` code blocks render as SVG in every note type, with a
  **Source** toggle. The renderer (`pele`) loads only for notes that contain one.
- **Link hover preview:** hovering a link to another note shows its title,
  location and first lines.

## [v2.2.0]

### Added

- **Document types:** a note is `documentation` (default), `install` or `diagram`
  (migration `00017`). The type is picked on create and in the editor header and
  shown as an icon in the sidebar, search, archive and backlinks. Install
  procedures render shell code blocks with a step number, an OS/shell label
  (```` ```bash os=linux ````, flag `nostep`) and a Copy button; diagram notes show
  mermaid/plantuml/d2/dot source with a label until the renderer arrives. Filter by
  type in the sidebar and in search (`GET /api/v1/search?type=`). API: `type` on
  every document row and on create/save; `400 invalid_type`. The backup manifest
  gains a `types` map.

## [v2.1.1]

### Added

- `branding/`: source logo assets (light and dark logo SVG, mark SVG and
  180/192/512 px PNGs) for the README, Docker Hub and GHCR.

## [v2.1.0]

### Added

- **Move a folder as a whole:** `POST /api/v1/collections/{id}/folders/move`
  (`{folder, collection_id, parent}`) moves a folder and everything below it to
  another place in the same collection, to another collection, or to a collection
  of another project. The move is all or nothing. Attachment links are rebased for
  the new depth, linked attachments are copied into the target project, links to
  the moved notes follow them, and open editors get a conflict instead of
  overwriting. Archived notes keep their old folder. Errors:
  `400 invalid_location` (into itself, same place, deeper than 8 levels),
  `409 folder_taken`, `423 document_locked`. Activity log: `project/folder_move`.
- Sidebar: a folder's menu has **New** → Note / Subfolder, **Rename** and
  **Move to…** (pick project, collection and parent folder). Folders can be dragged
  onto a collection or another folder. A collection's **New** menu gains
  **Folder**: the inline name row opens a new note in that folder, and the folder
  exists once the note is saved.
- The collection select of the location picker (editor, **Move to…**, `/new`)
  has **+ New collection…** for projects you can write.

### Changed

- Collections created by startup reconcile get a "(2)" name suffix cut to the
  100-character limit, the way backup import already did.
- One helper creates every collection (API, reconcile, import).
- Restoring an old version after its collection was moved keeps the version's
  original location, so its links resolve from where it was written. Only
  attachments the move didn't copy are copied (covered by a test).
- The Docker image no longer declares `EXPOSE 8080`; the port comes only from
  `BEDOCU_PORT` / `server.port`, and `compose.yml` publishes `${BEDOCU_PORT}`
  instead of a fixed `8080:8080`.

## [v2.0.0]

### Breaking changes

- **Categories are now projects.** Migration `00015` renames `categories` →
  `projects`, `category_permissions` → `project_permissions`, every `category_id`
  column → `project_id`, and their indexes.
- API routes: `/api/v1/categories/...` → `/api/v1/projects/...`,
  `/api/v1/admin/categories/...` → `/api/v1/admin/projects/...`,
  `/api/v1/admin/roles/{id}/categories/{cid}` → `/api/v1/admin/roles/{id}/projects/{pid}`.
  The old routes were deprecated aliases in `v2.0.0-rc` builds and are removed.
- JSON fields: `category_id` → `project_id` (and the other `category*` fields) in
  requests and responses, with no request alias. Query parameters `?project_id=`
  and search `?project=`.
- Error codes: `category_name_taken` → `project_name_taken`,
  `category_not_empty` → `project_not_empty`.
- Activity log: area `category` → `project`, action `admin/category_transfer` →
  `admin/project_transfer`, meta keys `category_id`, `from_category_id`,
  `categories_transferred`, `categories` → `project_id`, `from_project_id`,
  `projects_transferred`, `projects`. Existing entries are rewritten by `00015`.
- Backup manifest (`.bedocu.json`) is version 2 with a `projects` map and a
  `collections` map (`"<project>/<collection>"` → name). Import reads both v1
  (`categories`) and v2 manifests.
- **Hierarchy (migration `00016`):** a document's `folder` is now relative to its
  collection, and a folder needs a collection. Document create, `PUT` and move take
  `collection_id` (on `PUT` and move: absent = keep, `null` = project root);
  a collection of another project or a folder without a collection is
  `400 invalid_location`.
- Responses carry `collection_id` and `dir` (the directory relative to the
  project); search, backlink and archive rows also `collection_name`. The public
  share response has `dir` instead of `folder`.
- Folder rename moved from `POST /api/v1/projects/{id}/folders/rename` to
  `POST /api/v1/collections/{id}/folders/rename`, with `folder` relative to the
  collection.
- The `document_versions.folder` column is now `dir` (not exposed by the API).

### Added

- **Collections:** the hierarchy is Project → Collection → Folder → Document.
  Collections are rows inside a project; folders live inside a collection (up to
  8 levels); a note sits at the project root, a collection root or in a folder.
  On disk: `notes/<project>/[<collection>/[<folder>/...]]<doc>.md`, with
  `_attachments/` still per project. Anyone who can write a project can create,
  rename, move to another project and delete (when empty, archived notes included)
  its collections. Moving a collection copies its linked attachments and conflicts
  open editors; another user's edit lock blocks it (`423 document_locked`).
- API: `GET`/`POST /api/v1/projects/{id}/collections`,
  `PATCH`/`DELETE /api/v1/collections/{id}`, `POST /api/v1/collections/{id}/move`;
  search `?collection=`; the backup import response has `collections_created`.
  New error codes `collection_name_taken`, `collection_not_empty`,
  `invalid_location`. Activity log: `project/collection_create`, `_rename`,
  `_move`, `_delete` (target type `collection`).
- v1 upgrade: `00016` turns every first-level folder into a collection named after
  its slug. Nothing moves on disk; paths, URLs and links are unchanged.
- Startup reconcile adopts directories under a project as collections (even empty
  ones; a non-slug name is renamed on disk and kept as the collection name) and
  fixes a note's location when it disagrees with its file path. Backup import maps
  a first-level folder to a collection (by slug, then manifest name, else a new one),
  v1 zips included.
- UI: the sidebar nests project → collection → folders → notes, with per-level
  menus (new note, new collection, rename, move to project, delete) and drag and
  drop of notes onto any level and of collections onto projects. The editor, the
  **Move to…** dialog and `/new` pick a location with project, collection and
  folder. Search, backlinks, the archive and import issues show
  `Project / Collection / folder`.

### Changed

- "Category" is called "Project" throughout the UI and the docs.
- README and docs describe documents as plain Markdown files under `notes/`.

## [v1.0.0]

Tag `v1.0.0`

### Added

- `@` in the editor suggests users and notes: picking a user writes `@username`,
  picking a note writes a relative Markdown link to its file (`[Plan](../api/plan.md)`),
  so notes stay portable. In the preview, note links open the note in the app and
  `@username` of anyone who can read the note shows as a chip.
- Links between notes follow renames and moves of notes, folders and categories:
  the linking files are rewritten on disk, and a save heals links to a path a note
  has left.
- **Linked from** in the read view: the notes that link to the open one.
- Notifications: a bell in the top bar lists who @mentioned you and where (only
  for notes you can read). Opening the note marks them read; a mention removed
  before you saw it takes its notification along. Kept 90 days. A red badge on
  the bell counts new notifications and clears when the panel opens; × removes a
  notification from the panel (migration `00012`).
- Migration `00011` (`document_links`, `document_mentions`, `notifications`); the
  first start indexes the links and mentions of existing notes without notifying.
- **Follow a note** (bell button in the read view): when someone else changes its
  content or title, you get a notification ("alice edited Plan"). An editing
  session of autosaves is one notification; it lights the bell again only after
  10 minutes without edits or once you have opened the note. Migration `00013`
  (`document_subscriptions`; rebuilds `notifications` to allow the new kind).
- **Silent mode** for notifications (Settings → Preferences → Notifications):
  notifications still arrive in the bell's list, but without the red badge; the
  bell is shown crossed out. What arrived while silent stays quiet after it is
  turned off. Server default `defaults.silent_notifications`
  (`BEDOCU_DEFAULT_SILENT_NOTIFICATIONS`, off). Migration `00014`.

### Changed

- User menu order: Settings, Admin, Archive, Attachments, About.
- The note footer fits small screens: below 640 px it shows "date · user" and
  "N chars · N min" on one line; the full text is in the tooltip.

## [v0.9.0]

Tag `v0.9.0`

### Added

- MIT `LICENSE`.
- Prebuilt container images: `.github/workflows/docker.yml` builds `linux/amd64`
  and `linux/arm64` and publishes them to `ghcr.io/vukilis/bedocu` and Docker Hub (`vukilis97/bedocu`)
  (`X.Y.Z`, `X.Y`, `latest` on release tags, `edge` from `main`), with an SBOM and
  a build provenance attestation.
- OCI image labels (version, revision, source); `just image` builds the image
  locally with BuildKit (`docker-buildx` is now in the Nix dev shell).

### Changed

- `compose.yml` runs the published image (`BEDOCU_IMAGE`, default
  `ghcr.io/vukilis/bedocu:latest`) and needs only `.env` next to it; mounting
  `config.yaml` is now optional. Building from a checkout moved to the
  `compose.build.yml` override (`just up` uses it).
- `compose.yml` sets the project and container name to `bedocu`, so the
  container is no longer named after the directory (`<dir>-bedocu-1`).
- `compose.yml` runs the container as `UID`/`GID` from `.env` (default
  `65532:65532`), so `./notes` and `./data` can belong to the host user; create
  them before the first `docker compose up`, or Docker makes them as root.
- The Dockerfile cross-compiles: the frontend and Go stages run on the build
  host's platform, so multi-arch builds need no emulation.

## [v0.8.1]

Commit [`07f9297`](https://github.com/vukilis/bedocu/commit/07f9297)

### Fixed

- Restoring a version written in another folder or category now rebases its
  relative `_attachments/` links to the note's current location and, across
  categories, copies the linked attachments as a move does.

### Added

- Migration `00009`: `document_versions.category_id` / `folder` record where each
  version was written (NULL for older versions, which restore as before).
- Tests for version restore across folders and categories.

## [v0.8.0]

Commit [`9139b5b`](https://github.com/vukilis/bedocu/commit/9139b5b)

### Added

- **Edit locks:** an in-memory lease per open editor (2 min TTL, 30 s heartbeat,
  one token per editor tab). `GET/PUT/DELETE /api/v1/documents/{id}/lock`;
  saves, moves, archive and restore answer `423 document_locked` while another
  editor holds it. The editor shows a banner with **Take over** (audit
  `document/lock_takeover`), the read view shows "<user> is editing", and the
  sidebar locks the row (no drag, no **Move to…**).
- **Archive retention:** archived documents are deleted for good after
  `notes.archive_retention_days` (`BEDOCU_ARCHIVE_RETENTION_DAYS`, default 30,
  `0` = keep forever) by an hourly job (audit `document/archive_expire`). The
  Archive page shows "Deleted in N days".
- **Two-way synced scroll:** scrolling the preview also scrolls the editor,
  without echo loops.
- **Key casing:** API request bodies accept camelCase, PascalCase, kebab-case and
  UPPER_SNAKE keys (rewritten to snake_case, no allocations when already
  snake_case). `config.yaml` keys and `BEDOCU_*` env names accept other
  spellings of known names.

## [v0.7.0]

Commit [`96de54e`](https://github.com/vukilis/bedocu/commit/96de54e)

### Added

- Security headers on every response: CSP without inline scripts,
  `X-Frame-Options: DENY`, `nosniff`, COOP/CORP, `Permissions-Policy`.
- Admin-only pprof at `/api/v1/admin/debug/pprof/` behind `BEDOCU_PPROF=true`.
- Frontend bundle budget (150 KB gzipped initial graph, no Monaco in it) and
  chunk groups in the Vite build.
- `just bench`, `just loadtest`, `just lighthouse`; a backup → restore round-trip
  test; `nix build` package.
- Startup reconcile indexes untracked files in `_attachments/`, so an unzipped
  backup restores fully.
- Path history (migration `00007`): old `/docs/...` links keep resolving after a
  rename or move.
- Session probe `GET /api/v1/auth/session` (no `401` noise on the login page).
- Editor: line-anchored synced scroll, leave guard for unsaved changes, header
  actions on `/new`, title diff in version history.
- Sidebar: **Move to…** dialog for keyboard and touch users.

### Changed

- Full-text search indexes Markdown-stripped text (migration `00008`), so link
  URLs are not searchable and snippets read as text; title matches are
  highlighted.

## [v0.6.0]

Commit [`846ad5e`](https://github.com/vukilis/bedocu/commit/846ad5e)

### Added

- **Backup import:** `POST /api/v1/me/backup/import?conflict=skip|overwrite|copy`
  (Settings → Account → Import backup). The zip is staged under `notes/.uploads/`
  and imported file by file with a per-file report; size limit
  `uploads.max_import_mb`, unpacked size at most 4×. Audit
  `document/backup_import`.
- Backup zips end with a `.bedocu.json` manifest (category names, note titles)
  so names survive a round trip.
- Editor toolbar paperclip attaches several files at once: images are embedded at
  the caret, other files linked at the end of the note.

### Changed

- Sidebar: a click on a category or folder name (or F2) renames it inline; a
  click elsewhere on the row toggles it.
- The Attachments page no longer uploads; attachments are added from the editor.

## [v0.5.0]

Commit [`841c82b`](https://github.com/vukilis/bedocu/commit/841c82b)

### Added

- **View access level:** a role binding without read or write shows only the
  category and its document titles. Opening a note answers `403 view_only` and
  the client shows a lock screen. The admin roles table has View / Read / Write
  columns.
- Read view breadcrumb: category and folder segments open a popover tree.
- Sidebar drag and drop moves a note to a category root or folder
  (`POST /api/v1/documents/{id}/move`, no content sent).
- Inline rename of categories and folders
  (`POST /api/v1/categories/{id}/folders/rename`, `409 folder_taken`).
- Editor **Close** button and `Esc` leave without saving, asking before
  discarding changes.

### Changed

- The address bar always shows the readable `/docs/<category>/[<folder>/...]<doc>`
  path; `/d/<id>` redirects there. A rename or move updates the URL without
  remounting the editor.

### Fixed

- Leaving an open note no longer bounces back to it.

## [v0.4.0]

Commit [`abaa0cb`](https://github.com/vukilis/bedocu/commit/abaa0cb)

### Added

- **Read view** by default: a note opens rendered, without Monaco; **Edit** (or
  `E`) opens the editor for writers and **Done** saves and returns. Copy link
  gives the readable `/docs/...` path.
- **Archive** page: list, restore (slug suffix on collision) and permanent
  delete, both audit-logged.
- **Attachments** page: list, image preview, download, delete, category filter.
- **About** page: version and build date (via `-ldflags`), Go version, links.
- **Search:** SQLite FTS5 with diacritic folding (incl. `đ`), kept in sync in the
  same transaction as document writes, permission filter inside the SQL, bm25
  ranking with a title weight, snippets. Search field in the top nav and a
  `Ctrl/Cmd+K` palette.
- **Public read-only links** (`/s/<token>`) behind `BEDOCU_PUBLIC_SHARING`:
  optional expiry, per-IP rate-limited public API, `noindex` / `no-referrer`,
  attachments only through the token path, revoked on archive, expiry sweep,
  admin list with revoke.
- Migrations `00004`–`00006` (FTS, document shares, list indexes).

### Changed

- Default attachment upload limit lowered to 5 MB.

## [v0.3.0]

Commit [`bf7acea`](https://github.com/vukilis/bedocu/commit/bf7acea)

### Added

- **Audit log:** asynchronous batched writer with a retention job; auth,
  document, category, attachment, settings and admin actions are logged.
- **Settings page:** profile (avatar upload, display name, email, username,
  password), active sessions with revoke, user logs with filters and cursor
  pagination (admins can filter by user), preferences, account deletion and
  backup zip download.
- `PATCH /api/v1/me/preferences` covers every preference; `syntax_theme` is
  validated against the curated theme list.
- The avatar image is shown in the top nav.

## [v0.2.1]

Commit [`6515dc5`](https://github.com/vukilis/bedocu/commit/6515dc5)

### Fixed

- `backend/internal/notes/` was never committed because the `notes/` and `data/`
  ignore patterns matched at any depth, so a fresh clone did not build. The
  patterns are now anchored to the repository root.

## [v0.2.0]

Commit [`87cb455`](https://github.com/vukilis/bedocu/commit/87cb455)

### Added

- Moving a document to another folder rebases its relative `_attachments/` links
  on save; moving it to another category also copies the linked files there.
- Admin: binding the built-in `user` role to a category asks for confirmation,
  and the role card warns that every user can see it.

### Changed

- Monaco: dropped the folding and links contributions (~13 KB gzipped smaller).

## [v0.1.1]

Commit [`4afdd0d`](https://github.com/vukilis/bedocu/commit/4afdd0d)

### Changed

- `.vscode/` is no longer tracked and is ignored.

## [v0.1.0]

Commit [`3bba86e`](https://github.com/vukilis/bedocu/commit/3bba86e)

First version (roadmap phases 0–6).

### Added

- Project skeleton: Go backend (stdlib `net/http`), React + TypeScript + Vite
  frontend embedded into one static binary, Nix flake, `justfile`.
- Configuration (code defaults < `config.yaml` < `BEDOCU_*` env), SQLite with WAL
  and separate read/write pools, embedded goose migrations `00001`–`00003`,
  multi-stage Dockerfile on distroless and `compose.yml`.
- Auth: argon2id passwords, server-side sessions, CSRF checks, login rate
  limiting, admin bootstrap from env, `bedocu reset-admin`.
- Layout: collapsible sidebar with categories and documents, top nav with the
  user menu.
- Categories and documents stored as plain Markdown files under `notes/`, with
  nested folders, atomic writes and a startup reconcile of files added by hand.
- Markdown editor: self-hosted Monaco, live preview (markdown-it + DOMPurify +
  shiki), autosave, version history, attachments.
- Roles and admin panel: users, custom roles bound to categories with read/write
  access.

[v4.1.0]: https://github.com/vukilis/bedocu/compare/v4.0.0...v4.1.0
[v4.0.0]: https://github.com/vukilis/bedocu/compare/v3.1.0...v4.0.0
[v3.1.0]: https://github.com/vukilis/bedocu/compare/v3.0.0...v3.1.0
[v3.0.0]: https://github.com/vukilis/bedocu/compare/v2.6.0...v3.0.0
[v2.6.0]: https://github.com/vukilis/bedocu/compare/v2.5.0...v2.6.0
[v2.5.0]: https://github.com/vukilis/bedocu/compare/v2.4.0...v2.5.0
[v2.4.0]: https://github.com/vukilis/bedocu/compare/v2.3.1...v2.4.0
[v2.3.1]: https://github.com/vukilis/bedocu/compare/v2.3.0...v2.3.1
[v2.3.0]: https://github.com/vukilis/bedocu/compare/v2.2.0...v2.3.0
[v2.2.0]: https://github.com/vukilis/bedocu/compare/v2.1.1...v2.2.0
[v1.0.0]: https://github.com/vukilis/bedocu/compare/v0.9.0...v1.0.0
[v0.9.0]: https://github.com/vukilis/bedocu/compare/07f9297...v0.9.0
[v0.8.1]: https://github.com/vukilis/bedocu/compare/9139b5b...07f9297
[v0.8.0]: https://github.com/vukilis/bedocu/compare/96de54e...9139b5b
[v0.7.0]: https://github.com/vukilis/bedocu/compare/846ad5e...96de54e
[v0.6.0]: https://github.com/vukilis/bedocu/compare/841c82b...846ad5e
[v0.5.0]: https://github.com/vukilis/bedocu/compare/abaa0cb...841c82b
[v0.4.0]: https://github.com/vukilis/bedocu/compare/bf7acea...abaa0cb
[v0.3.0]: https://github.com/vukilis/bedocu/compare/6515dc5...bf7acea
[v0.2.1]: https://github.com/vukilis/bedocu/compare/87cb455...6515dc5
[v0.2.0]: https://github.com/vukilis/bedocu/compare/4afdd0d...87cb455
[v0.1.1]: https://github.com/vukilis/bedocu/compare/3bba86e...4afdd0d
[v0.1.0]: https://github.com/vukilis/bedocu/commit/3bba86e
