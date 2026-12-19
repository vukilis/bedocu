package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/mail"
	"github.com/vukilis/bedocu/internal/ssoproviders"
)

// Admin → Authentication checks (v6.0.0): a connection test per SSO
// provider, a test mail to the calling admin, per-provider identity counts
// and an overview of who can sign in with what.

// Error codes of the mail test.
const (
	CodeNoEmail    = "no_email"    // 400: the calling admin's account has no email address
	CodeMailFailed = "mail_failed" // 502: the SMTP server refused or could not be reached
)

// maxWithoutMethod caps the accounts the overview names.
const maxWithoutMethod = 50

// AdminAuthOverview counts active accounts by their sign-in options.
// Keep in sync with AdminAuthOverview in frontend/src/lib/api/types.ts.
type AdminAuthOverview struct {
	Users          int64 `json:"users"`  // active accounts
	Admins         int64 `json:"admins"` // active admins
	UsersWithTOTP  int64 `json:"users_with_totp"`
	AdminsWithTOTP int64 `json:"admins_with_totp"`
	// UsersWithoutMethod: active accounts none of the methods the login
	// page offers works for (same rules as the admin lockout check: a
	// password, a verified email for an email method, a passkey, an
	// identity of an available SSO provider; QR never counts).
	UsersWithoutMethod int64 `json:"users_without_method"`
	// WithoutMethod names the first of them (at most 50, by id).
	WithoutMethod []UserRef `json:"without_method"`
}

// authOverview computes AdminAuthOverview from what the login page offers.
func authOverview(ctx context.Context, d Deps) (AdminAuthOverview, error) {
	ov := AdminAuthOverview{WithoutMethod: []UserRef{}}
	if d.DB == nil {
		return ov, nil
	}
	password, email, passkey := false, false, false
	providers := map[string]bool{}
	for _, m := range availableMethods(d) {
		switch m.ID {
		case config.MethodPassword:
			password = true
		case config.MethodEmailCode, config.MethodMagicLink:
			email = true
		case config.MethodPasskey:
			passkey = true
		default:
			if strings.HasPrefix(m.ID, ssoproviders.KeyPrefix) {
				providers[m.ID] = true
			}
		}
	}
	facts, err := d.DB.Read.ListActiveUserSignInFacts(ctx)
	if err != nil {
		return ov, err
	}
	linked := map[int64]bool{}
	if len(providers) > 0 {
		ids, err := d.DB.Read.ListIdentityProviderUsers(ctx)
		if err != nil {
			return ov, err
		}
		for _, i := range ids {
			if providers[i.Provider] {
				linked[i.UserID] = true
			}
		}
	}
	for _, f := range facts {
		ov.Users++
		admin := f.IsAdmin == 1
		if admin {
			ov.Admins++
		}
		if f.HasTotp == 1 {
			ov.UsersWithTOTP++
			if admin {
				ov.AdminsWithTOTP++
			}
		}
		usable := (password && f.HasPassword == 1) || (email && f.HasVerifiedEmail == 1) ||
			(passkey && f.HasPasskey == 1) || linked[f.ID]
		if !usable {
			ov.UsersWithoutMethod++
			if len(ov.WithoutMethod) < maxWithoutMethod {
				ov.WithoutMethod = append(ov.WithoutMethod, UserRef{ID: f.ID, Username: f.Username})
			}
		}
	}
	return ov, nil
}

// identityStats maps identity provider keys (sso:<id>) to their counts.
func identityStats(ctx context.Context, d Deps) (map[string]gen.ListIdentityStatsByProviderRow, error) {
	rows, err := d.DB.Read.ListIdentityStatsByProvider(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]gen.ListIdentityStatsByProviderRow, len(rows))
	for _, r := range rows {
		out[r.Provider] = r
	}
	return out, nil
}

func withIdentityStats(p AdminAuthProvider, stats map[string]gen.ListIdentityStatsByProviderRow) AdminAuthProvider {
	if s, ok := stats[ssoproviders.Key(p.ID)]; ok {
		p.IdentitiesCount = s.Identities
		if s.LastUsedAt > 0 {
			at := s.LastUsedAt
			p.LastUsedAt = &at
		}
	}
	return p
}

// ProviderTestResponse is POST /api/v1/admin/auth/providers/{id}/test.
// Keep in sync with ProviderTestResult in frontend/src/lib/api/types.ts.
type ProviderTestResponse struct {
	OK     bool                 `json:"ok"` // every check passed
	Checks []ssoproviders.Check `json:"checks"`
}

// POST /api/v1/admin/auth/providers/{id}/test: reachability of the
// endpoints, OIDC discovery (when an issuer is known) and the client
// credentials (a made-up code at the token endpoint). Works for disabled
// and env providers; never answers or logs the secret.
func handleTestProvider(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		p, err := d.SSO.Get(r.Context(), id)
		if err != nil {
			writeProviderError(w, r, d, err)
			return
		}
		checks, err := d.SSO.Test(r.Context(), id)
		if err != nil {
			writeProviderError(w, r, d, err)
			return
		}
		res := ProviderTestResponse{OK: true, Checks: checks}
		var failed []string
		for _, c := range checks {
			if !c.OK {
				res.OK = false
				failed = append(failed, c.Name)
			}
		}
		logAdmin(d, r, "auth_provider_test", "auth_provider", id, map[string]any{
			"name": p.Name, "template": p.Template, "ok": res.OK, "failed": failed,
		})
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, res)
	}
}

// MailTestResponse is POST /api/v1/admin/auth/mail/test.
type MailTestResponse struct {
	To  string `json:"to"`
	Dev bool   `json:"dev"` // BEDOCU_MAIL_DEV: written to the server log, not sent
}

// POST /api/v1/admin/auth/mail/test: sends a test mail to the calling
// admin's address and waits for the SMTP server's answer.
func handleAdminMailTest(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !mailOn(d) {
			WriteError(w, http.StatusConflict, CodeMailUnavailable, "mail is not configured (BEDOCU_SMTP_HOST or BEDOCU_MAIL_DEV)")
			return
		}
		u := auth.UserFromContext(r.Context())
		if u.Email == "" {
			WriteError(w, http.StatusBadRequest, CodeNoEmail, "your account has no email address: add one in Settings → Security")
			return
		}
		name := "bedocu"
		m := mail.Message{
			To:      u.Email,
			Subject: "Test email from " + name,
			Text: "This is a test email from " + name + ", sent from Admin → Authentication by " + u.Username + ".\n\n" +
				"Mail delivery works. You don't need to do anything.\n",
		}
		err := d.Mail.SendNow(r.Context(), m)
		dev := d.Config != nil && d.Config.Mail.Dev
		logAdmin(d, r, "mail_test", "user", u.ID, map[string]any{"ok": err == nil, "dev": dev})
		if err != nil {
			if errors.Is(err, mail.ErrInvalid) {
				WriteError(w, http.StatusBadRequest, CodeNoEmail, "your email address is not valid for mail: "+err.Error())
				return
			}
			d.Logger.WarnContext(r.Context(), "test mail", "err", err)
			WriteError(w, http.StatusBadGateway, CodeMailFailed, err.Error())
			return
		}
		WriteJSON(w, http.StatusOK, MailTestResponse{To: u.Email, Dev: dev})
	}
}
