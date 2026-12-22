-- Documents: metadata of the Markdown files under notes/ and their versions.

-- name: GetDocument :one
-- dir: the directory relative to the project ([<collection>/][<folder>]).
SELECT d.*,
       CAST(btrim(COALESCE(co.slug, '') || '/' || d.folder, '/') AS TEXT) AS dir,
       CAST(COALESCE(co.name, '') AS TEXT) AS collection_name,
       CAST(COALESCE(cu.username, '') AS TEXT) AS created_by_username,
       CAST(COALESCE(uu.username, '') AS TEXT) AS updated_by_username
FROM documents d
LEFT JOIN collections co ON co.id = d.collection_id
LEFT JOIN users cu ON cu.id = d.created_by
LEFT JOIN users uu ON uu.id = d.updated_by
WHERE d.id = $1;

-- name: ListProjectDocuments :many
-- Active documents of a project, keyset-paginated by (lower(title), id).
-- after_id = 0 means the first page.
SELECT d.id, d.project_id, d.collection_id, d.folder,
       CAST(btrim(COALESCE(co.slug, '') || '/' || d.folder, '/') AS TEXT) AS dir,
       d.title, d.slug, d.type, d.version, d.updated_at, d.updated_by,
       CAST(COALESCE(u.username, '') AS TEXT) AS updated_by_username
FROM documents d
LEFT JOIN collections co ON co.id = d.collection_id
LEFT JOIN users u ON u.id = d.updated_by
WHERE d.project_id = sqlc.arg(project_id) AND d.archived_at IS NULL
  AND (0 = CAST(sqlc.arg(after_id) AS BIGINT)
       OR lower(d.title) > lower(sqlc.arg(after_title)::text)
       OR (lower(d.title) = lower(sqlc.arg(after_title)::text) AND d.id > sqlc.arg(after_id)))
ORDER BY lower(d.title), d.id
LIMIT sqlc.arg(lim)::bigint;

-- name: DocumentSlugTaken :one
-- collection_key: the collection id, 0 = the project root (index documents_location_slug).
SELECT EXISTS (
    SELECT 1 FROM documents
    WHERE project_id = sqlc.arg(project_id) AND COALESCE(collection_id, 0) = CAST(sqlc.arg(collection_key) AS BIGINT)
      AND folder = sqlc.arg(folder) AND slug = sqlc.arg(slug)
      AND archived_at IS NULL
) AS taken;

-- name: GetActiveDocumentBySlug :one
-- The active document at (project, collection, folder, slug), for backup
-- import. collection_key: the collection id, 0 = the project root.
SELECT id, title, type, version, content_hash, missing_at FROM documents
WHERE project_id = sqlc.arg(project_id) AND COALESCE(collection_id, 0) = CAST(sqlc.arg(collection_key) AS BIGINT)
  AND folder = sqlc.arg(folder) AND slug = sqlc.arg(slug)
  AND archived_at IS NULL;

-- name: DocumentPathTaken :one
SELECT EXISTS (SELECT 1 FROM documents WHERE path = $1) AS taken;

-- name: CreateDocument :one
INSERT INTO documents (project_id, collection_id, folder, slug, title, type, path, created_by, updated_by, created_at, updated_at,
                       content_hash, version, file_size, file_mtime)
VALUES (sqlc.arg(project_id), sqlc.narg(collection_id), sqlc.arg(folder), sqlc.arg(slug), sqlc.arg(title), sqlc.arg(type), sqlc.arg(path), sqlc.arg(user_id), sqlc.arg(user_id),
        sqlc.arg(now), sqlc.arg(now), sqlc.arg(content_hash), 1, sqlc.arg(file_size), sqlc.arg(file_mtime))
RETURNING id;

-- name: UpdateDocument :execrows
-- Optimistic concurrency: only applies when the row is still at expected_version.
UPDATE documents
SET project_id = sqlc.arg(project_id), collection_id = sqlc.narg(collection_id), folder = sqlc.arg(folder), slug = sqlc.arg(slug), title = sqlc.arg(title), type = sqlc.arg(type), path = sqlc.arg(path),
    updated_by = sqlc.arg(user_id), updated_at = sqlc.arg(now), content_hash = sqlc.arg(content_hash),
    version = version + 1, file_size = sqlc.arg(file_size), file_mtime = sqlc.arg(file_mtime), missing_at = NULL,
    external_edit_at = NULL
WHERE id = sqlc.arg(id) AND version = sqlc.arg(expected_version) AND archived_at IS NULL;

-- name: ArchiveDocument :execrows
UPDATE documents
SET path = sqlc.arg(path), updated_at = sqlc.arg(now), archived_at = sqlc.arg(now), updated_by = sqlc.arg(user_id)
WHERE id = sqlc.arg(id) AND archived_at IS NULL;

-- name: LatestDocumentVersion :one
SELECT content_hash, created_at FROM document_versions
WHERE document_id = $1
ORDER BY created_at DESC, id DESC
LIMIT 1;

-- name: CreateDocumentVersion :exec
-- project_id and dir: where the content was written (its attachment links
-- are relative to it); dir is relative to the project ([<collection>/][<folder>]).
-- type: the note's type then; external_edit_at: set on the first version
-- saved after an edit outside bedocu (the note's external_edit_at).
INSERT INTO document_versions (document_id, version, title, content, content_hash, created_by, created_at, project_id, dir, type, external_edit_at)
VALUES (sqlc.arg(document_id), sqlc.arg(version), sqlc.arg(title), sqlc.arg(content), sqlc.arg(content_hash),
        sqlc.arg(user_id), sqlc.arg(now), sqlc.arg(project_id), sqlc.arg(dir), sqlc.arg(type), sqlc.narg(external_edit_at));

-- name: PruneDocumentVersions :execrows
-- Keep only the newest keep versions of a document.
DELETE FROM document_versions
WHERE document_versions.document_id = sqlc.arg(document_id)
  AND document_versions.id NOT IN (
    SELECT v.id FROM document_versions v
    WHERE v.document_id = sqlc.arg(document_id)
    ORDER BY v.created_at DESC, v.id DESC
    LIMIT sqlc.arg(keep)::bigint
  );

-- name: SetDocumentMissing :exec
UPDATE documents SET missing_at = CAST(sqlc.arg(now) AS BIGINT) WHERE id = sqlc.arg(id) AND missing_at IS NULL;

-- name: SetDocumentFileStat :exec
-- File unchanged in content (or only touched): refresh the stat snapshot and clear missing_at.
UPDATE documents SET file_size = sqlc.arg(file_size), file_mtime = sqlc.arg(file_mtime), missing_at = NULL
WHERE id = sqlc.arg(id);

-- name: SetDocumentChangedOnDisk :exec
-- The file was edited outside bedocu: new hash, bump version so open editors
-- see a conflict instead of overwriting the outside edit; external_edit_at
-- marks it until the next save from the app (UpdateDocument clears it).
UPDATE documents
SET content_hash = sqlc.arg(content_hash), file_size = sqlc.arg(file_size), file_mtime = sqlc.arg(file_mtime),
    updated_at = sqlc.arg(updated_at), version = version + 1, missing_at = NULL,
    external_edit_at = sqlc.arg(external_edit_at)
WHERE id = sqlc.arg(id);

-- name: ListBackupDocuments :many
-- Active documents of a project whose file is present and that user_id can
-- read at their location (see_all = admin or owner: all), for the backup zip.
-- path is relative to the notes root (<project>/[<collection>/[<folder>/]]<doc>.md).
SELECT d.id, d.path, d.title, d.type FROM documents d
WHERE d.project_id = sqlc.arg(project_id) AND d.archived_at IS NULL AND d.missing_at IS NULL
  AND (1 = CAST(sqlc.arg(see_all) AS BIGINT) OR COALESCE((SELECT MAX(COALESCE(
            (SELECT cg.lvl FROM acl_collection_grants cg
             WHERE cg.user_id = pg.user_id AND cg.kind = pg.kind AND cg.subject_id = pg.subject_id
               AND cg.collection_id = d.collection_id),
            pg.lvl))
          FROM acl_project_grants pg
          WHERE pg.user_id = sqlc.arg(user_id) AND pg.project_id = d.project_id), 0) >= 2)
ORDER BY d.path;

-- name: CountFolderDocuments :one
-- Active documents of a collection in folder (non-empty) or any folder below it.
SELECT COUNT(*) FROM documents
WHERE collection_id = sqlc.arg(collection_id) AND archived_at IS NULL
  AND (folder = sqlc.arg(folder)
       OR substr(folder, 1, length(CAST(sqlc.arg(folder) AS TEXT)) + 1) = sqlc.arg(folder) || '/');

-- name: RenameFolder :execrows
-- After a folder directory rename: move the active documents of a collection
-- in old_folder and below it to new_folder (same depth), rewrite their paths
-- (old_prefix/new_prefix: "<project>/<collection>/<folder>/") and bump their
-- version, so an open editor's stale save conflicts instead of moving the
-- note back. Archived documents keep their folder for restore.
UPDATE documents
SET folder  = sqlc.arg(new_folder) || substr(folder, length(CAST(sqlc.arg(old_folder) AS TEXT)) + 1),
    path    = sqlc.arg(new_prefix) || substr(path, length(CAST(sqlc.arg(old_prefix) AS TEXT)) + 1),
    version = version + 1
WHERE collection_id = sqlc.arg(collection_id) AND archived_at IS NULL
  AND (folder = sqlc.arg(old_folder)
       OR substr(folder, 1, length(CAST(sqlc.arg(old_folder) AS TEXT)) + 1) = sqlc.arg(old_folder) || '/')
  AND substr(path, 1, length(CAST(sqlc.arg(old_prefix) AS TEXT))) = sqlc.arg(old_prefix);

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
    folder        = sqlc.arg(new_folder) || substr(folder, length(CAST(sqlc.arg(old_folder) AS TEXT)) + 1),
    path          = sqlc.arg(new_prefix) || substr(path, length(CAST(sqlc.arg(old_prefix) AS TEXT)) + 1),
    version       = version + 1
WHERE collection_id = sqlc.arg(collection_id) AND archived_at IS NULL
  AND (folder = sqlc.arg(old_folder)
       OR substr(folder, 1, length(CAST(sqlc.arg(old_folder) AS TEXT)) + 1) = sqlc.arg(old_folder) || '/')
  AND substr(path, 1, length(CAST(sqlc.arg(old_prefix) AS TEXT))) = sqlc.arg(old_prefix);

-- name: ListRecentDocuments :many
-- Recent changes (v4.0.0): active notes in the projects the user can view
-- (visible set, permissions.sql), newest updated_at first (index
-- documents_updated). project_id 0 = every visible project.
SELECT d.id, d.type, d.project_id, c.name AS project_name, d.collection_id,
       CAST(COALESCE(co.name, '') AS TEXT) AS collection_name, d.folder,
       CAST(btrim(COALESCE(co.slug, '') || '/' || d.folder, '/') AS TEXT) AS dir,
       d.slug, d.title, d.updated_at, d.updated_by,
       CAST(COALESCE(u.username, '') AS TEXT) AS updated_by_username,
       d.created_at, d.created_by,
       CAST(COALESCE(cu.username, '') AS TEXT) AS created_by_username
FROM documents d
JOIN projects c ON c.id = d.project_id
LEFT JOIN collections co ON co.id = d.collection_id
LEFT JOIN users u ON u.id = d.updated_by
LEFT JOIN users cu ON cu.id = d.created_by
WHERE d.archived_at IS NULL AND d.missing_at IS NULL
  AND (0 = CAST(sqlc.arg(project_id) AS BIGINT) OR d.project_id = sqlc.arg(project_id))
  AND (c.owner_id = sqlc.arg(user_id) OR 1 = CAST(sqlc.arg(is_admin) AS BIGINT) OR EXISTS (
        SELECT 1 FROM acl_project_grants pg
        WHERE pg.user_id = sqlc.arg(user_id) AND pg.project_id = c.id
  ))
ORDER BY d.updated_at DESC, d.id DESC
LIMIT sqlc.arg(lim)::bigint;

-- name: ListRecentDocumentsByCreated :many
-- The recent list in a date range (v7.0.0 calendar): like
-- ListRecentDocuments, rows whose created_at is in [from_ts, to_ts), newest
-- first, after the keyset cursor (before_ts, before_id); no cursor =
-- before_ts to_ts, before_id 0 (index documents_created).
SELECT d.id, d.type, d.project_id, c.name AS project_name, d.collection_id,
       CAST(COALESCE(co.name, '') AS TEXT) AS collection_name, d.folder,
       CAST(btrim(COALESCE(co.slug, '') || '/' || d.folder, '/') AS TEXT) AS dir,
       d.slug, d.title, d.updated_at, d.updated_by,
       CAST(COALESCE(u.username, '') AS TEXT) AS updated_by_username,
       d.created_at, d.created_by,
       CAST(COALESCE(cu.username, '') AS TEXT) AS created_by_username
FROM documents d
JOIN projects c ON c.id = d.project_id
LEFT JOIN collections co ON co.id = d.collection_id
LEFT JOIN users u ON u.id = d.updated_by
LEFT JOIN users cu ON cu.id = d.created_by
WHERE d.archived_at IS NULL AND d.missing_at IS NULL
  AND (0 = CAST(sqlc.arg(project_id) AS BIGINT) OR d.project_id = sqlc.arg(project_id))
  AND (c.owner_id = sqlc.arg(user_id) OR 1 = CAST(sqlc.arg(is_admin) AS BIGINT) OR EXISTS (
        SELECT 1 FROM acl_project_grants pg
        WHERE pg.user_id = sqlc.arg(user_id) AND pg.project_id = c.id
  ))
  AND d.created_at >= sqlc.arg(from_ts) AND d.created_at < sqlc.arg(to_ts)
  AND (d.created_at < sqlc.arg(before_ts) OR (d.created_at = sqlc.arg(before_ts) AND d.id < sqlc.arg(before_id)))
ORDER BY d.created_at DESC, d.id DESC
LIMIT sqlc.arg(lim)::bigint;

-- name: ListRecentDocumentsByActivity :many
-- The calendar's note list (v7.0.0): rows created or last modified in
-- [from_ts, to_ts), newest activity first. The sort key is updated_at when it
-- lies before to_ts, else created_at (created in the range, modified after
-- it); keyset cursor (before_ts, before_id) on that key; no cursor =
-- before_ts to_ts, before_id 0.
SELECT d.id, d.type, d.project_id, c.name AS project_name, d.collection_id,
       CAST(COALESCE(co.name, '') AS TEXT) AS collection_name, d.folder,
       CAST(btrim(COALESCE(co.slug, '') || '/' || d.folder, '/') AS TEXT) AS dir,
       d.slug, d.title, d.updated_at, d.updated_by,
       CAST(COALESCE(u.username, '') AS TEXT) AS updated_by_username,
       d.created_at, d.created_by,
       CAST(COALESCE(cu.username, '') AS TEXT) AS created_by_username,
       CAST(CASE WHEN d.updated_at < sqlc.arg(to_ts) THEN d.updated_at ELSE d.created_at END AS BIGINT) AS activity_at
FROM documents d
JOIN projects c ON c.id = d.project_id
LEFT JOIN collections co ON co.id = d.collection_id
LEFT JOIN users u ON u.id = d.updated_by
LEFT JOIN users cu ON cu.id = d.created_by
WHERE d.archived_at IS NULL AND d.missing_at IS NULL
  AND (0 = CAST(sqlc.arg(project_id) AS BIGINT) OR d.project_id = sqlc.arg(project_id))
  AND (c.owner_id = sqlc.arg(user_id) OR 1 = CAST(sqlc.arg(is_admin) AS BIGINT) OR EXISTS (
        SELECT 1 FROM acl_project_grants pg
        WHERE pg.user_id = sqlc.arg(user_id) AND pg.project_id = c.id
  ))
  AND ((d.created_at >= sqlc.arg(from_ts) AND d.created_at < sqlc.arg(to_ts))
       OR (d.updated_at >= sqlc.arg(from_ts) AND d.updated_at < sqlc.arg(to_ts)))
  AND ((CASE WHEN d.updated_at < sqlc.arg(to_ts) THEN d.updated_at ELSE d.created_at END) < sqlc.arg(before_ts)
       OR ((CASE WHEN d.updated_at < sqlc.arg(to_ts) THEN d.updated_at ELSE d.created_at END) = sqlc.arg(before_ts) AND d.id < sqlc.arg(before_id)))
ORDER BY activity_at DESC, d.id DESC
LIMIT sqlc.arg(lim)::bigint;

-- name: ListDocumentActivitySummary :many
-- The calendar's overview (v7.0.0): like ListDocumentActivityTimes, with the
-- project and who created and last modified each note; Go counts them.
SELECT d.project_id, c.name AS project_name, d.created_at, d.created_by,
       CAST(COALESCE(cu.username, '') AS TEXT) AS created_by_username,
       d.updated_at, d.updated_by,
       CAST(COALESCE(u.username, '') AS TEXT) AS updated_by_username
FROM documents d
JOIN projects c ON c.id = d.project_id
LEFT JOIN users u ON u.id = d.updated_by
LEFT JOIN users cu ON cu.id = d.created_by
WHERE d.archived_at IS NULL AND d.missing_at IS NULL
  AND (0 = CAST(sqlc.arg(project_id) AS BIGINT) OR d.project_id = sqlc.arg(project_id))
  AND (c.owner_id = sqlc.arg(user_id) OR 1 = CAST(sqlc.arg(is_admin) AS BIGINT) OR EXISTS (
        SELECT 1 FROM acl_project_grants pg
        WHERE pg.user_id = sqlc.arg(user_id) AND pg.project_id = c.id
  ))
  AND ((d.created_at >= sqlc.arg(from_ts) AND d.created_at < sqlc.arg(to_ts))
       OR (d.updated_at >= sqlc.arg(from_ts) AND d.updated_at < sqlc.arg(to_ts)));

-- name: ListDocumentActivityTimes :many
-- Calendar counts (v7.0.0): created_at and updated_at of the active notes in
-- the projects the user can view that were created or last modified in
-- [from_ts, to_ts); Go counts a note once on each day it has activity.
SELECT d.created_at, d.updated_at
FROM documents d
JOIN projects c ON c.id = d.project_id
WHERE d.archived_at IS NULL AND d.missing_at IS NULL
  AND (0 = CAST(sqlc.arg(project_id) AS BIGINT) OR d.project_id = sqlc.arg(project_id))
  AND (c.owner_id = sqlc.arg(user_id) OR 1 = CAST(sqlc.arg(is_admin) AS BIGINT) OR EXISTS (
        SELECT 1 FROM acl_project_grants pg
        WHERE pg.user_id = sqlc.arg(user_id) AND pg.project_id = c.id
  ))
  AND ((d.created_at >= sqlc.arg(from_ts) AND d.created_at < sqlc.arg(to_ts))
       OR (d.updated_at >= sqlc.arg(from_ts) AND d.updated_at < sqlc.arg(to_ts)));

-- name: ListRecentDocumentsByUpdated :many
-- The recent list in a date range (v7.0.0 calendar): like
-- ListRecentDocuments, rows whose updated_at is in [from_ts, to_ts), newest
-- first, after the keyset cursor (before_ts, before_id); no cursor =
-- before_ts to_ts, before_id 0 (index documents_updated). edited_only = 1 keeps
-- only notes changed after they were created (the calendar's Modified filter).
SELECT d.id, d.type, d.project_id, c.name AS project_name, d.collection_id,
       CAST(COALESCE(co.name, '') AS TEXT) AS collection_name, d.folder,
       CAST(btrim(COALESCE(co.slug, '') || '/' || d.folder, '/') AS TEXT) AS dir,
       d.slug, d.title, d.updated_at, d.updated_by,
       CAST(COALESCE(u.username, '') AS TEXT) AS updated_by_username,
       d.created_at, d.created_by,
       CAST(COALESCE(cu.username, '') AS TEXT) AS created_by_username
FROM documents d
JOIN projects c ON c.id = d.project_id
LEFT JOIN collections co ON co.id = d.collection_id
LEFT JOIN users u ON u.id = d.updated_by
LEFT JOIN users cu ON cu.id = d.created_by
WHERE d.archived_at IS NULL AND d.missing_at IS NULL
  AND (0 = CAST(sqlc.arg(project_id) AS BIGINT) OR d.project_id = sqlc.arg(project_id))
  AND (c.owner_id = sqlc.arg(user_id) OR 1 = CAST(sqlc.arg(is_admin) AS BIGINT) OR EXISTS (
        SELECT 1 FROM acl_project_grants pg
        WHERE pg.user_id = sqlc.arg(user_id) AND pg.project_id = c.id
  ))
  AND d.updated_at >= sqlc.arg(from_ts) AND d.updated_at < sqlc.arg(to_ts)
  AND (0 = CAST(sqlc.arg(edited_only) AS BIGINT) OR d.updated_at > d.created_at)
  AND (d.updated_at < sqlc.arg(before_ts) OR (d.updated_at = sqlc.arg(before_ts) AND d.id < sqlc.arg(before_id)))
ORDER BY d.updated_at DESC, d.id DESC
LIMIT sqlc.arg(lim)::bigint;

-- name: ListDocumentCreatedTimes :many
-- Calendar counts (v7.0.0): created_at of the active notes in the projects the
-- user can view (as ListRecentDocuments) in [from_ts, to_ts); bucketed into
-- days in Go (index documents_created).
SELECT d.created_at
FROM documents d
JOIN projects c ON c.id = d.project_id
WHERE d.archived_at IS NULL AND d.missing_at IS NULL
  AND (0 = CAST(sqlc.arg(project_id) AS BIGINT) OR d.project_id = sqlc.arg(project_id))
  AND (c.owner_id = sqlc.arg(user_id) OR 1 = CAST(sqlc.arg(is_admin) AS BIGINT) OR EXISTS (
        SELECT 1 FROM acl_project_grants pg
        WHERE pg.user_id = sqlc.arg(user_id) AND pg.project_id = c.id
  ))
  AND d.created_at >= sqlc.arg(from_ts) AND d.created_at < sqlc.arg(to_ts);

-- name: ListDocumentUpdatedTimes :many
-- Calendar counts (v7.0.0): updated_at of the active notes in the projects the
-- user can view (as ListRecentDocuments) in [from_ts, to_ts); bucketed into
-- days in Go (index documents_updated).
SELECT d.updated_at
FROM documents d
JOIN projects c ON c.id = d.project_id
WHERE d.archived_at IS NULL AND d.missing_at IS NULL
  AND (0 = CAST(sqlc.arg(project_id) AS BIGINT) OR d.project_id = sqlc.arg(project_id))
  AND (c.owner_id = sqlc.arg(user_id) OR 1 = CAST(sqlc.arg(is_admin) AS BIGINT) OR EXISTS (
        SELECT 1 FROM acl_project_grants pg
        WHERE pg.user_id = sqlc.arg(user_id) AND pg.project_id = c.id
  ))
  AND d.updated_at >= sqlc.arg(from_ts) AND d.updated_at < sqlc.arg(to_ts);

-- name: ClearDocumentExternalEdit :exec
-- An explicit save from the app that changed nothing after an edit outside
-- bedocu: the version it recorded marks the outside edit, so the note no
-- longer counts as edited outside (UpdateDocument clears it on a real save).
UPDATE documents SET external_edit_at = NULL WHERE id = sqlc.arg(id);
