-- Drop the workspace settings (decided 2026-12-13, v4.1.0). Forward-only.
--
-- The instance-wide workspace settings of 00023 (name, description, logo,
-- colour theme, accent colours, TOC position, start view) are removed: no
-- screen edited them. Defaults are config (code < env) < user preference;
-- the login page shows the built-in logo, a fixed description and the
-- user's cached palette. The old workspace logo file in <data>/branding is
-- deleted at startup (internal/branding keeps only the personal logos).
-- NULL user_preferences columns of 00023/00024 now mean the config default
-- (the built-in name, description and logo for the personal branding).

-- +goose Up

DROP TABLE workspace_settings;

-- +goose Down

CREATE TABLE workspace_settings (
    key        TEXT    PRIMARY KEY,
    value      TEXT    NOT NULL,
    updated_by INTEGER REFERENCES users (id) ON DELETE SET NULL, -- NULL = deleted user / config
    updated_at INTEGER NOT NULL
) STRICT;
