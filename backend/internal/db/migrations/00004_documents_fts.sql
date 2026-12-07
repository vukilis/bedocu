-- Full-text search (Phase 9). Forward-only.
--
--   * documents_fts holds the searchable text of every active document whose
--     file is present: rowid = documents.id. Archived and missing documents
--     have no row. The notes service keeps it in sync in the same
--     transaction as the documents row; startup reconcile fills in rows that
--     are missing (first start after this migration, files changed on disk).
--   * Text is stored with Serbian đ/Đ folded to d/D (unicode61 strips the
--     other diacritics itself, but đ has no Unicode decomposition); queries
--     are folded the same way. Folding is rune-for-rune, so snippets can be
--     mapped back to the original text (see notes/search.go).
--   * prefix='2 3' keeps short prefix queries ("ap*") fast.

-- +goose Up

CREATE VIRTUAL TABLE documents_fts USING fts5(
    title,
    content,
    tokenize = 'unicode61 remove_diacritics 2',
    prefix = '2 3'
);

-- +goose Down

DROP TABLE documents_fts;
