-- Where a version was written (Phase 5 follow-up). Forward-only.
--
-- A document's attachment links are relative to its folder
-- ("../_attachments/x.png" from folder "api"), so a version's content is only
-- valid at the location it was written for. Restoring a version rebases its
-- links from that location to the document's current one, and copies the
-- linked attachments when it was written in another category.
--
-- NULL means unknown (versions written before this migration): restore then
-- treats the content as written for the current location, as before.
-- category_id is SET NULL when that category is deleted; the copy is skipped.

-- +goose Up

ALTER TABLE document_versions ADD COLUMN folder TEXT;
ALTER TABLE document_versions ADD COLUMN category_id INTEGER REFERENCES categories (id) ON DELETE SET NULL;
-- Deleting a category looks up its versions (SET NULL) through this index.
CREATE INDEX document_versions_category_id ON document_versions (category_id);

-- +goose Down

DROP INDEX document_versions_category_id;
ALTER TABLE document_versions DROP COLUMN category_id;
ALTER TABLE document_versions DROP COLUMN folder;
