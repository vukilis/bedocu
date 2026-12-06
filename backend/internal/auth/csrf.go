package auth

import (
	"net/http"
	"net/url"
	"strings"
)

// CSRFHeader / CSRFHeaderValue must be sent with every mutating request. A
// cross-site form cannot set custom headers, and a cross-site fetch with a
// custom header triggers a CORS preflight that we never approve.
const (
	CSRFHeader      = "X-Requested-With"
	CSRFHeaderValue = "bedocu"
)

// CSRF returns middleware that rejects mutating requests (POST, PUT, PATCH,
// DELETE) unless they carry X-Requested-With: bedocu and an Origin (or, if
// Origin is absent, a Referer) whose host matches the request Host or whose
// origin matches baseURL. Safe methods pass through.
func CSRF(baseURL string) func(http.Handler) http.Handler {
	base := baseOrigin(baseURL)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.Method {
			case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
				if !csrfOK(r, base) {
					writeError(w, http.StatusForbidden, "forbidden", "cross-site request rejected")
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

func csrfOK(r *http.Request, base string) bool {
	if r.Header.Get(CSRFHeader) != CSRFHeaderValue {
		return false
	}
	src := r.Header.Get("Origin")
	if src == "" || src == "null" {
		src = r.Header.Get("Referer")
	}
	if src == "" {
		return false
	}
	u, err := url.Parse(src)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	if strings.EqualFold(u.Host, r.Host) {
		return true
	}
	return base != "" && strings.ToLower(u.Scheme+"://"+u.Host) == base
}
