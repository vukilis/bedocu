-- To-do notes and the calendar (v7.0.0). Forward-only.
--
--   * documents.type and templates.type gain 'todo' (a task list note).
--     SQLite can't alter a CHECK and both tables carry triggers, indexes and
--     incoming foreign keys, so the CHECK is widened in place the way
--     sqlite.org documents for loosening a constraint (lang_altertable.html,
--     section 7): edit the CREATE TABLE text in sqlite_schema. Widening a
--     CHECK can't invalidate stored rows. writable_schema=RESET reloads the
--     schema of this connection, and the CREATE INDEX below bumps the schema
--     cookie, so every other connection reloads it too.
--   * documents_created: the calendar counts and the recent list by
--     created_at (active notes, a date range); documents_updated already
--     serves updated_at.

-- +goose Up

PRAGMA writable_schema = ON;
UPDATE sqlite_schema
SET sql = replace(sql, '''install'', ''diagram'')', '''install'', ''diagram'', ''todo'')')
WHERE type = 'table' AND name IN ('documents', 'templates');
PRAGMA writable_schema = RESET;

CREATE INDEX documents_created ON documents (archived_at, created_at);

-- +goose Down

DROP INDEX documents_created;

UPDATE documents SET type = 'documentation' WHERE type = 'todo';
UPDATE templates SET type = 'documentation' WHERE type = 'todo';
PRAGMA writable_schema = ON;
UPDATE sqlite_schema
SET sql = replace(sql, '''install'', ''diagram'', ''todo'')', '''install'', ''diagram'')')
WHERE type = 'table' AND name IN ('documents', 'templates');
PRAGMA writable_schema = RESET;
-- Bump the schema cookie for the other connections (see Up).
CREATE INDEX documents_todo_down ON documents (id);
DROP INDEX documents_todo_down;
