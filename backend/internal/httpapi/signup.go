package httpapi

import (
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/users"
)

// Self sign-up (BEDOCU_AUTH_SIGNUP): a visitor creates their own account
// with a username and password and is signed in. The account gets only the
// built-in user role; no email is taken here (it is added and verified in
// Settings → Profile later).

// signupsPerIP / signupWindow limit sign-up requests (failed ones too) per
// client IP.
const (
	signupsPerIP = 10
	signupWindow = time.Hour
)

// SignupRequest is the body of POST /api/v1/auth/signup.
type SignupRequest struct {
	Username    string `json:"username"`
	Password    string `json:"password"`
	DisplayName string `json:"display_name"`
}

// signupEnabled reports whether visitors may create accounts at all
// (BEDOCU_AUTH_SIGNUP): through the /signup form, an email code or Google.
func signupEnabled(d Deps) bool {
	return d.Config != nil && d.Config.Auth.Signup && d.Users != nil
}

// signupOpen reports whether the /signup form (username + password) is
// offered: sign-up on and the password method available.
func signupOpen(d Deps) bool {
	return signupEnabled(d) && methodAvailable(d, config.MethodPassword)
}

// domainAllowed reports whether BEDOCU_AUTH_ALLOWED_DOMAINS (empty = any)
// accepts the address's domain for a new account.
func domainAllowed(d Deps, email string) bool {
	if d.Config == nil || len(d.Config.Auth.AllowedDomains) == 0 {
		return true
	}
	domain := emailDomain(email)
	return domain != "" && slices.Contains(d.Config.Auth.AllowedDomains, domain)
}

// emailSignupOpen reports whether an email code may create an account for
// the address: sign-up on, email_code available, domain allowed.
func emailSignupOpen(d Deps, email string) bool {
	return signupEnabled(d) && methodAvailable(d, config.MethodEmailCode) && domainAllowed(d, email)
}

// externalSignupOpen reports whether an external sign-in (Google) may create
// an account (BEDOCU_AUTH_SIGNUP or BEDOCU_AUTH_AUTO_CREATE); the domain
// check is separate.
func externalSignupOpen(d Deps) bool {
	return d.Config != nil && d.Users != nil && (d.Config.Auth.Signup || d.Config.Auth.AutoCreate)
}

func registerSignupRoutes(root *http.ServeMux, d Deps) {
	csrf := auth.CSRF(d.Auth.Options().BaseURL)
	lim := newIPLimiter(signupsPerIP, signupWindow)
	root.Handle("POST /api/v1/auth/signup", csrf(d.Auth.LoadSession(rateLimited(d, lim, handleSignup(d)))))
}

// POST /api/v1/auth/signup {username, password, display_name?}: creates the
// account (role user) and signs it in with a password session.
func handleSignup(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !signupOpen(d) {
			WriteError(w, http.StatusForbidden, CodeSignupDisabled, "sign-up is not enabled")
			return
		}
		var req SignupRequest
		if !decodeJSON(w, r, 4<<10, &req) {
			return
		}
		u, err := d.Users.Create(r.Context(), users.CreateInput{
			Username: req.Username, Password: req.Password, DisplayName: req.DisplayName,
		})
		if err != nil {
			var inv *users.InvalidError
			switch {
			case errors.Is(err, users.ErrUsernameTaken):
				WriteError(w, http.StatusConflict, CodeUsernameTaken, "this username is already taken")
			case errors.As(err, &inv):
				WriteError(w, http.StatusBadRequest, CodeBadRequest, inv.Msg)
			default:
				internalError(w, r, d, "sign up", err)
			}
			return
		}
		record(d, r, audit.Entry{
			UserID: u.ID, Category: audit.CatAuth, Action: "signup",
			TargetType: "user", TargetID: audit.ID(u.ID),
			Meta: map[string]any{"username": u.Username},
		})
		res, err := d.Auth.SignIn(r.Context(), u.ID, auth.MethodPassword, d.Auth.ClientIP(r), r.UserAgent())
		if err != nil {
			internalError(w, r, d, "sign in after sign-up", err)
			return
		}
		finishSignIn(w, r, d, res, config.MethodPassword, nil)
	}
}
