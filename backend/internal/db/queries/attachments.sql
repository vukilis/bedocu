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
