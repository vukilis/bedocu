-- Last sign-in time per user (v5.0.0). Forward-only.
--
--   * users.last_login_at (unix ms, NULL = never signed in) is set whenever
--     a session is created, so the admin panel keeps showing it after the
--     user logs out and their sessions are gone.
--   * Backfilled from the newest live session.

-- +goose Up

ALTER TABLE users ADD COLUMN last_login_at INTEGER;
UPDATE users SET last_login_at = (SELECT MAX(s.created_at) FROM sessions s WHERE s.user_id = users.id);

-- +goose Down

ALTER TABLE users DROP COLUMN last_login_at;
