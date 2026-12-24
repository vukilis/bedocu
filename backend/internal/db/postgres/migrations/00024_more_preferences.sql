-- More user preferences (decided 2026-12-24, v8.5.0). Forward-only.
--
-- Every column: NULL = server default (defaults.<column>).
-- editor_text_size: px, 0 = the same as the note text size.
-- new_note_type has no CHECK (validated in Go), so a new document type needs
-- no change here.

-- +goose Up

ALTER TABLE user_preferences ADD COLUMN note_width TEXT COLLATE "C" CHECK (note_width IN ('normal', 'wide', 'full'));
ALTER TABLE user_preferences ADD COLUMN note_font TEXT COLLATE "C" CHECK (note_font IN ('sans', 'serif', 'mono'));
ALTER TABLE user_preferences ADD COLUMN editor_text_size BIGINT CHECK (editor_text_size = 0 OR editor_text_size BETWEEN 10 AND 32);
ALTER TABLE user_preferences ADD COLUMN editor_line_numbers BOOLEAN;
ALTER TABLE user_preferences ADD COLUMN editor_word_wrap BOOLEAN;
ALTER TABLE user_preferences ADD COLUMN new_note_type TEXT COLLATE "C";
ALTER TABLE user_preferences ADD COLUMN sidebar_calendar BOOLEAN;
ALTER TABLE user_preferences ADD COLUMN sidebar_templates BOOLEAN;
ALTER TABLE user_preferences ADD COLUMN sidebar_density TEXT COLLATE "C" CHECK (sidebar_density IN ('normal', 'compact'));

-- +goose Down

ALTER TABLE user_preferences DROP COLUMN sidebar_density;
ALTER TABLE user_preferences DROP COLUMN sidebar_templates;
ALTER TABLE user_preferences DROP COLUMN sidebar_calendar;
ALTER TABLE user_preferences DROP COLUMN new_note_type;
ALTER TABLE user_preferences DROP COLUMN editor_word_wrap;
ALTER TABLE user_preferences DROP COLUMN editor_line_numbers;
ALTER TABLE user_preferences DROP COLUMN editor_text_size;
ALTER TABLE user_preferences DROP COLUMN note_font;
ALTER TABLE user_preferences DROP COLUMN note_width;
