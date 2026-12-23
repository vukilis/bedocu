-- How large document tabs are (decided 2026-12-23, v8.4.0). Forward-only.
--
-- user_preferences.tabs_mode: NULL = server default (defaults.tabs_mode).
-- normal | compact: compact is a lower bar with narrower tabs.

-- +goose Up

ALTER TABLE user_preferences ADD COLUMN tabs_mode TEXT COLLATE "C" CHECK (tabs_mode IN ('normal', 'compact'));

-- +goose Down

ALTER TABLE user_preferences DROP COLUMN tabs_mode;
