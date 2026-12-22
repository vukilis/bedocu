-- Note history (v8.0.0). Forward-only.
--
--   * documents.external_edit_at: when reconcile found the note's file
--     changed outside bedocu (it bumped the version); the next save from the
--     app clears it. NULL = the current content was written by the app.
--   * document_versions.type: the note's type when the version was written,
--     so the version preview renders it with its own type. NULL for older
--     versions (the client falls back to the note's current type).
--   * document_versions.external_edit_at: set on the first version saved
--     from the app after an outside edit (the note's external_edit_at then),
--     so version history can mark that boundary.
--   * audit_logs_target: version history reads the links_rewrite entries of
--     one note (target_type, target_id) between its versions.

-- +goose Up

ALTER TABLE documents ADD COLUMN external_edit_at INTEGER;
ALTER TABLE document_versions ADD COLUMN type TEXT;
ALTER TABLE document_versions ADD COLUMN external_edit_at INTEGER;
CREATE INDEX audit_logs_target ON audit_logs (target_type, target_id, created_at);

-- +goose Down

DROP INDEX audit_logs_target;
ALTER TABLE document_versions DROP COLUMN external_edit_at;
ALTER TABLE document_versions DROP COLUMN type;
ALTER TABLE documents DROP COLUMN external_edit_at;
