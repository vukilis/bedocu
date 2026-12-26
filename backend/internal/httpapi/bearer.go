package httpapi

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/vukilis/bedocu/internal/apikeys"
	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/oauthapps"
)

// Bearer authentication (v9.0.0): "Authorization: Bearer bdk_..." (an API
// key) or "bdo_..." (an OAuth app's access token) instead of the session
// cookie. Such a request carries an auth.Credential, needs no CSRF header,
// and may only use the routes its scopes allow (requireScope).

const (
	// bearerRate is how many requests one key, or one user's grant for an
	// OAuth app, may make per minute.
	bearerRate = 600
	// bearerFailLogs is how many rejected keys and tokens are logged per IP
	// and minute.
	bearerFailLogs = 5
)

// bearerToken returns the request's API key or OAuth token. Another
// Authorization header (Basic auth or a JWT added by a reverse proxy) is not
// ours: with a session cookie it is ignored, otherwise a foreign Bearer
// token is a bad key.
func bearerToken(r *http.Request) (string, bool) {
	scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token = strings.TrimSpace(token)
	if !strings.HasPrefix(token, apikeys.TokenPrefix) && !oauthapps.IsToken(token) && auth.SessionToken(r) != "" {
		return "", false
	}
	return token, true
}

// loadBearer authenticates Bearer requests and passes them to api; every
// other request goes to session (CSRF guard + cookie session).
func loadBearer(d Deps, api, session http.Handler) http.Handler {
	perKey := newIPLimiter(bearerRate, time.Minute)
	failLogs := newIPLimiter(bearerFailLogs, time.Minute)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, ok := bearerToken(r)
		if !ok {
			session.ServeHTTP(w, r)
			return
		}
		u, cred, rejected, err := authenticateBearer(d, r, token)
		if err != nil {
			internalError(w, r, d, "authenticate bearer token", err)
			return
		}
		if rejected != nil {
			if rejected.entry != nil {
				if ok, _ := failLogs.allow(clientIP(d, r)); ok {
					record(d, r, *rejected.entry)
				}
			}
			w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
			WriteError(w, http.StatusUnauthorized, CodeInvalidToken, rejected.message)
			return
		}
		if ok, retry := perKey.allow(cred.Kind + ":" + strconv.FormatInt(cred.ID, 10)); !ok {
			w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retry.Seconds()))))
			WriteError(w, http.StatusTooManyRequests, CodeTooManyRequests, "too many requests with this API key or app, try again later")
			return
		}
		api.ServeHTTP(w, r.WithContext(auth.WithCredential(auth.WithUser(r.Context(), u), cred)))
	})
}

// bearerRejection is a key or token that authenticates nobody: the message
// for the client and the log entry (nil = nothing worth logging).
type bearerRejection struct {
	message string
	entry   *audit.Entry
}

// authenticateBearer resolves token as an OAuth access token or, by default,
// an API key.
func authenticateBearer(d Deps, r *http.Request, token string) (*auth.User, *auth.Credential, *bearerRejection, error) {
	if oauthapps.IsToken(token) && d.OAuthApps != nil {
		return authenticateOAuthToken(d, r, token)
	}
	const message = "the API key is invalid, expired or revoked"
	if d.APIKeys == nil {
		return nil, nil, &bearerRejection{message: message}, nil
	}
	u, cred, err := d.APIKeys.Authenticate(r.Context(), token, clientIP(d, r))
	var bad *apikeys.RejectedError
	if errors.As(err, &bad) {
		e := audit.Entry{
			UserID: audit.Anonymous, Level: audit.Warn, Category: audit.CatAuth, Action: "api_key_failed",
			Meta: map[string]any{"reason": bad.Reason, "prefix": bad.Prefix},
		}
		if bad.UserID != 0 {
			e.UserID = bad.UserID
		}
		return nil, nil, &bearerRejection{message: message, entry: &e}, nil
	}
	return u, cred, nil, err
}

// requiredScopes lists the scopes a Bearer request needs for a route (none
// for Public; Admin and session-only routes are refused before this).
func (ri routeInfo) requiredScopes(method string) []string {
	var own string
	switch ri.Access {
	case Read:
		own = auth.ReadScope(string(ri.Resource))
	case Write:
		own = auth.WriteScope(string(ri.Resource))
	case Self:
		own = auth.WriteScope(string(ri.Resource))
		if method == http.MethodGet || method == http.MethodHead {
			own = auth.ReadScope(string(ri.Resource))
		}
	default:
		return nil
	}
	return append([]string{own}, ri.AlsoScopes...)
}

// requireScope checks a Bearer request against its route: Admin and
// session-only routes are refused, the others need the route's scopes.
// Session requests pass.
func requireScope(ri routeInfo, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := auth.CredentialFromContext(r.Context())
		if c == nil {
			h.ServeHTTP(w, r)
			return
		}
		if ri.SessionOnly || ri.Access == Admin {
			WriteError(w, http.StatusForbidden, CodeSessionRequired, "this can only be done signed in, not with an API key or access token")
			return
		}
		for _, scope := range ri.requiredScopes(r.Method) {
			if !c.Scopes.Allows(scope) {
				w.Header().Set("WWW-Authenticate", `Bearer error="insufficient_scope", scope="`+scope+`"`)
				WriteError(w, http.StatusForbidden, CodeInsufficientScope, "this API key or access token does not have the scope "+scope)
				return
			}
		}
		h.ServeHTTP(w, r)
	})
}

// requirePasswordChanged answers 403 password_change_required for a user
// who must set a new password first (an admin's request, v6.0.0), except on
// the routes marked passwordChangeOK. Their API keys and OAuth apps wait too.
func requirePasswordChanged(ri routeInfo, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u := auth.UserFromContext(r.Context()); u != nil && u.MustChangePassword &&
			(!ri.PasswordChangeOK || auth.CredentialFromContext(r.Context()) != nil) {
			WriteError(w, http.StatusForbidden, CodePasswordChangeRequired, "set a new password first")
			return
		}
		h.ServeHTTP(w, r)
	})
}

// ScopeInfo is a resource an API key can be limited to.
// Keep in sync with ScopeInfo in frontend/src/lib/api/types.ts.
type ScopeInfo struct {
	Resource string `json:"resource"`
	// Write: the resource has a write scope besides read.
	Write bool `json:"write"`
}

// apiKeyScopes are the scopes offered for API keys: every resource with a
// route a key may use (TestAPIKeyScopes checks the list against the routes).
var apiKeyScopes = []ScopeInfo{
	{Resource: string(ResDocuments), Write: true},
	{Resource: string(ResProjects), Write: true},
	{Resource: string(ResCollections), Write: true},
	{Resource: string(ResTemplates), Write: true},
	{Resource: string(ResTags), Write: true},
	{Resource: string(ResAttachments), Write: true},
	{Resource: string(ResShares), Write: true},
	{Resource: string(ResSearch)},
	{Resource: string(ResArchive), Write: true},
	{Resource: string(ResNotifications), Write: true},
	{Resource: string(ResMe), Write: true},
	{Resource: string(ResUsers)},
	{Resource: string(ResEmojis)},
	{Resource: string(ResMeta)},
}

// validScope reports whether name is one of apiKeyScopes' scopes.
func validScope(name string) bool {
	for _, s := range apiKeyScopes {
		if name == auth.ReadScope(s.Resource) || (s.Write && name == auth.WriteScope(s.Resource)) {
			return true
		}
	}
	return false
}
