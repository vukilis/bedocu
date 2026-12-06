-- Categories. Access checks live in permissions.sql / internal/rbac.

-- name: CreateCategory :one
INSERT INTO categories (owner_id, name, slug, created_at, updated_at)
VALUES (sqlc.arg(owner_id), sqlc.arg(name), sqlc.arg(slug), sqlc.arg(now), sqlc.arg(now))
RETURNING *;

-- name: GetCategory :one
SELECT * FROM categories WHERE id = ?;

-- name: ListCategories :many
SELECT * FROM categories ORDER BY id;

-- name: CategorySlugTaken :one
SELECT EXISTS (SELECT 1 FROM categories WHERE slug = ?) AS taken;

-- name: CategoryNameTaken :one
-- name is COLLATE NOCASE, so the comparison is case-insensitive.
SELECT EXISTS (
    SELECT 1 FROM categories
    WHERE owner_id = sqlc.arg(owner_id) AND name = sqlc.arg(name) AND id <> sqlc.arg(exclude_id)
) AS taken;

-- name: RenameCategory :exec
UPDATE categories SET name = sqlc.arg(name), slug = sqlc.arg(slug), updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id);

-- name: ReplaceCategoryPathPrefix :exec
-- After a category directory rename: rewrite document paths that start with
-- old_prefix (e.g. "ideas/" or ".archive/ideas/").
UPDATE documents
SET path = sqlc.arg(new_prefix) || substr(path, length(CAST(sqlc.arg(old_prefix) AS TEXT)) + 1)
WHERE category_id = sqlc.arg(category_id)
  AND substr(path, 1, length(sqlc.arg(old_prefix))) = sqlc.arg(old_prefix);

-- name: DeleteCategory :exec
DELETE FROM categories WHERE id = ?;

-- name: CountCategoryContent :one
-- Everything that blocks deleting a category: documents (incl. archived) and attachments.
SELECT
    (SELECT COUNT(*) FROM documents d WHERE d.category_id = sqlc.arg(id)) +
    (SELECT COUNT(*) FROM attachments a WHERE a.category_id = sqlc.arg(id)) AS n;

-- name: FirstAdminID :one
-- Owner of categories found on disk by reconcile.
SELECT u.id FROM users u
JOIN user_roles ur ON ur.user_id = u.id AND ur.role_id = 1
ORDER BY u.id LIMIT 1;
