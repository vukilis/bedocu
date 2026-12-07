-- RBAC: the visible / readable / writable category sets. These are the
-- canonical access predicates (see AGENTS.md "Permissions"); every list that
-- must be permission-filtered uses one of them on categories c, for a user U
-- with admin flag A:
--
--   visible:   A OR c.owner_id = U OR <a role of U has any binding on c>
--              (the category and its document titles: sidebar, doc lists)
--   readable:  A OR c.owner_id = U OR <a role of U grants can_read on c>
--              (document content: search, backup, archive, attachments)
--   writable:  A OR c.owner_id = U OR <a role of U grants can_write on c>
--   manage:    A OR c.owner_id = U
--
-- A category_permissions row is itself the view grant: can_read = 0 with
-- can_write = 0 is a view-only binding (titles, no content).
--
-- Go callers go through internal/rbac, never these queries directly.

-- name: CategoryAccess :one
-- Access flags of one category for one user (no row = category does not exist).
SELECT
    CAST(c.owner_id = sqlc.arg(user_id) AS INTEGER) AS owned,
    CAST(EXISTS (
        SELECT 1 FROM category_permissions cp
        JOIN user_roles ur ON ur.role_id = cp.role_id
        WHERE ur.user_id = sqlc.arg(user_id) AND cp.category_id = c.id
    ) AS INTEGER) AS role_view,
    CAST(EXISTS (
        SELECT 1 FROM category_permissions cp
        JOIN user_roles ur ON ur.role_id = cp.role_id
        WHERE ur.user_id = sqlc.arg(user_id) AND cp.category_id = c.id AND cp.can_read = 1
    ) AS INTEGER) AS role_read,
    CAST(EXISTS (
        SELECT 1 FROM category_permissions cp
        JOIN user_roles ur ON ur.role_id = cp.role_id
        WHERE ur.user_id = sqlc.arg(user_id) AND cp.category_id = c.id AND cp.can_write = 1
    ) AS INTEGER) AS role_write
FROM categories c
WHERE c.id = sqlc.arg(category_id);

-- name: ListVisibleCategories :many
-- The visible set (owned + any role binding; admin: all) with the
-- per-category flags the sidebar needs. only_id (0 = all) restricts it to one
-- category. Sorted owned first, then by name (NOCASE column collation).
SELECT
    c.id, c.name, c.slug, c.owner_id,
    CAST(COALESCE(u.username, '') AS TEXT) AS owner_username,
    CAST(c.owner_id = sqlc.arg(user_id) AS INTEGER) AS owned,
    CAST(EXISTS (
        SELECT 1 FROM category_permissions cp
        JOIN user_roles ur ON ur.role_id = cp.role_id
        WHERE ur.user_id = sqlc.arg(user_id) AND cp.category_id = c.id
    ) AS INTEGER) AS role_view,
    CAST(c.owner_id = sqlc.arg(user_id) OR 1 = CAST(sqlc.arg(is_admin) AS INTEGER) OR EXISTS (
        SELECT 1 FROM category_permissions cp
        JOIN user_roles ur ON ur.role_id = cp.role_id
        WHERE ur.user_id = sqlc.arg(user_id) AND cp.category_id = c.id AND cp.can_read = 1
    ) AS INTEGER) AS can_read,
    CAST(c.owner_id = sqlc.arg(user_id) OR 1 = CAST(sqlc.arg(is_admin) AS INTEGER) OR EXISTS (
        SELECT 1 FROM category_permissions cp
        JOIN user_roles ur ON ur.role_id = cp.role_id
        WHERE ur.user_id = sqlc.arg(user_id) AND cp.category_id = c.id AND cp.can_write = 1
    ) AS INTEGER) AS can_write,
    (SELECT COUNT(*) FROM documents d WHERE d.category_id = c.id AND d.archived_at IS NULL) AS document_count
FROM categories c
LEFT JOIN users u ON u.id = c.owner_id
WHERE (0 = CAST(sqlc.arg(only_id) AS INTEGER) OR c.id = sqlc.arg(only_id))
  AND (c.owner_id = sqlc.arg(user_id) OR 1 = CAST(sqlc.arg(is_admin) AS INTEGER) OR EXISTS (
        SELECT 1 FROM category_permissions cp
        JOIN user_roles ur ON ur.role_id = cp.role_id
        WHERE ur.user_id = sqlc.arg(user_id) AND cp.category_id = c.id
  ))
ORDER BY owned DESC, c.name, c.id;

-- name: ListReadableCategoryIDs :many
-- Just the ids of the readable set (content access; view-only bindings are
-- left out), for permission filters inside other queries (search).
SELECT c.id
FROM categories c
WHERE c.owner_id = sqlc.arg(user_id) OR 1 = CAST(sqlc.arg(is_admin) AS INTEGER) OR EXISTS (
        SELECT 1 FROM category_permissions cp
        JOIN user_roles ur ON ur.role_id = cp.role_id
        WHERE ur.user_id = sqlc.arg(user_id) AND cp.category_id = c.id AND cp.can_read = 1
  )
ORDER BY c.id;
