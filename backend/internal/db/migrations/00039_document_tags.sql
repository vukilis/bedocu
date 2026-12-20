-- Document tags (v7.0.0, decided 2026-12-19). Forward-only.
--
--   * document_tags: the "#tag" names a note's current content uses (lower
--     case, ASCII, at most 50 characters; "/" nests). A tag exists while a
--     note uses it; there is no tag entity. Writers replace a note's rows in
--     the transaction that saves it (notes.syncRefs).
--   * document_tags_tag serves the tag list and the notes of one tag (and the
--     tags nested under it, a range on tag).
--   * Every existing note is queued in document_refs_pending, so reconcile
--     indexes the tags of notes written before this migration.

-- +goose Up

CREATE TABLE document_tags (
    document_id INTEGER NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    tag         TEXT    NOT NULL,
    PRIMARY KEY (document_id, tag)
) STRICT, WITHOUT ROWID;
CREATE INDEX document_tags_tag ON document_tags (tag, document_id);

INSERT OR IGNORE INTO document_refs_pending (document_id) SELECT id FROM documents;

-- +goose Down

DROP TABLE document_tags;
