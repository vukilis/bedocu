-- Role lookups. Role/permission management queries (Phase 6) go in this file
-- or a sibling rbac file.

-- name: GetRoleByName :one
SELECT * FROM roles WHERE name = ?;

-- name: ListRoles :many
SELECT * FROM roles ORDER BY builtin DESC, name;

-- name: AddUserRole :exec
INSERT INTO user_roles (user_id, role_id) VALUES (?, ?)
ON CONFLICT DO NOTHING;

-- name: ListUserRoleNames :many
SELECT r.name
FROM user_roles ur
JOIN roles r ON r.id = ur.role_id
WHERE ur.user_id = ?
ORDER BY r.name;

-- name: CreateRole :one
INSERT INTO roles (name, description, builtin, created_at)
VALUES (?, ?, 0, ?)
RETURNING *;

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
-- Every role-category binding with the category's name and owner, for the
-- admin roles page. role_id = 0 means all roles.
SELECT cp.role_id, cp.category_id, cp.can_read, cp.can_write,
       c.name AS category_name,
       CAST(COALESCE(u.username, '') AS TEXT) AS owner_username
FROM category_permissions cp
JOIN categories c ON c.id = cp.category_id
LEFT JOIN users u ON u.id = c.owner_id
WHERE 0 = CAST(sqlc.arg(role_id) AS INTEGER) OR cp.role_id = sqlc.arg(role_id)
ORDER BY cp.role_id, c.name, c.id;

-- name: UpsertCategoryPermission :exec
-- The row itself grants view; can_read = can_write = 0 is view-only.
INSERT INTO category_permissions (role_id, category_id, can_read, can_write)
VALUES (sqlc.arg(role_id), sqlc.arg(category_id), sqlc.arg(can_read), sqlc.arg(can_write))
ON CONFLICT (role_id, category_id) DO UPDATE
SET can_read = excluded.can_read, can_write = excluded.can_write;

-- name: DeleteCategoryPermission :execrows
DELETE FROM category_permissions WHERE role_id = ? AND category_id = ?;
