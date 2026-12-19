-- Admin dashboard extras (GET /api/v1/admin/stats, v6.0.0): live sessions
-- and the counts behind the dashboard warnings. The activity chart is
-- hand-written SQL (internal/httpapi/admin_dashboard.go).

-- name: AdminDashboardCounts :one
-- sessions_active: sessions of enabled accounts that are neither past their
-- absolute expiry nor idle (last_seen_at after idle_after; pass -1 when the
-- idle timeout is off). admins_active: enabled accounts with the admin role.
SELECT
    (SELECT COUNT(*) FROM sessions s
       JOIN users u ON u.id = s.user_id
      WHERE s.expires_at > CAST(sqlc.arg(now) AS INTEGER)
        AND s.last_seen_at > CAST(sqlc.arg(idle_after) AS INTEGER)
        AND u.disabled_at IS NULL) AS sessions_active,
    (SELECT COUNT(*) FROM documents
      WHERE archived_at IS NULL AND missing_at IS NOT NULL) AS documents_missing,
    (SELECT COUNT(*) FROM blacklist_flags WHERE resolved_at IS NULL) AS blacklist_flags_open,
    (SELECT COUNT(*) FROM users u
       JOIN user_roles ur ON ur.user_id = u.id AND ur.role_id = 1
      WHERE u.disabled_at IS NULL) AS admins_active;
