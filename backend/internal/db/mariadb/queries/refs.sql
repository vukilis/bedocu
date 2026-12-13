-- Links between notes and @mentions (migration 00011). Written by
-- internal/notes (refs.go) in the transaction that saves a note.
--
-- "Can read project c" for a user u below is the readable predicate of
-- permissions.sql, written for an arbitrary user (role 1 = built-in admin).

-- name: DeleteDocumentLinks :exec
DELETE FROM document_links WHERE source_id = sqlc.arg(source_id);

-- name: InsertDocumentLink :exec
INSERT INTO document_links (source_id, target_path) VALUES (sqlc.arg(source_id), sqlc.arg(target_path))
ON DUPLICATE KEY UPDATE source_id = source_id;

-- name: CurrentDocumentPath :one
-- Where the note a link path names lives now: the active note at path, else
-- the last one that left it (document_paths), like ResolveDocumentPath.
-- x carries path so the parameter is bound once (sqlc mysql).
SELECT d.path
FROM (SELECT SUBSTRING(sqlc.arg(path), 1) AS path) x
JOIN documents d
LEFT JOIN document_paths p ON p.document_id = d.id AND p.path = x.path COLLATE utf8mb4_bin
WHERE d.archived_at IS NULL AND (d.path = x.path COLLATE utf8mb4_bin OR p.path IS NOT NULL)
ORDER BY p.path IS NULL DESC
LIMIT 1;

-- name: RetargetLinks :exec
-- Rows whose target lies in [lo, hi) move to new_prefix + the rest of the
-- path (a renamed note: lo = old path; a renamed folder or project: lo = the
-- old directory prefix). IGNORE: a source that already links to the new
-- path keeps that row; DeleteLinksInRange drops the leftovers.
UPDATE IGNORE document_links
SET target_path = CONCAT(SUBSTRING(sqlc.arg(new_prefix), 1), SUBSTRING(target_path, CHAR_LENGTH(SUBSTRING(sqlc.arg(lo), 1)) + 1))
WHERE target_path >= sqlc.arg(lo) AND target_path < sqlc.arg(hi);

-- name: DeleteLinksInRange :exec
DELETE FROM document_links WHERE target_path >= sqlc.arg(lo) AND target_path < sqlc.arg(hi);

-- name: ListLinkSources :many
-- Active notes with a present file that link into [lo, hi).
SELECT DISTINCT d.id, d.path, d.content_hash
FROM document_links l
JOIN documents d ON d.id = l.source_id
WHERE l.target_path >= sqlc.arg(lo) AND l.target_path < sqlc.arg(hi)
  AND d.archived_at IS NULL AND d.missing_at IS NULL
ORDER BY d.id;

-- name: SetDocumentFileContent :exec
-- A note's links were rewritten after another note moved: new hash and stat,
-- same version and updated_at (not an edit; a stale editor's save heals the
-- same links again, see notes.rewriteNoteLinks).
UPDATE documents
SET content_hash = sqlc.arg(content_hash), file_size = sqlc.arg(file_size), file_mtime = sqlc.arg(file_mtime)
WHERE id = sqlc.arg(id);

-- name: ListBacklinks :many
-- Active notes that link to document_id, that the user can read (at their location).
SELECT s.id, s.project_id, s.collection_id, s.folder,
       CONCAT_WS('/', co.slug, NULLIF(s.folder, '')) AS dir,
       COALESCE(co.name, '') AS collection_name,
       s.slug, s.title, s.type, s.updated_at
FROM documents t
JOIN document_links l ON l.target_path = t.path
JOIN documents s ON s.id = l.source_id
JOIN projects c ON c.id = s.project_id
LEFT JOIN collections co ON co.id = s.collection_id
WHERE t.id = sqlc.arg(document_id) AND s.id <> t.id AND s.archived_at IS NULL
  AND (c.owner_id = sqlc.arg(user_id) OR 1 = CAST(sqlc.arg(is_admin) AS SIGNED) OR COALESCE((SELECT MAX(COALESCE(
            (SELECT CASE WHEN ov.can_write = 1 THEN 3 WHEN ov.can_read = 1 THEN 2 ELSE 1 END
             FROM collection_permissions ov WHERE ov.role_id = pp.role_id AND ov.collection_id = s.collection_id),
            CASE WHEN pp.can_write = 1 THEN 3 WHEN pp.can_read = 1 THEN 2 ELSE 1 END))
          FROM project_permissions pp JOIN user_roles ur ON ur.role_id = pp.role_id
          WHERE ur.user_id = sqlc.arg(user_id) AND pp.project_id = c.id), 0) >= 2)
ORDER BY s.title, s.id
LIMIT ?;

-- name: ListDocumentMentions :many
SELECT user_id FROM document_mentions WHERE document_id = sqlc.arg(document_id) ORDER BY user_id;

-- name: InsertDocumentMention :exec
INSERT INTO document_mentions (document_id, user_id) VALUES (sqlc.arg(document_id), sqlc.arg(user_id))
ON DUPLICATE KEY UPDATE document_id = document_id;

-- name: DeleteDocumentMention :exec
DELETE FROM document_mentions WHERE document_id = sqlc.arg(document_id) AND user_id = sqlc.arg(user_id);

-- name: MentionableUserID :one
-- An active user by name (username is COLLATE NOCASE).
SELECT id FROM users WHERE username = sqlc.arg(username) AND disabled_at IS NULL;

-- name: ListProjectReaders :many
-- Active users who can read in the project (the @mention autocomplete).
-- at_location = 1: at one location (collection_id, 0 = the project root);
-- at_location = 0: at any location (the root or any collection).
SELECT u.id, u.username, u.display_name
FROM users u, projects c
WHERE c.id = sqlc.arg(project_id) AND u.disabled_at IS NULL
  AND (c.owner_id = u.id
       OR EXISTS (SELECT 1 FROM user_roles ur WHERE ur.user_id = u.id AND ur.role_id = 1)
       OR (1 = CAST(sqlc.arg(at_location) AS SIGNED) AND COALESCE((SELECT MAX(COALESCE(
            (SELECT CASE WHEN ov.can_write = 1 THEN 3 WHEN ov.can_read = 1 THEN 2 ELSE 1 END
             FROM collection_permissions ov WHERE ov.role_id = pp.role_id AND ov.collection_id = sqlc.arg(collection_id)),
            CASE WHEN pp.can_write = 1 THEN 3 WHEN pp.can_read = 1 THEN 2 ELSE 1 END))
          FROM project_permissions pp JOIN user_roles ur ON ur.role_id = pp.role_id
          WHERE ur.user_id = u.id AND pp.project_id = c.id), 0) >= 2)
       OR (0 = CAST(sqlc.arg(at_location) AS SIGNED) AND COALESCE((SELECT MAX(GREATEST(
            CASE WHEN pp.can_write = 1 THEN 3 WHEN pp.can_read = 1 THEN 2 ELSE 1 END,
            COALESCE((SELECT MAX(CASE WHEN ov.can_write = 1 THEN 3 WHEN ov.can_read = 1 THEN 2 ELSE 1 END)
                      FROM collection_permissions ov JOIN collections oc ON oc.id = ov.collection_id
                      WHERE ov.role_id = pp.role_id AND oc.project_id = pp.project_id), 0)))
          FROM project_permissions pp JOIN user_roles ur ON ur.role_id = pp.role_id
          WHERE ur.user_id = u.id AND pp.project_id = c.id), 0) >= 2))
ORDER BY u.username
LIMIT ?;

-- name: ListPendingRefs :many
-- Notes whose links and mentions are not indexed yet (see migration 00011).
SELECT p.document_id, d.path, d.archived_at, d.missing_at
FROM document_refs_pending p
JOIN documents d ON d.id = p.document_id
ORDER BY p.document_id
LIMIT ?;

-- name: DeletePendingRef :exec
DELETE FROM document_refs_pending WHERE document_id = sqlc.arg(document_id);
