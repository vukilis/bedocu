-- Drop the workspace settings (decided 2026-12-13, v4.1.0); same as the
-- SQLite migration 00025_drop_workspace_settings.sql, see there.

-- +goose Up

DROP TABLE workspace_settings;

-- +goose Down

CREATE TABLE workspace_settings (
    key        TEXT COLLATE "C" PRIMARY KEY,
    value      TEXT COLLATE "C" NOT NULL,
    updated_by BIGINT REFERENCES users (id) ON DELETE SET NULL,
    updated_at BIGINT NOT NULL
);
