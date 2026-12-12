-- Archive: archived documents (notes/.archive/...), restore and permanent delete.

-- name: ListArchivedDocuments :many
-- Archived documents in the user's readable set (the predicate of
-- permissions.sql), newest archived first, keyset-paginated by
-- (archived_at, id). project_id = 0: every readable project; before_id = 0:
-- the first page. updated_by is who archived it (ArchiveDocument sets it).
SELECT d.id, d.project_id, d.collection_id, d.folder,
       CAST(trim(COALESCE(co.slug, '') || '/' || d.folder, '/') AS TEXT) AS dir,
       CAST(COALESCE(co.name, '') AS TEXT) AS collection_name,
       d.title, d.slug, d.type,
       CAST(d.archived_at AS INTEGER) AS archived_at,
       d.updated_by,
       CAST(COALESCE(u.username, '') AS TEXT) AS updated_by_username,
       c.name AS project_name,
       CAST(c.owner_id = sqlc.arg(user_id) OR 1 = CAST(sqlc.arg(is_admin) AS INTEGER) OR COALESCE((SELECT MAX(COALESCE(
            (SELECT CASE WHEN ov.can_write = 1 THEN 3 WHEN ov.can_read = 1 THEN 2 ELSE 1 END
             FROM collection_permissions ov WHERE ov.role_id = pp.role_id AND ov.collection_id = d.collection_id),
            CASE WHEN pp.can_write = 1 THEN 3 WHEN pp.can_read = 1 THEN 2 ELSE 1 END))
          FROM project_permissions pp JOIN user_roles ur ON ur.role_id = pp.role_id
          WHERE ur.user_id = sqlc.arg(user_id) AND pp.project_id = c.id), 0) >= 3 AS INTEGER) AS can_write
FROM documents d
JOIN projects c ON c.id = d.project_id
LEFT JOIN collections co ON co.id = d.collection_id
LEFT JOIN users u ON u.id = d.updated_by
WHERE d.archived_at IS NOT NULL
  AND (0 = CAST(sqlc.arg(project_id) AS INTEGER) OR d.project_id = sqlc.arg(project_id))
  AND (c.owner_id = sqlc.arg(user_id) OR 1 = CAST(sqlc.arg(is_admin) AS INTEGER) OR COALESCE((SELECT MAX(COALESCE(
            (SELECT CASE WHEN ov.can_write = 1 THEN 3 WHEN ov.can_read = 1 THEN 2 ELSE 1 END
             FROM collection_permissions ov WHERE ov.role_id = pp.role_id AND ov.collection_id = d.collection_id),
            CASE WHEN pp.can_write = 1 THEN 3 WHEN pp.can_read = 1 THEN 2 ELSE 1 END))
          FROM project_permissions pp JOIN user_roles ur ON ur.role_id = pp.role_id
          WHERE ur.user_id = sqlc.arg(user_id) AND pp.project_id = c.id), 0) >= 2)
  AND (0 = CAST(sqlc.arg(before_id) AS INTEGER)
       OR d.archived_at < CAST(sqlc.arg(before_at) AS INTEGER)
       OR (d.archived_at = CAST(sqlc.arg(before_at) AS INTEGER) AND d.id < sqlc.arg(before_id)))
ORDER BY d.archived_at DESC, d.id DESC
LIMIT sqlc.arg(lim);

-- name: RestoreArchivedDocument :execrows
-- Back to the active set at path (slug may have gained a suffix if the old
-- one was taken meanwhile). version is bumped so a stale editor gets a 409.
UPDATE documents
SET slug = sqlc.arg(slug), path = sqlc.arg(path), archived_at = NULL,
    updated_at = sqlc.arg(now), updated_by = sqlc.arg(user_id), version = version + 1
WHERE id = sqlc.arg(id) AND archived_at IS NOT NULL;

-- name: DeleteArchivedDocument :execrows
-- Permanent delete. document_versions rows cascade; attachments keep their
-- files and rows (document_id becomes NULL).
DELETE FROM documents WHERE id = ? AND archived_at IS NOT NULL;

-- name: ListExpiredArchivedDocuments :many
-- Archived documents archived before the cutoff, oldest first (index
-- documents_archived), for the archive retention job.
SELECT id FROM documents
WHERE archived_at IS NOT NULL AND archived_at < CAST(sqlc.arg(before) AS INTEGER)
ORDER BY archived_at, id
LIMIT sqlc.arg(lim);
