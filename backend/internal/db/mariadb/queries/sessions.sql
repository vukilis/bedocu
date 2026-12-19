-- Server-side sessions. Only the SHA-256 hash of the cookie token is stored.

-- name: CreateSession :execlastid
INSERT INTO sessions (token_hash, user_id, user_agent, os, browser, ip, location, method, created_at, last_seen_at, expires_at)
VALUES (sqlc.arg(token_hash), sqlc.arg(user_id), sqlc.arg(user_agent), sqlc.arg(os), sqlc.arg(browser),
        sqlc.arg(ip), sqlc.arg(location), sqlc.arg(method), sqlc.arg(now), sqlc.arg(now), sqlc.arg(expires_at));

-- name: EvictOldSessions :execrows
-- Keep only the newest max_sessions sessions of a user.
DELETE FROM sessions
WHERE sessions.user_id = sqlc.arg(user_id)
  AND sessions.id IN (
    SELECT k.id FROM (
      SELECT s.id, ROW_NUMBER() OVER (ORDER BY s.created_at DESC, s.id DESC) AS rn
      FROM sessions s
      WHERE s.user_id = sqlc.arg(user_id)
    ) k
    WHERE k.rn > CAST(sqlc.arg(max_sessions) AS SIGNED)
  );

-- name: GetSessionWithUser :one
-- One round trip per authenticated request: session, user and role names
-- (joined with the unit separator 0x1f).
SELECT s.id AS session_id, s.user_id, s.created_at, s.last_seen_at, s.expires_at,
       u.username, u.email, u.email_verified_at, u.display_name, u.avatar_path, u.disabled_at, u.must_change_password,
       EXISTS (SELECT 1 FROM users p WHERE p.id = u.id AND p.password_hash <> '') AS has_password,
       CONCAT('', (SELECT COALESCE(SUBSTRING(GROUP_CONCAT(CONCAT(CHAR(31 USING utf8mb4), r.name) SEPARATOR ''), 2), '')
        FROM user_roles ur JOIN roles r ON r.id = ur.role_id
        WHERE ur.user_id = s.user_id)) AS role_names
FROM sessions s
JOIN users u ON u.id = s.user_id
WHERE s.token_hash = ?;

-- name: TouchSession :exec
UPDATE sessions SET last_seen_at = sqlc.arg(now) WHERE id = sqlc.arg(id);

-- name: DeleteSession :exec
DELETE FROM sessions WHERE id = ?;

-- name: DeleteUserSessions :execrows
DELETE FROM sessions WHERE user_id = ?;

-- name: DeleteExpiredSessions :execrows
-- Absolute TTL passed, or idle for longer than the idle timeout.
DELETE FROM sessions WHERE expires_at <= sqlc.arg(now) OR last_seen_at <= sqlc.arg(idle_before);

-- name: ListUserSessions :many
-- Live sessions of one user, most recently active first (admin panel, settings).
SELECT id, user_id, user_agent, os, browser, ip, location, method, created_at, last_seen_at, expires_at
FROM sessions
WHERE user_id = sqlc.arg(user_id) AND expires_at > sqlc.arg(now)
ORDER BY last_seen_at DESC, id DESC;

-- name: DeleteUserSession :execrows
DELETE FROM sessions WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id);

-- name: DeleteUserSessionsExcept :execrows
-- Revoke every session of a user except keep_id (0 = revoke all).
DELETE FROM sessions WHERE user_id = sqlc.arg(user_id) AND id <> sqlc.arg(keep_id);
