-- Workspace settings & branding (decided 2026-12-13, v4.0.0); same as the
-- SQLite migration 00023_workspace_settings.sql, see there.

-- +goose Up

CREATE TABLE workspace_settings (
    key        TEXT COLLATE "C" PRIMARY KEY,
    value      TEXT COLLATE "C" NOT NULL,
    updated_by BIGINT REFERENCES users (id) ON DELETE SET NULL,
    updated_at BIGINT NOT NULL
);

ALTER TABLE user_preferences
    ADD COLUMN color_theme       TEXT COLLATE "C",
    ADD COLUMN accent_color      TEXT COLLATE "C",
    ADD COLUMN accent_text_color TEXT COLLATE "C",
    ADD COLUMN start_view        TEXT COLLATE "C",
    ADD COLUMN notify_mention    TEXT COLLATE "C" CHECK (notify_mention IN ('in_app', 'off')),
    ADD COLUMN notify_change     TEXT COLLATE "C" CHECK (notify_change IN ('in_app', 'off'));

CREATE INDEX documents_updated ON documents (archived_at, updated_at);

-- +goose Down

DROP INDEX documents_updated;
ALTER TABLE user_preferences
    DROP COLUMN notify_change,
    DROP COLUMN notify_mention,
    DROP COLUMN start_view,
    DROP COLUMN accent_text_color,
    DROP COLUMN accent_color,
    DROP COLUMN color_theme;
DROP TABLE workspace_settings;
