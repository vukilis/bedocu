package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/passkeys"
)

// Passkeys (WebAuthn, decided 2026-12-14, v5.0.0): registered in Settings →
// Security, used on the login page. Ceremony state lives in memory
// (internal/passkeys), keyed by the HttpOnly cookie bedocu_wa.

// passkeyCookie carries the key of the open passkey ceremony.
const passkeyCookie = "bedocu_wa"

// passkeyBodyLimit caps a credential answer (attestation objects are small;
// this leaves room for extensions).
const passkeyBodyLimit = 64 << 10

// passkeyStartsPerMin limits sign-in starts and finishes per IP.
const passkeyStartsPerMin = 30

// PasskeyResponse is one passkey of the signed-in user.
// Keep in sync with Passkey in frontend/src/lib/api/types.ts.
type PasskeyResponse struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	CreatedAt  int64  `json:"created_at"`
	LastUsedAt *int64 `json:"last_used_at"` // null = never used to sign in
	// BackedUp: the passkey is synced (WebAuthn backup state).
	BackedUp bool `json:"backed_up"`
}

// PasskeysResponse is GET /api/v1/me/passkeys.
type PasskeysResponse struct {
	Items []PasskeyResponse `json:"items"`
}

// PasskeyOptionsResponse is the answer of the start routes: options is the
// publicKey member of navigator.credentials.create() / .get() in its JSON
// form (binary fields base64url), as PublicKeyCredential.parse*OptionsFromJSON
// takes it.
type PasskeyOptionsResponse struct {
	Options any `json:"options"`
}

// PasskeyRegisterFinishRequest is POST /api/v1/me/passkeys/register/finish.
// Credential is the PublicKeyCredential's toJSON() (camelCase keys, so the
// body is decoded without key normalization).
type PasskeyRegisterFinishRequest struct {
	Name       string          `json:"name"`
	Credential json.RawMessage `json:"credential"`
}

// PasskeyLoginFinishRequest is POST /api/v1/auth/passkey/finish.
type PasskeyLoginFinishRequest struct {
	Credential json.RawMessage `json:"credential"`
}

// PasskeyRenameRequest is PATCH /api/v1/me/passkeys/{id}.
type PasskeyRenameRequest struct {
	Name string `json:"name"`
}

func registerPasskeyRoutes(root, api *routeTable, d Deps) {
	csrf := auth.CSRF(d.Auth.Options().BaseURL)
	lim := newIPLimiter(passkeyStartsPerMin, time.Minute)
	root.handle("POST /api/v1/auth/passkey/start", ResAuth, Public, csrf(rateLimited(d, lim, handlePasskeyLoginStart(d))), sessionOnly())
	root.handle("POST /api/v1/auth/passkey/finish", ResAuth, Public, csrf(rateLimited(d, lim, d.Auth.LoadSession(handlePasskeyLoginFinish(d)))), sessionOnly())
	api.handleFunc("POST /api/v1/me/passkeys/register/start", ResMe, Self, handlePasskeyRegisterStart(d), sessionOnly())
	api.handleFunc("POST /api/v1/me/passkeys/register/finish", ResMe, Self, handlePasskeyRegisterFinish(d), sessionOnly())
	api.handleFunc("GET /api/v1/me/passkeys", ResMe, Self, handleListPasskeys(d), sessionOnly())
	api.handleFunc("PATCH /api/v1/me/passkeys/{id}", ResMe, Self, handleRenamePasskey(d), sessionOnly())
	api.handleFunc("DELETE /api/v1/me/passkeys/{id}", ResMe, Self, handleDeletePasskey(d), sessionOnly())
}

func passkeyResponse(p gen.Passkey) PasskeyResponse {
	return PasskeyResponse{ID: p.ID, Name: p.Name, CreatedAt: p.CreatedAt, LastUsedAt: p.LastUsedAt, BackedUp: p.BackupState}
}

// setPasskeyCookie stores the ceremony key for the finish request.
func setPasskeyCookie(w http.ResponseWriter, d Deps, key string) {
	//nolint:gosec // Secure follows BEDOCU_COOKIE_SECURE like the session cookie.
	http.SetCookie(w, &http.Cookie{
		Name: passkeyCookie, Value: key, Path: "/api/v1/",
		MaxAge: int(passkeys.CeremonyTTL.Seconds()), HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: d.Auth.Options().CookieSecure,
	})
}

// takePasskeyCookie reads the ceremony key and clears the cookie (a
// ceremony is single use).
func takePasskeyCookie(w http.ResponseWriter, r *http.Request, d Deps) string {
	c, err := r.Cookie(passkeyCookie)
	if err != nil {
		return ""
	}
	//nolint:gosec // Secure follows BEDOCU_COOKIE_SECURE like the session cookie.
	http.SetCookie(w, &http.Cookie{
		Name: passkeyCookie, Value: "", Path: "/api/v1/", MaxAge: -1, HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: d.Auth.Options().CookieSecure,
	})
	return c.Value
}

// readPasskeyBody decodes a body that carries a WebAuthn credential with
// plain encoding/json: readJSONBody would snake_case the credential's
// camelCase keys (clientDataJSON, attestationObject, ...).
func readPasskeyBody(w http.ResponseWriter, r *http.Request, v any) bool {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, passkeyBodyLimit))
	if err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			WriteError(w, http.StatusRequestEntityTooLarge, CodeBadRequest, "request body too large")
			return false
		}
		WriteError(w, http.StatusBadRequest, CodeBadRequest, "invalid JSON body")
		return false
	}
	if err := json.Unmarshal(data, v); err != nil {
		WriteError(w, http.StatusBadRequest, CodeBadRequest, "invalid JSON body")
		return false
	}
	return true
}

// passkeyName trims a name and checks its length; "" stays "" (the default
// name applies on create).
func passkeyName(w http.ResponseWriter, name string) (string, bool) {
	name = strings.TrimSpace(name)
	if utf8.RuneCountInString(name) > passkeys.MaxNameLen || !utf8.ValidString(name) {
		WriteError(w, http.StatusBadRequest, CodeInvalidName, "the name must be 1 to 64 characters")
		return "", false
	}
	return name, true
}

// POST /api/v1/auth/passkey/start: {options} for a discoverable sign-in.
func handlePasskeyLoginStart(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !requireMethod(w, d, config.MethodPasskey) {
			return
		}
		opts, key, err := d.Passkeys.BeginLogin()
		if errors.Is(err, passkeys.ErrBusy) {
			WriteError(w, http.StatusTooManyRequests, CodeTooManyRequests, "too many requests, try again later")
			return
		}
		if err != nil {
			internalError(w, r, d, "begin passkey login", err)
			return
		}
		setPasskeyCookie(w, d, key)
		WriteJSON(w, http.StatusOK, PasskeyOptionsResponse{Options: opts})
	}
}

// POST /api/v1/auth/passkey/finish {credential}: signs in; answers the user
// like POST /auth/login.
func handlePasskeyLoginFinish(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !requireMethod(w, d, config.MethodPasskey) {
			return
		}
		key := takePasskeyCookie(w, r, d)
		var req PasskeyLoginFinishRequest
		if !readPasskeyBody(w, r, &req) {
			return
		}
		uid, _, err := d.Passkeys.FinishLogin(r.Context(), key, req.Credential)
		switch {
		case errors.Is(err, passkeys.ErrCeremony):
			failedSignIn(r, d, config.MethodPasskey, 0, "", "expired", "login_failed")
			WriteError(w, http.StatusUnauthorized, CodeInvalidPasskey, "the passkey request expired, try again")
			return
		case errors.Is(err, passkeys.ErrInvalid):
			d.Logger.InfoContext(r.Context(), "passkey sign-in rejected", "err", err)
			failedSignIn(r, d, config.MethodPasskey, uid, "", "invalid_passkey", "login_failed")
			WriteError(w, http.StatusUnauthorized, CodeInvalidPasskey, "the passkey could not be verified")
			return
		case err != nil:
			internalError(w, r, d, "finish passkey login", err)
			return
		}
		signInUser(w, r, d, uid, config.MethodPasskey, "", nil)
	}
}

// POST /api/v1/me/passkeys/register/start: {options} for adding a passkey.
func handlePasskeyRegisterStart(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !requireMethod(w, d, config.MethodPasskey) {
			return
		}
		u := auth.UserFromContext(r.Context())
		opts, key, err := d.Passkeys.BeginRegistration(r.Context(), u.ID)
		if errors.Is(err, passkeys.ErrBusy) {
			WriteError(w, http.StatusTooManyRequests, CodeTooManyRequests, "too many requests, try again later")
			return
		}
		if err != nil {
			internalError(w, r, d, "begin passkey registration", err)
			return
		}
		setPasskeyCookie(w, d, key)
		WriteJSON(w, http.StatusOK, PasskeyOptionsResponse{Options: opts})
	}
}

// POST /api/v1/me/passkeys/register/finish {name, credential}: 201 passkey.
func handlePasskeyRegisterFinish(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !requireMethod(w, d, config.MethodPasskey) {
			return
		}
		u := auth.UserFromContext(r.Context())
		key := takePasskeyCookie(w, r, d)
		var req PasskeyRegisterFinishRequest
		if !readPasskeyBody(w, r, &req) {
			return
		}
		name, ok := passkeyName(w, req.Name)
		if !ok {
			return
		}
		p, err := d.Passkeys.FinishRegistration(r.Context(), u.ID, key, name, req.Credential)
		switch {
		case errors.Is(err, passkeys.ErrCeremony):
			WriteError(w, http.StatusBadRequest, CodeInvalidPasskey, "the passkey request expired, try again")
			return
		case errors.Is(err, passkeys.ErrInvalid):
			d.Logger.InfoContext(r.Context(), "passkey registration rejected", "err", err)
			WriteError(w, http.StatusBadRequest, CodeInvalidPasskey, "the passkey could not be verified")
			return
		case errors.Is(err, passkeys.ErrTaken):
			WriteError(w, http.StatusConflict, CodePasskeyTaken, "this passkey is registered already")
			return
		case err != nil:
			internalError(w, r, d, "finish passkey registration", err)
			return
		}
		record(d, r, audit.Entry{
			Category: audit.CatSettings, Action: "passkey_add", TargetType: "user", TargetID: audit.ID(u.ID),
			Meta: map[string]any{"name": p.Name},
		})
		WriteJSON(w, http.StatusCreated, passkeyResponse(p))
	}
}

// GET /api/v1/me/passkeys: {items}, oldest first.
func handleListPasskeys(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		res := PasskeysResponse{Items: []PasskeyResponse{}}
		if d.Passkeys != nil {
			list, err := d.Passkeys.List(r.Context(), auth.UserFromContext(r.Context()).ID)
			if err != nil {
				internalError(w, r, d, "list passkeys", err)
				return
			}
			for _, p := range list {
				res.Items = append(res.Items, passkeyResponse(p))
			}
		}
		WriteJSON(w, http.StatusOK, res)
	}
}

// PATCH /api/v1/me/passkeys/{id} {name}
func handleRenamePasskey(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		var req PasskeyRenameRequest
		if !decodeJSON(w, r, 4<<10, &req) {
			return
		}
		name, ok := passkeyName(w, req.Name)
		if !ok {
			return
		}
		if name == "" {
			WriteError(w, http.StatusBadRequest, CodeInvalidName, "the name must be 1 to 64 characters")
			return
		}
		if d.Passkeys == nil {
			WriteError(w, http.StatusNotFound, CodeNotFound, "passkey not found")
			return
		}
		u := auth.UserFromContext(r.Context())
		p, old, err := d.Passkeys.Rename(r.Context(), u.ID, id, name)
		switch {
		case errors.Is(err, passkeys.ErrNotFound):
			WriteError(w, http.StatusNotFound, CodeNotFound, "passkey not found")
			return
		case err != nil:
			internalError(w, r, d, "rename passkey", err)
			return
		}
		if old != name {
			record(d, r, audit.Entry{
				Category: audit.CatSettings, Action: "passkey_rename", TargetType: "user", TargetID: audit.ID(u.ID),
				Meta: map[string]any{"name": name, "old_name": old},
			})
		}
		WriteJSON(w, http.StatusOK, passkeyResponse(p))
	}
}

// DELETE /api/v1/me/passkeys/{id}: 409 last_sign_in_method when it is the
// account's only way in.
func handleDeletePasskey(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		if d.Passkeys == nil {
			WriteError(w, http.StatusNotFound, CodeNotFound, "passkey not found")
			return
		}
		u := auth.UserFromContext(r.Context())
		removed, err := d.Passkeys.Delete(r.Context(), u.ID, id, func(acc gen.User, ids []gen.UserIdentity, left int64) bool {
			return canStillSignIn(d, acc, ids, left)
		})
		switch {
		case errors.Is(err, passkeys.ErrNotFound):
			WriteError(w, http.StatusNotFound, CodeNotFound, "passkey not found")
			return
		case errors.Is(err, passkeys.ErrLastSignInMethod):
			WriteError(w, http.StatusConflict, CodeLastSignInMethod, "this is the account's only way to sign in")
			return
		case err != nil:
			internalError(w, r, d, "delete passkey", err)
			return
		}
		record(d, r, audit.Entry{
			Category: audit.CatSettings, Action: "passkey_delete", TargetType: "user", TargetID: audit.ID(u.ID),
			Meta: map[string]any{"name": removed.Name},
		})
		w.WriteHeader(http.StatusNoContent)
	}
}
