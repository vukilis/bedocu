// Package ssotemplates is the single source of the SSO provider templates
// (decided 2026-12-15, v5.0.0): the GUI form prefills from them (served in
// GET /api/v1/admin/auth/providers) and BEDOCU_SSO_<K>_TEMPLATE resolves
// against them. No dependencies.
package ssotemplates

// Template ids.
const (
	GitHub = "github"
	GitLab = "gitlab"
	Google = "google"
	OIDC   = "oidc"
	Custom = "custom"
)

// Values are what a template prefills: endpoints, scopes (space-separated)
// and the userinfo field mapping.
type Values struct {
	AuthURL            string
	TokenURL           string
	UserinfoURL        string
	Scopes             string
	FieldSubject       string
	FieldUsername      string
	FieldEmail         string
	FieldDisplayName   string
	FieldEmailVerified string
	TrustEmail         bool
}

// Template is one provider template.
type Template struct {
	ID    string
	Label string
	// Hint is a short line under the template picker.
	Hint   string
	Values Values
}

// The endpoint URLs are public, not credentials (gosec G101 misreads the
// "token" in TokenURL).
//
//nolint:gosec // G101: public OAuth endpoints, no secrets
var all = []Template{
	{
		ID: GitHub, Label: "GitHub",
		Hint: "GitHub OAuth app. The primary verified email is read from the GitHub API.",
		Values: Values{
			AuthURL:      "https://github.com/login/oauth/authorize",
			TokenURL:     "https://github.com/login/oauth/access_token",
			UserinfoURL:  "https://api.github.com/user",
			Scopes:       "read:user user:email",
			FieldSubject: "id", FieldUsername: "login", FieldEmail: "email",
			FieldDisplayName: "name", FieldEmailVerified: "",
		},
	},
	{
		ID: GitLab, Label: "GitLab",
		Hint: "GitLab.com application. For a self-managed GitLab, replace gitlab.com in the endpoints with your host.",
		Values: Values{
			AuthURL:      "https://gitlab.com/oauth/authorize",
			TokenURL:     "https://gitlab.com/oauth/token",
			UserinfoURL:  "https://gitlab.com/oauth/userinfo",
			Scopes:       "openid profile email",
			FieldSubject: "sub", FieldUsername: "nickname", FieldEmail: "email",
			FieldDisplayName: "name", FieldEmailVerified: "email_verified",
		},
	},
	{
		ID: Google, Label: "Google",
		Hint: "OAuth client of type Web application in the Google Cloud console.",
		Values: Values{
			AuthURL:      "https://accounts.google.com/o/oauth2/v2/auth",
			TokenURL:     "https://oauth2.googleapis.com/token",
			UserinfoURL:  "https://openidconnect.googleapis.com/v1/userinfo",
			Scopes:       "openid email profile",
			FieldSubject: "sub", FieldUsername: "email", FieldEmail: "email",
			FieldDisplayName: "name", FieldEmailVerified: "email_verified",
		},
	},
	{
		ID: OIDC, Label: "OpenID Connect",
		Hint: "Any OpenID Connect provider (Keycloak, Authentik, Authelia, Zitadel, …): enter its issuer URL and discover the endpoints.",
		Values: Values{
			Scopes:       "openid email profile",
			FieldSubject: "sub", FieldUsername: "preferred_username", FieldEmail: "email",
			FieldDisplayName: "name", FieldEmailVerified: "email_verified",
		},
	},
	{
		ID: Custom, Label: "Custom",
		Hint: "Any OAuth 2.0 provider with a user info endpoint (Authentik, Keycloak, Authelia, …).",
		Values: Values{
			Scopes:       "openid email profile",
			FieldSubject: "sub", FieldUsername: "preferred_username", FieldEmail: "email",
			FieldDisplayName: "name", FieldEmailVerified: "email_verified",
		},
	},
}

// All returns the templates in picker order (a copy).
func All() []Template { return append([]Template(nil), all...) }

// Get returns template id.
func Get(id string) (Template, bool) {
	for _, t := range all {
		if t.ID == id {
			return t, true
		}
	}
	return Template{}, false
}

// IDs returns the template ids in picker order.
func IDs() []string {
	out := make([]string, len(all))
	for i, t := range all {
		out[i] = t.ID
	}
	return out
}
