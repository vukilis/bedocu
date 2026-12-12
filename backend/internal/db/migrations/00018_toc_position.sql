-- Table of contents position (decided 2026-12-11, v2.3.0). Forward-only.
--
-- user_preferences.toc_position: NULL = server default (defaults.toc_position).
-- right | left | off: where the read view and the editor preview show the
-- table of contents built from the note's headings.

-- +goose Up

ALTER TABLE user_preferences ADD COLUMN toc_position TEXT CHECK (toc_position IN ('right', 'left', 'off'));

-- +goose Down

ALTER TABLE user_preferences DROP COLUMN toc_position;
