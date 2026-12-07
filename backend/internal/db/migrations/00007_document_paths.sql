-- Old paths of active documents, so a readable /docs/... link keeps working
-- after the note (or its folder or category) is renamed or moved. Forward-only.
--
--   * document_paths: an old notes/-relative path ("ideas/api/plan.md") → the
--     document that was there. A path names at most one document (the last one
--     that left it); a document that lives at a path now always wins over the
--     history, so the lookup checks documents first.
--   * documents_path_history: records every path change of an active document
--     (rename, move, folder or category rename) in the same statement, so no
--     writer can forget it. Archive and restore are not recorded (an archived
--     note's links stop working; a restore re-publishes its current path).
--     The new path is dropped from the history, since documents now holds it.

-- +goose Up

CREATE TABLE document_paths (
    path        TEXT PRIMARY KEY,
    document_id INTEGER NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    created_at  INTEGER NOT NULL
) STRICT;

CREATE INDEX document_paths_document ON document_paths (document_id);

-- +goose StatementBegin
CREATE TRIGGER documents_path_history
AFTER UPDATE OF path ON documents
WHEN OLD.path <> NEW.path AND OLD.archived_at IS NULL AND NEW.archived_at IS NULL
BEGIN
    INSERT INTO document_paths (path, document_id, created_at)
    VALUES (OLD.path, OLD.id, CAST(unixepoch('subsec') * 1000 AS INTEGER))
    ON CONFLICT (path) DO UPDATE SET document_id = excluded.document_id, created_at = excluded.created_at;
    DELETE FROM document_paths WHERE path = NEW.path;
END;
-- +goose StatementEnd

-- +goose Down

DROP TRIGGER documents_path_history;
DROP TABLE document_paths;
