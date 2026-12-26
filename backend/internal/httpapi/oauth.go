package httpapi

import (
	"errors"
	"math"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/oauthapps"
)

// bedocu as an OAuth 2.0 provider (v9.0.0): authorization code flow with
// PKCE. The browser goes to /oauth/authorize, a page of the SPA, which asks
// handleOAuthRequest what to show and sends the user's answer to
// handleOAuthDecision; the app then trades the code at the token endpoint.
// Everything about the request is checked here, never in the page.

// Rate limits of the token and revocation endpoints. The one per app counts
// only requests with the right secret, so nobody else can use it up.
const (
	oauthPerIP     = 300
	oauthPerClient = 600
	// oauthFailLogs is how many failed requests are logged per IP and minute.
	oauthFailLogs = 5
)

const (
	oauthMetadataPath = "/.well-known/oauth-authorization-server"
	oauthTokenPath    = "/api/v1/oauth/token" //nolint:gosec // a path, not a credential
)

func registerOAuthRoutes(root, api *routeTable, d Deps) {
	api.handleFunc("GET /api/v1/oauth/authorize", ResAuth, Self, handleOAuthRequest(d), sessionOnly())
	api.handleFunc("POST /api/v1/oauth/authorize", ResAuth, Self, handleOAuthDecision(d), sessionOnly())
	api.handleFunc("GET /api/v1/oauth/apps/{id}/logo", ResAuth, Read, handleOAuthAppLogo(d), sessionOnly())
	// For the apps' servers: no session and no CSRF header, the client
	// secret authenticates the request.
	lim := &oauthLimits{
		ip: newIPLimiter(oauthPerIP, time.Minute), client: newIPLimiter(oauthPerClient, time.Minute),
		failLogs: newIPLimiter(oauthFailLogs, time.Minute),
	}
	root.handleFunc("POST "+oauthTokenPath, ResAuth, Public, oauthClientEndpoint(d, lim, handleOAuthToken(d)))
	root.handleFunc("POST /api/v1/oauth/revoke", ResAuth, Public, oauthClientEndpoint(d, lim, handleOAuthRevoke(d)))
	root.fallback("GET "+oauthMetadataPath, handleOAuthMetadata(d))
}

// OAuthAppRef names an app to its users.
type OAuthAppRef struct {
	ID      int64   `json:"id"`
	Name    string  `json:"name"`
	LogoURL *string `json:"logo_url"`
}

// OAuthRequestResponse is GET /api/v1/oauth/authorize: what the consent
// page shows. Keep in sync with OAuthRequest in frontend/src/lib/api/types.ts.
type OAuthRequestResponse struct {
	App OAuthAppRef `json:"app"`
	// RedirectURI is where the user goes afterwards.
	RedirectURI string `json:"redirect_uri"`
	// Scopes are the ones asked for, Granted those allowed earlier.
	Scopes  []string `json:"scopes"`
	Granted []string `json:"granted"`
	// Consented: allowed earlier, so the page continues without asking.
	Consented bool `json:"consented"`
	// RedirectTo is set when the request is wrong in a way the app has to
	// hear about: go there, nothing else is filled in.
	RedirectTo string `json:"redirect_to"`
}

// OAuthDecisionRequest is the body of POST /api/v1/oauth/authorize.
type OAuthDecisionRequest struct {
	// Query is the query string of /oauth/authorize as the app sent it.
	Query string `json:"query"`
	// Decision: "allow", "deny", or "continue" when consent is remembered.
	Decision string `json:"decision"`
}

// OAuthRedirectResponse is the answer to a decision: where to go now.
type OAuthRedirectResponse struct {
	RedirectTo string `json:"redirect_to"`
}

func oauthLogoURL(appID int64, file string) *string {
	if file == "" {
		return nil
	}
	u := "/api/v1/oauth/apps/" + strconv.FormatInt(appID, 10) + "/logo?v=" + oauthapps.LogoVersion(file)
	return &u
}

// parseOAuthRequest checks an authorization request. When it is not usable
// it answers: 400 for a request that must not be redirected, else 200 with
// the address that tells the app about the error.
func parseOAuthRequest(w http.ResponseWriter, r *http.Request, d Deps, rawQuery string) (*oauthapps.AuthRequest, bool) {
	req, err := d.OAuthApps.ParseAuthRequest(r.Context(), rawQuery, validScope)
	if err == nil {
		return req, true
	}
	var untrusted *oauthapps.UntrustedRequestError
	var protocol *oauthapps.ProtocolError
	switch {
	case errors.As(err, &untrusted):
		WriteError(w, http.StatusBadRequest, CodeInvalidOAuthRequest, untrusted.Msg)
	case errors.As(err, &protocol):
		WriteJSON(w, http.StatusOK, OAuthRequestResponse{
			App: OAuthAppRef{ID: req.App.ID, Name: req.App.Name}, Scopes: []string{}, Granted: []string{},
			RedirectTo: req.RedirectError(baseURL(d), protocol),
		})
	default:
		internalError(w, r, d, "parse oauth request", err)
	}
	return nil, false
}

// GET /api/v1/oauth/authorize?<query of the authorization request>
func handleOAuthRequest(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		req, ok := parseOAuthRequest(w, r, d, r.URL.RawQuery)
		if !ok {
			return
		}
		granted, err := d.OAuthApps.Granted(r.Context(), req.App.ID, auth.UserFromContext(r.Context()).ID)
		if err != nil {
			internalError(w, r, d, "oauth consent", err)
			return
		}
		res := OAuthRequestResponse{
			App:         OAuthAppRef{ID: req.App.ID, Name: req.App.Name, LogoURL: oauthLogoURL(req.App.ID, req.App.Logo)},
			RedirectURI: req.RedirectURI, Scopes: req.Scopes, Granted: []string{},
			Consented: !req.Ask && granted != nil && oauthapps.Covers(granted, req.Scopes),
		}
		if granted != nil {
			res.Granted = granted
		}
		WriteJSON(w, http.StatusOK, res)
	}
}

// POST /api/v1/oauth/authorize
func handleOAuthDecision(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		var body OAuthDecisionRequest
		if !decodeJSON(w, r, 16<<10, &body) {
			return
		}
		req, ok := parseOAuthRequest(w, r, d, body.Query)
		if !ok {
			return
		}
		log := func(action string, scopes auth.Scopes) {
			record(d, r, audit.Entry{
				Category: audit.CatAuth, Action: action, TargetType: "oauth_app", TargetID: audit.ID(req.App.ID),
				Meta: map[string]any{"app": req.App.Name, "scopes": scopes.String(), "redirect_uri": req.RedirectURI},
			})
		}
		switch body.Decision {
		case "deny":
			log("oauth_deny", req.Scopes)
			WriteJSON(w, http.StatusOK, OAuthRedirectResponse{RedirectTo: req.Deny(baseURL(d))})
			return
		case "allow", "continue":
		default:
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "decision must be allow, deny or continue")
			return
		}
		remembered := body.Decision == "continue"
		if remembered && req.Ask {
			WriteError(w, http.StatusConflict, CodeConsentRequired, "the application asks for a new decision")
			return
		}
		location, changed, err := d.OAuthApps.Approve(r.Context(), req, auth.UserFromContext(r.Context()).ID, baseURL(d), remembered)
		if errors.Is(err, oauthapps.ErrConsentRequired) {
			WriteError(w, http.StatusConflict, CodeConsentRequired, "the application needs your permission first")
			return
		}
		if err != nil {
			internalError(w, r, d, "approve oauth request", err)
			return
		}
		if changed || !remembered {
			log("oauth_grant", req.Scopes)
		}
		WriteJSON(w, http.StatusOK, OAuthRedirectResponse{RedirectTo: location})
	}
}

// GET /api/v1/oauth/apps/{id}/logo?v=: an app's logo PNG, for any signed-in
// user (the consent page shows it before there is a grant).
func handleOAuthAppLogo(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		ver, f, err := d.OAuthApps.OpenLogo(r.Context(), id)
		if errors.Is(err, oauthapps.ErrNoLogo) {
			WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
			return
		}
		if err != nil {
			internalError(w, r, d, "open oauth app logo", err)
			return
		}
		defer func() { _ = f.Close() }()
		h := w.Header()
		h.Set("Content-Type", "image/png")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
		if v := r.URL.Query().Get("v"); v != "" && v == ver {
			h.Set("Cache-Control", "private, max-age=31536000, immutable")
		} else {
			h.Set("Cache-Control", "private, no-cache")
		}
		http.ServeContent(w, r, "", time.Time{}, f)
	}
}

// OAuthError is the error answer of the token and revocation endpoints
// (RFC 6749, section 5.2), not our usual ErrorBody.
type OAuthError struct {
	Error       string `json:"error"`
	Description string `json:"error_description"`
}

// OAuthTokenResponse is a successful POST /api/v1/oauth/token.
type OAuthTokenResponse struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"` // "Bearer"
	ExpiresIn    int64  `json:"expires_in"` // seconds
	RefreshToken string `json:"refresh_token"`
	Scope        string `json:"scope"` // space-separated, what the access token can do
}

type oauthLimits struct{ ip, client, failLogs *ipLimiter }

// oauthHandler answers a request of an authenticated app. A returned error
// is written (and logged) by oauthClientEndpoint.
type oauthHandler func(w http.ResponseWriter, r *http.Request, app oauthapps.App, form url.Values) error

func noStore(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache") // RFC 6749 asks for both
}

// oauthClientEndpoint reads the form, authenticates the app and applies the
// rate limits before next.
func oauthClientEndpoint(d Deps, lim *oauthLimits, next oauthHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		noStore(w)
		ip := clientIP(d, r)
		tooMany := func(wait time.Duration) {
			w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
			WriteJSON(w, http.StatusTooManyRequests, OAuthError{Error: "temporarily_unavailable", Description: "too many requests, try again later"})
		}
		if ok, wait := lim.ip.allow(ip); !ok {
			tooMany(wait)
			return
		}
		var app oauthapps.App
		var form url.Values
		var basic bool
		err := func() (err error) {
			if form, err = oauthForm(w, r); err != nil {
				return err
			}
			var id, secret string
			if id, secret, basic, err = clientCredentials(r, form); err != nil {
				return err
			}
			var ok bool
			if app, ok, err = d.OAuthApps.AuthenticateClient(r.Context(), id, secret); err != nil {
				return err
			}
			if !ok {
				reason := "wrong_client_secret"
				if app.Disabled {
					reason = oauthapps.ReasonAppDisabled
				} else if app.ID == 0 {
					reason = "unknown_client"
				}
				return &oauthapps.ProtocolError{Code: oauthapps.ErrCodeInvalidClient, Description: "unknown or disabled client, or a wrong client secret", Reason: reason}
			}
			return nil
		}()
		if err == nil {
			if ok, wait := lim.client.allow(app.ClientID); !ok {
				tooMany(wait)
				return
			}
			err = next(w, r, app, form)
		}
		if err == nil {
			return
		}
		var bad *oauthapps.ProtocolError
		if !errors.As(err, &bad) {
			d.Logger.ErrorContext(r.Context(), "oauth client request", "path", r.URL.Path, "err", err)
			WriteJSON(w, http.StatusInternalServerError, OAuthError{Error: "server_error", Description: "internal error"})
			return
		}
		logOAuthFailure(d, r, lim, app, form, bad)
		status := http.StatusBadRequest
		if bad.Code == oauthapps.ErrCodeInvalidClient {
			status = http.StatusUnauthorized
			if basic {
				w.Header().Set("WWW-Authenticate", `Basic realm="bedocu"`)
			}
		}
		WriteJSON(w, status, OAuthError{Error: bad.Code, Description: bad.Description})
	}
}

// logOAuthFailure logs a refused request, a few per IP and minute; one that
// revoked something is always logged. It is attributed to the user whose
// grant it is about, when known.
func logOAuthFailure(d Deps, r *http.Request, lim *oauthLimits, app oauthapps.App, form url.Values, bad *oauthapps.ProtocolError) {
	revoked := bad.Reason == oauthapps.ReasonCodeReused || bad.Reason == oauthapps.ReasonTokenReused
	if ok, _ := lim.failLogs.allow(clientIP(d, r)); !ok && !revoked {
		return
	}
	e := audit.Entry{
		UserID: audit.Anonymous, Level: audit.Warn, Category: audit.CatAuth, Action: "oauth_failed",
		Meta: map[string]any{"reason": bad.Reason},
	}
	if app.ID != 0 {
		e.TargetType, e.TargetID = "oauth_app", audit.ID(app.ID)
		e.Meta["app"] = app.Name
	}
	if g := form.Get("grant_type"); g == "authorization_code" || g == "refresh_token" {
		e.Meta["grant_type"] = g
	}
	if bad.UserID != 0 {
		e.UserID = bad.UserID
	}
	record(d, r, e)
}

func oauthInvalidRequest(description string) error {
	return &oauthapps.ProtocolError{Code: oauthapps.ErrCodeInvalidRequest, Description: description, Reason: oauthapps.ErrCodeInvalidRequest}
}

// oauthForm reads a form-encoded body. Parameters in the URL don't count: a
// secret there would end up in logs.
func oauthForm(w http.ResponseWriter, r *http.Request) (url.Values, error) {
	if ct, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || ct != "application/x-www-form-urlencoded" {
		return nil, oauthInvalidRequest("send the parameters as application/x-www-form-urlencoded")
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := r.ParseForm(); err != nil {
		return nil, oauthInvalidRequest("the form is malformed or too large")
	}
	for _, values := range r.PostForm {
		if len(values) > 1 {
			return nil, oauthInvalidRequest("a parameter is given more than once")
		}
	}
	return r.PostForm, nil
}

// clientCredentials reads the client ID and secret from HTTP Basic
// (client_secret_basic) or from the form (client_secret_post).
func clientCredentials(r *http.Request, form url.Values) (id, secret string, basic bool, err error) {
	id, secret = form.Get("client_id"), form.Get("client_secret")
	if user, pass, ok := r.BasicAuth(); ok {
		// RFC 6749, section 2.3.1: both parts are form-encoded first.
		u, uerr := url.QueryUnescape(user)
		p, perr := url.QueryUnescape(pass)
		switch {
		case uerr != nil || perr != nil:
			return "", "", true, oauthInvalidRequest("the Basic credentials are not form-encoded")
		case secret != "":
			return "", "", true, oauthInvalidRequest("send the client secret either with HTTP Basic or in the form")
		case id != "" && id != u:
			return "", "", true, oauthInvalidRequest("client_id is not the one of the Basic credentials")
		}
		return u, p, true, nil
	}
	if id == "" || secret == "" {
		return "", "", false, &oauthapps.ProtocolError{
			Code: oauthapps.ErrCodeInvalidClient, Description: "client_id and client_secret are required", Reason: "no_client_credentials",
		}
	}
	return id, secret, false, nil
}

// POST /api/v1/oauth/token
func handleOAuthToken(d Deps) oauthHandler {
	return func(w http.ResponseWriter, r *http.Request, app oauthapps.App, form url.Values) error {
		var t *oauthapps.Tokens
		var err error
		switch form.Get("grant_type") {
		case "authorization_code":
			t, err = d.OAuthApps.Exchange(r.Context(), app, form.Get("code"), form.Get("redirect_uri"), form.Get("code_verifier"))
		case "refresh_token":
			t, err = d.OAuthApps.Refresh(r.Context(), app, form.Get("refresh_token"), form.Get("scope"))
		case "":
			return oauthInvalidRequest("grant_type is required")
		default:
			return &oauthapps.ProtocolError{
				Code: oauthapps.ErrCodeUnsupportedGrantType, Description: "use authorization_code or refresh_token", Reason: oauthapps.ErrCodeUnsupportedGrantType,
			}
		}
		if err != nil {
			return err
		}
		WriteJSON(w, http.StatusOK, OAuthTokenResponse{
			AccessToken: t.Access, TokenType: "Bearer", ExpiresIn: int64(t.TTL.Seconds()),
			RefreshToken: t.Refresh, Scope: t.Scopes.String(),
		})
		return nil
	}
}

// POST /api/v1/oauth/revoke (RFC 7009): 200 also for an unknown token.
func handleOAuthRevoke(d Deps) oauthHandler {
	return func(w http.ResponseWriter, r *http.Request, app oauthapps.App, form url.Values) error {
		token := form.Get("token")
		if token == "" {
			return oauthInvalidRequest("token is required")
		}
		if err := d.OAuthApps.Revoke(r.Context(), app, token); err != nil {
			return err
		}
		w.WriteHeader(http.StatusOK)
		return nil
	}
}

// OAuthMetadata is GET /.well-known/oauth-authorization-server (RFC 8414).
type OAuthMetadata struct {
	Issuer                string   `json:"issuer"`
	AuthorizationEndpoint string   `json:"authorization_endpoint"`
	TokenEndpoint         string   `json:"token_endpoint"`
	RevocationEndpoint    string   `json:"revocation_endpoint"`
	ScopesSupported       []string `json:"scopes_supported"`
	ResponseTypes         []string `json:"response_types_supported"`
	ResponseModes         []string `json:"response_modes_supported"`
	GrantTypes            []string `json:"grant_types_supported"`
	TokenAuthMethods      []string `json:"token_endpoint_auth_methods_supported"`
	RevocationAuthMethods []string `json:"revocation_endpoint_auth_methods_supported"`
	CodeChallengeMethods  []string `json:"code_challenge_methods_supported"`
	IssParameter          bool     `json:"authorization_response_iss_parameter_supported"`
}

func handleOAuthMetadata(d Deps) http.HandlerFunc {
	base := baseURL(d)
	clientAuth := []string{"client_secret_basic", "client_secret_post"}
	m := OAuthMetadata{
		Issuer: base, AuthorizationEndpoint: base + "/oauth/authorize",
		TokenEndpoint: base + oauthTokenPath, RevocationEndpoint: base + "/api/v1/oauth/revoke",
		ResponseTypes: []string{"code"}, ResponseModes: []string{"query"},
		GrantTypes:       []string{"authorization_code", "refresh_token"},
		TokenAuthMethods: clientAuth, RevocationAuthMethods: clientAuth,
		CodeChallengeMethods: []string{"S256"}, IssParameter: true,
	}
	for _, s := range apiKeyScopes {
		m.ScopesSupported = append(m.ScopesSupported, auth.ReadScope(s.Resource))
		if s.Write {
			m.ScopesSupported = append(m.ScopesSupported, auth.WriteScope(s.Resource))
		}
	}
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=3600")
		WriteJSON(w, http.StatusOK, m)
	}
}

// authenticateOAuthToken resolves an access token (see authenticateBearer).
func authenticateOAuthToken(d Deps, r *http.Request, token string) (*auth.User, *auth.Credential, *bearerRejection, error) {
	u, cred, err := d.OAuthApps.Authenticate(r.Context(), token)
	var bad *oauthapps.RejectedError
	if !errors.As(err, &bad) {
		return u, cred, nil, err
	}
	rejected := &bearerRejection{message: "the access token is invalid, expired or revoked"}
	// An expired token is part of the flow: the app refreshes it.
	if bad.Reason != oauthapps.ReasonExpired {
		e := audit.Entry{
			UserID: audit.Anonymous, Level: audit.Warn, Category: audit.CatAuth, Action: "oauth_failed",
			Meta: map[string]any{"reason": bad.Reason},
		}
		if bad.App != "" {
			e.Meta["app"] = bad.App
		}
		if bad.UserID != 0 {
			e.UserID = bad.UserID
		}
		rejected.entry = &e
	}
	return nil, nil, rejected, nil
}
