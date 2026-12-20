-- To-do notes and the calendar (v7.0.0); same as the SQLite migration
-- 00038_todo_type.sql, see there. The column-level CHECKs are replaced with
-- MODIFY (like notifications.kind in 00014), wrapped
-- in /*M! so sqlc's parser, which moves a MODIFYed column to the end of
-- its model, keeps the real column order.

-- +goose Up

/*M! ALTER TABLE documents MODIFY type VARCHAR(32) NOT NULL DEFAULT 'documentation'
    CHECK (type IN ('documentation', 'install', 'diagram', 'todo')) */;
/*M! ALTER TABLE templates MODIFY type VARCHAR(32) NOT NULL DEFAULT 'documentation'
    CHECK (type IN ('documentation', 'install', 'diagram', 'todo')) */;

CREATE INDEX documents_created ON documents (archived_at, created_at);

-- +goose Down

DROP INDEX documents_created ON documents;

UPDATE documents SET type = 'documentation' WHERE type = 'todo';
UPDATE templates SET type = 'documentation' WHERE type = 'todo';
/*M! ALTER TABLE documents MODIFY type VARCHAR(32) NOT NULL DEFAULT 'documentation'
    CHECK (type IN ('documentation', 'install', 'diagram')) */;
/*M! ALTER TABLE templates MODIFY type VARCHAR(32) NOT NULL DEFAULT 'documentation'
    CHECK (type IN ('documentation', 'install', 'diagram')) */;
