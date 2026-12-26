package httpapi

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/emojis"
)

// Custom emojis (v2.3.0): admins upload them, every logged-in user lists and
// renders them; public share pages get the ones their note uses.

// EmojiResponse is one custom emoji.
// Keep in sync with CustomEmoji in frontend/src/lib/api/types.ts.
type EmojiResponse struct {
	ID        int64  `json:"id"`
	Name      string `json:"name" doc:"Written as :name: in documents"`
	URL       string `json:"url" doc:"Its image"`
	CreatedAt int64  `json:"created_at"`
	CreatedBy *int64 `json:"created_by" doc:"User id, null = a deleted user"`
}

// EmojiList is the answer of GET /api/v1/emojis.
type EmojiList struct {
	Items []EmojiResponse `json:"items"`
}

func emojiURL(e gen.CustomEmoji) string {
	return "/api/v1/emojis/" + e.Name + "?v=" + url.QueryEscape(emojis.Version(e))
}

func emojiResponse(e gen.CustomEmoji) EmojiResponse {
	return EmojiResponse{ID: e.ID, Name: e.Name, URL: emojiURL(e), CreatedAt: e.CreatedAt, CreatedBy: e.CreatedBy}
}

func registerEmojiRoutes(api *routeTable, d Deps) {
	api.handleFunc("GET /api/v1/emojis", ResEmojis, Read, handleListEmojis(d),
		doc("List custom emojis", returns(EmojiList{})))
	api.handleFunc("GET /api/v1/emojis/{name}", ResEmojis, Read, handleGetEmoji(d),
		doc("Get the image of a custom emoji", returnsFile("image/png"), cacheable()))
	api.handle("POST /api/v1/admin/emojis", ResAdmin, Admin, handleCreateEmoji(d))
	api.handle("DELETE /api/v1/admin/emojis/{id}", ResAdmin, Admin, handleDeleteEmoji(d))
	api.handle("GET /api/v1/admin/emojis", ResAdmin, Admin, handleAdminListEmojis(d))
	api.handle("PATCH /api/v1/admin/emojis/{id}", ResAdmin, Admin, handleRenameEmoji(d))
	api.handle("POST /api/v1/admin/emojis/import", ResAdmin, Admin, handleImportEmojis(d))
}

// GET /api/v1/emojis: every custom emoji, by name.
func handleListEmojis(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		list, err := d.Emojis.List(r.Context())
		if err != nil {
			internalError(w, r, d, "list emojis", err)
			return
		}
		out := EmojiList{Items: make([]EmojiResponse, len(list))}
		for i, e := range list {
			out.Items[i] = emojiResponse(e)
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, out)
	}
}

// GET /api/v1/emojis/{name}: the emoji's PNG. With ?v= (the URL the list
// gives) it may be cached for good: a new upload gets a new version.
func handleGetEmoji(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		serveEmoji(w, r, d, r.PathValue("name"), "public")
	}
}

// serveEmoji answers with emoji name's image; scope is the Cache-Control
// visibility ("public" or "private").
func serveEmoji(w http.ResponseWriter, r *http.Request, d Deps, name, scope string) {
	e, f, err := d.Emojis.OpenByName(r.Context(), name)
	if errors.Is(err, emojis.ErrNotFound) {
		WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
		return
	}
	if err != nil {
		internalError(w, r, d, "open emoji", err)
		return
	}
	defer func() { _ = f.Close() }()
	h := w.Header()
	h.Set("Content-Type", "image/png")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	if v := r.URL.Query().Get("v"); v != "" && v == emojis.Version(e) {
		h.Set("Cache-Control", scope+", max-age=31536000, immutable")
	} else {
		h.Set("Cache-Control", scope+", no-cache")
	}
	http.ServeContent(w, r, "", time.UnixMilli(e.CreatedAt), f)
}

// POST /api/v1/admin/emojis?name=<name>: multipart/form-data with one
// "file" part (PNG, JPEG, GIF or WebP, at most uploads.max_emoji_kb), like
// the avatar upload. The name may also come as a "name" part before the
// file. Stored as a PNG that fits 128×128. Answers 201 with the emoji.
func handleCreateEmoji(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cur := auth.UserFromContext(r.Context())
		r.Body = http.MaxBytesReader(w, r.Body, d.Emojis.MaxBytes()+64<<10)
		mr, err := r.MultipartReader()
		if err != nil {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "expected multipart/form-data with a file part")
			return
		}
		name := r.URL.Query().Get("name")
		for {
			part, err := mr.NextPart()
			if errors.Is(err, io.EOF) {
				WriteError(w, http.StatusBadRequest, CodeBadRequest, "missing file part")
				return
			}
			if err != nil {
				writeEmojiError(w, r, d, err)
				return
			}
			switch part.FormName() {
			case "name":
				if name == "" {
					b, _ := io.ReadAll(io.LimitReader(part, 256))
					name = string(b)
				}
				_ = part.Close()
				continue
			case "file":
			default:
				_ = part.Close()
				continue
			}
			e, err := d.Emojis.Create(r.Context(), cur.ID, strings.TrimSpace(name), part)
			_ = part.Close()
			if err != nil {
				writeEmojiError(w, r, d, err)
				return
			}
			logAdmin(d, r, "emoji_create", "emoji", e.ID, map[string]any{"name": e.Name})
			w.Header().Set("Cache-Control", "no-store")
			WriteJSON(w, http.StatusCreated, emojiResponse(e))
			return
		}
	}
}

func writeEmojiError(w http.ResponseWriter, r *http.Request, d Deps, err error) {
	var mbe *http.MaxBytesError
	switch {
	case errors.Is(err, emojis.ErrInvalidName):
		WriteError(w, http.StatusBadRequest, CodeInvalidName, "the name may only use a-z, 0-9, _, + and - (1 to 32 characters)")
	case errors.Is(err, emojis.ErrNameTaken):
		WriteError(w, http.StatusConflict, CodeEmojiNameTaken, "an emoji with this name already exists")
	case errors.Is(err, emojis.ErrNotFound):
		WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
	case errors.Is(err, emojis.ErrTooLarge), errors.As(err, &mbe):
		WriteError(w, http.StatusRequestEntityTooLarge, CodeTooLarge,
			"the image is larger than "+strconv.FormatInt(d.Emojis.MaxBytes()>>10, 10)+" KB")
	case errors.Is(err, emojis.ErrType):
		WriteError(w, http.StatusUnsupportedMediaType, CodeUnsupportedType, "use a PNG, JPEG, GIF or WebP image")
	case errors.Is(err, emojis.ErrInvalidImage):
		WriteError(w, http.StatusBadRequest, CodeBadRequest, "the image can't be read or is too large in pixels")
	case errors.Is(err, emojis.ErrInvalidZip):
		WriteError(w, http.StatusBadRequest, CodeBadRequest, "the upload is not a zip file")
	default:
		internalError(w, r, d, "emoji", err)
	}
}

// DELETE /api/v1/admin/emojis/{id}
func handleDeleteEmoji(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		e, err := d.Emojis.Delete(r.Context(), id)
		if err != nil {
			writeEmojiError(w, r, d, err)
			return
		}
		logAdmin(d, r, "emoji_delete", "emoji", e.ID, map[string]any{"name": e.Name})
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
	}
}

// publicEmojis maps the emojis content uses to their public URLs under the
// share token ({} when there are none or emojis are off).
func publicEmojis(r *http.Request, d Deps, token, content string) map[string]string {
	out := map[string]string{}
	if d.Emojis == nil {
		return out
	}
	used, err := d.Emojis.UsedIn(r.Context(), content)
	if err != nil {
		d.Logger.WarnContext(r.Context(), "public share emojis", "err", err)
		return out
	}
	for _, e := range used {
		out[e.Name] = "/api/v1/public/shares/" + url.PathEscape(token) + "/emojis/" + e.Name + "?v=" + url.QueryEscape(emojis.Version(e))
	}
	return out
}

// GET /api/v1/public/shares/{token}/emojis/{name}: an emoji the shared note
// uses.
func handlePublicEmoji(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if d.Emojis == nil {
			WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
			return
		}
		doc, err := d.Shares.Resolve(r.Context(), r.PathValue("token"))
		if err != nil {
			writeShareError(w, r, d, "public share emoji", err)
			return
		}
		name := r.PathValue("name")
		if !emojis.ValidName(name) || !strings.Contains(doc.Content, ":"+name+":") {
			WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
			return
		}
		// The link can be revoked, but the image itself is not secret and a
		// new upload gets a new URL: private caching for good is fine.
		serveEmoji(w, r, d, name, "private")
	}
}
