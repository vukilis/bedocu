package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/qrsvg"
	"github.com/vukilis/bedocu/internal/totp"
	"github.com/vukilis/bedocu/internal/users"
)

// TOTP second factor (v5.1.0, decided 2026-12-17). Password, email code and
// magic link sign-ins of a user with TOTP on stop after the first factor:
// they answer {"totp_required": true} and set the HttpOnly cookie
// bedocu_mfa; POST /api/v1/auth/totp finishes the sign-in. Passkey, SSO,
// QR sign-in and sign-up never ask (they don't call signInFirstFactor).

// mfaCookie carries the id of the pending sign-in challenge.
const mfaCookie = "bedocu_mfa"

// TOTPStatusResponse is GET /api/v1/me/totp.
// Keep in sync with TotpStatus in frontend/src/lib/api/types.ts.
type TOTPStatusResponse struct {
	Enabled           bool   `json:"enabled"`
	EnabledAt         *int64 `json:"enabled_at"`
	RecoveryCodesLeft int64  `json:"recovery_codes_left"`
	// Available: BEDOCU_SECRET_KEY is set, so TOTP can be set up.
	Available bool `json:"available"`
}

// TOTPSetupResponse is POST /api/v1/me/totp/setup.
type TOTPSetupResponse struct {
	Secret string `json:"secret"`
	URI    string `json:"uri"`
	QRSVG  string `json:"qr_svg"`
}

// TOTPCodeRequest is the body of the TOTP endpoints that take a code;
// recovery_code is accepted where a recovery code may stand in.
type TOTPCodeRequest struct {
	Code         string `json:"code"`
	RecoveryCode string `json:"recovery_code"`
}

// RecoveryCodesResponse carries fresh recovery codes (shown once).
type RecoveryCodesResponse struct {
	RecoveryCodes []string `json:"recovery_codes"`
}

// TOTPRequiredResponse is the answer of a first factor that needs a TOTP
// code next.
type TOTPRequiredResponse struct {
	TOTPRequired bool `json:"totp_required"`
}

func registerTOTPRoutes(root, api *routeTable, d Deps) {
	if d.TOTP == nil {
		return
	}
	csrf := auth.CSRF(d.Auth.Options().BaseURL)
	root.handle("POST /api/v1/auth/totp", ResAuth, Public, csrf(d.Auth.LoadSession(handleTOTPSignIn(d))), sessionOnly())
	api.handleFunc("GET /api/v1/me/totp", ResMe, Self, handleTOTPStatus(d), sessionOnly())
	api.handleFunc("POST /api/v1/me/totp/setup", ResMe, Self, handleTOTPSetup(d), sessionOnly())
	api.handleFunc("POST /api/v1/me/totp/enable", ResMe, Self, handleTOTPEnable(d), sessionOnly())
	api.handleFunc("POST /api/v1/me/totp/disable", ResMe, Self, handleTOTPDisable(d), sessionOnly())
	api.handleFunc("POST /api/v1/me/totp/recovery-codes", ResMe, Self, handleTOTPRecoveryCodes(d), sessionOnly())
	api.handle("DELETE /api/v1/admin/users/{id}/totp", ResAdmin, Admin, handleAdminResetTOTP(d))
}

// totpLimitKey is the login-limiter key of a user's TOTP attempts: its own
// bucket, so a correct password (which clears the username's) doesn't
// reset the count of wrong codes.
func totpLimitKey(uid int64) string { return "totp:" + audit.ID(uid) }

// signInFirstFactor signs in a user whose first factor (password, email
// code, magic link) passed, unless the user has TOTP on: then it opens a
// challenge, sets the bedocu_mfa cookie and answers pending (nil:
// {"totp_required": true}). answer shapes the final sign-in answer like
// signInUser; key is the username or email the first factor named.
func signInFirstFactor(w http.ResponseWriter, r *http.Request, d Deps, uid int64, method, key string, answer func(UserResponse) any, pending any) {
	on, err := d.TOTP.Enabled(r.Context(), uid)
	if err != nil {
		internalError(w, r, d, "totp status", err)
		return
	}
	if !on {
		auditKey := key
		if method == config.MethodPassword {
			auditKey = "" // signInUser logs the key as an email
		}
		signInUser(w, r, d, uid, method, auditKey, answer)
		return
	}
	id, err := d.TOTP.Challenges.Put(totp.Challenge{UserID: uid, Method: method, Key: key, Data: answer})
	if errors.Is(err, totp.ErrBusy) {
		WriteError(w, http.StatusTooManyRequests, CodeTooManyRequests, "too many pending sign-ins, try again later")
		return
	}
	if err != nil {
		internalError(w, r, d, "totp challenge", err)
		return
	}
	setMFACookie(w, d, id, int(totp.ChallengeTTL.Seconds()))
	if pending == nil {
		pending = TOTPRequiredResponse{TOTPRequired: true}
	}
	w.Header().Set("Cache-Control", "no-store")
	WriteJSON(w, http.StatusOK, pending)
}

func setMFACookie(w http.ResponseWriter, d Deps, value string, maxAge int) {
	//nolint:gosec // Secure follows BEDOCU_COOKIE_SECURE like the session cookie.
	http.SetCookie(w, &http.Cookie{
		Name: mfaCookie, Value: value, Path: "/api/v1/auth", MaxAge: maxAge,
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: d.Auth.Options().CookieSecure,
	})
}

// challengeKeyMeta is the audit meta naming what the first factor used.
func challengeKeyMeta(ch totp.Challenge) map[string]any {
	if ch.Key == "" {
		return nil
	}
	if ch.Method == config.MethodPassword {
		return map[string]any{"username": ch.Key}
	}
	return map[string]any{"email": ch.Key}
}

// POST /api/v1/auth/totp {code} | {recovery_code}: the second step of a
// sign-in; answers what the first factor would have answered.
func handleTOTPSignIn(d Deps) http.HandlerFunc {
	a := d.Auth
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		var req TOTPCodeRequest
		if !decodeJSON(w, r, 4<<10, &req) {
			return
		}
		req.Code, req.RecoveryCode = strings.TrimSpace(req.Code), strings.TrimSpace(req.RecoveryCode)
		if req.Code == "" && req.RecoveryCode == "" {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "code or recovery_code is required")
			return
		}
		var id string
		if c, err := r.Cookie(mfaCookie); err == nil {
			id = c.Value
		}
		ch, ok := d.TOTP.Challenges.Get(id)
		if !ok {
			setMFACookie(w, d, "", -1)
			WriteError(w, http.StatusUnauthorized, CodeMFAExpired, "the sign-in has expired, start over")
			return
		}
		ip := a.ClientIP(r)
		if writeRateLimited(w, a.ReserveAttempt(ip, totpLimitKey(ch.UserID))) {
			failedSignInMeta(r, d, ch.Method, ch.UserID, "", "too_many_attempts", "login_rate_limited", challengeKeyMeta(ch))
			return
		}
		kind, err := d.TOTP.Verify(r.Context(), ch.UserID, req.Code, req.RecoveryCode)
		switch {
		case errors.Is(err, totp.ErrInvalidCode):
			failedSignInMeta(r, d, ch.Method, ch.UserID, "", "invalid_totp", "login_failed", challengeKeyMeta(ch))
			if !d.TOTP.Challenges.Fail(id) {
				setMFACookie(w, d, "", -1)
			}
			WriteError(w, http.StatusUnauthorized, CodeInvalidCode, "the code is wrong or was used already")
			return
		case errors.Is(err, totp.ErrNotSetUp):
			// TOTP was turned off meanwhile: the first factor is enough.
			kind = ""
		case err != nil:
			internalError(w, r, d, "verify totp", err)
			return
		}
		if !d.TOTP.Challenges.Take(id) {
			setMFACookie(w, d, "", -1)
			WriteError(w, http.StatusUnauthorized, CodeMFAExpired, "the sign-in has expired, start over")
			return
		}
		setMFACookie(w, d, "", -1)
		a.AttemptSucceeded(ip, totpLimitKey(ch.UserID))
		res, err := a.SignIn(r.Context(), ch.UserID, ch.Method, ip, r.UserAgent())
		switch {
		case errors.Is(err, auth.ErrUserDisabled):
			failedSignInMeta(r, d, ch.Method, ch.UserID, "", "account_disabled", "login_failed", challengeKeyMeta(ch))
			WriteError(w, http.StatusForbidden, CodeAccountDisabled, "this account is disabled")
			return
		case errors.Is(err, auth.ErrInvalidCredentials):
			WriteError(w, http.StatusUnauthorized, CodeMFAExpired, "the sign-in has expired, start over")
			return
		case err != nil:
			internalError(w, r, d, "sign in", err)
			return
		}
		var extra map[string]any
		if kind != "" {
			extra = map[string]any{"mfa": kind}
		}
		setSignedInMeta(w, r, d, res, ch.Method, extra)
		u := userResponse(res.User)
		if answer, ok := ch.Data.(func(UserResponse) any); ok && answer != nil {
			WriteJSON(w, http.StatusOK, answer(u))
			return
		}
		WriteJSON(w, http.StatusOK, u)
	}
}

// GET /api/v1/me/totp
func handleTOTPStatus(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFromContext(r.Context())
		st, err := d.TOTP.Status(r.Context(), u.ID)
		if err != nil {
			internalError(w, r, d, "totp status", err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, TOTPStatusResponse{
			Enabled: st.Enabled, EnabledAt: st.EnabledAt, RecoveryCodesLeft: st.RecoveryCodesLeft,
			Available: d.TOTP.Available(),
		})
	}
}

// POST /api/v1/me/totp/setup: a new secret to scan (replaces an
// unconfirmed one).
func handleTOTPSetup(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		u := auth.UserFromContext(r.Context())
		secret, uri, err := d.TOTP.Setup(r.Context(), u.ID, u.Username)
		switch {
		case errors.Is(err, totp.ErrSecretKeyMissing):
			WriteError(w, http.StatusConflict, CodeSecretKeyMissing, "set BEDOCU_SECRET_KEY to use authenticator apps")
			return
		case errors.Is(err, totp.ErrEnabled):
			WriteError(w, http.StatusConflict, CodeTOTPEnabled, "two-factor authentication is already on")
			return
		case err != nil:
			internalError(w, r, d, "totp setup", err)
			return
		}
		svg, err := qrsvg.Encode(uri)
		if err != nil {
			internalError(w, r, d, "totp qr", err)
			return
		}
		WriteJSON(w, http.StatusOK, TOTPSetupResponse{Secret: secret, URI: uri, QRSVG: svg})
	}
}

// POST /api/v1/me/totp/enable {code}: confirms the setup.
func handleTOTPEnable(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		u := auth.UserFromContext(r.Context())
		var req TOTPCodeRequest
		if !decodeJSON(w, r, 4<<10, &req) {
			return
		}
		ip := d.Auth.ClientIP(r)
		if writeRateLimited(w, d.Auth.ReserveAttempt(ip, totpLimitKey(u.ID))) {
			return
		}
		codes, err := d.TOTP.Enable(r.Context(), u.ID, req.Code)
		switch {
		case errors.Is(err, totp.ErrNotSetUp):
			WriteError(w, http.StatusConflict, CodeTOTPNotSetUp, "start the setup first")
			return
		case errors.Is(err, totp.ErrInvalidCode):
			WriteError(w, http.StatusBadRequest, CodeInvalidCode, "the code is wrong, check the time on your device")
			return
		case err != nil:
			internalError(w, r, d, "totp enable", err)
			return
		}
		d.Auth.AttemptSucceeded(ip, totpLimitKey(u.ID))
		record(d, r, audit.Entry{Category: audit.CatSettings, Action: "totp_enable", TargetType: "user", TargetID: audit.ID(u.ID)})
		WriteJSON(w, http.StatusOK, RecoveryCodesResponse{RecoveryCodes: codes})
	}
}

// checkOwnTOTP verifies a signed-in user's TOTP or recovery code before a
// change; false = the answer is written.
func checkOwnTOTP(w http.ResponseWriter, r *http.Request, d Deps, uid int64) (string, bool) {
	var req TOTPCodeRequest
	if !decodeJSON(w, r, 4<<10, &req) {
		return "", false
	}
	code, recovery := strings.TrimSpace(req.Code), strings.TrimSpace(req.RecoveryCode)
	if recovery == "" && len(strings.ReplaceAll(code, " ", "")) != totp.Digits {
		code, recovery = "", code // a recovery code typed into the code field
	}
	if code == "" && recovery == "" {
		WriteError(w, http.StatusBadRequest, CodeInvalidCode, "enter a code from your app or a recovery code")
		return "", false
	}
	ip := d.Auth.ClientIP(r)
	if writeRateLimited(w, d.Auth.ReserveAttempt(ip, totpLimitKey(uid))) {
		return "", false
	}
	kind, err := d.TOTP.Verify(r.Context(), uid, code, recovery)
	switch {
	case errors.Is(err, totp.ErrNotSetUp):
		WriteError(w, http.StatusConflict, CodeTOTPNotSetUp, "two-factor authentication is off")
		return "", false
	case errors.Is(err, totp.ErrInvalidCode):
		WriteError(w, http.StatusBadRequest, CodeInvalidCode, "the code is wrong or was used already")
		return "", false
	case err != nil:
		internalError(w, r, d, "verify totp", err)
		return "", false
	}
	d.Auth.AttemptSucceeded(ip, totpLimitKey(uid))
	return kind, true
}

// POST /api/v1/me/totp/disable {code}: turns TOTP off (a code from the
// app or a recovery code).
func handleTOTPDisable(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		u := auth.UserFromContext(r.Context())
		kind, ok := checkOwnTOTP(w, r, d, u.ID)
		if !ok {
			return
		}
		if _, err := d.TOTP.Disable(r.Context(), u.ID); err != nil {
			internalError(w, r, d, "totp disable", err)
			return
		}
		record(d, r, audit.Entry{
			Category: audit.CatSettings, Action: "totp_disable", TargetType: "user", TargetID: audit.ID(u.ID),
			Meta: map[string]any{"mfa": kind},
		})
		w.WriteHeader(http.StatusNoContent)
	}
}

// POST /api/v1/me/totp/recovery-codes {code}: replaces the recovery codes.
func handleTOTPRecoveryCodes(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		u := auth.UserFromContext(r.Context())
		kind, ok := checkOwnTOTP(w, r, d, u.ID)
		if !ok {
			return
		}
		codes, err := d.TOTP.RegenerateRecoveryCodes(r.Context(), u.ID)
		if errors.Is(err, totp.ErrNotSetUp) {
			WriteError(w, http.StatusConflict, CodeTOTPNotSetUp, "two-factor authentication is off")
			return
		}
		if err != nil {
			internalError(w, r, d, "regenerate recovery codes", err)
			return
		}
		record(d, r, audit.Entry{
			Category: audit.CatSettings, Action: "totp_recovery_regenerate", TargetType: "user", TargetID: audit.ID(u.ID),
			Meta: map[string]any{"mfa": kind},
		})
		WriteJSON(w, http.StatusOK, RecoveryCodesResponse{RecoveryCodes: codes})
	}
}

// DELETE /api/v1/admin/users/{id}/totp: turns a user's TOTP off (lost
// device and recovery codes).
func handleAdminResetTOTP(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		meta := map[string]any{}
		if d.Users != nil {
			u, err := d.Users.Get(r.Context(), id)
			if errors.Is(err, users.ErrNotFound) {
				WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
				return
			}
			if err != nil {
				internalError(w, r, d, "get user", err)
				return
			}
			meta["username"] = u.Username
		}
		was, err := d.TOTP.Disable(r.Context(), id)
		if err != nil {
			internalError(w, r, d, "reset totp", err)
			return
		}
		if was {
			logAdmin(d, r, "user_totp_reset", "user", id, meta)
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// totpEnabledSet is the set of users with TOTP on (nil without TOTP).
func totpEnabledSet(r *http.Request, d Deps) map[int64]bool {
	if d.TOTP == nil {
		return nil
	}
	set, err := d.TOTP.EnabledUserIDs(r.Context())
	if err != nil {
		d.Logger.WarnContext(r.Context(), "list totp users", "err", err)
		return nil
	}
	return set
}
