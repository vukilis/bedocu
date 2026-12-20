-- Document tags (v7.0.0, migration 00039; 00019 here). Written by
-- internal/notes (refs.go, tags.go) in the transaction that saves a note.
-- Tags are content: only notes the user can read at their location count
-- (the ListBacklinks rule), archived and missing notes drop out.

-- name: ListDocumentTags :many
SELECT tag FROM document_tags WHERE document_id = sqlc.arg(document_id) ORDER BY tag;

-- name: InsertDocumentTag :exec
INSERT INTO document_tags (document_id, tag) VALUES (sqlc.arg(document_id), sqlc.arg(tag))
ON CONFLICT DO NOTHING;

-- name: DeleteDocumentTag :exec
DELETE FROM document_tags WHERE document_id = sqlc.arg(document_id) AND tag = sqlc.arg(tag);

-- name: ListTags :many
-- Tags in [lo, hi) (a prefix range, see notes.Tags) with the number of
-- notes using them. project_id 0 = every project, doc_type '' = every type.
SELECT t.tag, COUNT(*) AS count
FROM document_tags t
JOIN documents d ON d.id = t.document_id
JOIN projects c ON c.id = d.project_id
WHERE t.tag >= sqlc.arg(lo) AND t.tag < sqlc.arg(hi)
  AND d.archived_at IS NULL AND d.missing_at IS NULL
  AND (0 = CAST(sqlc.arg(project_id) AS BIGINT) OR d.project_id = sqlc.arg(project_id))
  AND ('' = CAST(sqlc.arg(doc_type) AS TEXT) OR d.type = sqlc.arg(doc_type))
  AND (c.owner_id = sqlc.arg(user_id) OR 1 = CAST(sqlc.arg(is_admin) AS BIGINT) OR COALESCE((SELECT MAX(COALESCE(
            (SELECT cg.lvl FROM acl_collection_grants cg
             WHERE cg.user_id = pg.user_id AND cg.kind = pg.kind AND cg.subject_id = pg.subject_id
               AND cg.collection_id = d.collection_id),
            pg.lvl))
          FROM acl_project_grants pg
          WHERE pg.user_id = sqlc.arg(user_id) AND pg.project_id = c.id), 0) >= 2)
GROUP BY t.tag
ORDER BY t.tag
LIMIT sqlc.arg(lim)::bigint;

-- name: ListTagDocuments :many
-- Notes tagged exactly tag (no nesting: "a/b" is one tag), in the recent-row shape, sorted by title.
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
WHERE EXISTS (
        SELECT 1 FROM document_tags t
        WHERE t.document_id = d.id
          AND t.tag = sqlc.arg(tag))
  AND d.archived_at IS NULL AND d.missing_at IS NULL
  AND (0 = CAST(sqlc.arg(project_id) AS BIGINT) OR d.project_id = sqlc.arg(project_id))
  AND ('' = CAST(sqlc.arg(doc_type) AS TEXT) OR d.type = sqlc.arg(doc_type))
  AND (c.owner_id = sqlc.arg(user_id) OR 1 = CAST(sqlc.arg(is_admin) AS BIGINT) OR COALESCE((SELECT MAX(COALESCE(
            (SELECT cg.lvl FROM acl_collection_grants cg
             WHERE cg.user_id = pg.user_id AND cg.kind = pg.kind AND cg.subject_id = pg.subject_id
               AND cg.collection_id = d.collection_id),
            pg.lvl))
          FROM acl_project_grants pg
          WHERE pg.user_id = sqlc.arg(user_id) AND pg.project_id = c.id), 0) >= 2)
ORDER BY lower(d.title), d.id
LIMIT sqlc.arg(lim)::bigint OFFSET sqlc.arg(off)::bigint;
