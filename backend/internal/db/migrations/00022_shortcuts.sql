-- Custom keyboard shortcuts (decided 2026-12-13, v2.6.0). Forward-only.
--
-- user_preferences.shortcuts: a JSON object of the user's overrides, action
-- id -> combo string ("" = shortcut disabled), e.g. {"bold":"Mod+B"}.
-- NULL = no overrides. There is no server default: the client merges the
-- overrides over its built-in shortcuts.

-- +goose Up

ALTER TABLE user_preferences ADD COLUMN shortcuts TEXT;

-- +goose Down

ALTER TABLE user_preferences DROP COLUMN shortcuts;
