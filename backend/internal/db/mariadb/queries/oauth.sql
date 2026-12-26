-- OAuth applications (v9.0.0, migration oauth): bedocu as the provider.

-- name: ListOAuthApps :many
SELECT a.*, COALESCE(u.username, '') AS creator
FROM oauth_apps a
LEFT JOIN users u ON u.id = a.created_by
ORDER BY a.created_at, a.id;

-- name: ListOAuthAppStats :many
-- How many users authorized each app and when it was last used (0 = never).
SELECT app_id, COUNT(*) AS users,
       CAST(COALESCE(MAX(last_used_at), 0) AS SIGNED) AS last_used_at
FROM oauth_grants GROUP BY app_id;

-- name: GetOAuthApp :one
SELECT * FROM oauth_apps WHERE id = sqlc.arg(id);

-- name: GetOAuthAppByClientID :one
SELECT * FROM oauth_apps WHERE client_id = sqlc.arg(client_id);

-- name: CreateOAuthApp :execlastid
INSERT INTO oauth_apps (name, client_id, client_secret_hash, redirect_uris, created_by, created_at, updated_at)
VALUES (sqlc.arg(name), sqlc.arg(client_id), sqlc.arg(client_secret_hash), sqlc.arg(redirect_uris),
        sqlc.narg(created_by), sqlc.arg(now), sqlc.arg(now));

-- name: UpdateOAuthApp :exec
UPDATE oauth_apps SET name = sqlc.arg(name), redirect_uris = sqlc.arg(redirect_uris),
                      disabled_at = sqlc.narg(disabled_at), updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id);

-- name: SetOAuthAppSecret :exec
UPDATE oauth_apps SET client_secret_hash = sqlc.arg(client_secret_hash), updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id);

-- name: SetOAuthAppLogo :exec
UPDATE oauth_apps SET logo = sqlc.narg(logo), updated_at = sqlc.arg(now) WHERE id = sqlc.arg(id);

-- name: ListOAuthAppLogos :many
SELECT logo FROM oauth_apps WHERE logo IS NOT NULL;

-- name: DeleteOAuthApp :exec
DELETE FROM oauth_apps WHERE id = sqlc.arg(id);

-- name: GetOAuthGrant :one
SELECT * FROM oauth_grants WHERE app_id = sqlc.arg(app_id) AND user_id = sqlc.arg(user_id);

-- name: CreateOAuthGrant :execlastid
INSERT INTO oauth_grants (app_id, user_id, scopes, created_at)
VALUES (sqlc.arg(app_id), sqlc.arg(user_id), sqlc.arg(scopes), sqlc.arg(now));

-- name: SetOAuthGrantScopes :exec
UPDATE oauth_grants SET scopes = sqlc.arg(scopes) WHERE id = sqlc.arg(id);

-- name: TouchOAuthGrant :exec
UPDATE oauth_grants SET last_used_at = sqlc.arg(now) WHERE id = sqlc.arg(id);

-- name: ListUserOAuthGrants :many
-- The apps a user authorized, newest first.
SELECT g.*, a.name AS app_name, a.logo AS app_logo, a.disabled_at AS app_disabled_at
FROM oauth_grants g
JOIN oauth_apps a ON a.id = g.app_id
WHERE g.user_id = sqlc.arg(user_id)
ORDER BY g.created_at DESC, g.id DESC;

-- name: ListAppOAuthGrants :many
-- The users who authorized an app.
SELECT g.*, u.username, u.display_name
FROM oauth_grants g
JOIN users u ON u.id = g.user_id
WHERE g.app_id = sqlc.arg(app_id)
ORDER BY u.username, g.id;

-- name: DeleteOAuthGrant :exec
DELETE FROM oauth_grants WHERE id = sqlc.arg(id);

-- name: DeleteUserOAuthGrants :execrows
DELETE FROM oauth_grants WHERE user_id = sqlc.arg(user_id);

-- name: CreateOAuthCode :exec
INSERT INTO oauth_codes (code_hash, grant_id, scopes, redirect_uri, code_challenge, created_at, expires_at)
VALUES (sqlc.arg(code_hash), sqlc.arg(grant_id), sqlc.arg(scopes), sqlc.arg(redirect_uri),
        sqlc.arg(code_challenge), sqlc.arg(now), sqlc.arg(expires_at));

-- name: GetOAuthCode :one
SELECT c.*, g.app_id, g.user_id, u.disabled_at AS user_disabled_at
FROM oauth_codes c
JOIN oauth_grants g ON g.id = c.grant_id
JOIN users u ON u.id = g.user_id
WHERE c.code_hash = sqlc.arg(code_hash);

-- name: UseOAuthCode :exec
UPDATE oauth_codes SET used_at = sqlc.arg(now) WHERE code_hash = sqlc.arg(code_hash);

-- name: DeleteExpiredOAuthCodes :execrows
DELETE FROM oauth_codes WHERE expires_at < sqlc.arg(before);

-- name: CreateOAuthToken :exec
INSERT INTO oauth_tokens (grant_id, kind, token_hash, code_hash, scopes, created_at, expires_at)
VALUES (sqlc.arg(grant_id), sqlc.arg(kind), sqlc.arg(token_hash), sqlc.arg(code_hash), sqlc.arg(scopes),
        sqlc.arg(now), sqlc.arg(expires_at));

-- name: GetOAuthToken :one
SELECT t.*, g.app_id, g.user_id, u.disabled_at AS user_disabled_at
FROM oauth_tokens t
JOIN oauth_grants g ON g.id = t.grant_id
JOIN users u ON u.id = g.user_id
WHERE t.token_hash = sqlc.arg(token_hash);

-- name: UseOAuthToken :exec
-- A refresh token exchanged for a new one: the first use counts.
UPDATE oauth_tokens SET used_at = sqlc.arg(now) WHERE id = sqlc.arg(id) AND used_at IS NULL;

-- name: DeleteOAuthToken :exec
DELETE FROM oauth_tokens WHERE id = sqlc.arg(id);

-- name: DeleteOAuthTokensOfCode :execrows
-- Every token that goes back to one authorization code.
DELETE FROM oauth_tokens WHERE grant_id = sqlc.arg(grant_id) AND code_hash = sqlc.arg(code_hash);

-- name: DeleteExpiredOAuthTokens :execrows
DELETE FROM oauth_tokens WHERE expires_at < sqlc.arg(before);

-- name: GetOAuthTokenWithUser :one
-- One round trip per Bearer request: token, grant, app, user and role names
-- (joined with the unit separator 0x1f), like GetAPIKeyWithUser.
SELECT t.kind, t.scopes, t.expires_at, t.grant_id, g.last_used_at,
       a.name AS app_name, a.disabled_at AS app_disabled_at,
       u.id AS user_id, u.username, u.email, u.email_verified_at, u.display_name, u.avatar_path, u.disabled_at, u.must_change_password,
       EXISTS (SELECT 1 FROM users p WHERE p.id = u.id AND p.password_hash <> '') AS has_password,
       CONCAT('', (SELECT COALESCE(SUBSTRING(GROUP_CONCAT(CONCAT(CHAR(31 USING utf8mb4), r.name) SEPARATOR ''), 2), '')
        FROM user_roles ur JOIN roles r ON r.id = ur.role_id
        WHERE ur.user_id = u.id)) AS role_names
FROM oauth_tokens t
JOIN oauth_grants g ON g.id = t.grant_id
JOIN oauth_apps a ON a.id = g.app_id
JOIN users u ON u.id = g.user_id
WHERE t.token_hash = sqlc.arg(token_hash);
