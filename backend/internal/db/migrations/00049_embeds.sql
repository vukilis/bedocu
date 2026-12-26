-- Embeds (v9.0.0, decided 2026-12-25). Forward-only.
--
--   * embed_providers: a row only for a provider an admin switched on or off
--     by hand (Admin > Integrations); it wins over BEDOCU_EMBEDS until it is
--     reset (deleted). provider = an id of internal/embeds, checked in Go; a
--     row whose id left the registry is ignored.
--   * user_preferences.embeds_autoload: load embeds without a click;
--     NULL = server default (defaults.embeds_autoload).

-- +goose Up

CREATE TABLE embed_providers (
    provider   TEXT    NOT NULL PRIMARY KEY,
    enabled    INTEGER NOT NULL CHECK (enabled IN (0, 1)),
    updated_by INTEGER REFERENCES users (id) ON DELETE SET NULL,
    updated_at INTEGER NOT NULL
) STRICT;

ALTER TABLE user_preferences ADD COLUMN embeds_autoload INTEGER CHECK (embeds_autoload IN (0, 1));

-- +goose Down

ALTER TABLE user_preferences DROP COLUMN embeds_autoload;
DROP TABLE embed_providers;
