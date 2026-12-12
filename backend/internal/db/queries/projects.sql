-- Projects. Access checks live in permissions.sql / internal/rbac.

-- name: CreateProject :one
INSERT INTO projects (owner_id, name, slug, created_at, updated_at)
VALUES (sqlc.arg(owner_id), sqlc.arg(name), sqlc.arg(slug), sqlc.arg(now), sqlc.arg(now))
RETURNING *;

-- name: GetProject :one
SELECT * FROM projects WHERE id = ?;

-- name: ListProjects :many
SELECT * FROM projects ORDER BY id;

-- name: ProjectSlugTaken :one
SELECT EXISTS (SELECT 1 FROM projects WHERE slug = ?) AS taken;

-- name: ProjectNameTaken :one
-- name is COLLATE NOCASE, so the comparison is case-insensitive.
SELECT EXISTS (
    SELECT 1 FROM projects
    WHERE owner_id = sqlc.arg(owner_id) AND name = sqlc.arg(name) AND id <> sqlc.arg(exclude_id)
) AS taken;

-- name: RenameProject :exec
UPDATE projects SET name = sqlc.arg(name), slug = sqlc.arg(slug), updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id);

-- name: ReplaceProjectPathPrefix :exec
-- After a project directory rename: rewrite document paths that start with
-- old_prefix (e.g. "ideas/" or ".archive/ideas/").
UPDATE documents
SET path = sqlc.arg(new_prefix) || substr(path, length(CAST(sqlc.arg(old_prefix) AS TEXT)) + 1)
WHERE project_id = sqlc.arg(project_id)
  AND substr(path, 1, length(sqlc.arg(old_prefix))) = sqlc.arg(old_prefix);

-- name: DeleteProject :exec
DELETE FROM projects WHERE id = ?;

-- name: CountProjectContent :one
-- Everything that blocks deleting a project: documents (incl. archived) and attachments.
SELECT
    (SELECT COUNT(*) FROM documents d WHERE d.project_id = sqlc.arg(id)) +
    (SELECT COUNT(*) FROM attachments a WHERE a.project_id = sqlc.arg(id)) AS n;

-- name: FirstAdminID :one
-- Owner of projects found on disk by reconcile.
SELECT u.id FROM users u
JOIN user_roles ur ON ur.user_id = u.id AND ur.role_id = 1
ORDER BY u.id LIMIT 1;

-- name: SetProjectAppearance :exec
UPDATE projects SET icon = sqlc.arg(icon), color = sqlc.arg(color), updated_at = sqlc.arg(now) WHERE id = sqlc.arg(id);
