-- Embed providers switched by an admin (v9.0.0, migration embeds).

-- name: ListEmbedProviders :many
SELECT e.provider, e.enabled, e.updated_by, e.updated_at, COALESCE(u.username, '') AS updated_by_username
FROM embed_providers e
LEFT JOIN users u ON u.id = e.updated_by
ORDER BY e.provider;

-- name: SetEmbedProvider :exec
INSERT INTO embed_providers (provider, enabled, updated_by, updated_at)
VALUES (sqlc.arg(provider), sqlc.arg(enabled), sqlc.arg(updated_by), sqlc.arg(now))
ON CONFLICT (provider) DO UPDATE SET
    enabled = excluded.enabled, updated_by = excluded.updated_by, updated_at = excluded.updated_at;

-- name: DeleteEmbedProvider :execrows
DELETE FROM embed_providers WHERE provider = sqlc.arg(provider);
