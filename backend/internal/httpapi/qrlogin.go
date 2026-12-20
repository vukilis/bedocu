package httpapi

import (
	"errors"
	"net/http"
	"time"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/qrlogin"
	"github.com/vukilis/bedocu/internal/qrsvg"
)

// QR sign-in (decided 2026-12-17, v5.1.0): the login page starts a request
// and shows its URL as a QR code; a signed-in device scans it, sees who asks
// and approves or denies; the waiting browser polls and is signed in once.
// Requests live in memory (internal/qrlogin), bound to the browser by the
// HttpOnly cookie bedocu_qr. A QR sign-in never asks for TOTP: it was
// approved from a session that passed it.

// qrCookie carries the browser key (id.secret) of the browser's request.
const qrCookie = "bedocu_qr"

// qrCookiePath scopes the cookie to the start and poll routes.
const qrCookiePath = "/api/v1/auth/qr"

// qrStartsPerMin limits starts per IP (a login page restarts every TTL).
const qrStartsPerMin = 30

// qrPollsPerMin limits polls per IP: the client polls every 2 s (30 a
// minute), so this leaves room for a few tabs or browsers behind one NAT.
const qrPollsPerMin = 180

// QRStartResponse is POST /api/v1/auth/qr/start.
// Keep in sync with QRStart in frontend/src/lib/api/types.ts.
type QRStartResponse struct {
	URL       string `json:"url"`        // <BASE_URL>/qr/<id>, what the QR code holds
	QRSVG     string `json:"qr_svg"`     // the QR code as an SVG document
	ExpiresAt int64  `json:"expires_at"` // unix ms
}

// QRPollResponse is POST /api/v1/auth/qr/poll.
// Keep in sync with QRPoll in frontend/src/lib/api/types.ts.
type QRPollResponse struct {
	Status string        `json:"status"`         // pending|scanned|approved|denied|expired
	User   *UserResponse `json:"user,omitempty"` // the signed-in user, only with approved
}

// QRRequestResponse is GET /api/v1/auth/qr/{id}: who asks to be signed in.
// Keep in sync with QRRequest in frontend/src/lib/api/types.ts.
type QRRequestResponse struct {
	Browser   string `json:"browser"`
	OS        string `json:"os"`
	IP        string `json:"ip"`
	Location  string `json:"location"` // "" when unknown
	CreatedAt int64  `json:"created_at"`
	ExpiresAt int64  `json:"expires_at"`
}

func registerQRLoginRoutes(root, api *routeTable, d Deps) {
	csrf := auth.CSRF(d.Auth.Options().BaseURL)
	starts := newIPLimiter(qrStartsPerMin, time.Minute)
	polls := newIPLimiter(qrPollsPerMin, time.Minute)
	root.handle("POST /api/v1/auth/qr/start", ResAuth, Public, csrf(rateLimited(d, starts, handleQRStart(d))), sessionOnly())
	root.handle("POST /api/v1/auth/qr/poll", ResAuth, Public, csrf(rateLimited(d, polls, d.Auth.LoadSession(handleQRPoll(d)))), sessionOnly())
	api.handleFunc("GET /api/v1/auth/qr/{id}", ResAuth, Self, handleQRScan(d), sessionOnly())
	api.handleFunc("POST /api/v1/auth/qr/{id}/approve", ResAuth, Self, handleQRDecide(d, true), sessionOnly())
	api.handleFunc("POST /api/v1/auth/qr/{id}/deny", ResAuth, Self, handleQRDecide(d, false), sessionOnly())
}

func setQRCookie(w http.ResponseWriter, d Deps, key string) {
	//nolint:gosec // Secure follows BEDOCU_COOKIE_SECURE like the session cookie.
	http.SetCookie(w, &http.Cookie{
		Name: qrCookie, Value: key, Path: qrCookiePath,
		MaxAge: int(qrlogin.TTL.Seconds()), HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: d.Auth.Options().CookieSecure,
	})
}

func clearQRCookie(w http.ResponseWriter, d Deps) {
	//nolint:gosec // Secure follows BEDOCU_COOKIE_SECURE like the session cookie.
	http.SetCookie(w, &http.Cookie{
		Name: qrCookie, Value: "", Path: qrCookiePath, MaxAge: -1, HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: d.Auth.Options().CookieSecure,
	})
}

func qrKey(r *http.Request) string {
	if c, err := r.Cookie(qrCookie); err == nil {
		return c.Value
	}
	return ""
}

// POST /api/v1/auth/qr/start: {url, qr_svg, expires_at} and the bedocu_qr
// cookie; the browser's earlier request is dropped.
func handleQRStart(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !requireMethod(w, d, config.MethodQR) {
			return
		}
		if old := qrKey(r); old != "" {
			d.QRLogin.Cancel(old)
		}
		ip := d.Auth.ClientIP(r)
		ua := r.UserAgent()
		if len(ua) > 512 {
			ua = ua[:512]
		}
		parsed := auth.ParseUserAgent(ua)
		info := qrlogin.Info{Browser: parsed.Browser, OS: parsed.OS}
		if ip.IsValid() {
			info.IP = ip.String()
			if loc := d.Auth.Locate(ip); loc != auth.UnknownLocation {
				info.Location = loc
			}
		}
		req, key, err := d.QRLogin.Start(info)
		if errors.Is(err, qrlogin.ErrBusy) {
			WriteError(w, http.StatusTooManyRequests, CodeTooManyRequests, "too many requests, try again later")
			return
		}
		if err != nil {
			internalError(w, r, d, "start qr sign-in", err)
			return
		}
		url := baseURL(d) + "/qr/" + req.ID
		svg, err := qrsvg.Encode(url)
		if err != nil {
			d.QRLogin.Cancel(key)
			internalError(w, r, d, "draw qr code", err)
			return
		}
		setQRCookie(w, d, key)
		WriteJSON(w, http.StatusOK, QRStartResponse{URL: url, QRSVG: svg, ExpiresAt: req.ExpiresAt.UnixMilli()})
	}
}

// POST /api/v1/auth/qr/poll: {status}; approved signs the browser in once
// and answers {status, user}.
func handleQRPoll(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !requireMethod(w, d, config.MethodQR) {
			return
		}
		req, st := d.QRLogin.Poll(qrKey(r))
		switch st {
		case qrlogin.StatusPending, qrlogin.StatusScanned:
			WriteJSON(w, http.StatusOK, QRPollResponse{Status: string(st)})
			return
		case qrlogin.StatusApproved:
		default: // denied, expired: the request is gone
			clearQRCookie(w, d)
			WriteJSON(w, http.StatusOK, QRPollResponse{Status: string(st)})
			return
		}
		clearQRCookie(w, d)
		res, err := d.Auth.SignIn(r.Context(), req.UserID, config.MethodQR, d.Auth.ClientIP(r), r.UserAgent())
		switch {
		case errors.Is(err, auth.ErrInvalidCredentials): // the approving account is gone
			WriteJSON(w, http.StatusOK, QRPollResponse{Status: string(qrlogin.StatusExpired)})
			return
		case errors.Is(err, auth.ErrUserDisabled):
			failedSignIn(r, d, config.MethodQR, req.UserID, "", "account_disabled", "login_failed")
			WriteError(w, http.StatusForbidden, CodeAccountDisabled, "this account is disabled")
			return
		case err != nil:
			internalError(w, r, d, "qr sign in", err)
			return
		}
		setSignedInMeta(w, r, d, res, config.MethodQR, map[string]any{"approved_by_session": req.SessionID})
		u := userResponse(res.User)
		WriteJSON(w, http.StatusOK, QRPollResponse{Status: string(qrlogin.StatusApproved), User: &u})
	}
}

// GET /api/v1/auth/qr/{id}: who asks to be signed in; marks it scanned.
func handleQRScan(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !requireMethod(w, d, config.MethodQR) {
			return
		}
		req, err := d.QRLogin.Scan(r.PathValue("id"))
		if err != nil {
			WriteError(w, http.StatusNotFound, CodeNotFound, "this sign-in request has expired or was used")
			return
		}
		WriteJSON(w, http.StatusOK, QRRequestResponse{
			Browser: req.Browser, OS: req.OS, IP: req.IP, Location: req.Location,
			CreatedAt: req.CreatedAt.UnixMilli(), ExpiresAt: req.ExpiresAt.UnixMilli(),
		})
	}
}

// POST /api/v1/auth/qr/{id}/approve and .../deny: 204.
func handleQRDecide(d Deps, approve bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !requireMethod(w, d, config.MethodQR) {
			return
		}
		u := auth.UserFromContext(r.Context())
		var (
			req    qrlogin.Request
			err    error
			action = "qr_deny"
		)
		if approve {
			action = "qr_approve"
			req, err = d.QRLogin.Approve(r.PathValue("id"), u.ID, u.SessionID)
		} else {
			req, err = d.QRLogin.Deny(r.PathValue("id"))
		}
		if err != nil {
			WriteError(w, http.StatusNotFound, CodeNotFound, "this sign-in request has expired or was used")
			return
		}
		record(d, r, audit.Entry{
			Category: audit.CatAuth, Action: action, TargetType: "session", TargetID: audit.ID(u.SessionID),
			Meta: map[string]any{"browser": req.Browser, "os": req.OS, "request_ip": req.IP, "location": req.Location},
		})
		w.WriteHeader(http.StatusNoContent)
	}
}
