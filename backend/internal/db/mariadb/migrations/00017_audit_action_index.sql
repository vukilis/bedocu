-- Index for the admin dashboard activity chart and the log filters (v6.0.0);
-- same as the SQLite migration 00037_audit_action_index.sql, see there.

-- +goose Up

CREATE INDEX audit_logs_area_action_created ON audit_logs (category, action, created_at);

-- +goose Down

DROP INDEX audit_logs_area_action_created ON audit_logs;
