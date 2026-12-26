// Package config loads bedocu settings with the precedence
// code defaults < config.yaml < BEDOCU_* environment variables,
// and validates them so the server fails fast on bad input.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// Allowed values for enum settings. Exported so the preferences API and the
// frontend contract can reuse them.
var (
	Themes      = []string{"light", "dark", "system"}
	DateFormats = []string{"DD.MM.YYYY", "YYYY-MM-DD", "MM/DD/YYYY"}
	TimeFormats = []string{"24h", "12h"}
	FirstDays   = []string{"monday", "sunday"}
	LogLevels   = []string{"debug", "info", "warn", "error"}
	// SyntaxThemes are the code themes the frontend bundles. Keep in sync
	// with THEMES in frontend/src/features/editor/highlight.ts (a frontend
	// test compares the two lists).
	SyntaxThemes = []string{
		"catppuccin-latte", "catppuccin-mocha", "dark-plus", "dracula", "github-dark", "github-light",
		"light-plus", "min-dark", "min-light", "monokai", "nord", "one-dark-pro", "one-light", "rose-pine",
		"rose-pine-dawn", "solarized-dark", "solarized-light", "tokyo-night", "vitesse-dark", "vitesse-light",
	}
	// TocPositions: where the table of contents shows. Keep in sync with
	// the CHECK on user_preferences.toc_position.
	TocPositions = []string{"right", "left", "off"}
	// PinnedTabModes: how pinned tabs show. Keep in sync with the CHECK on
	// user_preferences.pinned_tabs.
	PinnedTabModes = []string{"icon", "short", "full"}
	// TabsModes: how large document tabs are. Keep in sync with the CHECK on
	// user_preferences.tabs_mode.
	TabsModes = []string{"normal", "compact"}
	// NoteWidths, NoteFonts, SidebarDensities: keep in sync with the CHECKs on
	// user_preferences.note_width / note_font / sidebar_density.
	NoteWidths       = []string{"normal", "wide", "full"}
	NoteFonts        = []string{"sans", "serif", "mono"}
	SidebarDensities = []string{"normal", "compact"}
	// NoteTypes are the document types a new note can start with. Keep in
	// sync with notes.DocType.
	NoteTypes = []string{"documentation", "install", "diagram", "todo"}
	// ColorThemes are the colour palettes the frontend ships (CSS variable
	// sets, [data-palette=...] in frontend/src/index.css).
	ColorThemes = []string{"neutral", "slate", "ocean", "forest", "rose", "amber", "violet"}
	// NotifyModes: how a kind of notification is delivered. Keep in sync
	// with the CHECKs on user_preferences.notify_mention / notify_change.
	NotifyModes    = []string{"in_app", "off"}
	MinNoteTextPx  = 10 // keep in sync with the CHECK in user_preferences
	MaxNoteTextPx  = 32
	MinPasswordLen = 8
)

// ValidEditorTextSize reports whether px is 0 (the same as the note text
// size) or within the note text size range. Keep in sync with the CHECK on
// user_preferences.editor_text_size.
func ValidEditorTextSize(px int) bool {
	return px == 0 || (px >= MinNoteTextPx && px <= MaxNoteTextPx)
}

// envConfigPath names the config file to load.
const envConfigPath = "BEDOCU_CONFIG"

// DefaultConfigPath is used when BEDOCU_CONFIG is not set.
const DefaultConfigPath = "./config.yaml"

// Config is the complete application configuration. Sections tagged
// yaml:"-" are deployment values and can only be set from the environment.
type Config struct {
	Server   Server   `yaml:"server"`
	Paths    Paths    `yaml:"paths"`
	Notes    Notes    `yaml:"notes"`
	Sharing  Sharing  `yaml:"sharing"`
	Search   Search   `yaml:"search"`
	Uploads  Uploads  `yaml:"uploads"`
	Embeds   Embeds   `yaml:"embeds"`
	Logs     Logs     `yaml:"logs"`
	Defaults Defaults `yaml:"defaults"`
	Database Database `yaml:"database"`

	// Auth holds session, security and sign-in settings (env only).
	Auth Auth `yaml:"-"`
	// Mail is the outgoing SMTP server (env only).
	Mail Mail `yaml:"-"`
	// Webhooks is what webhooks may send to (env only).
	Webhooks Webhooks `yaml:"-"`
	// Admin holds the bootstrap admin credentials (env only). They are used
	// only when the users table is empty.
	Admin Admin `yaml:"-"`

	// ConfigFile is the YAML file that was loaded, or "" if none was found.
	ConfigFile string `yaml:"-"`
}

// Server holds listener and deployment settings.
type Server struct {
	Port    int    `yaml:"port"`     // BEDOCU_PORT
	BaseURL string `yaml:"base_url"` // BEDOCU_BASE_URL, no trailing slash after Load

	LogLevel string `yaml:"-"` // BEDOCU_LOG_LEVEL: debug|info|warn|error
	// TrustedProxies are the networks whose X-Forwarded-For is honoured
	// (BEDOCU_TRUSTED_PROXIES, comma-separated CIDRs or bare IPs).
	TrustedProxies []netip.Prefix `yaml:"-"`
	// Pprof exposes net/http/pprof under /api/v1/admin/debug/pprof/ to
	// admins (BEDOCU_PPROF). Off by default; for profiling only.
	Pprof bool `yaml:"-"`
}

// Paths holds runtime data locations.
type Paths struct {
	Notes string `yaml:"notes"` // Markdown files: <project>/<doc>.md
	Data  string `yaml:"data"`  // bedocu.db, avatars/
}

// Notes holds document versioning settings.
type Notes struct {
	VersionInterval    time.Duration `yaml:"version_interval"`     // min gap between autosave-created versions
	MaxVersionsPerDoc  int           `yaml:"max_versions_per_doc"` // BEDOCU_MAX_VERSIONS_PER_DOC
	AutosaveDebounceMS int           `yaml:"autosave_debounce_ms"`
	MaxDocumentMB      int           `yaml:"max_document_mb"` // BEDOCU_MAX_DOCUMENT_MB; size limit of one Markdown document
	// ArchiveRetentionDays: archived documents older than this are deleted
	// for good (BEDOCU_ARCHIVE_RETENTION_DAYS); 0 keeps them forever.
	ArchiveRetentionDays int `yaml:"archive_retention_days"`
}

// MaxDocumentBytes is the size limit of one Markdown document in bytes.
func (n Notes) MaxDocumentBytes() int64 { return int64(n.MaxDocumentMB) << 20 }

// Sharing holds public read-only link settings.
type Sharing struct {
	PublicLinks           bool `yaml:"public_links"` // BEDOCU_PUBLIC_SHARING
	PublicRateLimitPerMin int  `yaml:"public_rate_limit_per_min"`
}

// Search holds full-text search settings.
type Search struct {
	MaxResults int `yaml:"max_results"`
}

// Uploads holds attachment and avatar limits.
type Uploads struct {
	MaxUploadMB  int      `yaml:"max_upload_mb"` // BEDOCU_MAX_UPLOAD_MB
	MaxAvatarKB  int      `yaml:"max_avatar_kb"` // BEDOCU_MAX_AVATAR_KB
	MaxEmojiKB   int      `yaml:"max_emoji_kb"`  // BEDOCU_MAX_EMOJI_KB; custom emoji upload limit
	MaxLogoKB    int      `yaml:"max_logo_kb"`   // BEDOCU_MAX_LOGO_KB; personal logo upload limit
	MaxImportMB  int      `yaml:"max_import_mb"` // BEDOCU_MAX_IMPORT_MB; backup zip upload limit
	AllowedTypes []string `yaml:"allowed_types"` // MIME types accepted for attachments
}

// Embeds holds the embed providers (v9.0.0).
type Embeds struct {
	// Providers are the ids of internal/embeds that are on (BEDOCU_EMBEDS).
	// An admin's switch in Admin → Integrations wins over it.
	Providers []string `yaml:"providers"`
}

// Logs holds audit log settings.
type Logs struct {
	RetentionDays int `yaml:"retention_days"` // BEDOCU_LOG_RETENTION_DAYS
}

// Defaults are the server-side default user preferences.
type Defaults struct {
	Theme          string `yaml:"theme"`             // light|dark|system
	DateFormat     string `yaml:"date_format"`       // see DateFormats
	TimeFormat     string `yaml:"time_format"`       // 24h|12h
	FirstDayOfWeek string `yaml:"first_day_of_week"` // monday|sunday
	Autosave       bool   `yaml:"autosave"`
	NoteTextSize   int    `yaml:"note_text_size"` // px
	SyntaxTheme    string `yaml:"syntax_theme"`   // shiki / Monaco theme name
	// ViewerInsights: record the user's note views and show insights to them.
	ViewerInsights bool `yaml:"viewer_insights"`
	// SilentNotifications: notifications arrive without the bell's badge.
	SilentNotifications bool `yaml:"silent_notifications"`
	// TocPosition: where the table of contents shows (right|left|off).
	TocPosition string `yaml:"toc_position"`
	// PinnedTabs: how pinned tabs show (icon|short|full).
	PinnedTabs string `yaml:"pinned_tabs"`
	// ShowTabs: open notes are tabs above the note.
	ShowTabs bool `yaml:"show_tabs"`
	// TabsMode: how large the tabs are (normal|compact).
	TabsMode string `yaml:"tabs_mode"`
	// NoteWidth: how wide the read view's text is (normal|wide|full).
	NoteWidth string `yaml:"note_width"`
	// NoteFont: the font of rendered notes (sans|serif|mono).
	NoteFont string `yaml:"note_font"`
	// EditorTextSize: px in the editor; 0 = the same as NoteTextSize.
	EditorTextSize int `yaml:"editor_text_size"`
	// EditorLineNumbers: the editor shows line numbers.
	EditorLineNumbers bool `yaml:"editor_line_numbers"`
	// EditorWordWrap: the editor wraps long lines.
	EditorWordWrap bool `yaml:"editor_word_wrap"`
	// NewNoteType: the type a new note starts with (NoteTypes).
	NewNoteType string `yaml:"new_note_type"`
	// SidebarCalendar, SidebarTemplates: the sidebar shows these sections.
	SidebarCalendar  bool `yaml:"sidebar_calendar"`
	SidebarTemplates bool `yaml:"sidebar_templates"`
	// SidebarDensity: how tall the sidebar's rows are (normal|compact).
	SidebarDensity string `yaml:"sidebar_density"`
	// EmbedsAutoload: embeds load when scrolled into view, without a click.
	EmbedsAutoload bool `yaml:"embeds_autoload"`
	// ColorTheme: the colour palette (see ColorThemes).
	ColorTheme string `yaml:"color_theme"`
	// StartView: what / opens (see ValidStartView).
	StartView string `yaml:"start_view"`
	// NotifyMention, NotifyChange: in_app|off for @mentions and followed
	// note changes.
	NotifyMention string `yaml:"notify_mention"`
	NotifyChange  string `yaml:"notify_change"`
}

// Database engines (database.driver / BEDOCU_DB_DRIVER).
const (
	DriverSQLite   = "sqlite"
	DriverPostgres = "postgres"
	DriverMariaDB  = "mariadb"
)

// Drivers are the supported database.driver values; SSLModes the supported
// database.sslmode values.
var (
	Drivers  = []string{DriverSQLite, DriverPostgres, DriverMariaDB}
	SSLModes = []string{"disable", "require", "verify-full"}
)

// Database selects the database engine. SQLite (the default) ignores every
// other field and keeps <paths.data>/bedocu.db. The password is env-only
// (BEDOCU_DB_PASSWORD, BEDOCU_DB_PASSWORD_FILE or BEDOCU_DB_URL).
type Database struct {
	Driver string `yaml:"driver"` // BEDOCU_DB_DRIVER: sqlite|postgres|mariadb
	Host   string `yaml:"host"`   // BEDOCU_DB_HOST
	// Port: 0 = the engine default (5432 / 3306), filled in by Load.
	Port     int    `yaml:"port"`    // BEDOCU_DB_PORT
	Name     string `yaml:"name"`    // BEDOCU_DB_NAME
	User     string `yaml:"user"`    // BEDOCU_DB_USER
	Password string `yaml:"-"`       // BEDOCU_DB_PASSWORD / _PASSWORD_FILE (env only)
	SSLMode  string `yaml:"sslmode"` // BEDOCU_DB_SSLMODE: disable|require|verify-full
	// ConnectTimeout bounds the connection retries at startup.
	ConnectTimeout time.Duration `yaml:"connect_timeout"` // BEDOCU_DB_CONNECT_TIMEOUT
}

// DefaultPort is the engine's standard port, 0 for SQLite.
func (d Database) DefaultPort() int {
	switch d.Driver {
	case DriverPostgres:
		return 5432
	case DriverMariaDB:
		return 3306
	}
	return 0
}

// Server reports whether the engine is a database server (not SQLite).
func (d Database) Server() bool { return d.Driver == DriverPostgres || d.Driver == DriverMariaDB }

// Addr is host:port of a database server, for messages.
func (d Database) Addr() string {
	return net.JoinHostPort(d.Host, strconv.Itoa(d.Port))
}

// Auth holds session and login security settings (env only).
type Auth struct {
	CookieSecure       bool          // BEDOCU_COOKIE_SECURE
	SessionTTL         time.Duration // BEDOCU_SESSION_TTL: absolute session lifetime
	SessionIdleTimeout time.Duration // BEDOCU_SESSION_IDLE_TIMEOUT
	MaxSessionsPerUser int           // BEDOCU_MAX_SESSIONS_PER_USER (oldest evicted)
	PasswordMinLength  int           // BEDOCU_PASSWORD_MIN_LENGTH
	LoginMaxAttempts   int           // BEDOCU_LOGIN_MAX_ATTEMPTS per LoginWindow
	LoginWindow        time.Duration // fixed 15m window for LoginMaxAttempts
	GeoIPDB            string        // BEDOCU_GEOIP_DB: optional .mmdb path

	// Methods are the enabled sign-in methods in login page order
	// (BEDOCU_AUTH_METHODS); empty = none.
	Methods      []string
	CodeTTL      time.Duration // BEDOCU_AUTH_CODE_TTL: email one-time code lifetime
	MagicLinkTTL time.Duration // BEDOCU_AUTH_MAGIC_LINK_TTL
	// Signup lets visitors create their own account (role user)
	// (BEDOCU_AUTH_SIGNUP): the /signup form (password method), an email
	// code to an unused address (email_code) and first SSO sign-ins.
	Signup bool
	// AllowedDomains limits Signup to these email domains
	// (BEDOCU_AUTH_ALLOWED_DOMAINS, lowercase); empty = any.
	AllowedDomains []string
	WebAuthnRPName string // BEDOCU_WEBAUTHN_RP_NAME
	// SecretKey encrypts the client secrets of SSO providers added in the
	// GUI (BEDOCU_SECRET_KEY / _FILE, at least 32 characters); "" = those
	// providers are off.
	SecretKey string
	// SSO are the providers declared in env (BEDOCU_SSO_PROVIDERS), in list
	// order; startup syncs them into auth_providers.
	SSO []SSOProvider
}

// Webhooks holds the security settings of webhooks (env only, v9.0.0).
type Webhooks struct {
	// AllowPrivate lets webhooks use http:// and reach private addresses
	// (BEDOCU_WEBHOOK_ALLOW_PRIVATE). Off by default: any user could then
	// make the server call services inside its network.
	AllowPrivate bool
}

// Admin holds the bootstrap admin (env only).
type Admin struct {
	Username string // BEDOCU_ADMIN_USERNAME
	Password string // BEDOCU_ADMIN_PASSWORD
	Email    string // BEDOCU_ADMIN_EMAIL
}

// Default returns the built-in defaults (the lowest precedence layer).
func Default() Config {
	return Config{
		Server: Server{
			Port:     8080,
			BaseURL:  "http://localhost:8080",
			LogLevel: "info",
		},
		Paths: Paths{Notes: "./notes", Data: "./data"},
		Notes: Notes{
			VersionInterval:    10 * time.Minute,
			MaxVersionsPerDoc:  50,
			AutosaveDebounceMS: 1000,
			MaxDocumentMB:      5,

			ArchiveRetentionDays: 30,
		},
		Sharing: Sharing{PublicLinks: true, PublicRateLimitPerMin: 60},
		Search:  Search{MaxResults: 50},
		Uploads: Uploads{
			MaxUploadMB: 25,
			MaxAvatarKB: 1024,
			MaxEmojiKB:  256,
			MaxLogoKB:   1024,
			MaxImportMB: 512,
			AllowedTypes: []string{
				"image/png", "image/jpeg", "image/webp", "image/gif",
				"application/pdf", "text/plain", "application/zip",
			},
		},
		Logs: Logs{RetentionDays: 90},
		Defaults: Defaults{
			Theme:            "system",
			DateFormat:       "DD.MM.YYYY",
			TimeFormat:       "24h",
			FirstDayOfWeek:   "monday",
			Autosave:         true,
			NoteTextSize:     16,
			SyntaxTheme:      "github-dark",
			ViewerInsights:   true,
			TocPosition:      "right",
			PinnedTabs:       "short",
			ShowTabs:         true,
			TabsMode:         "normal",
			NoteWidth:        "normal",
			NoteFont:         "sans",
			EditorWordWrap:   true,
			NewNoteType:      "documentation",
			SidebarCalendar:  true,
			SidebarTemplates: true,
			SidebarDensity:   "normal",
			ColorTheme:       "neutral",
			StartView:        "home",
			NotifyMention:    "in_app",
			NotifyChange:     "in_app",
		},
		Database: Database{
			Driver:         DriverSQLite,
			Name:           "bedocu",
			SSLMode:        "disable",
			ConnectTimeout: 60 * time.Second,
		},
		Auth: Auth{
			CookieSecure:       false,
			SessionTTL:         720 * time.Hour,
			SessionIdleTimeout: 168 * time.Hour,
			MaxSessionsPerUser: 10,
			PasswordMinLength:  12,
			LoginMaxAttempts:   5,
			LoginWindow:        15 * time.Minute,
			Methods:            []string{MethodPassword},
			CodeTTL:            10 * time.Minute,
			MagicLinkTTL:       15 * time.Minute,
			WebAuthnRPName:     "bedocu",
		},
		Mail: Mail{Port: 587, TLS: "starttls"},
	}
}

// LookupFunc looks up an environment variable; EnvLookup(os.Environ()) in
// production, a map in tests.
type LookupFunc func(key string) (string, bool)

// Load builds the configuration from defaults, the YAML file named by
// BEDOCU_CONFIG (default ./config.yaml) and BEDOCU_* variables from lookup,
// then validates it. A missing default config file is not an error; a
// missing file explicitly named by BEDOCU_CONFIG is.
func Load(lookup LookupFunc) (*Config, error) {
	if lookup == nil {
		lookup = os.LookupEnv
	}
	cfg := Default()

	path, explicit := lookup(envConfigPath)
	if !explicit || path == "" {
		path, explicit = DefaultConfigPath, false
	}
	data, err := os.ReadFile(path) //nolint:gosec // path comes from the operator
	switch {
	case err == nil:
		if err := decodeYAML(data, &cfg); err != nil {
			return nil, fmt.Errorf("config: %s: %w", path, err)
		}
		cfg.ConfigFile = path
	case errors.Is(err, fs.ErrNotExist) && !explicit:
		// No config file: defaults + env only.
	default:
		return nil, fmt.Errorf("config: read %s: %w", path, err)
	}

	problems := applyEnv(&cfg, lookup)
	problems = append(problems, applySSO(&cfg, lookup)...)
	problems = append(problems, cfg.validate()...)
	if len(problems) > 0 {
		return nil, &ValidationError{Problems: problems}
	}
	return &cfg, nil
}

func decodeYAML(data []byte, cfg *Config) error {
	data = normalizeYAMLKeys(data, cfg) // camelCase, kebab-case, ... → snake_case
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true) // typos in keys are errors, not silent no-ops
	if err := dec.Decode(cfg); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}

// DBPath is the SQLite database file inside the data directory.
func (c *Config) DBPath() string { return filepath.Join(c.Paths.Data, "bedocu.db") }

// AvatarsDir is where uploaded avatars are stored.
func (c *Config) AvatarsDir() string { return filepath.Join(c.Paths.Data, "avatars") }

// SlogLevel returns the configured log level for log/slog.
func (s Server) SlogLevel() slog.Level {
	var l slog.Level
	if err := l.UnmarshalText([]byte(s.LogLevel)); err != nil {
		return slog.LevelInfo
	}
	return l
}

// Addr is the listen address for net/http.
func (s Server) Addr() string { return fmt.Sprintf(":%d", s.Port) }

// MaxUploadBytes is the attachment size limit in bytes.
func (u Uploads) MaxUploadBytes() int64 { return int64(u.MaxUploadMB) << 20 }

// EmojisDir is where custom emojis are stored.
func (c *Config) EmojisDir() string { return filepath.Join(c.Paths.Data, "emojis") }

// MaxEmojiBytes is the custom emoji upload limit in bytes.
func (u Uploads) MaxEmojiBytes() int64 { return int64(u.MaxEmojiKB) << 10 }

// BrandingDir is where the personal logos are stored.
func (c *Config) BrandingDir() string { return filepath.Join(c.Paths.Data, "branding") }

// OAuthLogosDir is where the logos of OAuth apps are stored.
func (c *Config) OAuthLogosDir() string { return filepath.Join(c.Paths.Data, "oauth-logos") }

// MaxLogoBytes is the logo upload limit in bytes (personal and OAuth app logos).
func (u Uploads) MaxLogoBytes() int64 { return int64(u.MaxLogoKB) << 10 }

// ValidColor reports whether v is an accent colour: #rrggbb in lowercase.
func ValidColor(v string) bool {
	if len(v) != 7 || v[0] != '#' {
		return false
	}
	for _, r := range v[1:] {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

// ValidStartView reports whether v is a start view: home, last, search,
// recent, project:<id> or document:<id> (id a positive integer).
func ValidStartView(v string) bool {
	switch v {
	case "home", "last", "search", "recent":
		return true
	}
	for _, prefix := range []string{"project:", "document:"} {
		if rest, ok := strings.CutPrefix(v, prefix); ok {
			if rest == "" || rest[0] == '0' || len(rest) > 18 {
				return false
			}
			for _, r := range rest {
				if r < '0' || r > '9' {
					return false
				}
			}
			return true
		}
	}
	return false
}

// MaxAvatarBytes is the avatar size limit in bytes.
func (u Uploads) MaxAvatarBytes() int64 { return int64(u.MaxAvatarKB) << 10 }

// MaxImportBytes is the size limit of an uploaded backup zip in bytes.
func (u Uploads) MaxImportBytes() int64 { return int64(u.MaxImportMB) << 20 }
