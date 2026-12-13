-- MariaDB schema, equal to the SQLite schema after migration 00022
-- (internal/db/migrations). From here on every schema change is one new
-- migration per engine with the same number.
--
-- Conventions (AGENTS.md, v3.0.0 decisions):
-- * ids BIGINT AUTO_INCREMENT, timestamps BIGINT unix milliseconds (UTC),
--   flags BOOLEAN.
-- * Tables default to utf8mb4_nopad_bin, so text compares exactly like SQLite's
--   BINARY (tokens, hashes, slugs, paths, stored names). Columns that SQLite
--   declares COLLATE NOCASE (and documents.title, which SQLite always sorts
--   and pages with COLLATE NOCASE) use utf8mb4_uca1400_as_ci: case-
--   insensitive but accent-sensitive, so "a" and "á" stay distinct as in
--   SQLite. NO PAD: 'a' and 'a ' differ, as in SQLite. sqlc's parser knows
--   neither collation, so their COLLATE clauses sit in /*M! ... */ too.
-- * Indexed text is VARCHAR within InnoDB's 3072-byte key limit
--   (utf8mb4 = 4 bytes per character, composite keys count every part).
-- * SQLite partial unique indexes are emulated with INVISIBLE generated
--   columns that are NULL when the condition is false (a UNIQUE index lets
--   NULLs repeat). sqlc's MySQL parser knows neither INVISIBLE columns nor
--   triggers, so those statements sit in MariaDB executable comments
--   (/*M! ... */): the server runs them, sqlc reads them as comments.

-- +goose Up
CREATE TABLE users (
    id                  BIGINT       NOT NULL AUTO_INCREMENT PRIMARY KEY,
    username            VARCHAR(64)  NOT NULL /*M! COLLATE utf8mb4_uca1400_as_ci */,
    email               VARCHAR(320) NOT NULL DEFAULT '',
    display_name        VARCHAR(255) NOT NULL DEFAULT '',
    password_hash       VARCHAR(255) NOT NULL,
    avatar_path         VARCHAR(255) NOT NULL DEFAULT '', -- relative to paths.data; '' = generated initials avatar
    disabled_at         BIGINT       NULL,                -- NULL = active
    created_at          BIGINT       NOT NULL,
    updated_at          BIGINT       NOT NULL,
    password_changed_at BIGINT       NOT NULL,
    UNIQUE KEY users_username (username)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

CREATE TABLE roles (
    id          BIGINT       NOT NULL AUTO_INCREMENT PRIMARY KEY,
    name        VARCHAR(64)  NOT NULL /*M! COLLATE utf8mb4_uca1400_as_ci */,
    description VARCHAR(255) NOT NULL DEFAULT '',
    builtin     BOOLEAN      NOT NULL DEFAULT 0 CHECK (builtin IN (0, 1)),
    created_at  BIGINT       NOT NULL,
    UNIQUE KEY roles_name (name)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

-- Built-in roles have fixed ids so code can refer to them cheaply.
INSERT INTO roles (id, name, description, builtin, created_at) VALUES
    (1, 'admin', 'Full access to everything', 1, UNIX_TIMESTAMP() * 1000),
    (2, 'user',  'Regular user',              1, UNIX_TIMESTAMP() * 1000);

CREATE TABLE user_roles (
    user_id BIGINT NOT NULL,
    role_id BIGINT NOT NULL,
    PRIMARY KEY (user_id, role_id),
    KEY user_roles_role_id (role_id),
    CONSTRAINT user_roles_user_fk FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE,
    CONSTRAINT user_roles_role_fk FOREIGN KEY (role_id) REFERENCES roles (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

CREATE TABLE projects (
    id         BIGINT       NOT NULL AUTO_INCREMENT PRIMARY KEY,
    owner_id   BIGINT       NOT NULL,
    name       VARCHAR(255) NOT NULL /*M! COLLATE utf8mb4_uca1400_as_ci */,
    slug       VARCHAR(100) NOT NULL, -- directory under notes/, unique globally
    created_at BIGINT       NOT NULL,
    updated_at BIGINT       NOT NULL,
    icon       VARCHAR(64)  NOT NULL DEFAULT '',
    color      VARCHAR(64)  NOT NULL DEFAULT '',
    UNIQUE KEY projects_slug (slug),
    UNIQUE KEY projects_owner_name (owner_id, name), -- name unique per owner (also serves owner_id lookups)
    CONSTRAINT projects_owner_fk FOREIGN KEY (owner_id) REFERENCES users (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

CREATE TABLE project_permissions (
    role_id    BIGINT  NOT NULL,
    project_id BIGINT  NOT NULL,
    can_read   BOOLEAN NOT NULL DEFAULT 1 CHECK (can_read IN (0, 1)),
    can_write  BOOLEAN NOT NULL DEFAULT 0 CHECK (can_write IN (0, 1)),
    PRIMARY KEY (role_id, project_id),
    KEY project_permissions_project_id (project_id),
    CONSTRAINT project_permissions_write_implies_read CHECK (can_write = 0 OR can_read = 1),
    CONSTRAINT project_permissions_role_fk FOREIGN KEY (role_id) REFERENCES roles (id) ON DELETE CASCADE,
    CONSTRAINT project_permissions_project_fk FOREIGN KEY (project_id) REFERENCES projects (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

CREATE TABLE collections (
    id         BIGINT       NOT NULL AUTO_INCREMENT PRIMARY KEY,
    project_id BIGINT       NOT NULL,
    name       VARCHAR(255) NOT NULL /*M! COLLATE utf8mb4_uca1400_as_ci */,
    slug       VARCHAR(100) NOT NULL, -- directory under notes/<project>/
    icon       VARCHAR(64)  NOT NULL DEFAULT '',
    color      VARCHAR(64)  NOT NULL DEFAULT '',
    position   BIGINT       NOT NULL DEFAULT 0,
    created_at BIGINT       NOT NULL,
    updated_at BIGINT       NOT NULL,
    UNIQUE KEY collections_project_slug (project_id, slug), -- also serves the per-project list
    UNIQUE KEY collections_project_name (project_id, name),
    CONSTRAINT collections_project_fk FOREIGN KEY (project_id) REFERENCES projects (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

CREATE TABLE documents (
    id            BIGINT       NOT NULL AUTO_INCREMENT PRIMARY KEY,
    project_id    BIGINT       NOT NULL,
    slug          VARCHAR(100) NOT NULL,
    title         VARCHAR(255) NOT NULL /*M! COLLATE utf8mb4_uca1400_as_ci */,
    path          VARCHAR(760) NOT NULL, -- relative to the notes root, e.g. ideas/todo.md or .archive/ideas/todo.md
    created_by    BIGINT       NULL,     -- NULL = deleted user
    updated_by    BIGINT       NULL,
    created_at    BIGINT       NOT NULL,
    updated_at    BIGINT       NOT NULL,
    archived_at   BIGINT       NULL,     -- NULL = active
    content_hash  VARCHAR(64)  NOT NULL DEFAULT '', -- hex SHA-256 of the file body
    version       BIGINT       NOT NULL DEFAULT 1,  -- optimistic concurrency (If-Match)
    missing_at    BIGINT       NULL,
    file_size     BIGINT       NOT NULL DEFAULT -1,
    file_mtime    BIGINT       NOT NULL DEFAULT 0,
    folder        VARCHAR(660) NOT NULL DEFAULT '',
    collection_id BIGINT       NULL,
    type          VARCHAR(32)  NOT NULL DEFAULT 'documentation'
        CHECK (type IN ('documentation', 'install', 'diagram')),
    UNIQUE KEY documents_path (path),
    KEY documents_archived_at (archived_at),
    KEY documents_archived (archived_at, id),
    KEY documents_project_id (project_id, updated_at),
    KEY documents_project_title (project_id, title, id),
    KEY documents_collection_folder (collection_id, folder),
    CONSTRAINT documents_project_fk FOREIGN KEY (project_id) REFERENCES projects (id),
    CONSTRAINT documents_collection_fk FOREIGN KEY (collection_id) REFERENCES collections (id),
    CONSTRAINT documents_created_by_fk FOREIGN KEY (created_by) REFERENCES users (id) ON DELETE SET NULL,
    CONSTRAINT documents_updated_by_fk FOREIGN KEY (updated_by) REFERENCES users (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

-- documents_location_slug: a slug is unique per (project, collection, folder)
-- among active notes. location_key is the collection id (0 = the project
-- root) while the note is active and NULL once it is archived.
/*M! ALTER TABLE documents
    ADD COLUMN location_key BIGINT AS (IF(archived_at IS NULL, IFNULL(collection_id, 0), NULL)) VIRTUAL INVISIBLE,
    ADD UNIQUE KEY documents_location_slug (project_id, location_key, folder, slug) */;

-- +goose StatementBegin
/*M! CREATE TRIGGER documents_location_insert
BEFORE INSERT ON documents FOR EACH ROW
BEGIN
    IF (NEW.collection_id IS NULL AND NEW.folder <> '')
       OR (NEW.collection_id IS NOT NULL AND NOT EXISTS (
            SELECT 1 FROM collections c WHERE c.id = NEW.collection_id AND c.project_id = NEW.project_id)) THEN
        SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'invalid document location';
    END IF;
END */;
-- +goose StatementEnd

-- SQLite fires this one on UPDATE OF project_id, collection_id, folder;
-- MariaDB has no column list, so it checks when one of them changes.
-- +goose StatementBegin
/*M! CREATE TRIGGER documents_location_update
BEFORE UPDATE ON documents FOR EACH ROW
BEGIN
    IF NOT (OLD.project_id <=> NEW.project_id AND OLD.collection_id <=> NEW.collection_id
            AND OLD.folder <=> NEW.folder)
       AND ((NEW.collection_id IS NULL AND NEW.folder <> '')
            OR (NEW.collection_id IS NOT NULL AND NOT EXISTS (
                SELECT 1 FROM collections c WHERE c.id = NEW.collection_id AND c.project_id = NEW.project_id))) THEN
        SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'invalid document location';
    END IF;
END */;
-- +goose StatementEnd

CREATE TABLE document_versions (
    id           BIGINT       NOT NULL AUTO_INCREMENT PRIMARY KEY,
    document_id  BIGINT       NOT NULL,
    version      BIGINT       NOT NULL, -- documents.version at snapshot time
    title        TEXT         NOT NULL,
    content      LONGTEXT     NOT NULL,
    content_hash VARCHAR(64)  NOT NULL,
    created_by   BIGINT       NULL,
    created_at   BIGINT       NOT NULL,
    dir          VARCHAR(760) NULL,
    project_id   BIGINT       NULL,
    KEY document_versions_document_id (document_id, created_at),
    KEY document_versions_project_id (project_id),
    CONSTRAINT document_versions_document_fk FOREIGN KEY (document_id) REFERENCES documents (id) ON DELETE CASCADE,
    CONSTRAINT document_versions_created_by_fk FOREIGN KEY (created_by) REFERENCES users (id) ON DELETE SET NULL,
    CONSTRAINT document_versions_project_fk FOREIGN KEY (project_id) REFERENCES projects (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

CREATE TABLE attachments (
    id          BIGINT        NOT NULL AUTO_INCREMENT PRIMARY KEY,
    project_id  BIGINT        NOT NULL,
    document_id BIGINT        NULL,
    stored_name VARCHAR(320)  NOT NULL, -- <uuid>-<sanitized name>
    name        VARCHAR(1024) NOT NULL, -- original file name, for display
    mime_type   VARCHAR(255)  NOT NULL,
    size_bytes  BIGINT        NOT NULL,
    uploaded_by BIGINT        NULL,
    created_at  BIGINT        NOT NULL,
    UNIQUE KEY attachments_project_stored_name (project_id, stored_name),
    KEY attachments_document_id (document_id),
    KEY attachments_created (created_at, id),
    KEY attachments_project_created (project_id, created_at),
    CONSTRAINT attachments_project_fk FOREIGN KEY (project_id) REFERENCES projects (id),
    CONSTRAINT attachments_document_fk FOREIGN KEY (document_id) REFERENCES documents (id) ON DELETE SET NULL,
    CONSTRAINT attachments_uploaded_by_fk FOREIGN KEY (uploaded_by) REFERENCES users (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

CREATE TABLE sessions (
    id           BIGINT       NOT NULL AUTO_INCREMENT PRIMARY KEY,
    token_hash   VARBINARY(32) NOT NULL, -- SHA-256 of the cookie token (32 bytes)
    user_id      BIGINT       NOT NULL,
    user_agent   VARCHAR(512) NOT NULL DEFAULT '',
    os           VARCHAR(255) NOT NULL DEFAULT '',
    browser      VARCHAR(255) NOT NULL DEFAULT '',
    ip           VARCHAR(64)  NOT NULL DEFAULT '',
    location     VARCHAR(255) NOT NULL DEFAULT '', -- '' = unknown (no GeoIP)
    created_at   BIGINT       NOT NULL,
    last_seen_at BIGINT       NOT NULL,
    expires_at   BIGINT       NOT NULL,            -- absolute expiry (created_at + session TTL)
    UNIQUE KEY sessions_token_hash (token_hash),
    KEY sessions_user_id (user_id, created_at),
    KEY sessions_expires_at (expires_at),
    CONSTRAINT sessions_user_fk FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

CREATE TABLE audit_logs (
    id          BIGINT       NOT NULL AUTO_INCREMENT PRIMARY KEY,
    user_id     BIGINT       NULL, -- NULL = anonymous/system/deleted user
    created_at  BIGINT       NOT NULL,
    level       VARCHAR(8)   NOT NULL CHECK (level IN ('info', 'warn', 'error')),
    category    VARCHAR(64)  NOT NULL,
    action      VARCHAR(128) NOT NULL,
    target_type VARCHAR(64)  NOT NULL DEFAULT '',
    target_id   VARCHAR(255) NOT NULL DEFAULT '',
    ip          VARCHAR(64)  NOT NULL DEFAULT '',
    meta_json   MEDIUMTEXT   NOT NULL DEFAULT '{}',
    KEY audit_logs_user_created (user_id, created_at),
    KEY audit_logs_created_at (created_at),
    CONSTRAINT audit_logs_user_fk FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

CREATE TABLE user_preferences (
    user_id              BIGINT      NOT NULL PRIMARY KEY,
    theme                VARCHAR(16) NULL CHECK (theme IN ('light', 'dark', 'system')),
    date_format          VARCHAR(64) NULL,
    time_format          VARCHAR(8)  NULL CHECK (time_format IN ('24h', '12h')),
    first_day_of_week    VARCHAR(16) NULL CHECK (first_day_of_week IN ('monday', 'sunday')),
    autosave             BOOLEAN     NULL CHECK (autosave IN (0, 1)),
    note_text_size       BIGINT      NULL CHECK (note_text_size BETWEEN 10 AND 32),
    syntax_theme         VARCHAR(64) NULL,
    updated_at           BIGINT      NOT NULL,
    viewer_insights      BOOLEAN     NULL CHECK (viewer_insights IN (0, 1)),
    silent_notifications BOOLEAN     NULL CHECK (silent_notifications IN (0, 1)),
    toc_position         VARCHAR(8)  NULL CHECK (toc_position IN ('right', 'left', 'off')),
    shortcuts            TEXT        NULL,
    CONSTRAINT user_preferences_user_fk FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

-- The SQLite partial indexes document_shares_live (WHERE revoked_at IS NULL)
-- and document_shares_expires_at become plain indexes led by revoked_at.
CREATE TABLE document_shares (
    id          BIGINT      NOT NULL AUTO_INCREMENT PRIMARY KEY,
    document_id BIGINT      NOT NULL,
    token       VARCHAR(64) NOT NULL, -- base64url: case-sensitive (utf8mb4_nopad_bin)
    created_by  BIGINT      NULL,
    created_at  BIGINT      NOT NULL,
    expires_at  BIGINT      NULL, -- NULL = never
    revoked_at  BIGINT      NULL, -- NULL = not revoked
    UNIQUE KEY document_shares_token (token),
    KEY document_shares_document_id (document_id, created_at),
    KEY document_shares_live (revoked_at, created_at, id),
    KEY document_shares_expires_at (revoked_at, expires_at),
    CONSTRAINT document_shares_document_fk FOREIGN KEY (document_id) REFERENCES documents (id) ON DELETE CASCADE,
    CONSTRAINT document_shares_created_by_fk FOREIGN KEY (created_by) REFERENCES users (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

CREATE TABLE document_paths (
    path        VARCHAR(760) NOT NULL PRIMARY KEY,
    document_id BIGINT       NOT NULL,
    created_at  BIGINT       NOT NULL,
    KEY document_paths_document (document_id),
    CONSTRAINT document_paths_document_fk FOREIGN KEY (document_id) REFERENCES documents (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

-- Every path an active note leaves is remembered for old /docs/... links.
-- +goose StatementBegin
/*M! CREATE TRIGGER documents_path_history
AFTER UPDATE ON documents FOR EACH ROW
BEGIN
    IF OLD.path <> NEW.path AND OLD.archived_at IS NULL AND NEW.archived_at IS NULL THEN
        INSERT INTO document_paths (path, document_id, created_at)
        VALUES (OLD.path, OLD.id, CAST(UNIX_TIMESTAMP(NOW(3)) * 1000 AS SIGNED))
        ON DUPLICATE KEY UPDATE document_id = VALUES(document_id), created_at = VALUES(created_at);
        DELETE FROM document_paths WHERE path = NEW.path;
    END IF;
END */;
-- +goose StatementEnd

CREATE TABLE document_views (
    document_id     BIGINT NOT NULL,
    user_id         BIGINT NOT NULL,
    first_viewed_at BIGINT NOT NULL,
    last_viewed_at  BIGINT NOT NULL,
    view_count      BIGINT NOT NULL DEFAULT 1,
    PRIMARY KEY (document_id, user_id),
    KEY document_views_last (document_id, last_viewed_at),
    KEY document_views_user (user_id),
    CONSTRAINT document_views_document_fk FOREIGN KEY (document_id) REFERENCES documents (id) ON DELETE CASCADE,
    CONSTRAINT document_views_user_fk FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

CREATE TABLE document_links (
    source_id   BIGINT       NOT NULL,
    target_path VARCHAR(760) NOT NULL,
    PRIMARY KEY (source_id, target_path),
    KEY document_links_target (target_path),
    CONSTRAINT document_links_source_fk FOREIGN KEY (source_id) REFERENCES documents (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

CREATE TABLE document_mentions (
    document_id BIGINT NOT NULL,
    user_id     BIGINT NOT NULL,
    PRIMARY KEY (document_id, user_id),
    KEY document_mentions_user (user_id),
    CONSTRAINT document_mentions_document_fk FOREIGN KEY (document_id) REFERENCES documents (id) ON DELETE CASCADE,
    CONSTRAINT document_mentions_user_fk FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

CREATE TABLE document_refs_pending (
    document_id BIGINT NOT NULL PRIMARY KEY,
    CONSTRAINT document_refs_pending_document_fk FOREIGN KEY (document_id) REFERENCES documents (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

CREATE TABLE document_subscriptions (
    user_id     BIGINT NOT NULL,
    document_id BIGINT NOT NULL,
    created_at  BIGINT NOT NULL,
    PRIMARY KEY (document_id, user_id),
    KEY document_subscriptions_user (user_id),
    CONSTRAINT document_subscriptions_user_fk FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE,
    CONSTRAINT document_subscriptions_document_fk FOREIGN KEY (document_id) REFERENCES documents (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

-- The SQLite partial indexes notifications_unread (WHERE read_at IS NULL)
-- and notifications_unseen (WHERE seen_at IS NULL) become plain indexes.
CREATE TABLE notifications (
    id          BIGINT      NOT NULL AUTO_INCREMENT PRIMARY KEY,
    user_id     BIGINT      NOT NULL,
    kind        VARCHAR(16) NOT NULL CHECK (kind IN ('mention', 'change')),
    document_id BIGINT      NOT NULL,
    actor_id    BIGINT      NULL,
    created_at  BIGINT      NOT NULL,
    read_at     BIGINT      NULL,
    seen_at     BIGINT      NULL,
    KEY notifications_user (user_id, id),
    KEY notifications_unread (user_id, document_id, read_at),
    KEY notifications_unseen (user_id, seen_at),
    KEY notifications_document (document_id),
    KEY notifications_actor (actor_id),
    KEY notifications_created (created_at),
    CONSTRAINT notifications_user_fk FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE,
    CONSTRAINT notifications_document_fk FOREIGN KEY (document_id) REFERENCES documents (id) ON DELETE CASCADE,
    CONSTRAINT notifications_actor_fk FOREIGN KEY (actor_id) REFERENCES users (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

-- templates_project_slug / _name: a plain UNIQUE lets NULL project_id
-- (workspace) rows repeat, which is the SQLite WHERE project_id IS NOT NULL.
CREATE TABLE templates (
    id         BIGINT       NOT NULL AUTO_INCREMENT PRIMARY KEY,
    project_id BIGINT       NULL, -- NULL = workspace template
    slug       VARCHAR(100) NOT NULL, -- file name without .md
    name       VARCHAR(255) NOT NULL /*M! COLLATE utf8mb4_uca1400_as_ci */,
    type       VARCHAR(32)  NOT NULL DEFAULT 'documentation'
        CHECK (type IN ('documentation', 'install', 'diagram')),
    created_by BIGINT       NULL, -- NULL = deleted user (or adopted from disk)
    updated_by BIGINT       NULL,
    created_at BIGINT       NOT NULL,
    updated_at BIGINT       NOT NULL,
    UNIQUE KEY templates_project_slug (project_id, slug),
    UNIQUE KEY templates_project_name (project_id, name),
    CONSTRAINT templates_project_fk FOREIGN KEY (project_id) REFERENCES projects (id) ON DELETE CASCADE,
    CONSTRAINT templates_created_by_fk FOREIGN KEY (created_by) REFERENCES users (id) ON DELETE SET NULL,
    CONSTRAINT templates_updated_by_fk FOREIGN KEY (updated_by) REFERENCES users (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

-- templates_workspace_slug / _name (SQLite: WHERE project_id IS NULL).
/*M! ALTER TABLE templates
    ADD COLUMN workspace_slug VARCHAR(100) AS (IF(project_id IS NULL, slug, NULL)) VIRTUAL INVISIBLE,
    ADD COLUMN workspace_name VARCHAR(255) COLLATE utf8mb4_uca1400_as_ci AS (IF(project_id IS NULL, name, NULL)) VIRTUAL INVISIBLE,
    ADD UNIQUE KEY templates_workspace_slug (workspace_slug),
    ADD UNIQUE KEY templates_workspace_name (workspace_name) */;

CREATE TABLE custom_emojis (
    id         BIGINT       NOT NULL AUTO_INCREMENT PRIMARY KEY,
    name       VARCHAR(64)  NOT NULL,
    file       VARCHAR(255) NOT NULL, -- relative to data/emojis/
    created_by BIGINT       NULL,     -- NULL = deleted user
    created_at BIGINT       NOT NULL,
    UNIQUE KEY custom_emojis_name (name),
    CONSTRAINT custom_emojis_created_by_fk FOREIGN KEY (created_by) REFERENCES users (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

CREATE TABLE collection_permissions (
    role_id       BIGINT  NOT NULL,
    collection_id BIGINT  NOT NULL,
    can_read      BOOLEAN NOT NULL DEFAULT 0,
    can_write     BOOLEAN NOT NULL DEFAULT 0,
    PRIMARY KEY (role_id, collection_id),
    KEY collection_permissions_collection_id (collection_id),
    CONSTRAINT collection_permissions_role_fk FOREIGN KEY (role_id) REFERENCES roles (id) ON DELETE CASCADE,
    CONSTRAINT collection_permissions_collection_fk FOREIGN KEY (collection_id) REFERENCES collections (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

-- +goose Down
DROP TABLE IF EXISTS collection_permissions;
DROP TABLE IF EXISTS custom_emojis;
DROP TABLE IF EXISTS templates;
DROP TABLE IF EXISTS notifications;
DROP TABLE IF EXISTS document_subscriptions;
DROP TABLE IF EXISTS document_refs_pending;
DROP TABLE IF EXISTS document_mentions;
DROP TABLE IF EXISTS document_links;
DROP TABLE IF EXISTS document_views;
DROP TABLE IF EXISTS document_paths;
DROP TABLE IF EXISTS document_shares;
DROP TABLE IF EXISTS user_preferences;
DROP TABLE IF EXISTS audit_logs;
DROP TABLE IF EXISTS sessions;
DROP TABLE IF EXISTS attachments;
DROP TABLE IF EXISTS document_versions;
DROP TABLE IF EXISTS documents;
DROP TABLE IF EXISTS collections;
DROP TABLE IF EXISTS project_permissions;
DROP TABLE IF EXISTS projects;
DROP TABLE IF EXISTS user_roles;
DROP TABLE IF EXISTS roles;
DROP TABLE IF EXISTS users;
