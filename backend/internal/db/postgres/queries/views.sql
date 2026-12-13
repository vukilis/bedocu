-- Viewer insights: document_views (migration 00010).
-- A user's effective viewer_insights preference is
-- COALESCE(user_preferences.viewer_insights, default_on); default_on comes
-- from config (defaults.viewer_insights).

-- name: RecordDocumentView :exec
-- Counts a view unless the user's previous one is less than 30 min old
-- (insights.ViewGap; then only last_viewed_at moves). The gap is a literal
-- because sqlc drops parameters inside ON CONFLICT ... DO UPDATE.
INSERT INTO document_views (document_id, user_id, first_viewed_at, last_viewed_at, view_count)
VALUES (sqlc.arg(document_id), sqlc.arg(user_id), sqlc.arg(now), sqlc.arg(now), 1)
ON CONFLICT (document_id, user_id) DO UPDATE SET
    view_count     = document_views.view_count
                     + (document_views.last_viewed_at <= excluded.last_viewed_at - 1800000)::integer,
    last_viewed_at = excluded.last_viewed_at;

-- name: DocumentViewTotals :one
-- Totals over the viewers who share their views.
SELECT CAST(COUNT(*) AS BIGINT) AS viewers,
       CAST(COALESCE(SUM(v.view_count), 0) AS BIGINT) AS views
FROM document_views v
LEFT JOIN user_preferences p ON p.user_id = v.user_id
WHERE v.document_id = sqlc.arg(document_id)
  AND COALESCE(CAST(p.viewer_insights AS INTEGER), CAST(sqlc.arg(default_on) AS BIGINT)) = 1;

-- name: ListDocumentViewers :many
-- One page of viewers, last view first, keyset-paginated by
-- (last_viewed_at, user_id) descending. before_user = 0 means the first page.
SELECT v.user_id, u.username, v.first_viewed_at, v.last_viewed_at, v.view_count
FROM document_views v
JOIN users u ON u.id = v.user_id
LEFT JOIN user_preferences p ON p.user_id = v.user_id
WHERE v.document_id = sqlc.arg(document_id)
  AND COALESCE(CAST(p.viewer_insights AS INTEGER), CAST(sqlc.arg(default_on) AS BIGINT)) = 1
  AND (0 = CAST(sqlc.arg(before_user) AS BIGINT)
       OR v.last_viewed_at < CAST(sqlc.arg(before_at) AS BIGINT)
       OR (v.last_viewed_at = CAST(sqlc.arg(before_at) AS BIGINT) AND v.user_id < sqlc.arg(before_user)))
ORDER BY v.last_viewed_at DESC, v.user_id DESC
LIMIT sqlc.arg(lim)::bigint;
