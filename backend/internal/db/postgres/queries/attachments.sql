-- Attachments: files under notes/<project-slug>/_attachments/<stored_name>.

-- name: CreateAttachment :one
INSERT INTO attachments (project_id, document_id, stored_name, name, mime_type, size_bytes, uploaded_by, created_at)
VALUES (sqlc.arg(project_id), sqlc.arg(document_id), sqlc.arg(stored_name), sqlc.arg(name), sqlc.arg(mime_type),
        sqlc.arg(size_bytes), sqlc.arg(uploaded_by), sqlc.arg(now))
RETURNING *;

-- name: GetAttachmentByName :one
SELECT * FROM attachments
WHERE project_id = sqlc.arg(project_id) AND stored_name = sqlc.arg(stored_name);

-- name: CopyAttachmentToProject :exec
-- Records a copy of an attachment in another project (a document moved
-- there and took its linked files along). An existing row is kept.
INSERT INTO attachments (project_id, document_id, stored_name, name, mime_type, size_bytes, uploaded_by, created_at)
SELECT sqlc.arg(to_project_id), sqlc.arg(document_id), a.stored_name, a.name, a.mime_type, a.size_bytes, a.uploaded_by, sqlc.arg(now)
FROM attachments a
WHERE a.project_id = sqlc.arg(from_project_id) AND a.stored_name = sqlc.arg(stored_name)
ON CONFLICT (project_id, stored_name) DO NOTHING;

-- name: ListProjectAttachmentNames :many
-- Stored names of a project's attachments, for the backup zip.
SELECT stored_name FROM attachments WHERE project_id = $1 ORDER BY stored_name;

-- name: GetAttachment :one
SELECT * FROM attachments WHERE id = $1;

-- name: ListAttachments :many
-- Attachments in the user's readable set (the predicate of permissions.sql),
-- newest first, keyset-paginated by (created_at, id). project_id = 0: every
-- readable project; before_id = 0: the first page. The document is joined
-- only while it is in the attachment's own project, so a document moved to
-- a project the user can't see never leaks its title.
SELECT a.id, a.project_id, a.document_id, a.stored_name, a.name, a.mime_type, a.size_bytes,
       a.uploaded_by, a.created_at,
       c.name AS project_name,
       CAST(COALESCE(d.title, '') AS TEXT) AS document_title,
       CAST(CAST(d.id IS NOT NULL AND d.archived_at IS NOT NULL AS INTEGER) AS BIGINT) AS document_archived,
       CAST(COALESCE(u.username, '') AS TEXT) AS uploaded_by_username,
       CAST(CAST(c.owner_id = sqlc.arg(user_id) OR 1 = CAST(sqlc.arg(is_admin) AS BIGINT) OR COALESCE((SELECT MAX(GREATEST(
            CASE WHEN pp.can_write THEN 3 WHEN pp.can_read THEN 2 ELSE 1 END,
            COALESCE((SELECT MAX(CASE WHEN ov.can_write THEN 3 WHEN ov.can_read THEN 2 ELSE 1 END)
                      FROM collection_permissions ov JOIN collections oc ON oc.id = ov.collection_id
                      WHERE ov.role_id = pp.role_id AND oc.project_id = pp.project_id), 0)))
          FROM project_permissions pp JOIN user_roles ur ON ur.role_id = pp.role_id
          WHERE ur.user_id = sqlc.arg(user_id) AND pp.project_id = c.id), 0) >= 3 AS INTEGER) AS BIGINT) AS can_write
FROM attachments a
JOIN projects c ON c.id = a.project_id
LEFT JOIN documents d ON d.id = a.document_id AND d.project_id = a.project_id
LEFT JOIN users u ON u.id = a.uploaded_by
WHERE (0 = CAST(sqlc.arg(project_id) AS BIGINT) OR a.project_id = sqlc.arg(project_id))
  AND (c.owner_id = sqlc.arg(user_id) OR 1 = CAST(sqlc.arg(is_admin) AS BIGINT) OR COALESCE((SELECT MAX(GREATEST(
            CASE WHEN pp.can_write THEN 3 WHEN pp.can_read THEN 2 ELSE 1 END,
            COALESCE((SELECT MAX(CASE WHEN ov.can_write THEN 3 WHEN ov.can_read THEN 2 ELSE 1 END)
                      FROM collection_permissions ov JOIN collections oc ON oc.id = ov.collection_id
                      WHERE ov.role_id = pp.role_id AND oc.project_id = pp.project_id), 0)))
          FROM project_permissions pp JOIN user_roles ur ON ur.role_id = pp.role_id
          WHERE ur.user_id = sqlc.arg(user_id) AND pp.project_id = c.id), 0) >= 2)
  AND (0 = CAST(sqlc.arg(before_id) AS BIGINT)
       OR a.created_at < sqlc.arg(before_at)
       OR (a.created_at = sqlc.arg(before_at) AND a.id < sqlc.arg(before_id)))
ORDER BY a.created_at DESC, a.id DESC
LIMIT sqlc.arg(lim)::bigint;

-- name: DeleteAttachment :execrows
DELETE FROM attachments WHERE id = $1;
