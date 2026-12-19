package auth

import (
	"context"
	"errors"
	"net/http"
)

type ctxKey struct{}

// WithUser returns a context carrying u.
func WithUser(ctx context.Context, u *User) context.Context {
	return context.WithValue(ctx, ctxKey{}, u)
}

// UserFromContext returns the authenticated user, or nil.
func UserFromContext(ctx context.Context) *User {
	u, _ := ctx.Value(ctxKey{}).(*User)
	return u
}

// IsAdmin reports whether the request's user is an admin.
func IsAdmin(ctx context.Context) bool {
	return UserFromContext(ctx).IsAdmin()
}

// LoadSession returns middleware that resolves the session cookie and, if it
// is a live session, attaches the user to the request context. Requests
// without a valid session pass through without a user; a dead session's
// cookie is cleared.
func (s *Service) LoadSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := tokenFromRequest(r)
		if token == "" {
			next.ServeHTTP(w, r)
			return
		}
		u, err := s.Authenticate(r.Context(), token)
		switch {
		case err == nil:
			r = r.WithContext(WithUser(r.Context(), u))
		case errors.Is(err, ErrNoSession):
			ClearSessionCookie(w, s.opts.CookieSecure)
		default:
			s.logger.ErrorContext(r.Context(), "authenticate", "err", err)
			writeError(w, http.StatusInternalServerError, "internal", "internal error")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RequireUser rejects requests without an authenticated user with 401.
func RequireUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if UserFromContext(r.Context()) == nil {
			writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RequireAdmin rejects non-admins with 403 (and anonymous requests with 401).
func RequireAdmin(next http.Handler) http.Handler {
	return RequireUser(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !IsAdmin(r.Context()) {
			writeError(w, http.StatusForbidden, "forbidden", "admin only")
			return
		}
		next.ServeHTTP(w, r)
	}))
}

// passwordChangeAllowed are the protected API routes a session that must
// change its password may still use (the session probe and logout live on
// the root mux and are never blocked).
var passwordChangeAllowed = map[string]bool{
	http.MethodGet + " /api/v1/me":          true,
	http.MethodPut + " /api/v1/me/password": true,
}

// RequirePasswordChanged answers 403 password_change_required for a user
// who must change their password (an admin's request, v6.0.0), except on
// GET /api/v1/me and PUT /api/v1/me/password.
func RequirePasswordChanged(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u := UserFromContext(r.Context()); u != nil && u.MustChangePassword &&
			!passwordChangeAllowed[r.Method+" "+r.URL.Path] {
			writeError(w, http.StatusForbidden, "password_change_required", "set a new password first")
			return
		}
		next.ServeHTTP(w, r)
	})
}
