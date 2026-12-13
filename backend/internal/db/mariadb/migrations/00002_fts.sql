-- Full-text index of active documents (the MariaDB counterpart of SQLite's
-- documents_fts, migration 00004 there; AGENTS.md, v3.0.0 decisions ->
-- Full-text search). One row per active, present document (id =
-- documents.id) holding foldText(title) and foldText(plainText(content)),
-- written by internal/notes (fts_mariadb.go) in the transaction that writes
-- the documents row; startup reconcile repairs drift.
--
-- * utf8mb4_uca1400_ai_ci: matching ignores case and accents, like SQLite's
--   unicode61 remove_diacritics 2 (đ is folded to d in Go before indexing).
-- * FULLTEXT(title) and FULLTEXT(content) rank (10 x title + content);
--   FULLTEXT(title, content) finds documents whose terms are spread over
--   both columns, like an FTS5 MATCH over the whole row.
-- * The server must run with --innodb-ft-min-token-size=1 and
--   --innodb-ft-enable-stopword=0 so every word is indexed (compose.yml).

-- +goose Up
CREATE TABLE documents_fts (
    id      BIGINT   NOT NULL PRIMARY KEY,
    title   TEXT     NOT NULL,
    content LONGTEXT NOT NULL,
    FULLTEXT KEY documents_fts_title (title),
    FULLTEXT KEY documents_fts_content (content),
    FULLTEXT KEY documents_fts_all (title, content),
    CONSTRAINT documents_fts_document_fk FOREIGN KEY (id) REFERENCES documents (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_uca1400_ai_ci */;

-- +goose Down
DROP TABLE IF EXISTS documents_fts;
