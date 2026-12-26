package httpapi

import (
	"encoding/json"
	"errors"
	"maps"
	"math"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/config"
)

// UserResponse is the public view of a user (GET /api/v1/me, login).
// Keep in sync with User in frontend/src/lib/api/types.ts.
type UserResponse struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	Email    string `json:"email"`
	// EmailVerified: the email was proven (set by an admin or confirmed
	// with a code); only a verified email signs in by code or link.
	EmailVerified bool `json:"email_verified" doc:"The address was confirmed"`
	// HasPassword: the account has a password. Accounts created by email
	// code or an SSO provider start without one; setting the first one needs no
	// current password.
	HasPassword bool     `json:"has_password" doc:"false = signs in another way"`
	DisplayName string   `json:"display_name"`
	Roles       []string `json:"roles"`
	IsAdmin     bool     `json:"is_admin"`
	// AvatarURL is the uploaded avatar (versioned, cacheable forever); null =
	// show the generated initials avatar.
	AvatarURL *string `json:"avatar_url" doc:"null = no picture"`
	// MustChangePassword: an admin asked for a new password; until
	// PUT /me/password succeeds every other API call answers 403
	// password_change_required (v6.0.0).
	MustChangePassword bool `json:"must_change_password" doc:"An admin asked for a new password"`
}

func userResponse(u *auth.User) UserResponse {
	roles := u.Roles
	if roles == nil {
		roles = []string{}
	}
	return UserResponse{
		ID: u.ID, Username: u.Username, Email: u.Email, EmailVerified: u.EmailVerified, HasPassword: u.HasPassword,
		DisplayName: u.DisplayName,
		Roles:       roles, IsAdmin: u.IsAdmin(), AvatarURL: avatarURL(u.ID, u.AvatarPath),
		MustChangePassword: u.MustChangePassword,
	}
}

// avatarURL is /api/v1/users/{id}/avatar?v=<file name>: every upload gets a
// new random file name, so the URL changes whenever the image does.
func avatarURL(userID int64, avatarPath string) *string {
	if avatarPath == "" {
		return nil
	}
	v := path.Base(avatarPath)
	if i := strings.IndexByte(v, '.'); i > 0 {
		v = v[:i]
	}
	u := "/api/v1/users/" + strconv.FormatInt(userID, 10) + "/avatar?v=" + url.QueryEscape(v)
	return &u
}

// LoginRequest is the body of POST /api/v1/auth/login.
type LoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// registerAuthRoutes registers the auth endpoints. Login and logout live on
// the root mux because they must work without a session (CSRF still
// applies), and so does the session probe; /me lives on the
// session-protected API mux.
func registerAuthRoutes(root, api *routeTable, d Deps) {
	a := d.Auth
	csrf := auth.CSRF(a.Options().BaseURL)
	root.handle("POST /api/v1/auth/login", ResAuth, Public, csrf(a.LoadSession(handleLogin(d))), sessionOnly())
	root.handle("POST /api/v1/auth/logout", ResAuth, Public, csrf(a.LoadSession(handleLogout(d))), sessionOnly())
	root.handle("GET /api/v1/auth/session", ResAuth, Public, a.LoadSession(http.HandlerFunc(handleSession)), sessionOnly())
	registerAuthMethodRoutes(root, d)
	registerEmailAuthRoutes(root, api, d)
	registerSignupRoutes(root, d)
	registerInviteRoutes(root, d)
	registerSSORoutes(root, d)
	registerIdentityRoutes(api, d)
	registerPasskeyRoutes(root, api, d)
	registerQRLoginRoutes(root, api, d)
	registerTOTPRoutes(root, api, d)
	api.handleFunc("GET /api/v1/me", ResMe, Self, handleMe, passwordChangeOK(),
		doc("Get your account", returns(UserResponse{}), detail("The user the API key belongs to.")))
}

// AuthSessionResponse is the GET /api/v1/auth/session body.
type AuthSessionResponse struct {
	User *UserResponse `json:"user"` // null when logged out
}

// handleSession is the SPA's session probe: like /me, but logged out is a
// normal answer (200, user null) instead of a 401, so loading the login page
// logs no failed request. The session cookie is HttpOnly, so the client
// cannot tell on its own whether it has one.
func handleSession(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var body AuthSessionResponse
	if u := auth.UserFromContext(r.Context()); u != nil {
		res := userResponse(u)
		body.User = &res
	}
	WriteJSON(w, http.StatusOK, body)
}

// protectAPI wraps the API mux: Bearer tokens (bearer.go), or else the CSRF guard
// on mutating requests, session loading and 401 for anonymous requests.
func protectAPI(api http.Handler, d Deps) http.Handler {
	if d.Auth == nil {
		return api
	}
	session := auth.CSRF(d.Auth.Options().BaseURL)(d.Auth.LoadSession(auth.RequireUser(api)))
	if d.APIKeys == nil && d.OAuthApps == nil {
		return session
	}
	return loadBearer(d, api, session)
}

func handleLogin(d Deps) http.HandlerFunc {
	a := d.Auth
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !methodAvailable(d, config.MethodPassword) {
			WriteError(w, http.StatusForbidden, CodeMethodDisabled, "password sign-in is turned off")
			return
		}
		var req LoginRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&req); err != nil {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "invalid JSON body")
			return
		}
		if req.Username == "" || req.Password == "" {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "username and password are required")
			return
		}

		uid, err := a.CheckLogin(r.Context(), auth.LoginRequest{
			Username: req.Username, Password: req.Password,
			IP: a.ClientIP(r), UserAgent: r.UserAgent(),
		})
		var rl *auth.RateLimitedError
		failed := func(action, reason string) {
			// Attributed to the account if it exists, so its owner sees the attempts.
			e := audit.Entry{
				UserID: audit.Anonymous, Level: audit.Warn, Category: audit.CatAuth, Action: action,
				Meta: map[string]any{"username": req.Username, "reason": reason, "method": config.MethodPassword},
			}
			if id, ok := a.UserIDByName(r.Context(), req.Username); ok {
				e.UserID = id
			}
			record(d, r, e)
		}
		switch {
		case err == nil:
		case errors.As(err, &rl):
			failed("login_rate_limited", "too_many_attempts")
			w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(rl.RetryAfter.Seconds()))))
			WriteError(w, http.StatusTooManyRequests, CodeTooManyRequests, "too many login attempts, try again later")
			return
		case errors.Is(err, auth.ErrInvalidCredentials):
			failed("login_failed", "invalid_credentials")
			WriteError(w, http.StatusUnauthorized, CodeInvalidCredentials, "invalid username or password")
			return
		case errors.Is(err, auth.ErrUserDisabled):
			failed("login_failed", "account_disabled")
			WriteError(w, http.StatusForbidden, CodeAccountDisabled, "this account is disabled")
			return
		default:
			d.Logger.ErrorContext(r.Context(), "login", "err", err)
			WriteError(w, http.StatusInternalServerError, CodeInternal, "internal error")
			return
		}

		// A user with TOTP on gets {"totp_required": true} and no session yet.
		signInFirstFactor(w, r, d, uid, config.MethodPassword, req.Username, nil, nil)
	}
}

// finishSignIn completes a successful sign-in of any method: drops the
// session the browser came in with (no session fixation, no orphans), sets
// the cookie, logs auth/login with the method and answers the user (wrapped
// by answer when the route has its own response shape).
func finishSignIn(w http.ResponseWriter, r *http.Request, d Deps, res *auth.LoginResult, method string, answer func(UserResponse) any) {
	setSignedIn(w, r, d, res, method)
	w.Header().Set("Cache-Control", "no-store")
	u := userResponse(res.User)
	if answer != nil {
		WriteJSON(w, http.StatusOK, answer(u))
		return
	}
	WriteJSON(w, http.StatusOK, u)
}

// setSignedIn drops the session the browser came in with (no session
// fixation, no orphans), sets the new session cookie and logs auth/login
// with the method.
func setSignedIn(w http.ResponseWriter, r *http.Request, d Deps, res *auth.LoginResult, method string) {
	setSignedInMeta(w, r, d, res, method, nil)
}

// setSignedInMeta is setSignedIn with extra audit meta (e.g. the SSO
// provider).
func setSignedInMeta(w http.ResponseWriter, r *http.Request, d Deps, res *auth.LoginResult, method string, extra map[string]any) {
	a := d.Auth
	if old := auth.UserFromContext(r.Context()); old != nil {
		if err := a.Logout(r.Context(), old.SessionID); err != nil {
			d.Logger.WarnContext(r.Context(), "drop previous session", "err", err)
		}
	}
	auth.SetSessionCookie(w, res.Token, res.IssuedAt, res.ExpiresAt, a.Options().CookieSecure)
	meta := map[string]any{"user_agent": r.UserAgent(), "method": method}
	maps.Copy(meta, extra)
	record(d, r, audit.Entry{
		UserID: res.User.ID, Category: audit.CatAuth, Action: "login",
		TargetType: "session", TargetID: audit.ID(res.User.SessionID),
		Meta: meta,
	})
}

// handleLogout deletes the current session (if any) and clears the cookie.
// It always succeeds so the client can log out even with a dead session.
func handleLogout(d Deps) http.HandlerFunc {
	a := d.Auth
	return func(w http.ResponseWriter, r *http.Request) {
		if u := auth.UserFromContext(r.Context()); u != nil {
			if err := a.Logout(r.Context(), u.SessionID); err != nil {
				d.Logger.ErrorContext(r.Context(), "logout", "err", err)
				WriteError(w, http.StatusInternalServerError, CodeInternal, "internal error")
				return
			}
			record(d, r, audit.Entry{Category: audit.CatAuth, Action: "logout", TargetType: "session", TargetID: audit.ID(u.SessionID)})
		}
		auth.ClearSessionCookie(w, a.Options().CookieSecure)
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
	}
}

func handleMe(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	if u == nil { // unreachable behind RequireUser; defensive
		WriteError(w, http.StatusUnauthorized, CodeUnauthorized, "authentication required")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	WriteJSON(w, http.StatusOK, userResponse(u))
}
