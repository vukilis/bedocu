package config

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestFoldName(t *testing.T) {
	for _, in := range []string{"max_upload_mb", "maxUploadMb", "MaxUploadMB", "max-upload-mb", "MAX_UPLOAD_MB"} {
		if got := foldName(in); got != "maxuploadmb" {
			t.Errorf("foldName(%q) = %q", in, got)
		}
	}
}

// Folding must not merge two different names, or one spelling would be
// ambiguous.
func TestFoldedNamesAreUnique(t *testing.T) {
	seen := map[string]string{foldName(envConfigPath): envConfigPath}
	for _, ev := range envVars {
		f := foldName(ev.name)
		if other, dup := seen[f]; dup {
			t.Errorf("%s and %s fold to the same name %q", ev.name, other, f)
		}
		seen[f] = ev.name
	}
	// yamlFields would silently keep one of two colliding tags.
	checkYAMLFolds(t, "Config", yamlFieldsOf(t, Config{}))
	for _, sec := range []any{Server{}, Paths{}, Notes{}, Sharing{}, Search{}, Uploads{}, Logs{}, Defaults{}, Database{}} {
		checkYAMLFolds(t, "section", yamlFieldsOf(t, sec))
	}
}

func yamlFieldsOf(t *testing.T, v any) (tags []string) {
	t.Helper()
	for _, f := range yamlFields(reflect.TypeOf(v)) {
		tags = append(tags, f.name)
	}
	return tags
}

func checkYAMLFolds(t *testing.T, where string, tags []string) {
	t.Helper()
	seen := map[string]bool{}
	for _, tag := range tags {
		seen[foldName(tag)] = true
	}
	if len(seen) != len(tags) {
		t.Errorf("%s: yaml tags collide after folding: %v", where, tags)
	}
}

func TestEnvLookup(t *testing.T) {
	tests := []struct {
		name    string
		environ []string
		key     string
		want    string
		wantOK  bool
	}{
		{"exact", []string{"BEDOCU_MAX_UPLOAD_MB=5"}, "BEDOCU_MAX_UPLOAD_MB", "5", true},
		{"camelCase", []string{"bedocuMaxUploadMb=6"}, "BEDOCU_MAX_UPLOAD_MB", "6", true},
		{"PascalCase acronym", []string{"BedocuMaxUploadMB=7"}, "BEDOCU_MAX_UPLOAD_MB", "7", true},
		{"kebab-case", []string{"bedocu-max-upload-mb=8"}, "BEDOCU_MAX_UPLOAD_MB", "8", true},
		{"lower snake", []string{"bedocu_max_upload_mb=9"}, "BEDOCU_MAX_UPLOAD_MB", "9", true},
		{"acronym split differently", []string{"bedocuGeoIPDb=/x.mmdb"}, "BEDOCU_GEOIP_DB", "/x.mmdb", true},
		{"config path", []string{"bedocuConfig=/etc/b.yaml"}, envConfigPath, "/etc/b.yaml", true},
		{"exact wins over earlier alias", []string{"bedocuPort=1", "BEDOCU_PORT=2"}, "BEDOCU_PORT", "2", true},
		{"exact wins over later alias", []string{"BEDOCU_PORT=2", "bedocuPort=1"}, "BEDOCU_PORT", "2", true},
		{"first alias wins", []string{"bedocuPort=1", "bedocu-port=3"}, "BEDOCU_PORT", "1", true},
		{"value with =", []string{"bedocuBaseUrl=https://x/?a=b"}, "BEDOCU_BASE_URL", "https://x/?a=b", true},
		{"empty value is set", []string{"bedocuPort="}, "BEDOCU_PORT", "", true},
		{"unset", []string{"HOME=/root"}, "BEDOCU_PORT", "", false},
		{"unknown name not exposed", []string{"bedocuNope=1"}, "BEDOCU_NOPE", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := EnvLookup(tt.environ)(tt.key)
			if got != tt.want || ok != tt.wantOK {
				t.Errorf("lookup(%s) = %q, %v; want %q, %v", tt.key, got, ok, tt.want, tt.wantOK)
			}
		})
	}
}

func TestNormalizeYAMLKeys(t *testing.T) {
	tests := []struct {
		name, in, want string
	}{
		{"snake unchanged", "server:\n  base_url: x\n", "server:\n  base_url: x\n"},
		{"camelCase", "notes:\n  maxVersionsPerDoc: 3\n", "notes:\n  max_versions_per_doc: 3\n"},
		{"PascalCase section and key", "Uploads:\n  MaxUploadMB: 3\n", "uploads:\n  max_upload_mb: 3\n"},
		{"kebab-case", "defaults:\n  first-day-of-week: sunday\n", "defaults:\n  first_day_of_week: sunday\n"},
		{"upper snake", "LOGS:\n  RETENTION_DAYS: 7\n", "logs:\n  retention_days: 7\n"},
		{"quoted keys", "\"Search\":\n  'maxResults': 5\n", "search:\n  max_results: 5\n"},
		{"flow mapping", "sharing: {publicLinks: true, publicRateLimitPerMin: 9}\n", "sharing: {public_links: true, public_rate_limit_per_min: 9}\n"},
		{"values untouched", "defaults:\n  syntaxTheme: githubDark\n", "defaults:\n  syntax_theme: githubDark\n"},
		{"list values untouched", "uploads:\n  allowedTypes:\n    - imagePng\n", "uploads:\n  allowed_types:\n    - imagePng\n"},
		{"comments kept", "# Top\nserver: # srv\n  baseUrl: x # url\n", "# Top\nserver: # srv\n  base_url: x # url\n"},
		{"non-ASCII before key", "notes: {ž: 1, maxDocumentMb: 2}\n", "notes: {ž: 1, max_document_mb: 2}\n"},
		{"unknown key left alone", "server:\n  prot: 1\n", "server:\n  prot: 1\n"},
		{"env-only section left alone", "auth:\n  cookieSecure: true\n", "auth:\n  cookieSecure: true\n"},
		{"invalid yaml passed through", "server: [\n", "server: [\n"},
		{"empty", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var c Config
			if got := string(normalizeYAMLKeys([]byte(tt.in), &c)); got != tt.want {
				t.Errorf("got\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}

func TestLoadAcceptsOtherKeyCases(t *testing.T) {
	path := writeYAML(t, `
Server:
  baseUrl: https://docs.example.com
notes:
  versionInterval: 5m
  max-versions-per-doc: 20
uploads:
  AllowedTypes: [image/png]
`)
	c, err := Load(EnvLookup([]string{"bedocuConfig=" + path, "bedocuMaxUploadMb=7", "BedocuDefaultTheme=dark"}))
	if err != nil {
		t.Fatal(err)
	}
	if c.Server.BaseURL != "https://docs.example.com" || c.Notes.VersionInterval != 5*time.Minute ||
		c.Notes.MaxVersionsPerDoc != 20 || len(c.Uploads.AllowedTypes) != 1 ||
		c.Uploads.MaxUploadMB != 7 || c.Defaults.Theme != "dark" || c.ConfigFile != path {
		t.Errorf("got %+v", c)
	}
}

func TestLoadKeyCaseErrors(t *testing.T) {
	tests := []struct {
		name, yaml string
		want       []string
	}{
		// Line numbers refer to the file as written.
		{"bad value keeps its line", "\n\nnotes:\n  versionInterval: 600\n", []string{"line 4", "time.Duration"}},
		{"two spellings of one key", "notes:\n  maxVersionsPerDoc: 1\n  max_versions_per_doc: 2\n", []string{"already defined"}},
		{"unknown camelCase key", "server:\n  listenPort: 1\n", []string{"listenPort"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Load(env(map[string]string{envConfigPath: writeYAML(t, tt.yaml)}))
			if err == nil {
				t.Fatal("want error")
			}
			for _, w := range tt.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error %q does not contain %q", err, w)
				}
			}
		})
	}
}
