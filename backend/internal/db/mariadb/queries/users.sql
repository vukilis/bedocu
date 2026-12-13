-- User queries used by auth (login, bootstrap, reset-admin, /me).
-- User management (Phase 6) adds its own queries here.

-- name: CountUsers :one
SELECT COUNT(*) FROM users;

-- name: GetUserByUsername :one
-- username is COLLATE NOCASE, so the lookup is case-insensitive.
SELECT * FROM users WHERE username = ?;

-- name: GetUserByID :one
SELECT * FROM users WHERE id = ?;

-- name: CreateUserExec :execlastid
-- MariaDB has no RETURNING here: the adapter's CreateUser reads the row back
-- with GetUserByID.
INSERT INTO users (username, email, display_name, password_hash, created_at, updated_at, password_changed_at)
VALUES (sqlc.arg(username), sqlc.arg(email), sqlc.arg(display_name), sqlc.arg(password_hash),
        sqlc.arg(now), sqlc.arg(now), sqlc.arg(now));

-- name: SetUserPassword :exec
-- A real password change (reset-admin, settings): bumps password_changed_at.
UPDATE users
SET password_hash = sqlc.arg(password_hash), password_changed_at = sqlc.arg(now), updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id);

-- name: RehashUserPassword :exec
-- Transparent upgrade of the hash parameters on login; not a password change.
UPDATE users SET password_hash = sqlc.arg(password_hash) WHERE id = sqlc.arg(id);

-- name: EnableUser :exec
UPDATE users SET disabled_at = NULL, updated_at = sqlc.arg(now) WHERE id = sqlc.arg(id) AND disabled_at IS NOT NULL;

-- ---------------------------------------------------------------- Phase 6:
-- user management (admin panel).

-- name: ListUsersAdmin :many
-- Users for the admin panel, keyset-paginated by id (after_id = 0: first
-- page). only_id (0 = all) restricts it to one user. roles is
-- "<id>\x1e<name>" pairs joined with \x1f.
SELECT u.id, u.username, u.email, u.display_name, u.disabled_at, u.created_at,
       CONCAT('', (SELECT COALESCE(SUBSTRING(GROUP_CONCAT(CONCAT(CHAR(31 USING utf8mb4), r.id, CHAR(30 USING utf8mb4), r.name) SEPARATOR ''), 2), '')
        FROM user_roles ur JOIN roles r ON r.id = ur.role_id
        WHERE ur.user_id = u.id)) AS roles,
       CAST(COALESCE((SELECT MAX(s.last_seen_at) FROM sessions s WHERE s.user_id = u.id), 0) AS SIGNED) AS last_seen_at,
       (SELECT COUNT(*) FROM sessions s WHERE s.user_id = u.id) AS session_count,
       (SELECT COUNT(*) FROM projects c WHERE c.owner_id = u.id) AS project_count
FROM users u
WHERE u.id > sqlc.arg(after_id)
  AND (0 = CAST(sqlc.arg(only_id) AS SIGNED) OR u.id = sqlc.arg(only_id))
ORDER BY u.id
LIMIT ?;

-- name: UsernameTaken :one
SELECT EXISTS (SELECT 1 FROM users WHERE username = ?) AS taken;

-- name: IsActiveAdmin :one
SELECT EXISTS (
    SELECT 1 FROM users u
    JOIN user_roles ur ON ur.user_id = u.id AND ur.role_id = 1
    WHERE u.id = ? AND u.disabled_at IS NULL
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
UPDATE users SET disabled_at = sqlc.narg(now), updated_at = sqlc.narg(now)
WHERE id = sqlc.arg(id) AND disabled_at IS NULL;

-- name: DeleteUser :execrows
-- Projects must be transferred first (projects.owner_id has no ON DELETE
-- action); documents, versions, attachments and logs keep their rows with
-- the user reference set to NULL ("deleted user").
DELETE FROM users WHERE id = ?;

-- ---------------------------------------------------------------- Phase 7:
-- self-service profile (Settings).

-- name: UpdateUserProfile :exec
UPDATE users
SET username = sqlc.arg(username), email = sqlc.arg(email), display_name = sqlc.arg(display_name),
    updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id);

-- name: UsernameTakenByOther :one
SELECT EXISTS (SELECT 1 FROM users WHERE username = sqlc.arg(username) AND id <> sqlc.arg(id)) AS taken;

-- name: SetUserAvatar :exec
-- avatar_path is relative to paths.data ('' = generated initials avatar).
UPDATE users SET avatar_path = sqlc.arg(avatar_path), updated_at = sqlc.arg(now) WHERE id = sqlc.arg(id);
