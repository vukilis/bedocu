-- Index for the admin dashboard activity chart and the log filters by area
-- and action (v6.0.0). Forward-only.
--
--   * audit_logs_area_action_created: the activity query reads a few
--     (category, action) pairs over the last 30 days; the admin and personal
--     log filters by area and action read the same prefix.

-- +goose Up

CREATE INDEX audit_logs_area_action_created ON audit_logs (category, action, created_at);

-- +goose Down

DROP INDEX audit_logs_area_action_created;
