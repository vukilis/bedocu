package httpapi

import (
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/events"
	"github.com/vukilis/bedocu/internal/sso"
	"github.com/vukilis/bedocu/internal/users"
)

// External sign-in (v5.0.0), shared by the SSO providers: /start stores
// the flow in a short-lived HttpOnly cookie and redirects to the provider;
// /callback resolves the account and always ends on
// /login/done?status=ok|error&error=<code>&popup=1&redirect=<path>.

const (
	extStateTTL    = 10 * time.Minute
	extStartsPerIP = 30 // per minute
	maxRedirectLen = 2048
)

// Error codes of /login/done.
const (
	ssoStateMismatch    = "state_mismatch"
	ssoEmailUnverified  = "email_unverified"
	ssoNoAccount        = "no_account"
	ssoDomainNotAllowed = "domain_not_allowed"
	ssoSignupBlocked    = CodeSignupBlocked // a sign-up blacklist rule matched
	ssoAccountDisabled  = "account_disabled"
	ssoIdentityTaken    = "identity_taken"
	ssoCancelled        = "cancelled"     // the user declined at the provider
	ssoNotSignedIn      = "not_signed_in" // link mode without a session
)

// extFlow is the state cookie's content.
type extFlow struct {
	State    string `json:"s"`
	Verifier string `json:"v"`
	Popup    bool   `json:"p,omitempty"`
	Redirect string `json:"r,omitempty"`
	LinkUser int64  `json:"l,omitempty"`
	Provider int64  `json:"pid,omitempty"` // SSO provider id
	Expires  int64  `json:"e"`
}

// extProvider is an external sign-in as account resolution and the audit
// log see it.
type extProvider struct {
	key         string         // user_identities.provider: sso:<id>
	method      string         // session and audit method: sso
	unavailable string         // error code when the provider fails
	meta        map[string]any // extra audit meta (sso: provider id and name)
	// groupSync: the provider maps its groups claim (field_groups set);
	// adminGroup is the claimed group that grants admin ("" = off).
	groupSync  bool
	adminGroup string
	name       string // provider name (audit meta of the group sync)
}

// safeRedirect keeps a same-origin path ("/docs/x?y"), else "".
func safeRedirect(s string) string {
	if s == "" || len(s) > maxRedirectLen || s[0] != '/' || strings.HasPrefix(s, "//") ||
		strings.ContainsAny(s, "\\") || strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil {
		return ""
	}
	return s
}

// loginDone redirects to the SPA's /login/done page.
func loginDone(w http.ResponseWriter, r *http.Request, errCode string, popup bool, redirect string) {
	q := url.Values{}
	if errCode == "" {
		q.Set("status", "ok")
	} else {
		q.Set("status", "error")
		q.Set("error", errCode)
	}
	if popup {
		q.Set("popup", "1")
	}
	if redirect != "" {
		q.Set("redirect", redirect)
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, "/login/done?"+q.Encode(), http.StatusSeeOther)
}

func setFlowCookie(w http.ResponseWriter, d Deps, name, path, value string, maxAge int) {
	//nolint:gosec // Secure follows BEDOCU_COOKIE_SECURE like the session cookie.
	http.SetCookie(w, &http.Cookie{
		Name: name, Value: value, Path: path, MaxAge: maxAge,
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: d.Auth.Options().CookieSecure,
	})
}

// startRedirect stores the flow in its cookie and redirects to the
// provider.
func startRedirect(w http.ResponseWriter, r *http.Request, d Deps, cookie, path string, flow extFlow, target string) {
	raw, err := json.Marshal(flow)
	if err != nil {
		internalError(w, r, d, "sign-in state", err)
		return
	}
	setFlowCookie(w, d, cookie, path, base64.RawURLEncoding.EncodeToString(raw), int(extStateTTL.Seconds()))
	w.Header().Set("Cache-Control", "no-store")
	//nolint:gosec // target is the provider's authorization URL (env or admin config), not user input.
	http.Redirect(w, r, target, http.StatusFound)
}

// readFlow decodes a state cookie; ok=false when missing, malformed or
// expired.
func readFlow(r *http.Request, d Deps, cookie string) (extFlow, bool) {
	c, err := r.Cookie(cookie)
	if err != nil {
		return extFlow{}, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(c.Value)
	var f extFlow
	if err != nil || json.Unmarshal(raw, &f) != nil || f.State == "" || f.Expires < d.Auth.Now().UnixMilli() {
		return extFlow{}, false
	}
	f.Redirect = safeRedirect(f.Redirect)
	return f, true
}

// checkCallback checks the callback's state against the flow cookie and the
// provider's error answer; false = it answered (redirect to /login/done).
func checkCallback(w http.ResponseWriter, r *http.Request, d Deps, x extProvider, flow extFlow, ok bool) bool {
	q := r.URL.Query()
	fail := func(code string) { loginDone(w, r, code, flow.Popup, flow.Redirect) }
	if !ok || subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(flow.State)) != 1 {
		failedExt(r, d, x, 0, "", ssoStateMismatch)
		fail(ssoStateMismatch)
		return false
	}
	if e := q.Get("error"); e != "" || q.Get("code") == "" {
		if e == "access_denied" {
			fail(ssoCancelled)
			return false
		}
		d.Logger.WarnContext(r.Context(), "external sign-in error", "provider", x.key, "error", e)
		fail(x.unavailable)
		return false
	}
	return true
}

// extFinish ends a callback whose claims the provider confirmed: links
// them (link mode) or resolves the account and signs it in.
func extFinish(w http.ResponseWriter, r *http.Request, d Deps, x extProvider, flow extFlow, c sso.Claims) {
	fail := func(code string) { loginDone(w, r, code, flow.Popup, flow.Redirect) }
	if flow.LinkUser != 0 {
		fail(extLink(r, d, x, flow, c))
		return
	}
	uid, code := extResolve(r, d, x, c)
	if code != "" {
		failedExt(r, d, x, uid, c.Email, code)
		fail(code)
		return
	}
	if !extSyncGroups(r, d, x, uid, c) {
		fail(x.unavailable)
		return
	}
	res, err := d.Auth.SignIn(r.Context(), uid, x.method, d.Auth.ClientIP(r), r.UserAgent())
	switch {
	case errors.Is(err, auth.ErrUserDisabled):
		failedExt(r, d, x, uid, c.Email, ssoAccountDisabled)
		fail(ssoAccountDisabled)
		return
	case err != nil:
		d.Logger.ErrorContext(r.Context(), "external sign-in", "provider", x.key, "err", err)
		fail(x.unavailable)
		return
	}
	setSignedInMeta(w, r, d, res, x.method, x.meta)
	loginDone(w, r, "", flow.Popup, flow.Redirect)
}

// extSyncGroups syncs the user's groups and admin role with the provider's
// groups claim (SSO group mapping, v5.1.0) before the session starts; a
// provider without field_groups or a claim missing from userinfo skips it.
// Logs auth/sso_group_sync when something changed; false = the sync failed.
func extSyncGroups(r *http.Request, d Deps, x extProvider, uid int64, c sso.Claims) bool {
	if !x.groupSync || !c.GroupsPresent || d.Roles == nil {
		return true
	}
	res, err := d.Roles.SyncSSOGroups(r.Context(), uid, x.key, c.Groups, x.adminGroup)
	if err != nil {
		d.Logger.ErrorContext(r.Context(), "sso group sync", "provider", x.key, "err", err)
		return false
	}
	if !res.Changed() {
		return true
	}
	added, removed := res.Added, res.Removed
	if added == nil {
		added = []string{}
	}
	if removed == nil {
		removed = []string{}
	}
	meta := map[string]any{"provider": x.name, "added": added, "removed": removed}
	if res.Admin != "" {
		meta["admin"] = res.Admin
	}
	maps.Copy(meta, x.meta)
	record(d, r, audit.Entry{
		UserID: uid, Category: audit.CatAuth, Action: audit.ActionSSOGroupSync, TargetType: "user", TargetID: audit.ID(uid),
		Meta: meta,
	})
	emit(d, r, events.Event{
		Type: events.AccessChanged, ActorID: uid, UserIDs: []int64{uid},
		Meta: map[string]any{"subject": "user", "subject_id": uid, "reason": "sso_group_sync"},
	})
	return true
}

// failedExt logs a failed external sign-in (auth/login_failed).
func failedExt(r *http.Request, d Deps, x extProvider, uid int64, email, reason string) {
	failedSignInMeta(r, d, x.method, uid, email, reason, "login_failed", x.meta)
}

// extLink links the external account to the signed-in user who started
// the flow; "" = done.
func extLink(r *http.Request, d Deps, x extProvider, flow extFlow, c sso.Claims) string {
	cur := auth.UserFromContext(r.Context())
	if cur == nil {
		return ssoNotSignedIn
	}
	if cur.ID != flow.LinkUser {
		return ssoStateMismatch
	}
	ident, found, err := d.Auth.IdentityBySubject(r.Context(), x.key, c.Subject)
	switch {
	case err != nil:
		d.Logger.ErrorContext(r.Context(), "external link", "provider", x.key, "err", err)
		return x.unavailable
	case found && ident.UserID == cur.ID:
		return "" // linked already
	case found:
		return ssoIdentityTaken
	}
	return linkExt(r, d, x, cur.ID, c)
}

// linkExt links the identity to uid and logs settings/identity_link.
func linkExt(r *http.Request, d Deps, x extProvider, uid int64, c sso.Claims) string {
	if err := d.Auth.LinkIdentity(r.Context(), uid, x.key, c.Subject, c.Email); err != nil {
		if errors.Is(err, auth.ErrIdentityTaken) {
			return ssoIdentityTaken
		}
		d.Logger.ErrorContext(r.Context(), "external link", "provider", x.key, "err", err)
		return x.unavailable
	}
	meta := map[string]any{"provider": x.key, "email": c.Email}
	maps.Copy(meta, x.meta)
	record(d, r, audit.Entry{
		UserID: uid, Category: audit.CatSettings, Action: "identity_link", TargetType: "user", TargetID: audit.ID(uid),
		Meta: meta,
	})
	return ""
}

// extResolve finds (or links, or creates) the account an external sign-in
// belongs to: a linked identity; else the active account with the same
// verified email (linked now); else a new account when sign-up is open.
// Returns the user id or an error code.
func extResolve(r *http.Request, d Deps, x extProvider, c sso.Claims) (int64, string) {
	ctx := r.Context()
	ident, found, err := d.Auth.IdentityBySubject(ctx, x.key, c.Subject)
	if err != nil {
		d.Logger.ErrorContext(ctx, "external identity", "provider", x.key, "err", err)
		return 0, x.unavailable
	}
	if found {
		d.Auth.TouchIdentity(ctx, ident.ID, c.Email)
		return ident.UserID, ""
	}
	if !c.EmailVerified || c.Email == "" {
		return 0, ssoEmailUnverified
	}
	u, err := d.Auth.UserByVerifiedEmail(ctx, c.Email)
	switch {
	case err == nil:
		if u.DisabledAt != nil {
			return u.ID, ssoAccountDisabled
		}
		if code := linkExt(r, d, x, u.ID, c); code != "" {
			return u.ID, code
		}
		return u.ID, ""
	case !errors.Is(err, auth.ErrInvalidCredentials):
		d.Logger.ErrorContext(ctx, "external email lookup", "provider", x.key, "err", err)
		return 0, x.unavailable
	}
	if !signupEnabled(d) {
		return 0, ssoNoAccount
	}
	if !domainAllowed(d, c.Email) {
		return 0, ssoDomainNotAllowed
	}
	if signupBlocked(r, d, x.key, c.Email, c.Username) {
		return 0, ssoSignupBlocked
	}
	nu, err := d.Users.CreateFromEmail(ctx, users.EmailSignupInput{
		Email: c.Email, DisplayName: c.Name,
		Identity: &users.IdentityInput{Provider: x.key, Subject: c.Subject, Email: c.Email},
	})
	var inv *users.InvalidError
	switch {
	case errors.Is(err, users.ErrEmailTaken), errors.As(err, &inv):
		// An account has the address unverified (or it isn't usable): it
		// signs in another way and verifies its email first.
		return 0, ssoNoAccount
	case errors.Is(err, auth.ErrIdentityTaken):
		return 0, ssoIdentityTaken
	case err != nil:
		d.Logger.ErrorContext(ctx, "external sign-up", "provider", x.key, "err", err)
		return 0, x.unavailable
	}
	meta := map[string]any{"username": nu.Username, "method": x.method}
	maps.Copy(meta, x.meta)
	record(d, r, audit.Entry{
		UserID: nu.ID, Category: audit.CatAuth, Action: "signup", TargetType: "user", TargetID: audit.ID(nu.ID),
		Meta: meta,
	})
	return nu.ID, ""
}
