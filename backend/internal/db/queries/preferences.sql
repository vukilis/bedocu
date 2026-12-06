-- User preferences. One row per user; NULL columns mean "use the server
-- default" (config.Defaults). Phase 7 (settings page) adds the full update.

-- name: GetUserPreferences :one
SELECT * FROM user_preferences WHERE user_id = ?;

-- name: SetUserTheme :exec
INSERT INTO user_preferences (user_id, theme, updated_at)
VALUES (sqlc.arg(user_id), sqlc.arg(theme), sqlc.arg(now))
ON CONFLICT (user_id) DO UPDATE SET theme = excluded.theme, updated_at = excluded.updated_at;
