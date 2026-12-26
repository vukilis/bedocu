// Package httpapi holds the HTTP router, JSON helpers and API handlers.
package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/vukilis/bedocu/internal/apikeys"
	"github.com/vukilis/bedocu/internal/attachments"
	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/blacklist"
	"github.com/vukilis/bedocu/internal/branding"
	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/diskusage"
	"github.com/vukilis/bedocu/internal/embedproviders"
	"github.com/vukilis/bedocu/internal/emojis"
	"github.com/vukilis/bedocu/internal/events"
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

// Deps carries everything handlers need. It is built in cmd/bedocu (serve.go).
// Extend it with new fields (config, DB, auth service, ...) as features land;
// keep zero values safe where practical so tests can build a minimal router.
type Deps struct {
	// Logger is used by handlers for request-scoped errors. Nil means slog.Default().
	Logger *slog.Logger
	// SPA serves the embedded frontend (see internal/web). Nil means 404 for
	// every non-API path, which is what most handler tests want.
	SPA http.Handler
	// Config is the validated application config. Nil in minimal tests.
	Config *config.Config
	// DB holds the SQLite write/read pools and sqlc queries. Nil in minimal tests.
	DB *db.DB
	// Auth is the session/login service. Nil disables the auth routes and the
	// API protection (CSRF + session), which keeps minimal router tests simple.
	Auth *auth.Service
	// Prefs resolves user preferences. Nil disables /api/v1/me/preferences.
	Prefs *prefs.Service
	// Notes is the project/document service and RBAC the permission
	// checker. Both nil disables the project and document routes.
	Notes *notes.Service
	RBAC  *rbac.Checker
	// Attachments stores uploads; nil (or nil Notes/RBAC) disables the attachment routes.
	Attachments *attachments.Service
	// Users and Roles back the admin API (/api/v1/admin/...); nil (or nil
	// Notes/RBAC) disables it.
	Users *users.Service
	Roles *rbac.Manager
	// Audit is the activity log. Nil disables logging (handlers call it
	// through record, which is nil-safe) and the log routes.
	Audit *audit.Service
	// Build is the version info shown on the About page (GET /api/v1/about).
	Build BuildInfo
	// Shares manages public read-only links; nil (or Config.Sharing.PublicLinks
	// off) disables the share routes and makes /api/v1/public/ and /s/ 404.
	Shares *shares.Service
	// Locks holds the documents' edit locks; nil disables the lock routes and
	// the lock check on saves.
	Locks *locks.Manager
	// Insights records note views (viewer insights); nil (or nil Prefs,
	// Notes, RBAC) disables /api/v1/documents/{id}/views.
	Insights *insights.Service
	// Notify lists a user's notifications (@mentions); nil disables
	// /api/v1/me/notifications.
	Notify *notify.Service
	// Emojis stores custom emojis; nil disables /api/v1/emojis and
	// /api/v1/admin/emojis (and public shares list none).
	Emojis *emojis.Service
	// Branding stores the users' personal logos; nil disables
	// /api/v1/me/logo.
	Branding *branding.Service
	// Mail sends email codes, magic links and verification codes; nil (or
	// disabled) turns the email methods and email verification off.
	Mail *mail.Sender
	// SSO holds the OAuth 2.0 providers (GUI and .env); nil turns
	// them off (no sign-in routes, no admin API).
	SSO *ssoproviders.Service
	// Passkeys registers passkeys and verifies passkey sign-ins; nil turns
	// the passkey method off (also when BEDOCU_AUTH_METHODS lists it).
	Passkeys *passkeys.Service
	// QRLogin holds pending QR sign-in requests; nil turns the qr method
	// off (also when BEDOCU_AUTH_METHODS lists it).
	QRLogin *qrlogin.Store
	// TOTP stores the users' TOTP second factor and the pending sign-ins
	// waiting for it; nil turns TOTP off (no second step, no setup).
	TOTP *totp.Service
	// Blacklist holds the sign-up and content rules; nil turns the sign-up
	// checks and /api/v1/admin/blacklist off (content checks are wired into
	// Notes separately).
	Blacklist *blacklist.Service
	// APIKeys holds the users' API keys (Bearer authentication); nil turns
	// them off: only cookie sessions work.
	APIKeys *apikeys.Service
	// OAuthApps makes bedocu an OAuth 2.0 provider: registered apps, their
	// users' grants and tokens; nil turns it off.
	OAuthApps *oauthapps.Service
	// Webhooks sends events to URLs that users and admins register; nil
	// turns /me/webhooks and /admin/webhooks off.
	Webhooks *webhooks.Service
	// DiskUsage measures notes/, data/ and the database (cached); nil
	// leaves storage out of the admin dashboard and project sizes at 0.
	DiskUsage *diskusage.Service
	// Events is the in-process event bus; handlers publish what only HTTP
	// changes (locks, permissions, notification read state, tag rewrite
	// summaries) through emit. Nil is a no-op.
	Events *events.Bus
	// Live streams the bus to browsers (GET /api/v1/events); nil disables
	// the route. Its streams end when HTTP shutdown starts (serve.go).
	Live *live.Hub
	// Present holds live presentation sessions; nil (or nil Notes, RBAC)
	// disables /api/v1/documents/{id}/presentation.
	Present *present.Manager
	// Embeds says which embed providers are on (CSP frame-src, client
	// config, public shares); nil = none, and no /api/v1/admin/embeds.
	Embeds *embedproviders.Service
}

// NewRouter returns the application's root handler.
//
// Routing (stdlib ServeMux, Go 1.22+ patterns; the most specific pattern wins):
//   - GET /healthz           liveness probe, used by `bedocu healthcheck`
//   - /api/v1/...            JSON API; unknown API routes get a JSON 404, never the SPA
//   - /api/v1/public/, /s/   public share API (no session, rate-limited) and its SPA page
//   - /api/v1/branding       public branding (no session, rate-limited)
//   - /.well-known/oauth-authorization-server  OAuth provider metadata
//   - everything else        SPA (static files, fallback to index.html)
//
// Every response carries the security headers from securityHeaders (CSP,
// X-Frame-Options, Referrer-Policy, ...). With BEDOCU_PPROF, admins also get
// /api/v1/admin/debug/pprof/.
//
// Register new API routes through the route registry (routes.go) with
// method + path patterns, resource and access, e.g.
// api.handleFunc("GET /api/v1/projects", ResProjects, Read, ...), from a
// registerXxxRoutes(api, d) function in the feature's own file. A route an
// API key can use needs a doc(...) (routedoc.go). Routes on
// `api` get the CSRF guard (mutating methods) and require a session or an
// API key with the route's scope (bearer.go); use
// auth.UserFromContext in handlers (Admin access wraps auth.RequireAdmin).
// Only routes that must work without a session (login, logout, public share
// API) go on `root`.
// An unknown /api/ route answers 401 when anonymous, 404 when logged in.
func NewRouter(d Deps) http.Handler {
	h, _ := buildRouter(d)
	return h
}

// buildRouter is NewRouter plus the route registry (for tests).
func buildRouter(d Deps) (http.Handler, *routeTable) {
	if d.Logger == nil {
		d.Logger = slog.Default()
	}
	spa := d.SPA
	if spa == nil {
		spa = http.NotFoundHandler()
	}

	mux := http.NewServeMux()
	var dbPing pinger
	if d.DB != nil {
		dbPing = d.DB
	}
	mux.HandleFunc("GET /healthz", handleHealthz(dbPing, d.Logger))

	// Session-protected API. Its catch-all must stay a JSON 404 so API
	// clients never get index.html.
	apiMux := http.NewServeMux()
	apiMux.HandleFunc("/api/", handleAPINotFound)
	root := newRouteTable(mux)
	api := root.on(apiMux)

	// Feature routes go here.
	if d.Auth != nil {
		registerAuthRoutes(root, api, d)
		registerAdminAuthRoutes(api, d)
		if d.APIKeys != nil {
			registerAPIKeyRoutes(api, d)
		}
		if d.OAuthApps != nil {
			registerOAuthRoutes(root, api, d)
			registerOAuthAppRoutes(api, d)
		}
	}
	if d.Auth != nil && d.RBAC != nil && d.Webhooks != nil {
		registerWebhookRoutes(api, d)
	}
	if d.Prefs != nil {
		registerPrefsRoutes(api, d)
	}
	if d.Notes != nil && d.RBAC != nil {
		registerProjectRoutes(api, d)
		registerDocumentRoutes(api, d)
		registerTagRoutes(api, d)
		registerCollectionRoutes(api, d)
		registerVersionRoutes(api, d)
		registerArchiveRoutes(api, d)
		registerRefRoutes(api, d)
		registerTemplateRoutes(api, d)
		if d.Roles != nil {
			registerPermissionRoutes(api, d)
		}
		if d.Locks != nil {
			registerLockRoutes(api, d)
		}
		if d.Present != nil {
			registerPresentRoutes(api, d)
		}
	}
	if d.Insights != nil && d.Prefs != nil && d.Notes != nil && d.RBAC != nil {
		registerInsightsRoutes(api, d)
	}
	if d.Notes != nil && d.RBAC != nil && d.Attachments != nil {
		registerAttachmentRoutes(api, d)
	}
	if d.Notify != nil {
		registerNotificationRoutes(api, d)
	}
	if d.Live != nil {
		// Never wrap this route in compression or buffering middleware.
		registerLiveRoutes(api, d)
	}
	if d.Emojis != nil {
		registerEmojiRoutes(api, d)
	}
	if d.Config != nil {
		registerClientConfigRoutes(api, d)
	}
	if d.Branding != nil {
		registerUserLogoRoutes(api, d)
	}
	// Unauthenticated: the name, colours and version of the login and
	// public share pages.
	registerBrandingRoutes(root, d)
	// Also public: the description of the API, generated from the routes.
	registerOpenAPIRoutes(root, d)
	registerAboutRoutes(api, d)
	if d.Users != nil && d.Roles != nil && d.Notes != nil && d.RBAC != nil {
		registerAdminRoutes(api, d)
		registerAdminAccessRoutes(api, d)
	}
	if d.Blacklist != nil {
		registerAdminBlacklistRoutes(api, d)
	}
	if d.Embeds != nil {
		registerAdminEmbedRoutes(api, d)
	}
	if d.Config != nil && d.Config.Server.Pprof && d.Auth != nil {
		registerPprofRoutes(api)
	}
	if d.Users != nil && d.Auth != nil {
		registerAccountRoutes(api, d)
	}
	if d.Notes != nil && d.RBAC != nil {
		registerBackupRoutes(api, d)
	}
	if d.Audit != nil {
		registerLogRoutes(api, d)
	}
	if d.Notes != nil && d.RBAC != nil {
		registerSearchRoutes(api, d)
	}
	if d.Shares != nil && d.Notes != nil && d.RBAC != nil && publicSharingOn(d) {
		registerShareRoutes(api, d)
	}
	// Unauthenticated: public share API + the /s/<token> page (404 when off).
	registerPublicRoutes(root, d, spa)

	mux.Handle("/api/", protectAPI(apiMux, d))

	mux.Handle("/", spa)
	return securityHeaders(mux, d.Embeds), root
}

// pinger checks that the database answers (*db.DB).
type pinger interface {
	Ping(ctx context.Context) error
}

// healthzPingTimeout bounds the database ping of /healthz.
const healthzPingTimeout = 2 * time.Second

// handleHealthz answers 200 {"status":"ok"} while the database answers a
// ping (database nil: no check), else 503 {"status":"unavailable","database":"unreachable"}.
func handleHealthz(database pinger, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if database != nil {
			ctx, cancel := context.WithTimeout(r.Context(), healthzPingTimeout)
			err := database.Ping(ctx)
			cancel()
			if err != nil {
				logger.Warn("healthz: database unreachable", "err", err.Error())
				WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable", "database": "unreachable"})
				return
			}
		}
		WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	}
}

func handleAPINotFound(w http.ResponseWriter, _ *http.Request) {
	WriteError(w, http.StatusNotFound, CodeNotFound, "route not found")
}
