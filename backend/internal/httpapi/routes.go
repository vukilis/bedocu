package httpapi

import (
	"net/http"
	"sort"
	"strings"

	"github.com/vukilis/bedocu/internal/auth"
)

// Resource is the API area a route belongs to. The set is closed: a new
// route picks one of these, a new resource needs a decision in AGENTS.md
// (v7.1.0 route registry). API-key scopes (v9.0.0) are expressed per resource.
type Resource string

// The resources of the /api/v1 routes.
const (
	ResDocuments     Resource = "documents"
	ResProjects      Resource = "projects"
	ResCollections   Resource = "collections"
	ResTemplates     Resource = "templates"
	ResTags          Resource = "tags"
	ResAttachments   Resource = "attachments"
	ResShares        Resource = "shares"
	ResNotifications Resource = "notifications"
	ResSearch        Resource = "search"
	ResArchive       Resource = "archive"
	ResEmojis        Resource = "emojis"
	ResUsers         Resource = "users"
	ResMe            Resource = "me"
	ResAuth          Resource = "auth"
	ResAdmin         Resource = "admin"
	ResPublic        Resource = "public"
	// ResEvents: the live event stream (GET /api/v1/events).
	ResEvents Resource = "events"
	// ResMeta: about, config, branding, directory.
	ResMeta Resource = "meta"
)

// Resources lists every Resource (tests check routes against it).
var Resources = []Resource{
	ResDocuments, ResProjects, ResCollections, ResTemplates, ResTags, ResAttachments,
	ResShares, ResNotifications, ResSearch, ResArchive, ResEmojis, ResUsers, ResMe,
	ResAuth, ResAdmin, ResPublic, ResEvents, ResMeta,
}

// Access is the kind of access a route needs: what an API-key scope must
// grant. It is not the RBAC level the handler checks (a GET listing share
// links needs write access to the note, but is a Read route).
type Access int

// The access kinds.
const (
	// Public routes work without a session (login, public share API, ...).
	Public Access = iota
	// Read routes only read the resource.
	Read
	// Write routes change it.
	Write
	// Admin routes are admin only; handle wraps them in auth.RequireAdmin.
	Admin
	// Self routes act on the caller's own account.
	Self
)

func (a Access) String() string {
	switch a {
	case Public:
		return "public"
	case Read:
		return "read"
	case Write:
		return "write"
	case Admin:
		return "admin"
	case Self:
		return "self"
	}
	return "unknown"
}

// routeInfo describes one registered route.
type routeInfo struct {
	// Method is the pattern's method, "*" when the pattern has none.
	Method   string
	Path     string
	Resource Resource
	Access   Access
	// SessionOnly routes need a browser session: an API key may never use
	// them (password, sessions, passkeys, TOTP, sign-in, ...).
	SessionOnly bool
	// AlsoScopes are scopes an API key needs besides the route's own, for
	// a route that exposes another resource (the backup holds documents).
	AlsoScopes []string
	// PasswordChangeOK routes work for a session that must set a new
	// password first (v6.0.0).
	PasswordChangeOK bool
	// Doc describes the route in the API description (routedoc.go); every
	// route an API key can use has one.
	Doc *routeDoc
}

// routeOpt tunes a route at registration.
type routeOpt func(*routeInfo)

// sessionOnly marks a route an API key may never use (see routeInfo).
func sessionOnly() routeOpt { return func(ri *routeInfo) { ri.SessionOnly = true } }

// alsoScope makes a route need another scope too (see routeInfo.AlsoScopes).
func alsoScope(scope string) routeOpt {
	return func(ri *routeInfo) { ri.AlsoScopes = append(ri.AlsoScopes, scope) }
}

// passwordChangeOK marks a route that works before a requested password
// change (see routeInfo.PasswordChangeOK).
func passwordChangeOK() routeOpt { return func(ri *routeInfo) { ri.PasswordChangeOK = true } }

// routeTable registers routes on a ServeMux and records them, so every
// /api/v1 route carries a resource and an access kind. Tables made with on
// share one record list.
type routeTable struct {
	mux  *http.ServeMux
	list *[]routeInfo
}

func newRouteTable(mux *http.ServeMux) *routeTable {
	return &routeTable{mux: mux, list: new([]routeInfo)}
}

// on returns a table that registers on mux and records into rt's list.
func (rt *routeTable) on(mux *http.ServeMux) *routeTable {
	return &routeTable{mux: mux, list: rt.list}
}

// handle registers pattern ("METHOD /api/v1/...") with its resource and
// access. Admin routes are wrapped in auth.RequireAdmin, every route in
// requirePasswordChanged and requireScope (bearer.go).
func (rt *routeTable) handle(pattern string, res Resource, acc Access, h http.Handler, opts ...routeOpt) {
	ri := routeInfo{Method: "*", Path: pattern, Resource: res, Access: acc}
	if m, p, ok := strings.Cut(pattern, " "); ok {
		ri.Method, ri.Path = m, strings.TrimSpace(p)
	}
	for _, o := range opts {
		o(&ri)
	}
	if acc == Admin {
		h = auth.RequireAdmin(h)
	}
	rt.mux.Handle(pattern, requirePasswordChanged(ri, requireScope(ri, h)))
	*rt.list = append(*rt.list, ri)
}

// handleFunc is handle for a HandlerFunc.
func (rt *routeTable) handleFunc(pattern string, res Resource, acc Access, h http.HandlerFunc, opts ...routeOpt) {
	rt.handle(pattern, res, acc, h, opts...)
}

// fallback registers an unclassified catch-all (JSON 404s) or a non-API
// page. Never use it for an /api/v1 endpoint.
func (rt *routeTable) fallback(pattern string, h http.Handler) {
	rt.mux.Handle(pattern, h)
}

// routes returns the recorded routes sorted by path, then method.
func (rt *routeTable) routes() []routeInfo {
	out := append([]routeInfo(nil), *rt.list...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		return out[i].Method < out[j].Method
	})
	return out
}
