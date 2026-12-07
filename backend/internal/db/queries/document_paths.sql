-- Readable /docs/... links: where a notes/-relative path points now.

-- name: ResolveDocumentPath :one
-- The active document at path: the one there now wins, else the last one that
-- left it (document_paths, filled by the documents_path_history trigger).
SELECT d.id, d.category_id FROM documents d
LEFT JOIN document_paths p ON p.document_id = d.id AND p.path = sqlc.arg(path)
WHERE d.archived_at IS NULL AND (d.path = sqlc.arg(path) OR p.path IS NOT NULL)
ORDER BY p.path IS NULL DESC -- the current holder has no history row for its own path (the trigger drops it)
LIMIT 1;
