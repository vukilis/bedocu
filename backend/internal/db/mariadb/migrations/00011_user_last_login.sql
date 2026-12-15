-- Last sign-in time per user (v5.0.0); same as the SQLite migration
-- 00031_user_last_login.sql, see there.

-- +goose Up

ALTER TABLE users ADD COLUMN last_login_at BIGINT NULL;
UPDATE users u SET last_login_at = (SELECT MAX(s.created_at) FROM sessions s WHERE s.user_id = u.id);

-- +goose Down

ALTER TABLE users DROP COLUMN last_login_at;
