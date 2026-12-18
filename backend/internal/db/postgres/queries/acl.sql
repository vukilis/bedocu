-- Groups and ACL entries for users and groups (v5.1.0, migration 00013); same as the SQLite queries/acl.sql.
-- Go callers go through internal/rbac.

-- name: ListGroups :many
-- Every group with its member count, by name (NOCASE column collation).
SELECT g.id, g.name, g.created_at, g.updated_at,
       (SELECT COUNT(*) FROM group_members gm WHERE gm.group_id = g.id) AS member_count
FROM groups g
ORDER BY lower(g.name), g.id;

-- name: GetGroup :one
SELECT * FROM groups WHERE id = sqlc.arg(id);

-- name: GetGroupByName :one
-- Case-insensitive (lower(), like SQLite NOCASE).
SELECT * FROM groups WHERE lower(name) = lower(sqlc.arg(name)::text);

-- name: GroupNameTaken :one
SELECT EXISTS (SELECT 1 FROM groups WHERE lower(name) = lower(sqlc.arg(name)::text) AND id <> sqlc.arg(exclude_id)) AS taken;

-- name: CreateGroup :exec
INSERT INTO groups (name, created_at, updated_at) VALUES (sqlc.arg(name), sqlc.arg(now)::bigint, sqlc.arg(now)::bigint);

-- name: RenameGroup :execrows
UPDATE groups SET name = sqlc.arg(name), updated_at = sqlc.arg(now) WHERE id = sqlc.arg(id);

-- name: DeleteGroup :execrows
DELETE FROM groups WHERE id = sqlc.arg(id);

-- name: ListGroupMembers :many
SELECT gm.user_id, u.username, u.display_name, gm.source, gm.created_at
FROM group_members gm
JOIN users u ON u.id = gm.user_id
WHERE gm.group_id = sqlc.arg(group_id)
ORDER BY u.username, u.id;

-- name: UpsertGroupMember :exec
-- An admin add: a membership the SSO sync made becomes manual (source '').
INSERT INTO group_members (group_id, user_id, source, created_at)
VALUES (sqlc.arg(group_id), sqlc.arg(user_id), sqlc.arg(source), sqlc.arg(created_at))
ON CONFLICT (group_id, user_id) DO UPDATE SET source = excluded.source;

-- name: GetGroupMember :one
SELECT source FROM group_members WHERE group_id = sqlc.arg(group_id) AND user_id = sqlc.arg(user_id);

-- name: DeleteGroupMember :execrows
DELETE FROM group_members WHERE group_id = sqlc.arg(group_id) AND user_id = sqlc.arg(user_id);

-- name: ListUserGroupMemberships :many
-- The groups of one user (index group_members_user_id), for the SSO group sync.
SELECT gm.group_id, g.name AS group_name, gm.source
FROM group_members gm
JOIN groups g ON g.id = gm.group_id
WHERE gm.user_id = sqlc.arg(user_id)
ORDER BY gm.group_id;

-- name: SearchDirectoryUsers :many
-- Active users whose username or display name contains q (case-insensitive).
SELECT id, username, display_name FROM users
WHERE disabled_at IS NULL
  AND (strpos(lower(username), lower(sqlc.arg(q)::text)) > 0 OR strpos(lower(display_name), lower(sqlc.arg(q)::text)) > 0)
ORDER BY username, id
LIMIT sqlc.arg(lim)::bigint;

-- name: SearchDirectoryGroups :many
SELECT id, name FROM groups
WHERE strpos(lower(name), lower(sqlc.arg(q)::text)) > 0
ORDER BY lower(name), id
LIMIT sqlc.arg(lim)::bigint;

-- ---------------------------------------------------------------- project ACL

-- name: ListProjectUserACL :many
SELECT u.id AS user_id, u.username, u.display_name, pa.can_read, pa.can_write, pa.can_manage
FROM project_acl pa
JOIN users u ON u.id = pa.user_id
WHERE pa.project_id = sqlc.arg(project_id)
ORDER BY u.username, u.id;

-- name: ListProjectGroupACL :many
SELECT g.id AS group_id, g.name AS group_name, pa.can_read, pa.can_write, pa.can_manage
FROM project_acl pa
JOIN groups g ON g.id = pa.group_id
WHERE pa.project_id = sqlc.arg(project_id)
ORDER BY lower(g.name), g.id;

-- name: GetProjectUserACL :one
SELECT can_read, can_write, can_manage FROM project_acl
WHERE project_id = sqlc.arg(project_id) AND user_id = sqlc.arg(user_id);

-- name: GetProjectGroupACL :one
SELECT can_read, can_write, can_manage FROM project_acl
WHERE project_id = sqlc.arg(project_id) AND group_id = sqlc.arg(group_id);

-- name: UpsertProjectUserACL :exec
INSERT INTO project_acl (project_id, user_id, can_read, can_write, can_manage)
VALUES (sqlc.arg(project_id), sqlc.arg(user_id), sqlc.arg(can_read), sqlc.arg(can_write), sqlc.arg(can_manage))
ON CONFLICT (project_id, user_id) DO UPDATE
SET can_read = excluded.can_read, can_write = excluded.can_write, can_manage = excluded.can_manage;

-- name: UpsertProjectGroupACL :exec
INSERT INTO project_acl (project_id, group_id, can_read, can_write, can_manage)
VALUES (sqlc.arg(project_id), sqlc.arg(group_id), sqlc.arg(can_read), sqlc.arg(can_write), sqlc.arg(can_manage))
ON CONFLICT (project_id, group_id) DO UPDATE
SET can_read = excluded.can_read, can_write = excluded.can_write, can_manage = excluded.can_manage;

-- name: DeleteProjectUserACL :execrows
DELETE FROM project_acl WHERE project_id = sqlc.arg(project_id) AND user_id = sqlc.arg(user_id);

-- name: DeleteProjectGroupACL :execrows
DELETE FROM project_acl WHERE project_id = sqlc.arg(project_id) AND group_id = sqlc.arg(group_id);

-- name: DeleteUserCollectionACLInProject :exec
-- A user's project entry went: its collection entries in that project go too.
DELETE FROM collection_acl
WHERE user_id = sqlc.arg(user_id)
  AND collection_id IN (SELECT id FROM collections WHERE project_id = sqlc.arg(project_id));

-- name: DeleteGroupCollectionACLInProject :exec
DELETE FROM collection_acl
WHERE group_id = sqlc.arg(group_id)
  AND collection_id IN (SELECT id FROM collections WHERE project_id = sqlc.arg(project_id));

-- ---------------------------------------------------------------- collection ACL

-- name: ListCollectionUserACL :many
SELECT u.id AS user_id, u.username, u.display_name, ca.can_read, ca.can_write, ca.can_manage
FROM collection_acl ca
JOIN users u ON u.id = ca.user_id
WHERE ca.collection_id = sqlc.arg(collection_id)
ORDER BY u.username, u.id;

-- name: ListCollectionGroupACL :many
SELECT g.id AS group_id, g.name AS group_name, ca.can_read, ca.can_write, ca.can_manage
FROM collection_acl ca
JOIN groups g ON g.id = ca.group_id
WHERE ca.collection_id = sqlc.arg(collection_id)
ORDER BY lower(g.name), g.id;

-- name: GetCollectionUserACL :one
SELECT can_read, can_write, can_manage FROM collection_acl
WHERE collection_id = sqlc.arg(collection_id) AND user_id = sqlc.arg(user_id);

-- name: GetCollectionGroupACL :one
SELECT can_read, can_write, can_manage FROM collection_acl
WHERE collection_id = sqlc.arg(collection_id) AND group_id = sqlc.arg(group_id);

-- name: UpsertCollectionUserACL :exec
INSERT INTO collection_acl (collection_id, user_id, can_read, can_write, can_manage)
VALUES (sqlc.arg(collection_id), sqlc.arg(user_id), sqlc.arg(can_read), sqlc.arg(can_write), sqlc.arg(can_manage))
ON CONFLICT (collection_id, user_id) DO UPDATE
SET can_read = excluded.can_read, can_write = excluded.can_write, can_manage = excluded.can_manage;

-- name: UpsertCollectionGroupACL :exec
INSERT INTO collection_acl (collection_id, group_id, can_read, can_write, can_manage)
VALUES (sqlc.arg(collection_id), sqlc.arg(group_id), sqlc.arg(can_read), sqlc.arg(can_write), sqlc.arg(can_manage))
ON CONFLICT (collection_id, group_id) DO UPDATE
SET can_read = excluded.can_read, can_write = excluded.can_write, can_manage = excluded.can_manage;

-- name: DeleteCollectionUserACL :execrows
DELETE FROM collection_acl WHERE collection_id = sqlc.arg(collection_id) AND user_id = sqlc.arg(user_id);

-- name: DeleteCollectionGroupACL :execrows
DELETE FROM collection_acl WHERE collection_id = sqlc.arg(collection_id) AND group_id = sqlc.arg(group_id);

-- name: DeleteCollectionACL :exec
-- Every user and group entry of a collection (it moved to another project).
DELETE FROM collection_acl WHERE collection_id = sqlc.arg(collection_id);
