-- Links between notes and @mentions (migration 00011). Written by
-- internal/notes (refs.go) in the transaction that saves a note.
--
-- "Can read project c" for a user u below is the readable predicate of
-- permissions.sql, written for an arbitrary user (role 1 = built-in admin).

-- name: DeleteDocumentLinks :exec
DELETE FROM document_links WHERE source_id = sqlc.arg(source_id);

-- name: InsertDocumentLink :exec
INSERT INTO document_links (source_id, target_path) VALUES (sqlc.arg(source_id), sqlc.arg(target_path))
ON CONFLICT DO NOTHING;

-- name: CurrentDocumentPath :one
-- Where the note a link path names lives now: the active note at path, else
-- the last one that left it (document_paths), like ResolveDocumentPath.
SELECT d.path FROM documents d
LEFT JOIN document_paths p ON p.document_id = d.id AND p.path = sqlc.arg(path)
WHERE d.archived_at IS NULL AND (d.path = sqlc.arg(path) OR p.path IS NOT NULL)
ORDER BY p.path IS NULL DESC
LIMIT 1;

-- name: RetargetLinks :exec
-- Rows whose target lies in [lo, hi) move to new_prefix + the rest of the
-- path (a renamed note: lo = old path; a renamed folder or project: lo = the
-- old directory prefix). NOT EXISTS (SQLite: OR IGNORE): a source that already links to the new
-- path keeps that row; DeleteLinksInRange drops the leftovers.
UPDATE document_links l
SET target_path = sqlc.arg(new_prefix)::text || substr(l.target_path, length(sqlc.arg(lo)::text) + 1)
WHERE l.target_path >= sqlc.arg(lo) AND l.target_path < sqlc.arg(hi)
  AND NOT EXISTS (
        SELECT 1 FROM document_links x
        WHERE x.source_id = l.source_id
          AND x.target_path = sqlc.arg(new_prefix)::text || substr(l.target_path, length(sqlc.arg(lo)::text) + 1)
  );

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
       CAST(btrim(COALESCE(co.slug, '') || '/' || s.folder, '/') AS TEXT) AS dir,
       CAST(COALESCE(co.name, '') AS TEXT) AS collection_name,
       s.slug, s.title, s.type, s.updated_at
FROM documents t
JOIN document_links l ON l.target_path = t.path
JOIN documents s ON s.id = l.source_id
JOIN projects c ON c.id = s.project_id
LEFT JOIN collections co ON co.id = s.collection_id
WHERE t.id = sqlc.arg(document_id) AND s.id <> t.id AND s.archived_at IS NULL
  AND (c.owner_id = sqlc.arg(user_id) OR 1 = CAST(sqlc.arg(is_admin) AS BIGINT) OR COALESCE((SELECT MAX(COALESCE(
            (SELECT CASE WHEN ov.can_write THEN 3 WHEN ov.can_read THEN 2 ELSE 1 END
             FROM collection_permissions ov WHERE ov.role_id = pp.role_id AND ov.collection_id = s.collection_id),
            CASE WHEN pp.can_write THEN 3 WHEN pp.can_read THEN 2 ELSE 1 END))
          FROM project_permissions pp JOIN user_roles ur ON ur.role_id = pp.role_id
          WHERE ur.user_id = sqlc.arg(user_id) AND pp.project_id = c.id), 0) >= 2)
ORDER BY lower(s.title), s.id
LIMIT sqlc.arg(lim)::bigint;

-- name: ListDocumentMentions :many
SELECT user_id FROM document_mentions WHERE document_id = sqlc.arg(document_id) ORDER BY user_id;

-- name: InsertDocumentMention :exec
INSERT INTO document_mentions (document_id, user_id) VALUES (sqlc.arg(document_id), sqlc.arg(user_id))
ON CONFLICT DO NOTHING;

-- name: DeleteDocumentMention :exec
DELETE FROM document_mentions WHERE document_id = sqlc.arg(document_id) AND user_id = sqlc.arg(user_id);

-- name: MentionableUserID :one
-- An active user by name (case-insensitive).
SELECT id FROM users WHERE lower(username) = lower(sqlc.arg(username)::text) AND disabled_at IS NULL;

-- name: ListProjectReaders :many
-- Active users who can read in the project (the @mention autocomplete).
-- at_location = 1: at one location (collection_id, 0 = the project root);
-- at_location = 0: at any location (the root or any collection).
SELECT u.id, u.username, u.display_name
FROM users u, projects c
WHERE c.id = sqlc.arg(project_id) AND u.disabled_at IS NULL
  AND (c.owner_id = u.id
       OR EXISTS (SELECT 1 FROM user_roles ur WHERE ur.user_id = u.id AND ur.role_id = 1)
       OR (1 = CAST(sqlc.arg(at_location) AS BIGINT) AND COALESCE((SELECT MAX(COALESCE(
            (SELECT CASE WHEN ov.can_write THEN 3 WHEN ov.can_read THEN 2 ELSE 1 END
             FROM collection_permissions ov WHERE ov.role_id = pp.role_id AND ov.collection_id = sqlc.arg(collection_id)),
            CASE WHEN pp.can_write THEN 3 WHEN pp.can_read THEN 2 ELSE 1 END))
          FROM project_permissions pp JOIN user_roles ur ON ur.role_id = pp.role_id
          WHERE ur.user_id = u.id AND pp.project_id = c.id), 0) >= 2)
       OR (0 = CAST(sqlc.arg(at_location) AS BIGINT) AND COALESCE((SELECT MAX(GREATEST(
            CASE WHEN pp.can_write THEN 3 WHEN pp.can_read THEN 2 ELSE 1 END,
            COALESCE((SELECT MAX(CASE WHEN ov.can_write THEN 3 WHEN ov.can_read THEN 2 ELSE 1 END)
                      FROM collection_permissions ov JOIN collections oc ON oc.id = ov.collection_id
                      WHERE ov.role_id = pp.role_id AND oc.project_id = pp.project_id), 0)))
          FROM project_permissions pp JOIN user_roles ur ON ur.role_id = pp.role_id
          WHERE ur.user_id = u.id AND pp.project_id = c.id), 0) >= 2))
ORDER BY lower(u.username)
LIMIT sqlc.arg(lim)::bigint;

-- name: ListPendingRefs :many
-- Notes whose links and mentions are not indexed yet (see migration 00011).
SELECT p.document_id, d.path, d.archived_at, d.missing_at
FROM document_refs_pending p
JOIN documents d ON d.id = p.document_id
ORDER BY p.document_id
LIMIT sqlc.arg(lim)::bigint;

-- name: DeletePendingRef :exec
DELETE FROM document_refs_pending WHERE document_id = sqlc.arg(document_id);
