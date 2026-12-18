package config

import (
	"fmt"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/vukilis/bedocu/internal/ssotemplates"
)

// SSO providers declared in env (decided 2026-12-15, v5.0.0): besides the
// GUI, BEDOCU_SSO_PROVIDERS lists keys and BEDOCU_SSO_<K>_* configure each
// one. Startup syncs them into auth_providers (internal/ssoproviders).

// EnvSSOProviders is the comma list of env SSO provider keys.
const EnvSSOProviders = "BEDOCU_SSO_PROVIDERS"

// envSSOPrefix starts every per-provider variable; those names are dynamic,
// so EnvLookup passes them through by exact name.
const envSSOPrefix = "BEDOCU_SSO_"

// MaxSSONameLen is the longest provider name (auth_providers.name).
const MaxSSONameLen = 64

// maxSSOAdminGroupLen fits auth_providers.admin_group (MariaDB VARCHAR(255)).
const maxSSOAdminGroupLen = 255

var ssoKeyRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

// SSOProvider is one env SSO provider with the template's values resolved
// (env overrides win). Issuer is set only for oidc providers whose
// endpoints are discovered at startup; URLs the env did not set are then
// empty.
type SSOProvider struct {
	Key                string // lowercase key from BEDOCU_SSO_PROVIDERS
	Template           string
	Name               string
	ClientID           string
	ClientSecret       string
	Issuer             string
	AuthURL            string
	TokenURL           string
	UserinfoURL        string
	Scopes             string // space-separated
	FieldSubject       string
	FieldUsername      string
	FieldEmail         string
	FieldDisplayName   string
	FieldEmailVerified string
	// FieldGroups is the userinfo key with the user's groups and
	// AdminGroup the claimed group that grants admin ("" = off).
	FieldGroups string
	AdminGroup  string
	TrustEmail  bool
}

// SSOEnvPrefix is the variable prefix of provider key k (BEDOCU_SSO_<K>_).
func SSOEnvPrefix(key string) string { return envSSOPrefix + strings.ToUpper(key) + "_" }

// applySSO reads BEDOCU_SSO_PROVIDERS and the per-provider variables.
func applySSO(c *Config, lookup LookupFunc) []string {
	var p []string
	add := func(format string, args ...any) { p = append(p, fmt.Sprintf(format, args...)) }
	raw, _ := lookup(EnvSSOProviders)
	var keys []string
	for _, k := range splitList(raw) {
		switch {
		case !ssoKeyRe.MatchString(k):
			add("%s: invalid key %q (lowercase letter first, then a-z, 0-9 or _, at most 32 characters)", EnvSSOProviders, k)
		case slices.Contains(keys, k):
			add("%s: key %q is listed twice", EnvSSOProviders, k)
		default:
			keys = append(keys, k)
		}
	}
	c.Auth.SSO = nil
	for _, k := range keys {
		sp, problems := readSSOProvider(k, lookup)
		p = append(p, problems...)
		if len(problems) == 0 {
			c.Auth.SSO = append(c.Auth.SSO, sp)
		}
	}
	return p
}

// readSSOProvider reads BEDOCU_SSO_<K>_* for key k.
func readSSOProvider(k string, lookup LookupFunc) (SSOProvider, []string) {
	var p []string
	pre := SSOEnvPrefix(k)
	add := func(format string, args ...any) { p = append(p, fmt.Sprintf(format, args...)) }
	get := func(suffix string) string {
		v, _ := lookup(pre + suffix)
		return strings.TrimSpace(v)
	}
	sp := SSOProvider{Key: k}

	tid := strings.ToLower(get("TEMPLATE"))
	tpl, ok := ssotemplates.Get(tid)
	switch {
	case tid == "":
		add("%sTEMPLATE is required (one of %s)", pre, strings.Join(ssotemplates.IDs(), ", "))
		return sp, p
	case !ok:
		add("%sTEMPLATE: unknown template %q (use %s)", pre, tid, strings.Join(ssotemplates.IDs(), ", "))
		return sp, p
	}
	sp.Template = tid
	v := tpl.Values
	sp.AuthURL, sp.TokenURL, sp.UserinfoURL, sp.Scopes = v.AuthURL, v.TokenURL, v.UserinfoURL, v.Scopes
	sp.FieldSubject, sp.FieldUsername, sp.FieldEmail = v.FieldSubject, v.FieldUsername, v.FieldEmail
	sp.FieldDisplayName, sp.FieldEmailVerified, sp.TrustEmail = v.FieldDisplayName, v.FieldEmailVerified, v.TrustEmail

	sp.Name = get("NAME")
	if sp.Name == "" {
		sp.Name = tpl.Label
		if tid == ssotemplates.OIDC || tid == ssotemplates.Custom {
			sp.Name = k
		}
	}
	if n := utf8.RuneCountInString(sp.Name); n > MaxSSONameLen || strings.IndexFunc(sp.Name, unicode.IsControl) >= 0 {
		add("%sNAME must be at most %d characters", pre, MaxSSONameLen)
	}

	if sp.ClientID = get("CLIENT_ID"); sp.ClientID == "" {
		add("%sCLIENT_ID is required", pre)
	}
	// The secret is used as is (like the other secrets); _FILE wins.
	sp.ClientSecret, _ = lookup(pre + "CLIENT_SECRET")
	if f := get("CLIENT_SECRET_FILE"); f != "" {
		b, err := os.ReadFile(f) //nolint:gosec // path comes from the operator
		if err != nil {
			add("%sCLIENT_SECRET_FILE: read secret file: %v", pre, err)
		} else {
			sp.ClientSecret = strings.TrimRight(string(b), "\r\n")
		}
	} else if sp.ClientSecret == "" {
		add("%sCLIENT_SECRET (or %sCLIENT_SECRET_FILE) is required", pre, pre)
	}

	set := map[string]bool{}
	for _, u := range []struct {
		suffix string
		dst    *string
	}{{"AUTH_URL", &sp.AuthURL}, {"TOKEN_URL", &sp.TokenURL}, {"USERINFO_URL", &sp.UserinfoURL}} {
		val := get(u.suffix)
		if val == "" {
			continue
		}
		set[u.suffix] = true
		if err := checkSSOURL(val); err != nil {
			add("%s%s %v (got %q)", pre, u.suffix, err, val)
		}
		*u.dst = val
	}
	sp.Issuer = get("ISSUER")
	switch tid {
	case ssotemplates.OIDC:
		if sp.Issuer != "" {
			if err := checkSSOURL(sp.Issuer); err != nil {
				add("%sISSUER %v (got %q)", pre, err, sp.Issuer)
			}
		} else if len(set) < 3 {
			add("%sISSUER is required for template oidc unless %sAUTH_URL, %sTOKEN_URL and %sUSERINFO_URL are all set", pre, pre, pre, pre)
		}
	default:
		if sp.Issuer != "" {
			add("%sISSUER is only used by template oidc", pre)
		}
		for _, s := range []struct{ suffix, v string }{{"AUTH_URL", sp.AuthURL}, {"TOKEN_URL", sp.TokenURL}, {"USERINFO_URL", sp.UserinfoURL}} {
			if s.v == "" {
				add("%s%s is required for template %s", pre, s.suffix, tid)
			}
		}
	}

	if s := get("SCOPES"); s != "" {
		sp.Scopes = strings.Join(strings.Fields(strings.ReplaceAll(s, ",", " ")), " ")
	}
	for _, f := range []struct {
		suffix string
		dst    *string
	}{
		{"FIELD_SUBJECT", &sp.FieldSubject}, {"FIELD_USERNAME", &sp.FieldUsername}, {"FIELD_EMAIL", &sp.FieldEmail},
		{"FIELD_DISPLAY_NAME", &sp.FieldDisplayName}, {"FIELD_EMAIL_VERIFIED", &sp.FieldEmailVerified},
		{"FIELD_GROUPS", &sp.FieldGroups},
	} {
		val := get(f.suffix)
		if val == "" {
			continue
		}
		if strings.IndexFunc(val, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
			add("%s%s must be a userinfo key without spaces (got %q)", pre, f.suffix, val)
		}
		*f.dst = val
	}
	sp.AdminGroup = get("ADMIN_GROUP")
	switch {
	case len(sp.AdminGroup) > maxSSOAdminGroupLen || strings.IndexFunc(sp.AdminGroup, unicode.IsControl) >= 0:
		add("%sADMIN_GROUP must be a group name of at most %d bytes", pre, maxSSOAdminGroupLen)
	case sp.AdminGroup != "" && sp.FieldGroups == "":
		add("%sADMIN_GROUP needs %sFIELD_GROUPS", pre, pre)
	}
	if s := get("TRUST_EMAIL"); s != "" {
		b, err := strconv.ParseBool(s)
		if err != nil {
			add("%sTRUST_EMAIL: invalid boolean %q (use true or false)", pre, s)
		}
		sp.TrustEmail = b
	}
	return sp, p
}

// checkSSOURL accepts https URLs, and http for localhost / 127.0.0.1 (the
// same rule as the GUI providers).
func checkSSOURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.Fragment != "" {
		return fmt.Errorf("must be an absolute https:// URL")
	}
	if u.Scheme == "https" || (u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1")) {
		return nil
	}
	return fmt.Errorf("must use https:// (http:// only for localhost or 127.0.0.1)")
}
