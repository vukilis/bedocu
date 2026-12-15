package httpapi

import (
	"errors"
	"maps"
	"math"
	"net/http"
	netmail "net/mail"
	"strconv"
	"strings"
	"time"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/mail"
	"github.com/vukilis/bedocu/internal/prefs"
	"github.com/vukilis/bedocu/internal/users"
)

// Email sign-in (v5.0.0): a 6-digit code or a magic link sent to a user's
// verified email, and the verification of a user's own email. Requests
// never reveal whether an address belongs to an account: they answer 204
// either way.

// magicLinkCookie binds a magic link to the browser that asked for it.
const magicLinkCookie = "bedocu_ml"

// emailSendsPerIP limits code and link requests per IP per emailSendWindow
// (each user also has auth.MaxTokensPerWindow).
const (
	emailSendsPerIP = 10
	emailSendWindow = 15 * time.Minute
)

// emailStartsPerMin limits "Continue with email" lookups per IP.
const emailStartsPerMin = 30

// EmailStartResponse is POST /api/v1/auth/email/start: where the login page
// goes next for the address, decided from its domain only (never the
// account): google (Google sign-in), code (email code) or none.
type EmailStartResponse struct {
	Next string `json:"next"`
}

// EmailRequest is the body of POST /api/v1/auth/email-code and
// /api/v1/auth/magic-link.
type EmailRequest struct {
	Email string `json:"email"`
}

// EmailCodeVerifyRequest is the body of POST /api/v1/auth/email-code/verify.
type EmailCodeVerifyRequest struct {
	Email string `json:"email"`
	Code  string `json:"code"`
}

// MagicLinkVerifyRequest is the body of POST /api/v1/auth/magic-link/verify.
type MagicLinkVerifyRequest struct {
	Token string `json:"token"`
	// Confirm signs in even though the link was opened in another browser
	// than the one that asked for it.
	Confirm bool `json:"confirm"`
}

// MagicLinkVerifyResponse: either the signed-in user, or confirm_required
// when the link was opened in another browser.
type MagicLinkVerifyResponse struct {
	User            *UserResponse `json:"user"`
	ConfirmRequired bool          `json:"confirm_required"`
}

// EmailVerifyConfirmRequest is the body of POST /api/v1/me/email/verify/confirm.
type EmailVerifyConfirmRequest struct {
	Code string `json:"code"`
}

func registerEmailAuthRoutes(root, api *http.ServeMux, d Deps) {
	csrf := auth.CSRF(d.Auth.Options().BaseURL)
	sends := newIPLimiter(emailSendsPerIP, emailSendWindow)
	limited := func(h http.Handler) http.Handler { return csrf(rateLimited(d, sends, h)) }
	starts := newIPLimiter(emailStartsPerMin, time.Minute)
	root.Handle("POST /api/v1/auth/email/start", csrf(rateLimited(d, starts, handleEmailStart(d, newGoogleDomains(d.MX)))))
	root.Handle("POST /api/v1/auth/email-code", limited(handleRequestEmailCode(d)))
	root.Handle("POST /api/v1/auth/email-code/verify", csrf(d.Auth.LoadSession(handleVerifyEmailCode(d))))
	root.Handle("POST /api/v1/auth/magic-link", limited(handleRequestMagicLink(d)))
	root.Handle("POST /api/v1/auth/magic-link/verify", csrf(d.Auth.LoadSession(handleVerifyMagicLink(d))))
	api.HandleFunc("POST /api/v1/me/email/verify", handleSendEmailVerification(d))
	api.HandleFunc("POST /api/v1/me/email/verify/confirm", handleConfirmEmailVerification(d))
}

// ttls are the configured lifetimes (defaults without a config).
func codeTTL(d Deps) time.Duration {
	if d.Config != nil {
		return d.Config.Auth.CodeTTL
	}
	return 10 * time.Minute
}

func magicLinkTTL(d Deps) time.Duration {
	if d.Config != nil {
		return d.Config.Auth.MagicLinkTTL
	}
	return 15 * time.Minute
}

func baseURL(d Deps) string { return d.Auth.Options().BaseURL }

// requireMethod answers 403 when a sign-in method is off.
func requireMethod(w http.ResponseWriter, d Deps, m string) bool {
	if !methodAvailable(d, m) {
		WriteError(w, http.StatusForbidden, CodeMethodDisabled, "this sign-in method is turned off")
		return false
	}
	return true
}

// sendMail queues a mail; failures are logged, never shown (the answer must
// not depend on whether the address exists).
func sendMail(r *http.Request, d Deps, m mail.Message, err error) {
	if err == nil {
		err = d.Mail.Send(m)
	}
	if err != nil {
		d.Logger.WarnContext(r.Context(), "queue mail", "err", err)
	}
}

// requestTarget finds the active user behind a code or link request, or
// nil (unknown, unverified, disabled): the caller answers 204 either way.
func requestTarget(w http.ResponseWriter, r *http.Request, d Deps) (*EmailRequest, int64, bool) {
	var req EmailRequest
	if !decodeJSON(w, r, 4<<10, &req) {
		return nil, 0, false
	}
	req.Email = strings.TrimSpace(req.Email)
	if req.Email == "" {
		WriteError(w, http.StatusBadRequest, CodeBadRequest, "email is required")
		return nil, 0, false
	}
	u, err := d.Auth.UserByVerifiedEmail(r.Context(), req.Email)
	if err != nil || u.DisabledAt != nil {
		if err != nil && !errors.Is(err, auth.ErrInvalidCredentials) {
			d.Logger.ErrorContext(r.Context(), "email sign-in lookup", "err", err)
		}
		return &req, 0, true
	}
	req.Email = u.Email // mail the stored address, not the typed spelling
	return &req, u.ID, true
}

// POST /api/v1/auth/email/start {email}: {next: google|code|none}.
func handleEmailStart(d Deps, google *googleDomains) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		var req EmailRequest
		if !decodeJSON(w, r, 4<<10, &req) {
			return
		}
		domain := emailDomain(strings.TrimSpace(req.Email))
		if domain == "" {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "a valid email address is required")
			return
		}
		next := "none"
		switch {
		case methodAvailable(d, config.MethodGoogle) && google.isGoogle(r.Context(), domain):
			next = config.MethodGoogle
		case methodAvailable(d, config.MethodEmailCode):
			next = "code"
		}
		WriteJSON(w, http.StatusOK, EmailStartResponse{Next: next})
	}
}

// validNewEmail reports whether an address is fit for a new account (a
// plain addr-spec with a dotted domain).
func validNewEmail(email string) bool {
	a, err := netmail.ParseAddress(email)
	return err == nil && a.Address == email && len(email) <= users.MaxEmailLen && strings.Contains(emailDomain(email), ".")
}

// POST /api/v1/auth/email-code {email}: mails a 6-digit code: a sign-in
// code to an account's verified address, or, when sign-up is open, a
// sign-up code to an address no account uses. Always 204.
func handleRequestEmailCode(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !requireMethod(w, d, config.MethodEmailCode) {
			return
		}
		req, uid, ok := requestTarget(w, r, d)
		if !ok {
			return
		}
		switch {
		case uid != 0:
			code, err := d.Auth.IssueCode(r.Context(), uid, auth.PurposeLoginCode, req.Email, codeTTL(d))
			if err == nil {
				m, err := mail.LoginCode(req.Email, prefs.DefaultBrandName, code, codeTTL(d))
				sendMail(r, d, m, err)
			} else if !errors.Is(err, auth.ErrTooManyTokens) {
				d.Logger.ErrorContext(r.Context(), "issue email code", "err", err)
			}
		case emailSignupOpen(d, req.Email) && validNewEmail(req.Email):
			// Only an address no account uses (an unverified one gets nothing).
			inUse, err := d.Auth.EmailInUse(r.Context(), req.Email)
			if err != nil {
				d.Logger.ErrorContext(r.Context(), "email sign-up lookup", "err", err)
				break
			}
			if inUse {
				break
			}
			code, err := d.Auth.IssueSignupCode(r.Context(), req.Email, codeTTL(d))
			if err == nil {
				m, err := mail.LoginCode(req.Email, prefs.DefaultBrandName, code, codeTTL(d))
				sendMail(r, d, m, err)
			} else if !errors.Is(err, auth.ErrTooManyTokens) {
				d.Logger.ErrorContext(r.Context(), "issue sign-up code", "err", err)
			}
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// signupByCode finishes an email sign-up: checks the code, creates the
// account (verified email, no password) and signs it in. ok=false: no
// sign-up applies (an account uses the address, or sign-up is closed) and
// nothing was written.
func signupByCode(w http.ResponseWriter, r *http.Request, d Deps, email, code string) bool {
	if !emailSignupOpen(d, email) || !validNewEmail(email) {
		return false
	}
	if inUse, err := d.Auth.EmailInUse(r.Context(), email); err != nil || inUse {
		return false
	}
	a := d.Auth
	ip := a.ClientIP(r)
	if err := a.CheckSignupCode(r.Context(), email, code); err != nil {
		if !errors.Is(err, auth.ErrInvalidCode) {
			internalError(w, r, d, "verify sign-up code", err)
			return true
		}
		failedSignIn(r, d, config.MethodEmailCode, 0, email, "invalid_code", "login_failed")
		WriteError(w, http.StatusUnauthorized, CodeInvalidCode, "the code is wrong or has expired")
		return true
	}
	a.AttemptSucceeded(ip, email)
	u, err := d.Users.CreateFromEmail(r.Context(), users.EmailSignupInput{Email: email})
	if err != nil {
		if errors.Is(err, users.ErrEmailTaken) { // taken since the code was sent
			WriteError(w, http.StatusUnauthorized, CodeInvalidCode, "the code is wrong or has expired")
			return true
		}
		internalError(w, r, d, "email sign-up", err)
		return true
	}
	record(d, r, audit.Entry{
		UserID: u.ID, Category: audit.CatAuth, Action: "signup", TargetType: "user", TargetID: audit.ID(u.ID),
		Meta: map[string]any{"username": u.Username, "method": config.MethodEmailCode},
	})
	signInUser(w, r, d, u.ID, config.MethodEmailCode, email, nil)
	return true
}

// POST /api/v1/auth/email-code/verify {email, code}: signs in.
func handleVerifyEmailCode(d Deps) http.HandlerFunc {
	a := d.Auth
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !requireMethod(w, d, config.MethodEmailCode) {
			return
		}
		var req EmailCodeVerifyRequest
		if !decodeJSON(w, r, 4<<10, &req) {
			return
		}
		req.Email, req.Code = strings.TrimSpace(req.Email), strings.TrimSpace(req.Code)
		ip := a.ClientIP(r)
		if writeRateLimited(w, a.ReserveAttempt(ip, req.Email)) {
			failedSignIn(r, d, config.MethodEmailCode, 0, req.Email, "too_many_attempts", "login_rate_limited")
			return
		}
		u, err := a.UserByVerifiedEmail(r.Context(), req.Email)
		if errors.Is(err, auth.ErrInvalidCredentials) && signupByCode(w, r, d, req.Email, req.Code) {
			return
		}
		var email string
		if err == nil {
			email, err = a.CheckCode(r.Context(), u.ID, auth.PurposeLoginCode, req.Code)
		}
		if err != nil {
			if !errors.Is(err, auth.ErrInvalidCredentials) && !errors.Is(err, auth.ErrInvalidCode) {
				internalError(w, r, d, "verify email code", err)
				return
			}
			failedSignIn(r, d, config.MethodEmailCode, u.ID, req.Email, "invalid_code", "login_failed")
			WriteError(w, http.StatusUnauthorized, CodeInvalidCode, "the code is wrong or has expired")
			return
		}
		if !strings.EqualFold(email, u.Email) { // the address changed after the code was sent
			failedSignIn(r, d, config.MethodEmailCode, u.ID, req.Email, "email_changed", "login_failed")
			WriteError(w, http.StatusUnauthorized, CodeInvalidCode, "the code is wrong or has expired")
			return
		}
		a.AttemptSucceeded(ip, req.Email)
		signInUser(w, r, d, u.ID, config.MethodEmailCode, req.Email, nil)
	}
}

// signInUser creates the session of a user another method has verified.
func signInUser(w http.ResponseWriter, r *http.Request, d Deps, uid int64, method, key string, answer func(UserResponse) any) {
	res, err := d.Auth.SignIn(r.Context(), uid, method, d.Auth.ClientIP(r), r.UserAgent())
	switch {
	case errors.Is(err, auth.ErrUserDisabled):
		failedSignIn(r, d, method, uid, key, "account_disabled", "login_failed")
		WriteError(w, http.StatusForbidden, CodeAccountDisabled, "this account is disabled")
	case errors.Is(err, auth.ErrInvalidCredentials):
		WriteError(w, http.StatusUnauthorized, CodeInvalidCode, "the code is wrong or has expired")
	case err != nil:
		internalError(w, r, d, "sign in", err)
	default:
		finishSignIn(w, r, d, res, method, answer)
	}
}

// failedSignIn logs a failed attempt, attributed to the account when known.
func failedSignIn(r *http.Request, d Deps, method string, uid int64, key, reason, action string) {
	failedSignInMeta(r, d, method, uid, key, reason, action, nil)
}

// failedSignInMeta is failedSignIn with extra audit meta.
func failedSignInMeta(r *http.Request, d Deps, method string, uid int64, key, reason, action string, extra map[string]any) {
	e := audit.Entry{
		UserID: audit.Anonymous, Level: audit.Warn, Category: audit.CatAuth, Action: action,
		Meta: map[string]any{"method": method, "reason": reason},
	}
	if key != "" {
		e.Meta["email"] = key
	}
	if uid != 0 {
		e.UserID = uid
	}
	maps.Copy(e.Meta, extra)
	record(d, r, e)
}

// writeRateLimited answers 429 for a *auth.RateLimitedError; false = not limited.
func writeRateLimited(w http.ResponseWriter, err error) bool {
	var rl *auth.RateLimitedError
	if !errors.As(err, &rl) {
		return false
	}
	w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(rl.RetryAfter.Seconds()))))
	WriteError(w, http.StatusTooManyRequests, CodeTooManyRequests, "too many attempts, try again later")
	return true
}

// POST /api/v1/auth/magic-link {email}: mails a one-time sign-in link and
// binds it to this browser with a short-lived cookie.
func handleRequestMagicLink(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !requireMethod(w, d, config.MethodMagicLink) {
			return
		}
		req, uid, ok := requestTarget(w, r, d)
		if !ok {
			return
		}
		// The cookie is set whether or not the address exists.
		binding, _, err := auth.NewToken()
		if err != nil {
			internalError(w, r, d, "magic link binding", err)
			return
		}
		ttl := magicLinkTTL(d)
		//nolint:gosec // Secure follows BEDOCU_COOKIE_SECURE like the session cookie.
		http.SetCookie(w, &http.Cookie{
			Name: magicLinkCookie, Value: binding, Path: "/api/v1/auth/magic-link",
			MaxAge: int(ttl.Seconds()), HttpOnly: true, SameSite: http.SameSiteLaxMode,
			Secure: d.Auth.Options().CookieSecure,
		})
		if uid != 0 {
			token, err := d.Auth.IssueLink(r.Context(), uid, req.Email, auth.BrowserHash(binding), ttl)
			if err == nil {
				// The token travels in the fragment: never sent to a server,
				// so it stays out of access logs and Referer headers.
				m, err := mail.MagicLink(req.Email, prefs.DefaultBrandName, baseURL(d)+"/login/magic#"+token, ttl)
				sendMail(r, d, m, err)
			} else if !errors.Is(err, auth.ErrTooManyTokens) {
				d.Logger.ErrorContext(r.Context(), "issue magic link", "err", err)
			}
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// POST /api/v1/auth/magic-link/verify {token, confirm}: signs in when the
// link is opened in the browser that asked for it (or with confirm).
func handleVerifyMagicLink(d Deps) http.HandlerFunc {
	a := d.Auth
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !requireMethod(w, d, config.MethodMagicLink) {
			return
		}
		var req MagicLinkVerifyRequest
		if !decodeJSON(w, r, 4<<10, &req) {
			return
		}
		ip := a.ClientIP(r)
		// Keyed by IP only (the account is unknown until the token resolves).
		if writeRateLimited(w, a.ReserveAttempt(ip, "magic-link")) {
			failedSignIn(r, d, config.MethodMagicLink, 0, "", "too_many_attempts", "login_rate_limited")
			return
		}
		var browser []byte
		if c, err := r.Cookie(magicLinkCookie); err == nil {
			browser = auth.BrowserHash(c.Value)
		}
		res, err := a.UseLink(r.Context(), strings.TrimSpace(req.Token), browser, req.Confirm)
		if errors.Is(err, auth.ErrInvalidCode) {
			failedSignIn(r, d, config.MethodMagicLink, 0, "", "invalid_link", "login_failed")
			WriteError(w, http.StatusUnauthorized, CodeInvalidCode, "the link is invalid, used or expired")
			return
		}
		if err != nil {
			internalError(w, r, d, "verify magic link", err)
			return
		}
		if !res.SameBrowser && !req.Confirm {
			w.Header().Set("Cache-Control", "no-store")
			WriteJSON(w, http.StatusOK, MagicLinkVerifyResponse{ConfirmRequired: true})
			return
		}
		//nolint:gosec // Secure follows BEDOCU_COOKIE_SECURE like the session cookie.
		http.SetCookie(w, &http.Cookie{
			Name: magicLinkCookie, Path: "/api/v1/auth/magic-link", MaxAge: -1, HttpOnly: true,
			SameSite: http.SameSiteLaxMode, Secure: d.Auth.Options().CookieSecure,
		})
		signInUser(w, r, d, res.UserID, config.MethodMagicLink, res.Email, func(u UserResponse) any {
			return MagicLinkVerifyResponse{User: &u}
		})
	}
}

// POST /api/v1/me/email/verify: mails a code to the user's own address.
func handleSendEmailVerification(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFromContext(r.Context())
		switch {
		case !mailOn(d):
			WriteError(w, http.StatusServiceUnavailable, CodeMailUnavailable, "this server can't send mail")
			return
		case u.Email == "":
			WriteError(w, http.StatusBadRequest, CodeEmailMissing, "add an email to your profile first")
			return
		case u.EmailVerified:
			WriteError(w, http.StatusConflict, CodeEmailVerified, "your email is already verified")
			return
		}
		code, err := d.Auth.IssueCode(r.Context(), u.ID, auth.PurposeVerifyEmail, u.Email, codeTTL(d))
		if errors.Is(err, auth.ErrTooManyTokens) {
			WriteError(w, http.StatusTooManyRequests, CodeTooManyRequests, "too many codes requested, try again later")
			return
		}
		if err != nil {
			internalError(w, r, d, "issue verification code", err)
			return
		}
		m, err := mail.VerifyEmail(u.Email, prefs.DefaultBrandName, code, codeTTL(d))
		if err == nil {
			err = d.Mail.Send(m)
		}
		if err != nil {
			internalError(w, r, d, "send verification code", err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// POST /api/v1/me/email/verify/confirm {code}: marks the email verified.
func handleConfirmEmailVerification(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFromContext(r.Context())
		var req EmailVerifyConfirmRequest
		if !decodeJSON(w, r, 4<<10, &req) {
			return
		}
		ip := d.Auth.ClientIP(r)
		if writeRateLimited(w, d.Auth.ReserveAttempt(ip, "verify:"+u.Username)) {
			return
		}
		email, err := d.Auth.CheckCode(r.Context(), u.ID, auth.PurposeVerifyEmail, strings.TrimSpace(req.Code))
		ok := false
		if err == nil {
			ok, err = d.Auth.MarkEmailVerified(r.Context(), u.ID, email)
		}
		if err != nil && !errors.Is(err, auth.ErrInvalidCode) {
			internalError(w, r, d, "verify email", err)
			return
		}
		if !ok {
			WriteError(w, http.StatusBadRequest, CodeInvalidCode, "the code is wrong or has expired")
			return
		}
		d.Auth.AttemptSucceeded(ip, "verify:"+u.Username)
		record(d, r, audit.Entry{
			Category: audit.CatSettings, Action: "email_verified", TargetType: "user", TargetID: audit.ID(u.ID),
			Meta: map[string]any{"email": email},
		})
		res := *u
		res.EmailVerified = true
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, userResponse(&res))
	}
}
