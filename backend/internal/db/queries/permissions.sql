-- RBAC: the visible / readable / writable sets. These are the canonical
-- access predicates (see AGENTS.md "Permissions"); every list that must be
-- permission-filtered uses one of them, for a user U with admin flag A.
--
-- Levels: 0 none, 1 view (the project and its document titles), 2 read
-- (content), 3 write. A project_permissions row is itself the view grant:
-- can_read = 0 with can_write = 0 is a view-only binding.
--
-- Effective level at a location (project P, collection C; C NULL = the
-- project root) - v2.4.0, migration 00021:
--
--   A OR P.owner_id = U  => 3
--   otherwise LVL(U, P, C) =
--     max over the roles R of U with a binding pp(R, P) of
--     (override cp(R, C) if C is set and it exists, else pp)
--
-- An override counts only through the project binding of its role (a role bound
-- only to a collection gives nothing). Folders inherit their collection.
-- ANY(U, P) is the highest role level at any location of P (root or any
-- collection), used where the rule says "at any location" (attachments, the
-- project candidate set of search and backup).
--
-- The lvl and any_lvl columns of ProjectAccess below are the canonical SQL
-- of LVL and ANY; every query that needs them repeats that fragment verbatim
-- (sqlc has no includes; internal/notes/search.go has the Go copy).
--
-- Visibility stays project-level: visible = A OR owner OR LVL(U, P, NULL) >= 1.
--
-- Go callers go through internal/rbac, never these queries directly.

-- name: ProjectAccess :one
-- Access of one user at one location of a project (collection_id 0 = the
-- root; no row = the project does not exist). lvl is the role level there,
-- any_lvl the highest role level anywhere in the project.
SELECT
    CAST(c.owner_id = sqlc.arg(user_id) AS INTEGER) AS owned,
    CAST(COALESCE((SELECT MAX(COALESCE(
        (SELECT CASE WHEN ov.can_write = 1 THEN 3 WHEN ov.can_read = 1 THEN 2 ELSE 1 END
         FROM collection_permissions ov WHERE ov.role_id = pp.role_id AND ov.collection_id = sqlc.arg(collection_id)),
        CASE WHEN pp.can_write = 1 THEN 3 WHEN pp.can_read = 1 THEN 2 ELSE 1 END))
      FROM project_permissions pp JOIN user_roles ur ON ur.role_id = pp.role_id
      WHERE ur.user_id = sqlc.arg(user_id) AND pp.project_id = c.id), 0) AS INTEGER) AS lvl,
    CAST(COALESCE((SELECT MAX(MAX(
        CASE WHEN pp.can_write = 1 THEN 3 WHEN pp.can_read = 1 THEN 2 ELSE 1 END,
        COALESCE((SELECT MAX(CASE WHEN ov.can_write = 1 THEN 3 WHEN ov.can_read = 1 THEN 2 ELSE 1 END)
                  FROM collection_permissions ov JOIN collections oc ON oc.id = ov.collection_id
                  WHERE ov.role_id = pp.role_id AND oc.project_id = pp.project_id), 0)))
      FROM project_permissions pp JOIN user_roles ur ON ur.role_id = pp.role_id
      WHERE ur.user_id = sqlc.arg(user_id) AND pp.project_id = c.id), 0) AS INTEGER) AS any_lvl
FROM projects c
WHERE c.id = sqlc.arg(project_id);

-- name: ListVisibleProjects :many
-- The visible set (owned + any role binding; admin: all) with the role
-- levels at the root (lvl) and anywhere in the project (any_lvl). only_id
-- (0 = all) restricts it to one project. Sorted owned first, then by name
-- (NOCASE column collation).
SELECT
    c.id, c.name, c.slug, c.owner_id, c.icon, c.color,
    CAST(COALESCE(u.username, '') AS TEXT) AS owner_username,
    CAST(c.owner_id = sqlc.arg(user_id) AS INTEGER) AS owned,
    CAST(COALESCE((SELECT MAX(CASE WHEN pp.can_write = 1 THEN 3 WHEN pp.can_read = 1 THEN 2 ELSE 1 END)
      FROM project_permissions pp JOIN user_roles ur ON ur.role_id = pp.role_id
      WHERE ur.user_id = sqlc.arg(user_id) AND pp.project_id = c.id), 0) AS INTEGER) AS lvl,
    CAST(COALESCE((SELECT MAX(MAX(
        CASE WHEN pp.can_write = 1 THEN 3 WHEN pp.can_read = 1 THEN 2 ELSE 1 END,
        COALESCE((SELECT MAX(CASE WHEN ov.can_write = 1 THEN 3 WHEN ov.can_read = 1 THEN 2 ELSE 1 END)
                  FROM collection_permissions ov JOIN collections oc ON oc.id = ov.collection_id
                  WHERE ov.role_id = pp.role_id AND oc.project_id = pp.project_id), 0)))
      FROM project_permissions pp JOIN user_roles ur ON ur.role_id = pp.role_id
      WHERE ur.user_id = sqlc.arg(user_id) AND pp.project_id = c.id), 0) AS INTEGER) AS any_lvl,
    (SELECT COUNT(*) FROM documents d WHERE d.project_id = c.id AND d.archived_at IS NULL) AS document_count
FROM projects c
LEFT JOIN users u ON u.id = c.owner_id
WHERE (0 = CAST(sqlc.arg(only_id) AS INTEGER) OR c.id = sqlc.arg(only_id))
  AND (c.owner_id = sqlc.arg(user_id) OR 1 = CAST(sqlc.arg(is_admin) AS INTEGER) OR EXISTS (
        SELECT 1 FROM project_permissions pp
        JOIN user_roles ur ON ur.role_id = pp.role_id
        WHERE ur.user_id = sqlc.arg(user_id) AND pp.project_id = c.id
  ))
ORDER BY owned DESC, c.name, c.id;

-- name: ListReadableProjectIDs :many
-- Ids of the projects where the user can read at least one location
-- (ANY >= 2): the candidate set of search; the per-note rule is applied by
-- the search query itself.
SELECT c.id
FROM projects c
WHERE c.owner_id = sqlc.arg(user_id) OR 1 = CAST(sqlc.arg(is_admin) AS INTEGER) OR COALESCE((SELECT MAX(MAX(
        CASE WHEN pp.can_write = 1 THEN 3 WHEN pp.can_read = 1 THEN 2 ELSE 1 END,
        COALESCE((SELECT MAX(CASE WHEN ov.can_write = 1 THEN 3 WHEN ov.can_read = 1 THEN 2 ELSE 1 END)
                  FROM collection_permissions ov JOIN collections oc ON oc.id = ov.collection_id
                  WHERE ov.role_id = pp.role_id AND oc.project_id = pp.project_id), 0)))
      FROM project_permissions pp JOIN user_roles ur ON ur.role_id = pp.role_id
      WHERE ur.user_id = sqlc.arg(user_id) AND pp.project_id = c.id), 0) >= 2
ORDER BY c.id;

-- name: ListCollectionAccess :many
-- A project's collections (display order) with the user's effective level
-- in each (admin or owner: 3).
SELECT sqlc.embed(co),
    CAST(CASE WHEN 1 = CAST(sqlc.arg(is_admin) AS INTEGER) OR p.owner_id = sqlc.arg(user_id) THEN 3
         ELSE COALESCE((SELECT MAX(COALESCE(
            (SELECT CASE WHEN ov.can_write = 1 THEN 3 WHEN ov.can_read = 1 THEN 2 ELSE 1 END
             FROM collection_permissions ov WHERE ov.role_id = pp.role_id AND ov.collection_id = co.id),
            CASE WHEN pp.can_write = 1 THEN 3 WHEN pp.can_read = 1 THEN 2 ELSE 1 END))
          FROM project_permissions pp JOIN user_roles ur ON ur.role_id = pp.role_id
          WHERE ur.user_id = sqlc.arg(user_id) AND pp.project_id = co.project_id), 0) END AS INTEGER) AS lvl
FROM collections co
JOIN projects p ON p.id = co.project_id
WHERE co.project_id = sqlc.arg(project_id)
ORDER BY co.position, co.name, co.id;
