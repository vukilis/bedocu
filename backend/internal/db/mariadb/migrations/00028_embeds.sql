-- Embeds (v9.0.0, decided 2026-12-25); same as the SQLite migration
-- 00049_embeds.sql, see there.

-- +goose Up

CREATE TABLE embed_providers (
    provider   VARCHAR(32) NOT NULL PRIMARY KEY,
    enabled    BOOLEAN     NOT NULL CHECK (enabled IN (0, 1)),
    updated_by BIGINT      NULL,
    updated_at BIGINT      NOT NULL,
    KEY embed_providers_updated_by (updated_by),
    CONSTRAINT embed_providers_updated_by_fk FOREIGN KEY (updated_by) REFERENCES users (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

ALTER TABLE user_preferences ADD COLUMN embeds_autoload BOOLEAN NULL CHECK (embeds_autoload IN (0, 1));

-- +goose Down

ALTER TABLE user_preferences DROP COLUMN embeds_autoload;
DROP TABLE embed_providers;
