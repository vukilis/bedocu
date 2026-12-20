-- Document tags (v7.0.0); same as the SQLite migration
-- 00039_document_tags.sql, see there.

-- +goose Up

CREATE TABLE document_tags (
    document_id BIGINT      NOT NULL,
    tag         VARCHAR(64) NOT NULL,
    PRIMARY KEY (document_id, tag),
    KEY document_tags_tag (tag, document_id),
    CONSTRAINT document_tags_document_fk FOREIGN KEY (document_id) REFERENCES documents (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

INSERT IGNORE INTO document_refs_pending (document_id) SELECT id FROM documents;

-- +goose Down

DROP TABLE IF EXISTS document_tags;
