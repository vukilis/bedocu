-- Category ownership (Phase 6): admin transfer and the transfer of a deleted
-- user's categories to the first admin.

-- name: ListOwnedCategories :many
SELECT * FROM categories WHERE owner_id = ? ORDER BY id;

-- name: SetCategoryOwner :exec
UPDATE categories SET owner_id = sqlc.arg(owner_id), name = sqlc.arg(name), updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id);
