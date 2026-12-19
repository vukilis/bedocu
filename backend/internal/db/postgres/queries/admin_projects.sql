-- Admin > Projects, Groups and the effective access check (v6.0.0).
-- Go callers go through internal/httpapi (admin only) and internal/rbac.

-- name: AdminProjectStats :many
-- Per project: collections, archived notes, attachments and the last change
-- (the newest note save, active or archived, or the update of the project itself).
SELECT p.id,
       (SELECT COUNT(*) FROM collections c WHERE c.project_id = p.id) AS collections_count,
       (SELECT COUNT(*) FROM documents d WHERE d.project_id = p.id AND d.archived_at IS NOT NULL) AS archived_count,
       (SELECT COUNT(*) FROM attachments a WHERE a.project_id = p.id) AS attachments_count,
       CAST(GREATEST(p.updated_at, COALESCE((SELECT MAX(d.updated_at) FROM documents d WHERE d.project_id = p.id), 0)) AS BIGINT) AS last_change_at
FROM projects p
ORDER BY p.id;

-- name: AdminListProjectUserACL :many
-- Every user entry on a project root, for the admin project list.
SELECT pa.project_id, u.id AS user_id, u.username, pa.can_read, pa.can_write, pa.can_manage
FROM project_acl pa
JOIN users u ON u.id = pa.user_id
ORDER BY pa.project_id, lower(u.username), u.id;

-- name: AdminListProjectGroupACL :many
-- Every group entry on a project root with the project name (admin
-- project and group lists).
SELECT pa.project_id, p.name AS project_name, g.id AS group_id, g.name AS group_name,
       pa.can_read, pa.can_write, pa.can_manage
FROM project_acl pa
JOIN groups g ON g.id = pa.group_id
JOIN projects p ON p.id = pa.project_id
ORDER BY pa.project_id, lower(g.name), g.id;

-- name: AdminAccessProjectGrants :many
-- The grants of one user on a project root, one row per subject (role, the user,
-- a group): kind r|u|g, level 1 view .. 4 manage.
SELECT CAST(pg.kind AS TEXT) AS kind, CAST(pg.subject_id AS BIGINT) AS subject_id, CAST(pg.lvl AS BIGINT) AS lvl
FROM acl_project_grants pg
WHERE pg.user_id = sqlc.arg(user_id) AND pg.project_id = sqlc.arg(project_id)
ORDER BY pg.kind, pg.subject_id;

-- name: AdminAccessCollectionGrants :many
-- The grants of one user on the collections of a project, one row per
-- (collection, subject). They count only through the project grant of
-- the same subject (resolved in Go).
SELECT CAST(cg.collection_id AS BIGINT) AS collection_id, CAST(cg.kind AS TEXT) AS kind,
       CAST(cg.subject_id AS BIGINT) AS subject_id, CAST(cg.lvl AS BIGINT) AS lvl
FROM acl_collection_grants cg
WHERE cg.user_id = sqlc.arg(user_id) AND cg.project_id = sqlc.arg(project_id)
ORDER BY cg.collection_id, cg.kind, cg.subject_id;
