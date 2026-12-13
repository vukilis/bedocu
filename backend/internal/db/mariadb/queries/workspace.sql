-- Workspace settings (migration 00003): one row per key; a missing key means
-- the config default. internal/workspace caches them in memory. `key` is a
-- reserved word in MariaDB.

-- name: ListWorkspaceSettings :many
SELECT `key`, value, updated_by, updated_at FROM workspace_settings ORDER BY `key`;

-- name: SetWorkspaceSetting :exec
INSERT INTO workspace_settings (`key`, value, updated_by, updated_at)
VALUES (sqlc.arg(setting), sqlc.arg(value), sqlc.narg(updated_by), sqlc.arg(now))
ON DUPLICATE KEY UPDATE
    value      = VALUES(value),
    updated_by = VALUES(updated_by),
    updated_at = VALUES(updated_at);

-- name: DeleteWorkspaceSetting :exec
DELETE FROM workspace_settings WHERE `key` = sqlc.arg(setting);
