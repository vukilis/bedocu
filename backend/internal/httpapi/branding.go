package httpapi

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/branding"
	"github.com/vukilis/bedocu/internal/prefs"
)

// Branding: the public branding of the login and public share pages (the
// built-in name and the config colour theme) and the users' personal logos.

// BrandingResponse is the public branding (GET /api/v1/branding).
// Keep in sync with Branding in frontend/src/lib/api/types.ts.
type BrandingResponse struct {
	Name            string `json:"name"`
	ColorTheme      string `json:"color_theme"`
	AccentColor     string `json:"accent_color" doc:"Empty = the theme's own"`
	AccentTextColor string `json:"accent_text_color" doc:"Empty = the theme's own"`
	Version         string `json:"version" doc:"Version of bedocu"`
}

// brandingPerMin is the per-IP rate limit of the public branding routes:
// every login page load and public share view asks them.
const brandingPerMin = 300

// registerBrandingRoutes registers the unauthenticated branding route on
// the root mux (like the session probe).
func registerBrandingRoutes(root *routeTable, d Deps) {
	lim := newIPLimiter(brandingPerMin, time.Minute)
	root.handle("GET /api/v1/branding", ResMeta, Public, rateLimited(d, lim, handleBranding(d)),
		doc("Get the name, colours and version", returns(BrandingResponse{})))
}

// registerUserLogoRoutes registers the personal logo routes.
func registerUserLogoRoutes(api *routeTable, d Deps) {
	api.handleFunc("POST /api/v1/me/logo", ResMe, Self, handleSetUserLogo(d),
		doc("Set your own logo", takesUpload("A PNG, JPEG, GIF or WebP image"), returns(prefs.Preferences{}), fails(CodeTooLarge, CodeUnsupportedType),
			detail("Only you see it. The answer has your preferences with the new `brand_logo_url`.")))
	api.handleFunc("DELETE /api/v1/me/logo", ResMe, Self, handleDeleteUserLogo(d),
		doc("Remove your own logo", returnsNothing()))
	api.handleFunc("GET /api/v1/me/logo", ResMe, Self, handleUserLogo(d),
		doc("Get your own logo", returnsFile("image/png"), cacheable(), fails(CodeNotFound), detail("404 when you have none.")))
}

// GET /api/v1/branding: no session needed.
func handleBranding(d Deps) http.HandlerFunc {
	b := BrandingResponse{Name: prefs.DefaultBrandName, Version: appVersion(d)}
	if d.Config != nil {
		b.ColorTheme = d.Config.Defaults.ColorTheme
	}
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		WriteJSON(w, http.StatusOK, b)
	}
}

// truncAudit caps a logged branding value at the description limit (280
// runes).
func truncAudit(s string) string {
	const n = prefs.MaxBrandDescriptionRunes
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

func writeLogoError(w http.ResponseWriter, r *http.Request, d Deps, err error) {
	var mbe *http.MaxBytesError
	switch {
	case errors.Is(err, branding.ErrTooLarge), errors.As(err, &mbe):
		WriteError(w, http.StatusRequestEntityTooLarge, CodeTooLarge,
			"the image is larger than "+strconv.FormatInt(d.Branding.MaxLogoBytes()>>10, 10)+" KB")
	case errors.Is(err, branding.ErrType):
		WriteError(w, http.StatusUnsupportedMediaType, CodeUnsupportedType, "use a PNG, JPEG, GIF or WebP image")
	case errors.Is(err, branding.ErrInvalidImage):
		WriteError(w, http.StatusBadRequest, CodeBadRequest, "the image can't be read or is too large in pixels")
	default:
		internalError(w, r, d, "user logo", err)
	}
}

// Personal branding (v4.0.0): every user may set their own logo, shown only
// to them; preferences answer it as brand_logo_url.

// POST /api/v1/me/logo: multipart/form-data with one "file" part (PNG,
// JPEG, GIF or WebP, at most uploads.max_logo_kb), stored as a PNG that
// fits 256×256. Answers the effective preferences.
func handleSetUserLogo(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cur := auth.UserFromContext(r.Context())
		r.Body = http.MaxBytesReader(w, r.Body, d.Branding.MaxLogoBytes()+64<<10)
		mr, err := r.MultipartReader()
		if err != nil {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "expected multipart/form-data with a file part")
			return
		}
		for {
			part, err := mr.NextPart()
			if errors.Is(err, io.EOF) {
				WriteError(w, http.StatusBadRequest, CodeBadRequest, "missing file part")
				return
			}
			if err != nil {
				writeLogoError(w, r, d, err)
				return
			}
			if part.FormName() != "file" {
				_ = part.Close()
				continue
			}
			err = d.Branding.SetUserLogo(r.Context(), cur.ID, part)
			_ = part.Close()
			if err != nil {
				writeLogoError(w, r, d, err)
				return
			}
			record(d, r, audit.Entry{Category: audit.CatSettings, Action: "brand_logo_update", TargetType: "user", TargetID: audit.ID(cur.ID)})
			p, err := d.Prefs.Get(r.Context(), cur.ID)
			if err != nil {
				internalError(w, r, d, "get preferences", err)
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			WriteJSON(w, http.StatusOK, p)
			return
		}
	}
}

// DELETE /api/v1/me/logo: back to the built-in logo (204, also when there
// was none).
func handleDeleteUserLogo(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cur := auth.UserFromContext(r.Context())
		err := d.Branding.DeleteUserLogo(r.Context(), cur.ID)
		switch {
		case err == nil:
			record(d, r, audit.Entry{Category: audit.CatSettings, Action: "brand_logo_delete", TargetType: "user", TargetID: audit.ID(cur.ID)})
		case errors.Is(err, branding.ErrNoLogo):
		default:
			internalError(w, r, d, "delete user logo", err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
	}
}

// GET /api/v1/me/logo?v=: the caller's own logo PNG (404 without one).
// Like avatars, private: cached for good only with the current ?v=.
func handleUserLogo(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cur := auth.UserFromContext(r.Context())
		ver, f, err := d.Branding.OpenUserLogo(r.Context(), cur.ID)
		if errors.Is(err, branding.ErrNoLogo) {
			WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
			return
		}
		if err != nil {
			internalError(w, r, d, "open user logo", err)
			return
		}
		defer func() { _ = f.Close() }()
		var mod time.Time
		if fi, err := f.Stat(); err == nil {
			mod = fi.ModTime()
		}
		h := w.Header()
		h.Set("Content-Type", "image/png")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
		if v := r.URL.Query().Get("v"); v != "" && v == ver {
			h.Set("Cache-Control", "private, max-age=31536000, immutable")
		} else {
			h.Set("Cache-Control", "private, no-cache")
		}
		http.ServeContent(w, r, "", mod, f)
	}
}
