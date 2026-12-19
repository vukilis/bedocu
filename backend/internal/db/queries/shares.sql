-- Public read-only links (document_shares). A link is live while
-- revoked_at IS NULL, expires_at is NULL or > now and its document is active.
-- Permission checks (who may manage a document's links) live in httpapi/rbac.

-- name: CreateDocumentShare :one
INSERT INTO document_shares (document_id, token, created_by, created_at, expires_at)
VALUES (sqlc.arg(document_id), sqlc.arg(token), sqlc.arg(created_by), sqlc.arg(now), sqlc.narg(expires_at))
RETURNING *;

-- name: ListLiveDocumentShares :many
-- Live links of one document, newest first.
SELECT s.*, CAST(COALESCE(u.username, '') AS TEXT) AS created_by_username
FROM document_shares s
LEFT JOIN users u ON u.id = s.created_by
WHERE s.document_id = sqlc.arg(document_id) AND s.revoked_at IS NULL
  AND (s.expires_at IS NULL OR s.expires_at > CAST(sqlc.arg(now) AS INTEGER))
ORDER BY s.created_at DESC, s.id DESC;

-- name: GetDocumentShare :one
SELECT * FROM document_shares WHERE id = ?;

-- name: RevokeDocumentShare :execrows
UPDATE document_shares SET revoked_at = CAST(sqlc.arg(now) AS INTEGER)
WHERE id = sqlc.arg(id) AND revoked_at IS NULL;

-- name: RevokeAllDocumentShares :execrows
-- Archive: every link of the document stops working.
UPDATE document_shares SET revoked_at = CAST(sqlc.arg(now) AS INTEGER)
WHERE document_id = sqlc.arg(document_id) AND revoked_at IS NULL;

-- name: GetLiveShareByToken :one
-- The public endpoint: a live link and its active document.
SELECT s.id, s.document_id, s.expires_at, d.project_id,
       CAST(trim(COALESCE(co.slug, '') || '/' || d.folder, '/') AS TEXT) AS dir,
       d.title, d.path, d.updated_at
FROM document_shares s
JOIN documents d ON d.id = s.document_id
LEFT JOIN collections co ON co.id = d.collection_id
WHERE s.token = sqlc.arg(token) AND s.revoked_at IS NULL
  AND (s.expires_at IS NULL OR s.expires_at > CAST(sqlc.arg(now) AS INTEGER))
  AND d.archived_at IS NULL;

-- name: ListAdminShares :many
-- Admin view: links in one state, newest first, keyset-paginated by
-- (created_at, id) descending. before_id = 0 means the first page.
-- status: 1 live, 2 expired (expiry passed; the sweep revokes at
-- expires_at, so revoked_at >= expires_at), 3 revoked (by hand or by
-- archiving before the expiry). project_id / created_by 0 = any.
SELECT s.id, s.document_id, s.token, s.created_by, s.created_at, s.expires_at, s.revoked_at,
       CAST(COALESCE(u.username, '') AS TEXT) AS created_by_username,
       d.title AS document_title, d.project_id, c.name AS project_name
FROM document_shares s
JOIN documents d ON d.id = s.document_id
JOIN projects c ON c.id = d.project_id
LEFT JOIN users u ON u.id = s.created_by
WHERE ((CAST(sqlc.arg(status) AS INTEGER) = 1 AND s.revoked_at IS NULL
        AND (s.expires_at IS NULL OR s.expires_at > CAST(sqlc.arg(now) AS INTEGER))
        AND d.archived_at IS NULL)
    OR (CAST(sqlc.arg(status) AS INTEGER) = 2 AND s.expires_at IS NOT NULL
        AND s.expires_at <= CAST(sqlc.arg(now) AS INTEGER)
        AND (s.revoked_at IS NULL OR s.revoked_at >= s.expires_at))
    OR (CAST(sqlc.arg(status) AS INTEGER) = 3 AND s.revoked_at IS NOT NULL
        AND (s.expires_at IS NULL OR s.revoked_at < s.expires_at)))
  AND (0 = CAST(sqlc.arg(project_id) AS INTEGER) OR d.project_id = CAST(sqlc.arg(project_id) AS INTEGER))
  AND (0 = CAST(sqlc.arg(created_by) AS INTEGER) OR s.created_by = CAST(sqlc.arg(created_by) AS INTEGER))
  AND (0 = CAST(sqlc.arg(before_id) AS INTEGER)
       OR s.created_at < CAST(sqlc.arg(before_at) AS INTEGER)
       OR (s.created_at = CAST(sqlc.arg(before_at) AS INTEGER) AND s.id < sqlc.arg(before_id)))
ORDER BY s.created_at DESC, s.id DESC
LIMIT sqlc.arg(lim);

-- name: UpdateDocumentShareExpiry :execrows
-- Admin: change the expiry of a live link (expires_at NULL = never).
UPDATE document_shares SET expires_at = sqlc.narg(expires_at)
WHERE id = sqlc.arg(id) AND revoked_at IS NULL
  AND (expires_at IS NULL OR expires_at > CAST(sqlc.arg(now) AS INTEGER));

-- name: ExpireDueShares :many
-- Sweep: links past their expiry become revoked (at the expiry time), so
-- each expiry is reported (audit-logged) exactly once.
UPDATE document_shares SET revoked_at = expires_at
WHERE revoked_at IS NULL AND expires_at IS NOT NULL AND expires_at <= CAST(sqlc.arg(now) AS INTEGER)
RETURNING id, document_id, created_by, expires_at;
