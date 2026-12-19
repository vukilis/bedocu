-- Linked sign-in identities (v5.0.0, migration identities) and email
-- sign-up codes. email_signups.email is stored lowercased.

-- name: CreateUserIdentity :exec
INSERT INTO user_identities (user_id, provider, subject, email, created_at, last_used_at)
VALUES (sqlc.arg(user_id), sqlc.arg(provider), sqlc.arg(subject), sqlc.arg(email), sqlc.arg(now), sqlc.arg(now));

-- name: GetUserIdentityBySubject :one
SELECT * FROM user_identities WHERE provider = sqlc.arg(provider) AND subject = sqlc.arg(subject);

-- name: ListUserIdentities :many
SELECT * FROM user_identities WHERE user_id = sqlc.arg(user_id) ORDER BY created_at, id;

-- name: TouchUserIdentity :exec
-- A sign-in through the identity: refresh the reported address.
UPDATE user_identities SET email = sqlc.arg(email), last_used_at = sqlc.arg(now) WHERE id = sqlc.arg(id);

-- name: DeleteUserIdentity :execrows
DELETE FROM user_identities WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id);

-- name: CountActiveAdminsWithIdentity :one
-- Active admins with a linked identity of a provider (lockout notice).
SELECT COUNT(DISTINCT u.id) FROM users u
JOIN user_roles ur ON ur.user_id = u.id AND ur.role_id = 1
JOIN user_identities i ON i.user_id = u.id AND i.provider = sqlc.arg(provider)
WHERE u.disabled_at IS NULL;

-- name: CreateEmailSignup :exec
INSERT INTO email_signups (email, token_hash, created_at, expires_at)
VALUES (sqlc.arg(email), sqlc.arg(token_hash), sqlc.arg(now), sqlc.arg(expires_at));

-- name: RevokeEmailSignups :exec
-- A new sign-up code replaces the address's earlier unused ones.
UPDATE email_signups SET used_at = sqlc.arg(now) WHERE email = sqlc.arg(email) AND used_at IS NULL;

-- name: CountEmailSignupsSince :one
SELECT COUNT(*) FROM email_signups WHERE email = sqlc.arg(email) AND created_at >= sqlc.arg(since);

-- name: GetLiveEmailSignup :one
SELECT * FROM email_signups
WHERE email = sqlc.arg(email) AND used_at IS NULL AND expires_at > sqlc.arg(now)
ORDER BY created_at DESC, id DESC
LIMIT 1;

-- name: AddEmailSignupAttempt :exec
UPDATE email_signups SET attempts = attempts + 1 WHERE id = sqlc.arg(id);

-- name: UseEmailSignup :execrows
UPDATE email_signups SET used_at = sqlc.arg(now) WHERE id = sqlc.arg(id) AND used_at IS NULL;

-- name: DeleteExpiredEmailSignups :execrows
DELETE FROM email_signups WHERE expires_at < sqlc.arg(before);

-- name: ListIdentityStatsByProvider :many
-- Admin, Authentication: linked identities per provider key and when one
-- was last used (0 = never).
SELECT provider, COUNT(*) AS identities,
       CAST(COALESCE(MAX(last_used_at), 0) AS INTEGER) AS last_used_at
FROM user_identities GROUP BY provider;

-- name: ListIdentityProviderUsers :many
-- Admin, Authentication overview: which active users have an identity of
-- which provider.
SELECT DISTINCT i.user_id, i.provider FROM user_identities i
JOIN users u ON u.id = i.user_id
WHERE u.disabled_at IS NULL;

-- name: ListActiveUserSignInFacts :many
-- Admin, Authentication overview: per active user, what a sign-in method
-- could use (password, verified email, passkey) and whether TOTP is on.
SELECT u.id, u.username,
       CAST(CASE WHEN u.password_hash <> '' THEN 1 ELSE 0 END AS INTEGER) AS has_password,
       CAST(CASE WHEN u.email <> '' AND u.email_verified_at IS NOT NULL THEN 1 ELSE 0 END AS INTEGER) AS has_verified_email,
       CAST(CASE WHEN EXISTS (SELECT 1 FROM passkeys p WHERE p.user_id = u.id) THEN 1 ELSE 0 END AS INTEGER) AS has_passkey,
       CAST(CASE WHEN EXISTS (SELECT 1 FROM user_totp t WHERE t.user_id = u.id AND t.enabled_at IS NOT NULL) THEN 1 ELSE 0 END AS INTEGER) AS has_totp,
       CAST(CASE WHEN EXISTS (SELECT 1 FROM user_roles ur WHERE ur.user_id = u.id AND ur.role_id = 1) THEN 1 ELSE 0 END AS INTEGER) AS is_admin
FROM users u
WHERE u.disabled_at IS NULL
ORDER BY u.id;
