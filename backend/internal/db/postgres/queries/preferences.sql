-- User preferences. One row per user; NULL columns mean "use the server
-- default" (config.Defaults).

-- name: GetUserPreferences :one
SELECT * FROM user_preferences WHERE user_id = $1;

-- name: UpdateUserPreferences :exec
-- Sets the non-NULL arguments and keeps the other columns (PATCH semantics).
INSERT INTO user_preferences (user_id, theme, date_format, time_format, first_day_of_week, autosave,
                              note_text_size, syntax_theme, viewer_insights, silent_notifications, toc_position, shortcuts,
                              updated_at)
VALUES (sqlc.arg(user_id), sqlc.narg(theme), sqlc.narg(date_format), sqlc.narg(time_format),
        sqlc.narg(first_day_of_week), sqlc.narg(autosave), sqlc.narg(note_text_size), sqlc.narg(syntax_theme),
        sqlc.narg(viewer_insights), sqlc.narg(silent_notifications), sqlc.narg(toc_position), sqlc.narg(shortcuts),
        sqlc.arg(now))
ON CONFLICT (user_id) DO UPDATE SET
    theme             = COALESCE(excluded.theme, user_preferences.theme),
    date_format       = COALESCE(excluded.date_format, user_preferences.date_format),
    time_format       = COALESCE(excluded.time_format, user_preferences.time_format),
    first_day_of_week = COALESCE(excluded.first_day_of_week, user_preferences.first_day_of_week),
    autosave          = COALESCE(excluded.autosave, user_preferences.autosave),
    note_text_size    = COALESCE(excluded.note_text_size, user_preferences.note_text_size),
    syntax_theme      = COALESCE(excluded.syntax_theme, user_preferences.syntax_theme),
    viewer_insights   = COALESCE(excluded.viewer_insights, user_preferences.viewer_insights),
    silent_notifications = COALESCE(excluded.silent_notifications, user_preferences.silent_notifications),
    toc_position      = COALESCE(excluded.toc_position, user_preferences.toc_position),
    shortcuts         = COALESCE(excluded.shortcuts, user_preferences.shortcuts),
    updated_at        = excluded.updated_at;
