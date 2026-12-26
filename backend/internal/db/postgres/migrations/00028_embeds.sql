-- Embeds (v9.0.0, decided 2026-12-25); same as the SQLite migration
-- 00049_embeds.sql, see there.

-- +goose Up

CREATE TABLE embed_providers (
    provider   TEXT COLLATE "C" PRIMARY KEY,
    enabled    BOOLEAN NOT NULL,
    updated_by BIGINT REFERENCES users (id) ON DELETE SET NULL,
    updated_at BIGINT NOT NULL
);

ALTER TABLE user_preferences ADD COLUMN embeds_autoload BOOLEAN;

-- +goose Down

ALTER TABLE user_preferences DROP COLUMN embeds_autoload;
DROP TABLE embed_providers;
