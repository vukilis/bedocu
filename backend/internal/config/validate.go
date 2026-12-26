package config

import (
	"fmt"
	"mime"
	"net/mail"
	"net/url"
	"os"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/vukilis/bedocu/internal/embeds"
)

// ValidationError lists every configuration problem found, so the operator
// can fix them all in one go.
type ValidationError struct {
	Problems []string
}

func (e *ValidationError) Error() string {
	return "invalid configuration:\n  - " + strings.Join(e.Problems, "\n  - ")
}

// validate checks c and normalizes a few values (base URL without a trailing
// slash). It returns one message per problem.
func (c *Config) validate() []string {
	var p []string
	add := func(format string, args ...any) { p = append(p, fmt.Sprintf(format, args...)) }
	positive := func(name string, v int) {
		if v <= 0 {
			add("%s must be greater than 0 (got %d)", name, v)
		}
	}
	oneOf := func(name, v string, allowed []string) {
		if !slices.Contains(allowed, v) {
			add("%s must be one of %s (got %q)", name, strings.Join(allowed, "|"), v)
		}
	}

	// Server.
	if c.Server.Port < 1 || c.Server.Port > 65535 {
		add("server.port / BEDOCU_PORT must be between 1 and 65535 (got %d)", c.Server.Port)
	}
	if u, err := url.Parse(c.Server.BaseURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		add("server.base_url / BEDOCU_BASE_URL must be an absolute http(s) URL (got %q)", c.Server.BaseURL)
	} else {
		c.Server.BaseURL = strings.TrimRight(c.Server.BaseURL, "/")
	}
	oneOf("BEDOCU_LOG_LEVEL", c.Server.LogLevel, LogLevels)

	// Paths.
	if strings.TrimSpace(c.Paths.Notes) == "" {
		add("paths.notes must not be empty")
	}
	if strings.TrimSpace(c.Paths.Data) == "" {
		add("paths.data must not be empty")
	}

	// Notes.
	if c.Notes.VersionInterval < 0 {
		add("notes.version_interval must not be negative (got %s)", c.Notes.VersionInterval)
	}
	positive("notes.max_versions_per_doc / BEDOCU_MAX_VERSIONS_PER_DOC", c.Notes.MaxVersionsPerDoc)
	positive("notes.autosave_debounce_ms", c.Notes.AutosaveDebounceMS)
	if c.Notes.ArchiveRetentionDays < 0 {
		add("notes.archive_retention_days / BEDOCU_ARCHIVE_RETENTION_DAYS must not be negative (got %d); 0 keeps archived documents forever", c.Notes.ArchiveRetentionDays)
	}
	positive("notes.max_document_mb / BEDOCU_MAX_DOCUMENT_MB", c.Notes.MaxDocumentMB)
	if c.Notes.MaxDocumentMB > 64 {
		add("notes.max_document_mb / BEDOCU_MAX_DOCUMENT_MB must be at most 64 (got %d): documents are read whole into memory", c.Notes.MaxDocumentMB)
	}

	// Sharing, search.
	positive("sharing.public_rate_limit_per_min", c.Sharing.PublicRateLimitPerMin)
	positive("search.max_results", c.Search.MaxResults)

	// Uploads.
	positive("uploads.max_upload_mb / BEDOCU_MAX_UPLOAD_MB", c.Uploads.MaxUploadMB)
	positive("uploads.max_avatar_kb / BEDOCU_MAX_AVATAR_KB", c.Uploads.MaxAvatarKB)
	positive("uploads.max_emoji_kb / BEDOCU_MAX_EMOJI_KB", c.Uploads.MaxEmojiKB)
	positive("uploads.max_logo_kb / BEDOCU_MAX_LOGO_KB", c.Uploads.MaxLogoKB)
	positive("uploads.max_import_mb / BEDOCU_MAX_IMPORT_MB", c.Uploads.MaxImportMB)
	if len(c.Uploads.AllowedTypes) == 0 {
		add("uploads.allowed_types must list at least one MIME type")
	}
	for _, t := range c.Uploads.AllowedTypes {
		if mt, _, err := mime.ParseMediaType(t); err != nil || !strings.Contains(mt, "/") {
			add("uploads.allowed_types: invalid MIME type %q", t)
		}
	}

	// Embeds.
	for _, id := range c.Embeds.Providers {
		oneOf("embeds.providers / BEDOCU_EMBEDS: every provider", id, embeds.IDs())
	}

	// Logs.
	positive("logs.retention_days / BEDOCU_LOG_RETENTION_DAYS", c.Logs.RetentionDays)

	// Default preferences.
	oneOf("defaults.theme / BEDOCU_DEFAULT_THEME", c.Defaults.Theme, Themes)
	oneOf("defaults.date_format / BEDOCU_DEFAULT_DATE_FORMAT", c.Defaults.DateFormat, DateFormats)
	oneOf("defaults.time_format / BEDOCU_DEFAULT_TIME_FORMAT", c.Defaults.TimeFormat, TimeFormats)
	oneOf("defaults.first_day_of_week / BEDOCU_DEFAULT_FIRST_DAY_OF_WEEK", c.Defaults.FirstDayOfWeek, FirstDays)
	if s := c.Defaults.NoteTextSize; s < MinNoteTextPx || s > MaxNoteTextPx {
		add("defaults.note_text_size / BEDOCU_DEFAULT_NOTE_TEXT_SIZE must be between %d and %d (got %d)", MinNoteTextPx, MaxNoteTextPx, s)
	}
	oneOf("defaults.syntax_theme / BEDOCU_DEFAULT_SYNTAX_THEME", c.Defaults.SyntaxTheme, SyntaxThemes)
	oneOf("defaults.pinned_tabs / BEDOCU_DEFAULT_PINNED_TABS", c.Defaults.PinnedTabs, PinnedTabModes)
	oneOf("defaults.tabs_mode / BEDOCU_DEFAULT_TABS_MODE", c.Defaults.TabsMode, TabsModes)
	oneOf("defaults.note_width / BEDOCU_DEFAULT_NOTE_WIDTH", c.Defaults.NoteWidth, NoteWidths)
	oneOf("defaults.note_font / BEDOCU_DEFAULT_NOTE_FONT", c.Defaults.NoteFont, NoteFonts)
	oneOf("defaults.new_note_type / BEDOCU_DEFAULT_NEW_NOTE_TYPE", c.Defaults.NewNoteType, NoteTypes)
	oneOf("defaults.sidebar_density / BEDOCU_DEFAULT_SIDEBAR_DENSITY", c.Defaults.SidebarDensity, SidebarDensities)
	if s := c.Defaults.EditorTextSize; !ValidEditorTextSize(s) {
		add("defaults.editor_text_size / BEDOCU_DEFAULT_EDITOR_TEXT_SIZE must be 0 (same as the note text size) or between %d and %d (got %d)", MinNoteTextPx, MaxNoteTextPx, s)
	}
	oneOf("defaults.toc_position / BEDOCU_DEFAULT_TOC_POSITION", c.Defaults.TocPosition, TocPositions)
	oneOf("defaults.color_theme / BEDOCU_DEFAULT_COLOR_THEME", c.Defaults.ColorTheme, ColorThemes)
	if !ValidStartView(c.Defaults.StartView) {
		add("defaults.start_view / BEDOCU_DEFAULT_START_VIEW must be home|last|search|recent|project:<id>|document:<id> (got %q)", c.Defaults.StartView)
	}
	oneOf("defaults.notify_mention / BEDOCU_DEFAULT_NOTIFY_MENTION", c.Defaults.NotifyMention, NotifyModes)
	oneOf("defaults.notify_change / BEDOCU_DEFAULT_NOTIFY_CHANGE", c.Defaults.NotifyChange, NotifyModes)

	// Database.
	p = append(p, c.Database.validate()...)

	// Auth.
	if c.Auth.SessionTTL <= 0 {
		add("BEDOCU_SESSION_TTL must be greater than 0 (got %s)", c.Auth.SessionTTL)
	}
	if c.Auth.SessionIdleTimeout <= 0 {
		add("BEDOCU_SESSION_IDLE_TIMEOUT must be greater than 0 (got %s)", c.Auth.SessionIdleTimeout)
	}
	positive("BEDOCU_MAX_SESSIONS_PER_USER", c.Auth.MaxSessionsPerUser)
	if c.Auth.PasswordMinLength < MinPasswordLen {
		add("BEDOCU_PASSWORD_MIN_LENGTH must be at least %d (got %d)", MinPasswordLen, c.Auth.PasswordMinLength)
	}
	positive("BEDOCU_LOGIN_MAX_ATTEMPTS", c.Auth.LoginMaxAttempts)
	if c.Auth.GeoIPDB != "" {
		if fi, err := os.Stat(c.Auth.GeoIPDB); err != nil || fi.IsDir() {
			add("BEDOCU_GEOIP_DB: cannot read GeoIP database %q", c.Auth.GeoIPDB)
		}
	}

	p = append(p, c.validateAuth()...)

	// Admin bootstrap (only checked when set).
	if c.Admin.Password != "" {
		if n := utf8.RuneCountInString(c.Admin.Password); n < c.Auth.PasswordMinLength {
			add("BEDOCU_ADMIN_PASSWORD must be at least BEDOCU_PASSWORD_MIN_LENGTH=%d characters (got %d)", c.Auth.PasswordMinLength, n)
		}
		if strings.TrimSpace(c.Admin.Username) == "" {
			add("BEDOCU_ADMIN_USERNAME must be set when BEDOCU_ADMIN_PASSWORD is set")
		}
	}
	if c.Admin.Email != "" {
		if _, err := mail.ParseAddress(c.Admin.Email); err != nil {
			add("BEDOCU_ADMIN_EMAIL: invalid email address %q", c.Admin.Email)
		}
	}

	return p
}

// validate checks the database settings and fills in the engine's default
// port. SQLite ignores everything but the driver.
func (d *Database) validate() []string {
	var p []string
	add := func(format string, args ...any) { p = append(p, fmt.Sprintf(format, args...)) }
	if !slices.Contains(Drivers, d.Driver) {
		add("database.driver / BEDOCU_DB_DRIVER must be one of %s (got %q)", strings.Join(Drivers, "|"), d.Driver)
		return p
	}
	if !d.Server() {
		return p
	}
	if d.Port == 0 {
		d.Port = d.DefaultPort()
	}
	if d.Port < 1 || d.Port > 65535 {
		add("database.port / BEDOCU_DB_PORT must be between 1 and 65535 (got %d)", d.Port)
	}
	if strings.TrimSpace(d.Host) == "" {
		add("database.host / BEDOCU_DB_HOST must be set for %s", d.Driver)
	}
	if strings.TrimSpace(d.User) == "" {
		add("database.user / BEDOCU_DB_USER must be set for %s", d.Driver)
	}
	if strings.TrimSpace(d.Name) == "" {
		add("database.name / BEDOCU_DB_NAME must not be empty for %s", d.Driver)
	}
	if !slices.Contains(SSLModes, d.SSLMode) {
		add("database.sslmode / BEDOCU_DB_SSLMODE must be one of %s (got %q)", strings.Join(SSLModes, "|"), d.SSLMode)
	}
	if d.ConnectTimeout <= 0 {
		add("database.connect_timeout / BEDOCU_DB_CONNECT_TIMEOUT must be greater than 0 (got %s)", d.ConnectTimeout)
	}
	return p
}
