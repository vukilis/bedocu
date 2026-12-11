-- Document versions: snapshots in document_versions (created by notes.Service).

-- name: ListDocumentVersions :many
-- Newest first, keyset-paginated by (created_at, id). before_id = 0 means the first page.
SELECT v.id, v.document_id, v.version, v.title, v.content_hash, v.created_by, v.created_at,
       CAST(LENGTH(CAST(v.content AS BLOB)) AS INTEGER) AS size_bytes,
       CAST(COALESCE(u.username, '') AS TEXT) AS created_by_username
FROM document_versions v
LEFT JOIN users u ON u.id = v.created_by
WHERE v.document_id = sqlc.arg(document_id)
  AND (0 = CAST(sqlc.arg(before_id) AS INTEGER)
       OR v.created_at < sqlc.arg(before_at)
       OR (v.created_at = sqlc.arg(before_at) AND v.id < sqlc.arg(before_id)))
ORDER BY v.created_at DESC, v.id DESC
LIMIT sqlc.arg(lim);

-- name: GetDocumentVersion :one
-- project_id/dir are NULL for versions written before migration 00009; dir is
-- relative to the project ([<collection>/][<folder>]).
SELECT v.id, v.document_id, v.version, v.title, v.content, v.content_hash, v.created_by, v.created_at,
       v.project_id, v.dir,
       CAST(COALESCE(u.username, '') AS TEXT) AS created_by_username
FROM document_versions v
LEFT JOIN users u ON u.id = v.created_by
WHERE v.id = sqlc.arg(id) AND v.document_id = sqlc.arg(document_id);
