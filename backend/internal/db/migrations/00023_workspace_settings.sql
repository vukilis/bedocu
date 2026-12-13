-- Workspace settings & branding (decided 2026-12-13, v4.0.0). Forward-only.
--
--   * workspace_settings: instance-wide settings admins change at runtime,
--     one row per key (name, description, logo, color_theme, accent_color,
--     accent_text_color, toc_position, start_view). A missing key means "the
--     config default". internal/workspace loads them at startup and keeps
--     them in memory; values are validated in Go.
--   * user_preferences: color_theme, accent_color, accent_text_color and
--     start_view (NULL = the workspace default, else config), notify_mention
--     and notify_change (in_app | off, NULL = config default). The colour
--     theme and start view are checked in Go, so a new palette needs no
--     migration.
--   * documents_updated: the recent changes list (active notes, newest
--     updated_at first).

-- +goose Up

CREATE TABLE workspace_settings (
    key        TEXT    PRIMARY KEY,
    value      TEXT    NOT NULL,
    updated_by INTEGER REFERENCES users (id) ON DELETE SET NULL, -- NULL = deleted user / config
    updated_at INTEGER NOT NULL
) STRICT;

ALTER TABLE user_preferences ADD COLUMN color_theme TEXT;
ALTER TABLE user_preferences ADD COLUMN accent_color TEXT;
ALTER TABLE user_preferences ADD COLUMN accent_text_color TEXT;
ALTER TABLE user_preferences ADD COLUMN start_view TEXT;
ALTER TABLE user_preferences ADD COLUMN notify_mention TEXT CHECK (notify_mention IN ('in_app', 'off'));
ALTER TABLE user_preferences ADD COLUMN notify_change TEXT CHECK (notify_change IN ('in_app', 'off'));

CREATE INDEX documents_updated ON documents (archived_at, updated_at);

-- +goose Down

DROP INDEX documents_updated;
ALTER TABLE user_preferences DROP COLUMN notify_change;
ALTER TABLE user_preferences DROP COLUMN notify_mention;
ALTER TABLE user_preferences DROP COLUMN start_view;
ALTER TABLE user_preferences DROP COLUMN accent_text_color;
ALTER TABLE user_preferences DROP COLUMN accent_color;
ALTER TABLE user_preferences DROP COLUMN color_theme;
DROP TABLE workspace_settings;
