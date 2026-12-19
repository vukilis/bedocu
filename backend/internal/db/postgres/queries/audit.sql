-- Audit log (User Logs). Writes come in batches from internal/audit's
-- buffered writer; reads are keyset-paginated by (created_at, id) descending.

-- name: InsertAuditLog :exec
-- user_id goes through a lookup so an entry for a user deleted before the
-- batch was flushed is stored as NULL ("deleted user") instead of failing
-- the foreign key and losing the whole batch.
INSERT INTO audit_logs (user_id, created_at, level, category, action, target_type, target_id, ip, meta_json)
VALUES ((SELECT u.id FROM users u WHERE u.id = sqlc.narg(user_id)), sqlc.arg(created_at), sqlc.arg(level),
        sqlc.arg(category), sqlc.arg(action), sqlc.arg(target_type), sqlc.arg(target_id), sqlc.arg(ip),
        sqlc.arg(meta_json));

-- name: ListAuditLogs :many
-- Every user's entries (admin view), newest first. Uses audit_logs_created_at.
-- Entries strictly before (before_at, before_id) and at or after from_at;
-- level / category / action '' = any.
SELECT l.id, l.user_id, l.created_at, l.level, l.category, l.action, l.target_type, l.target_id, l.ip, l.meta_json,
       CAST(COALESCE(u.username, '') AS TEXT) AS username
FROM audit_logs l
LEFT JOIN users u ON u.id = l.user_id
WHERE l.created_at <= sqlc.arg(before_at)
  AND (l.created_at < sqlc.arg(before_at) OR l.id < sqlc.arg(before_id))
  AND l.created_at >= sqlc.arg(from_at)
  AND (CAST(sqlc.arg(level) AS TEXT) = '' OR l.level = sqlc.arg(level))
  AND (CAST(sqlc.arg(category) AS TEXT) = '' OR l.category = sqlc.arg(category))
  AND (CAST(sqlc.arg(action) AS TEXT) = '' OR l.action = sqlc.arg(action))
ORDER BY l.created_at DESC, l.id DESC
LIMIT sqlc.arg(lim)::bigint;

-- name: ListUserAuditLogs :many
-- One user's entries, newest first. Uses audit_logs_user_created.
SELECT l.id, l.user_id, l.created_at, l.level, l.category, l.action, l.target_type, l.target_id, l.ip, l.meta_json,
       CAST(COALESCE(u.username, '') AS TEXT) AS username
FROM audit_logs l
LEFT JOIN users u ON u.id = l.user_id
WHERE l.user_id = sqlc.arg(user_id)
  AND l.created_at <= sqlc.arg(before_at)
  AND (l.created_at < sqlc.arg(before_at) OR l.id < sqlc.arg(before_id))
  AND l.created_at >= sqlc.arg(from_at)
  AND (CAST(sqlc.arg(level) AS TEXT) = '' OR l.level = sqlc.arg(level))
  AND (CAST(sqlc.arg(category) AS TEXT) = '' OR l.category = sqlc.arg(category))
  AND (CAST(sqlc.arg(action) AS TEXT) = '' OR l.action = sqlc.arg(action))
ORDER BY l.created_at DESC, l.id DESC
LIMIT sqlc.arg(lim)::bigint;

-- name: DeleteAuditLogsBefore :execrows
-- Retention: deletes at most lim entries older than before (called in a loop
-- so the write lock is held only briefly).
DELETE FROM audit_logs
WHERE id IN (SELECT a.id FROM audit_logs a WHERE a.created_at < sqlc.arg(before) LIMIT sqlc.arg(lim)::bigint);
