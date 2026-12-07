-- Search index holds Markdown-stripped text (Phase 9). Forward-only.
--
-- documents_fts content is now foldText(plainText(file)): heading/list
-- markers, emphasis, link targets etc. are blanked (notes/plaintext.go), so
-- snippets read as text and link URLs are no longer searchable. Emptying the
-- table makes the next startup reconcile (syncFTS) re-index every active
-- document in the new form.

-- +goose Up

DELETE FROM documents_fts;

-- +goose Down

-- Nothing to undo: the old code re-indexes only documents without an entry,
-- so an emptied index is rebuilt by either version.
SELECT 1;
