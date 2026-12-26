# Changelog

All notable changes to BeDocu are documented here, written for the people who
use it. Notes for whoever runs the server (settings in `.env`, upgrade steps)
and short technical details (API, database migrations, activity log entries)
are under **Technical details**.
The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and the project uses [Semantic Versioning](https://semver.org/) (pre-1.0: a minor
version may contain breaking changes).

## [v9.0.0]

### Added

- **API keys:** let scripts and other apps use BeDocu as you. Create a key in
  Settings → **API keys** (new **Developer** group), pick what it may read or
  change and when it expires. You can rename or revoke it at any time and see when
  it was last used.
- Admins see a user's API keys in the user's details and can revoke them.
  Disabling a user revokes their keys.
- The activity log shows what was done with an API key.
- **API docs:** Settings → **API docs** explains how to use BeDocu from scripts and
  other apps, and lists everything an API key can do: what to send, what comes back,
  the access it needs and an example to copy. It always matches the version you run.
- The same description as an OpenAPI file to download, for tools like Postman or a
  code generator.
- **Webhooks:** BeDocu can tell your other apps when something changes, for example a
  chat bot when a note is edited. Add one in Settings → **Webhooks**: an address, the
  events you want and, if you like, one project only. You get events only about what you
  can see. The message carries only ids, never the title or text of a note.
- Every message is signed, so the receiver can check that it really comes from BeDocu.
  The signing secret is shown once and can be replaced at any time.
- **Send test** shows right away if the receiver answers, and **Deliveries** lists what
  was sent in the last 14 days, with the answer, the next try and a **Send again** button.
- Messages that don't get through are repeated for about nine hours. A webhook that keeps
  failing is switched off, and you get a notification.
- Admins can add webhooks for the whole instance in Admin → **Applications**. The
  dashboard warns when events were lost because the server was too busy.
- **Sign in to other apps with BeDocu:** an admin can register an external
  application in Admin → **Applications**. The application then asks you for access
  on a page that names it, shows what it wants to read or change, and where you go
  next. You allow it or not; it never sees your password.
- **Authorized apps:** Settings → **Authorized apps** lists the applications you
  allowed, what each one can do and when it was last used. **Revoke** ends its access
  at once.
- Admins see who uses an application, can revoke a user's access, turn an application
  off for a while, or delete it. A user's details list the applications they allowed.
  Disabling a user ends the access of their applications.
- The activity log shows which application made a change.
- **Embeds:** show a video or a document from another site inside a note. Put its
  address on a line of its own; readers get a card with a **Load** button, and the
  site is contacted only when they press it. Works for YouTube, Vimeo, Loom, Figma,
  diagrams.net, Google Docs, Sheets and Slides, and CodePen, as far as your admin
  turned them on (all of them start turned off).
- An `embed` code block sets the height and the title of an embed. The editor's
  toolbar has an **Embed** button that checks the address for you.
- **Load embeds automatically** (Settings → Preferences → Reading & editor) loads them
  as you scroll to them, without the click. Public pages always wait for the click.
- Admin → **Integrations** turns each site on or off without a restart, and **Reset**
  goes back to what `.env` says.
- **Plugins:** the documentation shows how to connect a program of your own to BeDocu,
  with a complete example that posts changed notes to a chat.
- The documentation has step-by-step tests for API keys, webhooks, OAuth, embeds and
  plugins, with the expected result of each and what to do when one fails.

### Changed

- **A sign-in link from an email** takes you back to the page you wanted to open, not
  always to Home.
- Going full screen inside a slide (a video) no longer ends the presentation when you
  leave it.

**Technical details:**

- Send a key as `Authorization: Bearer bdk_…`; no CSRF header is needed. Limits: 20
  keys per user, 365 days or no expiry, 600 requests per minute per key.
- API: `GET/POST /api/v1/me/api-keys`, `PATCH/DELETE /api/v1/me/api-keys/{id}`,
  `GET /api/v1/admin/users/{id}/api-keys`,
  `DELETE /api/v1/admin/users/{id}/api-keys/{key_id}`. New error codes
  `invalid_token`, `insufficient_scope`, `session_required`, `invalid_scope`,
  `api_key_limit`.
- Migration `api_keys` (SQLite `00046`, PostgreSQL and MariaDB `00025`).
- Activity log: `settings/api_key_create`, `api_key_rename`, `api_key_revoke`,
  `admin/user_api_key_revoke`, `auth/api_key_failed`; entries made with a key carry
  `via` and `via_key`.
- API: `GET /api/v1/openapi.json` (no session or key needed, OpenAPI 3.1, `ETag` with
  `Cache-Control: no-cache`, 120 requests per minute per IP). It lists the endpoints an
  API key can use and the public ones; admin, sign-in and session-only endpoints are
  left out. Features that are off are not listed.
- Webhooks need `BEDOCU_SECRET_KEY` (it encrypts the signing secrets). New setting
  `BEDOCU_WEBHOOK_ALLOW_PRIVATE` (default `false`): `true` also allows `http://` and
  private addresses.
- Requests go straight to the receiver: `HTTP_PROXY` / `HTTPS_PROXY` are used for webhooks
  only with `BEDOCU_WEBHOOK_ALLOW_PRIVATE=true`.
- API (signed-in session only, no API keys): `GET/POST /api/v1/me/webhooks`,
  `PATCH/DELETE /api/v1/me/webhooks/{id}`, `POST …/{id}/test`, `POST …/{id}/rotate-secret`,
  `GET …/{id}/deliveries`, `POST …/{id}/deliveries/{delivery_id}/redeliver`, and the same
  under `/api/v1/admin/webhooks`. New error codes `webhook_limit`, `webhook_disabled`.
- `GET /api/v1/me/notifications` has a new kind `webhook_disabled`: such an entry has
  `document: null` and a new `webhook` field (null for the other kinds).
- Migration `webhooks` (SQLite `00047`, PostgreSQL and MariaDB `00026`): tables `webhooks`
  and `webhook_deliveries`; `notifications.document_id` becomes nullable.
- Activity log: `webhook_create`, `webhook_update`, `webhook_delete`, `webhook_test`,
  `webhook_secret_rotate`, `webhook_redeliver`, `webhook_auto_disable` in the areas
  `settings` (own) and `admin` (instance-wide). They hold the host, never the full address.
- OAuth 2.0 authorization code flow with PKCE (`S256`) for applications with a client
  secret; the scopes are those of the API keys. Access tokens (`bdo_…`) last 1 hour,
  refresh tokens (`bdr_…`) 30 days and change with every use. 600 requests per minute per
  user and application.
- For applications: `GET /oauth/authorize` (the consent page), `POST /api/v1/oauth/token`,
  `POST /api/v1/oauth/revoke`, `GET /.well-known/oauth-authorization-server`.
- API: `GET/POST /api/v1/admin/oauth-apps`, `PATCH/DELETE /api/v1/admin/oauth-apps/{id}`,
  `POST …/{id}/rotate-secret`, `POST/DELETE …/{id}/logo`, `GET …/{id}/grants`,
  `DELETE …/{id}/grants/{grant_id}`, `GET /api/v1/admin/users/{id}/oauth-grants`,
  `GET /api/v1/me/oauth-grants`, `DELETE /api/v1/me/oauth-grants/{id}`, and for the consent
  page `GET/POST /api/v1/oauth/authorize`, `GET /api/v1/oauth/apps/{id}/logo`. New error
  codes `invalid_oauth_request`, `consent_required`.
- Migration `oauth` (SQLite `00048`, PostgreSQL and MariaDB `00027`). Application logos are
  files in `data/oauth-logos/` (size limit `BEDOCU_MAX_LOGO_KB`). No new settings.
- Activity log: `auth/oauth_grant`, `auth/oauth_deny`, `auth/oauth_failed`,
  `settings/oauth_grant_revoke`, `admin/oauth_app_create`, `oauth_app_update`,
  `oauth_app_delete`, `oauth_app_secret_rotate`, `oauth_grant_revoke`; entries made by an
  application carry `via` = `oauth` and its name in `via_key`.
- New settings: `BEDOCU_EMBEDS` (comma list of `youtube`, `vimeo`, `loom`, `figma`,
  `drawio`, `googledocs`, `googlesheets`, `googleslides`, `codepen`; default none; an
  unknown name stops the start) and `BEDOCU_DEFAULT_EMBEDS_AUTOLOAD` (default `false`).
- The Content-Security-Policy now always has `frame-src`: the sites that are on, or
  `'none'`. Pages that are already open keep the old policy until they are reloaded.
- API: `GET /api/v1/admin/embeds`, `PATCH` and `DELETE /api/v1/admin/embeds/{id}`
  (`DELETE` = back to `.env`); `embeds` (list of ids) in `GET /api/v1/config` and in the
  public share answer; preference `embeds_autoload`.
- Migration `embeds` (SQLite `00049`, PostgreSQL and MariaDB `00028`): table
  `embed_providers` and column `user_preferences.embeds_autoload`.
- Activity log: `admin/embed_update`.

## [v8.5.0]

### Added

- **Note width:** open notes can be **Normal** (as before), **Wide** or **Full**,
  which uses all the room there is.
- **Note font:** read your notes in a **Sans**, **Serif** or **Mono** font. Code
  and the editor keep their own font.
- **Editor text size:** the text you type can now have its own size. Until you
  choose one, it stays the same as the note text size.
- **Line numbers and word wrap** in the editor can be turned on and off.
- **Default note type:** choose what **New Note** starts with, for example a
  to-do list.
- **A sidebar your way:** hide the Calendar or Templates section, and switch
  **Sidebar density** to **Compact** to fit more projects and notes.

### Changed

- Settings → Preferences has two new sections, **Reading & editor** and
  **Tabs**, so related settings are together.

**Technical details:**

- New preferences and their defaults in `.env`: `note_width`
  (`BEDOCU_DEFAULT_NOTE_WIDTH`), `note_font` (`BEDOCU_DEFAULT_NOTE_FONT`),
  `editor_text_size` (`BEDOCU_DEFAULT_EDITOR_TEXT_SIZE`, `0` = the same as the
  note text size), `editor_line_numbers` (`BEDOCU_DEFAULT_EDITOR_LINE_NUMBERS`),
  `editor_word_wrap` (`BEDOCU_DEFAULT_EDITOR_WORD_WRAP`), `new_note_type`
  (`BEDOCU_DEFAULT_NEW_NOTE_TYPE`), `sidebar_calendar`
  (`BEDOCU_DEFAULT_SIDEBAR_CALENDAR`), `sidebar_templates`
  (`BEDOCU_DEFAULT_SIDEBAR_TEMPLATES`) and `sidebar_density`
  (`BEDOCU_DEFAULT_SIDEBAR_DENSITY`).
- Database migration: SQLite `00045`, PostgreSQL and MariaDB `00024`.

## [v8.4.0]

### Added

- **Who is that?** Point at an `@username` in a note (or tap it, or reach it
  with Tab) to see a small card with the user's picture, name and username.
  If you can edit the note, the card also says when that user is reading it
  right now.
- **Compact tabs:** Settings → Preferences → **Tab size** switches the tabs
  above the note between **Normal** and **Compact**. Compact tabs are lower and
  narrower, so more of them fit and the note gets more room.

### Changed

- Your profile picture is now also visible to people who can read a project you
  can read too. Until now only you and admins saw it.

### Fixed

- Link previews now also work in a note that was empty when you opened it.

**Technical details:**

- `GET /api/v1/projects/{id}/members` answers `avatar_url`, and
  `GET /api/v1/users/{id}/avatar` also serves users who share a readable project
  with the avatar's owner.
- New preference `tabs_mode` (`normal` or `compact`); its default is
  `BEDOCU_DEFAULT_TABS_MODE` (`normal`). Database migration: SQLite `00044`,
  PostgreSQL and MariaDB `00023`.

## [v8.3.0]

### Added

- **Tabs can be turned off:** Settings → Preferences → **Tabs**. Notes then open
  one at a time, without the tab bar, and Ctrl/Cmd+click on a note link opens a
  browser tab again. Your tabs are back when you turn it on.

**Technical details:**

- New preference `show_tabs`; its default is `BEDOCU_DEFAULT_SHOW_TABS`
  (`true`). Database migration: SQLite `00043` (there is no `00042`), PostgreSQL
  and MariaDB `00022`.

## [v8.2.0]

### Added

- **Tabs:** open notes are now tabs above the note, so you can jump between
  them quickly. A click opens a note in the current tab. A middle click or
  Ctrl/Cmd+click on a link to a note opens it in a new tab in the background.
  **Open in new tab** in a sidebar row's ⋯ menu, or Ctrl/Cmd+Enter in the
  search, opens a new tab and goes to it.
- **Pinned tabs** come first and stay open. Settings → Preferences →
  **Pinned tabs** chooses what they show: only an icon, a short title or the
  full title.
- **Right-click a tab** to pin it, copy its link, move it, or close it, the
  others, those to the right or all. You can also drag tabs to reorder them.
- Tabs survive a reload and remember their split view. A tab whose note was
  archived or deleted is marked. Up to 20 tabs stay open; after that the one
  you used least recently closes, but never a pinned one.
- **Keyboard shortcuts** for tabs: next (Alt+.), previous (Alt+,), close
  (Alt+X), reopen the last closed one (Alt+Z), pin or unpin (Alt+I). Change them
  in Settings → Shortcuts.
- Phones have no tabs and work as before; Settings and Admin don't show the tab
  bar.

### Changed

- Ctrl/Cmd+click and middle click on a note link open a tab inside bedocu, not
  a browser tab. Ctrl/Cmd+Shift+click still opens a browser tab.

### Fixed

- With autosave off, leaving the editor right after typing now always asks
  before dropping the changes.

**Technical details:**

- Tabs are kept in the browser, separately for each user, and are not shared
  between devices; only note ids are stored.
- New preference `pinned_tabs` (`icon`, `short`, `full`); its default is
  `BEDOCU_DEFAULT_PINNED_TABS` (`short`). Database migration: SQLite `00041`,
  PostgreSQL and MariaDB `00021`.
- New shortcut ids in the `shortcuts` preference: `tab_next`, `tab_prev`,
  `tab_close`, `tab_reopen`, `tab_pin`.

## [v8.1.0]

### Added

- **HTTPS out of the box:** `compose.yml` now has two optional reverse proxies
  to choose from. **Caddy** gets and renews the certificate for your domain by
  itself; **nginx** uses a certificate you already have. The documentation
  explains how to turn either one on, and how to make your own certificate for
  a test or an internal network.
- The documentation explains how to run bedocu on a network that reaches the
  internet only through an HTTP proxy.

**Technical details:**

- `HTTP_PROXY`, `HTTPS_PROXY` and `NO_PROXY` in `.env` apply to requests to SSO
  providers (they already worked, now documented); SMTP and the database
  connect directly.
- Both proxies are commented out, so existing installs don't change. Their
  example configs are `proxy/Caddyfile` and `proxy/nginx.conf`; the settings are
  `BEDOCU_BASE_URL`, `BEDOCU_COOKIE_SECURE` and `BEDOCU_TRUSTED_PROXIES` in
  `.env`. See "Behind a reverse proxy" in DOCUMENTATION.md.

## [v8.0.0]

### Added

- **Live updates:** what others change shows up at once, without reloading:
  new, renamed, moved and archived notes, collections and projects in the
  sidebar, who is editing or reading a note, and notifications. If the live
  connection drops, the app checks for changes every few seconds as before.
- **Present** in a note's **More options** (⋮) menu shows the note as
  full-screen slides, cut at every `---` line and every level 1 or 2 heading.
  Arrow keys, space, Page Up/Down, Home and End move between slides (on
  phones, swipe); Esc leaves. On small screens the text is smaller and wide
  tables and code scroll sideways. **Exit full screen** keeps presenting in
  the window. **Go live** lets others watch: **Copy watch link** gives a link
  that shows everyone who can read the note the slide you are on, and people
  reading the note see "… is presenting this note" with **Watch**.
  **Stop live** ends it.
- **Split view** in the **More options** (⋮) menu opens the same note a
  second time next to it, with the new right pane selected. Click a pane to
  select it (it gets a coloured border): notes you open from the sidebar or
  the search open in the selected pane, and links inside a note open in its
  own pane. **Edit** in a pane opens that note's editor over the whole page;
  **Done**, **Close** or Esc brings both panes back. **×** closes a pane. On
  smaller screens one pane is shown at a time, with tabs to switch.
- **Duplicate** in the **More options** (⋮) menu makes a copy of the note next
  to it, named `<title> (copy)` (`(copy 2)`, … when that name is taken), and
  opens it. The copy starts with its own history; people mentioned in it are
  not notified again.
- **Export**, a new icon in a note's header left of **Version history** (read
  view and editor), saves the note as **Markdown** (the file as stored),
  **HTML** (one file you can open anywhere, with its images inside),
  **TextBundle** (a `.textpack` with the text and its attachments) or prints
  it (**Print** shows only the note, without the app around it). In the editor
  it exports what you are writing, unsaved changes included.
- People who read a note through its public link show up for the note's
  writers as guests: **Guest +N** next to the readers' avatars in the header
  (large screens) and a **Guests** row at the top of the **Viewers** panel.
  Guests are counted only while the page is open; nothing about who they are
  is recorded.
- When a note's file was changed outside bedocu (for example edited on the
  server), its footer says **Edited outside bedocu** with the date, and its
  version history shows where that happened. The first save in bedocu after
  such a change always keeps a version, so the outside edit can be compared
  and restored.
- When renaming or moving a note, folder, collection or project updates the
  links in other notes, their version history shows a line such as
  **Links updated: Note “Plan” renamed** between the versions (no new version
  is made).
- The **New** menu of a project, collection or folder in the sidebar lists
  every note type (Documentation, Install procedure, Diagram, To-do list), so
  you can start a note of that type in one click.
- The editor shows the note's breadcrumb above the title. The breadcrumb's
  tree works with the keyboard: arrow keys move between items and open or
  close them, Home/End jump to the first or last one, and typing a letter
  jumps to the next item starting with it.
- The user menu (your avatar, top right) has more quick settings:
  **Keyboard shortcuts** lists every shortcut with your own keys (also with
  Ctrl+/ or ⌘/, changeable in Settings → Shortcuts), **Do not disturb** turns
  silent notifications on or off, **Colour theme** switches the app's colours
  next to Light/Dark/System, and **Help & about** shows the version and links
  to what's new, the documentation, reporting an issue and the About page.

### Changed

- The **On this page** list (a note's table of contents) has a new look, the
  same in the column beside a note, in the header pop-up and in the editor:
  sections sit on a rail that lights up at the one you are reading, the header
  shows how many sections there are and where you are (e.g. `3 / 8`) with a
  progress bar, and **Back to top** jumps back up. Picking a section scrolls
  smoothly there; the pop-up opens on the current section and moves with the
  arrow keys. On phones the list opens as a sheet from the bottom.
- The note header fits its space better on phones and medium screens (also
  with the sidebar open). In the read view the location and the title each
  get a full row (a long location wraps, the title shows up to three lines),
  with the type, the lock and the note options in a bar below; on wide screens
  everything stays in one row. In the editor the location and type sit below
  the title; on phones they fold away behind a button next to the title (open
  from the start for a new note).
- On phones, the note header's **More options** (⋮), **Share**, **Viewers**
  and **Export** buttons open a panel from the bottom of the screen with
  larger rows instead of a small menu, and **Linked from** opens its own
  panel.
- On phones, the account menu (your avatar in the top bar) opens as a panel
  from the right with larger rows and the same options as on a computer
  (colour themes as a row of swatches), with **Log out** at the bottom.
- The avatars of who is reading a note right now are shown in its header only
  on large screens; on smaller ones they are in the **Viewers** panel. With
  more than three readers the header shows three avatars and a round **…**
  (hover it for the other names). The list of signed-in readers in the
  **Viewers** panel scrolls on its own, so the panel keeps a medium height.
- A folder you drag to another place in the sidebar stays expanded where it
  lands, with its open sub-folders, also when it moves to another project (by
  dragging or with **Move to…**).
- In a new note made from a template, the preview shows the note's title and
  project in place of `{{title}}` and `{{project}}` before the first save.

### Fixed

- A note's header buttons no longer run off the screen on phones, or on
  tablets and small windows with the sidebar open: where space is short,
  **Edit**, **Close**, **Done**, **Save** and the note type show only their
  icon, so **Share**, **Viewers**, **Export** and **More options** (⋮) stay
  visible.
- Links to other notes in a workspace template still work in a note created
  from it.
- Files uploaded into a new template that is not saved yet move with it when
  you switch it to another project. Workspace templates can't hold files, so
  switching to the workspace warns you, and saving is refused until those
  links are removed.
- Renaming or moving a note no longer changes link-like text inside inline
  code (`` `[x](plan.md)` ``) in the notes that link to it; only real links
  are updated.
- Version history shows an old version with the note type it had then (e.g.
  an install procedure's steps), not the note's current type.

**Technical details:**

- Migration SQLite `00040_note_history`, PostgreSQL/MariaDB `00020`: adds
  `documents.external_edit_at`, `document_versions.type`,
  `document_versions.external_edit_at` and the index `audit_logs_target`.
- New route `GET /api/v1/events`: a Server-Sent Events stream of changes (ids
  and changed field names only, filtered per user), heartbeat every 25 s,
  replay after `Last-Event-ID`, at most 20 streams per user and 5000 per
  process (`429 too_many_streams`). Behind nginx, turn buffering off for it
  (see DOCUMENTATION.md, Behind a reverse proxy). New event types
  `presence.changed`, `presentation.started`, `presentation.ended`,
  `presentation.slide`.
- New routes `GET` / `PUT` / `DELETE /api/v1/documents/{id}/presentation` and
  `PUT` / `DELETE /api/v1/documents/{id}/presentation/viewers` (live
  presentations, kept in memory); watch link `/d/<id>?present=watch`. Audit
  `document/present_start`, `document/present_end`.
- New route `POST /api/v1/documents/{id}/duplicate` (`201`, the new
  document); audit `document/duplicate`, event `document.created` with
  `meta.duplicate_of`.
- New public routes `PUT` / `DELETE /api/v1/public/shares/{token}/presence`
  (guest heartbeat, in memory only, at most 500 guests per note); the note
  presence answer (`PUT /api/v1/documents/{id}/presence`) adds `guests`.
- `GET /api/v1/documents/{id}/versions` adds `markers` (link rewrites read
  from the activity log, gone with it after `BEDOCU_LOG_RETENTION_DAYS`);
  version rows add `type` and `external_edit_at`, documents add
  `external_edit_at`. New audit action `document/links_rewrite`.
- `POST /api/v1/templates` takes an optional `attachments_from` (project id):
  the attachments the content links to are copied from that project into the
  template's project (read access to the source needed).
- New keyboard shortcut id `shortcuts_help` (default `Mod+/`) in the
  `shortcuts` preference.

## [v7.1.0]

Groundwork for the developer platform (API keys, webhooks) and live updates.
Nothing changes in what you see or do.

**Technical details:**

- Internal event bus: notes, collections, folders, projects, templates, share
  links, edit locks, permissions, groups, tags and notifications publish an
  event after each successful change (ids and changed field names only, never
  note content). Nothing consumes them yet; v8 webhooks and live events will.
- Every `/api/v1` route is declared with a resource and an access kind, and
  routes that need a browser session (password, sessions, passkeys, TOTP,
  sign-in flows) are marked; the full route list is kept in
  `backend/internal/httpapi/testdata/routes.golden`. No route changed.

## [v7.0.0]

### Added

- **Calendar.** Pick a day (or shift-click or drag for a range) in the
  sidebar calendar to open the Calendar page: the notes created or modified
  then are listed on the left (each marked Created or Modified) and your
  notifications from those days on the right. Next to the month, an
  **Overview** shows how many notes were created and modified then, your
  unread notifications, the most active projects and who worked on them;
  click **Created** or **Modified** to show only those notes, or a project
  to narrow everything to it. Links to a day or range can be shared.
- **Mini calendar in the sidebar.** The first section of the sidebar is a
  small calendar that marks the days with created or modified notes; click a
  day, or shift-click or drag to pick a range, to open it in the Calendar
  page.
- **Unread notifications in the calendar.** The sidebar calendar marks the
  days on which notifications you haven't read yet arrived with a red dot.
  The mark goes away once you read them. On the Calendar page, the Notifications column lists the
  notifications that arrived in the selected days and the note each one is
  about; click one to open the note.
- **To-do lists.** A new note type, **To-do list**, starts with a task list.
  Its page shows how many tasks are done.
- **Tick tasks without opening the editor.** In any note you can edit, click
  a task's checkbox to mark it done or not done; the note is saved right away.
  If someone else is editing the note or changed it meanwhile, you are told
  and nothing is overwritten.
- **Tags.** Write `#tag` anywhere in a note (for example `#linux` or
  `#linux/arch`; a `/` is part of the name, so `#linux/arch` is a tag of its
  own) to tag it. Tags show as chips in
  the note; click one to see every note with it. The new **#** button in the
  sidebar header (or `Ctrl/Cmd+Alt+T`) swaps the projects for a list of your
  tags with how many notes use each, as a tree (one row per tag) or as compact
  tiles sized to the tag name, sorted by name or by how many notes use them. Clicking a tag there (or a chip in a note) opens the **Tags**
  page with the notes of that tag, where they live and when they last
  changed, filterable by project and note type. The sidebar now titles its
  sections **Projects** and **Tags**. The editor
  suggests existing tags as you type `#`. Search finds tags too: type a word
  or `#` and matching tags are listed next to the notes; pick one (or type
  `#tag`) to narrow the results to that tag. You only see tags of notes you can read.
- **Manage tags in Settings.** Settings → Content → **Tags** lists every tag
  with its number of notes. Open a tag to see its notes, **Rename** it, **Merge** it into another tag, or **Remove** it
  (the `#` is dropped, the word stays). Only notes you can edit are changed,
  each saved as a new version; notes you can't edit or someone else is
  editing are skipped and reported.
- **Tags on the admin dashboard.** The dashboard shows how many tags the
  active notes use.

### Changed

- Date fields (the activity log filter and a public link's expiry) use a new
  date picker whose weeks start on the day set in your preferences.
- Warnings on the admin dashboard (such as "only one admin account") can be
  dismissed with an × button. The browser remembers it, and the warning
  comes back when its message changes.

**Technical details:**

- New endpoint `GET /api/v1/documents/calendar?from=&to=&field=created|updated|any&tz=&project_id=` (counts per day, at most 62 days). `GET /api/v1/documents/recent` takes `from`, `to`, `field` and `cursor` and answers `next_cursor`; rows carry `created_at` and `created_by`.
- New endpoint `GET /api/v1/documents/calendar/summary?from=&to=&project_id=` (the Calendar overview); `field=modified` on the calendar and recent list (changed after creation).
- New endpoint `GET /api/v1/me/notifications/calendar?from=&to=&tz=` (unread notifications per day, at most 62 days). `GET /api/v1/me/notifications` takes an optional `from`/`to` range (unix ms, at most 366 days).
- Document and template type `todo`. Migrations: SQLite `00038_todo_type`, PostgreSQL/MariaDB `00018_todo_type` (widen the type check, add the `documents_created` index).
- Tags: new endpoints `GET /api/v1/tags?project_id=&type=&q=&limit=` and `GET /api/v1/tags/documents?tag=&project_id=&type=&cursor=&limit=`; `GET /api/v1/search` takes `tag=`. Migrations: SQLite `00039_document_tags`, PostgreSQL/MariaDB `00019_document_tags` (existing notes are indexed on the first start). New shortcut id `tags`.
- Tag management: `POST /api/v1/tags/rename {from, to}` and `POST /api/v1/tags/remove {tag}` → `{changed, skipped: [{id, title, reason}], remaining}` (at most 1000 notes per call); audit `document/tag_rename`, `document/tag_remove`. `GET /api/v1/admin/stats` adds `tags`.

## [v6.0.0]

### Added

- **Find users faster.** Admin → Users has a search field and filters for
  status, role, group, two-factor and last sign-in.
- **Act on many users at once.** Select users to disable or enable them, add
  or remove a role or group, or sign them out everywhere. You see the result
  for each user.
- **User details.** Click a user to see their roles, groups, projects,
  sign-in methods, sessions and recent activity in a side panel. The row menu
  also has **Sign out everywhere**.
- **Require a new password.** When you create a user, reset a password or
  edit a user, you can require a password change at the next sign-in. Until
  the user picks a new password, bedocu shows only the change-password
  screen.
- **Invite by email.** Send a user an invitation with a link to set their
  password. The link is valid for 24 hours.
- **Safer user deletion.** Before you delete a user, you see which projects
  move to which admin and what they will be called.
- Admins can mark a user's email as verified or unverified.
- **Admin → Logs.** The full activity log has its own Admin page, with
  filters for user, dates, level, area and action, and an **Export CSV**
  button. Settings → Logs now shows only your own activity, and you can filter
  it by action too.
- **A richer dashboard.** The admin dashboard shows disk use (notes,
  attachments, archive, database and other data), signed-in sessions, notes
  open in an editor, and a chart of sign-ins, created and edited notes for the
  last 7 or 30 days. Warnings at the top point out what needs attention:
  a broken SSO provider, a missing secret key, failing mail, flagged notes,
  missing note files, or only one admin. Each warning links to the place where
  you fix it.
- **Check access.** Pick a user and a project to see what that user may do at
  the project and in each collection, and which role, entry, group, ownership
  or admin right gives it.
- **Admin → Projects.** Search and filter by owner, sharing and content, and
  see each project's size, notes, archived notes, last change and who it is
  shared with. Admins can rename and delete any project and open its settings
  panel from there. Deleting tells you what still keeps a project from being
  deleted.
- **Admin → Groups** shows the projects each group can reach, and whether a
  member was added by an admin or by sign-in through an SSO provider.
- **Admin → Public links** filters links by status (live, expired, revoked),
  project and creator, revokes several at once and changes a link's expiry.
- **Admin → Authentication** shows how many accounts use two-factor and which
  have no way to sign in, and can send you a test email. Each SSO provider
  shows its linked accounts and last sign-in, and a **Test** button checks its
  endpoints and credentials.
- **Blacklist** rules count their hits. You can try a pattern before saving
  it, and export or import the rule list.
- **Admin → Emojis** shows how often each emoji is used, renames emojis and
  imports many at once from a zip file. Notes keep the old `:name:` text, so
  a renamed emoji no longer shows there until you change it to the new name.

### Changed

- Settings → Archive, Attachments, Projects, Collections and Templates, and
  Admin → Roles now sit in a card with a title, like the other pages.

**Technical details:**

- Migrations SQLite `00035_admin_users`, `00036_blacklist_hits`,
  `00037_audit_action_index`, PostgreSQL/MariaDB `00015_admin_users`,
  `00016_blacklist_hits`, `00017_audit_action_index`
  (`users.must_change_password`, `auth_tokens` purpose `invite`,
  `blacklist_rules.hit_count`, `last_hit_at`, index
  `audit_logs(category, action, created_at)` for the activity chart and the log
  filters).
- New error `403 password_change_required`: while a password change is
  required, a session may use only the session probe, `GET /api/v1/me`,
  `PUT /api/v1/me/password` and logout.
- API users: `GET /api/v1/admin/users` takes `q`, `status`, `role_id`,
  `group_id`, `totp`, `last_login=never` or `inactive_days=N`; rows carry
  `has_password`, `must_change_password`. New `POST /api/v1/admin/users/bulk`,
  `GET /api/v1/admin/users/{id}/detail`, `.../delete-preview`,
  `POST .../invite`, `POST /api/v1/auth/invite`; create, PATCH and password
  reset take `must_change_password`, PATCH takes `email_verified`. The invite
  needs working mail and the `password` method.
- API logs: `action=` filter on `/api/v1/me/logs` and `/api/v1/admin/logs`;
  `GET /api/v1/admin/logs/export` streams CSV with the same filters.
- API dashboard: `GET /api/v1/admin/stats` adds `storage` (bytes, measured at
  most once a minute), `sessions_active`, `locks_active`, `activity` (30 UTC
  days) and `warnings`.
- API access and projects: `GET /api/v1/admin/access?user_id=&project_id=`;
  admin project rows add `size_bytes`, `collections_count`, `archived_count`,
  `attachments_count`, `last_change_at`, `shared_with`; group rows add
  `projects`, member rows `source_name`.
- API links: `GET /api/v1/admin/shares?status=&project_id=&created_by=`,
  `PATCH /api/v1/admin/shares/{id}`, `POST /api/v1/admin/shares/revoke`.
- API authentication: `POST /api/v1/admin/auth/providers/{id}/test`,
  `POST /api/v1/admin/auth/mail/test`; `GET /api/v1/admin/auth` adds
  `overview`, provider rows `identities_count`, `last_used_at`.
- API blacklist and emojis: `POST /api/v1/admin/blacklist/test`,
  `GET .../export`, `POST .../import`; `GET /api/v1/admin/emojis` (with
  `usage_count`), `PATCH /api/v1/admin/emojis/{id}`,
  `POST /api/v1/admin/emojis/import`.
- Activity log: `admin/user_invite`, `admin/user_email_verify`,
  `auth/invite_accept`, `admin/logs_export`, `admin/share_update`,
  `admin/auth_provider_test`, `admin/mail_test`, `admin/blacklist_import`,
  `admin/emoji_rename`, `admin/emoji_import`.
- No new dependencies; the activity chart is plain SVG.

## [v5.2.0]

### Changed

- **QR sign-in shows the account.** The page where you approve a QR sign-in
  now shows which account the other device will be signed in to, with
  **Use another account** to switch before you approve. The confirmation
  names the account too.

## [v5.1.0]

### Added

- **Two-factor authentication.** Turn it on in Settings → Security with any
  authenticator app: scan the QR code, confirm with a code and save your ten
  recovery codes. After that, signing in with a password, an email code or an
  email link also asks for the 6-digit code from the app (or a recovery code).
  You can make new recovery codes or turn two-factor off with a current code.
  Admins can reset it for a user who lost their device.
- **Sign in with a QR code.** When your administrator enables it, the login
  page shows a QR code. Scan it with a phone or computer where you are already
  signed in, check which device is asking, and approve: the browser signs in
  without typing anything. Codes expire after 2 minutes and work once.
- **Database on the admin dashboard.** Admin → Dashboard shows which database
  the instance runs on (SQLite, PostgreSQL or MariaDB) and its version.
- **Attachments per user.** Admin → Users has an Attachments column with how
  many files each user uploaded and how much space they take.
- **Selection count in the editor.** While text is selected, the editor footer
  shows how many words and characters are selected (all selections together
  when you use several cursors). Works in the note and template editors.
- **Groups.** Admins create groups of users in Admin → Groups (create,
  rename, delete, add and remove members).
- **Access for single users and groups.** A project's or collection's
  Settings → Permissions now gives access to single users and to groups, next
  to roles. Besides View, Read and Write there is **Manage**: the person (or
  group) may also change that place's permissions, icon and colour. Renaming
  and deleting a project stays with its owner and admins. A collection entry
  changes the access the same user or group has on the project.
- **Groups from your SSO provider.** An SSO provider can send each user's
  groups: on every sign-in the user joins or leaves the bedocu groups with the
  same names. Optionally, members of one provider group become admins.
- **Blacklist.** In Admin → Blacklist, admins block self sign-up by email
  address or domain, username or IP address (also ranges), and list words or
  patterns that notes may not contain. A content rule either rejects the save
  (the editor shows which text is not allowed) or lets it through and flags
  the note: admins get a notification and see it under Flagged notes until
  they resolve it.

### Changed

- **Fullscreen editing hides the top bar.** In fullscreen the note and
  template editors also hide the app's top navigation bar; it comes back when
  you leave fullscreen.

### Technical details

- New sign-in method `qr` for `BEDOCU_AUTH_METHODS` (off by default).
- Two-factor needs `BEDOCU_SECRET_KEY`; authenticator keys are stored
  encrypted with it.
- Migration SQLite `00032_totp`, PostgreSQL/MariaDB `00012_totp` (tables
  `user_totp`, `totp_recovery_codes`).
- API: `/api/v1/me/totp` (status, `setup`, `enable`, `disable`,
  `recovery-codes`), `POST /api/v1/auth/totp` (second sign-in step; first
  factors answer `{"totp_required": true}`), `DELETE
  /api/v1/admin/users/{id}/totp`, `/api/v1/auth/qr/start`, `/poll`,
  `/api/v1/auth/qr/{id}` (`approve`, `deny`).
- Activity log: `settings/totp_enable`, `totp_disable`,
  `totp_recovery_regenerate`, `admin/user_totp_reset`, `auth/qr_approve`,
  `auth/qr_deny`; `auth/login` gets meta `mfa` and method `qr`.
- New dependency `rsc.io/qr` (QR codes drawn on the server as SVG; no
  frontend library).
- API: `GET /api/v1/admin/stats` answers `database: {engine, version}`
  (`engine` = `sqlite` | `postgres` | `mariadb`); admin user rows carry
  `attachments_count` and `attachments_bytes`.
- Migrations SQLite `00033_groups_acl`, `00034_blacklists`, PostgreSQL/MariaDB
  `00013_groups_acl`, `00014_blacklists` (tables `groups`, `group_members`,
  `project_acl`, `collection_acl`, `blacklist_rules`, `blacklist_flags`; views
  `acl_project_grants`, `acl_collection_grants`; notification kind
  `flagged`; columns `user_roles.source`, `auth_providers.field_groups`,
  `auth_providers.admin_group`).
- API: `/api/v1/admin/groups` (+ `/{id}/members/{user_id}`),
  `GET /api/v1/directory`, `PUT/DELETE
  /api/v1/{projects|collections}/{id}/permissions/users/{user_id}` and
  `.../groups/{group_id}` (access `view|read|write|manage`); permission
  answers carry user and group entries; project rows carry `can_rename`
  (`can_manage` now means manage at the root), collection rows `can_manage`.
  `/api/v1/admin/blacklist/rules`, `/api/v1/admin/blacklist/flags`
  (`/{id}/resolve`). New errors `409 group_name_taken`, `400
  subject_not_bound`, `400 invalid_pattern`, `403 signup_blocked`, `422
  content_blocked`; `/login/done` error `signup_blocked`.
- SSO providers take `field_groups` and `admin_group` (GUI, or env
  `BEDOCU_SSO_<K>_FIELD_GROUPS`, `BEDOCU_SSO_<K>_ADMIN_GROUP`).
- Activity log: `admin/group_create`, `group_rename`, `group_delete`,
  `group_member_add`, `group_member_remove`, `blacklist_rule_create`,
  `blacklist_rule_update`, `blacklist_rule_delete`, `blacklist_flag_resolve`,
  `auth/sso_group_sync`, `auth/signup_blocked`, `document/content_blocked`,
  `document/content_flagged`; `project/permission_set` and
  `permission_delete` get meta `subject`.

## [v5.0.0]

### Added

- **More ways to sign in.** Besides a username and password, you can now sign
  in with a 6-digit code sent to your email, with a sign-in link sent to your
  email, or with a passkey (your device's fingerprint, face or PIN). Your
  administrator decides which of these are available.
- **Continue with email:** type your email on the login page and you get a
  code to sign in with. Codes work once, expire after 10 minutes and stop
  working after 5 wrong tries. Sign-in links expire after 15 minutes and ask
  you to confirm when opened in a different browser than the one that asked
  for them. The login page never reveals whether an address has an account.
- **Passkeys:** add, rename and remove them in Settings → Security, then sign
  in without typing a username. Your browser can offer the passkey
  automatically.
- **Sign in with GitHub, GitLab, Google and other accounts.** Admins add these
  in Admin → Authentication → **SSO providers**. Ready-made templates fill in
  most of the settings, including any OpenID Connect service (Keycloak,
  Authentik, Authelia, Zitadel, Entra ID, …), where **Discover** finds the
  rest from the service's address. Each provider gets a **Continue with …**
  button on the login page, and you can link it to your account in
  Settings → Security. Providers can be edited, turned off and removed without
  restarting the server.
- **Create your own account:** when the administrator allows it, the login
  page shows **Create an account**. Signing in for the first time with an
  email code or an SSO account also creates an account; it has no password
  until you set one. Administrators can limit new accounts to certain email
  domains.
- **Settings → Security**, a new tab after Profile: which sign-in methods are
  available and what your account still needs for each (for example a
  verified email), your email (confirmed with a code), your password (both
  moved here from Profile), your passkeys and your linked accounts. An account
  without a password can set one without knowing a current one, and can be
  deleted by typing its username. You can't remove the last way into your
  account.
- **Admin → Authentication:** an overview of the sign-in methods, whether
  sending mail works, and the addresses to copy into each provider's settings.
- **Admin → Users → Edit:** change a user's email and display name. An email
  set by an admin counts as confirmed.
- Settings → Sessions and Admin → Users show how each session was signed in.
- The login page says so when no sign-in method is set up, or when no admin
  could sign in with the methods that are.
- The activity log records which method each sign-in used, and changes to
  passkeys, linked accounts and SSO providers.

### Changed

- When you change your own email, you confirm the new address with a code
  before it can be used to sign in.
- Admin → Users shows **Last login** (when the user last signed in, kept after
  they log out) instead of Last active.
- With PostgreSQL or MariaDB from `compose.yml`, the database files now live in
  `data/` too (`data/postgres` or `data/mariadb`, next to `bedocu.db`), so every
  database is in one folder.

### Breaking changes

- Each email address can belong to only one account. When upgrading, if
  several accounts share an address, only the oldest keeps it and the others
  are left without an email. Existing addresses start unconfirmed: to sign in
  by email, confirm yours in Settings → Security first (or ask an admin to
  save it again).

**Technical details:**

- Choose the sign-in methods with `BEDOCU_AUTH_METHODS` (`password` (default),
  `email_code`, `magic_link`, `passkey`; `none` turns them all off) and
  restart. A method missing a required setting stops startup with a message
  naming the variable. Secrets can also come from files (`*_FILE`, Docker
  secrets). The enabled methods are logged at startup. Code and link lifetimes:
  `BEDOCU_AUTH_CODE_TTL` (10m), `BEDOCU_AUTH_MAGIC_LINK_TTL` (15m).
- The email methods need a mail server (`BEDOCU_SMTP_HOST`, `_PORT`, `_USER`,
  `_PASSWORD`, `_FROM`, `_TLS` = `starttls` | `tls` | `none`), or
  `BEDOCU_MAIL_DEV=true` to write mails to the log instead. Mails go through a
  queue with retries.
- Passkeys need `BEDOCU_BASE_URL` on https (or `http://localhost`);
  `BEDOCU_WEBAUTHN_RP_NAME` is the name shown in the browser prompt.
- SSO providers added in the admin panel store their secrets encrypted
  (AES-GCM) with `BEDOCU_SECRET_KEY` (at least 32 characters, also `_FILE`).
  Changing the key means entering the secrets again. Redirect address to
  register at the provider: `<BASE_URL>/api/v1/auth/sso/<id>/callback`.
- SSO providers can also be declared in `.env` (`BEDOCU_SSO_PROVIDERS` plus
  `BEDOCU_SSO_<KEY>_TEMPLATE`, `_CLIENT_ID`, `_CLIENT_SECRET` and optional
  `_NAME`, `_ISSUER`, endpoint, scope and field overrides; see
  `.env.example`). They are applied at startup, need no secret key, use the
  redirect address `<BASE_URL>/api/v1/auth/sso/<key>/callback`, and show as
  "from .env" in the admin panel with only an on/off switch. A provider
  removed from the list is turned off, not deleted, so linked accounts stay.
- `BEDOCU_AUTH_SIGNUP=true` opens self sign-up; `BEDOCU_AUTH_ALLOWED_DOMAINS`
  limits it to some email domains.
- If nobody can sign in any more, `bedocu reset-admin` is still the way back.
- Migrations SQLite `00026`–`00030`, PostgreSQL/MariaDB `00006`–`00010`:
  unique emails with `email_verified_at`, `users.last_login_at` (backfilled
  from live sessions), `auth_tokens`, `email_signups`, `user_identities`,
  `auth_providers` (with `env_key`) and `passkeys`.
- API: `GET /api/v1/auth/methods` (no session), `POST /api/v1/auth/signup`
  (10 per hour per IP), `/api/v1/auth/email-code`, `/api/v1/auth/magic-link`,
  `/api/v1/auth/passkey/start` and `finish`, `/api/v1/auth/sso/{id}/…`
  (`{id}` = provider id or `.env` key; `start` takes `login_hint=`),
  `/api/v1/me/email/verify` (+ `/confirm`), `/api/v1/me/passkeys…`,
  `/api/v1/me/identities…`; admin `GET /api/v1/admin/auth`,
  `/api/v1/admin/auth/providers…` (incl. `POST …/discover`; `.env` providers
  answer `409 provider_managed_by_env` to anything but `PATCH {enabled}`),
  `PATCH /api/v1/admin/users/{id}`. Users carry `has_password` and
  `email_verified`; admin user rows carry `last_login_at` instead of
  `last_seen_at`. A taken email answers `409 email_taken`.
- Activity log: `auth/login` and `auth/login_failed` carry `method`; new
  `auth/signup`, `settings/email_verified`, `settings/passkey_add`,
  `passkey_rename`, `passkey_delete`, `settings/identity_link`,
  `identity_unlink`, `admin/user_update`, `admin/auth_provider_create`,
  `auth_provider_update`, `auth_provider_delete`.
- New backend dependencies: `github.com/go-webauthn/webauthn`,
  `golang.org/x/oauth2`.
- Compose: the `db` services mount `./data/postgres` / `./data/mariadb`
  instead of `./db`. Upgrading with a `db` service: `docker compose down`,
  `sudo mv db data/postgres` (or `data/mariadb`), take the new `compose.yml`
  volume line, `docker compose up -d`. Backups exclude those directories and
  dump the database instead (DOCUMENTATION.md).

## [v4.1.0]

### Added

- The login page shows the app version.

### Changed

- **Redesigned login page:** a large panel with the logo, name and description,
  a clearer form with a show/hide password button, a loading state on
  **Sign in**, and on small screens the logo above the form.
- The login page always shows BeDocu's own logo, name and description. Your
  own logo, name and description (Settings → Preferences) are shown only to
  you, inside the app.

### Fixed

- Logging out no longer resets this browser's colour theme and accent colours;
  the login page keeps showing your colours.

### Removed

- **Workspace settings** added in v4.0.0 (they had no screen, only the API):
  the workspace name, description, logo and workspace-wide defaults for
  colours, table of contents and start view. Defaults now come only from the
  server settings, and everyone's own preferences still apply.

### Breaking changes

- Workspace settings made through the API are lost on upgrade, and scripts
  that called the workspace API stop working.

**Technical details:**

- Migration SQLite `00025`, PostgreSQL/MariaDB `00005` drops the
  `workspace_settings` table; an uploaded workspace logo is deleted from
  `data/branding/` at startup.
- Removed API: `PATCH /api/v1/admin/workspace`, `POST`/`DELETE
  /api/v1/admin/workspace/logo`, `GET /api/v1/branding/logo`.
  `GET /api/v1/config` no longer has `workspace`; `GET /api/v1/branding`
  answers `{name, color_theme, accent_color, accent_text_color, version}`
  (`version` is `dev` for unstamped builds).

## [v4.0.0]

### Added

- **Your own branding** (Settings → Preferences → Appearance): your own logo
  (also the browser tab icon), name and description, shown only to you in the
  sidebar, the browser tab and on Home.
- **Colour themes:** Neutral, Slate, Ocean, Forest, Rose, Amber and Violet,
  each in light and dark, plus your own **accent** colours. If the accent text
  would be hard to read on the accent colour, saving is blocked.
- **Start view:** choose what opens first: Home, the last note you opened,
  search, recent changes, a project or a specific note.
- **Notification settings:** turn notifications about mentions and about
  followed notes on or off separately. Digest and email are marked "Soon".
- **Reset to defaults** in Settings → Preferences puts every preference back
  and removes your own logo, name and description.
- Settings → Preferences is grouped into Appearance, Behavior and
  Notifications.
- About page: links to support the project (GitHub Sponsors, Ko-fi, Buy Me a
  Coffee, PayPal).
- Workspace settings for admins (API only; removed again in v4.1.0).

**Technical details:**

- Server-wide defaults: `BEDOCU_DEFAULT_COLOR_THEME`,
  `BEDOCU_DEFAULT_START_VIEW`, `BEDOCU_DEFAULT_NOTIFY_MENTION`,
  `BEDOCU_DEFAULT_NOTIFY_CHANGE`; logo size limit `BEDOCU_MAX_LOGO_KB`
  (default 1024).
- Migrations SQLite `00023`, `00024`, PostgreSQL/MariaDB `00003`, `00004`:
  `workspace_settings` and new `user_preferences` columns (`color_theme`,
  `accent_color`, `accent_text_color`, `start_view`, `notify_mention`,
  `notify_change`, `brand_name`, `brand_description`, `brand_logo`).
- API: `POST`/`GET`/`DELETE /api/v1/me/logo`, `DELETE /api/v1/me/preferences`,
  `GET /api/v1/documents/recent`, unauthenticated `GET /api/v1/branding`;
  `GET /api/v1/config` carries `max_logo_kb`. Logos are re-encoded to PNG
  (at most 256×256) and stored in `data/branding/`.
- Activity log: `settings/brand_update`, `brand_logo_update`,
  `brand_logo_delete`, `preferences_reset`, `workspace_update`,
  `workspace_logo_update`, `workspace_logo_delete`.

## [v3.1.0]

### Changed

- Saving a note does a little less work, so saves are slightly faster.
  Nothing else changes.

**Technical details:**

- A save no longer reads its row back from the database; the response is
  built from the values it wrote and is unchanged.

## [v3.0.0]

### Added

- **PostgreSQL and MariaDB** can now be used instead of the built-in SQLite
  database (still the default). Notes stay Markdown files in `notes/`; search
  works the same on every database. Supported: PostgreSQL 15+ and MariaDB
  10.11+.

### Changed

- Nothing changes for existing installations; upgrading needs no action. See
  the Database section of DOCUMENTATION.md.

### Removed

- The `config.yaml` file is no longer shipped. All settings come from `.env`;
  the defaults are the same.

**Technical details:**

- Pick the database with `BEDOCU_DB_DRIVER` (`sqlite` | `postgres` |
  `mariadb`) and `BEDOCU_DB_HOST`, `_PORT`, `_NAME`, `_USER`, `_PASSWORD`
  (or `_PASSWORD_FILE`), `_SSLMODE`, or a single `BEDOCU_DB_URL`.
  PostgreSQL needs the `unaccent` extension; MariaDB needs
  `--innodb-ft-min-token-size=1 --innodb-ft-enable-stopword=0` for search.
- Search per engine: SQLite FTS5, PostgreSQL `tsvector` + `unaccent`,
  MariaDB `FULLTEXT`.
- `bedocu migrate-db --from sqlite --to postgres|mariadb` copies an existing
  installation into an empty PostgreSQL or MariaDB database in one
  transaction and rebuilds the search index.
- `compose.yml` contains commented-out `db` services (`postgres:19-alpine`,
  `mariadb:lts`) with health checks and a `./db` bind mount.
- On startup the server waits up to 60 s for the database
  (`BEDOCU_DB_CONNECT_TIMEOUT`) and logs each attempt; `/healthz` answers
  `503` with `"database": "unreachable"` when the database is down.
- Every setting now has an environment variable, including
  `BEDOCU_NOTES_DIR`, `BEDOCU_DATA_DIR`, `BEDOCU_VERSION_INTERVAL`,
  `BEDOCU_AUTOSAVE_DEBOUNCE_MS`, `BEDOCU_PUBLIC_RATE_LIMIT_PER_MIN`,
  `BEDOCU_SEARCH_MAX_RESULTS` and `BEDOCU_ALLOWED_TYPES` (comma-separated).
- No SQLite migration; URLs and the HTTP API are unchanged. New backend
  dependencies: `github.com/jackc/pgx/v5`, `github.com/go-sql-driver/mysql`.
  Tests run on every engine (`just test-pg`, `just test-mariadb`).

## [v2.6.0]

### Added

- **Admin → Dashboard**, the first admin page: how many users, roles,
  projects, collections, folders, notes, public links, attachments and
  archived notes there are, each linking to where it is managed.
- **Settings → Shortcuts:** see and change every keyboard shortcut. Click one
  and press the new keys, Backspace turns it off, and each can be reset (or
  all at once). Clashing shortcuts are refused. Your shortcuts follow you to
  every device, and the app's hints show your keys.

### Changed

- In Settings and Admin, the sidebar lists the page's sections instead of your
  projects, with **Back to notes**. Settings is grouped into **Settings**
  (Profile, Preferences, Shortcuts, Sessions, Logs, Account) and **Content**
  (Projects, Collections, Templates, Archive, Attachments), with About on its
  own.
- **Archive**, **Attachments** and **About** moved into Settings and left the
  avatar menu; their old addresses still work.

**Technical details:**

- API: admin-only `GET /api/v1/admin/stats`; new `shortcuts` preference
  (migration `00022`).
- `/archive`, `/attachments` and `/about` redirect to
  `/settings?tab=archive|attachments|about`.
- The production build fails when the lazy `icons` or `ui` chunk ends up in
  the initial JS, next to the 150 KB budget check.

## [v2.5.0]

### Changed

- **Templatize** respects collection permissions: if you can only read a note
  in a collection, you can't save it as a template.

### Fixed

- Settings → Collections no longer stays on a project that was deleted or
  hidden from you.

**Technical details:**

- `POST /api/v1/templates` takes an optional `collection_id` (the source
  note's collection) and needs write access there too (`403`; a collection of
  another project is `400 invalid_location`).

## [v2.4.0]

### Added

- **Permissions flow down:** access a role has to a project also applies to
  its collections, and a single collection can give that role less or more
  access (view, read or write). Folders follow their collection. If you have
  several roles, the highest access wins.
- **Settings panel** for a project or collection (**Settings…** in its menu):
  name, icon, colour and who has access, including where inherited access
  comes from.
- **Settings → Projects, Collections and Templates:** searchable lists of
  everything you can see, with actions to create, rename, change settings,
  move and delete.

### Changed

- Project owners can now share their own projects by giving existing roles
  access. Creating and deleting roles is still for admins only.
- The location picker calls the top of a project **No collection**.

**Technical details:**

- Migration `00021`: `collection_permissions`. A collection override counts
  only while the same role is bound to the project.
- API: `GET`/`PUT`/`DELETE /api/v1/projects/{id}/permissions[/{role_id}]` and
  `/api/v1/collections/{id}/permissions[/{role_id}]` (`400 role_not_bound`);
  `PATCH` of a project or collection takes `icon` and `color`
  (`400 invalid_icon`, `400 invalid_color`). Project rows carry `icon`,
  `color`, `can_read_any`, `can_write_any`; collection rows `icon`, `color`,
  `can_read`, `can_write`; document rows `can_write`.
  `GET /api/v1/projects/{id}/members` takes `?collection_id=`.
- Activity log: `project/permission_set`, `permission_delete`,
  `appearance_update`.

## [v2.3.1]

### Added

- **Table of contents** on small screens and in the editor: an **On this
  page** button opens it. A note now needs only 2 headings for it to appear.
- **Templates:** move a template to another project or make it available
  everywhere; add attachments to project templates; fullscreen in the
  template editor; search in the template picker. Notes created from a
  template keep working image and file links, even in another project.

### Fixed

- Diagrams are redrawn when only the note text size changes.
- **Templatize** keeps the note's image and file links working.

### Changed

- Custom emoji names can't be only digits, so a time like `10:30:45` never
  turns into an emoji.

**Technical details:**

- API: `PATCH /api/v1/templates/{id}` takes `project_id` (move between
  scopes); `POST /api/v1/documents` takes `template_id`.

## [v2.3.0]

### Added

- **Table of contents** beside a note, built from its headings, with the
  current heading highlighted while you scroll. Choose right, left or off in
  Preferences. Every heading can be linked to (`#heading`).
- **Templates:** templates for everyone (made by admins) and per project (made
  by anyone who can edit it), kept as plain Markdown files. A **Templates**
  section in the sidebar, **New from template…**, a template editor,
  placeholders `{{title}}`, `{{date}}`, `{{time}}`, `{{author}}`,
  `{{project}}`, and **Templatize** to save a note as a template. Backups
  include templates.
- **Custom emojis:** admins upload images, and `:name:` shows them in notes
  and on shared pages; the editor suggests names as you type.
- **Diagrams:** `mermaid` code blocks are drawn as diagrams, with a
  **Source** button to see the code.
- **Link preview:** hovering a link to another note shows its title, location
  and first lines.

**Technical details:**

- Defaults and limits: `BEDOCU_DEFAULT_TOC_POSITION`, `BEDOCU_MAX_EMOJI_KB`
  (default 256).
- Migrations `00018`–`00020`: `toc_position` preference, `templates`,
  `custom_emojis`. Templates live in `notes/_templates/` and
  `notes/<project>/_templates/`, emojis in `data/emojis/` (re-encoded PNG,
  at most 128×128).
- API: `/api/v1/templates` (`409 template_name_taken`), `GET /api/v1/emojis`,
  `POST`/`DELETE /api/v1/admin/emojis`. The backup manifest has a `templates`
  map; import reports `templates_created`.
- New frontend dependency `pele` (Mermaid → SVG), loaded only for notes with
  a diagram.

## [v2.2.0]

### Added

- **Note types:** documentation (default), install guide or diagram. Pick the
  type when creating a note or in the editor; an icon shows it in the
  sidebar, search, archive and backlinks. In install guides, shell code blocks
  get step numbers, an OS/shell label (```` ```bash os=linux ````, `nostep` to
  skip the number) and a **Copy** button. Filter by type in the sidebar and in
  search. Backups keep the type.

**Technical details:**

- Migration `00017`: `documents.type`. Every document row and create/save
  carries `type` (`400 invalid_type`); search takes `?type=`; the backup
  manifest has a `types` map.

## [v2.1.1]

### Added

- The repository's `branding/` folder holds the logo files (light, dark, icon
  and PNG sizes).

## [v2.1.0]

### Added

- **Move a whole folder** with everything in it to another place, another
  collection or another project. It moves completely or not at all; links and
  attachments follow, and anyone editing a note in it gets a warning instead
  of overwriting. Archived notes stay where they were.
- Sidebar: a folder's menu has **New** → Note / Subfolder, **Rename** and
  **Move to…**, and folders can be dragged. A collection's **New** menu has
  **Folder** (the folder exists once you save a note in it).
- The location picker has **+ New collection…**.

### Changed

- Restoring an old version after its collection was moved keeps its links
  working.

**Technical details:**

- The Docker image no longer declares `EXPOSE 8080`; the port comes only from
  `BEDOCU_PORT`, and `compose.yml` publishes that port.
- API: `POST /api/v1/collections/{id}/folders/move`
  (`{folder, collection_id, parent}`); errors `400 invalid_location`,
  `409 folder_taken`, `423 document_locked`. Activity log
  `project/folder_move`.
- Collections created by startup reconcile get a "(2)" name suffix when the
  name is taken, like backup import.

## [v2.0.0]

### Breaking changes

- **Categories are now called projects**, everywhere in the app and in the
  activity log. Existing data is converted on upgrade.
- **New level: collections.** On upgrade, each folder directly inside a
  project becomes a collection. Nothing moves on disk, and addresses and links
  stay the same. Folders now always live inside a collection.
- Scripts using the API need updating (see below). Backups use a new format;
  older backups can still be imported.

### Added

- **Collections:** notes are organised as Project → Collection → Folder → Note.
  A note can sit at the top of a project, at the top of a collection or in a
  folder (up to 8 levels deep). Anyone who can edit a project can create,
  rename, move and delete (when empty) its collections. Moving a collection
  to another project brings its attachments along; it waits while someone else
  is editing a note in it.
- The sidebar shows project → collection → folders → notes, with menus and drag
  and drop at every level. The editor, **Move to…** and new notes let you pick
  project, collection and folder. Search, backlinks, the archive and import
  reports show the full path.
- Search can be narrowed to one collection.
- Folders copied in by hand and backup imports (old ones too) become
  collections automatically.

### Changed

- "Category" is called "Project" throughout the app and the docs.

**Technical details:**

- Migration `00015` renames `categories` → `projects`, `category_permissions`
  → `project_permissions` and every `category_id` → `project_id`, and rewrites
  old activity log entries. Migration `00016` adds `collections` and turns
  first-level folders into collections.
- API renames, with no aliases: `/api/v1/categories/...` →
  `/api/v1/projects/...`, `/api/v1/admin/categories/...` →
  `/api/v1/admin/projects/...`, `/api/v1/admin/roles/{id}/categories/{cid}` →
  `/api/v1/admin/roles/{id}/projects/{pid}`; fields `category_*` →
  `project_*`; errors `project_name_taken`, `project_not_empty`.
- Notes take `collection_id` on create, `PUT` and move (absent = keep,
  `null` = project root); `folder` is relative to the collection; responses
  carry `collection_id` and `dir`. Folder rename moved to
  `POST /api/v1/collections/{id}/folders/rename`.
- New API: `GET`/`POST /api/v1/projects/{id}/collections`,
  `PATCH`/`DELETE /api/v1/collections/{id}`,
  `POST /api/v1/collections/{id}/move`, search `?collection=`; errors
  `collection_name_taken`, `collection_not_empty`, `invalid_location`.
  Activity log `project/collection_create`, `_rename`, `_move`, `_delete`.
- Backup manifest (`.bedocu.json`) version 2 with `projects` and
  `collections` maps; import reports `collections_created`.

## [v1.0.0]

Tag `v1.0.0`

### Added

- **@ in the editor** suggests people and notes: picking a person writes
  `@username`, picking a note writes a link to it. In the note, links open the
  other note and mentions show as name chips.
- Links between notes keep working when notes, folders or categories are
  renamed or moved.
- **Linked from:** a note shows which notes link to it.
- **Notifications:** a bell in the top bar lists who mentioned you and where.
  A red badge counts new ones and clears when you open the list; × removes
  one. Notifications are kept 90 days, and a mention removed before you saw it
  disappears too.
- **Follow a note** (bell in the note): you're notified when someone else
  changes it, once per editing session.
- **Silent mode** (Settings → Preferences → Notifications): notifications
  still arrive, but without the red badge.

### Changed

- User menu order: Settings, Admin, Archive, Attachments, About.
- The note footer fits small screens.

**Technical details:**

- Server default for silent mode: `BEDOCU_DEFAULT_SILENT_NOTIFICATIONS` (off).
- Migrations `00011`–`00014`: `document_links`, `document_mentions`,
  `notifications`, `document_subscriptions`, seen/read state and the
  `silent_notifications` preference. The first start indexes links and
  mentions of existing notes without notifying anyone.
- API: `/api/v1/documents/{id}/backlinks`, `/subscription`,
  `/api/v1/projects/{id}/members`, `/api/v1/me/notifications` (`/unread`,
  `/read`, `/seen`).

## [v0.9.0]

Tag `v0.9.0`

### Added

- MIT license.
- Ready-made Docker images for `amd64` and `arm64` on
  `ghcr.io/vukilis/bedocu` and Docker Hub (`vukilis97/bedocu`).

### Changed

- `compose.yml` uses the ready-made image and needs only `.env` next to it.
  Building from source uses `compose.build.yml`.
- The container is named `bedocu`.
- The container runs as the `UID`/`GID` from `.env`, so `./notes` and `./data`
  can belong to you. Create both folders before the first start, or Docker
  creates them owned by root.

**Technical details:**

- Image tags: `X.Y.Z`, `X.Y` and `latest` on release tags, `edge` from
  `main`; each image has an SBOM, a build provenance attestation and OCI
  labels (version, revision, source).
- `compose.yml` takes the image from `BEDOCU_IMAGE` (default
  `ghcr.io/vukilis/bedocu:latest`); `just up` uses `compose.build.yml`.
- The Dockerfile cross-compiles, so multi-arch builds need no emulation;
  `just image` builds locally with BuildKit (`docker-buildx` is in the Nix
  shell).

## [v0.8.1]

Commit [`07f9297`](https://github.com/vukilis/bedocu/commit/07f9297)

### Fixed

- Restoring an old version that was written in another folder or category now
  keeps its image and file links working, and copies the files when needed.

**Technical details:**

- Migration `00009`: each version records where it was written
  (`document_versions.category_id`, `folder`; NULL for older versions, which
  restore as before).

## [v0.8.0]

Commit [`9139b5b`](https://github.com/vukilis/bedocu/commit/9139b5b)

### Added

- **One editor at a time:** while someone edits a note, others see who is
  editing and can **Take over** if needed; the sidebar locks the note. An
  abandoned editor frees the note after 2 minutes.
- **Archive cleanup:** archived notes are deleted for good after 30 days, and
  the Archive page shows how many days are left.
- Scrolling the preview also scrolls the editor.

**Technical details:**

- `BEDOCU_ARCHIVE_RETENTION_DAYS` (default 30, `0` = keep forever); an hourly
  job deletes expired notes (activity log `document/archive_expire`).
- Edit locks live in memory (2 min lease, 30 s heartbeat, one token per editor
  tab): `GET`/`PUT`/`DELETE /api/v1/documents/{id}/lock`; saves, moves,
  archive and restore answer `423 document_locked` while another editor holds
  it. Taking over is logged as `document/lock_takeover`.
- API request bodies and setting names also accept other spellings
  (camelCase, PascalCase, kebab-case), e.g. `maxUploadMb` for
  `max_upload_mb`.

## [v0.7.0]

Commit [`96de54e`](https://github.com/vukilis/bedocu/commit/96de54e)

### Added

- Stronger browser security on every page.
- A faster first page load: the app's startup code is kept small, and the
  editor loads only when needed.
- Old `/docs/...` links keep working after a note is renamed or moved.
- Files copied into a project's `_attachments/` by hand are picked up on
  startup, so restoring a backup by unzipping it brings everything back.
- Editor: more accurate synced scrolling, a warning before leaving with unsaved
  changes, and title changes in version history.
- Sidebar: a **Move to…** dialog for keyboard and touch users.

### Changed

- Search ignores Markdown symbols and link addresses, results read as plain
  text, and matches in titles are highlighted.

**Technical details:**

- Security headers on every response: CSP without inline scripts,
  `X-Frame-Options: DENY`, `nosniff`, COOP/CORP, `Permissions-Policy`.
- `BEDOCU_PPROF=true` mounts admin-only pprof at
  `/api/v1/admin/debug/pprof/`.
- Migrations `00007` (path history for old links) and `00008` (search index
  rebuilt from Markdown-stripped text). Session probe
  `GET /api/v1/auth/session` (no `401` on the login page).
- Frontend bundle budget: the initial JS must stay under 150 KB gzipped, with
  no Monaco in it. New tasks `just bench`, `just loadtest`,
  `just lighthouse`; `nix build` package.

## [v0.6.0]

Commit [`846ad5e`](https://github.com/vukilis/bedocu/commit/846ad5e)

### Added

- **Import a backup** (Settings → Account → Import backup), choosing what
  happens to notes that already exist (skip, overwrite or keep both), with a
  report of anything skipped.
- Backups keep category names and note titles.
- The editor's paperclip attaches several files at once: images appear where
  the cursor is, other files are linked at the end.

### Changed

- Sidebar: click a category or folder name (or press F2) to rename it; click
  elsewhere on the row to open or close it.
- Files are attached only from the editor; the Attachments page no longer
  uploads.

**Technical details:**

- API: `POST /api/v1/me/backup/import?conflict=skip|overwrite|copy`. The zip
  is staged under `notes/.uploads/`; size limit `uploads.max_import_mb`,
  unpacked size at most 4×. Activity log `document/backup_import`.
- Backup zips end with a `.bedocu.json` manifest (names and titles).

## [v0.5.0]

Commit [`841c82b`](https://github.com/vukilis/bedocu/commit/841c82b)

### Added

- **View-only access:** a role can show a category and its note titles
  without their content.
- The path above a note opens a small tree to jump around.
- Drag notes in the sidebar to move them.
- Rename categories and folders right in the sidebar.
- The editor's **Close** button and `Esc` leave without saving, asking first if
  something would be lost.

### Changed

- The address bar always shows a readable path like `/docs/<category>/<note>`,
  updated when a note is renamed or moved.

### Fixed

- Leaving an open note no longer jumps back to it.

**Technical details:**

- A role binding without read or write is view-only; opening a note then
  answers `403 view_only`. The admin roles table has View / Read / Write
  columns.
- API: `POST /api/v1/documents/{id}/move` (no content sent),
  `POST /api/v1/categories/{id}/folders/rename` (`409 folder_taken`);
  `/d/<id>` redirects to the readable path.

## [v0.4.0]

Commit [`abaa0cb`](https://github.com/vukilis/bedocu/commit/abaa0cb)

### Added

- **Read view:** a note opens as a formatted page; **Edit** (or `E`) opens the
  editor and **Done** saves and goes back. **Copy link** copies a readable
  link.
- **Archive** page: restore archived notes or delete them for good.
- **Attachments** page: list, preview, download and delete files.
- **About** page with the version.
- **Search** in the top bar and with `Ctrl/Cmd+K`: works without accents
  (including `đ`), best matches first, with a snippet of each.
- **Public links** (`/s/...`) that let anyone read a note without signing in,
  with an optional expiry date. Archiving a note turns its link off, and
  admins can see and revoke all links.

### Changed

- The default size limit for attachments is 5 MB.

**Technical details:**

- Public links are turned on with `BEDOCU_PUBLIC_SHARING`; the public API is
  rate-limited per IP and sends `noindex` and `no-referrer`.
- Search uses SQLite FTS5 (bm25 ranking with a title weight), kept in sync in
  the same transaction as document writes, with the permission filter inside
  the query.
- Migrations `00004`–`00006` (search index, document shares, list indexes).
  Version and build date are stamped with `-ldflags`.

## [v0.3.0]

Commit [`bf7acea`](https://github.com/vukilis/bedocu/commit/bf7acea)

### Added

- **Activity log** of sign-ins and changes to notes, categories, attachments,
  settings and users.
- **Settings page:** profile (avatar, display name, email, username,
  password), active sessions you can sign out, your activity log with filters
  (admins can see everyone's), preferences, a backup download and deleting
  your account.
- Your avatar shows in the top bar.

**Technical details:**

- The activity log is written in batches in the background and old entries
  are deleted daily (`BEDOCU_LOG_RETENTION_DAYS`).
- `PATCH /api/v1/me/preferences` covers every preference; `syntax_theme` is
  checked against the list of themes.

## [v0.2.1]

Commit [`6515dc5`](https://github.com/vukilis/bedocu/commit/6515dc5)

### Fixed

- A fresh copy of the source code didn't build because a folder was missing
  from the repository.

**Technical details:**

- `backend/internal/notes/` was never committed because the `notes/` and
  `data/` ignore patterns matched at any depth; they are now anchored to the
  repository root.

## [v0.2.0]

Commit [`87cb455`](https://github.com/vukilis/bedocu/commit/87cb455)

### Added

- Moving a note to another folder keeps its image and file links working;
  moving it to another category also copies the files.
- Admin: a warning before sharing a category with every user.

### Changed

- The editor loads faster (code folding and clickable links inside the editor
  were removed).

**Technical details:**

- Dropping Monaco's folding and links contributions saves ~13 KB gzipped.

## [v0.1.1]

Commit [`4afdd0d`](https://github.com/vukilis/bedocu/commit/4afdd0d)

### Changed

- Repository housekeeping only; nothing changed in the app.

**Technical details:**

- `.vscode/` is no longer tracked and is ignored.

## [v0.1.0]

Commit [`3bba86e`](https://github.com/vukilis/bedocu/commit/3bba86e)

First version.

### Added

- Write documentation in Markdown in the browser: a sidebar with categories,
  folders and notes, and an editor with live preview, autosave, version
  history and attachments.
- Notes are stored as plain Markdown files on disk, so they're easy to back up
  and move; files added by hand are picked up on startup.
- Sign-in with username and password, users and roles, and an admin panel to
  give roles access to categories.
- Runs as a single Docker container; `bedocu reset-admin` recovers the admin
  account.

**Technical details:**

- Go backend (stdlib `net/http`) with the React + TypeScript + Vite frontend
  embedded into one static binary; Nix flake and `justfile`.
- SQLite with WAL and separate read/write pools, embedded goose migrations
  `00001`–`00003`; multi-stage Dockerfile on distroless and `compose.yml`.
- argon2id passwords, server-side sessions, CSRF checks, login rate limiting,
  admin bootstrap from `BEDOCU_ADMIN_USERNAME` / `BEDOCU_ADMIN_PASSWORD`.

[v9.0.0]: https://github.com/vukilis/bedocu/compare/v8.5.0...v9.0.0
[v8.5.0]: https://github.com/vukilis/bedocu/compare/v8.4.0...v8.5.0
[v8.4.0]: https://github.com/vukilis/bedocu/compare/v8.3.0...v8.4.0
[v8.3.0]: https://github.com/vukilis/bedocu/compare/v8.2.0...v8.3.0
[v8.2.0]: https://github.com/vukilis/bedocu/compare/v8.1.0...v8.2.0
[v8.1.0]: https://github.com/vukilis/bedocu/compare/v8.0.0...v8.1.0
[v8.0.0]: https://github.com/vukilis/bedocu/compare/v7.1.0...v8.0.0
[v7.1.0]: https://github.com/vukilis/bedocu/compare/v7.0.0...v7.1.0
[v7.0.0]: https://github.com/vukilis/bedocu/compare/v6.0.0...v7.0.0
[v6.0.0]: https://github.com/vukilis/bedocu/compare/v5.2.0...v6.0.0
[v5.2.0]: https://github.com/vukilis/bedocu/compare/v5.1.0...v5.2.0
[v5.1.0]: https://github.com/vukilis/bedocu/compare/v5.0.0...v5.1.0
[v5.0.0]: https://github.com/vukilis/bedocu/compare/v4.1.0...v5.0.0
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
