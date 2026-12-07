package httpapi

import "net/http"

// contentSecurityPolicy applies to every response (the SPA, the API, attachments).
//   - Scripts only from our origin: no inline scripts, no eval. The theme bootstrap
//     in index.html is an external file (/theme-init.js) for this reason, and
//     shiki uses its JavaScript regex engine, not Oniguruma WASM.
//   - Styles allow 'unsafe-inline': Monaco injects <style> elements and Radix
//     positions popovers with style attributes. CSS cannot run script.
//   - Images may come from any https: origin, so Markdown can embed external
//     images and badges; data:/blob: cover Monaco/inline icons and paste previews.
//   - Workers (Monaco's editor worker) are bundled same-origin files.
//   - frame-ancestors 'none' is the modern X-Frame-Options: DENY.
const contentSecurityPolicy = "default-src 'self'; " +
	"script-src 'self'; " +
	"style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data: blob: https:; " +
	"font-src 'self' data:; " +
	"connect-src 'self'; " +
	"worker-src 'self'; " +
	"manifest-src 'self'; " +
	"object-src 'none'; " +
	"base-uri 'self'; " +
	"form-action 'self'; " +
	"frame-ancestors 'none'"

// securityHeaders sets the baseline security headers on every response.
// Handlers may override them afterwards: the public share routes tighten
// Referrer-Policy to no-referrer.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Content-Type-Options", "nosniff")
		// Document paths (/docs/<category>/<note>) must not leak to external
		// sites through links in a note.
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=(), usb=()")
		next.ServeHTTP(w, r)
	})
}
