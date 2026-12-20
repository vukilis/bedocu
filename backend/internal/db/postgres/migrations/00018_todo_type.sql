-- To-do notes and the calendar (v7.0.0); same as the SQLite migration
-- 00038_todo_type.sql, see there.

-- +goose Up

ALTER TABLE documents DROP CONSTRAINT documents_type_check;
ALTER TABLE documents ADD CONSTRAINT documents_type_check
    CHECK (type IN ('documentation', 'install', 'diagram', 'todo'));
ALTER TABLE templates DROP CONSTRAINT templates_type_check;
ALTER TABLE templates ADD CONSTRAINT templates_type_check
    CHECK (type IN ('documentation', 'install', 'diagram', 'todo'));

CREATE INDEX documents_created ON documents (archived_at, created_at);

-- +goose Down

DROP INDEX documents_created;

UPDATE documents SET type = 'documentation' WHERE type = 'todo';
UPDATE templates SET type = 'documentation' WHERE type = 'todo';
ALTER TABLE documents DROP CONSTRAINT documents_type_check;
ALTER TABLE documents ADD CONSTRAINT documents_type_check
    CHECK (type IN ('documentation', 'install', 'diagram'));
ALTER TABLE templates DROP CONSTRAINT templates_type_check;
ALTER TABLE templates ADD CONSTRAINT templates_type_check
    CHECK (type IN ('documentation', 'install', 'diagram'));
