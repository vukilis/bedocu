-- Documents: metadata of the Markdown files under notes/ and their versions.

-- name: GetDocument :one
-- dir: the directory relative to the project ([<collection>/][<folder>]).
SELECT d.*,
       CONCAT_WS('/', co.slug, NULLIF(d.folder, '')) AS dir,
       COALESCE(co.name, '') AS collection_name,
       COALESCE(cu.username, '') AS created_by_username,
       COALESCE(uu.username, '') AS updated_by_username
FROM documents d
LEFT JOIN collections co ON co.id = d.collection_id
LEFT JOIN users cu ON cu.id = d.created_by
LEFT JOIN users uu ON uu.id = d.updated_by
WHERE d.id = ?;

-- name: ListProjectDocuments :many
-- Active documents of a project, keyset-paginated by (title, id); title is
-- utf8mb4_uca1400_as_ci (the SQLite set sorts it COLLATE NOCASE).
-- after_id = 0 means the first page.
SELECT d.id, d.project_id, d.collection_id, d.folder,
       CONCAT_WS('/', co.slug, NULLIF(d.folder, '')) AS dir,
       d.title, d.slug, d.type, d.version, d.updated_at, d.updated_by,
       COALESCE(u.username, '') AS updated_by_username
FROM documents d
LEFT JOIN collections co ON co.id = d.collection_id
LEFT JOIN users u ON u.id = d.updated_by
WHERE d.project_id = sqlc.arg(project_id) AND d.archived_at IS NULL
  AND (0 = CAST(sqlc.arg(after_id) AS SIGNED)
       OR d.title > sqlc.arg(after_title)
       OR (d.title = sqlc.arg(after_title) AND d.id > sqlc.arg(after_id)))
ORDER BY d.title, d.id
LIMIT ?;

-- name: DocumentSlugTaken :one
-- collection_key: the collection id, 0 = the project root (index documents_location_slug).
SELECT EXISTS (
    SELECT 1 FROM documents
    WHERE project_id = sqlc.arg(project_id) AND IFNULL(collection_id, 0) = CAST(sqlc.arg(collection_key) AS SIGNED)
      AND folder = sqlc.arg(folder) AND slug = sqlc.arg(slug)
      AND archived_at IS NULL
) AS taken;

-- name: GetActiveDocumentBySlug :one
-- The active document at (project, collection, folder, slug), for backup
-- import. collection_key: the collection id, 0 = the project root.
SELECT id, title, type, version, content_hash, missing_at FROM documents
WHERE project_id = sqlc.arg(project_id) AND IFNULL(collection_id, 0) = CAST(sqlc.arg(collection_key) AS SIGNED)
  AND folder = sqlc.arg(folder) AND slug = sqlc.arg(slug)
  AND archived_at IS NULL;

-- name: DocumentPathTaken :one
SELECT EXISTS (SELECT 1 FROM documents WHERE path = ?) AS taken;

-- name: CreateDocument :execlastid
INSERT INTO documents (project_id, collection_id, folder, slug, title, type, path, created_by, updated_by, created_at, updated_at,
                       content_hash, version, file_size, file_mtime)
VALUES (sqlc.arg(project_id), sqlc.narg(collection_id), sqlc.arg(folder), sqlc.arg(slug), sqlc.arg(title), sqlc.arg(type), sqlc.arg(path), sqlc.arg(user_id), sqlc.arg(user_id),
        sqlc.arg(now), sqlc.arg(now), sqlc.arg(content_hash), 1, sqlc.arg(file_size), sqlc.arg(file_mtime));

-- name: UpdateDocument :execrows
-- Optimistic concurrency: only applies when the row is still at expected_version.
UPDATE documents
SET project_id = sqlc.arg(project_id), collection_id = sqlc.narg(collection_id), folder = sqlc.arg(folder), slug = sqlc.arg(slug), title = sqlc.arg(title), type = sqlc.arg(type), path = sqlc.arg(path),
    updated_by = sqlc.arg(user_id), updated_at = sqlc.arg(now), content_hash = sqlc.arg(content_hash),
    version = version + 1, file_size = sqlc.arg(file_size), file_mtime = sqlc.arg(file_mtime), missing_at = NULL
WHERE id = sqlc.arg(id) AND version = sqlc.arg(expected_version) AND archived_at IS NULL;

-- name: ArchiveDocument :execrows
UPDATE documents
SET path = sqlc.arg(path), updated_at = sqlc.arg(now), archived_at = CAST(sqlc.arg(now) AS SIGNED), updated_by = sqlc.arg(user_id)
WHERE id = sqlc.arg(id) AND archived_at IS NULL;

-- name: LatestDocumentVersion :one
SELECT content_hash, created_at FROM document_versions
WHERE document_id = ?
ORDER BY created_at DESC, id DESC
LIMIT 1;

-- name: CreateDocumentVersion :exec
-- project_id and dir: where the content was written (its attachment links
-- are relative to it); dir is relative to the project ([<collection>/][<folder>]).
INSERT INTO document_versions (document_id, version, title, content, content_hash, created_by, created_at, project_id, dir)
VALUES (sqlc.arg(document_id), sqlc.arg(version), sqlc.arg(title), sqlc.arg(content), sqlc.arg(content_hash),
        sqlc.arg(user_id), sqlc.arg(now), sqlc.arg(project_id), sqlc.arg(dir));

-- name: PruneDocumentVersions :execrows
-- Keep only the newest keep versions of a document.
DELETE FROM document_versions
WHERE document_versions.document_id = sqlc.arg(document_id)
  AND document_versions.id IN (
    SELECT k.id FROM (
      SELECT v.id, ROW_NUMBER() OVER (ORDER BY v.created_at DESC, v.id DESC) AS rn
      FROM document_versions v
      WHERE v.document_id = sqlc.arg(document_id)
    ) k
    WHERE k.rn > CAST(sqlc.arg(keep) AS SIGNED)
  );

-- name: SetDocumentMissing :exec
UPDATE documents SET missing_at = CAST(sqlc.arg(now) AS SIGNED) WHERE id = sqlc.arg(id) AND missing_at IS NULL;

-- name: SetDocumentFileStat :exec
-- File unchanged in content (or only touched): refresh the stat snapshot and clear missing_at.
UPDATE documents SET file_size = sqlc.arg(file_size), file_mtime = sqlc.arg(file_mtime), missing_at = NULL
WHERE id = sqlc.arg(id);

-- name: SetDocumentChangedOnDisk :exec
-- The file was edited outside bedocu: new hash, bump version so open editors
-- see a conflict instead of overwriting the outside edit.
UPDATE documents
SET content_hash = sqlc.arg(content_hash), file_size = sqlc.arg(file_size), file_mtime = sqlc.arg(file_mtime),
    updated_at = sqlc.arg(updated_at), version = version + 1, missing_at = NULL
WHERE id = sqlc.arg(id);

-- name: ListBackupDocuments :many
-- Active documents of a project whose file is present and that user_id can
-- read at their location (see_all = admin or owner: all), for the backup zip.
-- path is relative to the notes root (<project>/[<collection>/[<folder>/]]<doc>.md).
SELECT d.id, d.path, d.title, d.type FROM documents d
WHERE d.project_id = sqlc.arg(project_id) AND d.archived_at IS NULL AND d.missing_at IS NULL
  AND (1 = CAST(sqlc.arg(see_all) AS SIGNED) OR COALESCE((SELECT MAX(COALESCE(
        (SELECT CASE WHEN ov.can_write = 1 THEN 3 WHEN ov.can_read = 1 THEN 2 ELSE 1 END
         FROM collection_permissions ov WHERE ov.role_id = pp.role_id AND ov.collection_id = d.collection_id),
        CASE WHEN pp.can_write = 1 THEN 3 WHEN pp.can_read = 1 THEN 2 ELSE 1 END))
      FROM project_permissions pp JOIN user_roles ur ON ur.role_id = pp.role_id
      WHERE ur.user_id = sqlc.arg(user_id) AND pp.project_id = d.project_id), 0) >= 2)
ORDER BY d.path;

-- name: CountFolderDocuments :one
-- Active documents of a collection in folder (non-empty) or any folder below it.
SELECT COUNT(*) FROM documents
WHERE collection_id = sqlc.arg(collection_id) AND archived_at IS NULL
  AND (folder = sqlc.arg(folder)
       OR LEFT(folder, CHAR_LENGTH(SUBSTRING(sqlc.arg(folder), 1)) + 1) = CONCAT(sqlc.arg(folder), '/'));

-- name: RenameFolder :execrows
-- After a folder directory rename: move the active documents of a collection
-- in old_folder and below it to new_folder (same depth), rewrite their paths
-- (old_prefix/new_prefix: "<project>/<collection>/<folder>/") and bump their
-- version, so an open editor's stale save conflicts instead of moving the
-- note back. Archived documents keep their folder for restore.
UPDATE documents
SET folder  = CONCAT(SUBSTRING(sqlc.arg(new_folder), 1), SUBSTRING(folder, CHAR_LENGTH(SUBSTRING(sqlc.arg(old_folder), 1)) + 1)),
    path    = CONCAT(SUBSTRING(sqlc.arg(new_prefix), 1), SUBSTRING(path, CHAR_LENGTH(SUBSTRING(sqlc.arg(old_prefix), 1)) + 1)),
    version = version + 1
WHERE collection_id = sqlc.arg(collection_id) AND archived_at IS NULL
  AND (folder = sqlc.arg(old_folder)
       OR LEFT(folder, CHAR_LENGTH(SUBSTRING(sqlc.arg(old_folder), 1)) + 1) = CONCAT(sqlc.arg(old_folder), '/'))
  AND LEFT(path, CHAR_LENGTH(SUBSTRING(sqlc.arg(old_prefix), 1))) = sqlc.arg(old_prefix);

-- name: MoveFolderDocuments :execrows
-- After a folder directory move (MoveFolder): the active documents of
-- collection collection_id in old_folder and below it move to collection
-- to_collection_id of project project_id, folder new_folder (any depth), and
-- their paths are rewritten (old_prefix/new_prefix: "<project>/<collection>/<folder>/").
-- The version is bumped so an open editor's stale save conflicts. Archived
-- documents keep their folder for restore.
UPDATE documents
SET project_id    = sqlc.arg(project_id),
    collection_id = sqlc.arg(to_collection_id),
    folder        = CONCAT(SUBSTRING(sqlc.arg(new_folder), 1), SUBSTRING(folder, CHAR_LENGTH(SUBSTRING(sqlc.arg(old_folder), 1)) + 1)),
    path          = CONCAT(SUBSTRING(sqlc.arg(new_prefix), 1), SUBSTRING(path, CHAR_LENGTH(SUBSTRING(sqlc.arg(old_prefix), 1)) + 1)),
    version       = version + 1
WHERE collection_id = sqlc.arg(collection_id) AND archived_at IS NULL
  AND (folder = sqlc.arg(old_folder)
       OR LEFT(folder, CHAR_LENGTH(SUBSTRING(sqlc.arg(old_folder), 1)) + 1) = CONCAT(sqlc.arg(old_folder), '/'))
  AND LEFT(path, CHAR_LENGTH(SUBSTRING(sqlc.arg(old_prefix), 1))) = sqlc.arg(old_prefix);

-- name: ListRecentDocuments :many
-- Recent changes (v4.0.0): active notes in the projects the user can view
-- (visible set, permissions.sql), newest updated_at first (index
-- documents_updated). project_id 0 = every visible project.
SELECT d.id, d.type, d.project_id, c.name AS project_name, d.collection_id,
       COALESCE(co.name, '') AS collection_name, d.folder,
       CONCAT_WS('/', co.slug, NULLIF(d.folder, '')) AS dir,
       d.slug, d.title, d.updated_at, d.updated_by,
       COALESCE(u.username, '') AS updated_by_username
FROM documents d
JOIN projects c ON c.id = d.project_id
LEFT JOIN collections co ON co.id = d.collection_id
LEFT JOIN users u ON u.id = d.updated_by
WHERE d.archived_at IS NULL AND d.missing_at IS NULL
  AND (0 = CAST(sqlc.arg(project_id) AS SIGNED) OR d.project_id = sqlc.arg(project_id))
  AND (c.owner_id = sqlc.arg(user_id) OR 1 = CAST(sqlc.arg(is_admin) AS SIGNED) OR EXISTS (
        SELECT 1 FROM project_permissions pp
        JOIN user_roles ur ON ur.role_id = pp.role_id
        WHERE ur.user_id = sqlc.arg(user_id) AND pp.project_id = c.id
  ))
ORDER BY d.updated_at DESC, d.id DESC
LIMIT ?;
