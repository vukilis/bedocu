package config

import (
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"time"
)

// envVar binds one BEDOCU_* variable to a config field.
type envVar struct {
	name string
	set  func(c *Config, v string) error
}

// envVars lists every supported variable. Keep in sync with .env.example.
var envVars = []envVar{
	// Admin bootstrap.
	{"BEDOCU_ADMIN_USERNAME", func(c *Config, v string) error { c.Admin.Username = v; return nil }},
	{"BEDOCU_ADMIN_PASSWORD", func(c *Config, v string) error { c.Admin.Password = v; return nil }},
	{"BEDOCU_ADMIN_EMAIL", func(c *Config, v string) error { c.Admin.Email = v; return nil }},

	// Server.
	{"BEDOCU_PORT", intVar(func(c *Config) *int { return &c.Server.Port })},
	{"BEDOCU_BASE_URL", func(c *Config, v string) error { c.Server.BaseURL = v; return nil }},
	{"BEDOCU_LOG_LEVEL", func(c *Config, v string) error { c.Server.LogLevel = strings.ToLower(v); return nil }},
	{"BEDOCU_TRUSTED_PROXIES", func(c *Config, v string) error {
		p, err := parsePrefixes(v)
		c.Server.TrustedProxies = p
		return err
	}},

	// Sessions & security.
	{"BEDOCU_COOKIE_SECURE", boolVar(func(c *Config) *bool { return &c.Auth.CookieSecure })},
	{"BEDOCU_SESSION_TTL", durationVar(func(c *Config) *time.Duration { return &c.Auth.SessionTTL })},
	{"BEDOCU_SESSION_IDLE_TIMEOUT", durationVar(func(c *Config) *time.Duration { return &c.Auth.SessionIdleTimeout })},
	{"BEDOCU_MAX_SESSIONS_PER_USER", intVar(func(c *Config) *int { return &c.Auth.MaxSessionsPerUser })},
	{"BEDOCU_PASSWORD_MIN_LENGTH", intVar(func(c *Config) *int { return &c.Auth.PasswordMinLength })},
	{"BEDOCU_LOGIN_MAX_ATTEMPTS", intVar(func(c *Config) *int { return &c.Auth.LoginMaxAttempts })},
	{"BEDOCU_GEOIP_DB", func(c *Config, v string) error { c.Auth.GeoIPDB = v; return nil }},
	{"BEDOCU_PPROF", boolVar(func(c *Config) *bool { return &c.Server.Pprof })},
	{"BEDOCU_PUBLIC_SHARING", boolVar(func(c *Config) *bool { return &c.Sharing.PublicLinks })},

	// Retention & limits.
	{"BEDOCU_LOG_RETENTION_DAYS", intVar(func(c *Config) *int { return &c.Logs.RetentionDays })},
	{"BEDOCU_MAX_VERSIONS_PER_DOC", intVar(func(c *Config) *int { return &c.Notes.MaxVersionsPerDoc })},
	{"BEDOCU_ARCHIVE_RETENTION_DAYS", intVar(func(c *Config) *int { return &c.Notes.ArchiveRetentionDays })},
	{"BEDOCU_MAX_DOCUMENT_MB", intVar(func(c *Config) *int { return &c.Notes.MaxDocumentMB })},
	{"BEDOCU_MAX_UPLOAD_MB", intVar(func(c *Config) *int { return &c.Uploads.MaxUploadMB })},
	{"BEDOCU_MAX_AVATAR_KB", intVar(func(c *Config) *int { return &c.Uploads.MaxAvatarKB })},
	{"BEDOCU_MAX_EMOJI_KB", intVar(func(c *Config) *int { return &c.Uploads.MaxEmojiKB })},
	{"BEDOCU_MAX_IMPORT_MB", intVar(func(c *Config) *int { return &c.Uploads.MaxImportMB })},

	// Default user preferences.
	{"BEDOCU_DEFAULT_THEME", func(c *Config, v string) error { c.Defaults.Theme = v; return nil }},
	{"BEDOCU_DEFAULT_DATE_FORMAT", func(c *Config, v string) error { c.Defaults.DateFormat = v; return nil }},
	{"BEDOCU_DEFAULT_TIME_FORMAT", func(c *Config, v string) error { c.Defaults.TimeFormat = v; return nil }},
	{"BEDOCU_DEFAULT_FIRST_DAY_OF_WEEK", func(c *Config, v string) error { c.Defaults.FirstDayOfWeek = strings.ToLower(v); return nil }},
	{"BEDOCU_DEFAULT_AUTOSAVE", boolVar(func(c *Config) *bool { return &c.Defaults.Autosave })},
	{"BEDOCU_DEFAULT_VIEWER_INSIGHTS", boolVar(func(c *Config) *bool { return &c.Defaults.ViewerInsights })},
	{"BEDOCU_DEFAULT_SILENT_NOTIFICATIONS", boolVar(func(c *Config) *bool { return &c.Defaults.SilentNotifications })},
	{"BEDOCU_DEFAULT_NOTE_TEXT_SIZE", intVar(func(c *Config) *int { return &c.Defaults.NoteTextSize })},
	{"BEDOCU_DEFAULT_SYNTAX_THEME", func(c *Config, v string) error { c.Defaults.SyntaxTheme = v; return nil }},
	{"BEDOCU_DEFAULT_TOC_POSITION", func(c *Config, v string) error { c.Defaults.TocPosition = strings.ToLower(v); return nil }},
}

// applyEnv overlays BEDOCU_* variables. An unset or empty variable leaves the
// lower layer untouched (compose's env_file passes `X=` as an empty string).
// Secrets are trimmed of surrounding whitespace except the admin password.
func applyEnv(c *Config, lookup LookupFunc) []string {
	var problems []string
	for _, ev := range envVars {
		v, ok := lookup(ev.name)
		if ev.name != "BEDOCU_ADMIN_PASSWORD" {
			v = strings.TrimSpace(v)
		}
		if !ok || v == "" {
			continue
		}
		if err := ev.set(c, v); err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", ev.name, err))
		}
	}
	return problems
}

func intVar(field func(*Config) *int) func(*Config, string) error {
	return func(c *Config, v string) error {
		n, err := strconv.Atoi(v)
		if err != nil {
			return fmt.Errorf("invalid integer %q", v)
		}
		*field(c) = n
		return nil
	}
}

func boolVar(field func(*Config) *bool) func(*Config, string) error {
	return func(c *Config, v string) error {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return fmt.Errorf("invalid boolean %q (use true or false)", v)
		}
		*field(c) = b
		return nil
	}
}

func durationVar(field func(*Config) *time.Duration) func(*Config, string) error {
	return func(c *Config, v string) error {
		d, err := time.ParseDuration(v)
		if err != nil {
			return fmt.Errorf("invalid duration %q (e.g. 720h, 30m)", v)
		}
		*field(c) = d
		return nil
	}
}

// parsePrefixes parses comma-separated CIDRs or bare IPs (a bare IP becomes
// a single-host prefix).
func parsePrefixes(v string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	var bad []string
	for s := range strings.SplitSeq(v, ",") {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if strings.Contains(s, "/") {
			p, err := netip.ParsePrefix(s)
			if err != nil {
				bad = append(bad, s)
				continue
			}
			out = append(out, p.Masked())
			continue
		}
		a, err := netip.ParseAddr(s)
		if err != nil {
			bad = append(bad, s)
			continue
		}
		a = a.Unmap()
		out = append(out, netip.PrefixFrom(a, a.BitLen()))
	}
	if len(bad) > 0 {
		return nil, fmt.Errorf("invalid CIDR or IP: %s", strings.Join(bad, ", "))
	}
	return out, nil
}
