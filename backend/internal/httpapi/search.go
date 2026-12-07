package httpapi

import (
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/notes"
)

// maxSearchQuery caps the raw ?q= length (bytes).
const maxSearchQuery = 512

// SearchHit is one search result.
// Keep in sync with SearchHit in frontend/src/lib/api/types.ts.
type SearchHit struct {
	ID           int64               `json:"id"`
	CategoryID   int64               `json:"category_id"`
	CategoryName string              `json:"category_name"`
	Folder       string              `json:"folder"`
	Slug         string              `json:"slug"`
	Title        string              `json:"title"`
	UpdatedAt    int64               `json:"updated_at"`
	Snippet      []notes.SnippetPart `json:"snippet"` // content excerpt; match=true marks hits
}

// SearchPage is a page of search results.
type SearchPage struct {
	Items      []SearchHit `json:"items"`
	NextCursor *string     `json:"next_cursor"`
}

func registerSearchRoutes(api *http.ServeMux, d Deps) {
	api.HandleFunc("GET /api/v1/search", handleSearch(d))
}

// GET /api/v1/search?q=&category=&cursor=&limit=
// Full-text search over the active documents the user can read (optionally
// one category), best match first. Every word is a prefix ("api do" finds
// "API documentation"); Serbian diacritics are optional (čćšžđ ↔ ccszd).
// A hidden or unknown category gives an empty result, not an error.
func handleSearch(d Deps) http.HandlerFunc {
	maxLimit := notes.MaxPageSize
	if d.Config != nil && d.Config.Search.MaxResults > 0 {
		maxLimit = min(maxLimit, d.Config.Search.MaxResults)
	}
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		query := strings.TrimSpace(q.Get("q"))
		if len(query) > maxSearchQuery {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "the search query is too long")
			return
		}
		limit := min(20, maxLimit)
		if s := q.Get("limit"); s != "" {
			n, err := strconv.Atoi(s)
			if err != nil || n < 1 {
				WriteError(w, http.StatusBadRequest, CodeBadRequest, "limit must be a positive integer")
				return
			}
			limit = min(n, maxLimit)
		}
		var only int64
		if s := q.Get("category"); s != "" {
			n, err := strconv.ParseInt(s, 10, 64)
			if err != nil || n <= 0 {
				WriteError(w, http.StatusBadRequest, CodeBadRequest, "category must be a category id")
				return
			}
			only = n
		}

		page := SearchPage{Items: []SearchHit{}}
		w.Header().Set("Cache-Control", "no-store")
		if notes.FTSQuery(query) == "" {
			WriteJSON(w, http.StatusOK, page)
			return
		}
		ids, err := d.RBAC.ReadableIDs(r.Context(), auth.UserFromContext(r.Context()))
		if err != nil {
			internalError(w, r, d, "search: readable categories", err)
			return
		}
		if only != 0 {
			if slices.Contains(ids, only) {
				ids = []int64{only}
			} else {
				ids = nil
			}
		}
		hits, next, err := d.Notes.Search(r.Context(), notes.SearchInput{
			Query: query, CategoryIDs: ids, Cursor: q.Get("cursor"), Limit: limit,
		})
		if err != nil {
			writeNotesError(w, r, d, "search", err)
			return
		}
		for _, h := range hits {
			page.Items = append(page.Items, SearchHit{
				ID: h.ID, CategoryID: h.CategoryID, CategoryName: h.CategoryName, Folder: h.Folder, Slug: h.Slug,
				Title: h.Title, UpdatedAt: h.UpdatedAt, Snippet: h.Snippet,
			})
		}
		if next != "" {
			page.NextCursor = &next
		}
		WriteJSON(w, http.StatusOK, page)
	}
}
