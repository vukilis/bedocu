-- v2.0.0 hierarchy: Project → Collection → Folder → Document (decided
-- 2026-12-10). Forward-only. No file moves: a v1 first-level folder already
-- sits where a collection goes (notes/<project>/<collection>/...).
--
--   * collections: rows inside a project (name and slug unique per project).
--     Folders stay implicit and live only inside a collection.
--   * projects.icon / projects.color: display hints ('' = default).
--   * documents.collection_id: NULL = the project root. documents.folder is
--     now the path inside the collection, so a folder needs a collection.
--     The location triggers reject a folder without a collection and a
--     collection of another project (RAISE: "invalid document location").
--   * The active-slug unique index moves from (project, folder, slug) to
--     (project, collection, folder, slug); IFNULL(collection_id, 0) keeps the
--     project root a single key (NULLs never collide in a unique index).
--   * document_versions.folder → dir: the directory relative to the project
--     (collection slug + folder) at write time. v1 rows already mean exactly
--     that, so no data changes.
--   * v1 data: every distinct first segment of documents.folder (active and
--     archived notes) becomes a collection of that project, named after the
--     slug ("api-docs" → "Api docs"; slugs are distinct and have no spaces,
--     so the names are distinct too); the segment moves out of folder.

-- +goose Up

CREATE TABLE collections (
    id         INTEGER PRIMARY KEY,
    project_id INTEGER NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    name       TEXT    NOT NULL COLLATE NOCASE,
    slug       TEXT    NOT NULL, -- directory under notes/<project>/
    icon       TEXT    NOT NULL DEFAULT '',
    color      TEXT    NOT NULL DEFAULT '',
    position   INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    UNIQUE (project_id, slug), -- also serves the per-project list
    UNIQUE (project_id, name)
) STRICT;

ALTER TABLE projects ADD COLUMN icon TEXT NOT NULL DEFAULT '';
ALTER TABLE projects ADD COLUMN color TEXT NOT NULL DEFAULT '';

ALTER TABLE documents ADD COLUMN collection_id INTEGER REFERENCES collections (id);
-- Folder lookups inside a collection, and the foreign key check when a
-- collection is deleted.
CREATE INDEX documents_collection_folder ON documents (collection_id, folder);

ALTER TABLE document_versions RENAME COLUMN folder TO dir;

-- v1 conversion. The old unique index goes first: two folders "a/x" and
-- "b/x" share the folder "x" once their first segment moves out.
DROP INDEX documents_project_folder_slug;

INSERT INTO collections (project_id, name, slug, position, created_at, updated_at)
SELECT project_id,
       upper(substr(replace(seg, '-', ' '), 1, 1)) || substr(replace(seg, '-', ' '), 2),
       seg,
       ROW_NUMBER() OVER (PARTITION BY project_id ORDER BY seg) - 1,
       CAST(unixepoch('subsec') * 1000 AS INTEGER),
       CAST(unixepoch('subsec') * 1000 AS INTEGER)
FROM (
    SELECT DISTINCT project_id,
           CASE WHEN instr(folder, '/') > 0 THEN substr(folder, 1, instr(folder, '/') - 1) ELSE folder END AS seg
    FROM documents
    WHERE folder <> ''
)
ORDER BY project_id, seg;

-- SET expressions all see the old row, so folder still holds the v1 path in
-- the collection_id lookup.
UPDATE documents
SET collection_id = (
        SELECT c.id FROM collections c
        WHERE c.project_id = documents.project_id
          AND c.slug = CASE WHEN instr(documents.folder, '/') > 0
                            THEN substr(documents.folder, 1, instr(documents.folder, '/') - 1)
                            ELSE documents.folder END
    ),
    folder = CASE WHEN instr(folder, '/') > 0 THEN substr(folder, instr(folder, '/') + 1) ELSE '' END
WHERE folder <> '';

CREATE UNIQUE INDEX documents_location_slug ON documents (project_id, IFNULL(collection_id, 0), folder, slug)
WHERE archived_at IS NULL;

-- +goose StatementBegin
CREATE TRIGGER documents_location_insert
BEFORE INSERT ON documents
WHEN (NEW.collection_id IS NULL AND NEW.folder <> '')
  OR (NEW.collection_id IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM collections c WHERE c.id = NEW.collection_id AND c.project_id = NEW.project_id))
BEGIN
    SELECT RAISE(ABORT, 'invalid document location');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER documents_location_update
BEFORE UPDATE OF project_id, collection_id, folder ON documents
WHEN (NEW.collection_id IS NULL AND NEW.folder <> '')
  OR (NEW.collection_id IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM collections c WHERE c.id = NEW.collection_id AND c.project_id = NEW.project_id))
BEGIN
    SELECT RAISE(ABORT, 'invalid document location');
END;
-- +goose StatementEnd

-- +goose Down

DROP TRIGGER documents_location_update;
DROP TRIGGER documents_location_insert;
DROP INDEX documents_location_slug;

UPDATE documents
SET folder = trim((SELECT c.slug FROM collections c WHERE c.id = documents.collection_id) || '/' || folder, '/')
WHERE collection_id IS NOT NULL;

CREATE UNIQUE INDEX documents_project_folder_slug ON documents (project_id, folder, slug) WHERE archived_at IS NULL;

ALTER TABLE document_versions RENAME COLUMN dir TO folder;

DROP INDEX documents_collection_folder;
ALTER TABLE documents DROP COLUMN collection_id;
ALTER TABLE projects DROP COLUMN color;
ALTER TABLE projects DROP COLUMN icon;
DROP TABLE collections;
