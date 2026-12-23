-- RBAC: the visible / readable / writable sets. These are the canonical
-- access predicates (see AGENTS.md "Permissions"); every list that must be
-- permission-filtered uses one of them, for a user U with admin flag A.
--
-- Levels: 0 none, 1 view (the project and its document titles), 2 read
-- (content), 3 write, 4 manage (write + the location's permissions and
-- appearance). A binding or ACL row is itself the view grant.
--
-- Subjects (v5.1.0, migration 00033 / 00013): a user's roles, the user
-- itself and the user's groups. The views acl_project_grants and
-- acl_collection_grants hold one row per (user, location, subject kind,
-- subject id) with its level; role rows never reach 4.
--
-- Effective level at a location (project P, collection C; C NULL = the
-- project root):
--
--   A OR P.owner_id = U  => 4 (and Go adds owner-only rights)
--   otherwise LVL(U, P, C) =
--     max over the subjects S of U with a project grant pg(S, P) of
--     (collection grant cg(S, C) if C is set and it exists, else pg)
--
-- A collection grant counts only through the project grant of the same
-- subject (a subject granted only on a collection gets nothing). Folders
-- inherit their collection. ANY(U, P) is the highest level at any location
-- of P (root or any collection), used where the rule says "at any location"
-- (attachments, the project candidate set of search and backup).
--
-- The lvl and any_lvl columns of ProjectAccess below are the canonical SQL
-- of LVL and ANY; every query that needs them repeats that fragment verbatim
-- (sqlc has no includes; internal/notes/search.go has the Go copy). Levels
-- >= 3 mean write, >= 2 read.
--
-- Visibility stays project-level: visible = A OR owner OR LVL(U, P, NULL) >= 1.
--
-- Go callers go through internal/rbac, never these queries directly.

-- name: ProjectAccess :one
-- Access of one user at one location of a project (collection_id 0 = the
-- root; no row = the project does not exist). lvl is the role level there,
-- any_lvl the highest role level anywhere in the project.
SELECT
    CAST(CAST(c.owner_id = sqlc.arg(user_id) AS INTEGER) AS BIGINT) AS owned,
    CAST(COALESCE((SELECT MAX(COALESCE(
            (SELECT cg.lvl FROM acl_collection_grants cg
             WHERE cg.user_id = pg.user_id AND cg.kind = pg.kind AND cg.subject_id = pg.subject_id
               AND cg.collection_id = sqlc.arg(collection_id)),
            pg.lvl))
          FROM acl_project_grants pg
          WHERE pg.user_id = sqlc.arg(user_id) AND pg.project_id = c.id), 0) AS BIGINT) AS lvl,
    CAST(COALESCE((SELECT MAX(GREATEST(pg.lvl,
            COALESCE((SELECT MAX(cg.lvl) FROM acl_collection_grants cg
                      WHERE cg.user_id = pg.user_id AND cg.kind = pg.kind AND cg.subject_id = pg.subject_id
                        AND cg.project_id = pg.project_id), 0)))
          FROM acl_project_grants pg
          WHERE pg.user_id = sqlc.arg(user_id) AND pg.project_id = c.id), 0) AS BIGINT) AS any_lvl
FROM projects c
WHERE c.id = sqlc.arg(project_id);

-- name: ListVisibleProjects :many
-- The visible set (owned + any grant; admin: all) with the
-- levels at the root (lvl) and anywhere in the project (any_lvl). only_id
-- (0 = all) restricts it to one project. Sorted owned first, then by name
-- (lower(), like SQLite NOCASE).
SELECT
    c.id, c.name, c.slug, c.owner_id, c.icon, c.color,
    CAST(COALESCE(u.username, '') AS TEXT) AS owner_username,
    CAST(CAST(c.owner_id = sqlc.arg(user_id) AS INTEGER) AS BIGINT) AS owned,
    CAST(COALESCE((SELECT MAX(pg.lvl) FROM acl_project_grants pg
      WHERE pg.user_id = sqlc.arg(user_id) AND pg.project_id = c.id), 0) AS BIGINT) AS lvl,
    CAST(COALESCE((SELECT MAX(GREATEST(pg.lvl,
            COALESCE((SELECT MAX(cg.lvl) FROM acl_collection_grants cg
                      WHERE cg.user_id = pg.user_id AND cg.kind = pg.kind AND cg.subject_id = pg.subject_id
                        AND cg.project_id = pg.project_id), 0)))
          FROM acl_project_grants pg
          WHERE pg.user_id = sqlc.arg(user_id) AND pg.project_id = c.id), 0) AS BIGINT) AS any_lvl,
    (SELECT COUNT(*) FROM documents d WHERE d.project_id = c.id AND d.archived_at IS NULL) AS document_count
FROM projects c
LEFT JOIN users u ON u.id = c.owner_id
WHERE (0 = CAST(sqlc.arg(only_id) AS BIGINT) OR c.id = sqlc.arg(only_id))
  AND (c.owner_id = sqlc.arg(user_id) OR 1 = CAST(sqlc.arg(is_admin) AS BIGINT) OR EXISTS (
        SELECT 1 FROM acl_project_grants pg
        WHERE pg.user_id = sqlc.arg(user_id) AND pg.project_id = c.id
  ))
ORDER BY owned DESC, lower(c.name), c.id;

-- name: ListReadableProjectIDs :many
-- Ids of the projects where the user can read at least one location
-- (ANY >= 2): the candidate set of search; the per-note rule is applied by
-- the search query itself.
SELECT c.id
FROM projects c
WHERE c.owner_id = sqlc.arg(user_id) OR 1 = CAST(sqlc.arg(is_admin) AS BIGINT) OR COALESCE((SELECT MAX(GREATEST(pg.lvl,
            COALESCE((SELECT MAX(cg.lvl) FROM acl_collection_grants cg
                      WHERE cg.user_id = pg.user_id AND cg.kind = pg.kind AND cg.subject_id = pg.subject_id
                        AND cg.project_id = pg.project_id), 0)))
          FROM acl_project_grants pg
          WHERE pg.user_id = sqlc.arg(user_id) AND pg.project_id = c.id), 0) >= 2
ORDER BY c.id;

-- name: ListCollectionAccess :many
-- A project's collections (display order) with the user's effective level
-- in each (admin or owner: 4).
SELECT sqlc.embed(co),
    CAST(CASE WHEN 1 = CAST(sqlc.arg(is_admin) AS BIGINT) OR p.owner_id = sqlc.arg(user_id) THEN 4
         ELSE COALESCE((SELECT MAX(COALESCE(
            (SELECT cg.lvl FROM acl_collection_grants cg
             WHERE cg.user_id = pg.user_id AND cg.kind = pg.kind AND cg.subject_id = pg.subject_id
               AND cg.collection_id = co.id),
            pg.lvl))
          FROM acl_project_grants pg
          WHERE pg.user_id = sqlc.arg(user_id) AND pg.project_id = co.project_id), 0) END AS BIGINT) AS lvl
FROM collections co
JOIN projects p ON p.id = co.project_id
WHERE co.project_id = sqlc.arg(project_id)
ORDER BY co.position, lower(co.name), co.id;

-- name: CountSharedReadableProjects :one
-- Projects that both the (non-admin) viewer and the active user target_id
-- can read somewhere (ANY >= 2): the viewer may see the target's avatar when
-- there is one. The target's side is the rule of ListProjectReaders.
SELECT COUNT(*)
FROM projects c, users t
WHERE t.id = sqlc.arg(target_id) AND t.disabled_at IS NULL
  AND (c.owner_id = sqlc.arg(viewer_id) OR COALESCE((SELECT MAX(GREATEST(pg.lvl,
            COALESCE((SELECT MAX(cg.lvl) FROM acl_collection_grants cg
                      WHERE cg.user_id = pg.user_id AND cg.kind = pg.kind AND cg.subject_id = pg.subject_id
                        AND cg.project_id = pg.project_id), 0)))
          FROM acl_project_grants pg
          WHERE pg.user_id = sqlc.arg(viewer_id) AND pg.project_id = c.id), 0) >= 2)
  AND (c.owner_id = t.id
       OR EXISTS (SELECT 1 FROM user_roles ur WHERE ur.user_id = t.id AND ur.role_id = 1)
       OR COALESCE((SELECT MAX(GREATEST(pg.lvl,
            COALESCE((SELECT MAX(cg.lvl) FROM acl_collection_grants cg
                      WHERE cg.user_id = pg.user_id AND cg.kind = pg.kind AND cg.subject_id = pg.subject_id
                        AND cg.project_id = pg.project_id), 0)))
          FROM acl_project_grants pg
          WHERE pg.user_id = t.id AND pg.project_id = c.id), 0) >= 2);
