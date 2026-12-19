package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
)

// Admin → Emojis (v6.0.0): the list with how many notes use each emoji,
// rename, and a zip import.

// AdminEmojiResponse is one emoji in the admin list.
// Keep in sync with AdminEmoji in frontend/src/lib/api/types.ts.
type AdminEmojiResponse struct {
	EmojiResponse
	// UsageCount: active notes whose text contains :name:.
	UsageCount int64 `json:"usage_count"`
}

// RenameEmojiRequest is PATCH /api/v1/admin/emojis/{id}.
type RenameEmojiRequest struct {
	Name string `json:"name"`
}

// GET /api/v1/admin/emojis: every emoji with its usage count (one pass
// over the search index; admin only, unlike GET /api/v1/emojis).
func handleAdminListEmojis(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		list, err := d.Emojis.List(r.Context())
		if err != nil {
			internalError(w, r, d, "list emojis", err)
			return
		}
		usage := map[string]int64{}
		if d.Notes != nil && len(list) > 0 {
			names := make([]string, len(list))
			for i, e := range list {
				names[i] = e.Name
			}
			if usage, err = d.Notes.EmojiUsage(r.Context(), names); err != nil {
				internalError(w, r, d, "emoji usage", err)
				return
			}
		}
		items := make([]AdminEmojiResponse, len(list))
		for i, e := range list {
			items[i] = AdminEmojiResponse{EmojiResponse: emojiResponse(e), UsageCount: usage[e.Name]}
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, map[string]any{"items": items})
	}
}

// PATCH /api/v1/admin/emojis/{id} {name}: renames the emoji. Notes keep
// their :old: text (it no longer renders).
func handleRenameEmoji(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		var req RenameEmojiRequest
		if !decodeJSON(w, r, 4<<10, &req) {
			return
		}
		before, after, err := d.Emojis.Rename(r.Context(), id, strings.TrimSpace(req.Name))
		if err != nil {
			writeEmojiError(w, r, d, err)
			return
		}
		if before.Name != after.Name {
			logAdmin(d, r, "emoji_rename", "emoji", id, map[string]any{"name": after.Name, "old_name": before.Name})
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, emojiResponse(after))
	}
}

// POST /api/v1/admin/emojis/import: the raw body is a zip; each PNG, JPEG,
// GIF or WebP in it becomes an emoji named after its file. Answers
// {created, skipped, issues}.
func handleImportEmojis(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		limit := d.Emojis.MaxImportBytes()
		if r.ContentLength > limit {
			WriteError(w, http.StatusRequestEntityTooLarge, CodeTooLarge,
				"the zip is larger than "+strconv.FormatInt(limit>>20, 10)+" MB")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		res, err := d.Emojis.Import(r.Context(), auth.UserFromContext(r.Context()).ID, r.Body)
		if err != nil {
			var mbe *http.MaxBytesError
			if errors.As(err, &mbe) {
				WriteError(w, http.StatusRequestEntityTooLarge, CodeTooLarge,
					"the zip is larger than "+strconv.FormatInt(limit>>20, 10)+" MB")
				return
			}
			writeEmojiError(w, r, d, err)
			return
		}
		meta := map[string]any{"created": len(res.Created), "skipped": len(res.Skipped), "issues": len(res.Issues)}
		if len(res.Created) > 0 {
			meta["names"] = res.Created[:min(len(res.Created), 50)]
		}
		record(d, r, audit.Entry{Category: audit.CatAdmin, Action: "emoji_import", Meta: meta})
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, res)
	}
}
