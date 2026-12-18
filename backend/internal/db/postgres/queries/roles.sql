-- Role lookups. Role/permission management queries (Phase 6) go in this file
-- or a sibling rbac file.

-- name: GetRoleByName :one
SELECT * FROM roles WHERE lower(name) = lower(sqlc.arg(name)::text);

-- name: ListRoles :many
SELECT * FROM roles ORDER BY builtin DESC, lower(name);

-- name: AddUserRole :exec
INSERT INTO user_roles (user_id, role_id) VALUES ($1, $2)
ON CONFLICT DO NOTHING;

-- name: ListUserRoleNames :many
SELECT r.name
FROM user_roles ur
JOIN roles r ON r.id = ur.role_id
WHERE ur.user_id = $1
ORDER BY lower(r.name);

-- name: CreateRole :one
INSERT INTO roles (name, description, builtin, created_at)
VALUES ($1, $2, FALSE, $3)
RETURNING *;

-- ---------------------------------------------------------------- Phase 6:
-- role management (admin only). Built-in roles (admin=1, user=2) can't be
-- renamed or deleted; the builtin = 0 guards make that hold even if a caller
-- forgets the check.

-- name: GetRole :one
SELECT * FROM roles WHERE id = $1;

-- name: ListRolesWithUserCount :many
SELECT r.id, r.name, r.description, r.builtin, r.created_at,
       (SELECT COUNT(*) FROM user_roles ur WHERE ur.role_id = r.id) AS user_count
FROM roles r
ORDER BY r.builtin DESC, lower(r.name);

-- name: RoleNameTaken :one
-- name is case-insensitive (lower(), like SQLite NOCASE).
SELECT EXISTS (SELECT 1 FROM roles WHERE lower(name) = lower(sqlc.arg(name)::text) AND id <> sqlc.arg(exclude_id)) AS taken;

-- name: UpdateRole :execrows
UPDATE roles SET name = sqlc.arg(name), description = sqlc.arg(description)
WHERE id = sqlc.arg(id) AND NOT builtin;

-- name: DeleteRole :execrows
DELETE FROM roles WHERE id = $1 AND NOT builtin;

-- name: ListUserRoleIDs :many
SELECT role_id FROM user_roles WHERE user_id = $1 ORDER BY role_id;

-- name: DeleteUserRoles :exec
DELETE FROM user_roles WHERE user_id = $1;

-- name: ListRoleBindings :many
-- Every role-project binding with the project's name and owner, for the
-- admin roles page. role_id = 0 means all roles.
SELECT cp.role_id, cp.project_id, cp.can_read, cp.can_write,
       c.name AS project_name,
       CAST(COALESCE(u.username, '') AS TEXT) AS owner_username
FROM project_permissions cp
JOIN projects c ON c.id = cp.project_id
LEFT JOIN users u ON u.id = c.owner_id
WHERE 0 = CAST(sqlc.arg(role_id) AS BIGINT) OR cp.role_id = sqlc.arg(role_id)
ORDER BY cp.role_id, lower(c.name), c.id;

-- name: UpsertProjectPermission :exec
-- The row itself grants view; can_read = can_write = 0 is view-only.
INSERT INTO project_permissions (role_id, project_id, can_read, can_write)
VALUES (sqlc.arg(role_id), sqlc.arg(project_id), sqlc.arg(can_read), sqlc.arg(can_write))
ON CONFLICT (role_id, project_id) DO UPDATE
SET can_read = excluded.can_read, can_write = excluded.can_write;

-- name: DeleteProjectPermission :execrows
DELETE FROM project_permissions WHERE role_id = $1 AND project_id = $2;

-- name: DeleteRoleCollectionPermissions :exec
-- A role's project binding went: its overrides on that project's collections
-- go with it (they only count through the binding).
DELETE FROM collection_permissions
WHERE role_id = sqlc.arg(role_id)
  AND collection_id IN (SELECT id FROM collections WHERE project_id = sqlc.arg(project_id));

-- name: ListProjectBindings :many
-- The role bindings of one project (index project_permissions_project_id),
-- by role name, for the permissions side panel.
SELECT pp.role_id, r.name AS role_name, pp.can_read, pp.can_write
FROM project_permissions pp
JOIN roles r ON r.id = pp.role_id
WHERE pp.project_id = sqlc.arg(project_id)
ORDER BY lower(r.name), r.id;

-- name: ListBindableRoles :many
-- Roles that may be bound to a project: every role but the built-in admin
-- (which already has full access), by name.
SELECT id, name FROM roles WHERE id <> 1 ORDER BY lower(name), id;

-- name: GetProjectPermission :one
SELECT * FROM project_permissions WHERE role_id = sqlc.arg(role_id) AND project_id = sqlc.arg(project_id);

-- name: ListCollectionOverrides :many
-- The overrides of one collection (index collection_permissions_collection_id),
-- by role name.
SELECT cp.role_id, r.name AS role_name, cp.can_read, cp.can_write
FROM collection_permissions cp
JOIN roles r ON r.id = cp.role_id
WHERE cp.collection_id = sqlc.arg(collection_id)
ORDER BY lower(r.name), r.id;

-- name: GetCollectionPermission :one
SELECT * FROM collection_permissions WHERE role_id = sqlc.arg(role_id) AND collection_id = sqlc.arg(collection_id);

-- name: UpsertCollectionPermission :exec
-- The row itself is view; can_read = can_write = 0 is a view-only override.
INSERT INTO collection_permissions (role_id, collection_id, can_read, can_write)
VALUES (sqlc.arg(role_id), sqlc.arg(collection_id), sqlc.arg(can_read), sqlc.arg(can_write))
ON CONFLICT (role_id, collection_id) DO UPDATE
SET can_read = excluded.can_read, can_write = excluded.can_write;

-- name: DeleteCollectionPermission :execrows
DELETE FROM collection_permissions WHERE role_id = sqlc.arg(role_id) AND collection_id = sqlc.arg(collection_id);

-- name: DeleteCollectionPermissions :exec
-- Every override of a collection (it moved to another project).
DELETE FROM collection_permissions WHERE collection_id = sqlc.arg(collection_id);

-- name: AddUserRoleFromSource :exec
-- The SSO group sync grants a role with source 'sso:<provider id>'; a role
-- the user already has keeps its source.
INSERT INTO user_roles (user_id, role_id, source) VALUES (sqlc.arg(user_id), sqlc.arg(role_id), sqlc.arg(source))
ON CONFLICT DO NOTHING;

-- name: GetUserRoleSource :one
SELECT source FROM user_roles WHERE user_id = sqlc.arg(user_id) AND role_id = sqlc.arg(role_id);

-- name: DeleteUserRoleFromSource :execrows
-- Removes a role only when the given source granted it.
DELETE FROM user_roles
WHERE user_id = sqlc.arg(user_id) AND role_id = sqlc.arg(role_id) AND source = sqlc.arg(source);
