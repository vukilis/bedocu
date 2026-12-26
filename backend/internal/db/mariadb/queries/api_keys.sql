-- API keys (v9.0.0, migration api_keys).

-- name: CreateAPIKey :execlastid
INSERT INTO api_keys (user_id, name, prefix, key_hash, scopes, expires_at, created_at)
VALUES (sqlc.arg(user_id), sqlc.arg(name), sqlc.arg(prefix), sqlc.arg(key_hash), sqlc.arg(scopes),
        sqlc.arg(expires_at), sqlc.arg(now));

-- name: CountUserAPIKeys :one
SELECT COUNT(*) FROM api_keys WHERE user_id = sqlc.arg(user_id) AND revoked_at IS NULL;

-- name: ListUserAPIKeys :many
-- Keys that are not revoked (expired ones included), newest first.
SELECT * FROM api_keys
WHERE user_id = sqlc.arg(user_id) AND revoked_at IS NULL
ORDER BY created_at DESC, id DESC;

-- name: GetUserAPIKey :one
SELECT * FROM api_keys
WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id) AND revoked_at IS NULL;

-- name: RenameAPIKey :execrows
UPDATE api_keys SET name = sqlc.arg(name)
WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id) AND revoked_at IS NULL;

-- name: RevokeAPIKey :execrows
UPDATE api_keys SET revoked_at = sqlc.arg(now)
WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id) AND revoked_at IS NULL;

-- name: RevokeUserAPIKeys :execrows
UPDATE api_keys SET revoked_at = sqlc.arg(now)
WHERE user_id = sqlc.arg(user_id) AND revoked_at IS NULL;

-- name: TouchAPIKey :exec
UPDATE api_keys SET last_used_at = sqlc.arg(now), last_used_ip = sqlc.arg(ip) WHERE id = sqlc.arg(id);

-- name: GetAPIKeyWithUser :one
-- One round trip per Bearer request: key, user and role names (joined with
-- the unit separator 0x1f), like GetSessionWithUser.
SELECT k.id AS key_id, k.user_id, k.key_hash, k.scopes, k.expires_at, k.last_used_at, k.revoked_at,
       u.username, u.email, u.email_verified_at, u.display_name, u.avatar_path, u.disabled_at, u.must_change_password,
       EXISTS (SELECT 1 FROM users p WHERE p.id = u.id AND p.password_hash <> '') AS has_password,
       CONCAT('', (SELECT COALESCE(SUBSTRING(GROUP_CONCAT(CONCAT(CHAR(31 USING utf8mb4), r.name) SEPARATOR ''), 2), '')
        FROM user_roles ur JOIN roles r ON r.id = ur.role_id
        WHERE ur.user_id = k.user_id)) AS role_names
FROM api_keys k
JOIN users u ON u.id = k.user_id
WHERE k.prefix = sqlc.arg(prefix);
