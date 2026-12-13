-- User preferences. One row per user; NULL columns mean "use the server
-- default" (config.Defaults).

-- name: GetUserPreferences :one
SELECT * FROM user_preferences WHERE user_id = ?;

-- name: UpdateUserPreferences :exec
-- Sets the non-NULL arguments and keeps the other columns (PATCH semantics).
INSERT INTO user_preferences (user_id, theme, date_format, time_format, first_day_of_week, autosave,
                              note_text_size, syntax_theme, viewer_insights, silent_notifications, toc_position, shortcuts,
                              updated_at)
VALUES (sqlc.arg(user_id), sqlc.narg(theme), sqlc.narg(date_format), sqlc.narg(time_format),
        sqlc.narg(first_day_of_week), sqlc.narg(autosave), sqlc.narg(note_text_size), sqlc.narg(syntax_theme),
        sqlc.narg(viewer_insights), sqlc.narg(silent_notifications), sqlc.narg(toc_position), sqlc.narg(shortcuts),
        sqlc.arg(now))
ON DUPLICATE KEY UPDATE
    theme             = COALESCE(VALUES(theme), user_preferences.theme),
    date_format       = COALESCE(VALUES(date_format), user_preferences.date_format),
    time_format       = COALESCE(VALUES(time_format), user_preferences.time_format),
    first_day_of_week = COALESCE(VALUES(first_day_of_week), user_preferences.first_day_of_week),
    autosave          = COALESCE(VALUES(autosave), user_preferences.autosave),
    note_text_size    = COALESCE(VALUES(note_text_size), user_preferences.note_text_size),
    syntax_theme      = COALESCE(VALUES(syntax_theme), user_preferences.syntax_theme),
    viewer_insights   = COALESCE(VALUES(viewer_insights), user_preferences.viewer_insights),
    silent_notifications = COALESCE(VALUES(silent_notifications), user_preferences.silent_notifications),
    toc_position      = COALESCE(VALUES(toc_position), user_preferences.toc_position),
    shortcuts         = COALESCE(VALUES(shortcuts), user_preferences.shortcuts),
    updated_at        = VALUES(updated_at);
