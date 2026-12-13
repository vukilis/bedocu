-- Workspace settings (migration 00003): one row per key; a missing key means
-- the config default. internal/workspace caches them in memory.

-- name: ListWorkspaceSettings :many
SELECT key, value, updated_by, updated_at FROM workspace_settings ORDER BY key;

-- name: SetWorkspaceSetting :exec
INSERT INTO workspace_settings (key, value, updated_by, updated_at)
VALUES (sqlc.arg(setting), sqlc.arg(value), sqlc.narg(updated_by), sqlc.arg(now))
ON CONFLICT (key) DO UPDATE SET
    value      = excluded.value,
    updated_by = excluded.updated_by,
    updated_at = excluded.updated_at;

-- name: DeleteWorkspaceSetting :exec
DELETE FROM workspace_settings WHERE key = sqlc.arg(setting);
