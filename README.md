# BeDocu

**Your team's documentation, in plain Markdown, on your own server.**

BeDocu is a fast, self-hosted documentation workspace for teams that want to write
things down without handing their knowledge to a SaaS platform. Open a note, read it,
press **E**, write. Everything you write is stored as ordinary `.md` files you can
back up, version, grep and take with you. No lock-in and no proprietary format.

It ships as one small container (~25 MB) that starts in seconds and runs comfortably
on a Raspberry Pi, a NAS or the smallest VPS.

## Why BeDocu

- **A real editor.** Monaco (the editor behind VS Code) with a Markdown toolbar,
  live preview, syntax-highlighted code blocks, fullscreen mode and autosave.
- **Your data stays readable.** Notes are plain Markdown files organized in
  categories and nested folders. Copy the `notes/` directory and you have
  everything.
- **Nothing gets lost.** Every save can become a version you can restore.
  Archived notes can be brought back, and edit locks stop two people from
  overwriting each other.
- **Find anything.** Full-text search across titles and content, with highlighted
  snippets. Diacritics don't matter (`dokumentacija` finds `Dokumentacija`,
  `đak` finds `dak`).
- **Private by default, shared on purpose.** Each user has their own private
  categories. An admin shares a category with a role, at view, read or write
  level, and nothing else is ever exposed.
- **Share with the outside world.** Publish a read-only link to a single note, with
  an optional expiry date, and revoke it at any time.
- **Attachments.** Paste or drop images and files straight into the editor.
- **Built for administrators too.** User and role management, an activity log,
  a session overview with device and (optional) location, per-user backup and
  import, and light/dark themes with personal date and time formats.
- **Secure out of the box.** Argon2id passwords, server-side sessions, CSRF
  protection, login rate limiting, a strict Content Security Policy and sanitized
  Markdown rendering.

## Deploy with Docker Compose

You need Docker with the Compose plugin. Images are published for `linux/amd64`
and `linux/arm64` on `ghcr.io/vukilis/bedocu` and `docker.io/vukilis97/bedocu`.

### 1. Download the compose file and the example configuration

```sh
mkdir bedocu && cd bedocu
curl -fsSLO https://raw.githubusercontent.com/vukilis/bedocu/main/compose.yml
curl -fsSL -o .env https://raw.githubusercontent.com/vukilis/bedocu/main/.env.example
```

### 2. Edit `.env`

At minimum, set the first admin account and the address users will open:

```sh
BEDOCU_ADMIN_USERNAME=admin
BEDOCU_ADMIN_PASSWORD=a-long-strong-password
BEDOCU_BASE_URL=http://localhost:8080
```

Also add `UID=` and `GID=` (from `id -u` and `id -g`) so the container runs as
your user and the stored files belong to you.

### 3. Create the data directories and start

```sh
mkdir -p notes data
docker compose up -d
```

Without `UID`/`GID` the container runs as UID/GID 65532; then give it the
directories first with `sudo chown -R 65532:65532 notes data`.

Open <http://localhost:8080> and log in with the admin account.

To update later, run `docker compose pull && docker compose up -d`.

## Documentation

HTTPS behind a reverse proxy, every setting, backups, updates, admin recovery,
building from source and development are covered in
[DOCUMENTATION.md](https://github.com/vukilis/bedocu/blob/main/DOCUMENTATION.md).
The release history is in
[CHANGELOG.md](https://github.com/vukilis/bedocu/blob/main/CHANGELOG.md).

## License

[MIT](https://github.com/vukilis/bedocu/blob/main/LICENSE)
