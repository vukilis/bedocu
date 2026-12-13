-- Projects. Access checks live in permissions.sql / internal/rbac.

-- name: CreateProject :one
INSERT INTO projects (owner_id, name, slug, created_at, updated_at)
VALUES (sqlc.arg(owner_id), sqlc.arg(name), sqlc.arg(slug), sqlc.arg(now), sqlc.arg(now))
RETURNING *;

-- name: GetProject :one
SELECT * FROM projects WHERE id = $1;

-- name: ListProjects :many
SELECT * FROM projects ORDER BY id;

-- name: ProjectSlugTaken :one
SELECT EXISTS (SELECT 1 FROM projects WHERE slug = $1) AS taken;

-- name: ProjectNameTaken :one
-- name is case-insensitive (lower(), like SQLite NOCASE).
SELECT EXISTS (
    SELECT 1 FROM projects
    WHERE owner_id = sqlc.arg(owner_id) AND lower(name) = lower(sqlc.arg(name)::text) AND id <> sqlc.arg(exclude_id)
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
DELETE FROM projects WHERE id = $1;

-- name: CountProjectContent :one
-- Everything that blocks deleting a project: documents (incl. archived) and attachments.
SELECT CAST(
    (SELECT COUNT(*) FROM documents d WHERE d.project_id = sqlc.arg(id)) +
    (SELECT COUNT(*) FROM attachments a WHERE a.project_id = sqlc.arg(id)) AS BIGINT) AS n;

-- name: FirstAdminID :one
-- Owner of projects found on disk by reconcile.
SELECT u.id FROM users u
JOIN user_roles ur ON ur.user_id = u.id AND ur.role_id = 1
ORDER BY u.id LIMIT 1;

-- name: SetProjectAppearance :exec
UPDATE projects SET icon = sqlc.arg(icon), color = sqlc.arg(color), updated_at = sqlc.arg(now) WHERE id = sqlc.arg(id);
