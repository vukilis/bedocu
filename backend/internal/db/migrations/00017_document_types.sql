-- Document types (decided 2026-12-11). Forward-only.
--
--   * documents.type: what kind of note it is, which the client renders
--     differently: 'documentation' (default, plain Markdown), 'install'
--     (install steps) or 'diagram'. Existing rows and files found by
--     reconcile get the default. Versions don't store it: a restore keeps
--     the current type. Search filters on it inside the FTS query, so no
--     index is needed.

-- +goose Up

ALTER TABLE documents ADD COLUMN type TEXT NOT NULL DEFAULT 'documentation'
    CHECK (type IN ('documentation', 'install', 'diagram'));

-- +goose Down

ALTER TABLE documents DROP COLUMN type;
