-- Note history (v8.0.0); same as the SQLite migration
-- 00040_note_history.sql, see there.

-- +goose Up

ALTER TABLE documents ADD COLUMN external_edit_at BIGINT;
ALTER TABLE document_versions ADD COLUMN type TEXT COLLATE "C";
ALTER TABLE document_versions ADD COLUMN external_edit_at BIGINT;
CREATE INDEX audit_logs_target ON audit_logs (target_type, target_id, created_at);

-- +goose Down

DROP INDEX audit_logs_target;
ALTER TABLE document_versions DROP COLUMN external_edit_at;
ALTER TABLE document_versions DROP COLUMN type;
ALTER TABLE documents DROP COLUMN external_edit_at;
