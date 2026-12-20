-- Instance-wide counts for the admin dashboard (GET /api/v1/admin/stats).
-- tags (v7.0.0): distinct tags of active notes.
-- Folders are implicit, so they are counted in Go from AdminStatsFolders.

-- name: AdminStatsCounts :one
SELECT
    (SELECT COUNT(*) FROM users) AS users,
    (SELECT COUNT(*) FROM users WHERE disabled_at IS NOT NULL) AS users_disabled,
    (SELECT COUNT(*) FROM roles) AS roles,
    (SELECT COUNT(*) FROM projects) AS projects,
    (SELECT COUNT(*) FROM collections) AS collections,
    (SELECT COUNT(*) FROM documents WHERE archived_at IS NULL) AS documents,
    (SELECT COUNT(*) FROM documents WHERE archived_at IS NOT NULL) AS archived,
    (SELECT COUNT(*) FROM attachments) AS attachments,
    (SELECT COUNT(DISTINCT t.tag) FROM document_tags t
       JOIN documents td ON td.id = t.document_id
      WHERE td.archived_at IS NULL AND td.missing_at IS NULL) AS tags,
    (SELECT COUNT(*) FROM document_shares s
       JOIN documents d ON d.id = s.document_id
      WHERE s.revoked_at IS NULL
        AND (s.expires_at IS NULL OR s.expires_at > CAST(sqlc.arg(now) AS INTEGER))
        AND d.archived_at IS NULL) AS shares;

-- name: AdminStatsFolders :many
-- Every (collection, folder path) that holds an active note; parent folders
-- of nested paths are added in Go.
SELECT DISTINCT collection_id, folder FROM documents
WHERE archived_at IS NULL AND collection_id IS NOT NULL AND folder <> '';
