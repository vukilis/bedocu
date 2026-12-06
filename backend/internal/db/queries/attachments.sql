-- Attachments: files under notes/<category-slug>/_attachments/<stored_name>.

-- name: CreateAttachment :one
INSERT INTO attachments (category_id, document_id, stored_name, name, mime_type, size_bytes, uploaded_by, created_at)
VALUES (sqlc.arg(category_id), sqlc.arg(document_id), sqlc.arg(stored_name), sqlc.arg(name), sqlc.arg(mime_type),
        sqlc.arg(size_bytes), sqlc.arg(uploaded_by), sqlc.arg(now))
RETURNING *;

-- name: GetAttachmentByName :one
SELECT * FROM attachments
WHERE category_id = sqlc.arg(category_id) AND stored_name = sqlc.arg(stored_name);
