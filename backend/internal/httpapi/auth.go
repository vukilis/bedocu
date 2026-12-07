package httpapi

import (
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
)

// UserResponse is the public view of a user (GET /api/v1/me, login).
// Keep in sync with User in frontend/src/lib/api/types.ts.
type UserResponse struct {
	ID          int64    `json:"id"`
	Username    string   `json:"username"`
	Email       string   `json:"email"`
	DisplayName string   `json:"display_name"`
	Roles       []string `json:"roles"`
	IsAdmin     bool     `json:"is_admin"`
	// AvatarURL is the uploaded avatar (versioned, cacheable forever); null =
	// show the generated initials avatar.
	AvatarURL *string `json:"avatar_url"`
}

func userResponse(u *auth.User) UserResponse {
	roles := u.Roles
	if roles == nil {
		roles = []string{}
	}
	return UserResponse{
		ID: u.ID, Username: u.Username, Email: u.Email, DisplayName: u.DisplayName,
		Roles: roles, IsAdmin: u.IsAdmin(), AvatarURL: avatarURL(u.ID, u.AvatarPath),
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
func registerAuthRoutes(root, api *http.ServeMux, d Deps) {
	a := d.Auth
	csrf := auth.CSRF(a.Options().BaseURL)
	root.Handle("POST /api/v1/auth/login", csrf(a.LoadSession(handleLogin(d))))
	root.Handle("POST /api/v1/auth/logout", csrf(a.LoadSession(handleLogout(d))))
	root.Handle("GET /api/v1/auth/session", a.LoadSession(http.HandlerFunc(handleSession)))
	api.HandleFunc("GET /api/v1/me", handleMe)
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

// protectAPI wraps the API mux: CSRF guard on mutating requests, session
// loading and 401 for anonymous requests.
func protectAPI(api http.Handler, d Deps) http.Handler {
	if d.Auth == nil {
		return api
	}
	return auth.CSRF(d.Auth.Options().BaseURL)(d.Auth.LoadSession(auth.RequireUser(api)))
}

func handleLogin(d Deps) http.HandlerFunc {
	a := d.Auth
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		var req LoginRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&req); err != nil {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "invalid JSON body")
			return
		}
		if req.Username == "" || req.Password == "" {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "username and password are required")
			return
		}

		res, err := a.Login(r.Context(), auth.LoginRequest{
			Username: req.Username, Password: req.Password,
			IP: a.ClientIP(r), UserAgent: r.UserAgent(),
		})
		var rl *auth.RateLimitedError
		failed := func(action, reason string) {
			// Attributed to the account if it exists, so its owner sees the attempts.
			e := audit.Entry{
				UserID: audit.Anonymous, Level: audit.Warn, Category: audit.CatAuth, Action: action,
				Meta: map[string]any{"username": req.Username, "reason": reason},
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

		// Drop the session the browser came in with (no session fixation, no orphans).
		if old := auth.UserFromContext(r.Context()); old != nil {
			if err := a.Logout(r.Context(), old.SessionID); err != nil {
				d.Logger.WarnContext(r.Context(), "drop previous session", "err", err)
			}
		}
		auth.SetSessionCookie(w, res.Token, res.IssuedAt, res.ExpiresAt, a.Options().CookieSecure)
		record(d, r, audit.Entry{
			UserID: res.User.ID, Category: audit.CatAuth, Action: "login",
			TargetType: "session", TargetID: audit.ID(res.User.SessionID),
			Meta: map[string]any{"user_agent": r.UserAgent()},
		})
		WriteJSON(w, http.StatusOK, userResponse(res.User))
	}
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
