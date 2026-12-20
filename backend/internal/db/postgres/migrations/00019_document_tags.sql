-- Document tags (v7.0.0); same as the SQLite migration
-- 00039_document_tags.sql, see there.

-- +goose Up

CREATE TABLE document_tags (
    document_id BIGINT NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    tag         TEXT COLLATE "C" NOT NULL,
    PRIMARY KEY (document_id, tag)
);
CREATE INDEX document_tags_tag ON document_tags (tag, document_id);

INSERT INTO document_refs_pending (document_id) SELECT id FROM documents
ON CONFLICT DO NOTHING;

-- +goose Down

DROP TABLE document_tags;
