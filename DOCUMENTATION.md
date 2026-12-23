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
    - [Document types](#document-types)
    - [Templates](#templates)
    - [Links, mentions and notifications](#links-mentions-and-notifications)
    - [Search](#search)
    - [Versions, archive and restore](#versions-archive-and-restore)
    - [Sharing and permissions](#sharing-and-permissions)
    - [Public links](#public-links)
    - [Personal settings](#personal-settings)
    - [Keyboard shortcuts](#keyboard-shortcuts)
  - [Administration](#administration)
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
| `./data` | `/app/data` | `bedocu.db` (SQLite; absent with PostgreSQL/MariaDB), `avatars/`, `emojis/`, `branding/` |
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
  viewer insights and notifications. **Reset to defaults** undoes all of them.
- **Shortcuts:** change or turn off any keyboard shortcut.
- **Sessions:** every device where you are signed in, with browser, system, IP
  and location; sign them out.
- **Logs:** your own activity.
- **Account:** download a backup zip, import one, delete your account.
- **Projects, Collections, Templates, Archive, Attachments:** managers for your
  content. **About** shows the version.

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
| Blacklist | Block sign-ups and reject or flag note content (see [Self sign-up](#self-sign-up)). |
| Logs | Everyone's activity log with filters, exportable as CSV. |

There always is at least one active admin: the last one can't be deleted,
disabled or lose the `admin` role. Admins can't disable or delete their own
account from this page.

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
