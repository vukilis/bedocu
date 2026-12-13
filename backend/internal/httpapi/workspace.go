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
	"github.com/vukilis/bedocu/internal/workspace"
)

// Workspace settings & branding (v4.0.0): admins set the workspace name,
// description, logo and the workspace defaults; the branding is public
// (login and public share pages need it).

// WorkspaceResponse is the effective workspace settings (GET /api/v1/config
// "workspace", PATCH /api/v1/admin/workspace).
// Keep in sync with WorkspaceSettings in frontend/src/lib/api/types.ts.
type WorkspaceResponse struct {
	Name            string  `json:"name"`
	Description     string  `json:"description"`
	LogoURL         *string `json:"logo_url"` // null = the built-in logo
	ColorTheme      string  `json:"color_theme"`
	AccentColor     string  `json:"accent_color"`      // "" = the palette's own
	AccentTextColor string  `json:"accent_text_color"` // "" = the palette's own
	TocPosition     string  `json:"toc_position"`
	StartView       string  `json:"start_view"`
}

// BrandingResponse is the public branding (GET /api/v1/branding).
// Keep in sync with Branding in frontend/src/lib/api/types.ts.
type BrandingResponse struct {
	Name            string  `json:"name"`
	Description     string  `json:"description"`
	LogoURL         *string `json:"logo_url"` // null = the built-in logo
	ColorTheme      string  `json:"color_theme"`
	AccentColor     string  `json:"accent_color"`
	AccentTextColor string  `json:"accent_text_color"`
}

// WorkspacePatch is the body of PATCH /api/v1/admin/workspace.
type WorkspacePatch = workspace.Patch

// workspaceSettings returns the effective settings; without a workspace
// service (minimal tests), the config defaults.
func workspaceSettings(d Deps) workspace.Settings {
	if d.Workspace != nil {
		return d.Workspace.Get()
	}
	st := workspace.Settings{Name: workspace.DefaultName, Description: workspace.DefaultDescription}
	if d.Config != nil {
		def := d.Config.Defaults
		st.ColorTheme, st.TocPosition, st.StartView = def.ColorTheme, def.TocPosition, def.StartView
	}
	return st
}

func logoURL(st workspace.Settings) *string {
	if u := st.LogoURL(); u != "" {
		return &u
	}
	return nil
}

func workspaceResponse(st workspace.Settings) WorkspaceResponse {
	return WorkspaceResponse{
		Name: st.Name, Description: st.Description, LogoURL: logoURL(st), ColorTheme: st.ColorTheme,
		AccentColor: st.AccentColor, AccentTextColor: st.AccentTextColor, TocPosition: st.TocPosition,
		StartView: st.StartView,
	}
}

// brandingPerMin is the per-IP rate limit of the public branding routes:
// every login page load and public share view asks them.
const brandingPerMin = 300

// registerBrandingRoutes registers the unauthenticated branding routes on
// the root mux (like the session probe).
func registerBrandingRoutes(mux *http.ServeMux, d Deps) {
	lim := newIPLimiter(brandingPerMin, time.Minute, nil)
	mux.Handle("GET /api/v1/branding", rateLimited(d, lim, handleBranding(d)))
	mux.Handle("GET /api/v1/branding/logo", rateLimited(d, lim, handleBrandingLogo(d)))
}

func registerWorkspaceRoutes(api *http.ServeMux, d Deps) {
	api.Handle("PATCH /api/v1/admin/workspace", auth.RequireAdmin(handlePatchWorkspace(d)))
	api.Handle("POST /api/v1/admin/workspace/logo", auth.RequireAdmin(handleSetWorkspaceLogo(d)))
	api.Handle("DELETE /api/v1/admin/workspace/logo", auth.RequireAdmin(handleDeleteWorkspaceLogo(d)))
	api.HandleFunc("POST /api/v1/me/logo", handleSetUserLogo(d))
	api.HandleFunc("DELETE /api/v1/me/logo", handleDeleteUserLogo(d))
	api.HandleFunc("GET /api/v1/me/logo", handleUserLogo(d))
}

// GET /api/v1/branding: no session needed.
func handleBranding(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		st := workspaceSettings(d)
		w.Header().Set("Cache-Control", "no-cache")
		WriteJSON(w, http.StatusOK, BrandingResponse{
			Name: st.Name, Description: st.Description, LogoURL: logoURL(st), ColorTheme: st.ColorTheme,
			AccentColor: st.AccentColor, AccentTextColor: st.AccentTextColor,
		})
	}
}

// GET /api/v1/branding/logo?v=: the logo PNG (404 without one). With the
// current ?v= it may be cached for good: a new upload gets a new version.
func handleBrandingLogo(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if d.Workspace == nil {
			WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
			return
		}
		st, f, err := d.Workspace.OpenLogo()
		if errors.Is(err, workspace.ErrNoLogo) {
			WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
			return
		}
		if err != nil {
			internalError(w, r, d, "open logo", err)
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
		if v := r.URL.Query().Get("v"); v != "" && v == st.LogoVersion() {
			h.Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			h.Set("Cache-Control", "public, no-cache")
		}
		http.ServeContent(w, r, "", mod, f)
	}
}

// PATCH /api/v1/admin/workspace: any subset of name, description,
// color_theme, accent_color, accent_text_color, toc_position, start_view;
// "" deletes the key (back to the config default). Answers the workspace.
func handlePatchWorkspace(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var p WorkspacePatch
		if !decodeJSON(w, r, 8<<10, &p) {
			return
		}
		if p.Empty() {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "nothing to update")
			return
		}
		cur := auth.UserFromContext(r.Context())
		st, changes, err := d.Workspace.Update(r.Context(), cur.ID, p)
		var inv *workspace.InvalidError
		switch {
		case err == nil:
		case errors.As(err, &inv):
			WriteError(w, http.StatusBadRequest, CodeInvalidValue, inv.Field+" "+inv.Msg)
			return
		default:
			internalError(w, r, d, "update workspace", err)
			return
		}
		for _, c := range changes {
			old, val := c.Old, c.New
			if c.Key == workspace.KeyDescription {
				old, val = truncAudit(old), truncAudit(val)
			}
			record(d, r, audit.Entry{
				Category: audit.CatSettings, Action: "workspace_update", TargetType: "workspace", TargetID: c.Key,
				Meta: map[string]any{"key": c.Key, "old": old, "new": val},
			})
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, workspaceResponse(st))
	}
}

// truncAudit caps a logged setting value at the description limit (280
// runes, the same for the workspace and the personal branding).
func truncAudit(s string) string {
	const n = workspace.MaxDescriptionRunes
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// POST /api/v1/admin/workspace/logo: multipart/form-data with one "file"
// part (PNG, JPEG, GIF or WebP, at most uploads.max_logo_kb), stored as a
// PNG that fits 256×256. Answers the workspace.
func handleSetWorkspaceLogo(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cur := auth.UserFromContext(r.Context())
		r.Body = http.MaxBytesReader(w, r.Body, d.Workspace.MaxLogoBytes()+64<<10)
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
			st, err := d.Workspace.SetLogo(r.Context(), cur.ID, part)
			_ = part.Close()
			if err != nil {
				writeLogoError(w, r, d, err)
				return
			}
			record(d, r, audit.Entry{Category: audit.CatSettings, Action: "workspace_logo_update", TargetType: "workspace", TargetID: workspace.KeyLogo})
			w.Header().Set("Cache-Control", "no-store")
			WriteJSON(w, http.StatusOK, workspaceResponse(st))
			return
		}
	}
}

func writeLogoError(w http.ResponseWriter, r *http.Request, d Deps, err error) {
	var mbe *http.MaxBytesError
	switch {
	case errors.Is(err, workspace.ErrTooLarge), errors.As(err, &mbe):
		WriteError(w, http.StatusRequestEntityTooLarge, CodeTooLarge,
			"the image is larger than "+strconv.FormatInt(d.Workspace.MaxLogoBytes()>>10, 10)+" KB")
	case errors.Is(err, workspace.ErrType):
		WriteError(w, http.StatusUnsupportedMediaType, CodeUnsupportedType, "use a PNG, JPEG, GIF or WebP image")
	case errors.Is(err, workspace.ErrInvalidImage):
		WriteError(w, http.StatusBadRequest, CodeBadRequest, "the image can't be read or is too large in pixels")
	default:
		internalError(w, r, d, "workspace logo", err)
	}
}

// DELETE /api/v1/admin/workspace/logo: back to the built-in logo (204, also
// when there was none).
func handleDeleteWorkspaceLogo(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cur := auth.UserFromContext(r.Context())
		_, err := d.Workspace.DeleteLogo(r.Context(), cur.ID)
		switch {
		case err == nil:
			record(d, r, audit.Entry{Category: audit.CatSettings, Action: "workspace_logo_delete", TargetType: "workspace", TargetID: workspace.KeyLogo})
		case errors.Is(err, workspace.ErrNoLogo):
		default:
			internalError(w, r, d, "delete workspace logo", err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
	}
}

// Personal branding (v4.0.0): every user may set their own logo, shown only
// to them; preferences answer it as brand_logo_url.

// POST /api/v1/me/logo: multipart/form-data with one "file" part, processed
// like the workspace logo. Answers the effective preferences.
func handleSetUserLogo(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cur := auth.UserFromContext(r.Context())
		r.Body = http.MaxBytesReader(w, r.Body, d.Workspace.MaxLogoBytes()+64<<10)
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
			err = d.Workspace.SetUserLogo(r.Context(), cur.ID, part)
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

// DELETE /api/v1/me/logo: back to the workspace logo (204, also when there
// was none).
func handleDeleteUserLogo(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cur := auth.UserFromContext(r.Context())
		err := d.Workspace.DeleteUserLogo(r.Context(), cur.ID)
		switch {
		case err == nil:
			record(d, r, audit.Entry{Category: audit.CatSettings, Action: "brand_logo_delete", TargetType: "user", TargetID: audit.ID(cur.ID)})
		case errors.Is(err, workspace.ErrNoLogo):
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
		ver, f, err := d.Workspace.OpenUserLogo(r.Context(), cur.ID)
		if errors.Is(err, workspace.ErrNoLogo) {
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
