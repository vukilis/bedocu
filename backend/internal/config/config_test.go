package config

import (
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// env returns a LookupFunc backed by a map.
func env(m map[string]string) LookupFunc {
	return func(k string) (string, bool) {
		v, ok := m[k]
		return v, ok
	}
}

// writeYAML writes a config file and returns its path.
func writeYAML(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDefaultsAreValid(t *testing.T) {
	c := Default()
	if p := c.validate(); len(p) > 0 {
		t.Fatalf("defaults invalid: %v", p)
	}
}

func TestLoadPrecedence(t *testing.T) {
	yamlPath := writeYAML(t, `
server:
  port: 9000
  base_url: https://docs.example.com/
notes:
  version_interval: 5m
  max_versions_per_doc: 20
uploads:
  allowed_types: [image/png]
defaults:
  theme: dark
  autosave: false
`)

	tests := []struct {
		name  string
		env   map[string]string
		check func(t *testing.T, c *Config)
	}{
		{
			name: "defaults only when default file missing",
			env:  map[string]string{},
			check: func(t *testing.T, c *Config) {
				// The test runs in internal/config, where ./config.yaml does not exist.
				if c.ConfigFile != "" || c.Server.Port != 8080 || c.Defaults.Theme != "system" {
					t.Errorf("got file=%q port=%d theme=%q", c.ConfigFile, c.Server.Port, c.Defaults.Theme)
				}
			},
		},
		{
			name: "yaml overrides defaults",
			env:  map[string]string{"BEDOCU_CONFIG": yamlPath},
			check: func(t *testing.T, c *Config) {
				if c.Server.Port != 9000 {
					t.Errorf("port = %d, want 9000", c.Server.Port)
				}
				if c.Server.BaseURL != "https://docs.example.com" {
					t.Errorf("base_url = %q, want trailing slash trimmed", c.Server.BaseURL)
				}
				if c.Notes.VersionInterval != 5*time.Minute || c.Notes.MaxVersionsPerDoc != 20 {
					t.Errorf("notes = %+v", c.Notes)
				}
				if !reflect.DeepEqual(c.Uploads.AllowedTypes, []string{"image/png"}) {
					t.Errorf("allowed_types = %v", c.Uploads.AllowedTypes)
				}
				if c.Defaults.Theme != "dark" || c.Defaults.Autosave {
					t.Errorf("defaults = %+v", c.Defaults)
				}
				// Untouched keys keep code defaults.
				if c.Uploads.MaxUploadMB != 25 || c.Defaults.TimeFormat != "24h" {
					t.Errorf("unset keys lost defaults: %+v %+v", c.Uploads, c.Defaults)
				}
			},
		},
		{
			name: "env overrides yaml",
			env: map[string]string{
				"BEDOCU_CONFIG":                      yamlPath,
				"BEDOCU_PORT":                        "9100",
				"BEDOCU_DEFAULT_THEME":               "light",
				"BEDOCU_DEFAULT_AUTOSAVE":            "true",
				"BEDOCU_MAX_VERSIONS_PER_DOC":        "7",
				"BEDOCU_MAX_DOCUMENT_MB":             "12",
				"BEDOCU_SESSION_TTL":                 "24h",
				"BEDOCU_SESSION_IDLE_TIMEOUT":        "1h30m",
				"BEDOCU_COOKIE_SECURE":               "true",
				"BEDOCU_TRUSTED_PROXIES":             " 172.16.0.0/12, 10.0.0.1 ,,fd00::/8",
				"BEDOCU_LOG_LEVEL":                   "DEBUG",
				"BEDOCU_PUBLIC_SHARING":              "false",
				"BEDOCU_WEBHOOK_ALLOW_PRIVATE":       "true",
				"BEDOCU_ADMIN_USERNAME":              "root",
				"BEDOCU_ADMIN_PASSWORD":              "a-long-enough-password",
				"BEDOCU_ADMIN_EMAIL":                 "root@example.com",
				"BEDOCU_DEFAULT_NOTE_TEXT_SIZE":      "18",
				"BEDOCU_DEFAULT_DATE_FORMAT":         "YYYY-MM-DD",
				"BEDOCU_DEFAULT_FIRST_DAY_OF_WEEK":   "Sunday",
				"BEDOCU_DEFAULT_TOC_POSITION":        "Left",
				"BEDOCU_DEFAULT_PINNED_TABS":         "Icon",
				"BEDOCU_DEFAULT_SHOW_TABS":           "false",
				"BEDOCU_DEFAULT_TABS_MODE":           "Compact",
				"BEDOCU_DEFAULT_NOTE_WIDTH":          "Wide",
				"BEDOCU_DEFAULT_NOTE_FONT":           "Serif",
				"BEDOCU_DEFAULT_EDITOR_TEXT_SIZE":    "14",
				"BEDOCU_DEFAULT_EDITOR_LINE_NUMBERS": "true",
				"BEDOCU_DEFAULT_EDITOR_WORD_WRAP":    "false",
				"BEDOCU_DEFAULT_NEW_NOTE_TYPE":       "Todo",
				"BEDOCU_DEFAULT_SIDEBAR_CALENDAR":    "false",
				"BEDOCU_DEFAULT_SIDEBAR_TEMPLATES":   "false",
				"BEDOCU_DEFAULT_SIDEBAR_DENSITY":     "Compact",
				"BEDOCU_DEFAULT_EMBEDS_AUTOLOAD":     "true",
				"BEDOCU_EMBEDS":                      " YouTube, figma ,,",
				"BEDOCU_MAX_EMOJI_KB":                "64",
				"BEDOCU_MAX_LOGO_KB":                 "512",
				"BEDOCU_DEFAULT_COLOR_THEME":         "Ocean",
				"BEDOCU_DEFAULT_START_VIEW":          "project:4",
				"BEDOCU_DEFAULT_NOTIFY_MENTION":      "off",
				"BEDOCU_DEFAULT_NOTIFY_CHANGE":       "IN_APP",
				"BEDOCU_NOTES_DIR":                   "/srv/notes",
				"BEDOCU_DATA_DIR":                    "/srv/data",
				"BEDOCU_PUBLIC_RATE_LIMIT_PER_MIN":   "30",
				"BEDOCU_SEARCH_MAX_RESULTS":          "20",
				"BEDOCU_AUTOSAVE_DEBOUNCE_MS":        "800",
				"BEDOCU_ALLOWED_TYPES":               " image/png, application/pdf ,,",
			},
			check: func(t *testing.T, c *Config) {
				if c.Server.Port != 9100 || c.Defaults.Theme != "light" || !c.Defaults.Autosave {
					t.Errorf("env did not override yaml: port=%d theme=%q autosave=%v",
						c.Server.Port, c.Defaults.Theme, c.Defaults.Autosave)
				}
				if c.Notes.MaxVersionsPerDoc != 7 || c.Notes.VersionInterval != 5*time.Minute || c.Notes.MaxDocumentBytes() != 12<<20 {
					t.Errorf("notes = %+v", c.Notes)
				}
				if c.Auth.SessionTTL != 24*time.Hour || c.Auth.SessionIdleTimeout != 90*time.Minute || !c.Auth.CookieSecure {
					t.Errorf("auth = %+v", c.Auth)
				}
				want := []netip.Prefix{
					netip.MustParsePrefix("172.16.0.0/12"),
					netip.MustParsePrefix("10.0.0.1/32"),
					netip.MustParsePrefix("fd00::/8"),
				}
				if !reflect.DeepEqual(c.Server.TrustedProxies, want) {
					t.Errorf("trusted proxies = %v, want %v", c.Server.TrustedProxies, want)
				}
				if c.Server.LogLevel != "debug" || c.Server.SlogLevel().String() != "DEBUG" {
					t.Errorf("log level = %q", c.Server.LogLevel)
				}
				if !c.Webhooks.AllowPrivate || Default().Webhooks.AllowPrivate {
					t.Errorf("webhooks = %+v, want allow_private from env, off by default", c.Webhooks)
				}
				if c.Sharing.PublicLinks {
					t.Error("public sharing should be off")
				}
				if c.Admin != (Admin{Username: "root", Password: "a-long-enough-password", Email: "root@example.com"}) {
					t.Errorf("admin = %+v", c.Admin)
				}
				if c.Uploads.MaxLogoBytes() != 512<<10 || c.Defaults.ColorTheme != "ocean" || c.Defaults.StartView != "project:4" ||
					c.Defaults.NotifyMention != "off" || c.Defaults.NotifyChange != "in_app" {
					t.Errorf("v4 defaults = %+v, logo %d", c.Defaults, c.Uploads.MaxLogoKB)
				}
				if c.Defaults.TabsMode != "compact" {
					t.Errorf("tabs mode = %q", c.Defaults.TabsMode)
				}
				if d := c.Defaults; d.NoteWidth != "wide" || d.NoteFont != "serif" || d.EditorTextSize != 14 || !d.EditorLineNumbers ||
					d.EditorWordWrap || d.NewNoteType != "todo" || d.SidebarCalendar || d.SidebarTemplates || d.SidebarDensity != "compact" {
					t.Errorf("v8.5 defaults = %+v", d)
				}
				if !c.Defaults.EmbedsAutoload || !slices.Equal(c.Embeds.Providers, []string{"youtube", "figma"}) {
					t.Errorf("embeds = %v, autoload = %v", c.Embeds.Providers, c.Defaults.EmbedsAutoload)
				}
				if c.Defaults.ShowTabs {
					t.Error("show tabs = true")
				}
				if c.Defaults.PinnedTabs != "icon" {
					t.Errorf("pinned tabs = %q", c.Defaults.PinnedTabs)
				}
				if c.Defaults.TocPosition != "left" || c.Uploads.MaxEmojiBytes() != 64<<10 {
					t.Errorf("toc/emoji = %q %d", c.Defaults.TocPosition, c.Uploads.MaxEmojiKB)
				}
				if c.Paths != (Paths{Notes: "/srv/notes", Data: "/srv/data"}) || c.Sharing.PublicRateLimitPerMin != 30 ||
					c.Search.MaxResults != 20 || c.Notes.AutosaveDebounceMS != 800 {
					t.Errorf("paths=%+v rate=%d search=%d debounce=%d", c.Paths, c.Sharing.PublicRateLimitPerMin,
						c.Search.MaxResults, c.Notes.AutosaveDebounceMS)
				}
				if !reflect.DeepEqual(c.Uploads.AllowedTypes, []string{"image/png", "application/pdf"}) {
					t.Errorf("allowed types = %q", c.Uploads.AllowedTypes)
				}
				if c.Defaults.NoteTextSize != 18 || c.Defaults.DateFormat != "YYYY-MM-DD" || c.Defaults.FirstDayOfWeek != "sunday" {
					t.Errorf("defaults = %+v", c.Defaults)
				}
			},
		},
		{
			name: "empty env value keeps lower layer",
			env: map[string]string{
				"BEDOCU_CONFIG":          yamlPath,
				"BEDOCU_PORT":            "",
				"BEDOCU_TRUSTED_PROXIES": "",
				"BEDOCU_GEOIP_DB":        "  ",
			},
			check: func(t *testing.T, c *Config) {
				if c.Server.Port != 9000 || len(c.Server.TrustedProxies) != 0 || c.Auth.GeoIPDB != "" {
					t.Errorf("port=%d proxies=%v geoip=%q", c.Server.Port, c.Server.TrustedProxies, c.Auth.GeoIPDB)
				}
			},
		},
		{
			name: "empty yaml file",
			env:  map[string]string{"BEDOCU_CONFIG": writeYAML(t, "# nothing here\n")},
			check: func(t *testing.T, c *Config) {
				if c.Server.Port != 8080 {
					t.Errorf("port = %d", c.Server.Port)
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := Load(env(tt.env))
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			tt.check(t, c)
		})
	}
}

func TestLoadErrors(t *testing.T) {
	geoip := filepath.Join(t.TempDir(), "GeoLite2-City.mmdb")
	if err := os.WriteFile(geoip, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		yaml string // optional config file content
		env  map[string]string
		want []string // substrings that must all appear in the error
	}{
		{
			name: "explicit config file missing",
			env:  map[string]string{"BEDOCU_CONFIG": filepath.Join(t.TempDir(), "missing.yaml")},
			want: []string{"read", "missing.yaml"},
		},
		{name: "unknown yaml key", yaml: "server:\n  prot: 1\n", want: []string{"prot"}},
		{name: "bad yaml duration", yaml: "notes:\n  version_interval: soon\n", want: []string{"soon"}},
		{name: "yaml int as duration", yaml: "notes:\n  version_interval: 600\n", want: []string{"line 2", "time.Duration"}},
		{name: "port out of range", env: map[string]string{"BEDOCU_PORT": "70000"}, want: []string{"BEDOCU_PORT must be between 1 and 65535"}},
		{name: "port not a number", env: map[string]string{"BEDOCU_PORT": "http"}, want: []string{`BEDOCU_PORT: invalid integer "http"`}},
		{name: "bad bool", env: map[string]string{"BEDOCU_COOKIE_SECURE": "yes"}, want: []string{"BEDOCU_COOKIE_SECURE: invalid boolean"}},
		{name: "bad duration", env: map[string]string{"BEDOCU_SESSION_TTL": "30d"}, want: []string{"BEDOCU_SESSION_TTL: invalid duration"}},
		{name: "zero duration", env: map[string]string{"BEDOCU_SESSION_IDLE_TIMEOUT": "0s"}, want: []string{"BEDOCU_SESSION_IDLE_TIMEOUT must be greater than 0"}},
		{name: "bad cidr", env: map[string]string{"BEDOCU_TRUSTED_PROXIES": "10.0.0.0/8,10.0.0.0/33,nope"}, want: []string{"10.0.0.0/33, nope"}},
		{name: "bad base url", env: map[string]string{"BEDOCU_BASE_URL": "localhost:8080"}, want: []string{"BEDOCU_BASE_URL must be an absolute http(s) URL"}},
		{name: "bad log level", env: map[string]string{"BEDOCU_LOG_LEVEL": "trace"}, want: []string{"BEDOCU_LOG_LEVEL must be one of debug|info|warn|error"}},
		{name: "bad theme", env: map[string]string{"BEDOCU_DEFAULT_THEME": "blue"}, want: []string{"defaults.theme"}},
		{name: "unknown syntax theme", env: map[string]string{"BEDOCU_DEFAULT_SYNTAX_THEME": "neon"}, want: []string{"defaults.syntax_theme"}},
		{name: "unknown pinned tabs", env: map[string]string{"BEDOCU_DEFAULT_PINNED_TABS": "tiny"}, want: []string{"defaults.pinned_tabs"}},
		{name: "unknown tabs mode", env: map[string]string{"BEDOCU_DEFAULT_TABS_MODE": "tiny"}, want: []string{"defaults.tabs_mode"}},
		{name: "bad note_width", env: map[string]string{"BEDOCU_DEFAULT_NOTE_WIDTH": "huge"}, want: []string{"defaults.note_width"}},
		{name: "bad note_font", env: map[string]string{"BEDOCU_DEFAULT_NOTE_FONT": "comic"}, want: []string{"defaults.note_font"}},
		{name: "bad editor_text_size", env: map[string]string{"BEDOCU_DEFAULT_EDITOR_TEXT_SIZE": "9"}, want: []string{"defaults.editor_text_size"}},
		{name: "bad new_note_type", env: map[string]string{"BEDOCU_DEFAULT_NEW_NOTE_TYPE": "recipe"}, want: []string{"defaults.new_note_type"}},
		{name: "bad sidebar_density", env: map[string]string{"BEDOCU_DEFAULT_SIDEBAR_DENSITY": "tiny"}, want: []string{"defaults.sidebar_density"}},
		{name: "unknown embed provider", env: map[string]string{"BEDOCU_EMBEDS": "youtube,tiktok"}, want: []string{"BEDOCU_EMBEDS", "tiktok"}},
		{name: "unknown toc position", env: map[string]string{"BEDOCU_DEFAULT_TOC_POSITION": "top"}, want: []string{"defaults.toc_position"}},
		{name: "zero emoji limit", env: map[string]string{"BEDOCU_MAX_EMOJI_KB": "0"}, want: []string{"uploads.max_emoji_kb"}},
		{name: "zero logo limit", env: map[string]string{"BEDOCU_MAX_LOGO_KB": "0"}, want: []string{"uploads.max_logo_kb"}},
		{name: "unknown color theme", env: map[string]string{"BEDOCU_DEFAULT_COLOR_THEME": "neon"}, want: []string{"defaults.color_theme"}},
		{name: "bad start view", env: map[string]string{"BEDOCU_DEFAULT_START_VIEW": "project:"}, want: []string{"defaults.start_view"}},
		{name: "bad notify mode", env: map[string]string{"BEDOCU_DEFAULT_NOTIFY_MENTION": "email"}, want: []string{"defaults.notify_mention"}},
		{name: "bad notify change", env: map[string]string{"BEDOCU_DEFAULT_NOTIFY_CHANGE": "digest"}, want: []string{"defaults.notify_change"}},
		{name: "bad time format", env: map[string]string{"BEDOCU_DEFAULT_TIME_FORMAT": "13h"}, want: []string{"time_format"}},
		{name: "bad first day", env: map[string]string{"BEDOCU_DEFAULT_FIRST_DAY_OF_WEEK": "friday"}, want: []string{"first_day_of_week"}},
		{name: "bad date format", env: map[string]string{"BEDOCU_DEFAULT_DATE_FORMAT": "YY"}, want: []string{"date_format"}},
		{name: "note text size", env: map[string]string{"BEDOCU_DEFAULT_NOTE_TEXT_SIZE": "64"}, want: []string{"note_text_size"}},
		{name: "non-positive limits", env: map[string]string{
			"BEDOCU_MAX_UPLOAD_MB": "0", "BEDOCU_MAX_AVATAR_KB": "-1", "BEDOCU_LOG_RETENTION_DAYS": "0",
			"BEDOCU_MAX_VERSIONS_PER_DOC": "0", "BEDOCU_MAX_SESSIONS_PER_USER": "0", "BEDOCU_LOGIN_MAX_ATTEMPTS": "0",
		}, want: []string{"MAX_UPLOAD_MB", "MAX_AVATAR_KB", "LOG_RETENTION_DAYS", "MAX_VERSIONS_PER_DOC", "MAX_SESSIONS_PER_USER", "LOGIN_MAX_ATTEMPTS"}},
		{name: "document size", env: map[string]string{"BEDOCU_MAX_DOCUMENT_MB": "0"}, want: []string{"MAX_DOCUMENT_MB must be greater than 0"}},
		{name: "document size too big", env: map[string]string{"BEDOCU_MAX_DOCUMENT_MB": "65"}, want: []string{"MAX_DOCUMENT_MB must be at most 64"}},
		{name: "bad mime", yaml: "uploads:\n  allowed_types: [png]\n", want: []string{`invalid MIME type "png"`}},
		{name: "empty mime list", yaml: "uploads:\n  allowed_types: []\n", want: []string{"at least one MIME type"}},
		{name: "password min length too low", env: map[string]string{"BEDOCU_PASSWORD_MIN_LENGTH": "4"}, want: []string{"BEDOCU_PASSWORD_MIN_LENGTH must be at least 8"}},
		{name: "admin password too short", env: map[string]string{"BEDOCU_ADMIN_PASSWORD": "short"}, want: []string{"BEDOCU_ADMIN_PASSWORD must be at least BEDOCU_PASSWORD_MIN_LENGTH=12"}},
		{name: "admin password without username", env: map[string]string{"BEDOCU_ADMIN_PASSWORD": "long-enough-password"}, want: []string{"BEDOCU_ADMIN_USERNAME must be set"}},
		{name: "bad admin email", env: map[string]string{"BEDOCU_ADMIN_EMAIL": "not-an-email"}, want: []string{"BEDOCU_ADMIN_EMAIL"}},
		{name: "geoip missing", env: map[string]string{"BEDOCU_GEOIP_DB": "/nonexistent/x.mmdb"}, want: []string{"BEDOCU_GEOIP_DB"}},
		{name: "errors are aggregated", env: map[string]string{"BEDOCU_PORT": "0", "BEDOCU_DEFAULT_THEME": "x", "BEDOCU_LOG_LEVEL": "loud"},
			want: []string{"BEDOCU_PORT", "defaults.theme", "BEDOCU_LOG_LEVEL"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := map[string]string{}
			for k, v := range tt.env {
				m[k] = v
			}
			if tt.yaml != "" {
				m["BEDOCU_CONFIG"] = writeYAML(t, tt.yaml)
			}
			_, err := Load(env(m))
			if err == nil {
				t.Fatal("Load succeeded, want error")
			}
			for _, w := range tt.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error %q does not contain %q", err, w)
				}
			}
		})
	}

	// Sanity: a valid GeoIP path passes, and validation errors are typed.
	if _, err := Load(env(map[string]string{"BEDOCU_GEOIP_DB": geoip})); err != nil {
		t.Errorf("valid GeoIP path rejected: %v", err)
	}
	_, err := Load(env(map[string]string{"BEDOCU_PORT": "0"}))
	var ve *ValidationError
	if !errors.As(err, &ve) || len(ve.Problems) != 1 {
		t.Errorf("want *ValidationError with 1 problem, got %v", err)
	}
}

func TestHelpers(t *testing.T) {
	c := Default()
	c.Paths.Data = "/srv/data"
	if got := c.DBPath(); got != "/srv/data/bedocu.db" {
		t.Errorf("DBPath = %q", got)
	}
	if got := c.Server.Addr(); got != ":8080" {
		t.Errorf("Addr = %q", got)
	}
	if got := c.Uploads.MaxUploadBytes(); got != 25<<20 {
		t.Errorf("MaxUploadBytes = %d", got)
	}
}

func TestValidStartView(t *testing.T) {
	for v, want := range map[string]bool{
		"home": true, "last": true, "search": true, "recent": true, "project:1": true, "document:12345": true,
		"": false, "Home": false, "project:": false, "project:0": false, "project:01": false, "project:-1": false,
		"document:1a": false, "folder:1": false, "project:1234567890123456789": false,
	} {
		if got := ValidStartView(v); got != want {
			t.Errorf("ValidStartView(%q) = %v, want %v", v, got, want)
		}
	}
	for v, want := range map[string]bool{"#a1b2c3": true, "#A1B2C3": false, "#abc": false, "a1b2c3d": false, "": false, "#gggggg": false} {
		if got := ValidColor(v); got != want {
			t.Errorf("ValidColor(%q) = %v, want %v", v, got, want)
		}
	}
}
