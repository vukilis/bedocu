-- User preferences. One row per user; NULL columns mean "use the server
-- default" (config.Defaults).

-- name: GetUserPreferences :one
SELECT * FROM user_preferences WHERE user_id = $1;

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
    pinned_tabs       = COALESCE(excluded.pinned_tabs, user_preferences.pinned_tabs),
    show_tabs         = COALESCE(excluded.show_tabs, user_preferences.show_tabs),
    tabs_mode         = COALESCE(excluded.tabs_mode, user_preferences.tabs_mode),
    note_width        = COALESCE(excluded.note_width, user_preferences.note_width),
    note_font         = COALESCE(excluded.note_font, user_preferences.note_font),
    editor_text_size  = COALESCE(excluded.editor_text_size, user_preferences.editor_text_size),
    editor_line_numbers = COALESCE(excluded.editor_line_numbers, user_preferences.editor_line_numbers),
    editor_word_wrap  = COALESCE(excluded.editor_word_wrap, user_preferences.editor_word_wrap),
    new_note_type     = COALESCE(excluded.new_note_type, user_preferences.new_note_type),
    sidebar_calendar  = COALESCE(excluded.sidebar_calendar, user_preferences.sidebar_calendar),
    sidebar_templates = COALESCE(excluded.sidebar_templates, user_preferences.sidebar_templates),
    sidebar_density   = COALESCE(excluded.sidebar_density, user_preferences.sidebar_density),
    embeds_autoload   = COALESCE(excluded.embeds_autoload, user_preferences.embeds_autoload),
    shortcuts         = COALESCE(excluded.shortcuts, user_preferences.shortcuts),
    color_theme       = COALESCE(excluded.color_theme, user_preferences.color_theme),
    accent_color      = COALESCE(excluded.accent_color, user_preferences.accent_color),
    accent_text_color = COALESCE(excluded.accent_text_color, user_preferences.accent_text_color),
    start_view        = COALESCE(excluded.start_view, user_preferences.start_view),
    notify_mention    = COALESCE(excluded.notify_mention, user_preferences.notify_mention),
    notify_change     = COALESCE(excluded.notify_change, user_preferences.notify_change),
    brand_name        = COALESCE(excluded.brand_name, user_preferences.brand_name),
    brand_description = COALESCE(excluded.brand_description, user_preferences.brand_description),
    updated_at        = excluded.updated_at;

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
ON CONFLICT (user_id) DO UPDATE SET
    brand_logo = excluded.brand_logo,
    updated_at = excluded.updated_at;

-- name: ListUserBrandLogos :many
-- Every stored personal logo file name (unused files in <data>/branding are
-- removed at startup).
SELECT brand_logo FROM user_preferences WHERE brand_logo IS NOT NULL;
