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
  - [First steps](#first-steps)
  - [Using BeDocu](#using-bedocu)
    - [Projects, collections and folders](#projects-collections-and-folders)
    - [Reading and editing](#reading-and-editing)
    - [Writing Markdown](#writing-markdown)
    - [Embeds](#embeds)
    - [Document types](#document-types)
    - [Templates](#templates)
    - [Links, mentions and notifications](#links-mentions-and-notifications)
    - [Search](#search)
    - [Versions, archive and restore](#versions-archive-and-restore)
    - [Sharing and permissions](#sharing-and-permissions)
    - [Public links](#public-links)
    - [Personal settings](#personal-settings)
    - [Keyboard shortcuts](#keyboard-shortcuts)
    - [API keys](#api-keys)
    - [Authorized apps](#authorized-apps)
  - [Administration](#administration)
  - [For developers](#for-developers)
    - [API docs](#api-docs)
    - [Webhooks](#webhooks)
    - [OAuth applications](#oauth-applications)
    - [Plugins](#plugins)
    - [Test the features](#test-the-features)
  - [Behind a reverse proxy (HTTPS)](#behind-a-reverse-proxy-https)
    - [Proxy from `compose.yml`](#proxy-from-composeyml)
    - [Your own proxy](#your-own-proxy)
  - [Outgoing HTTP proxy](#outgoing-http-proxy)
  - [Sign-in methods](#sign-in-methods)
    - [Passkeys](#passkeys)
    - [QR code sign-in](#qr-code-sign-in)
    - [Two-factor authentication (TOTP)](#two-factor-authentication-totp)
    - [Self sign-up](#self-sign-up)
    - [Mail](#mail)
    - [SSO providers (GUI)](#sso-providers-gui)
    - [SSO providers from `.env`](#sso-providers-from-env)
    - [Locked out](#locked-out)
  - [Optional features](#optional-features)
  - [Database](#database)
    - [PostgreSQL or MariaDB](#postgresql-or-mariadb)
    - [Switch the database](#switch-the-database)
  - [Update](#update)
  - [Back up and restore](#back-up-and-restore)
  - [Recover the admin account](#recover-the-admin-account)
  - [Troubleshooting](#troubleshooting)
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
| `TZ` | Time zone for server logs, e.g. `Europe/Berlin`. |
| `BEDOCU_IMAGE` | Optional. The image to run; default `ghcr.io/vukilis/bedocu:latest`. Pin a release (`ghcr.io/vukilis/bedocu:0.9.0`) or use Docker Hub (`docker.io/vukilis97/bedocu:latest`). |

The admin is created only on the first start, when the database has no users.
Changing these variables later does not change an existing admin (see
[Recover the admin account](#recover-the-admin-account)).

Every other setting has a working default; `.env.example` explains each one.
All configuration comes from `.env` (`BEDOCU_*` variables).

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

Every database lives in `data/`: the default SQLite as `data/bedocu.db`,
PostgreSQL or MariaDB (one of the commented-out `db` services in `compose.yml`,
see [Database](#postgresql-or-mariadb)) in `data/postgres` or `data/mariadb`.
Those two need no `mkdir` or `chown`: the PostgreSQL and MariaDB images create
the directory and set its owner themselves on the first start.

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
(`compose.build.yml`):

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
| `./notes` | `/app/notes` | Markdown files: `<project>/[<collection>/[<folder>/...]]<doc>.md`, `<project>/_attachments/`, `<project>/_templates/`, `_templates/` (workspace templates), `.archive/` |
| `./data` | `/app/data` | `bedocu.db` (SQLite; absent with PostgreSQL/MariaDB), `avatars/`, `emojis/`, `branding/`, `oauth-logos/` |
| `./data/postgres` or `./data/mariadb` (optional) | the `db` service | PostgreSQL or MariaDB data files, see [Database](#database) |

## First steps

After the first start:

1. **Sign in** at `BEDOCU_BASE_URL` with `BEDOCU_ADMIN_USERNAME` /
   `BEDOCU_ADMIN_PASSWORD`. You can remove the password from `.env` afterwards:
   it is used only while the database has no users.
2. **Secure the admin account:** in Settings → Security add a passkey or turn on
   two-factor authentication (needs `BEDOCU_SECRET_KEY`), and set an email
   address if you plan to use email sign-in.
3. **Create the first project** with the **+** (New project) button in the
   sidebar header, then add notes with **New Note** at the bottom of the
   sidebar or **New** in a project's row menu. See
   [Using BeDocu](#using-bedocu).
4. **Add people:** Admin → Users → create an account (or **Invite** by email when
   [mail](#mail) works), or open self sign-up with `BEDOCU_AUTH_SIGNUP=true`.
   New users start with an empty sidebar and their own private projects.
5. **Share work:** open a project's **Settings…** → Permissions and give a user,
   a group or a role access (see [Sharing and permissions](#sharing-and-permissions)).
6. **Plan backups** of `notes/` and `data/` (see
   [Back up and restore](#back-up-and-restore)).

## Using BeDocu

The window has two parts: the sidebar on the left (logo, your projects, the
**New Note** button) and the page on the right. The user menu in the top bar
(avatar and name) opens **Settings**, **Admin** (admins only), the theme switch
and **Log out**.

### Projects, collections and folders

Content is organized in four levels, and every level is a directory under
`notes/`:

| Level | What it is | On disk |
| --- | --- | --- |
| Project | The unit of ownership and sharing. Every user can create their own. | `notes/<project>/` |
| Collection | A section of a project (e.g. "Guides", "API"). Optional. | `notes/<project>/<collection>/` |
| Folder | Nested inside a collection, up to 8 levels deep. | `notes/<project>/<collection>/<folder>/…` |
| Note | One Markdown document. | `….md` |

A note can live at the project root, at a collection root or in a folder. In the
sidebar:

- Each row has a **⋯** menu: **New** (note, collection, folder or subfolder),
  **Rename**, **Move to…**, **Delete** and **Settings…** (icon, colour and
  permissions of a project or collection).
- Click a name (or press **F2** on a row) to rename it inline; click elsewhere
  on the row to expand or collapse it.
- **Drag and drop** moves notes to any level, collections to another project and
  folders into another collection or folder.
- The filter in the sidebar header shows only notes of one
  [type](#document-types).

A folder exists while it holds a note: a new folder is saved together with its
first note. A collection can be deleted only when it is empty (archived notes
included). Renaming or moving anything keeps links working: links to the old
path are rewritten, and old URLs still open the note.

Settings → **Projects**, **Collections** and **Templates** list the same items as
filterable tables, handy when the sidebar gets long.

### Reading and editing

Opening a note shows its **read view**: the rendered Markdown, its location
(project / collection / folder), a table of contents for longer notes, and a
footer with the last change and its author. The toolbar offers **Copy link**,
version history, following the note, viewers, public sharing and **Archive**.

Press **Edit** (or **E**) to open the editor, if you may write the project:

- **Monaco** (the VS Code editor) on the left, live preview on the right,
  fullscreen with the toolbar button (Esc leaves it).
- **Title**, **location picker** (project → collection → folder) and **Type** at
  the top. Changing the location moves the note when it is saved.
- **Autosave** is on by default (about a second after you stop typing); turn it
  off in Settings → Preferences and save with **Ctrl/Cmd+S** instead. Leaving
  with unsaved changes asks first.
- **Done** saves and returns to the read view.
- **Attachments:** paste or drop a file into the editor, or use the paperclip.
  Images are embedded where the cursor is; other files are linked at the end.
  Allowed types and sizes are set by `BEDOCU_MAX_UPLOAD_MB` and
  `BEDOCU_ALLOWED_TYPES`. Settings → Attachments lists them per project.

**Two people at once:** an open editor holds an edit lock. Others see who is
editing; their editor opens read-only with a **Take over** button. If two saves
still cross, the second one gets a conflict message instead of overwriting the
first. Avatars with a green ring in the read view show who else is reading the
note right now. Pointing at an `@username` in a note shows a card with that
user's picture and name; profile pictures are visible to people who can read a
project that user can read too.

**Live updates:** changes by others (new, renamed, moved or archived notes, edit
locks, who is reading, notifications) show up at once, without reloading. The
app keeps one Server-Sent Events connection per tab; if it drops (for example a
proxy that buffers it, see [Behind a reverse proxy](#behind-a-reverse-proxy-https)),
the app falls back to checking every few seconds.

**Present:** the ⋮ menu of a note offers **Present**: the note as full-screen
slides, cut at every `---` line and every level 1 or 2 heading. Arrow keys,
space, Page Up/Down, Home and End move between slides (on a phone or tablet, swipe left or right); Esc leaves.
Slides adapt to the screen: smaller text on phones, wide tables and code
scroll sideways. The button next to × leaves full screen but
keeps presenting (and a live session) in the window; it also goes back to full
screen. **Go live**
starts a session others can watch: **Copy watch link** gives a link that
shows anyone who can read the note the slide you are on, as you move. People
reading the note see "… is presenting · Watch". The session ends when you
leave presenting (or about two minutes after your tab closes).

### Writing Markdown

Notes are standard Markdown (CommonMark with tables, task lists and
strikethrough). Raw HTML is not rendered, for safety.

- **Code blocks** are highlighted for the language after the opening fence
  (` ```go `, ` ```yaml `, …). The syntax theme is a preference.
- **Diagrams:** a ` ```mermaid ` block is drawn as a diagram (flowchart,
  sequence, class, state, ER, Gantt, …). **Source** under the diagram shows the
  text; a syntax error is shown with the source.
- **Custom emojis:** `:name:` shows an emoji an admin uploaded (Admin → Emojis);
  the editor completes names after `:`.
- **Headings** get anchors, so `[see setup](#setup)` jumps within a note.
- **Images from the web** (`![](https://…)`) are allowed.

### Embeds

A note can show a video or a document from another site. Put the address on a line of
its own, with an empty line before and after it:

```markdown
Watch the demo first:

https://www.youtube.com/watch?v=M7lc1UVf-VE
```

For a height or a title, use an `embed` block. Options go after `embed`, or below the
address, one per line:

````markdown
```embed height=600 title="Team roadmap"
https://www.figma.com/design/nrPSsILSYjesyc5UHjYYa4/Roadmap
```
````

| Option | Meaning |
| --- | --- |
| `height` | Height in pixels, 160 to 1600. Without it videos and slides are 16:9 and documents 420 to 600 pixels high. |
| `title` | Shown instead of the address, up to 120 characters. |

The **Embed** button in the editor's toolbar inserts an address and tells you when it
can't be embedded. An address inside a sentence, in a list without empty lines or with
a link text stays a normal link, and so does the address of a site that is turned off.
HTML export and print show links.

**Turning sites on (admins).** Every site starts turned off. List the ones you want in
`.env` and restart, or switch them in Admin → **Integrations** without a restart:

```sh
BEDOCU_EMBEDS=youtube,figma,googledocs
```

A switch changed in Admin wins over `.env` and stays after a restart; **Reset** goes
back to `.env`. Pages that are already open follow after a reload.

| Name in `.env` | Site | Addresses | The page must be |
| --- | --- | --- | --- |
| `youtube` | YouTube | `youtube.com/watch?v=…`, `youtu.be/…`, `/shorts/…`, `/live/…`, `/playlist?list=…`; a start time (`t=90`) works | public or unlisted, with embedding allowed |
| `vimeo` | Vimeo | `vimeo.com/76979871`, also with the code of an unlisted video | allowed to be embedded in the video's privacy settings (on your domain, if limited) |
| `loom` | Loom | `loom.com/share/…` | shared with anyone who has the link |
| `figma` | Figma | `figma.com/design/…`, `/proto/…`, `/board/…`, `/slides/…`, `/deck/…`; not a branch | viewable by anyone with the link |
| `drawio` | diagrams.net | `app.diagrams.net/#G…` (Google Drive), `#U…` (file at an `https://` address), `#R…` (diagram in the address) | readable without signing in |
| `googledocs` | Google Docs | `docs.google.com/document/d/…` | shared as **Anyone with the link**, or published (File → Share → Publish to web) |
| `googlesheets` | Google Sheets | `docs.google.com/spreadsheets/d/…`; `#gid=…` picks the sheet | same as Google Docs |
| `googleslides` | Google Slides | `docs.google.com/presentation/d/…` | same as Google Docs |
| `codepen` | CodePen | `codepen.io/<user>/pen/…` | a public pen |

Addresses must start with `https://`. Readers usually can't sign in to a site inside a
note, because browsers block its cookies there; **Open in new tab** always works. If
your own proxy adds a `Content-Security-Policy`, its `frame-src` must allow the sites
too.

**Privacy.** A note shows only a card with the address. Nothing is sent to the other
site, not even for a preview image, until the reader presses **Load**. From then on the
site sees the reader's IP address and browser, and may set cookies, like on any visit.
YouTube and Vimeo are also told the address of your BeDocu server (never which note),
since their players refuse to run without it. With **Load embeds automatically**
(Settings → Preferences) your embeds load as you scroll to them; the default for
everyone is `BEDOCU_DEFAULT_EMBEDS_AUTOLOAD`. YouTube videos come from
`youtube-nocookie.com`, and Vimeo is asked not to track.

On a [public link](#public-links) embeds always wait for a click, whatever the
preferences say.

### Document types

Each note has a type, chosen when it is created and changeable in the editor:

| Type | For | Extras |
| --- | --- | --- |
| Documentation | Ordinary notes (default) | none |
| Install | Setup guides, runbooks | Shell code blocks become numbered steps with a **Copy** button. Info string options: `os=linux\|macos\|windows` adds a label, `nostep` skips numbering. In `console` blocks, Copy leaves out prompts and output. |
| Diagram | Architecture and flow notes | PlantUML, D2 and Graphviz blocks are shown as labelled source (Mermaid is drawn in every type). |

The type is stored in the database only; the file stays plain Markdown.

### Templates

A template is a note body to start from. **Workspace templates** (managed by
admins) are offered to every user; **project templates** (managed by anyone who
can write the project) to everyone who can read it. Create them in Settings →
Templates, or with **Templatize** on an open note. When a note is created from a
template, these placeholders are filled in: `{{title}}`, `{{date}}`, `{{time}}`,
`{{author}}`, `{{project}}`. Template files live in `notes/_templates/` and
`notes/<project>/_templates/`.

### Links, mentions and notifications

- **Link to another note** with a relative link to its file, e.g.
  `[Deploy plan](../ops/deploy-plan.md)`. Type `@` in the editor to search
  notes and users and insert the link for you. Hovering a link shows a preview
  card. A note lists its **backlinks** (notes that link to it).
- **Mention a user** with `@username`: they get a notification if they can read
  the note.
- **Follow a note** with the bell in its read view: you are notified when
  someone else changes it (at most once per 10 minutes of editing).
- The **bell** in the top bar shows new notifications. Settings → Preferences →
  Notifications turns mentions or changes off, or makes the bell silent.

### Search

Press **Ctrl/Cmd+K** (or click the search field). Search covers titles and
content of every note you can read; every word must match and words match by
prefix (`depl` finds `deployment`). Case and accents are ignored. Filter by type
with the chips, and narrow to one project or collection. Archived notes are not
searched.

### Versions, archive and restore

- **Versions:** each explicit save creates a version; autosave creates one at
  most every 10 minutes (`BEDOCU_VERSION_INTERVAL`). **History** shows them with
  a diff against the current text and restores any of them (title and content).
  Older versions beyond the per-note limit (`BEDOCU_MAX_VERSIONS_PER_DOC`) are pruned.
- **Archive:** **Archive** in the read view moves a note to Settings →
  **Archive**, where it can be restored or deleted for good. Archived notes are
  deleted automatically after 30 days (`BEDOCU_ARCHIVE_RETENTION_DAYS`, `0` =
  keep forever); the page shows the days left. Archiving also revokes the
  note's public link.

### Sharing and permissions

Everything a user creates is **private**. Projects of others are invisible
(they don't appear in the sidebar, search or backups) until access is granted.

Access is granted in a project's (or collection's) **Settings… → Permissions**
side panel, by the project owner, an admin or anyone with *manage* access
there. An entry can name a **user**, a **group** (Admin → Groups) or a **role**
(Admin → Roles; binding the built-in `user` role shares with everyone):

| Level | Allows |
| --- | --- |
| View | See the project and note titles, but not their content |
| Read | Read notes, versions and attachments; search; include in backups |
| Write | Create, edit, move and archive notes; manage collections and templates; create public links |
| Manage | Write, plus edit permissions, icon and colour of that location (users and groups only) |

A collection inherits the project's entries. A collection entry for the same
user, group or role overrides it there (narrower or wider); it counts only
while that subject also has a project entry. A collection is never hidden from
someone who can see its project. When a user has several entries (through
roles, groups and their own), the highest level wins.

Renaming, deleting and transferring a project stay with its owner and admins.
Admins always have full access. Admin → Projects → **Check access…** shows what
a user can do in a project and why.

### Public links

With write access to a note, the share button in its read view creates a
**public read-only link** (`/s/<token>`) that anyone can open without an
account, with an optional expiry date. The page shows only that note and the
attachments it links to. Revoke it from the same dialog; admins see and revoke
every link in Admin → Public links. `BEDOCU_PUBLIC_SHARING=false` turns the
feature off.

### Personal settings

Settings (from the user menu) has:

- **Profile:** avatar, username and display name.
- **Security:** sign-in methods, email, password, passkeys, two-factor
  authentication and linked SSO accounts.
- **Preferences:** theme (light, dark, system), colour theme and accent colours,
  your own logo, name and description, note text size, syntax theme, table of
  contents position, date and time format, first day of week, start page
  (home, last note, search, recent changes, a project or a note), autosave,
  automatic loading of embeds, viewer insights and notifications. **Reset to defaults** undoes all of them.
- **Shortcuts:** change or turn off any keyboard shortcut.
- **Sessions:** every device where you are signed in, with browser, system, IP
  and location; sign them out.
- **Logs:** your own activity.
- **Account:** download a backup zip, import one, delete your account.
- **Projects, Collections, Templates, Archive, Attachments:** managers for your
  content.
- **API keys, Webhooks, Authorized apps, API docs:** for scripts and other apps, see
  [API keys](#api-keys) and [For developers](#for-developers).
- **About** shows the version.

**Viewer insights:** with write access, **Viewers** in the read view lists who
read the note and when. Turning viewer insights off in Preferences stops
recording your views and hides you from these lists.

### Tabs

On screens wider than a phone, open notes are tabs above the note (not shown in
Settings and Admin).

- A click opens a note in the current tab. A **middle click** or
  **Mod+click** on any link to a note opens it in a new tab in the background;
  **Open in new tab** in a sidebar row's ⋯ menu opens it and goes there. In the
  search, use Mod+Enter.
- To open a note in a new browser tab instead, use Mod+Shift+click.
- Right-click a tab to pin it, copy its link, move it or close it, others, those
  to the right or all. Pinned tabs come first and stay open.
  Settings → Preferences → **Pinned tabs** chooses what they show: only an icon,
  a short title or the full title.
- Drag tabs to reorder them.
- Up to 20 tabs stay open; after that the one you used least recently closes.
  Tabs are kept per browser, not shared between devices.
- Settings → Preferences → **Tabs** turns them off: notes then open one at a
  time and Mod+click opens a browser tab. Your tabs are back when you turn it on
  again.

### Keyboard shortcuts

Defaults (**Mod** is Cmd on macOS and Ctrl elsewhere); change them in Settings →
Shortcuts.

| Where | Shortcut | Action |
| --- | --- | --- |
| Anywhere | Mod+K | Search |
| Anywhere | Mod+B | Show or hide the sidebar |
| Anywhere | Alt+. / Alt+, | Next / previous tab |
| Anywhere | Alt+X / Alt+Z | Close the tab / reopen the last closed one |
| Anywhere | Alt+I | Pin or unpin the tab |
| Read view | E | Edit the note |
| Sidebar | F2 | Rename the focused row |
| Editor | Mod+S | Save |
| Editor | Mod+B / Mod+I / Mod+Shift+X / Mod+E | Bold / italic / strikethrough / inline code |
| Editor | Mod+K | Link |
| Editor | Mod+Alt+C | Code block |
| Editor | Mod+Alt+1 / 2 / 3 | Heading 1 / 2 / 3 |
| Editor | Mod+Shift+7 / 8 / 9 | Numbered / bullet / task list |
| Editor | Mod+Shift+. | Quote |
| Editor | Esc | Leave fullscreen, close the editor |

### API keys

An API key lets a script or another app use BeDocu as you. Settings → **API docs** lists
everything it can do. Create one in Settings →
**API keys**: give it a name, an expiry (up to a year, or none) and the access it
needs. The key is shown once, so copy it right away.

```sh
curl -H "Authorization: Bearer bdk_…" https://docs.example.com/api/v1/projects
```

- A key never gets more access than you have, only less: each area (notes, projects,
  tags, …) is **Read** or **Write**, and Write includes Read. Downloading a backup
  needs Read on both your account and notes, importing one Write on both.
- A key can't open Admin, change your password, sessions or sign-in methods, or
  create other keys.
- Up to 20 keys per user and 600 requests per minute per key. Above that the answer
  is `429` with a `Retry-After` header.
- Revoked and expired keys stop working at once. Disabling a user revokes their keys;
  admins see and revoke a user's keys in Admin → Users → the user's details.
- Changes made with a key are marked in the activity log.

| Answer | Meaning |
| --- | --- |
| `401 invalid_token` | The key is wrong, expired or revoked. |
| `403 insufficient_scope` | The key lacks the access named in the message. |
| `403 session_required` | This never works with a key, only signed in. |

Behind a proxy that uses the `Authorization` header itself (Basic auth), API keys
can't get through: exclude `/api/` from the proxy's own login.

### Authorized apps

Other applications can use BeDocu for you, if an admin registered them. When one asks,
BeDocu opens a page with the application's name, the account you are signed in with, what
the application will be able to do, and the address you go to next. **Allow** connects
it, **Deny** sends you back without access. The next time you connect the same
application it continues without asking, unless it wants more than you allowed.

- An application never gets more access than you have. It can't open Admin, or see or
  change your password, sessions and sign-in methods.
- Settings → **Authorized apps** lists your applications. **Revoke** ends the access at
  once; the application has to ask you again.
- Changing your password doesn't disconnect applications. If you think somebody else
  used your account, revoke them too.

## Administration

The **Admin** page (user menu, admins only) has these sections:

| Section | What you do there |
| --- | --- |
| Dashboard | Counts, storage use, active sessions and edit locks, 30-day activity chart and warnings (SSO provider errors, mail not working, open content flags, missing files, only one admin). |
| Users | Create, edit, disable and delete users; assign roles; reset a password and require a change at next sign-in; **Invite** by email; reset two-factor; mark an email verified; bulk actions on selected users. Deleting a user moves their projects to the first admin (the dialog shows what moves). |
| Roles | Create roles (permission presets) and bind them to projects. `admin` and `user` are built in. |
| Groups | Sets of users to share projects with; SSO providers can fill them (see [Groups from the provider](#sso-providers-gui)). |
| Projects | Every project with size and activity; rename, delete, transfer ownership, open its permissions, **Check access…**. |
| Public links | Every public link; filter, change the expiry, revoke (also in bulk). |
| Emojis | Upload, rename and delete custom emojis, or import a zip of images. |
| Authentication | Active sign-in methods (read-only, from `.env`), SSO providers, test buttons for providers and mail. |
| Applications | Applications that sign people in with BeDocu and use it for them (see [OAuth applications](#oauth-applications)), and webhooks for the whole instance (see [Webhooks](#webhooks)). |
| Integrations | Turn on the sites whose videos and documents notes can show (see [Embeds](#embeds)). |
| Blacklist | Block sign-ups and reject or flag note content (see [Self sign-up](#self-sign-up)). |
| Logs | Everyone's activity log with filters, exportable as CSV. |

There always is at least one active admin: the last one can't be deleted,
disabled or lose the `admin` role. Admins can't disable or delete their own
account from this page.

## For developers

Scripts, other applications and plugins use BeDocu through its HTTP API. For your own
scripts an [API key](#api-keys) is all you need.

### API docs

Settings → **API docs** describes the HTTP API of the version you run: a short guide
(keys, access, pages, saving notes, errors, limits, OAuth, webhooks, plugins) and every endpoint with its
fields and a `curl` example. Admin, sign-in and account security endpoints are not
listed, because API keys and applications can't use them.

The page is drawn from an [OpenAPI](https://www.openapis.org/) 3.1 file that other
tools can read too, for example to import the API into Postman or to generate a client:

```sh
curl -o bedocu-openapi.json https://docs.example.com/api/v1/openapi.json
```

The file needs no login. It holds the version and the public address
(`BEDOCU_BASE_URL`) of the instance, but no names, notes or settings. After an update,
download it again: new versions may add endpoints and fields.

### Webhooks

A webhook tells another app that something changed in BeDocu: BeDocu sends a signed
`POST` request to an address you choose. Add one in Settings → **Webhooks** → **New
webhook**:

1. Enter a name and the address, then pick the events. **Project** limits it to one
   project.
2. Copy the signing secret (`whsec_…`). It is shown only once; **New signing secret…** in
   the ⋯ menu replaces it, and the old one stops working at once.
3. Click **Send test**. It works while the webhook is switched off too.

You get events only about projects you can see at the moment they happen. Up to 20
webhooks per user. Admins add webhooks that get the events of **every** project in Admin →
**Applications** (20 more).

Webhooks need `BEDOCU_SECRET_KEY` in `.env`, because BeDocu stores the signing secrets
encrypted. If the key changes, webhooks stop sending until they get a new secret.

#### The request

```http
POST /hook HTTP/1.1
Content-Type: application/json
User-Agent: bedocu-webhooks/9.0.0
X-Bedocu-Event: document.updated
X-Bedocu-Delivery: 4711-my3dx678
X-Bedocu-Timestamp: 1798226990
X-Bedocu-Signature: sha256=5f0c…

{"id":"1798226974427-42","type":"document.updated","time":1798226990565,
 "actor_id":2,"project_id":7,"collection_id":3,"document_id":128,"fields":["content"]}
```

The body has only numbers, codes and the names of changed fields, never a title, a name
or text. Read the rest through the API with an [API key](#api-keys), for example
`GET /api/v1/documents/128`. Fields that don't apply are left out.

| Field | Meaning |
| --- | --- |
| `id` | The event. The same in every webhook that gets it. |
| `type` | The event type, see below. |
| `time` | When it happened (unix time in milliseconds). |
| `actor_id` | The user who did it. Missing when BeDocu did it itself, for example when a link expired. |
| `project_id`, `collection_id`, `document_id` | Where it happened, after the change. |
| `prev_project_id`, `prev_collection_id` | Where it was before a move. A project you can't see is left out. |
| `fields` | What changed. |
| `meta` | More details, see below. |

| Event types | `fields` | `meta` |
| --- | --- | --- |
| `document.created` | | `type` (type of note), `duplicate_of` (note it was copied from) |
| `document.updated` | `title`, `content`, `type` | `version_id` (after restoring a version) |
| `document.moved` | `location`, and the ones above | `version_id` |
| `document.archived`, `document.restored` | | |
| `document.deleted` | | `expired` (deleted by the archive retention) |
| `collection.created`, `collection.moved`, `collection.deleted` | | |
| `collection.updated` | `name`, `icon`, `color` | |
| `folder.renamed`, `folder.moved` | | `documents` (number of notes in it) |
| `project.created` | | `owner_id` |
| `project.updated` | `name`, `icon`, `color`, `owner` | `owner_id` (new owner) |
| `project.deleted` | | |
| `access.changed` | | `subject` (`role`, `user`, `group`), `access` (empty = removed), `member`, `reason` |
| `template.created`, `template.deleted` | | `template_id` |
| `template.updated` | `name`, `type`, `content`, `scope` | `template_id` |
| `tag.renamed`, `tag.removed` (only your own changes) | | `changed` (number of notes) |
| `share.created`, `share.updated`, `share.revoked`, `share.expired` (public links) | `expires_at` | `share_id` |
| `notification.created` (your own, not for instance-wide webhooks) | | `kind` |
| `notification.read`, `notification.deleted`, `notification.seen` (same) | | `id`, `document_id`, `all` |

A test has the type `ping` and a `webhook_id`. Ignore types and fields you don't know: new
ones may be added. Autosave sends a `document.updated` for every save, so while someone
types there can be one every few seconds.

#### Check the signature

Without this check anyone who knows the address can send you made-up events. The signature
is the HMAC-SHA256 of the timestamp, a dot and the **raw** body, keyed with the whole
secret (`whsec_` included). Refuse old timestamps, so nobody can send a caught request
again. Each example is a complete receiver on port 9000 that reads the secret from
`WEBHOOK_SECRET`.

Go:

```go
package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"time"
)

func genuine(secret string, h http.Header, body []byte) bool {
	ts := h.Get("X-Bedocu-Timestamp")
	sent, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || time.Since(time.Unix(sent, 0)).Abs() > 5*time.Minute {
		return false // too old: a replayed request
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + "."))
	mac.Write(body)
	want := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(want), []byte(h.Get("X-Bedocu-Signature")))
}

func main() {
	http.HandleFunc("POST /hook", func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil || !genuine(os.Getenv("WEBHOOK_SECRET"), r.Header, body) {
			http.Error(w, "bad signature", http.StatusUnauthorized)
			return
		}
		log.Println(r.Header.Get("X-Bedocu-Event"), string(body))
		w.WriteHeader(http.StatusNoContent)
	})
	log.Fatal(http.ListenAndServe(":9000", nil))
}
```

Node.js:

```js
import { createHmac, timingSafeEqual } from "node:crypto";
import { createServer } from "node:http";

function genuine(secret, headers, body) {
  const ts = headers["x-bedocu-timestamp"] ?? "";
  const age = Math.abs(Date.now() / 1000 - Number(ts));
  if (ts === "" || !(age <= 300)) return false; // too old: a replayed request
  const mac = createHmac("sha256", secret).update(`${ts}.`).update(body).digest("hex");
  const want = Buffer.from(`sha256=${mac}`);
  const got = Buffer.from(headers["x-bedocu-signature"] ?? "");
  return want.length === got.length && timingSafeEqual(want, got);
}

createServer(async (req, res) => {
  const chunks = [];
  for await (const chunk of req) chunks.push(chunk);
  const body = Buffer.concat(chunks); // the raw bytes, before any JSON parsing
  if (!genuine(process.env.WEBHOOK_SECRET, req.headers, body)) {
    res.writeHead(401).end();
    return;
  }
  console.log(req.headers["x-bedocu-event"], JSON.parse(body));
  res.writeHead(204).end();
}).listen(9000);
```

Python:

```python
import hashlib, hmac, json, os, time
from http.server import BaseHTTPRequestHandler, HTTPServer


def genuine(secret: str, headers, body: bytes) -> bool:
    ts = headers.get("X-Bedocu-Timestamp", "")
    if not ts.isdigit() or abs(time.time() - int(ts)) > 300:
        return False  # too old: a replayed request
    mac = hmac.new(secret.encode(), ts.encode() + b"." + body, hashlib.sha256)
    want = "sha256=" + mac.hexdigest()
    return hmac.compare_digest(want.encode(), headers.get("X-Bedocu-Signature", "").encode())


class Hook(BaseHTTPRequestHandler):
    def do_POST(self):
        body = self.rfile.read(int(self.headers.get("Content-Length", 0)))
        ok = genuine(os.environ["WEBHOOK_SECRET"], self.headers, body)
        if ok:
            print(self.headers["X-Bedocu-Event"], json.loads(body), flush=True)
        self.send_response(204 if ok else 401)
        self.end_headers()


HTTPServer(("", 9000), Hook).serve_forever()
```

#### Delivery

- Any `2xx` answer within 10 seconds means delivered. Answer first and do slow work
  afterwards. Redirects are not followed.
- Otherwise BeDocu tries again after 10 seconds, 40 seconds, 2, 8 and 30 minutes, 2 and
  6 hours: 8 tries in about nine hours. Each try has a new timestamp and signature.
- `410 Gone` switches the webhook off at once, and so do 20 failed deliveries in a row. You
  get a notification. Fix the receiver, then switch the webhook on again; what was waiting
  is not sent, but **Send again** in **Deliveries** still sends single events.
- An event can arrive **more than once**: remember `X-Bedocu-Delivery` and skip what you
  already handled (it stays the same for every try and for **Send again**).
- Events can arrive **out of order**, for example when one is repeated. Compare `time`, or
  read the current state through the API.
- Deliveries that wait survive a restart. If the server crashes, events of the last moment
  before the crash may be lost, and so may events during an extreme burst (the admin
  dashboard then shows a warning). Use webhooks to react quickly and the API to catch up.
- **Deliveries** keeps the last 14 days.

#### Allowed addresses

Only public `https://` addresses work. BeDocu refuses private, loopback and other reserved
addresses, also when a name leads to one, so nobody can use the server to reach your
internal network. To send to a service in your own network, set in `.env`:

```sh
BEDOCU_WEBHOOK_ALLOW_PRIVATE=true
```

This also allows `http://`. It counts for **every** user of the instance, so turn it on
only if you trust them with your network. Link-local addresses, such as the metadata
service of cloud providers (`169.254.169.254`), stay blocked.

### OAuth applications

BeDocu can be the login of another application: an OAuth 2.0 provider with the
authorization code flow and PKCE. This is for applications with a server of their own,
which can keep a client secret. For your own scripts an [API key](#api-keys) is simpler.

#### Register an application

In Admin → **Applications** → **Register app** enter:

- **Name** and an optional logo: users see them when they are asked for access.
- **Redirect URIs**, one per line, up to 10: where the application takes people back.
  `https://` only, or `http://` for `localhost`, `127.0.0.1` and `[::1]`. The application
  has to send exactly the same text, port and trailing slash included; there are no
  wildcards.

You get a **client ID** and a **client secret**. The secret is shown once. If it is lost
or leaked, **New client secret…** in the row menu replaces it: the old one stops working
at once, users stay connected.

BeDocu shows only the name you typed and doesn't check who runs the application, so
register only applications you trust.

#### Connect a user, step by step

Most OAuth libraries do all of this once they know the address of BeDocu, the client ID
and the secret. The addresses are also at
`https://docs.example.com/.well-known/oauth-authorization-server`. By hand:

```sh
BASE=https://docs.example.com
CLIENT_ID=bdc_…
CLIENT_SECRET=bds_…
REDIRECT_URI=https://app.example.com/oauth/callback
```

1. Make a new random verifier and state for every sign-in, and keep both in the user's
   session of your application:

   ```sh
   VERIFIER=$(openssl rand -base64 48 | tr '+/' '-_' | tr -d '=\n')
   CHALLENGE=$(printf %s "$VERIFIER" | openssl dgst -sha256 -binary | openssl base64 | tr '+/' '-_' | tr -d '=\n')
   STATE=$(openssl rand -hex 16)
   ```

2. Send the user's browser to this address (parameters URL-encoded, scopes separated by
   a space):

   ```sh
   echo "$BASE/oauth/authorize?response_type=code&client_id=$CLIENT_ID&redirect_uri=$REDIRECT_URI&scope=documents:read%20me:read&state=$STATE&code_challenge=$CHALLENGE&code_challenge_method=S256"
   ```

   Somebody who is not signed in signs in first and then sees the same request.

3. BeDocu sends the browser back to
   `https://app.example.com/oauth/callback?code=…&iss=…&state=…`. Check that `state` is
   yours and `iss` is the address of BeDocu.

4. From your server, trade the code for tokens. It works once, within 10 minutes:

   ```sh
   CODE=…
   curl "$BASE/api/v1/oauth/token" -u "$CLIENT_ID:$CLIENT_SECRET" \
     --data-urlencode grant_type=authorization_code \
     --data-urlencode "code=$CODE" \
     --data-urlencode "redirect_uri=$REDIRECT_URI" \
     --data-urlencode "code_verifier=$VERIFIER"
   ```

   ```json
   {"access_token": "bdo_…", "token_type": "Bearer", "expires_in": 3600, "refresh_token": "bdr_…", "scope": "documents:read me:read"}
   ```

5. Use the [API](#api-docs) as that user:

   ```sh
   ACCESS_TOKEN=bdo_…
   curl -H "Authorization: Bearer $ACCESS_TOKEN" "$BASE/api/v1/me"
   ```

6. When the API answers `401`, get new tokens and store **both**:

   ```sh
   REFRESH_TOKEN=bdr_…
   curl "$BASE/api/v1/oauth/token" -u "$CLIENT_ID:$CLIENT_SECRET" \
     --data-urlencode grant_type=refresh_token \
     --data-urlencode "refresh_token=$REFRESH_TOKEN"
   ```

7. When the user disconnects in your application, tell BeDocu:

   ```sh
   curl "$BASE/api/v1/oauth/revoke" -u "$CLIENT_ID:$CLIENT_SECRET" \
     --data-urlencode "token=$REFRESH_TOKEN"
   ```

To let people sign in to your application, ask for `me:read` and use the `id` from
`GET /api/v1/me` to recognize them: names and emails can change. There is no OpenID
Connect ID token.

#### Endpoints

| Address | What it does |
| --- | --- |
| `GET /oauth/authorize` | The page that asks the user. Open it as a normal page. |
| `POST /api/v1/oauth/token` | Trades a code or a refresh token for tokens. |
| `POST /api/v1/oauth/revoke` | Ends a token. Answers `200` with an empty body, also for an unknown one. |
| `GET /.well-known/oauth-authorization-server` | These addresses and all scopes as JSON. |

The two `POST` endpoints take a form (`application/x-www-form-urlencoded`), not JSON, and
the client ID and secret either with Basic auth or as `client_id` and `client_secret` in
the form. Call them from your server, not from a web page.

Parameters of `/oauth/authorize`:

| Parameter | Value |
| --- | --- |
| `response_type` | `code` |
| `client_id`, `redirect_uri` | As registered. |
| `scope` | What the application needs, separated by spaces. Required. |
| `code_challenge`, `code_challenge_method` | The PKCE challenge and `S256`. Required. |
| `state` | A random value that comes back unchanged. |
| `prompt` | `consent` (or `login`, `select_account`) shows the page even when the user allowed the application before, for example to switch accounts. |

#### Scopes

The scopes are the areas of the [API keys](#api-keys): `<area>:read` or `<area>:write`,
where write includes read. Ask for as little as you need; users see the list.

`documents`, `projects`, `collections`, `templates`, `tags`, `attachments`, `shares`,
`archive`, `notifications` and `me` have both; `search`, `users`, `emojis` and `meta` only
`:read`. A scope never gives more than the user can do. Admin pages, passwords, sessions
and sign-in methods have no scope.

Asking for more later shows the page again with the new areas marked. Tokens hold what
their own request asked for.

#### How long things last

| | Lasts | Notes |
| --- | --- | --- |
| Code | 10 minutes | Works once. A second use also ends the tokens the first one gave. |
| Access token | 1 hour | |
| Refresh token | 30 days | Every refresh gives a new one with a new 30 days. An application not used for 30 days has to connect again. |

**Refresh tokens change with every use.** The old one keeps working for one more minute, in
case an answer got lost or two of your processes refresh at the same time. If it is used
after that, somebody else may have it: BeDocu ends the application's access for that user,
who has to allow it again. A refresh can ask for fewer scopes with `scope`, never for more.

#### End the access

- The **user** revokes the application in Settings → **Authorized apps**.
- The **application** calls `/api/v1/oauth/revoke`: an access token ends alone, a refresh
  token ends that whole sign-in. The user's permission stays, so connecting again doesn't
  show the page.
- An **admin** revokes one user in Admin → **Applications** → **Users…** (or in the user's
  details), turns the application off with its switch (everything works again when it is
  back on), or deletes it, which ends the access of every user.
- **Disabling a user** ends the access of all their applications for good.

All of these work at once.

#### Errors

An unknown application or a redirect URI that isn't registered stays on a BeDocu page and
is never sent back. Other problems come back to the redirect URI as `error` and
`error_description`:

| `error` | Meaning |
| --- | --- |
| `access_denied` | The user chose **Deny**. |
| `invalid_request` | A parameter is missing, wrong or given twice, most often the PKCE challenge. |
| `invalid_scope` | `scope` is missing or has an unknown scope. |
| `unsupported_response_type` | Only `response_type=code` works. |

The token and revoke endpoints answer `{"error": "…", "error_description": "…"}`:

| Answer | Meaning |
| --- | --- |
| `400 invalid_request` | A parameter is missing or given twice, or the body is not a form. |
| `401 invalid_client` | Unknown application, wrong secret, or an admin turned the application off. |
| `400 invalid_grant` | The code or refresh token is wrong, used, expired or revoked, or `redirect_uri` or `code_verifier` don't match. Connect the user again (step 1). |
| `400 invalid_scope` | A refresh asked for more than the user allowed. |
| `400 unsupported_grant_type` | Use `authorization_code` or `refresh_token`. |
| `429 temporarily_unavailable` | More than 300 requests per minute from one IP address, or 600 for one application. Wait as long as `Retry-After` says. |

API calls answer like for API keys, with the usual error shape:

| Answer | Meaning |
| --- | --- |
| `401 invalid_token` | The access token is expired or revoked: refresh it. |
| `403 insufficient_scope` | The application lacks the scope named in the message. |
| `403 session_required` | This never works for an application, only signed in. |
| `403 password_change_required` | The user has to set a new password in BeDocu first. |
| `429` | More than 600 requests per minute for one user of the application. |

Refused requests are in Admin → **Logs** (action **Refused an app's request**) with the
exact reason.

#### Good to know

- `BEDOCU_BASE_URL` has to be the address people use: it is the `iss` value and the start of
  every endpoint.
- The consent page can't be shown in a frame. In a popup it works, but the popup can't
  reach the window that opened it through `window.opener` before it is back on your own
  address; use a normal redirect if your library relies on that.
- Behind a proxy with its own login (Basic auth), exclude `/api/`, as for API keys.

### Plugins

A plugin is a program of your own that runs next to BeDocu and talks to it over HTTP.
BeDocu never runs foreign code inside itself, so a plugin can be written in any language,
can't slow BeDocu down, and gets only the access you give it. It combines:

| Building block | What the plugin does with it |
| --- | --- |
| [Webhook](#webhooks) | Hears that something changed, without asking all the time. |
| [API key](#api-keys) | Reads and changes notes as one user, for example a user made for the plugin. |
| [OAuth application](#oauth-applications) | The same for many users, each with their own access. |
| [Embed](#embeds) or a link | Shows its result inside a note, if it is on a site BeDocu can embed. |

#### Example: tell a chat about changed notes

A complete plugin for Node.js 20 or newer, without any packages. It waits for webhooks,
checks the signature, reads the note with an API key and posts a message to the incoming
webhook of a chat (Slack, Mattermost and others take `{"text": "…"}`):

```js
// Posts to a chat channel when somebody adds or changes a note.
import { createHmac, timingSafeEqual } from "node:crypto";
import { createServer } from "node:http";

const { BEDOCU_URL, BEDOCU_KEY, WEBHOOK_SECRET, CHAT_URL } = process.env;
const seen = new Set(); // deliveries already handled; a retry has the same id

function signed(headers, body) {
  const timestamp = headers["x-bedocu-timestamp"] ?? "";
  if (Math.abs(Date.now() / 1000 - Number(timestamp)) > 300) return false; // an old request sent again
  const want = Buffer.from(`sha256=${createHmac("sha256", WEBHOOK_SECRET).update(`${timestamp}.${body}`).digest("hex")}`);
  const got = Buffer.from(headers["x-bedocu-signature"] ?? "");
  return got.length === want.length && timingSafeEqual(got, want);
}

async function handle(event) {
  if (event.type !== "document.created" && event.type !== "document.updated") return; // e.g. ping
  // The event has only ids: read the note with the API key.
  const res = await fetch(`${BEDOCU_URL}/api/v1/documents/${event.document_id}`, {
    headers: { Authorization: `Bearer ${BEDOCU_KEY}` },
  });
  if (!res.ok) return console.error("note", event.document_id, res.status); // e.g. deleted meanwhile
  const note = await res.json();
  const verb = event.type === "document.created" ? "added" : "changed";
  const who = note.updated_by?.display_name || note.updated_by?.username || "Somebody";
  await fetch(CHAT_URL, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ text: `${who} ${verb} "${note.title}": ${BEDOCU_URL}/d/${note.id}` }),
  });
}

createServer(async (req, res) => {
  let body = "";
  for await (const chunk of req.setEncoding("utf8")) body += chunk;
  if (req.method !== "POST" || !signed(req.headers, body)) return res.writeHead(401).end();
  res.writeHead(204).end(); // answer first, work after
  const delivery = req.headers["x-bedocu-delivery"];
  if (seen.has(delivery)) return;
  seen.add(delivery);
  handle(JSON.parse(body)).catch(console.error);
}).listen(process.env.PORT ?? 3000);
```

To set it up:

1. Create an API key with **Read** on notes only, in Settings → **API keys**.
2. Add a webhook in Settings → **Webhooks** with the address of the plugin and the events
   **Note created** and **Note edited**. Copy the signing secret.
3. Start the plugin and press **Send test** on the webhook:

   ```sh
   BEDOCU_URL=https://docs.example.com BEDOCU_KEY=bdk_… WEBHOOK_SECRET=whsec_… \
     CHAT_URL=https://chat.example.com/hooks/… PORT=3000 node plugin.mjs
   ```

The plugin needs a public `https://` address, for example behind the same reverse proxy. If
it runs in your own network, see [Allowed addresses](#allowed-addresses).

#### Good habits

- Give the key only the scopes the plugin needs, and an expiry date. A user of its own keeps
  the plugin's changes apart in the activity log.
- A change the plugin makes sends an event too. Skip events whose `actor_id` is the plugin's
  own user, or it will answer itself forever.
- Autosave sends many `document.updated` events while somebody types. Wait until a note has
  been quiet for a minute before you do something expensive.
- Save with `If-Match` and be ready for `409` and `423`: somebody may be editing the note.

### Test the features

These six checks show that API keys, API docs, webhooks, OAuth, embeds and plugins work on
your instance. Together they take about 20 minutes. Do them on a test instance or with a
test note: some steps show titles of notes in the terminal.

- [Before you start](#before-you-start)
- [1. API key](#1-api-key)
- [2. API docs](#2-api-docs)
- [3. Webhook](#3-webhook)
- [4. OAuth application](#4-oauth-application)
- [5. Embed](#5-embed)
- [6. Plugin](#6-plugin)
- [Clean up](#clean-up)
- [When a test fails](#when-a-test-fails)

#### Before you start

You need an admin account, BeDocu running with Docker Compose, and a terminal (bash or zsh)
on the same machine.

1. Webhooks need two settings in `.env`. If `BEDOCU_SECRET_KEY` already has a value, **keep
   it**: a new one makes stored secrets unreadable. Otherwise make one with
   `openssl rand -base64 48`. The second setting lets webhooks reach your test programs:

   ```sh
   BEDOCU_SECRET_KEY=<at least 32 characters>
   BEDOCU_WEBHOOK_ALLOW_PRIVATE=true
   ```

2. Load the settings. `docker compose restart` is not enough, it doesn't read `.env` again:

   ```sh
   docker compose up -d
   ```

   If you build the image yourself, use
   `docker compose -f compose.yml -f compose.build.yml up -d` instead.

3. Check that BeDocu got the setting. The answer must be `BEDOCU_WEBHOOK_ALLOW_PRIVATE=true`:

   ```sh
   docker inspect bedocu --format '{{range .Config.Env}}{{println .}}{{end}}' | grep ALLOW_PRIVATE
   ```

4. Set the address of your instance, and stay in this terminal for all tests. The first
   line makes sure that `curl` is the real one and not an alias for another tool:

   ```sh
   unalias curl 2>/dev/null
   BASE='http://localhost:8080'
   ```

In the commands below, replace every `…` with your own value and keep the quotes.

#### 1. API key

1. In Settings → **API keys** → **New key**, enter the name `Test`, tick **Read** for
   **Notes**, leave the rest off, and copy the key.
2. Ask for a note, which the key may do, and then for the tags, which it may not:

   ```sh
   KEY='bdk_…'
   curl -s -w '\n%{http_code}\n' -H "Authorization: Bearer $KEY" "$BASE/api/v1/documents/recent?limit=1"
   curl -s -w '\n%{http_code}\n' -H "Authorization: Bearer $KEY" "$BASE/api/v1/tags"
   ```

3. Click **Revoke** next to the key and run the first `curl` again.

**Expected:** `200`, then `403` with `insufficient_scope`, and `401` with `invalid_token`
after the revoke.

#### 2. API docs

1. Open Settings → **API docs** and expand any endpoint: it shows the access it needs, its
   fields and a `curl` example.
2. Get the OpenAPI file:

   ```sh
   curl -s -o bedocu-openapi.json -w '%{http_code}\n' "$BASE/api/v1/openapi.json"
   ```

**Expected:** `200`, and a file `bedocu-openapi.json` that Postman and similar tools can
import.

#### 3. Webhook

The receiver runs in a container next to BeDocu, so no port and no firewall rule is needed.

1. Save the **Python** example from [Check the signature](#check-the-signature) as
   `receiver.py`.
2. In Settings → **Webhooks** → **New webhook**, enter the name `Test`, the address below
   and the event **Note edited**. Copy the signing secret.

   ```text
   http://receiver:9000/
   ```

3. Start the receiver with that secret. It prints nothing yet and keeps running:

   ```sh
   WEBHOOK_SECRET='whsec_…'
   docker run --rm -i --init --name receiver --network bedocu_default \
     -e WEBHOOK_SECRET="$WEBHOOK_SECRET" python:3-alpine python - < receiver.py
   ```

4. Click **Send test** on the webhook. Then change a note and save it.
5. Open **Deliveries** on the webhook. Stop the receiver with `Ctrl+C`; the
   `KeyboardInterrupt` it prints then is normal.

**Expected:** the terminal shows a line with `ping` and one with `document.updated`, and
**Deliveries** lists the change as delivered. The receiver checks the signature, so this
proves that the secret works too.

#### 4. OAuth application

You play the application yourself. Do all steps in the **same terminal**: it remembers
values that belong together.

1. In Admin → **Applications** → **Register app**, enter the name `Test` and exactly this
   redirect URI. Copy the client ID and the client secret.

   ```text
   http://localhost:9999/cb
   ```

2. Make the link that asks for access:

   ```sh
   CLIENT_ID='bdc_…'
   CLIENT_SECRET='bds_…'
   ```

   ```sh
   REDIRECT_URI='http://localhost:9999/cb'
   VERIFIER=$(openssl rand -base64 48 | tr '+/' '-_' | tr -d '=\n')
   CHALLENGE=$(printf %s "$VERIFIER" | openssl dgst -sha256 -binary | openssl base64 | tr '+/' '-_' | tr -d '=\n')
   echo "$BASE/oauth/authorize?response_type=code&client_id=$CLIENT_ID&redirect_uri=$REDIRECT_URI&scope=me:read&state=test&code_challenge=$CHALLENGE&code_challenge_method=S256"
   ```

3. Open the printed link in the browser and click **Allow**. The browser then says that it
   can't open `localhost:9999`. **That is right:** no application runs there, you only need
   the address.
4. In the address bar, copy the text between `code=` and the next `&`. Trade it for tokens
   within 10 minutes:

   ```sh
   CODE='…'
   curl -s "$BASE/api/v1/oauth/token" -u "$CLIENT_ID:$CLIENT_SECRET" \
     --data-urlencode grant_type=authorization_code \
     --data-urlencode "code=$CODE" \
     --data-urlencode "redirect_uri=$REDIRECT_URI" \
     --data-urlencode "code_verifier=$VERIFIER"
   ```

5. Copy the `access_token` from the answer and use it:

   ```sh
   TOKEN='bdo_…'
   curl -s -w '\n%{http_code}\n' -H "Authorization: Bearer $TOKEN" "$BASE/api/v1/me"
   ```

6. In Settings → **Authorized apps**, click **Revoke** next to `Test` and run the last
   `curl` again.

**Expected:** step 4 answers with `access_token` and `refresh_token`, step 5 with your
account and `200`, step 6 with `401` and `invalid_token`.

#### 5. Embed

1. In Admin → **Integrations**, turn on **YouTube**, then reload the page.
2. Put this address in a note, on a line of its own with an empty line before and after it,
   and save:

   ```text
   https://www.youtube.com/watch?v=M7lc1UVf-VE
   ```

3. Open the note and click **Load** on the card.
4. Turn YouTube off again (or click **Reset**) and reload the note.

**Expected:** first a card without a video, the video only after **Load**, and a normal
link once YouTube is off. If you chose to load embeds automatically in Preferences, the
video shows without the click.

#### 6. Plugin

This runs the [example plugin](#example-tell-a-chat-about-changed-notes) with a stand-in for
the chat that prints what it gets. You need three terminals.

1. **Terminal 1**, the chat:

   ```sh
   docker run --rm --init --name chat --network bedocu_default node:24-alpine node -e \
     'require("http").createServer(async (q, r) => { let b = ""; for await (const c of q) b += c; console.log(b); r.end(); }).listen(9001)'
   ```

2. Save the example as `plugin.mjs`.
3. In Settings → **API keys**, create a key with only **Read** for **Notes**.
4. In Settings → **Webhooks**, add a webhook with the events **Note created** and **Note
   edited** and this address. Copy the signing secret.

   ```text
   http://plugin:3000/
   ```

5. **Terminal 2**, the plugin, in the folder with `plugin.mjs`. If `BEDOCU_PORT` in your
   `.env` isn't `8080`, change it in `BEDOCU_URL`:

   ```sh
   BEDOCU_KEY='bdk_…'
   WEBHOOK_SECRET='whsec_…'
   ```

   ```sh
   docker run --rm -i --init --name plugin --network bedocu_default \
     -e BEDOCU_URL=http://bedocu:8080 -e BEDOCU_KEY="$BEDOCU_KEY" \
     -e WEBHOOK_SECRET="$WEBHOOK_SECRET" -e CHAT_URL=http://chat:9001/ \
     node:24-alpine node --input-type=module - < plugin.mjs
   ```

6. Click **Send test** on the webhook, then create a note called `Plugin test`.

**Expected:** the test is delivered, and terminal 1 shows a message like
`{"text":"admin added \"Plugin test\": http://bedocu:8080/d/12"}`. The link uses the address
inside Docker, so it doesn't open in your browser; a real plugin gets the public address.
Autosave can add more messages that say `changed`.

#### Clean up

1. Stop the test programs with `Ctrl+C`.
2. Delete the two webhooks, revoke the API keys, and delete the application `Test` in
   Admin → **Applications**.
3. Set `BEDOCU_WEBHOOK_ALLOW_PRIVATE=false` in `.env`, unless you need it, and load it as in
   [Before you start](#before-you-start). While it is on, every user can send webhooks into
   your network. Keep `BEDOCU_SECRET_KEY`.
4. Delete `receiver.py`, `plugin.mjs` and `bedocu-openapi.json`.

#### When a test fails

| What you see | What to do |
| --- | --- |
| No **Developer** group in Settings | The instance is older than 9.0.0: [update](#update) it. |
| Webhook: `address not allowed`, or "URL must start with https://" | BeDocu doesn't have `BEDOCU_WEBHOOK_ALLOW_PRIVATE=true` yet. Repeat steps 2 and 3 of [Before you start](#before-you-start). |
| Webhook: `host not found` | The receiver isn't running, or has another name than in the address. Start it first. |
| Webhook: `connection refused` | The program is still starting, or the port in the address is wrong. |
| Webhook: `no answer within 10 seconds` | The address leads to your computer and its firewall drops the request. Use the containers above, or allow the port. |
| Webhook: `receiver answered with an error` (401) | The secret in the terminal belongs to another webhook, or was replaced. |
| `network bedocu_default not found` | Find the name of the network with `docker network ls` and use it in the commands. |
| OAuth: "This request can't be used" with `redirect_uri` | The address in the link isn't exactly the registered one. Compare every character, `/cb` and slashes included. |
| OAuth: `invalid_client` | The application was deleted or turned off, the secret is wrong, or this is a new terminal and the values are empty. |
| OAuth: `invalid_grant` | The code was used, is older than 10 minutes, or belongs to another `VERIFIER`. Open the link again for a new code. |
| OAuth: "send the parameters as application/x-www-form-urlencoded" | `curl` is an alias, for example for `curlie`. Run `unalias curl` and repeat. |
| `401` right away with a new key or token | It wasn't copied whole, or the quotes are missing. |
| Embed stays a link | The site is off in Admin → **Integrations**, the page wasn't reloaded, or the address has text on the same line. |

## Behind a reverse proxy (HTTPS)

Serve BeDocu over HTTPS with a reverse proxy in front of it. `compose.yml`
carries two ready-made ones, [Caddy](#caddy-in-compose) and
[nginx](#nginx-in-compose); a proxy you already run works too, see
[Your own proxy](#your-own-proxy).

### Proxy from `compose.yml`

| Service | Choose it when |
| --- | --- |
| `caddy` | The server is reachable from the internet and you want certificates handled for you. |
| `nginx` | You have your own certificate (company CA, wildcard, internal network). |

Both need free ports 80 and 443 on the host. Use one, not both. Their configs
are the example files `proxy/Caddyfile` and `proxy/nginx.conf`; they work as
they are, and you can edit them. The steps both services share:

1. If you downloaded only `compose.yml`, get the config next to it (a checkout
   already has it). Do this before the first start: Docker creates a directory
   in place of a missing file.

   ```sh
   mkdir -p proxy
   # Caddy
   curl -fsSL -o proxy/Caddyfile https://raw.githubusercontent.com/vukilis/bedocu/main/proxy/Caddyfile
   # or nginx
   curl -fsSL -o proxy/nginx.conf https://raw.githubusercontent.com/vukilis/bedocu/main/proxy/nginx.conf
   ```

2. In `compose.yml`, uncomment the service, and comment out the `ports:` block
   of the `bedocu` service. The proxy reaches it over the Docker network, and
   nobody can go around the proxy.
3. In `.env`, set:

   ```sh
   BEDOCU_BASE_URL=https://docs.example.com
   BEDOCU_COOKIE_SECURE=true
   BEDOCU_TRUSTED_PROXIES=172.16.0.0/12,192.168.0.0/16
   ```

   The last line covers the networks Docker uses by default, so sessions, logs
   and login rate limiting see the visitor's address instead of the proxy's. If
   you changed Docker's address pools, use your own range.
4. Do the service's own step below, then run `docker compose up -d`.

After editing a config file, run `docker compose restart caddy` (or `nginx`).

The proxy configs also redirect HTTP to HTTPS and send HSTS, which tells
browsers to use only HTTPS for this domain for a year. Remove the
`Strict-Transport-Security` line if you may go back to plain HTTP.

#### Caddy in Compose

Uncomment the `volumes:` section at the end of `compose.yml` too: it keeps the
certificates when the container is recreated. Point the domain's DNS record to
the server and open ports 80 and 443 to the internet; Caddy then gets a
certificate from Let's Encrypt on the first start and renews it. If the browser
shows a certificate error, `docker compose logs caddy` says why.

Caddy takes the domain from `BEDOCU_BASE_URL`, so write it without a path or a
trailing slash.

On an internal network without a public domain, uncomment `tls internal` in
`proxy/Caddyfile`: Caddy then signs the certificate itself. Browsers warn until
you add its root certificate to the trusted certificates of each device; copy
it out with
`docker compose cp caddy:/data/caddy/pki/authorities/local/root.crt caddy-root.crt`.

#### nginx in Compose

Put the certificate next to `compose.yml`:

| File | Contents |
| --- | --- |
| `certs/fullchain.pem` | The certificate followed by any intermediate certificates. |
| `certs/privkey.pem` | Its private key, without a passphrase. |

Copy the files themselves: links, such as those in `/etc/letsencrypt/live/`,
don't work inside the container. After renewing the certificate, copy it again
and run `docker compose exec nginx nginx -s reload`.

No certificate yet? For a test or an internal network, generate a self-signed
one (needs OpenSSL 1.1.1 or newer). Replace `docs.example.com` with the domain
from `BEDOCU_BASE_URL`:

```sh
mkdir -p certs
openssl req -x509 -newkey rsa:2048 -nodes -days 365 \
  -keyout certs/privkey.pem -out certs/fullchain.pem \
  -subj "/CN=docs.example.com" \
  -addext "subjectAltName=DNS:docs.example.com"
```

To open BeDocu by IP address, use `subjectAltName=IP:192.168.1.10` instead, or
list both: `DNS:docs.example.com,IP:192.168.1.10`.

Browsers warn about a self-signed certificate until you add
`certs/fullchain.pem` to the trusted certificates of each device; passkeys may
not work before that. Never share `privkey.pem`. The certificate is valid for
365 days: run the command again before it expires, reload nginx and trust the
new file. For a site open to the internet, use Caddy or a certificate from a
public authority.

The upload limit follows `BEDOCU_MAX_IMPORT_MB` from `.env` (default 512 MB),
and live updates are passed on without buffering.

### Your own proxy

Terminate TLS at the proxy (Caddy, nginx, Traefik) and forward to port 8080.

1. Set `BEDOCU_BASE_URL=https://docs.example.com` and `BEDOCU_COOKIE_SECURE=true`.
2. Pass the original `Host` header through. Mutating requests are accepted only when
   their `Origin` matches the request host or `BEDOCU_BASE_URL`.
3. Set `BEDOCU_TRUSTED_PROXIES` to the proxy's address or network (e.g.
   `172.16.0.0/12` for the Docker network), so login rate limiting and the session
   list see the real client IP. Without it, bedocu uses the TCP peer address.
4. Add HSTS on the proxy; bedocu sends the other security headers itself.
5. Allow large request bodies on the proxy if you use backup import
   (`BEDOCU_MAX_IMPORT_MB`, default 512 MB) or large attachments.
6. Don't buffer the live update stream (`/api/v1/events`, Server-Sent Events).
   It stays open as long as a tab is, with a heartbeat every 25 seconds, so
   the proxy's read timeout must be longer than that. bedocu sends
   `X-Accel-Buffering: no`, which nginx honours; the `location` below makes it
   explicit. Caddy and Traefik stream it without extra settings. When the
   stream can't connect, the app falls back to polling, so nothing breaks,
   but changes by others show up later.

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

    # Live updates (Server-Sent Events): no buffering, long reads.
    location /api/v1/events {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_http_version 1.1;
        proxy_set_header Connection "";
        proxy_buffering off;
        proxy_cache off;
        proxy_read_timeout 1h;
    }
}
```

When the proxy runs on the host itself, you can bind bedocu to localhost only by
changing the port mapping in `compose.yml` to `"127.0.0.1:${BEDOCU_PORT:-8080}:${BEDOCU_PORT:-8080}"`.

The image does not declare a fixed port (no `EXPOSE`): the server listens on
`BEDOCU_PORT` (default 8080), and `compose.yml` publishes the same port from
`.env`. With `docker run`, publish the port you set (`-p 9000:9000` for
`BEDOCU_PORT=9000`).

## Outgoing HTTP proxy

If the server reaches the internet only through a proxy, set the usual
variables in `.env` and run `docker compose up -d`:

```sh
HTTP_PROXY=http://proxy.example.com:3128
HTTPS_PROXY=http://proxy.example.com:3128
NO_PROXY=localhost,127.0.0.1,id.example.internal
```

BeDocu uses the proxy when it talks to SSO providers (Google, GitHub, GitLab,
OpenID Connect). List internal providers, such as your own Keycloak, in
`NO_PROXY` to reach them directly. Lowercase names (`https_proxy`) work too.

[Webhooks](#webhooks) don't use the proxy and connect directly, because behind a proxy
BeDocu can't check which address a request really goes to. With
`BEDOCU_WEBHOOK_ALLOW_PRIVATE=true` they use it too.

Mail (SMTP) and the database always connect directly, so use a mail server that
the host can reach. Pulling images is done by Docker, which has its own proxy
settings.

## Sign-in methods

Which ways of signing in the login page offers is set **only** in `.env` (or
the `environment:` of the compose service); there is no settings page for it.
Change `BEDOCU_AUTH_METHODS` and restart:

```sh
# password,email_code,magic_link,passkey,qr (or none)
BEDOCU_AUTH_METHODS=password,passkey
docker compose up -d
```

| Method | Needs |
| --- | --- |
| `password` | nothing (the default) |
| `email_code` | [mail](#mail); a 6-digit code to the user's verified email |
| `magic_link` | [mail](#mail); a one-time sign-in link to the user's verified email |
| `passkey` | `BEDOCU_BASE_URL` on https (or `http://localhost`); users add passkeys in Settings → Security |
| `qr` | another device where the user is already signed in (see [QR code sign-in](#qr-code-sign-in)) |

Google, GitHub, GitLab and any OpenID Connect provider (Keycloak, Authentik,
Authelia, Entra ID, …) are not methods but [SSO providers](#sso-providers-gui),
added in Admin → Authentication or [in `.env`](#sso-providers-from-env); their
buttons follow the methods on the login page.

A method that is listed but misses a required setting stops startup with a
message naming the variable. Admin → Authentication shows what is active.
Secrets can come from files (`*_FILE` variables), e.g. Docker secrets: see the
commented `secrets:` blocks in `compose.yml`.

### Passkeys

With `passkey` in `BEDOCU_AUTH_METHODS`, users add passkeys (Touch ID, Windows
Hello, a phone, a security key) in Settings → Security → **Passkeys** and then
sign in with **Sign in with a passkey** (or by picking one from the browser's
autofill), without typing a username. Browsers allow passkeys only on a secure
origin: `BEDOCU_BASE_URL` must be the `https://` address users open (or
`http://localhost` for testing). Its host name is the passkey's domain, so a
passkey keeps working only while that host stays the same; an IP address is
not accepted. `BEDOCU_WEBAUTHN_RP_NAME` (default `bedocu`) is the name the
browser shows. A passkey counts as a way in: the last one of an account with
no other method can't be deleted.

### QR code sign-in

With `qr` in `BEDOCU_AUTH_METHODS` the login page offers **Sign in with QR
code**. It shows a QR code (and its link) that is valid for 2 minutes and works
once. Scan it with a phone or computer where you are already signed in: that
device shows which browser, system, IP address and place ask to sign in, and
signs the waiting browser in when you approve. Requests live only in memory, so
a restart drops pending ones. Since it needs a device that is already signed
in, QR sign-in never counts as a way in: an account (or the last admin) still
needs another method. Approve only a sign-in you started yourself, in front of
you: a QR code or link someone sent you would sign *them* in as you.

### Two-factor authentication (TOTP)

Every user can protect their account with a code from an authenticator app
(Aegis, 2FAS, Google Authenticator, 1Password, …) in Settings → Security →
**Two-factor authentication**: scan the QR code (or type the key), confirm with
a code and save the ten recovery codes, each of which works once. From then on
sign-in with a password, an email code or an email link asks for a code too.
Passkeys, SSO providers and QR sign-in don't: they already prove more than a
password (and an SSO provider runs its own two-factor check).

It needs `BEDOCU_SECRET_KEY` (at least 32 characters; the same key encrypts SSO
client secrets), since the authenticator keys are stored encrypted. Without it
the card says two-factor is unavailable. If the key changes, the stored keys
can no longer be read: users sign in with a recovery code and set two-factor up
again. A user who lost both their device and their recovery codes asks an admin
to **Reset two-factor** in Admin → Users; `bedocu reset-admin` also turns it off
for that admin.

### Self sign-up

By default only admins create accounts. With `BEDOCU_AUTH_SIGNUP=true` and
`password` in `BEDOCU_AUTH_METHODS` the login page links to **Create an
account**: a visitor picks a username, display name and password, gets the
`user` role (their own projects only, nothing shared) and is signed in. They
can add and verify an email in Settings → Security later, which unlocks the
email methods. Sign-ups are limited to 10 requests per hour per IP and logged
as `auth/signup`. The same setting lets an email code to a new address
(`email_code`) and a first sign-in through an SSO provider create an account
(see [Continue with email](#continue-with-email)). Turn it on only where anyone who can reach the instance may
have an account.

**Blacklist:** in Admin → Blacklist admins block self sign-up by email
address or domain (`example.com` or `@example.com` also covers its
subdomains), username or IP address/CIDR range; regular expressions (Go RE2
syntax, case ignored) work for emails and usernames. Every self sign-up path
is checked (the form, a code to a new address, a first SSO sign-in);
admin-created accounts and existing users are not affected. The same page
holds content rules, checked on every note save, new note and backup import
(admins included): **Reject** refuses the save and names the matched text,
**Flag** saves the note, notifies the admins and lists it under Flagged notes
until resolved.

### Mail

Email codes, magic links and email verification send mail over SMTP:

```sh
BEDOCU_SMTP_HOST=smtp.example.com
BEDOCU_SMTP_PORT=587
BEDOCU_SMTP_USER=docs@example.com
BEDOCU_SMTP_PASSWORD=...
BEDOCU_SMTP_FROM=bedocu <docs@example.com>
BEDOCU_SMTP_TLS=starttls   # tls for port 465, none only on a trusted network
```

For development, `BEDOCU_MAIL_DEV=true` writes mails to the log instead of
sending them.

### SSO providers (GUI)

Besides the env-configured methods, admins can add any number of OAuth 2.0
sign-in providers in **Admin → Authentication → SSO providers**. A template
(GitHub, GitLab, Google, OpenID Connect, Custom) fills in the endpoints, scopes
and the userinfo field mapping; you enter a name, the client ID and the client
secret. With **OpenID Connect**, enter the provider's issuer URL (e.g.
`https://id.example.com/realms/main`) and press **Discover**: bedocu reads
`<issuer>/.well-known/openid-configuration` and fills in the authorization,
token and userinfo URLs (the issuer itself is not stored; sign-in uses the
userinfo endpoint with the scopes `openid email profile`).
No `BEDOCU_AUTH_METHODS` entry is needed: an enabled provider appears on the
login page after the env methods and in Settings → Security → Linked accounts.

Client secrets are stored encrypted, so these providers need a key:

```sh
BEDOCU_SECRET_KEY=$(openssl rand -base64 48)   # or BEDOCU_SECRET_KEY_FILE; at least 32 characters
```

Without it the providers are not offered and secrets can't be saved. If the
key changes, stored secrets no longer decrypt: those providers show an error
until you re-enter their secret. Register bedocu at the provider with the
redirect URL shown in the panel,
`<BEDOCU_BASE_URL>/api/v1/auth/sso/<id>/callback`.

**Accounts:** a first sign-in through a provider creates the user (role
`user`, no password) only with `BEDOCU_AUTH_SIGNUP=true`, limited to
`BEDOCU_AUTH_ALLOWED_DOMAINS` when set; otherwise only existing users can use
it. An external account whose
verified email equals an account's verified email signs into (and is linked
to) that account; an account is never linked by an unverified address. An
email counts as verified only when the provider says so (the mapped
`email_verified` field) or when the provider is marked as trusting its emails
(the GitHub template reads the primary verified address from GitHub's API).
Users link and unlink accounts in Settings → Security.

**Groups from the provider:** set the provider's **Groups field** (the
userinfo key that holds the user's groups, e.g. `groups` for Keycloak or
Authentik; an array or a comma-separated string) and, optionally, an **Admin
group** (env: `BEDOCU_SSO_<K>_FIELD_GROUPS`, `BEDOCU_SSO_<K>_ADMIN_GROUP`). On
every sign-in through that provider the user joins the bedocu groups (Admin →
Groups) whose names match a provider group, case ignored, and leaves those the
provider no longer sends. Groups are never created automatically, and members
an admin added by hand are never removed. Members of the admin group get the
`admin` role; it is taken away again only if this provider gave it and
another admin remains. When the provider sends no groups field at all, nothing
changes.

**Google:** in Google Cloud Console → APIs & Services → Credentials create an
*OAuth client ID* of type *Web application*, add the redirect URL
(`<BEDOCU_BASE_URL>/api/v1/auth/sso/<id or key>/callback`) and add a provider
with the Google template, in the panel or in `.env`:

```sh
BEDOCU_SSO_PROVIDERS=google
BEDOCU_SSO_GOOGLE_TEMPLATE=google
BEDOCU_SSO_GOOGLE_CLIENT_ID=1234-abc.apps.googleusercontent.com
BEDOCU_SSO_GOOGLE_CLIENT_SECRET=...   # or BEDOCU_SSO_GOOGLE_CLIENT_SECRET_FILE
```

#### Continue with email

With `email_code` on, the login page has an email field: **Continue with
email** mails a 6-digit code to any address (Google addresses included; Google
and the other SSO providers have their own buttons). With
`BEDOCU_AUTH_SIGNUP=true` a code or an SSO sign-in for a new address creates
the account; it has no password until the user sets one in Settings →
Security.

### SSO providers from `.env`

The same providers can be declared in `.env` instead, e.g. when the whole
setup lives in version control. Both ways can be used together. List the
providers by a short key (lowercase letters, digits, `_`), then set each one's
variables with the key in upper case:

```sh
BEDOCU_SSO_PROVIDERS=gitlab,keycloak

BEDOCU_SSO_GITLAB_TEMPLATE=gitlab
BEDOCU_SSO_GITLAB_CLIENT_ID=...
BEDOCU_SSO_GITLAB_CLIENT_SECRET=...          # or _CLIENT_SECRET_FILE

BEDOCU_SSO_KEYCLOAK_TEMPLATE=oidc
BEDOCU_SSO_KEYCLOAK_NAME=Company login
BEDOCU_SSO_KEYCLOAK_ISSUER=https://id.example.com/realms/main
BEDOCU_SSO_KEYCLOAK_CLIENT_ID=bedocu
BEDOCU_SSO_KEYCLOAK_CLIENT_SECRET_FILE=/run/secrets/keycloak_secret
```

| Variable (`BEDOCU_SSO_<KEY>_…`) | |
| --- | --- |
| `TEMPLATE` | `github`, `gitlab`, `google`, `oidc` or `custom` (required) |
| `CLIENT_ID`, `CLIENT_SECRET` / `CLIENT_SECRET_FILE` | required |
| `NAME` | button label; default the template's name (`oidc`/`custom`: the key) |
| `ISSUER` | `oidc`: endpoints are discovered from it at startup |
| `AUTH_URL`, `TOKEN_URL`, `USERINFO_URL` | override the template; required for `custom` (and `oidc` without an issuer) |
| `SCOPES`, `FIELD_SUBJECT`, `FIELD_USERNAME`, `FIELD_EMAIL`, `FIELD_DISPLAY_NAME`, `FIELD_EMAIL_VERIFIED`, `TRUST_EMAIL` | override the template's scopes and userinfo mapping |

The redirect URL to register is `<BEDOCU_BASE_URL>/api/v1/auth/sso/<key>/callback`
(e.g. `…/auth/sso/gitlab/callback`), known before the first start. These
providers need no `BEDOCU_SECRET_KEY`: the secret is only kept in memory.
They are applied at every start and show in Admin → Authentication with a
"from .env" badge, read-only except the enable switch (which stays as set
across restarts). A name a GUI provider already uses stops
startup. Removing a key from `BEDOCU_SSO_PROVIDERS` turns that provider off but
keeps it (and the accounts linked to it), so adding it back restores them;
delete it in the panel to remove it for good. An invalid setting stops
startup with a message naming the variable; a failed OpenID discovery only
makes that provider unavailable and is retried every minute.

### Locked out

bedocu always starts. When the methods in `BEDOCU_AUTH_METHODS` leave nobody a
way in (for example `none`, or password turned off before any admin added a
passkey or linked an account), the login page says that no sign-in method is
configured. Add `password` back to `BEDOCU_AUTH_METHODS` and restart, or reset
the admin with [`reset-admin`](#recover-the-admin-account).

## Optional features

- **Session locations:** download a MaxMind GeoLite2-City database, mount it into
  the container (e.g. `./GeoLite2-City.mmdb:/app/geoip.mmdb:ro` under `volumes`)
  and set `BEDOCU_GEOIP_DB=/app/geoip.mmdb`. No external geo API is ever called.
- **Public share links:** on by default; set `BEDOCU_PUBLIC_SHARING=false` to turn
  off `/s/<token>` links entirely.
- **Embeds:** off by default; `BEDOCU_EMBEDS` or Admin → Integrations turns them on per
  site (see [Embeds](#embeds)).
- **Webhooks:** need `BEDOCU_SECRET_KEY`; `BEDOCU_WEBHOOK_ALLOW_PRIVATE=true` lets them
  reach your own network (see [Allowed addresses](#allowed-addresses)).
- **Profiling:** `BEDOCU_PPROF=true` exposes pprof to admins at
  `/api/v1/admin/debug/pprof/`. Leave it off in normal use.

## Database

bedocu keeps users, sessions, roles, permissions, logs, preferences, document
metadata, versions and the search index in one database. By default that is
SQLite (`data/bedocu.db`), which needs no setup and suits most instances.
PostgreSQL (15 or newer) and MariaDB (10.11 or newer) are options when you
already run one or want to back it up with its own tools. Documents stay plain
Markdown files in `notes/` whatever the engine.

Only **one** bedocu process may use a database: edit locks, presence and rate
limits live in memory, so don't run replicas against a shared server.

### PostgreSQL or MariaDB

1. In `compose.yml`, uncomment one of the two `db` services and the
   `depends_on` block of `bedocu`.
2. In `.env`, uncomment the Database section and set at least:

   ```sh
   BEDOCU_DB_DRIVER=postgres   # or mariadb
   BEDOCU_DB_HOST=db
   BEDOCU_DB_PASSWORD=change-me
   ```

   `BEDOCU_DB_PORT` (5432 / 3306), `BEDOCU_DB_NAME` and `BEDOCU_DB_USER` (both
   `bedocu`) have defaults. Put the password in a file with
   `BEDOCU_DB_PASSWORD_FILE` instead, or give everything as one URL with
   `BEDOCU_DB_URL` (`postgres://user:pass@host:5432/bedocu?sslmode=require`,
   `mariadb://user:pass@host:3306/bedocu`), which overrides the parts.
   `BEDOCU_DB_SSLMODE` is `disable`, `require` or `verify-full`.
3. `docker compose up -d`. The database server keeps its files in `data/postgres`
   or `data/mariadb`.

On start bedocu waits up to 60 s (`BEDOCU_DB_CONNECT_TIMEOUT`) for the database,
logging each attempt, then creates its tables. `bedocu healthcheck` and `/healthz`
report an unreachable database by name.

- **PostgreSQL** needs the `unaccent` extension (part of the official image; the
  migration creates it, which the database owner may do since PostgreSQL 13).
- **MariaDB** must run with `--innodb-ft-min-token-size=1
  --innodb-ft-enable-stopword=0`, as the compose service does; otherwise search
  can't find words shorter than three letters or common English words. Changing
  the flags later needs `OPTIMIZE TABLE documents_fts` to rebuild the index.

### Switch the database

`bedocu migrate-db` copies an SQLite instance to PostgreSQL or MariaDB. The
target database must be empty; the SQLite file is only read.

1. Take a backup (see [Back up and restore](#back-up-and-restore)) and stop bedocu:
   `docker compose stop bedocu`.
2. Start the database: uncomment the `db` service, `docker compose up -d db`.
3. Set the Database section of `.env` as above and run the copy:

   ```sh
   docker compose run --rm bedocu /app/bedocu migrate-db --from sqlite --to postgres
   ```

   (`--to mariadb` for MariaDB; `BEDOCU_DB_DRIVER` must name the same engine.) It
   creates the tables, copies every row in one transaction, prints the row count
   of each table and rebuilds the search index; on any error nothing is kept.
   Don't start bedocu on the new database before the copy: its first start
   creates the admin, and `migrate-db` refuses a database that already holds rows
   (drop and recreate it, then run the copy again).
4. Uncomment `depends_on` and `docker compose up -d`. `data/bedocu.db` is no longer
   used; keep it until you are happy with the switch.

`notes/` and `data/` (avatars, emojis) stay where they are.

## Update

```sh
docker compose pull
docker compose up -d
```

With a pinned release, change the tag in `BEDOCU_IMAGE` first. When building from a
checkout: `git pull`, then the `compose.build.yml` command above.

Database migrations run automatically on startup. Back up `notes/` and `data/`
(and the database dump with PostgreSQL or MariaDB) before updating (see below).

## Back up and restore

Everything is in two directories. For a consistent copy, stop the container first:

```sh
docker compose stop
tar czf bedocu-backup-$(date +%F).tar.gz notes data
docker compose start
```

To restore, put `notes/` and `data/` back (owned by the container's `UID`/`GID`) and
start the container.

With PostgreSQL or MariaDB, back up a dump instead of the server's raw files in
`data/postgres` / `data/mariadb` (they belong to the database server and are not
a consistent copy while it runs). Dump the database while bedocu is stopped, so
notes and rows match:

```sh
docker compose stop bedocu
docker compose exec db pg_dump -U bedocu -Fc bedocu > bedocu.pgdump
# MariaDB: docker compose exec db sh -c 'mariadb-dump -u"$MARIADB_USER" -p"$MARIADB_PASSWORD" --single-transaction "$MARIADB_DATABASE"' > bedocu.sql
tar czf bedocu-backup-$(date +%F).tar.gz --exclude=data/postgres --exclude=data/mariadb notes data bedocu.pgdump
docker compose start bedocu
```

Restore with `pg_restore -d bedocu --no-owner` (or `mariadb bedocu < bedocu.sql`)
into an empty database, then start bedocu.

Users can also download a zip of every note they can read, with attachments, from
**Settings → Account**, and import such a zip on another instance. Markdown files
copied into `notes/` by hand are indexed on the next start: a directory
directly under a project becomes a collection, deeper ones are folders.

## Recover the admin account

If the admin password is lost, reset it with the binary inside the container. The
password is read from `BEDOCU_ADMIN_PASSWORD` in `.env`, or from stdin:

```sh
printf '%s\n' 'new-strong-password' | \
  docker compose exec -T bedocu /app/bedocu reset-admin -username admin -password-stdin
```

This resets the password, re-enables the account, grants the `admin` role and logs
out all of its sessions. It creates the user if it does not exist.

## Troubleshooting

Start with the log: `docker compose logs -f bedocu` (set `BEDOCU_LOG_LEVEL=debug`
for more detail). Common problems:

| Symptom | Cause and fix |
| --- | --- |
| The container exits at start with a "not writable" message | `notes/` or `data/` belong to another user. Set `UID`/`GID` in `.env`, or `sudo chown -R 65532:65532 notes data` (see [step 3](#3-prepare-the-data-directories)). |
| The container exits with a config error | A setting is invalid; the message names the variable. Fix it in `.env` and run `docker compose up -d`. |
| Login seems to work but you stay on the login page | `BEDOCU_COOKIE_SECURE=true` while the site is opened over plain `http://`. Use HTTPS or set it to `false`. |
| Saving or logging in fails with a forbidden / CSRF error | The browser's address doesn't match `BEDOCU_BASE_URL`, or the proxy doesn't pass the `Host` header. See [Behind a reverse proxy](#behind-a-reverse-proxy-https). |
| Sessions and the rate limiter show the proxy's IP for everyone | Set `BEDOCU_TRUSTED_PROXIES` to the proxy's address or network. |
| No passkey button | `passkey` is missing in `BEDOCU_AUTH_METHODS`, or `BEDOCU_BASE_URL` is not `https://` (or `http://localhost`). |
| No email code / magic link option | Mail is not configured or not working. Check Admin → Authentication and **Send test email**, or use `BEDOCU_MAIL_DEV=true` to see mails in the log. |
| An SSO provider is missing on the login page | It is disabled, or a GUI provider has no `BEDOCU_SECRET_KEY` (or the key changed). Admin → Authentication shows its status and has a **Test** button. |
| The provider says the redirect URI doesn't match | Register exactly the redirect URL shown in Admin → Authentication; it is built from `BEDOCU_BASE_URL`. |
| Two-factor is "unavailable" | `BEDOCU_SECRET_KEY` is not set. |
| Others' changes appear only after a few seconds, or a live presentation lags | The proxy buffers the live update stream. Turn buffering off for `/api/v1/events` (see [Behind a reverse proxy](#behind-a-reverse-proxy-https)). |
| Large imports or uploads fail behind a proxy | Raise the proxy's body limit (`client_max_body_size` in nginx). |
| Files copied into `notes/` don't show up | They are indexed on the next start: `docker compose restart bedocu`. Names are converted to slugs (lowercase, `-`). |
| Nobody can sign in | See [Locked out](#locked-out) and [Recover the admin account](#recover-the-admin-account). |

`docker compose ps` shows the health state; `/healthz` answers `503` when the
database can't be reached.

## Without Docker

Build a static binary (needs Go and pnpm, or run inside `nix develop`):

```sh
just setup && just build      # → ./bin/bedocu
cp .env.example .env          # then edit it
set -a; . ./.env; set +a
./bin/bedocu serve
```

Or with Nix: `nix build` produces `./result/bin/bedocu`. The binary reads its
settings from `BEDOCU_*` environment variables and stores data in `./notes` and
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
