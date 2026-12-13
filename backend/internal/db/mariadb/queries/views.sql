-- Viewer insights: document_views (migration 00010).
-- A user's effective viewer_insights preference is
-- COALESCE(user_preferences.viewer_insights, default_on); default_on comes
-- from config (defaults.viewer_insights).

-- name: RecordDocumentView :exec
-- Counts a view unless the user's previous one is less than 30 min old
-- (insights.ViewGap; then only last_viewed_at moves). The gap is a literal
-- because sqlc drops parameters inside ON DUPLICATE KEY UPDATE.
INSERT INTO document_views (document_id, user_id, first_viewed_at, last_viewed_at, view_count)
VALUES (sqlc.arg(document_id), sqlc.arg(user_id), sqlc.arg(now), sqlc.arg(now), 1)
ON DUPLICATE KEY UPDATE
    view_count     = document_views.view_count
                     + (document_views.last_viewed_at <= VALUES(last_viewed_at) - 1800000),
    last_viewed_at = VALUES(last_viewed_at); -- after view_count: MariaDB assigns left to right

-- name: DocumentViewTotals :one
-- Totals over the viewers who share their views.
SELECT CAST(COUNT(*) AS SIGNED) AS viewers,
       CAST(COALESCE(SUM(v.view_count), 0) AS SIGNED) AS views
FROM document_views v
LEFT JOIN user_preferences p ON p.user_id = v.user_id
WHERE v.document_id = sqlc.arg(document_id)
  AND COALESCE(p.viewer_insights, CAST(sqlc.arg(default_on) AS SIGNED)) = 1;

-- name: ListDocumentViewers :many
-- One page of viewers, last view first, keyset-paginated by
-- (last_viewed_at, user_id) descending. before_user = 0 means the first page.
SELECT v.user_id, u.username, v.first_viewed_at, v.last_viewed_at, v.view_count
FROM document_views v
JOIN users u ON u.id = v.user_id
LEFT JOIN user_preferences p ON p.user_id = v.user_id
WHERE v.document_id = sqlc.arg(document_id)
  AND COALESCE(p.viewer_insights, CAST(sqlc.arg(default_on) AS SIGNED)) = 1
  AND (0 = CAST(sqlc.arg(before_user) AS SIGNED)
       OR v.last_viewed_at < CAST(sqlc.arg(before_at) AS SIGNED)
       OR (v.last_viewed_at = CAST(sqlc.arg(before_at) AS SIGNED) AND v.user_id < sqlc.arg(before_user)))
ORDER BY v.last_viewed_at DESC, v.user_id DESC
LIMIT ?;
