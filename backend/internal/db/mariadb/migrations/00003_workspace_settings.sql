-- Workspace settings & branding (decided 2026-12-13, v4.0.0); same as the
-- SQLite migration 00023_workspace_settings.sql, see there. `key` is a
-- reserved word in MariaDB: always quote it with backticks.

-- +goose Up

CREATE TABLE workspace_settings (
    `key`      VARCHAR(64) NOT NULL PRIMARY KEY,
    value      TEXT        NOT NULL,
    updated_by BIGINT      NULL,
    updated_at BIGINT      NOT NULL,
    CONSTRAINT workspace_settings_updated_by_fk FOREIGN KEY (updated_by) REFERENCES users (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

ALTER TABLE user_preferences
    ADD COLUMN color_theme       VARCHAR(32) NULL,
    ADD COLUMN accent_color      VARCHAR(16) NULL,
    ADD COLUMN accent_text_color VARCHAR(16) NULL,
    ADD COLUMN start_view        VARCHAR(64) NULL,
    ADD COLUMN notify_mention    VARCHAR(8)  NULL CHECK (notify_mention IN ('in_app', 'off')),
    ADD COLUMN notify_change     VARCHAR(8)  NULL CHECK (notify_change IN ('in_app', 'off'));

CREATE INDEX documents_updated ON documents (archived_at, updated_at);

-- +goose Down

DROP INDEX documents_updated ON documents;
ALTER TABLE user_preferences
    DROP COLUMN notify_change,
    DROP COLUMN notify_mention,
    DROP COLUMN start_view,
    DROP COLUMN accent_text_color,
    DROP COLUMN accent_color,
    DROP COLUMN color_theme;
DROP TABLE workspace_settings;
