package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadSSOProviders(t *testing.T) {
	secretFile := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(secretFile, []byte("from-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(env(map[string]string{
		"BEDOCU_SSO_PROVIDERS":                     "gh, corp ,custom_1",
		"BEDOCU_SSO_GH_TEMPLATE":                   "GitHub",
		"BEDOCU_SSO_GH_CLIENT_ID":                  "gh-id",
		"BEDOCU_SSO_GH_CLIENT_SECRET":              " raw ",
		"BEDOCU_SSO_CORP_TEMPLATE":                 "oidc",
		"BEDOCU_SSO_CORP_CLIENT_ID":                "corp-id",
		"BEDOCU_SSO_CORP_CLIENT_SECRET_FILE":       secretFile,
		"BEDOCU_SSO_CORP_ISSUER":                   "https://id.example.com/realms/x",
		"BEDOCU_SSO_CORP_SCOPES":                   "openid,email  groups",
		"BEDOCU_SSO_CORP_TRUST_EMAIL":              "true",
		"BEDOCU_SSO_CORP_FIELD_GROUPS":             "groups",
		"BEDOCU_SSO_CORP_ADMIN_GROUP":              " Bedocu Admins ",
		"BEDOCU_SSO_CUSTOM_1_TEMPLATE":             "custom",
		"BEDOCU_SSO_CUSTOM_1_NAME":                 "Authentik",
		"BEDOCU_SSO_CUSTOM_1_CLIENT_ID":            "c",
		"BEDOCU_SSO_CUSTOM_1_CLIENT_SECRET":        "s",
		"BEDOCU_SSO_CUSTOM_1_AUTH_URL":             "https://auth.example.com/authorize",
		"BEDOCU_SSO_CUSTOM_1_TOKEN_URL":            "http://localhost:9000/token",
		"BEDOCU_SSO_CUSTOM_1_USERINFO_URL":         "https://auth.example.com/userinfo",
		"BEDOCU_SSO_CUSTOM_1_FIELD_SUBJECT":        "uid",
		"BEDOCU_SSO_CUSTOM_1_FIELD_EMAIL_VERIFIED": "",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Auth.SSO) != 3 {
		t.Fatalf("providers = %+v", c.Auth.SSO)
	}
	gh, corp, cu := c.Auth.SSO[0], c.Auth.SSO[1], c.Auth.SSO[2]
	if gh.Key != "gh" || gh.Template != "github" || gh.Name != "GitHub" || gh.ClientSecret != " raw " ||
		gh.AuthURL != "https://github.com/login/oauth/authorize" || gh.FieldSubject != "id" || gh.Scopes != "read:user user:email" {
		t.Errorf("gh = %+v", gh)
	}
	if corp.Name != "corp" || corp.ClientSecret != "from-file" || corp.Issuer != "https://id.example.com/realms/x" ||
		corp.AuthURL != "" || corp.Scopes != "openid email groups" || !corp.TrustEmail || corp.FieldUsername != "preferred_username" ||
		corp.FieldGroups != "groups" || corp.AdminGroup != "Bedocu Admins" {
		t.Errorf("corp = %+v", corp)
	}
	if gh.FieldGroups != "" || gh.AdminGroup != "" {
		t.Errorf("gh groups = %q, %q", gh.FieldGroups, gh.AdminGroup)
	}
	if cu.Name != "Authentik" || cu.TokenURL != "http://localhost:9000/token" || cu.FieldSubject != "uid" || cu.FieldEmailVerified != "email_verified" {
		t.Errorf("custom = %+v", cu)
	}

	// oidc with all three URLs needs no issuer.
	c, err = Load(env(map[string]string{
		"BEDOCU_SSO_PROVIDERS":        "kc",
		"BEDOCU_SSO_KC_TEMPLATE":      "oidc",
		"BEDOCU_SSO_KC_CLIENT_ID":     "x",
		"BEDOCU_SSO_KC_CLIENT_SECRET": "y",
		"BEDOCU_SSO_KC_AUTH_URL":      "https://kc.example.com/auth",
		"BEDOCU_SSO_KC_TOKEN_URL":     "https://kc.example.com/token",
		"BEDOCU_SSO_KC_USERINFO_URL":  "https://kc.example.com/userinfo",
	}))
	if err != nil || len(c.Auth.SSO) != 1 || c.Auth.SSO[0].Issuer != "" {
		t.Fatalf("oidc with URLs: %v %+v", err, c)
	}

	// Unset = none.
	if c, err = Load(env(nil)); err != nil || len(c.Auth.SSO) != 0 {
		t.Fatalf("default: %v %+v", err, c.Auth.SSO)
	}
}

func TestLoadSSOProviderErrors(t *testing.T) {
	gh := func(extra map[string]string) map[string]string {
		m := map[string]string{
			"BEDOCU_SSO_PROVIDERS":        "gh",
			"BEDOCU_SSO_GH_TEMPLATE":      "github",
			"BEDOCU_SSO_GH_CLIENT_ID":     "id",
			"BEDOCU_SSO_GH_CLIENT_SECRET": "secret",
		}
		for k, v := range extra {
			if v == "-" {
				delete(m, k)
			} else {
				m[k] = v
			}
		}
		return m
	}
	for _, tc := range []struct {
		name string
		env  map[string]string
		want string
	}{
		{"missing template", gh(map[string]string{"BEDOCU_SSO_GH_TEMPLATE": "-"}), "BEDOCU_SSO_GH_TEMPLATE is required"},
		{"unknown template", gh(map[string]string{"BEDOCU_SSO_GH_TEMPLATE": "okta"}), "BEDOCU_SSO_GH_TEMPLATE: unknown template"},
		{"missing client id", gh(map[string]string{"BEDOCU_SSO_GH_CLIENT_ID": "-"}), "BEDOCU_SSO_GH_CLIENT_ID is required"},
		{"missing secret", gh(map[string]string{"BEDOCU_SSO_GH_CLIENT_SECRET": "-"}), "BEDOCU_SSO_GH_CLIENT_SECRET (or BEDOCU_SSO_GH_CLIENT_SECRET_FILE) is required"},
		{"missing secret file", gh(map[string]string{"BEDOCU_SSO_GH_CLIENT_SECRET_FILE": "/nonexistent/secret"}), "BEDOCU_SSO_GH_CLIENT_SECRET_FILE: read secret file"},
		{"bad key", gh(map[string]string{"BEDOCU_SSO_PROVIDERS": "gh,9lives"}), `BEDOCU_SSO_PROVIDERS: invalid key "9lives"`},
		{"uppercase key", gh(map[string]string{"BEDOCU_SSO_PROVIDERS": "GH"}), `BEDOCU_SSO_PROVIDERS: invalid key "GH"`},
		{"long key", gh(map[string]string{"BEDOCU_SSO_PROVIDERS": "a" + strings.Repeat("b", 32)}), "BEDOCU_SSO_PROVIDERS: invalid key"},
		{"duplicate key", gh(map[string]string{"BEDOCU_SSO_PROVIDERS": "gh,gh"}), `key "gh" is listed twice`},
		{"bad url", gh(map[string]string{"BEDOCU_SSO_GH_TOKEN_URL": "http://id.example.com/token"}), "BEDOCU_SSO_GH_TOKEN_URL must use https://"},
		{"issuer on github", gh(map[string]string{"BEDOCU_SSO_GH_ISSUER": "https://id.example.com"}), "BEDOCU_SSO_GH_ISSUER is only used by template oidc"},
		{"bad trust email", gh(map[string]string{"BEDOCU_SSO_GH_TRUST_EMAIL": "maybe"}), "BEDOCU_SSO_GH_TRUST_EMAIL: invalid boolean"},
		{"field with space", gh(map[string]string{"BEDOCU_SSO_GH_FIELD_EMAIL": "e mail"}), "BEDOCU_SSO_GH_FIELD_EMAIL must be a userinfo key"},
		{"groups field with space", gh(map[string]string{"BEDOCU_SSO_GH_FIELD_GROUPS": "my groups"}), "BEDOCU_SSO_GH_FIELD_GROUPS must be a userinfo key"},
		{"admin group without field", gh(map[string]string{"BEDOCU_SSO_GH_ADMIN_GROUP": "admins"}), "BEDOCU_SSO_GH_ADMIN_GROUP needs BEDOCU_SSO_GH_FIELD_GROUPS"},
		{"long admin group", gh(map[string]string{"BEDOCU_SSO_GH_FIELD_GROUPS": "groups", "BEDOCU_SSO_GH_ADMIN_GROUP": strings.Repeat("a", 256)}), "BEDOCU_SSO_GH_ADMIN_GROUP must be a group name"},
		{"long name", gh(map[string]string{"BEDOCU_SSO_GH_NAME": strings.Repeat("n", 65)}), "BEDOCU_SSO_GH_NAME must be at most 64"},
		{"custom without urls", gh(map[string]string{"BEDOCU_SSO_GH_TEMPLATE": "custom", "BEDOCU_SSO_GH_AUTH_URL": "https://a.example.com/auth"}),
			"BEDOCU_SSO_GH_TOKEN_URL is required for template custom"},
		{"oidc without issuer", gh(map[string]string{"BEDOCU_SSO_GH_TEMPLATE": "oidc", "BEDOCU_SSO_GH_AUTH_URL": "https://a.example.com/auth"}),
			"BEDOCU_SSO_GH_ISSUER is required for template oidc"},
		{"oidc bad issuer", gh(map[string]string{"BEDOCU_SSO_GH_TEMPLATE": "oidc", "BEDOCU_SSO_GH_ISSUER": "id.example.com"}),
			"BEDOCU_SSO_GH_ISSUER must be an absolute https:// URL"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Load(env(tc.env))
			var ve *ValidationError
			if !errors.As(err, &ve) || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestEnvLookupSSO(t *testing.T) {
	look := EnvLookup([]string{
		"bedocuSsoProviders=gh",
		"BEDOCU_SSO_GH_CLIENT_ID=id",
		"bedocu_sso_gh_client_secret=ignored", // dynamic names: exact spelling only
	})
	if v, ok := look(EnvSSOProviders); !ok || v != "gh" {
		t.Errorf("providers = %q %v", v, ok)
	}
	if v, ok := look("BEDOCU_SSO_GH_CLIENT_ID"); !ok || v != "id" {
		t.Errorf("client id = %q %v", v, ok)
	}
	if _, ok := look("BEDOCU_SSO_GH_CLIENT_SECRET"); ok {
		t.Error("another spelling of a per-provider name was accepted")
	}
}
