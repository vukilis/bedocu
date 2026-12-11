-- Startup reconcile (internal/notes/reconcile.go).

-- name: ListReconcileDocuments :many
-- Every document row with what reconcile compares against the walk: the
-- path, the location (to repair a row whose collection_id/folder disagrees
-- with its path) and the stat snapshot.
SELECT id, project_id, collection_id, folder, title, path, archived_at, missing_at,
       content_hash, file_size, file_mtime
FROM documents;

-- name: SetDocumentLocationFromPath :exec
-- An active row whose collection_id/folder disagrees with the path its file
-- was found at: the path wins (the file is what users see and back up).
-- version is bumped so an open editor's save conflicts instead of moving
-- the note back.
UPDATE documents
SET collection_id = sqlc.narg(collection_id), folder = sqlc.arg(folder), version = version + 1
WHERE id = sqlc.arg(id) AND archived_at IS NULL;
