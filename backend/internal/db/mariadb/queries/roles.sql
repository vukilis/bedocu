-- Role lookups. Role/permission management queries (Phase 6) go in this file
-- or a sibling rbac file.

-- name: GetRoleByName :one
SELECT * FROM roles WHERE name = ?;

-- name: ListRoles :many
SELECT * FROM roles ORDER BY builtin DESC, name;

-- name: AddUserRole :exec
INSERT INTO user_roles (user_id, role_id) VALUES (?, ?)
ON DUPLICATE KEY UPDATE user_id = user_id;

-- name: ListUserRoleNames :many
SELECT r.name
FROM user_roles ur
JOIN roles r ON r.id = ur.role_id
WHERE ur.user_id = ?
ORDER BY r.name;

-- name: CreateRoleExec :execlastid
-- MariaDB has no RETURNING here: the adapter's CreateRole reads the row back
-- with GetRole.
INSERT INTO roles (name, description, builtin, created_at)
VALUES (?, ?, 0, ?);

-- ---------------------------------------------------------------- Phase 6:
-- role management (admin only). Built-in roles (admin=1, user=2) can't be
-- renamed or deleted; the builtin = 0 guards make that hold even if a caller
-- forgets the check.

-- name: GetRole :one
SELECT * FROM roles WHERE id = ?;

-- name: ListRolesWithUserCount :many
SELECT r.id, r.name, r.description, r.builtin, r.created_at,
       (SELECT COUNT(*) FROM user_roles ur WHERE ur.role_id = r.id) AS user_count
FROM roles r
ORDER BY r.builtin DESC, r.name;

-- name: RoleNameTaken :one
-- name is COLLATE NOCASE, so the comparison is case-insensitive.
SELECT EXISTS (SELECT 1 FROM roles WHERE name = sqlc.arg(name) AND id <> sqlc.arg(exclude_id)) AS taken;

-- name: UpdateRole :execrows
UPDATE roles SET name = sqlc.arg(name), description = sqlc.arg(description)
WHERE id = sqlc.arg(id) AND builtin = 0;

-- name: DeleteRole :execrows
DELETE FROM roles WHERE id = ? AND builtin = 0;

-- name: ListUserRoleIDs :many
SELECT role_id FROM user_roles WHERE user_id = ? ORDER BY role_id;

-- name: DeleteUserRoles :exec
DELETE FROM user_roles WHERE user_id = ?;

-- name: ListRoleBindings :many
-- Every role-project binding with the project's name and owner, for the
-- admin roles page. role_id = 0 means all roles.
SELECT cp.role_id, cp.project_id, cp.can_read, cp.can_write,
       c.name AS project_name,
       COALESCE(u.username, '') AS owner_username
FROM project_permissions cp
JOIN projects c ON c.id = cp.project_id
LEFT JOIN users u ON u.id = c.owner_id
WHERE cp.role_id = COALESCE(NULLIF(CAST(sqlc.arg(role_id) AS SIGNED), 0), cp.role_id) -- role_id used once (sqlc mysql)
ORDER BY cp.role_id, c.name, c.id;

-- name: UpsertProjectPermission :exec
-- The row itself grants view; can_read = can_write = 0 is view-only.
INSERT INTO project_permissions (role_id, project_id, can_read, can_write)
VALUES (sqlc.arg(role_id), sqlc.arg(project_id), sqlc.arg(can_read), sqlc.arg(can_write))
ON DUPLICATE KEY UPDATE
can_read = VALUES(can_read), can_write = VALUES(can_write);

-- name: DeleteProjectPermission :execrows
DELETE FROM project_permissions WHERE role_id = ? AND project_id = ?;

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
ORDER BY r.name, r.id;

-- name: ListBindableRoles :many
-- Roles that may be bound to a project: every role but the built-in admin
-- (which already has full access), by name.
SELECT id, name FROM roles WHERE id <> 1 ORDER BY name, id;

-- name: GetProjectPermission :one
SELECT * FROM project_permissions WHERE role_id = sqlc.arg(role_id) AND project_id = sqlc.arg(project_id);

-- name: ListCollectionOverrides :many
-- The overrides of one collection (index collection_permissions_collection_id),
-- by role name.
SELECT cp.role_id, r.name AS role_name, cp.can_read, cp.can_write
FROM collection_permissions cp
JOIN roles r ON r.id = cp.role_id
WHERE cp.collection_id = sqlc.arg(collection_id)
ORDER BY r.name, r.id;

-- name: GetCollectionPermission :one
SELECT * FROM collection_permissions WHERE role_id = sqlc.arg(role_id) AND collection_id = sqlc.arg(collection_id);

-- name: UpsertCollectionPermission :exec
-- The row itself is view; can_read = can_write = 0 is a view-only override.
INSERT INTO collection_permissions (role_id, collection_id, can_read, can_write)
VALUES (sqlc.arg(role_id), sqlc.arg(collection_id), sqlc.arg(can_read), sqlc.arg(can_write))
ON DUPLICATE KEY UPDATE
can_read = VALUES(can_read), can_write = VALUES(can_write);

-- name: DeleteCollectionPermission :execrows
DELETE FROM collection_permissions WHERE role_id = sqlc.arg(role_id) AND collection_id = sqlc.arg(collection_id);

-- name: DeleteCollectionPermissions :exec
-- Every override of a collection (it moved to another project).
DELETE FROM collection_permissions WHERE collection_id = sqlc.arg(collection_id);

-- name: AddUserRoleFromSource :exec
-- The SSO group sync grants a role with source 'sso:<provider id>'; a role
-- the user already has keeps its source.
INSERT INTO user_roles (user_id, role_id, source) VALUES (sqlc.arg(user_id), sqlc.arg(role_id), sqlc.arg(source))
ON DUPLICATE KEY UPDATE user_id = user_id;

-- name: GetUserRoleSource :one
SELECT source FROM user_roles WHERE user_id = sqlc.arg(user_id) AND role_id = sqlc.arg(role_id);

-- name: DeleteUserRoleFromSource :execrows
-- Removes a role only when the given source granted it.
DELETE FROM user_roles
WHERE user_id = sqlc.arg(user_id) AND role_id = sqlc.arg(role_id) AND source = sqlc.arg(source);
