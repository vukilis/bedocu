package httpapi

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/ssoproviders"
)

// Sign-in methods: which ones the login page offers. They come only from
// BEDOCU_AUTH_METHODS (decided 2026-12-13); a method is offered once it is
// both enabled there and implemented (implementedMethods grows with v5.0.0).

// implementedMethods are the sign-in methods this build can serve.
var implementedMethods = []string{config.MethodPassword, config.MethodEmailCode, config.MethodMagicLink, config.MethodPasskey, config.MethodQR}

// AuthMethod is one sign-in method on the login page.
// Keep in sync with AuthMethod in frontend/src/lib/api/types.ts.
type AuthMethod struct {
	ID    string `json:"id"`    // password|email_code|magic_link|passkey|qr|sso:<id>
	Label string `json:"label"` // button label
	// Template of an SSO provider (github|gitlab|google|oidc|custom), for its icon.
	Template string `json:"template,omitempty"`
}

// AuthMethodsResponse is GET /api/v1/auth/methods. An empty list means no
// sign-in method is configured; the login page says so.
type AuthMethodsResponse struct {
	Methods []AuthMethod `json:"methods"`
	// AdminLockedOut: methods exist, but no active admin can use any of them
	// (no password, no verified email for an email method). The login page
	// warns; recovery is .env or bedocu reset-admin.
	AdminLockedOut bool `json:"admin_locked_out"`
	// Signup: the login page offers the /signup form ("Create an account":
	// BEDOCU_AUTH_SIGNUP and the password method). Sign-up by email code or
	// an SSO provider happens through those methods and needs no link.
	Signup bool `json:"signup"`
}

// methodLabels are the button labels of the env methods.
var methodLabels = map[string]string{
	config.MethodPassword:  "Password",
	config.MethodEmailCode: "Email code",
	config.MethodMagicLink: "Email link",
	config.MethodPasskey:   "Passkey",
	config.MethodQR:        "QR code",
}

// enabledMethods are the configured methods (password alone without a
// config, as in handler tests).
func enabledMethods(d Deps) []string {
	if d.Config == nil {
		return []string{config.MethodPassword}
	}
	return d.Config.Auth.Methods
}

// methodAvailable reports whether the login page may use method m.
func methodAvailable(d Deps, m string) bool {
	if strings.HasPrefix(m, ssoproviders.KeyPrefix) {
		return d.SSO != nil && d.SSO.UsableKey(context.Background(), m)
	}
	if !slices.Contains(enabledMethods(d), m) || !slices.Contains(implementedMethods, m) {
		return false
	}
	switch m {
	case config.MethodEmailCode, config.MethodMagicLink:
		return mailOn(d)
	case config.MethodPasskey:
		return d.Passkeys != nil
	case config.MethodQR:
		return d.QRLogin != nil
	}
	return true
}

// mailOn reports whether mail can be sent (SMTP or dev mode).
func mailOn(d Deps) bool { return d.Mail != nil && d.Mail.Enabled() }

// availableMethods lists the usable methods in login page order.
func availableMethods(d Deps) []AuthMethod {
	out := []AuthMethod{}
	for _, m := range enabledMethods(d) {
		if !methodAvailable(d, m) {
			continue
		}
		out = append(out, AuthMethod{ID: m, Label: methodLabels[m]})
	}
	// SSO providers need no BEDOCU_AUTH_METHODS entry; they follow the
	// env methods.
	if d.SSO != nil {
		for _, p := range d.SSO.Available(context.Background()) {
			out = append(out, AuthMethod{ID: p.Key(), Label: p.Name, Template: p.Template})
		}
	}
	return out
}

// registerAuthMethodRoutes registers the unauthenticated method list on the
// root mux (the login page needs it before anyone is signed in).
func registerAuthMethodRoutes(root *routeTable, d Deps) {
	lim := newIPLimiter(brandingPerMin, time.Minute)
	root.handle("GET /api/v1/auth/methods", ResAuth, Public, rateLimited(d, lim, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		methods := availableMethods(d)
		WriteJSON(w, http.StatusOK, AuthMethodsResponse{
			Methods: methods, AdminLockedOut: adminLockedOut(r.Context(), d, methods), Signup: signupOpen(d),
		})
	})), sessionOnly())
}

// adminLockedOut reports whether no active admin can sign in with methods:
// no password method, no admin with a verified email for an email method,
// no admin with a linked identity of an available provider, no admin with
// a passkey (passkey method available). QR sign-in never counts: it needs
// a device that is signed in already.
func adminLockedOut(ctx context.Context, d Deps, methods []AuthMethod) bool {
	if len(methods) == 0 || d.DB == nil {
		return false // the "no method" notice covers it
	}
	email, passkey := false, false
	var providers []string
	for _, m := range methods {
		switch m.ID {
		case config.MethodPassword:
			return false
		case config.MethodEmailCode, config.MethodMagicLink:
			email = true
		case config.MethodPasskey:
			passkey = true
		default:
			if strings.HasPrefix(m.ID, ssoproviders.KeyPrefix) {
				providers = append(providers, m.ID)
			}
		}
	}
	if email {
		n, err := d.DB.Read.CountActiveAdminsWithVerifiedEmail(ctx)
		if err != nil {
			d.Logger.ErrorContext(ctx, "count admins with verified email", "err", err)
			return false
		}
		if n > 0 {
			return false
		}
	}
	if passkey {
		n, err := d.DB.Read.CountActiveAdminsWithPasskey(ctx)
		if err != nil {
			d.Logger.ErrorContext(ctx, "count admins with passkey", "err", err)
			return false
		}
		if n > 0 {
			return false
		}
	}
	for _, p := range providers {
		n, err := d.DB.Read.CountActiveAdminsWithIdentity(ctx, p)
		if err != nil {
			d.Logger.ErrorContext(ctx, "count admins with identity", "err", err)
			return false
		}
		if n > 0 {
			return false
		}
	}
	return true
}
