-- User preferences. One row per user; NULL columns mean "use the server
-- default" (config.Defaults).

-- name: GetUserPreferences :one
SELECT * FROM user_preferences WHERE user_id = ?;

-- name: UpdateUserPreferences :exec
-- Sets the non-NULL arguments and keeps the other columns (PATCH semantics).
INSERT INTO user_preferences (user_id, theme, date_format, time_format, first_day_of_week, autosave,
                              note_text_size, syntax_theme, viewer_insights, silent_notifications, toc_position, pinned_tabs, show_tabs, tabs_mode, shortcuts,
                              note_width, note_font, editor_text_size, editor_line_numbers, editor_word_wrap,
                              new_note_type, sidebar_calendar, sidebar_templates, sidebar_density, embeds_autoload,
                              color_theme, accent_color, accent_text_color, start_view, notify_mention, notify_change,
                              brand_name, brand_description, updated_at)
VALUES (sqlc.arg(user_id), sqlc.narg(theme), sqlc.narg(date_format), sqlc.narg(time_format),
        sqlc.narg(first_day_of_week), sqlc.narg(autosave), sqlc.narg(note_text_size), sqlc.narg(syntax_theme),
        sqlc.narg(viewer_insights), sqlc.narg(silent_notifications), sqlc.narg(toc_position), sqlc.narg(pinned_tabs), sqlc.narg(show_tabs), sqlc.narg(tabs_mode), sqlc.narg(shortcuts),
        sqlc.narg(note_width), sqlc.narg(note_font), sqlc.narg(editor_text_size), sqlc.narg(editor_line_numbers), sqlc.narg(editor_word_wrap),
        sqlc.narg(new_note_type), sqlc.narg(sidebar_calendar), sqlc.narg(sidebar_templates), sqlc.narg(sidebar_density), sqlc.narg(embeds_autoload),
        sqlc.narg(color_theme), sqlc.narg(accent_color), sqlc.narg(accent_text_color), sqlc.narg(start_view),
        sqlc.narg(notify_mention), sqlc.narg(notify_change), sqlc.narg(brand_name), sqlc.narg(brand_description),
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
    pinned_tabs       = COALESCE(VALUES(pinned_tabs), user_preferences.pinned_tabs),
    show_tabs         = COALESCE(VALUES(show_tabs), user_preferences.show_tabs),
    tabs_mode         = COALESCE(VALUES(tabs_mode), user_preferences.tabs_mode),
    note_width        = COALESCE(VALUES(note_width), user_preferences.note_width),
    note_font         = COALESCE(VALUES(note_font), user_preferences.note_font),
    editor_text_size  = COALESCE(VALUES(editor_text_size), user_preferences.editor_text_size),
    editor_line_numbers = COALESCE(VALUES(editor_line_numbers), user_preferences.editor_line_numbers),
    editor_word_wrap  = COALESCE(VALUES(editor_word_wrap), user_preferences.editor_word_wrap),
    new_note_type     = COALESCE(VALUES(new_note_type), user_preferences.new_note_type),
    sidebar_calendar  = COALESCE(VALUES(sidebar_calendar), user_preferences.sidebar_calendar),
    sidebar_templates = COALESCE(VALUES(sidebar_templates), user_preferences.sidebar_templates),
    sidebar_density   = COALESCE(VALUES(sidebar_density), user_preferences.sidebar_density),
    embeds_autoload   = COALESCE(VALUES(embeds_autoload), user_preferences.embeds_autoload),
    shortcuts         = COALESCE(VALUES(shortcuts), user_preferences.shortcuts),
    color_theme       = COALESCE(VALUES(color_theme), user_preferences.color_theme),
    accent_color      = COALESCE(VALUES(accent_color), user_preferences.accent_color),
    accent_text_color = COALESCE(VALUES(accent_text_color), user_preferences.accent_text_color),
    start_view        = COALESCE(VALUES(start_view), user_preferences.start_view),
    notify_mention    = COALESCE(VALUES(notify_mention), user_preferences.notify_mention),
    notify_change     = COALESCE(VALUES(notify_change), user_preferences.notify_change),
    brand_name        = COALESCE(VALUES(brand_name), user_preferences.brand_name),
    brand_description = COALESCE(VALUES(brand_description), user_preferences.brand_description),
    updated_at        = VALUES(updated_at);

-- name: ResetUserPreferenceColorTheme :exec
-- Back to the config default (a PATCH with "").
UPDATE user_preferences SET color_theme = NULL, updated_at = sqlc.arg(now) WHERE user_id = sqlc.arg(user_id);

-- name: ResetUserPreferenceAccentColor :exec
-- Back to the config default (a PATCH with "").
UPDATE user_preferences SET accent_color = NULL, updated_at = sqlc.arg(now) WHERE user_id = sqlc.arg(user_id);

-- name: ResetUserPreferenceAccentTextColor :exec
-- Back to the config default (a PATCH with "").
UPDATE user_preferences SET accent_text_color = NULL, updated_at = sqlc.arg(now) WHERE user_id = sqlc.arg(user_id);

-- name: ResetUserPreferenceStartView :exec
-- Back to the config default (a PATCH with "").
UPDATE user_preferences SET start_view = NULL, updated_at = sqlc.arg(now) WHERE user_id = sqlc.arg(user_id);

-- name: ResetUserPreferenceBrandName :exec
-- Back to the default name (a PATCH with "").
UPDATE user_preferences SET brand_name = NULL, updated_at = sqlc.arg(now) WHERE user_id = sqlc.arg(user_id);

-- name: ResetUserPreferenceBrandDescription :exec
-- Back to the default description (a PATCH with "").
UPDATE user_preferences SET brand_description = NULL, updated_at = sqlc.arg(now) WHERE user_id = sqlc.arg(user_id);

-- name: ResetUserPreferences :exec
-- Settings -> Preferences "Reset to defaults": every preference back to its
-- default, except shortcuts (reset on their own page) and the logo file.
UPDATE user_preferences SET
    theme = NULL, date_format = NULL, time_format = NULL, first_day_of_week = NULL, autosave = NULL,
    note_text_size = NULL, syntax_theme = NULL, viewer_insights = NULL, silent_notifications = NULL,
    toc_position = NULL, pinned_tabs = NULL, show_tabs = NULL, tabs_mode = NULL,
    note_width = NULL, note_font = NULL, editor_text_size = NULL, editor_line_numbers = NULL, editor_word_wrap = NULL,
    new_note_type = NULL, sidebar_calendar = NULL, sidebar_templates = NULL, sidebar_density = NULL, embeds_autoload = NULL,
    color_theme = NULL, accent_color = NULL, accent_text_color = NULL,
    start_view = NULL, notify_mention = NULL, notify_change = NULL, brand_name = NULL,
    brand_description = NULL, updated_at = sqlc.arg(now)
WHERE user_id = sqlc.arg(user_id);

-- name: SetUserPreferenceBrandLogo :exec
-- The user's personal logo (file name in <data>/branding; NULL = none).
INSERT INTO user_preferences (user_id, brand_logo, updated_at)
VALUES (sqlc.arg(user_id), sqlc.narg(brand_logo), sqlc.arg(now))
ON DUPLICATE KEY UPDATE
    brand_logo = VALUES(brand_logo),
    updated_at = VALUES(updated_at);

-- name: ListUserBrandLogos :many
-- Every stored personal logo file name (unused files in <data>/branding are
-- removed at startup).
SELECT brand_logo FROM user_preferences WHERE brand_logo IS NOT NULL;
