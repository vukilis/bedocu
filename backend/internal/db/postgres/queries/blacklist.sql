-- Blacklists (migration 00014): sign-up and content rules, content flags.

-- name: ListBlacklistRules :many
-- Every rule, by kind, then oldest first (the in-memory cache and the admin list).
SELECT r.id, r.kind, r.pattern, r.is_regex, r.action, r.note, r.created_by,
       CAST(COALESCE(u.username, '') AS TEXT) AS created_by_username, r.created_at, r.updated_at,
       r.hit_count, r.last_hit_at
FROM blacklist_rules r
LEFT JOIN users u ON u.id = r.created_by
ORDER BY r.kind, r.created_at, r.id;

-- name: GetBlacklistRule :one
SELECT * FROM blacklist_rules WHERE id = sqlc.arg(id);

-- name: CreateBlacklistRule :one
INSERT INTO blacklist_rules (kind, pattern, is_regex, action, note, created_by, created_at, updated_at)
VALUES (sqlc.arg(kind), sqlc.arg(pattern), sqlc.arg(is_regex), sqlc.arg(action), sqlc.arg(note),
        sqlc.narg(created_by), sqlc.arg(now), sqlc.arg(now))
RETURNING id;

-- name: UpdateBlacklistRule :execrows
UPDATE blacklist_rules SET
    pattern = sqlc.arg(pattern), is_regex = sqlc.arg(is_regex), action = sqlc.arg(action),
    note = sqlc.arg(note), updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id);

-- name: DeleteBlacklistRule :execrows
DELETE FROM blacklist_rules WHERE id = sqlc.arg(id);

-- name: AddBlacklistRuleHits :exec
-- Batched hit counter (internal/blacklist): n more hits, the last at at.
UPDATE blacklist_rules SET
    hit_count = hit_count + CAST(sqlc.arg(n) AS BIGINT),
    last_hit_at = CASE WHEN last_hit_at IS NULL OR last_hit_at < CAST(sqlc.arg(at) AS BIGINT)
                       THEN CAST(sqlc.arg(at) AS BIGINT) ELSE last_hit_at END
WHERE id = sqlc.arg(id);

-- name: CreateBlacklistFlag :execrows
-- Records that a save of document_id matched rule_id (action flag), unless
-- the note already has an open flag for the rule (runs under the single writer).
INSERT INTO blacklist_flags (document_id, rule_id, user_id, match_text, created_at)
SELECT d.id, sqlc.arg(rule_id), sqlc.narg(user_id), sqlc.arg(match_text), sqlc.arg(now)
FROM documents d
WHERE d.id = sqlc.arg(document_id)
  AND NOT EXISTS (
        SELECT 1 FROM blacklist_flags f
        WHERE f.document_id = d.id AND f.rule_id = sqlc.arg(rule_id) AND f.resolved_at IS NULL
  );

-- name: CreateFlagNotifications :exec
-- Tells every active admin except actor_id that document_id was flagged; an
-- admin keeps one unread flagged notification per note.
INSERT INTO notifications (user_id, kind, document_id, actor_id, created_at)
SELECT u.id, 'flagged', d.id, CAST(sqlc.narg(actor_id) AS BIGINT), sqlc.arg(now)
FROM users u
JOIN user_roles ur ON ur.user_id = u.id AND ur.role_id = 1
JOIN documents d ON d.id = sqlc.arg(document_id)
WHERE u.disabled_at IS NULL AND u.id != COALESCE(CAST(sqlc.narg(actor_id) AS BIGINT), 0)
  AND NOT EXISTS (
        SELECT 1 FROM notifications n
        WHERE n.user_id = u.id AND n.document_id = d.id AND n.kind = 'flagged' AND n.read_at IS NULL
  );

-- name: ListBlacklistFlags :many
-- One page of open (open = 1) or resolved (open = 0) flags, newest first
-- (before_id = 0: first page).
SELECT f.id, f.document_id, d.title AS document_title, d.project_id, p.name AS project_name,
       CAST(COALESCE(c.slug, '') AS TEXT) AS collection_slug, d.folder, d.archived_at,
       f.rule_id, f.user_id, CAST(COALESCE(u.username, '') AS TEXT) AS username,
       f.match_text, f.created_at, f.resolved_at, f.resolved_by,
       CAST(COALESCE(rb.username, '') AS TEXT) AS resolved_by_username
FROM blacklist_flags f
JOIN documents d ON d.id = f.document_id
JOIN projects p ON p.id = d.project_id
LEFT JOIN collections c ON c.id = d.collection_id
LEFT JOIN users u ON u.id = f.user_id
LEFT JOIN users rb ON rb.id = f.resolved_by
WHERE ((1 = CAST(sqlc.arg(open) AS BIGINT) AND f.resolved_at IS NULL)
       OR (0 = CAST(sqlc.arg(open) AS BIGINT) AND f.resolved_at IS NOT NULL))
  AND (0 = CAST(sqlc.arg(before_id) AS BIGINT) OR f.id < sqlc.arg(before_id))
ORDER BY f.id DESC
LIMIT sqlc.arg(lim)::bigint;

-- name: ResolveBlacklistFlag :execrows
UPDATE blacklist_flags SET resolved_at = sqlc.arg(now), resolved_by = sqlc.narg(resolved_by)
WHERE id = sqlc.arg(id) AND resolved_at IS NULL;

-- name: BlacklistFlagExists :one
SELECT EXISTS (SELECT 1 FROM blacklist_flags WHERE id = sqlc.arg(id)) AS found;
