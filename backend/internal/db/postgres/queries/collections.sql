-- Collections: rows inside a project (migration 00016). A collection is the
-- directory notes/<project>/<collection>/; folders live inside it.
-- Access control is the project's (internal/rbac).

-- name: GetCollection :one
SELECT * FROM collections WHERE id = $1;

-- name: GetCollectionBySlug :one
SELECT * FROM collections WHERE project_id = sqlc.arg(project_id) AND slug = sqlc.arg(slug);

-- name: ListProjectCollections :many
-- A project's collections in display order (position, then name).
SELECT * FROM collections WHERE project_id = sqlc.arg(project_id)
ORDER BY position, lower(name), id;

-- name: CollectionSlugTaken :one
SELECT EXISTS (
    SELECT 1 FROM collections WHERE project_id = sqlc.arg(project_id) AND slug = sqlc.arg(slug)
) AS taken;

-- name: CollectionNameTaken :one
-- name is case-insensitive (lower(), like SQLite NOCASE).
SELECT EXISTS (
    SELECT 1 FROM collections
    WHERE project_id = sqlc.arg(project_id) AND lower(name) = lower(sqlc.arg(name)::text) AND id <> sqlc.arg(exclude_id)
) AS taken;

-- name: NextCollectionPosition :one
-- Position of a new collection: after the last one of the project.
SELECT CAST(COALESCE(MAX(position) + 1, 0) AS BIGINT) AS position FROM collections WHERE project_id = sqlc.arg(project_id);

-- name: CreateCollection :one
INSERT INTO collections (project_id, name, slug, icon, color, position, created_at, updated_at)
VALUES (sqlc.arg(project_id), sqlc.arg(name), sqlc.arg(slug), sqlc.arg(icon), sqlc.arg(color), sqlc.arg(position),
        sqlc.arg(now), sqlc.arg(now))
RETURNING *;

-- name: CountCollectionDocuments :one
-- Documents in a collection, archived ones included (a collection can only
-- be deleted when this is 0).
SELECT COUNT(*) FROM documents WHERE collection_id = sqlc.arg(collection_id);

-- name: RenameCollection :exec
UPDATE collections SET name = sqlc.arg(name), slug = sqlc.arg(slug), updated_at = sqlc.arg(now) WHERE id = sqlc.arg(id);

-- name: MoveCollection :exec
-- Runs before the documents follow (MoveCollectionDocuments): the location
-- trigger checks a note against its collection's project.
UPDATE collections
SET project_id = sqlc.arg(project_id), slug = sqlc.arg(slug), position = sqlc.arg(position), updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id);

-- name: DeleteCollection :exec
DELETE FROM collections WHERE id = sqlc.arg(id);

-- name: ListCollectionDocuments :many
-- Every note of a collection, archived ones included (a move rewrites their
-- links and copies their attachments).
SELECT id, path, folder, archived_at, missing_at FROM documents
WHERE collection_id = sqlc.arg(collection_id)
ORDER BY id;

-- name: ReplaceCollectionPathPrefix :exec
-- After a collection directory rename: rewrite the paths of its notes under
-- old_prefix ("<project>/<collection>/" or ".archive/<project>/<collection>/").
-- No version bump (a stale editor's save writes to the new path anyway).
UPDATE documents
SET path = sqlc.arg(new_prefix) || substr(path, length(CAST(sqlc.arg(old_prefix) AS TEXT)) + 1)
WHERE collection_id = sqlc.arg(collection_id)
  AND substr(path, 1, length(CAST(sqlc.arg(old_prefix) AS TEXT))) = sqlc.arg(old_prefix);

-- name: MoveCollectionDocuments :exec
-- After MoveCollection: the notes under old_prefix follow their collection
-- to project_id and new_prefix. Active notes get a version bump, so an open
-- editor's stale save conflicts.
UPDATE documents
SET project_id = sqlc.arg(project_id),
    path       = sqlc.arg(new_prefix) || substr(path, length(CAST(sqlc.arg(old_prefix) AS TEXT)) + 1),
    version    = version + (archived_at IS NULL)::integer
WHERE collection_id = sqlc.arg(collection_id)
  AND substr(path, 1, length(CAST(sqlc.arg(old_prefix) AS TEXT))) = sqlc.arg(old_prefix);

-- name: CollectionPathPrefixTaken :one
-- Whether any note (active or archived) has a path below prefix.
SELECT EXISTS (
    SELECT 1 FROM documents
    WHERE path >= sqlc.arg(prefix) AND path < sqlc.arg(prefix_end)
) AS taken;

-- name: SetCollectionAppearance :exec
UPDATE collections SET icon = sqlc.arg(icon), color = sqlc.arg(color), updated_at = sqlc.arg(now) WHERE id = sqlc.arg(id);
