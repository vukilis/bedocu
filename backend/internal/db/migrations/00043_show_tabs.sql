-- Turning document tabs off (decided 2026-12-23, v8.3.0). Forward-only.
--
-- user_preferences.show_tabs: NULL = server default (defaults.show_tabs).
--
-- There is no 00042: it was a draft that never shipped (it let pinned_tabs be
-- 'off'). The UPDATE clears that value where a development build stored it.

-- +goose Up

UPDATE user_preferences SET pinned_tabs = NULL WHERE pinned_tabs NOT IN ('icon', 'short', 'full');
ALTER TABLE user_preferences ADD COLUMN show_tabs INTEGER CHECK (show_tabs IN (0, 1));

-- +goose Down

ALTER TABLE user_preferences DROP COLUMN show_tabs;
