-- Templates (migration 00019): note templates whose bodies are the files
-- notes/_templates/<slug>.md (workspace, project_id NULL) and
-- notes/<project>/_templates/<slug>.md. Access control: internal/httpapi
-- (rbac) and the readable filter of ListTemplates.

-- name: GetTemplate :one
SELECT t.id, t.project_id, t.slug, t.name, t.type, t.created_by, t.updated_by, t.created_at, t.updated_at,
       CAST(COALESCE(p.name, '') AS TEXT) AS project_name,
       CAST(COALESCE(p.slug, '') AS TEXT) AS project_slug,
       CAST(COALESCE(cu.username, '') AS TEXT) AS created_by_username,
       CAST(COALESCE(uu.username, '') AS TEXT) AS updated_by_username
FROM templates t
LEFT JOIN projects p ON p.id = t.project_id
LEFT JOIN users cu ON cu.id = t.created_by
LEFT JOIN users uu ON uu.id = t.updated_by
WHERE t.id = $1;

-- name: ListTemplates :many
-- Workspace templates plus the templates of the projects user_id can read
-- (owned, admin, or a role with can_read), workspace ones first, then by
-- project name and template name. only_project (0 = all) narrows it to one
-- project's templates; with_workspace = 0 leaves the workspace ones out.
SELECT t.id, t.project_id, t.slug, t.name, t.type, t.created_by, t.updated_by, t.created_at, t.updated_at,
       CAST(COALESCE(p.name, '') AS TEXT) AS project_name,
       CAST(COALESCE(p.slug, '') AS TEXT) AS project_slug,
       CAST(COALESCE(cu.username, '') AS TEXT) AS created_by_username,
       CAST(COALESCE(uu.username, '') AS TEXT) AS updated_by_username
FROM templates t
LEFT JOIN projects p ON p.id = t.project_id
LEFT JOIN users cu ON cu.id = t.created_by
LEFT JOIN users uu ON uu.id = t.updated_by
WHERE (t.project_id IS NULL AND 1 = CAST(sqlc.arg(with_workspace) AS BIGINT))
   OR (t.project_id IS NOT NULL
       AND (0 = CAST(sqlc.arg(only_project) AS BIGINT) OR t.project_id = sqlc.arg(only_project))
       AND (p.owner_id = sqlc.arg(user_id) OR 1 = CAST(sqlc.arg(is_admin) AS BIGINT) OR EXISTS (
            SELECT 1 FROM project_permissions cp
            JOIN user_roles ur ON ur.role_id = cp.role_id
            WHERE ur.user_id = sqlc.arg(user_id) AND cp.project_id = t.project_id AND cp.can_read
       )))
ORDER BY t.project_id IS NOT NULL, project_name, lower(t.name), t.id;

-- name: ListAllTemplates :many
-- Every template with its file location (reconcile).
SELECT t.id, t.project_id, t.slug, CAST(COALESCE(p.slug, '') AS TEXT) AS project_slug
FROM templates t
LEFT JOIN projects p ON p.id = t.project_id
ORDER BY t.id;

-- name: TemplateSlugTaken :one
-- In the scope of project_id (0 = workspace).
SELECT EXISTS (
    SELECT 1 FROM templates
    WHERE COALESCE(project_id, 0) = CAST(sqlc.arg(project_id) AS BIGINT) AND slug = sqlc.arg(slug)
) AS taken;

-- name: TemplateNameTaken :one
-- name is case-insensitive (lower(), like SQLite NOCASE).
SELECT EXISTS (
    SELECT 1 FROM templates
    WHERE COALESCE(project_id, 0) = CAST(sqlc.arg(project_id) AS BIGINT) AND lower(name) = lower(sqlc.arg(name)::text)
      AND id <> sqlc.arg(exclude_id)
) AS taken;

-- name: CreateTemplate :one
INSERT INTO templates (project_id, slug, name, type, created_by, updated_by, created_at, updated_at)
VALUES (sqlc.narg(project_id), sqlc.arg(slug), sqlc.arg(name), sqlc.arg(type), sqlc.narg(user_id), sqlc.narg(user_id),
        sqlc.arg(now), sqlc.arg(now))
RETURNING id;

-- name: UpdateTemplate :exec
-- project_id NULL = workspace (a scope change moves the template).
UPDATE templates
SET project_id = sqlc.narg(project_id), slug = sqlc.arg(slug), name = sqlc.arg(name), type = sqlc.arg(type), updated_by = sqlc.narg(user_id),
    updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id);

-- name: DeleteTemplate :exec
DELETE FROM templates WHERE id = $1;

-- name: CountProjectTemplates :one
SELECT COUNT(*) FROM templates WHERE project_id = $1;
