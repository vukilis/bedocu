-- Attachments: files under notes/<category-slug>/_attachments/<stored_name>.

-- name: CreateAttachment :one
INSERT INTO attachments (category_id, document_id, stored_name, name, mime_type, size_bytes, uploaded_by, created_at)
VALUES (sqlc.arg(category_id), sqlc.arg(document_id), sqlc.arg(stored_name), sqlc.arg(name), sqlc.arg(mime_type),
        sqlc.arg(size_bytes), sqlc.arg(uploaded_by), sqlc.arg(now))
RETURNING *;

-- name: GetAttachmentByName :one
SELECT * FROM attachments
WHERE category_id = sqlc.arg(category_id) AND stored_name = sqlc.arg(stored_name);

-- name: CopyAttachmentToCategory :exec
-- Records a copy of an attachment in another category (a document moved
-- there and took its linked files along). An existing row is kept.
INSERT INTO attachments (category_id, document_id, stored_name, name, mime_type, size_bytes, uploaded_by, created_at)
SELECT sqlc.arg(to_category_id), sqlc.arg(document_id), a.stored_name, a.name, a.mime_type, a.size_bytes, a.uploaded_by, sqlc.arg(now)
FROM attachments a
WHERE a.category_id = sqlc.arg(from_category_id) AND a.stored_name = sqlc.arg(stored_name)
ON CONFLICT (category_id, stored_name) DO NOTHING;

-- name: ListCategoryAttachmentNames :many
-- Stored names of a category's attachments, for the backup zip.
SELECT stored_name FROM attachments WHERE category_id = ? ORDER BY stored_name;

-- name: GetAttachment :one
SELECT * FROM attachments WHERE id = ?;

-- name: ListAttachments :many
-- Attachments in the user's readable set (the predicate of permissions.sql),
-- newest first, keyset-paginated by (created_at, id). category_id = 0: every
-- readable category; before_id = 0: the first page. The document is joined
-- only while it is in the attachment's own category, so a document moved to
-- a category the user can't see never leaks its title.
SELECT a.id, a.category_id, a.document_id, a.stored_name, a.name, a.mime_type, a.size_bytes,
       a.uploaded_by, a.created_at,
       c.name AS category_name,
       CAST(COALESCE(d.title, '') AS TEXT) AS document_title,
       CAST(d.id IS NOT NULL AND d.archived_at IS NOT NULL AS INTEGER) AS document_archived,
       CAST(COALESCE(u.username, '') AS TEXT) AS uploaded_by_username,
       CAST(c.owner_id = sqlc.arg(user_id) OR 1 = CAST(sqlc.arg(is_admin) AS INTEGER) OR EXISTS (
           SELECT 1 FROM category_permissions cp
           JOIN user_roles ur ON ur.role_id = cp.role_id
           WHERE ur.user_id = sqlc.arg(user_id) AND cp.category_id = c.id AND cp.can_write = 1
       ) AS INTEGER) AS can_write
FROM attachments a
JOIN categories c ON c.id = a.category_id
LEFT JOIN documents d ON d.id = a.document_id AND d.category_id = a.category_id
LEFT JOIN users u ON u.id = a.uploaded_by
WHERE (0 = CAST(sqlc.arg(category_id) AS INTEGER) OR a.category_id = sqlc.arg(category_id))
  AND (c.owner_id = sqlc.arg(user_id) OR 1 = CAST(sqlc.arg(is_admin) AS INTEGER) OR EXISTS (
        SELECT 1 FROM category_permissions cp
        JOIN user_roles ur ON ur.role_id = cp.role_id
        WHERE ur.user_id = sqlc.arg(user_id) AND cp.category_id = c.id AND cp.can_read = 1
  ))
  AND (0 = CAST(sqlc.arg(before_id) AS INTEGER)
       OR a.created_at < sqlc.arg(before_at)
       OR (a.created_at = sqlc.arg(before_at) AND a.id < sqlc.arg(before_id)))
ORDER BY a.created_at DESC, a.id DESC
LIMIT sqlc.arg(lim);

-- name: DeleteAttachment :execrows
DELETE FROM attachments WHERE id = ?;
