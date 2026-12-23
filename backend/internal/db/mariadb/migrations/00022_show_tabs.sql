-- Turning document tabs off (decided 2026-12-23, v8.3.0). Forward-only.
--
-- user_preferences.show_tabs: NULL = server default (defaults.show_tabs).

-- +goose Up

ALTER TABLE user_preferences ADD COLUMN show_tabs BOOLEAN NULL CHECK (show_tabs IN (0, 1));

-- +goose Down

ALTER TABLE user_preferences DROP COLUMN show_tabs;
