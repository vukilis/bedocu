package httpapi

import (
	"flag"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/vukilis/bedocu/internal/apikeys"
	"github.com/vukilis/bedocu/internal/attachments"
	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/blacklist"
	"github.com/vukilis/bedocu/internal/branding"
	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/diskusage"
	"github.com/vukilis/bedocu/internal/embedproviders"
	"github.com/vukilis/bedocu/internal/emojis"
	"github.com/vukilis/bedocu/internal/insights"
	"github.com/vukilis/bedocu/internal/live"
	"github.com/vukilis/bedocu/internal/locks"
	"github.com/vukilis/bedocu/internal/mail"
	"github.com/vukilis/bedocu/internal/notes"
	"github.com/vukilis/bedocu/internal/notify"
	"github.com/vukilis/bedocu/internal/oauthapps"
	"github.com/vukilis/bedocu/internal/passkeys"
	"github.com/vukilis/bedocu/internal/prefs"
	"github.com/vukilis/bedocu/internal/present"
	"github.com/vukilis/bedocu/internal/qrlogin"
	"github.com/vukilis/bedocu/internal/rbac"
	"github.com/vukilis/bedocu/internal/shares"
	"github.com/vukilis/bedocu/internal/ssoproviders"
	"github.com/vukilis/bedocu/internal/totp"
	"github.com/vukilis/bedocu/internal/users"
	"github.com/vukilis/bedocu/internal/webhooks"
)

var updateGolden = flag.Bool("update", false, "rewrite testdata/routes.golden")

const routesGolden = "testdata/routes.golden"

// allRoutes builds the router with every optional feature on and returns
// its registry. The services are zero values: registration only stores
// them, no request is served.
func allRoutes(t *testing.T) []routeInfo {
	t.Helper()
	return everyRoute()
}

func everyRoute() []routeInfo {
	cfg := config.Default()
	cfg.Server.Pprof = true
	cfg.Sharing.PublicLinks = true
	d := Deps{
		Config: &cfg, Auth: &auth.Service{}, Prefs: &prefs.Service{}, Notes: &notes.Service{},
		RBAC: &rbac.Checker{}, Attachments: &attachments.Service{}, Users: &users.Service{},
		Roles: &rbac.Manager{}, Audit: &audit.Service{}, Shares: &shares.Service{},
		Locks: &locks.Manager{}, Insights: &insights.Service{}, Notify: &notify.Service{},
		Emojis: &emojis.Service{}, Branding: &branding.Service{}, Mail: &mail.Sender{},
		SSO: &ssoproviders.Service{}, Passkeys: &passkeys.Service{}, QRLogin: &qrlogin.Store{},
		TOTP: &totp.Service{}, Blacklist: &blacklist.Service{}, DiskUsage: &diskusage.Service{},
		APIKeys: &apikeys.Service{}, Live: &live.Hub{}, Present: &present.Manager{},
		OAuthApps: &oauthapps.Service{}, Embeds: &embedproviders.Service{},
		Webhooks: &webhooks.Service{},
	}
	_, rt := buildRouter(d)
	return rt.routes()
}

func (ri routeInfo) line() string {
	s := ri.Method + " " + ri.Path + " " + string(ri.Resource) + " " + ri.Access.String()
	if ri.SessionOnly {
		s += " session"
	}
	for _, scope := range ri.AlsoScopes {
		s += " +" + scope
	}
	return s
}

// TestRoutes compares the registry with testdata/routes.golden.
// Regenerate: go test ./internal/httpapi -run TestRoutes -update
func TestRoutes(t *testing.T) {
	routes := allRoutes(t)
	var b strings.Builder
	for _, ri := range routes {
		b.WriteString(ri.line())
		b.WriteByte('\n')
	}
	got := b.String()
	if *updateGolden {
		if err := os.MkdirAll(filepath.Dir(routesGolden), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(routesGolden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(routesGolden)
	if err != nil {
		t.Fatalf("read golden (run with -update): %v", err)
	}
	if got != string(want) {
		t.Errorf("routes differ from %s; check the change and run go test ./internal/httpapi -run TestRoutes -update\n%s",
			routesGolden, lineDiff(string(want), got))
	}
	if n := len(routes); n < 150 || n > 400 {
		t.Errorf("%d routes registered, expected around 200: is a feature missing from allRoutes?", n)
	}
}

// lineDiff lists lines only in want (-) or only in got (+).
func lineDiff(want, got string) string {
	w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
	var out []string
	for _, l := range w {
		if !slices.Contains(g, l) {
			out = append(out, "- "+l)
		}
	}
	for _, l := range g {
		if !slices.Contains(w, l) {
			out = append(out, "+ "+l)
		}
	}
	return strings.Join(out, "\n")
}

// TestRoutesClassified checks every route's resource and access.
func TestRoutesClassified(t *testing.T) {
	seen := map[string]bool{}
	for _, ri := range allRoutes(t) {
		if !strings.HasPrefix(ri.Path, "/api/v1/") {
			t.Errorf("%s: not under /api/v1/", ri.line())
		}
		if !slices.Contains(Resources, ri.Resource) {
			t.Errorf("%s: unknown resource %q", ri.line(), ri.Resource)
		}
		if ri.Access.String() == "unknown" {
			t.Errorf("%s: unknown access %d", ri.line(), ri.Access)
		}
		if ri.Access == Public && !slices.Contains([]Resource{ResAuth, ResPublic, ResMeta}, ri.Resource) {
			t.Errorf("%s: only auth, public and meta routes may be public", ri.line())
		}
		if ri.Resource == ResAdmin && ri.Access != Admin {
			t.Errorf("%s: admin routes need Admin access", ri.line())
		}
		k := ri.Method + " " + ri.Path
		if seen[k] {
			t.Errorf("%s: registered twice", k)
		}
		seen[k] = true
	}
}

// verbs may be the last path segment, and only on POST (AGENTS.md v7.1.0).
var verbs = []string{
	"move", "duplicate", "rename", "restore", "remove", "revoke", "read", "seen", "import", "test",
	"resolve", "discover", "verify", "start", "finish", "approve", "deny", "poll", "setup",
	"enable", "disable", "invite", "password", "bulk", "register",
	"rotate-secret", // OAuth applications (v9.0.0)
}

// namespaces are first segments that are not a resource collection.
var namespaces = map[string][]Resource{
	"me":     {ResMe, ResNotifications},
	"admin":  {ResAdmin},
	"auth":   {ResAuth},
	"public": {ResPublic},
	"oauth":  {ResAuth}, // OAuth provider (v9.0.0)
}

// resourceSegments maps a first path segment to the resources that may use it.
var resourceSegments = map[string][]Resource{
	"documents":   {ResDocuments, ResShares, ResNotifications},
	"projects":    {ResProjects, ResCollections, ResAttachments, ResDocuments},
	"collections": {ResCollections},
	"templates":   {ResTemplates},
	"tags":        {ResTags},
	"attachments": {ResAttachments},
	"emojis":      {ResEmojis},
	"users":       {ResUsers},
	"archive":     {ResArchive},
	"search":      {ResSearch},
	"about":       {ResMeta},
	"config":      {ResMeta},
	"branding":    {ResMeta},
	"directory":   {ResMeta},
	"events":      {ResEvents},
	// v9.0.0: the API description.
	"openapi.json": {ResMeta},
}

// namingExceptions are today's routes that break the naming rules. They
// stay (renaming is breaking, v7.1.0); new routes must follow the rules.
// The test fails when an entry no longer breaks a rule, so keep it current.
var namingExceptions = map[string]string{
	// Singular top-level resources.
	"GET /api/v1/about":                               "singular /about",
	"GET /api/v1/config":                              "singular /config",
	"GET /api/v1/branding":                            "singular /branding",
	"GET /api/v1/directory":                           "singular /directory",
	"GET /api/v1/search":                              "singular /search",
	"GET /api/v1/archive":                             "singular /archive",
	"POST /api/v1/archive/{id}/restore":               "singular /archive",
	"DELETE /api/v1/archive/{id}":                     "singular /archive",
	"* /api/v1/admin/debug/pprof/":                    "pprof prefix (net/http/pprof paths)",
	"GET /api/v1/admin/auth":                          "admin singleton (auth overview)",
	"POST /api/v1/admin/auth/mail/test":               "admin singleton (mail)",
	"GET /api/v1/admin/blacklist/rules":               "admin singleton (blacklist)",
	"POST /api/v1/admin/blacklist/rules":              "admin singleton (blacklist)",
	"PATCH /api/v1/admin/blacklist/rules/{id}":        "admin singleton (blacklist)",
	"DELETE /api/v1/admin/blacklist/rules/{id}":       "admin singleton (blacklist)",
	"GET /api/v1/admin/blacklist/flags":               "admin singleton (blacklist)",
	"POST /api/v1/admin/blacklist/flags/{id}/resolve": "admin singleton (blacklist)",
	"POST /api/v1/admin/blacklist/test":               "admin singleton (blacklist)",
	"GET /api/v1/admin/blacklist/export":              "admin singleton (blacklist), export view",
	"POST /api/v1/admin/blacklist/import":             "admin singleton (blacklist)",
	"GET /api/v1/admin/logs/export":                   "export view",
	"GET /api/v1/admin/auth/providers":                "admin singleton (auth)",
	"POST /api/v1/admin/auth/providers":               "admin singleton (auth)",
	"PATCH /api/v1/admin/auth/providers/{id}":         "admin singleton (auth)",
	"DELETE /api/v1/admin/auth/providers/{id}":        "admin singleton (auth)",
	"POST /api/v1/admin/auth/providers/discover":      "admin singleton (auth)",
	"POST /api/v1/admin/auth/providers/{id}/test":     "admin singleton (auth)",
	"PUT /api/v1/admin/projects/{id}/owner":           "singleton owner",
	"GET /api/v1/admin/users/{id}/detail":             "view",
	"GET /api/v1/admin/users/{id}/delete-preview":     "view",
	"DELETE /api/v1/admin/users/{id}/totp":            "singleton totp",
	"DELETE /api/v1/admin/users/{id}/sessions/{sid}":  "short param {sid}",
	"PUT /api/v1/admin/roles/{id}/projects/{pid}":     "short param {pid}",
	"DELETE /api/v1/admin/roles/{id}/projects/{pid}":  "short param {pid}",
	"DELETE /api/v1/admin/shares/{sid}":               "short param {sid}",
	"PATCH /api/v1/admin/shares/{sid}":                "short param {sid}",
	// v9.0.0: the API description is a file.
	"GET /api/v1/openapi.json": "file name (/openapi.json)",
	// Webhooks (v9.0.0).
	"POST /api/v1/me/webhooks/{id}/deliveries/{delivery_id}/redeliver":    "redeliver only exists for deliveries (not in the verb list)",
	"POST /api/v1/admin/webhooks/{id}/deliveries/{delivery_id}/redeliver": "redeliver only exists for deliveries (not in the verb list)",
	// Singletons and views under a document.
	"GET /api/v1/documents/{id}/lock":                    "singleton lock",
	"PUT /api/v1/documents/{id}/lock":                    "singleton lock",
	"DELETE /api/v1/documents/{id}/lock":                 "singleton lock",
	"PUT /api/v1/documents/{id}/presence":                "singleton presence",
	"DELETE /api/v1/documents/{id}/presence":             "singleton presence",
	"PUT /api/v1/public/shares/{token}/presence":         "singleton presence (guest)",
	"DELETE /api/v1/public/shares/{token}/presence":      "singleton presence (guest)",
	"GET /api/v1/documents/{id}/presentation":            "singleton presentation",
	"PUT /api/v1/documents/{id}/presentation":            "singleton presentation",
	"DELETE /api/v1/documents/{id}/presentation":         "singleton presentation",
	"PUT /api/v1/documents/{id}/presentation/viewers":    "singleton presentation (followers)",
	"DELETE /api/v1/documents/{id}/presentation/viewers": "singleton presentation (followers)",
	"GET /api/v1/documents/{id}/subscription":            "singleton subscription",
	"PUT /api/v1/documents/{id}/subscription":            "singleton subscription",
	"DELETE /api/v1/documents/{id}/subscription":         "singleton subscription",
	"GET /api/v1/documents/recent":                       "view",
	"GET /api/v1/documents/resolve":                      "view (GET verb)",
	"GET /api/v1/documents/calendar":                     "view",
	"GET /api/v1/documents/calendar/summary":             "view",
	"DELETE /api/v1/documents/{id}/shares/{sid}":         "short param {sid}",
	"GET /api/v1/documents/{id}/versions/{vid}":          "short param {vid}",
	"POST /api/v1/documents/{id}/versions/{vid}/restore": "short param {vid}",
	// Own account.
	"PUT /api/v1/me/password":                  "singleton password on PUT",
	"POST /api/v1/me/avatar":                   "singleton avatar",
	"DELETE /api/v1/me/avatar":                 "singleton avatar",
	"GET /api/v1/users/{id}/avatar":            "singleton avatar",
	"GET /api/v1/me/logo":                      "singleton logo",
	"POST /api/v1/me/logo":                     "singleton logo",
	"DELETE /api/v1/me/logo":                   "singleton logo",
	"GET /api/v1/me/backup":                    "singleton backup",
	"POST /api/v1/me/backup/import":            "singleton backup",
	"DELETE /api/v1/me/sessions/{sid}":         "short param {sid}",
	"GET /api/v1/me/notifications/unread":      "view",
	"GET /api/v1/me/notifications/calendar":    "view",
	"POST /api/v1/me/email/verify":             "singleton email",
	"POST /api/v1/me/email/verify/confirm":     "verify flow",
	"GET /api/v1/me/totp":                      "singleton totp",
	"POST /api/v1/me/totp/setup":               "singleton totp",
	"POST /api/v1/me/totp/enable":              "singleton totp",
	"POST /api/v1/me/totp/disable":             "singleton totp",
	"POST /api/v1/me/totp/recovery-codes":      "singleton totp",
	"POST /api/v1/me/passkeys/register/finish": "register flow",
	"POST /api/v1/me/passkeys/register/start":  "register flow",
	// Sign-in flows.
	"POST /api/v1/auth/login":             "sign-in flow",
	"POST /api/v1/auth/logout":            "sign-in flow",
	"GET /api/v1/auth/session":            "session probe",
	"POST /api/v1/auth/signup":            "sign-in flow",
	"POST /api/v1/auth/totp":              "sign-in flow",
	"POST /api/v1/auth/email-code":        "sign-in flow",
	"POST /api/v1/auth/email-code/verify": "sign-in flow",
	"POST /api/v1/auth/magic-link":        "sign-in flow",
	"POST /api/v1/auth/magic-link/verify": "sign-in flow",
	"POST /api/v1/auth/passkey/start":     "sign-in flow",
	"POST /api/v1/auth/passkey/finish":    "sign-in flow",
	"POST /api/v1/auth/qr/start":          "sign-in flow",
	"POST /api/v1/auth/qr/poll":           "sign-in flow",
	"GET /api/v1/auth/qr/{id}":            "sign-in flow",
	"POST /api/v1/auth/qr/{id}/approve":   "sign-in flow",
	"POST /api/v1/auth/qr/{id}/deny":      "sign-in flow",
	"GET /api/v1/auth/sso/{id}/start":     "OAuth redirect (GET)",
	"GET /api/v1/auth/sso/{id}/callback":  "OAuth redirect (GET)",
	// OAuth provider (v9.0.0).
	"GET /api/v1/oauth/authorize":               "OAuth protocol name",
	"POST /api/v1/oauth/authorize":              "OAuth protocol name",
	"POST /api/v1/oauth/token":                  "OAuth protocol name",
	"GET /api/v1/oauth/apps/{id}/logo":          "singleton logo",
	"POST /api/v1/admin/oauth-apps/{id}/logo":   "singleton logo",
	"DELETE /api/v1/admin/oauth-apps/{id}/logo": "singleton logo",
}

var (
	literalSeg = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	paramSeg   = regexp.MustCompile(`^\{([a-z][a-z0-9_]*)\}$`)
)

// namingProblems lists the naming rules a route breaks.
func namingProblems(ri routeInfo) []string {
	var p []string
	segs := strings.Split(strings.TrimPrefix(ri.Path, "/api/v1/"), "/")
	if len(segs) == 0 || segs[0] == "" {
		return []string{"no resource segment"}
	}
	if ri.Method == http.MethodGet && ri.Access == Write {
		p = append(p, "GET must be Read, Admin, Self or Public")
	}
	first := segs[0]
	allowed, ns := namespaces[first]
	if !ns {
		allowed = resourceSegments[first]
	}
	if !slices.Contains(allowed, ri.Resource) {
		p = append(p, "first segment "+first+" does not match resource "+string(ri.Resource))
	}
	for i, s := range segs {
		last := i == len(segs)-1
		switch {
		case paramSeg.MatchString(s):
			name := paramSeg.FindStringSubmatch(s)[1]
			if name != "id" && name != "name" && name != "token" && !strings.HasSuffix(name, "_id") {
				p = append(p, "param "+s+" is not {id}, {name}, {token} or {x_id}")
			}
		case !literalSeg.MatchString(s):
			p = append(p, "segment "+strconv.Quote(s)+" is not kebab-case")
		case slices.Contains(verbs, s):
			if !last || ri.Method != http.MethodPost {
				p = append(p, "verb "+s+" only as the last segment of a POST")
			}
		case i == 0 && ns:
		case !strings.HasSuffix(s, "s"):
			p = append(p, "segment "+s+" is not plural")
		}
	}
	return p
}

func TestRouteNaming(t *testing.T) {
	used := map[string]bool{}
	for _, ri := range allRoutes(t) {
		k := ri.Method + " " + ri.Path
		problems := namingProblems(ri)
		if _, ok := namingExceptions[k]; ok {
			used[k] = true
			if len(problems) == 0 {
				t.Errorf("%s follows the naming rules: drop it from namingExceptions", k)
			}
			continue
		}
		for _, p := range problems {
			t.Errorf("%s: %s", k, p)
		}
	}
	for k := range namingExceptions {
		if !used[k] {
			t.Errorf("namingExceptions has %s, which is not a route", k)
		}
	}
}

// TestSessionOnlyRoutes checks the source: a route whose handler reads
// .SessionID (directly or through a helper in this package) must be
// registered with sessionOnly(), and no /api/v1 route bypasses the registry.
func TestSessionOnlyRoutes(t *testing.T) {
	fset := token.NewFileSet()
	matches, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var files []*ast.File
	for _, name := range matches {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}

	funcs := map[string]*ast.FuncDecl{}
	for _, f := range files {
		for _, decl := range f.Decls {
			if fd, ok := decl.(*ast.FuncDecl); ok && fd.Recv == nil {
				funcs[fd.Name.Name] = fd
			}
		}
	}
	isRegistration := func(name string) bool {
		return strings.HasPrefix(name, "register") || name == "buildRouter" || name == "NewRouter"
	}

	// Mark functions that read .SessionID, then their callers (fixpoint).
	marked := map[string]bool{}
	refs := map[string][]string{}
	for name, fd := range funcs {
		if isRegistration(name) || fd.Body == nil {
			continue
		}
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.SelectorExpr:
				if x.Sel.Name == "SessionID" {
					marked[name] = true
				}
			case *ast.Ident:
				if _, ok := funcs[x.Name]; ok && x.Name != name {
					refs[name] = append(refs[name], x.Name)
				}
			}
			return true
		})
	}
	for changed := true; changed; {
		changed = false
		for name, rs := range refs {
			if marked[name] {
				continue
			}
			for _, r := range rs {
				if marked[r] {
					marked[name], changed = true, true
					break
				}
			}
		}
	}

	registered := map[string]bool{}
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			pattern := ""
			if lit, ok := call.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
				pattern, _ = strconv.Unquote(lit.Value)
			}
			switch sel.Sel.Name {
			case "Handle", "HandleFunc":
				if strings.Contains(pattern, "/api/v1/") && pattern != "/api/v1/public/" {
					t.Errorf("%s: %q registered on a raw ServeMux; use routeTable.handle", fset.Position(call.Pos()), pattern)
				}
			case "handle", "handleFunc":
				var handlers []string
				session := false
				for _, a := range call.Args[1:] {
					ast.Inspect(a, func(n ast.Node) bool {
						id, ok := n.(*ast.Ident)
						if !ok {
							return true
						}
						if id.Name == "sessionOnly" {
							session = true
						}
						if marked[id.Name] {
							handlers = append(handlers, id.Name)
						}
						registered[id.Name] = true
						return true
					})
				}
				if len(handlers) > 0 && !session {
					t.Errorf("%s: %q uses %v, which reads .SessionID: add sessionOnly()",
						fset.Position(call.Pos()), pattern, handlers)
				}
			}
			return true
		})
	}
	for name := range marked {
		if strings.HasPrefix(name, "handle") && !registered[name] {
			t.Errorf("%s reads .SessionID but is not registered through routeTable.handle", name)
		}
	}
}
