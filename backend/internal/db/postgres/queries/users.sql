-- User queries used by auth (login, bootstrap, reset-admin, /me).
-- User management (Phase 6) adds its own queries here.

-- name: CountUsers :one
SELECT COUNT(*) FROM users;

-- name: GetUserByUsername :one
-- username is case-insensitive (lower(), like SQLite NOCASE).
SELECT * FROM users WHERE lower(username) = lower(sqlc.arg(username)::text);

-- name: GetUserByID :one
SELECT * FROM users WHERE id = $1;

-- name: CreateUser :one
INSERT INTO users (username, email, display_name, password_hash, created_at, updated_at, password_changed_at)
VALUES (sqlc.arg(username), sqlc.arg(email), sqlc.arg(display_name), sqlc.arg(password_hash),
        sqlc.arg(now), sqlc.arg(now), sqlc.arg(now))
RETURNING *;

-- name: SetUserPassword :exec
-- A real password change (reset-admin, settings): bumps password_changed_at.
UPDATE users
SET password_hash = sqlc.arg(password_hash), password_changed_at = sqlc.arg(now), updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id);

-- name: RehashUserPassword :exec
-- Transparent upgrade of the hash parameters on login; not a password change.
UPDATE users SET password_hash = sqlc.arg(password_hash) WHERE id = sqlc.arg(id);

-- name: SetUserLastLogin :exec
-- Last sign-in time, set with every new session (kept after logout).
UPDATE users SET last_login_at = sqlc.arg(now) WHERE id = sqlc.arg(id);

-- name: EnableUser :exec
UPDATE users SET disabled_at = NULL, updated_at = sqlc.arg(now) WHERE id = sqlc.arg(id) AND disabled_at IS NOT NULL;

-- ---------------------------------------------------------------- Phase 6:
-- user management (admin panel).

-- name: ListUsersAdmin :many
-- Users for the admin panel; see the SQLite query for the parameters.
SELECT u.id, u.username, u.email, u.email_verified_at, u.display_name, u.disabled_at, u.created_at,
       u.must_change_password,
       EXISTS (SELECT 1 FROM users p WHERE p.id = u.id AND p.password_hash <> '') AS has_password,
       CAST(COALESCE((SELECT string_agg(r.id::text || chr(30) || r.name, chr(31))
                      FROM user_roles ur JOIN roles r ON r.id = ur.role_id
                      WHERE ur.user_id = u.id), '') AS TEXT) AS roles,
       CAST(COALESCE(u.last_login_at, 0) AS BIGINT) AS last_login_at,
       (SELECT COUNT(*) FROM sessions s WHERE s.user_id = u.id) AS session_count,
       (SELECT COUNT(*) FROM projects c WHERE c.owner_id = u.id) AS project_count,
       CAST(COALESCE(a.n, 0) AS BIGINT) AS attachments_count,
       CAST(COALESCE(a.bytes, 0) AS BIGINT) AS attachments_bytes
FROM users u
LEFT JOIN (SELECT uploaded_by, COUNT(*) AS n, SUM(size_bytes) AS bytes
           FROM attachments WHERE uploaded_by IS NOT NULL
           GROUP BY uploaded_by) a ON a.uploaded_by = u.id
WHERE u.id > sqlc.arg(after_id)
  AND (0 = CAST(sqlc.arg(only_id) AS BIGINT) OR u.id = sqlc.arg(only_id))
  AND (sqlc.arg(q)::text = ''
       OR strpos(lower(u.username), lower(sqlc.arg(q)::text)) > 0
       OR strpos(lower(u.display_name), lower(sqlc.arg(q)::text)) > 0
       OR strpos(lower(u.email), lower(sqlc.arg(q)::text)) > 0)
  AND (sqlc.arg(status)::text = ''
       OR (sqlc.arg(status)::text = 'active' AND u.disabled_at IS NULL)
       OR (sqlc.arg(status)::text = 'disabled' AND u.disabled_at IS NOT NULL))
  AND (0 = CAST(sqlc.arg(role_id) AS BIGINT)
       OR EXISTS (SELECT 1 FROM user_roles fr WHERE fr.user_id = u.id AND fr.role_id = sqlc.arg(role_id)))
  AND (0 = CAST(sqlc.arg(group_id) AS BIGINT)
       OR EXISTS (SELECT 1 FROM group_members fg WHERE fg.user_id = u.id AND fg.group_id = sqlc.arg(group_id)))
  AND (sqlc.arg(totp)::text = ''
       OR (sqlc.arg(totp)::text = 'on') = EXISTS (SELECT 1 FROM user_totp t WHERE t.user_id = u.id AND t.enabled_at IS NOT NULL))
  AND (sqlc.arg(last_login)::text = ''
       OR (sqlc.arg(last_login)::text = 'never' AND u.last_login_at IS NULL)
       OR (sqlc.arg(last_login)::text = 'before' AND u.last_login_at < CAST(sqlc.arg(login_before) AS BIGINT)))
ORDER BY u.id
LIMIT sqlc.arg(lim)::bigint;

-- name: UsernameTaken :one
SELECT EXISTS (SELECT 1 FROM users WHERE lower(username) = lower(sqlc.arg(username)::text)) AS taken;

-- name: IsActiveAdmin :one
SELECT EXISTS (
    SELECT 1 FROM users u
    JOIN user_roles ur ON ur.user_id = u.id AND ur.role_id = 1
    WHERE u.id = $1 AND u.disabled_at IS NULL
) AS active_admin;

-- name: CountActiveAdminsExcept :one
-- Active (not disabled) admins other than exclude_id: the last-admin guard.
SELECT COUNT(*) FROM users u
JOIN user_roles ur ON ur.user_id = u.id AND ur.role_id = 1
WHERE u.disabled_at IS NULL AND u.id <> sqlc.arg(exclude_id);

-- name: FirstAdminIDExcept :one
-- New owner of a deleted user's projects: the first admin, active ones first.
SELECT u.id FROM users u
JOIN user_roles ur ON ur.user_id = u.id AND ur.role_id = 1
WHERE u.id <> sqlc.arg(exclude_id)
ORDER BY (u.disabled_at IS NOT NULL), u.id
LIMIT 1;

-- name: DisableUser :execrows
UPDATE users SET disabled_at = sqlc.arg(now), updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id) AND disabled_at IS NULL;

-- name: DeleteUser :execrows
-- Projects must be transferred first (projects.owner_id has no ON DELETE
-- action); documents, versions, attachments and logs keep their rows with
-- the user reference set to NULL ("deleted user").
DELETE FROM users WHERE id = $1;

-- ---------------------------------------------------------------- Phase 7:
-- self-service profile (Settings).

-- name: UpdateUserProfile :exec
UPDATE users
-- A changed address (case-insensitively) is no longer verified. MariaDB
-- evaluates SET left to right, so email_verified_at comes before email.
SET email_verified_at = CASE WHEN lower(email) = lower(sqlc.arg(email)) THEN email_verified_at ELSE NULL END,
    username = sqlc.arg(username), email = sqlc.arg(email), display_name = sqlc.arg(display_name),
    updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id);

-- name: UsernameTakenByOther :one
SELECT EXISTS (SELECT 1 FROM users WHERE lower(username) = lower(sqlc.arg(username)::text) AND id <> sqlc.arg(id)) AS taken;

-- name: SetUserAvatar :exec
-- avatar_path is relative to paths.data ('' = generated initials avatar).
UPDATE users SET avatar_path = sqlc.arg(avatar_path), updated_at = sqlc.arg(now) WHERE id = sqlc.arg(id);

-- ---------------------------------------------------------------- v5.0.0:
-- unique, verified emails.

-- name: EmailTakenByOther :one
-- Emails are unique case-insensitively (id 0 = check against everyone).
SELECT EXISTS (SELECT 1 FROM users WHERE email <> '' AND lower(email) = lower(sqlc.arg(email)) AND id <> sqlc.arg(id)) AS taken;

-- name: SetUserEmail :exec
-- Admin edit: sets the address and its verification (NULL = unverified).
UPDATE users
SET email = sqlc.arg(email), email_verified_at = sqlc.narg(verified_at), updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id);

-- name: SetUserDisplayName :exec
UPDATE users SET display_name = sqlc.arg(display_name), updated_at = sqlc.arg(now) WHERE id = sqlc.arg(id);

-- name: MarkEmailVerified :execrows
-- Only while the address is still the one the code was sent to.
UPDATE users SET email_verified_at = sqlc.arg(now)
WHERE id = sqlc.arg(id) AND lower(email) = lower(sqlc.arg(email));

-- name: GetUserByVerifiedEmail :one
SELECT * FROM users
WHERE email <> '' AND lower(email) = lower(sqlc.arg(email)) AND email_verified_at IS NOT NULL;

-- name: CountActiveAdminsWithVerifiedEmail :one
-- Active admins who can use an email sign-in method (lockout notice).
SELECT COUNT(*) FROM users u
JOIN user_roles ur ON ur.user_id = u.id AND ur.role_id = 1
WHERE u.disabled_at IS NULL AND u.email <> '' AND u.email_verified_at IS NOT NULL;

-- ---------------------------------------------------------------- v6.0.0:
-- admin user management.

-- name: SetUserMustChangePassword :exec
UPDATE users SET must_change_password = sqlc.arg(must_change_password), updated_at = sqlc.arg(now) WHERE id = sqlc.arg(id);
