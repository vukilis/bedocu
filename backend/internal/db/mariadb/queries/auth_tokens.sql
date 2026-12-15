-- One-time email codes, magic links and email verification codes
-- (v5.0.0, migration email_auth). Only hashes are stored.

-- name: CreateAuthToken :exec
INSERT INTO auth_tokens (user_id, purpose, token_hash, email, browser_hash, created_at, expires_at)
VALUES (sqlc.arg(user_id), sqlc.arg(purpose), sqlc.arg(token_hash), sqlc.arg(email), sqlc.narg(browser_hash),
        sqlc.arg(now), sqlc.arg(expires_at));

-- name: RevokeAuthTokens :exec
-- A new code or link replaces the user's earlier unused ones of that purpose.
UPDATE auth_tokens SET used_at = sqlc.arg(now)
WHERE user_id = sqlc.arg(user_id) AND purpose = sqlc.arg(purpose) AND used_at IS NULL;

-- name: CountAuthTokensSince :one
-- How many codes or links of a purpose a user was sent since a time (send limit).
SELECT COUNT(*) FROM auth_tokens
WHERE user_id = sqlc.arg(user_id) AND purpose = sqlc.arg(purpose) AND created_at >= sqlc.arg(since);

-- name: GetLiveAuthToken :one
-- The user's newest unused, unexpired token of a purpose (codes).
SELECT * FROM auth_tokens
WHERE user_id = sqlc.arg(user_id) AND purpose = sqlc.arg(purpose)
  AND used_at IS NULL AND expires_at > sqlc.arg(now)
ORDER BY created_at DESC, id DESC
LIMIT 1;

-- name: GetAuthTokenByHash :one
-- An unused, unexpired token by its hash (magic links).
SELECT * FROM auth_tokens
WHERE token_hash = sqlc.arg(token_hash) AND purpose = sqlc.arg(purpose)
  AND used_at IS NULL AND expires_at > sqlc.arg(now)
LIMIT 1;

-- name: AddAuthTokenAttempt :exec
UPDATE auth_tokens SET attempts = attempts + 1 WHERE id = sqlc.arg(id);

-- name: UseAuthToken :execrows
-- Marks a token used; 0 rows = someone else used it first.
UPDATE auth_tokens SET used_at = sqlc.arg(now) WHERE id = sqlc.arg(id) AND used_at IS NULL;

-- name: DeleteExpiredAuthTokens :execrows
DELETE FROM auth_tokens WHERE expires_at < sqlc.arg(before);
