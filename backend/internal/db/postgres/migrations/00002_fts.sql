-- Full-text index (see AGENTS.md "v3.0.0 decisions: databases" -> Full-text
-- search). One row per active document whose file is present, written by
-- notes.FTSIndex in the transaction that writes the documents row.
--
-- title and content hold foldText(title) and foldText(plainText(file)), the
-- same text the SQLite FTS5 index holds; ts_headline cuts snippets from
-- content. tsv is generated from them with the bedocu_fts configuration:
-- 'simple' with the unaccent dictionary in front of every word token type,
-- i.e. to_tsvector('simple', unaccent(...)) per token. Unaccenting tokens
-- (not the whole text) keeps ts_headline working on the stored text, so
-- snippet offsets map back to the file (notes.restoreSnippet).

-- +goose Up
CREATE TEXT SEARCH CONFIGURATION bedocu_fts (COPY = pg_catalog.simple);
ALTER TEXT SEARCH CONFIGURATION bedocu_fts
    ALTER MAPPING FOR word, hword, hword_part, numword, numhword, hword_numpart
    WITH unaccent, simple;

CREATE TABLE documents_fts (
    id      BIGINT PRIMARY KEY REFERENCES documents (id) ON DELETE CASCADE,
    title   TEXT NOT NULL,
    content TEXT NOT NULL,
    tsv     tsvector GENERATED ALWAYS AS (
                setweight(to_tsvector('bedocu_fts'::regconfig, title), 'A') ||
                setweight(to_tsvector('bedocu_fts'::regconfig, content), 'B')) STORED
);
CREATE INDEX documents_fts_tsv ON documents_fts USING GIN (tsv);

-- +goose Down
DROP TABLE documents_fts;
DROP TEXT SEARCH CONFIGURATION bedocu_fts;
