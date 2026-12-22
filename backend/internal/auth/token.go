package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"time"
)

const tokenBytes = 32

// NewToken returns a new random session token (base64url, unpadded) and the
// SHA-256 hash of its raw bytes, which is what gets stored.
func NewToken() (token string, hash []byte, err error) {
	raw := make([]byte, tokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, fmt.Errorf("read token: %w", err)
	}
	sum := sha256.Sum256(raw)
	return base64.RawURLEncoding.EncodeToString(raw), sum[:], nil
}

// errBadToken is returned for malformed cookie values.
var errBadToken = errors.New("malformed session token")

// HashToken decodes a cookie token and returns its SHA-256 hash.
func HashToken(token string) ([]byte, error) {
	raw, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if err != nil || len(raw) != tokenBytes {
		return nil, errBadToken
	}
	sum := sha256.Sum256(raw)
	return sum[:], nil
}

// SetSessionCookie writes the session cookie. The cookie expires together
// with the session's absolute lifetime (expires, relative to now).
func SetSessionCookie(w http.ResponseWriter, token string, now, expires time.Time, secure bool) {
	//nolint:gosec // Secure follows BEDOCU_COOKIE_SECURE (plain-HTTP LAN setups need it off).
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    token,
		Path:     "/",
		Expires:  expires.UTC(),
		MaxAge:   max(int(expires.Sub(now).Seconds()), 1),
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
}

// ClearSessionCookie removes the session cookie from the browser.
func ClearSessionCookie(w http.ResponseWriter, secure bool) {
	//nolint:gosec // Secure follows BEDOCU_COOKIE_SECURE, as in SetSessionCookie.
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    "",
		Path:     "/",
		Expires:  time.Unix(0, 0),
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
}

// tokenFromRequest returns the session cookie value, or "".
func tokenFromRequest(r *http.Request) string {
	c, err := r.Cookie(CookieName)
	if err != nil {
		return ""
	}
	return c.Value
}

// SessionToken returns the request's session cookie value ("" without
// one), for long-lived requests that re-check their session (live events).
func SessionToken(r *http.Request) string { return tokenFromRequest(r) }
