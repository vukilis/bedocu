-- Folders inside a category. Forward-only.
--
--   * documents.folder: slash-separated slug path of the document's folder
--     inside its category directory ('' = category root), e.g. 'api/v2' for
--     notes/<category>/api/v2/<doc>.md. Archived documents keep it, so a
--     restore can put the file back where it was. Folders are implicit: a
--     folder exists while it holds at least one document.
--   * A document slug is now unique per (category, folder) instead of per
--     category; the old index is replaced.

-- +goose Up

ALTER TABLE documents ADD COLUMN folder TEXT NOT NULL DEFAULT '';

DROP INDEX documents_category_slug;
CREATE UNIQUE INDEX documents_category_folder_slug ON documents (category_id, folder, slug) WHERE archived_at IS NULL;

-- +goose Down

DROP INDEX documents_category_folder_slug;
CREATE UNIQUE INDEX documents_category_slug ON documents (category_id, slug) WHERE archived_at IS NULL;
ALTER TABLE documents DROP COLUMN folder;
