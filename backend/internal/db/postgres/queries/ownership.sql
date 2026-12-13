-- Project ownership (Phase 6): admin transfer and the transfer of a deleted
-- user's projects to the first admin.

-- name: ListOwnedProjects :many
SELECT * FROM projects WHERE owner_id = $1 ORDER BY id;

-- name: SetProjectOwner :exec
UPDATE projects SET owner_id = sqlc.arg(owner_id), name = sqlc.arg(name), updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id);
