package httpapi

import "net/http"

// ClientConfig is the server configuration the SPA needs (GET /api/v1/config).
// Keep in sync with ClientConfig in frontend/src/lib/api/types.ts.
type ClientConfig struct {
	// BaseURL is BEDOCU_BASE_URL without a trailing slash; share links are
	// BaseURL + "/d/<id>".
	BaseURL            string   `json:"base_url"`
	PublicSharing      bool     `json:"public_sharing"`
	MaxUploadMB        int      `json:"max_upload_mb"`
	AllowedUploadTypes []string `json:"allowed_upload_types"`
	MaxDocumentMB      int      `json:"max_document_mb"`
	AutosaveDebounceMS int      `json:"autosave_debounce_ms"`
	MaxAvatarKB        int      `json:"max_avatar_kb"`
	MaxEmojiKB         int      `json:"max_emoji_kb"` // custom emoji upload limit (admins)
	MaxLogoKB          int      `json:"max_logo_kb"`  // workspace logo upload limit (admins)
	MaxImportMB        int      `json:"max_import_mb"`
	PasswordMinLength  int      `json:"password_min_length"`
	// ArchiveRetentionDays: archived documents are deleted for good this many
	// days after archiving; 0 = kept forever.
	ArchiveRetentionDays int `json:"archive_retention_days"`
	// Workspace is the effective workspace settings (v4.0.0).
	Workspace WorkspaceResponse `json:"workspace"`
}

func registerClientConfigRoutes(api *http.ServeMux, d Deps) {
	api.HandleFunc("GET /api/v1/config", handleClientConfig(d))
}

// GET /api/v1/config: needs a session like every other API route. The
// workspace part is read per request (admins change it at runtime).
func handleClientConfig(d Deps) http.HandlerFunc {
	c := d.Config
	body := ClientConfig{
		BaseURL:            c.Server.BaseURL,
		PublicSharing:      c.Sharing.PublicLinks,
		MaxUploadMB:        c.Uploads.MaxUploadMB,
		AllowedUploadTypes: c.Uploads.AllowedTypes,
		MaxDocumentMB:      c.Notes.MaxDocumentMB,
		AutosaveDebounceMS: c.Notes.AutosaveDebounceMS,
		MaxAvatarKB:        c.Uploads.MaxAvatarKB,
		MaxEmojiKB:         c.Uploads.MaxEmojiKB,
		MaxLogoKB:          c.Uploads.MaxLogoKB,
		MaxImportMB:        c.Uploads.MaxImportMB,
		PasswordMinLength:  c.Auth.PasswordMinLength,

		ArchiveRetentionDays: c.Notes.ArchiveRetentionDays,
	}
	return func(w http.ResponseWriter, _ *http.Request) {
		out := body
		out.Workspace = workspaceResponse(workspaceSettings(d))
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, out)
	}
}
