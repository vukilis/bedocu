-- How pinned tabs show (decided 2026-12-22, v8.2.0). Forward-only.
--
-- user_preferences.pinned_tabs: NULL = server default (defaults.pinned_tabs).
-- icon | short | full: only the note type's icon, a shortened title or the
-- whole title.

-- +goose Up

ALTER TABLE user_preferences ADD COLUMN pinned_tabs TEXT COLLATE "C" CHECK (pinned_tabs IN ('icon', 'short', 'full'));

-- +goose Down

ALTER TABLE user_preferences DROP COLUMN pinned_tabs;
