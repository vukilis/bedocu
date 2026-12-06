-- Initial schema. Forward-only: never edit this file once it is committed;
-- add a new numbered migration instead.
--
-- Conventions:
--   * All timestamps are UTC unix milliseconds (INTEGER).
--   * Booleans are INTEGER 0/1 with a CHECK constraint (STRICT tables have no
--     BOOLEAN type); sqlc maps them to Go bool via overrides in sqlc.yaml.
--   * Optional values are NULL; free-form text that is merely "not filled in"
--     defaults to '' so the generated Go type stays a plain string.
--   * Every list filter/sort has an index.

-- +goose Up

CREATE TABLE users (
    id                  INTEGER PRIMARY KEY,
    username            TEXT    NOT NULL COLLATE NOCASE UNIQUE,
    email               TEXT    NOT NULL DEFAULT '',
    display_name        TEXT    NOT NULL DEFAULT '',
    password_hash       TEXT    NOT NULL,
    avatar_path         TEXT    NOT NULL DEFAULT '', -- relative to paths.data; '' = generated initials avatar
    disabled_at         INTEGER,                     -- NULL = active
    created_at          INTEGER NOT NULL,
    updated_at          INTEGER NOT NULL,
    password_changed_at INTEGER NOT NULL
) STRICT;

CREATE TABLE roles (
    id          INTEGER PRIMARY KEY,
    name        TEXT    NOT NULL COLLATE NOCASE UNIQUE,
    description TEXT    NOT NULL DEFAULT '',
    builtin     INTEGER NOT NULL DEFAULT 0 CHECK (builtin IN (0, 1)),
    created_at  INTEGER NOT NULL
) STRICT;

-- Built-in roles have fixed ids so code can refer to them cheaply.
INSERT INTO roles (id, name, description, builtin, created_at) VALUES
    (1, 'admin', 'Full access to everything', 1, CAST(strftime('%s', 'now') AS INTEGER) * 1000),
    (2, 'user',  'Regular user',              1, CAST(strftime('%s', 'now') AS INTEGER) * 1000);

CREATE TABLE user_roles (
    user_id INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    role_id INTEGER NOT NULL REFERENCES roles (id) ON DELETE CASCADE,
    PRIMARY KEY (user_id, role_id)
) STRICT, WITHOUT ROWID;

CREATE INDEX user_roles_role_id ON user_roles (role_id);

-- Ownership must be transferred (to the first admin) before a user row can be
-- deleted, hence no ON DELETE action on owner_id.
CREATE TABLE categories (
    id         INTEGER PRIMARY KEY,
    owner_id   INTEGER NOT NULL REFERENCES users (id),
    name       TEXT    NOT NULL COLLATE NOCASE,
    slug       TEXT    NOT NULL UNIQUE, -- directory under notes/, unique globally
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    UNIQUE (owner_id, name)            -- name unique per owner (also serves owner_id lookups)
) STRICT;

CREATE TABLE category_permissions (
    role_id     INTEGER NOT NULL REFERENCES roles (id) ON DELETE CASCADE,
    category_id INTEGER NOT NULL REFERENCES categories (id) ON DELETE CASCADE,
    can_read    INTEGER NOT NULL DEFAULT 1 CHECK (can_read IN (0, 1)),
    can_write   INTEGER NOT NULL DEFAULT 0 CHECK (can_write IN (0, 1)),
    PRIMARY KEY (role_id, category_id),
    CHECK (can_write = 0 OR can_read = 1) -- write implies read
) STRICT, WITHOUT ROWID;

CREATE INDEX category_permissions_category_id ON category_permissions (category_id);

-- id doubles as the FTS5 rowid in Phase 9 (documents_fts).
CREATE TABLE documents (
    id           INTEGER PRIMARY KEY,
    category_id  INTEGER NOT NULL REFERENCES categories (id),
    slug         TEXT    NOT NULL,
    title        TEXT    NOT NULL,
    path         TEXT    NOT NULL UNIQUE, -- relative to the notes root, e.g. ideas/todo.md or .archive/ideas/todo.md
    created_by   INTEGER REFERENCES users (id) ON DELETE SET NULL, -- NULL = deleted user
    updated_by   INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at   INTEGER NOT NULL,
    updated_at   INTEGER NOT NULL,
    archived_at  INTEGER,                 -- NULL = active
    content_hash TEXT    NOT NULL DEFAULT '', -- hex SHA-256 of the file body
    version      INTEGER NOT NULL DEFAULT 1   -- optimistic concurrency (If-Match)
) STRICT;

-- An archived document no longer occupies its slug in the category.
CREATE UNIQUE INDEX documents_category_slug ON documents (category_id, slug) WHERE archived_at IS NULL;
CREATE INDEX documents_category_id ON documents (category_id, updated_at);
CREATE INDEX documents_archived_at ON documents (archived_at) WHERE archived_at IS NOT NULL;

CREATE TABLE document_versions (
    id           INTEGER PRIMARY KEY,
    document_id  INTEGER NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    version      INTEGER NOT NULL, -- documents.version at snapshot time
    title        TEXT    NOT NULL,
    content      TEXT    NOT NULL,
    content_hash TEXT    NOT NULL,
    created_by   INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at   INTEGER NOT NULL
) STRICT;

CREATE INDEX document_versions_document_id ON document_versions (document_id, created_at);

-- Files live at notes/<category-slug>/_attachments/<stored_name>; the path is
-- derived from the category slug so renaming a category needs no row updates.
CREATE TABLE attachments (
    id          INTEGER PRIMARY KEY,
    category_id INTEGER NOT NULL REFERENCES categories (id),
    document_id INTEGER REFERENCES documents (id) ON DELETE SET NULL,
    stored_name TEXT    NOT NULL,         -- <uuid>-<sanitized name>
    name        TEXT    NOT NULL,         -- original file name, for display
    mime_type   TEXT    NOT NULL,
    size_bytes  INTEGER NOT NULL,
    uploaded_by INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at  INTEGER NOT NULL,
    UNIQUE (category_id, stored_name)
) STRICT;

CREATE INDEX attachments_category_created ON attachments (category_id, created_at);
CREATE INDEX attachments_document_id ON attachments (document_id);

CREATE TABLE sessions (
    id           INTEGER PRIMARY KEY,
    token_hash   BLOB    NOT NULL UNIQUE, -- SHA-256 of the cookie token (32 bytes)
    user_id      INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    user_agent   TEXT    NOT NULL DEFAULT '',
    os           TEXT    NOT NULL DEFAULT '',
    browser      TEXT    NOT NULL DEFAULT '',
    ip           TEXT    NOT NULL DEFAULT '',
    location     TEXT    NOT NULL DEFAULT '', -- '' = unknown (no GeoIP)
    created_at   INTEGER NOT NULL,
    last_seen_at INTEGER NOT NULL,
    expires_at   INTEGER NOT NULL             -- absolute expiry (created_at + session TTL)
) STRICT;

CREATE INDEX sessions_user_id ON sessions (user_id, created_at);
CREATE INDEX sessions_expires_at ON sessions (expires_at);

-- No CHECK on category/action: new categories (e.g. Phase 9 shares) must not
-- require a table rebuild. Validated in Go.
CREATE TABLE audit_logs (
    id          INTEGER PRIMARY KEY,
    user_id     INTEGER REFERENCES users (id) ON DELETE SET NULL, -- NULL = anonymous/system/deleted user
    created_at  INTEGER NOT NULL,
    level       TEXT    NOT NULL CHECK (level IN ('info', 'warn', 'error')),
    category    TEXT    NOT NULL,
    action      TEXT    NOT NULL,
    target_type TEXT    NOT NULL DEFAULT '',
    target_id   TEXT    NOT NULL DEFAULT '',
    ip          TEXT    NOT NULL DEFAULT '',
    meta_json   TEXT    NOT NULL DEFAULT '{}'
) STRICT;

CREATE INDEX audit_logs_user_created ON audit_logs (user_id, created_at);
CREATE INDEX audit_logs_created_at ON audit_logs (created_at); -- admin view + retention job

-- One row per user with one typed column per preference. NULL means "inherit
-- the server default from config", so changing a default in config.yaml
-- reaches every user who never customised that preference.
CREATE TABLE user_preferences (
    user_id           INTEGER PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    theme             TEXT    CHECK (theme IN ('light', 'dark', 'system')),
    date_format       TEXT,
    time_format       TEXT    CHECK (time_format IN ('24h', '12h')),
    first_day_of_week TEXT    CHECK (first_day_of_week IN ('monday', 'sunday')),
    autosave          INTEGER CHECK (autosave IN (0, 1)),
    note_text_size    INTEGER CHECK (note_text_size BETWEEN 10 AND 32),
    syntax_theme      TEXT,
    updated_at        INTEGER NOT NULL
) STRICT;

-- +goose Down

DROP TABLE user_preferences;
DROP TABLE audit_logs;
DROP TABLE sessions;
DROP TABLE attachments;
DROP TABLE document_versions;
DROP TABLE documents;
DROP TABLE category_permissions;
DROP TABLE categories;
DROP TABLE user_roles;
DROP TABLE roles;
DROP TABLE users;
