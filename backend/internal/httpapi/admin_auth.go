package httpapi

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/config"
)

// Admin → Authentication (v5.0.0): a read-only view of the sign-in methods
// and mail as env configures them. Nothing here changes settings (decided
// 2026-12-13: env only); secrets are reported only as set or not set.

// AuthSetting is one env variable behind a method.
// Keep in sync with AdminAuthSetting in frontend/src/lib/api/types.ts.
type AuthSetting struct {
	Env    string `json:"env"`
	Value  string `json:"value"`  // "" = not set; secrets are "••••" when set
	Secret bool   `json:"secret"` // value hidden
}

// AdminAuthMethod is one sign-in method's state.
type AdminAuthMethod struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	// Enabled: listed in BEDOCU_AUTH_METHODS.
	Enabled bool `json:"enabled"`
	// Available: the login page offers it (enabled, implemented and its
	// dependencies, e.g. mail, work).
	Available bool `json:"available"`
	// Status: ok | off | not_implemented | error.
	Status   string        `json:"status"`
	Error    string        `json:"error,omitempty"`
	Settings []AuthSetting `json:"settings"`
}

// AdminAuthMail is the mail transport's state.
type AdminAuthMail struct {
	// Mode: off | smtp | dev.
	Mode     string        `json:"mode"`
	Status   string        `json:"status"` // ok | off | error
	Error    string        `json:"error,omitempty"`
	Settings []AuthSetting `json:"settings"`
}

// AdminAuthResponse is GET /api/v1/admin/auth.
type AdminAuthResponse struct {
	Methods []AdminAuthMethod `json:"methods"`
	Mail    AdminAuthMail     `json:"mail"`
	// Signup: visitors may create an account (BEDOCU_AUTH_SIGNUP), through
	// the /signup form (password), an email code or an SSO provider.
	Signup         bool     `json:"signup"`
	AllowedDomains []string `json:"allowed_domains"`
	CodeTTLSeconds int64    `json:"code_ttl_seconds"`
	LinkTTLSeconds int64    `json:"link_ttl_seconds"`
	// TOTPAvailable: users can turn on TOTP (BEDOCU_SECRET_KEY is set).
	TOTPAvailable bool `json:"totp_available"`
	// Overview counts the active accounts by what they can sign in with.
	Overview AdminAuthOverview `json:"overview"`
}

// mailCheckTimeout bounds the SMTP check of the status page.
const mailCheckTimeout = 10 * time.Second

func registerAdminAuthRoutes(api *http.ServeMux, d Deps) {
	api.Handle("GET /api/v1/admin/auth", auth.RequireAdmin(handleAdminAuth(d)))
	api.Handle("POST /api/v1/admin/auth/mail/test", auth.RequireAdmin(handleAdminMailTest(d)))
	registerAdminSSORoutes(api, d)
}

func plain(env, v string) AuthSetting { return AuthSetting{Env: env, Value: v} }

func secret(env, v string) AuthSetting {
	s := AuthSetting{Env: env, Secret: true}
	if v != "" {
		s.Value = "••••"
	}
	return s
}

// GET /api/v1/admin/auth
func handleAdminAuth(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfg := config.Default()
		if d.Config != nil {
			cfg = *d.Config
		}
		a, m := cfg.Auth, cfg.Mail
		base := cfg.Server.BaseURL

		res := AdminAuthResponse{
			Signup: signupEnabled(d), AllowedDomains: a.AllowedDomains,
			CodeTTLSeconds: int64(a.CodeTTL.Seconds()), LinkTTLSeconds: int64(a.MagicLinkTTL.Seconds()),
			TOTPAvailable: d.TOTP.Available(),
		}
		if res.AllowedDomains == nil {
			res.AllowedDomains = []string{}
		}

		// Mail.
		res.Mail = AdminAuthMail{Mode: "off", Status: "off", Settings: []AuthSetting{
			plain("BEDOCU_SMTP_HOST", m.Host), plain("BEDOCU_SMTP_PORT", strconv.Itoa(m.Port)),
			plain("BEDOCU_SMTP_USER", m.User), secret("BEDOCU_SMTP_PASSWORD", m.Password),
			plain("BEDOCU_SMTP_FROM", m.From), plain("BEDOCU_SMTP_TLS", m.TLS),
			plain("BEDOCU_MAIL_DEV", strconv.FormatBool(m.Dev)),
		}}
		switch {
		case m.Dev:
			res.Mail.Mode, res.Mail.Status = "dev", "ok"
		case m.Host != "":
			res.Mail.Mode, res.Mail.Status = "smtp", "ok"
			if d.Mail != nil {
				ctx, cancel := context.WithTimeout(r.Context(), mailCheckTimeout)
				err := d.Mail.Check(ctx)
				cancel()
				if err != nil {
					res.Mail.Status, res.Mail.Error = "error", err.Error()
				}
			}
		}

		settings := map[string][]AuthSetting{
			config.MethodEmailCode: {plain("BEDOCU_AUTH_CODE_TTL", a.CodeTTL.String())},
			config.MethodMagicLink: {plain("BEDOCU_AUTH_MAGIC_LINK_TTL", a.MagicLinkTTL.String())},
			config.MethodPasskey:   {plain("BEDOCU_WEBAUTHN_RP_NAME", a.WebAuthnRPName), plain("BEDOCU_BASE_URL", base)},
		}
		for _, id := range config.AuthMethods {
			label := methodLabels[id]
			mt := AdminAuthMethod{
				ID: id, Label: label, Enabled: slices.Contains(a.Methods, id),
				Available: methodAvailable(d, id), Settings: settings[id],
			}
			if mt.Settings == nil {
				mt.Settings = []AuthSetting{}
			}
			switch {
			case !mt.Enabled:
				mt.Status = "off"
			case !slices.Contains(implementedMethods, id):
				mt.Status = "not_implemented"
			case id == config.MethodPasskey && !mt.Available:
				mt.Status, mt.Error = "error", "not configured (check BEDOCU_BASE_URL)"
			case !mt.Available:
				mt.Status, mt.Error = "error", "needs mail (BEDOCU_SMTP_HOST or BEDOCU_MAIL_DEV)"
			case (id == config.MethodEmailCode || id == config.MethodMagicLink) && res.Mail.Status == "error":
				mt.Status, mt.Error = "error", "the mail server check failed"
			default:
				mt.Status = "ok"
			}
			res.Methods = append(res.Methods, mt)
		}
		ov, err := authOverview(r.Context(), d)
		if err != nil {
			internalError(w, r, d, "auth overview", err)
			return
		}
		res.Overview = ov
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, res)
	}
}
