-- Readable /docs/... links: where a notes/-relative path points now.

-- name: ResolveDocumentPath :one
-- The active document at path: the one there now wins, else the last one that
-- left it (document_paths, filled by the documents_path_history trigger).
-- x carries path so the parameter is bound once (sqlc mysql).
SELECT d.id, d.project_id
FROM (SELECT SUBSTRING(sqlc.arg(path), 1) AS path) x
JOIN documents d
LEFT JOIN document_paths p ON p.document_id = d.id AND p.path = x.path /*M! COLLATE utf8mb4_nopad_bin */
WHERE d.archived_at IS NULL AND (d.path = x.path /*M! COLLATE utf8mb4_nopad_bin */ OR p.path IS NOT NULL)
ORDER BY p.path IS NULL DESC -- the current holder has no history row for its own path (the trigger drops it)
LIMIT 1;
