-- Drop the workspace settings (decided 2026-12-13, v4.1.0); same as the
-- SQLite migration 00025_drop_workspace_settings.sql, see there. `key` is a
-- reserved word in MariaDB: always quote it with backticks.

-- +goose Up

DROP TABLE workspace_settings;

-- +goose Down

CREATE TABLE workspace_settings (
    `key`      VARCHAR(64) NOT NULL PRIMARY KEY,
    value      TEXT        NOT NULL,
    updated_by BIGINT      NULL,
    updated_at BIGINT      NOT NULL,
    CONSTRAINT workspace_settings_updated_by_fk FOREIGN KEY (updated_by) REFERENCES users (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;
