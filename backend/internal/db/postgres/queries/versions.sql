-- Document versions: snapshots in document_versions (created by notes.Service).

-- name: ListDocumentVersions :many
-- Newest first, keyset-paginated by (created_at, id). before_id = 0 means the first page.
SELECT v.id, v.document_id, v.version, v.title, v.content_hash, v.created_by, v.created_at,
       v.type, v.external_edit_at,
       CAST(octet_length(v.content) AS BIGINT) AS size_bytes,
       CAST(COALESCE(u.username, '') AS TEXT) AS created_by_username
FROM document_versions v
LEFT JOIN users u ON u.id = v.created_by
WHERE v.document_id = sqlc.arg(document_id)
  AND (0 = CAST(sqlc.arg(before_id) AS BIGINT)
       OR v.created_at < sqlc.arg(before_at)
       OR (v.created_at = sqlc.arg(before_at) AND v.id < sqlc.arg(before_id)))
ORDER BY v.created_at DESC, v.id DESC
LIMIT sqlc.arg(lim)::bigint;

-- name: GetDocumentVersion :one
-- project_id/dir are NULL for versions written before migration 00009; dir is
-- relative to the project ([<collection>/][<folder>]).
SELECT v.id, v.document_id, v.version, v.title, v.content, v.content_hash, v.created_by, v.created_at,
       v.project_id, v.dir, v.type, v.external_edit_at,
       CAST(COALESCE(u.username, '') AS TEXT) AS created_by_username
FROM document_versions v
LEFT JOIN users u ON u.id = v.created_by
WHERE v.id = sqlc.arg(id) AND v.document_id = sqlc.arg(document_id);

-- name: ListDocumentLinkRewrites :many
-- The links_rewrite audit entries of a note (its links were rewritten because
-- a note, folder, collection or project it links to was renamed or moved),
-- newest first, created in [from_at, to_at). Version history shows them
-- between the versions (index audit_logs_target).
SELECT a.id, a.created_at, a.user_id, a.meta_json,
       CAST(COALESCE(u.username, '') AS TEXT) AS username
FROM audit_logs a
LEFT JOIN users u ON u.id = a.user_id
WHERE a.target_type = 'document' AND a.target_id = sqlc.arg(target_id)
  AND a.created_at >= sqlc.arg(from_at) AND a.created_at < sqlc.arg(to_at)
  AND a.category = 'document' AND a.action = 'links_rewrite'
ORDER BY a.created_at DESC, a.id DESC
LIMIT sqlc.arg(lim)::bigint;
