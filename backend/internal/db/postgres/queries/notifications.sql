-- In-app notifications (migration 00011). A notification is shown only while
-- its note is active and the user can still read it (at its location, permissions.sql).
-- One about a webhook (kind 'webhook_disabled', v9.0.0) has a webhook_id instead of
-- a document_id and is shown to the webhook's owner, for an instance-wide one to admins.

-- name: CreateMentionNotification :execrows
-- Notifies user_id that actor_id mentioned them in document_id, if the user
-- is active and can read the note at its location, and has no unread mention
-- notification for the note yet (autosaves must not stack them). Users whose
-- notify_mention preference is 'off' are skipped (NULL: notify_default_on,
-- 1 = in_app).
INSERT INTO notifications (user_id, kind, document_id, actor_id, created_at)
SELECT u.id, 'mention', d.id, sqlc.arg(actor_id), sqlc.arg(now)
FROM users u, documents d
JOIN projects c ON c.id = d.project_id
WHERE u.id = sqlc.arg(user_id) AND d.id = sqlc.arg(document_id) AND u.disabled_at IS NULL
  AND COALESCE((SELECT CAST(up.notify_mention = 'in_app' AS INTEGER) FROM user_preferences up WHERE up.user_id = u.id),
               CAST(sqlc.arg(notify_default_on) AS BIGINT)) = 1
  AND (c.owner_id = u.id
       OR EXISTS (SELECT 1 FROM user_roles ur WHERE ur.user_id = u.id AND ur.role_id = 1)
       OR COALESCE((SELECT MAX(COALESCE(
            (SELECT cg.lvl FROM acl_collection_grants cg
             WHERE cg.user_id = pg.user_id AND cg.kind = pg.kind AND cg.subject_id = pg.subject_id
               AND cg.collection_id = d.collection_id),
            pg.lvl))
          FROM acl_project_grants pg
          WHERE pg.user_id = u.id AND pg.project_id = c.id), 0) >= 2)
  AND NOT EXISTS (
        SELECT 1 FROM notifications n
        WHERE n.user_id = u.id AND n.document_id = d.id AND n.kind = 'mention' AND n.read_at IS NULL
  );

-- name: DeleteUnreadMentionNotifications :exec
-- The mention was removed before the user saw it (e.g. "@vu" while typing "@vuk").
DELETE FROM notifications
WHERE user_id = sqlc.arg(user_id) AND document_id = CAST(sqlc.arg(document_id) AS BIGINT)
  AND kind = 'mention' AND read_at IS NULL;

-- name: ListNotifications :many
-- One page of a user's notifications, newest first (before_id = 0: first page),
-- that arrived in [from_ms, to_ms) (0 and the max int64 when unbounded).
SELECT n.id, n.kind, n.created_at, n.read_at, n.document_id, CAST(COALESCE(d.title, '') AS TEXT) AS document_title,
       n.webhook_id, CAST(COALESCE(w.name, '') AS TEXT) AS webhook_name, w.user_id AS webhook_user_id,
       n.actor_id, CAST(COALESCE(a.username, '') AS TEXT) AS actor_username
FROM notifications n
LEFT JOIN documents d ON d.id = n.document_id
LEFT JOIN projects c ON c.id = d.project_id
LEFT JOIN webhooks w ON w.id = n.webhook_id
LEFT JOIN users a ON a.id = n.actor_id
WHERE n.user_id = sqlc.arg(user_id)
  AND (0 = CAST(sqlc.arg(before_id) AS BIGINT) OR n.id < sqlc.arg(before_id))
  AND n.created_at >= sqlc.arg(from_ms) AND n.created_at < sqlc.arg(to_ms)
  AND ((n.document_id IS NOT NULL AND d.archived_at IS NULL
        AND (c.owner_id = sqlc.arg(user_id) OR 1 = CAST(sqlc.arg(is_admin) AS BIGINT) OR COALESCE((SELECT MAX(COALESCE(
            (SELECT cg.lvl FROM acl_collection_grants cg
             WHERE cg.user_id = pg.user_id AND cg.kind = pg.kind AND cg.subject_id = pg.subject_id
               AND cg.collection_id = d.collection_id),
            pg.lvl))
          FROM acl_project_grants pg
          WHERE pg.user_id = sqlc.arg(user_id) AND pg.project_id = c.id), 0) >= 2))
       OR w.user_id = n.user_id OR (w.id IS NOT NULL AND w.user_id IS NULL AND 1 = CAST(sqlc.arg(is_admin) AS BIGINT)))
ORDER BY n.id DESC
LIMIT sqlc.arg(lim)::bigint;

-- name: CountUnreadNotifications :one
-- Unread ones, and unseen ones (arrived since the panel was last opened,
-- read or not: opening the note does not clear the bell's badge).
SELECT CAST(COALESCE(SUM((n.read_at IS NULL)::integer), 0) AS BIGINT) AS unread,
       CAST(COALESCE(SUM((n.seen_at IS NULL)::integer), 0) AS BIGINT) AS unseen
FROM notifications n
LEFT JOIN documents d ON d.id = n.document_id
LEFT JOIN projects c ON c.id = d.project_id
LEFT JOIN webhooks w ON w.id = n.webhook_id
WHERE n.user_id = sqlc.arg(user_id) AND (n.read_at IS NULL OR n.seen_at IS NULL)
  AND ((n.document_id IS NOT NULL AND d.archived_at IS NULL
        AND (c.owner_id = sqlc.arg(user_id) OR 1 = CAST(sqlc.arg(is_admin) AS BIGINT) OR COALESCE((SELECT MAX(COALESCE(
            (SELECT cg.lvl FROM acl_collection_grants cg
             WHERE cg.user_id = pg.user_id AND cg.kind = pg.kind AND cg.subject_id = pg.subject_id
               AND cg.collection_id = d.collection_id),
            pg.lvl))
          FROM acl_project_grants pg
          WHERE pg.user_id = sqlc.arg(user_id) AND pg.project_id = c.id), 0) >= 2))
       OR w.user_id = n.user_id OR (w.id IS NOT NULL AND w.user_id IS NULL AND 1 = CAST(sqlc.arg(is_admin) AS BIGINT)));

-- name: ListUnreadNotificationTimes :many
-- created_at of user_id's unread notifications in [from_ms, to_ms) whose
-- note is active and readable: the calendar marks those days (v7.0.0).
SELECT n.created_at
FROM notifications n
LEFT JOIN documents d ON d.id = n.document_id
LEFT JOIN projects c ON c.id = d.project_id
LEFT JOIN webhooks w ON w.id = n.webhook_id
WHERE n.user_id = sqlc.arg(user_id) AND n.read_at IS NULL
  AND n.created_at >= sqlc.arg(from_ms) AND n.created_at < sqlc.arg(to_ms)
  AND ((n.document_id IS NOT NULL AND d.archived_at IS NULL
        AND (c.owner_id = sqlc.arg(user_id) OR 1 = CAST(sqlc.arg(is_admin) AS BIGINT) OR COALESCE((SELECT MAX(COALESCE(
            (SELECT cg.lvl FROM acl_collection_grants cg
             WHERE cg.user_id = pg.user_id AND cg.kind = pg.kind AND cg.subject_id = pg.subject_id
               AND cg.collection_id = d.collection_id),
            pg.lvl))
          FROM acl_project_grants pg
          WHERE pg.user_id = sqlc.arg(user_id) AND pg.project_id = c.id), 0) >= 2))
       OR w.user_id = n.user_id OR (w.id IS NOT NULL AND w.user_id IS NULL AND 1 = CAST(sqlc.arg(is_admin) AS BIGINT)));

-- name: MarkNotificationsRead :execrows
-- Marks one notification (id) or all of them (id = 0) read. Seen is separate:
-- only opening the panel clears the bell's badge.
UPDATE notifications SET read_at = sqlc.arg(now)
WHERE user_id = sqlc.arg(user_id) AND read_at IS NULL
  AND (0 = CAST(sqlc.arg(id) AS BIGINT) OR id = sqlc.arg(id));

-- name: MarkDocumentNotificationsRead :exec
-- Opening the note marks its notifications read.
UPDATE notifications SET read_at = sqlc.arg(now)
WHERE user_id = sqlc.arg(user_id) AND document_id = CAST(sqlc.arg(document_id) AS BIGINT) AND read_at IS NULL;

-- name: MarkNotificationsSeen :exec
-- The user opened the notification panel: everything there now is seen.
UPDATE notifications SET seen_at = sqlc.arg(now)
WHERE user_id = sqlc.arg(user_id) AND seen_at IS NULL;

-- name: DeleteNotification :execrows
-- The user dismissed one notification from the panel.
DELETE FROM notifications WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id);

-- name: DeleteOldNotifications :execrows
DELETE FROM notifications WHERE created_at < sqlc.arg(cutoff);

-- Note subscriptions (migration 00013).

-- name: SubscribeDocument :exec
INSERT INTO document_subscriptions (user_id, document_id, created_at)
VALUES (sqlc.arg(user_id), sqlc.arg(document_id), sqlc.arg(now))
ON CONFLICT (document_id, user_id) DO NOTHING;

-- name: UnsubscribeDocument :exec
DELETE FROM document_subscriptions
WHERE user_id = sqlc.arg(user_id) AND document_id = sqlc.arg(document_id);

-- name: IsSubscribed :one
SELECT EXISTS (
    SELECT 1 FROM document_subscriptions
    WHERE user_id = sqlc.arg(user_id) AND document_id = sqlc.arg(document_id)
) AS subscribed;

-- name: CreateChangeNotifications :exec
-- Notifies the subscribers of document_id (except the actor) who are active
-- and can read the note that actor_id changed it. A subscriber keeps one
-- unread change notification per note: the new row replaces the old one
-- (DeleteStaleChangeNotifications) and stays seen while the edits continue
-- within gap ms of the last one, so autosaves don't re-light the bell.
-- Subscribers whose notify_change preference is 'off' are skipped (NULL:
-- notify_default_on, 1 = in_app).
INSERT INTO notifications (user_id, kind, document_id, actor_id, created_at, seen_at)
SELECT s.user_id, 'change', d.id, sqlc.arg(actor_id), sqlc.arg(now),
       (SELECT CASE WHEN sqlc.arg(now) - n.created_at < sqlc.arg(gap) THEN n.seen_at END
        FROM notifications n
        WHERE n.user_id = s.user_id AND n.document_id = d.id AND n.kind = 'change' AND n.read_at IS NULL
        ORDER BY n.id DESC LIMIT 1)
FROM document_subscriptions s
JOIN users u ON u.id = s.user_id
JOIN documents d ON d.id = s.document_id
JOIN projects c ON c.id = d.project_id
WHERE s.document_id = sqlc.arg(document_id) AND s.user_id != sqlc.arg(actor_id) AND u.disabled_at IS NULL
  AND COALESCE((SELECT CAST(up.notify_change = 'in_app' AS INTEGER) FROM user_preferences up WHERE up.user_id = u.id),
               CAST(sqlc.arg(notify_default_on) AS BIGINT)) = 1
  AND (c.owner_id = u.id
       OR EXISTS (SELECT 1 FROM user_roles ur WHERE ur.user_id = u.id AND ur.role_id = 1)
       OR COALESCE((SELECT MAX(COALESCE(
            (SELECT cg.lvl FROM acl_collection_grants cg
             WHERE cg.user_id = pg.user_id AND cg.kind = pg.kind AND cg.subject_id = pg.subject_id
               AND cg.collection_id = d.collection_id),
            pg.lvl))
          FROM acl_project_grants pg
          WHERE pg.user_id = u.id AND pg.project_id = c.id), 0) >= 2);

-- name: DeleteStaleChangeNotifications :exec
-- Keeps only the newest unread change notification per user for document_id.
DELETE FROM notifications
WHERE id IN (
    SELECT o.id FROM notifications o
    WHERE o.document_id = CAST(sqlc.arg(document_id) AS BIGINT) AND o.kind = 'change' AND o.read_at IS NULL
      AND o.id < (SELECT MAX(m.id) FROM notifications m
                  WHERE m.user_id = o.user_id AND m.document_id = o.document_id
                    AND m.kind = 'change' AND m.read_at IS NULL)
);
