-- Webhooks (v9.0.0, migration webhooks). owner_id 0 = the instance-wide ones
-- (user_id NULL).

-- name: CreateWebhook :one
INSERT INTO webhooks (user_id, name, url, secret, event_types, project_id, project_limited, enabled, created_by, created_at, updated_at)
VALUES (sqlc.narg(user_id), sqlc.arg(name), sqlc.arg(url), sqlc.arg(secret), sqlc.arg(event_types),
        sqlc.narg(project_id), sqlc.arg(project_limited), sqlc.arg(enabled), sqlc.narg(created_by), sqlc.arg(now), sqlc.arg(now))
RETURNING id;

-- name: CountWebhooks :one
SELECT COUNT(*) FROM webhooks
WHERE user_id = CAST(sqlc.arg(owner_id) AS BIGINT) OR (user_id IS NULL AND 0 = CAST(sqlc.arg(owner_id) AS BIGINT));

-- name: ListWebhooks :many
SELECT w.id, w.user_id, w.name, w.url, w.secret, w.event_types, w.project_id, w.project_limited, w.enabled,
       w.failure_count, w.disabled_reason, w.created_by, w.created_at, w.updated_at,
       CAST(COALESCE(p.name, '') AS TEXT) AS project_name, CAST(COALESCE(u.username, '') AS TEXT) AS created_by_username
FROM webhooks w
LEFT JOIN projects p ON p.id = w.project_id
LEFT JOIN users u ON u.id = w.created_by
WHERE w.user_id = CAST(sqlc.arg(owner_id) AS BIGINT) OR (w.user_id IS NULL AND 0 = CAST(sqlc.arg(owner_id) AS BIGINT))
ORDER BY w.id;

-- name: GetWebhook :one
SELECT * FROM webhooks
WHERE id = sqlc.arg(id)
  AND (user_id = CAST(sqlc.arg(owner_id) AS BIGINT) OR (user_id IS NULL AND 0 = CAST(sqlc.arg(owner_id) AS BIGINT)));

-- name: UpdateWebhook :exec
UPDATE webhooks SET name = sqlc.arg(name), url = sqlc.arg(url), event_types = sqlc.arg(event_types),
    project_id = sqlc.narg(project_id), project_limited = sqlc.arg(project_limited), enabled = sqlc.arg(enabled),
    failure_count = sqlc.arg(failure_count), disabled_reason = sqlc.arg(disabled_reason), updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id);

-- name: UpdateWebhookSecret :exec
UPDATE webhooks SET secret = sqlc.arg(secret), updated_at = sqlc.arg(now) WHERE id = sqlc.arg(id);

-- name: DeleteWebhook :exec
DELETE FROM webhooks WHERE id = sqlc.arg(id);

-- name: ListEnabledWebhooks :many
-- What events are matched against (cached in memory).
SELECT id, user_id, secret, event_types, project_id, project_limited FROM webhooks
WHERE enabled = true ORDER BY id;

-- name: ListEnabledWebhookIDs :many
SELECT id FROM webhooks WHERE enabled = true;

-- name: ListWebhookOwners :many
-- The owners of enabled webhooks with what decides whether they get events:
-- account state and role names (joined with 0x1f, like GetSessionWithUser).
SELECT u.id, u.username, u.disabled_at, u.must_change_password,
       EXISTS (SELECT 1 FROM users p WHERE p.id = u.id AND p.password_hash <> '') AS has_password,
       CAST(COALESCE((SELECT string_agg(r.name, chr(31))
                      FROM user_roles ur JOIN roles r ON r.id = ur.role_id
                      WHERE ur.user_id = u.id), '') AS TEXT) AS role_names
FROM users u
WHERE u.id IN (SELECT w.user_id FROM webhooks w WHERE w.enabled = true);

-- name: GetWebhookTarget :one
-- What a delivery needs, read right before sending.
SELECT w.id, w.user_id, w.name, w.url, w.secret, w.enabled, u.disabled_at,
       COALESCE(u.must_change_password, false) AS must_change_password,
       EXISTS (SELECT 1 FROM users p WHERE p.id = w.user_id AND p.password_hash <> '') AS has_password
FROM webhooks w
LEFT JOIN users u ON u.id = w.user_id
WHERE w.id = sqlc.arg(id);

-- name: BumpWebhookFailures :exec
UPDATE webhooks SET failure_count = failure_count + 1 WHERE id = sqlc.arg(id);

-- name: ResetWebhookFailures :exec
UPDATE webhooks SET failure_count = 0 WHERE id = sqlc.arg(id) AND failure_count <> 0;

-- name: GetWebhookFailures :one
SELECT failure_count FROM webhooks WHERE id = sqlc.arg(id);

-- name: DisableWebhook :execrows
-- Switched off by bedocu (reason failures or gone).
UPDATE webhooks SET enabled = false, disabled_reason = sqlc.arg(reason), updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id) AND enabled = true;

-- name: ListWebhookBacklogs :many
-- Per webhook of owner_id: deliveries still to be sent, and those of them
-- that failed before.
SELECT d.webhook_id, COUNT(*) AS pending,
       CAST(COALESCE(SUM(CASE WHEN d.attempts > 0 THEN 1 ELSE 0 END), 0) AS BIGINT) AS retrying
FROM webhook_deliveries d
JOIN webhooks w ON w.id = d.webhook_id
WHERE d.status = 'pending'
  AND (w.user_id = CAST(sqlc.arg(owner_id) AS BIGINT) OR (w.user_id IS NULL AND 0 = CAST(sqlc.arg(owner_id) AS BIGINT)))
GROUP BY d.webhook_id;

-- name: CreateWebhookDelivery :one
-- One finished-looking row for a test ping; events are inserted in bulk
-- (internal/webhooks/queue.go).
INSERT INTO webhook_deliveries (webhook_id, event_seq, event_type, payload, status, attempts, last_error, created_at)
VALUES (sqlc.arg(webhook_id), 0, sqlc.arg(event_type), sqlc.arg(payload), 'failed', 1, sqlc.arg(last_error), sqlc.arg(now))
RETURNING id;

-- name: ListWebhookQueues :many
-- Webhooks with deliveries to send and when the first one is due (startup).
SELECT webhook_id, CAST(MIN(next_attempt_at) AS BIGINT) AS due FROM webhook_deliveries
WHERE status = 'pending' AND next_attempt_at IS NOT NULL
GROUP BY webhook_id;

-- name: NextWebhookAttempt :one
-- When the next delivery of a webhook is due; 0 = none waits.
SELECT CAST(COALESCE(MIN(next_attempt_at), 0) AS BIGINT) AS due FROM webhook_deliveries
WHERE status = 'pending' AND webhook_id = sqlc.arg(webhook_id);

-- name: ListDueWebhookDeliveries :many
SELECT id, event_type, payload, attempts, created_at FROM webhook_deliveries
WHERE status = 'pending' AND webhook_id = sqlc.arg(webhook_id) AND next_attempt_at <= sqlc.arg(now)
ORDER BY next_attempt_at, id
LIMIT sqlc.arg(lim)::bigint;

-- name: SaveWebhookAttempt :exec
-- The result of an attempt. A retry (status pending) of a delivery that was
-- cancelled meanwhile is not queued again.
UPDATE webhook_deliveries SET status = sqlc.arg(status), attempts = sqlc.arg(attempts),
    next_attempt_at = sqlc.narg(next_attempt_at), last_status_code = sqlc.narg(last_status_code),
    last_error = sqlc.arg(last_error), delivered_at = sqlc.narg(delivered_at)
WHERE id = sqlc.arg(id) AND (status = 'pending' OR CAST(sqlc.arg(final) AS BIGINT) = 1);

-- name: CancelWebhookDeliveries :execrows
-- Gives up on everything a webhook still had to send.
UPDATE webhook_deliveries SET status = 'failed', next_attempt_at = NULL, last_error = sqlc.arg(last_error)
WHERE status = 'pending' AND webhook_id = sqlc.arg(webhook_id);

-- name: ListWebhookDeliveries :many
-- One page of the delivery log, newest first (before_id = 0: first page).
SELECT * FROM webhook_deliveries
WHERE webhook_id = sqlc.arg(webhook_id) AND (0 = CAST(sqlc.arg(before_id) AS BIGINT) OR id < sqlc.arg(before_id))
ORDER BY id DESC
LIMIT sqlc.arg(lim)::bigint;

-- name: GetWebhookDelivery :one
SELECT * FROM webhook_deliveries WHERE id = sqlc.arg(id) AND webhook_id = sqlc.arg(webhook_id);

-- name: RequeueWebhookDelivery :exec
-- Sends a delivery again from its first attempt.
UPDATE webhook_deliveries SET status = 'pending', attempts = 0, next_attempt_at = sqlc.arg(now),
    last_status_code = NULL, last_error = '', delivered_at = NULL
WHERE id = sqlc.arg(id);

-- name: DeleteOldWebhookDeliveries :execrows
-- Retention: deletes at most lim rows created before cutoff.
DELETE FROM webhook_deliveries
WHERE id IN (SELECT d.id FROM webhook_deliveries d WHERE d.created_at < sqlc.arg(cutoff) LIMIT sqlc.arg(lim)::bigint);

-- name: ListWebhookRecipients :many
-- Who is told that a webhook was switched off: its active owner, or every
-- active admin for an instance-wide one; not again while such a
-- notification is unread.
SELECT u.id FROM users u
JOIN webhooks w ON w.id = sqlc.arg(webhook_id)
WHERE u.disabled_at IS NULL
  AND (u.id = w.user_id
       OR (w.user_id IS NULL AND EXISTS (SELECT 1 FROM user_roles ur WHERE ur.user_id = u.id AND ur.role_id = 1)))
  AND NOT EXISTS (SELECT 1 FROM notifications n
                  WHERE n.user_id = u.id AND n.webhook_id = w.id AND n.read_at IS NULL)
ORDER BY u.id;

-- name: CreateWebhookNotification :exec
INSERT INTO notifications (user_id, kind, webhook_id, created_at)
VALUES (sqlc.arg(user_id), 'webhook_disabled', sqlc.arg(webhook_id), sqlc.arg(now));
