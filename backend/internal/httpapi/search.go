package httpapi

import (
	"errors"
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
	ID          int64  `json:"id"`
	ProjectID   int64  `json:"project_id"`
	ProjectName string `json:"project_name"`
	// CollectionID: null = the project root; CollectionName is "" then.
	CollectionID   *int64              `json:"collection_id" doc:"null = the project root"`
	CollectionName string              `json:"collection_name" doc:"Empty at the project root"`
	Folder         string              `json:"folder" doc:"Folder path inside the collection, empty = its root"`
	Dir            string              `json:"dir" doc:"Directory inside the project: collection and folder slugs"`
	Slug           string              `json:"slug"`
	Title          string              `json:"title"`
	Type           string              `json:"type" enum:"$doctype"`
	UpdatedAt      int64               `json:"updated_at"`
	Snippet        []notes.SnippetPart `json:"snippet" doc:"Excerpt of the content in parts"`
}

// SearchPage is a page of search results.
type SearchPage struct {
	Items      []SearchHit `json:"items"`
	NextCursor *string     `json:"next_cursor" doc:"null = the last page"`
}

func registerSearchRoutes(api *routeTable, d Deps) {
	api.handleFunc("GET /api/v1/search", ResSearch, Read, handleSearch(d),
		doc("Search documents", returns(SearchPage{}), needsQuery("q", "string", "Words to find; each one also matches the start of longer words"),
			query("project", "integer", "Only this project"), query("collection", "integer", "Only this collection"), ofType(),
			query("tag", "string", "Only documents with this tag"), paged(20, notes.MaxPageSize), fails(CodeNotFound, CodeInvalidType),
			detail("Full-text search in the documents you can read, best match first. Diacritics don't matter (č = c, đ = d). An empty `q` finds nothing.")))
}

// GET /api/v1/search?q=&project=&collection=&type=&tag=&cursor=&limit=
// Full-text search over the active documents the user can read (optionally
// one project), best match first. Every word is a prefix ("api do" finds
// "API documentation"); Serbian diacritics are optional (čćšžđ ↔ ccszd).
// A hidden or unknown project gives an empty result, not an error; a
// collection (?collection=) outside the readable projects is 404. ?type=
// narrows the hits to one document type (an unknown one is 400 invalid_type),
// ?tag= to notes tagged with it or a tag nested under it (q is still
// required).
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
		if s := q.Get("project"); s != "" {
			n, err := strconv.ParseInt(s, 10, 64)
			if err != nil || n <= 0 {
				WriteError(w, http.StatusBadRequest, CodeBadRequest, "project must be a project id")
				return
			}
			only = n
		}
		var typ notes.DocType
		if s := q.Get("type"); s != "" {
			t, ok := parseDocType(w, s)
			if !ok {
				return
			}
			typ = t
		}
		tag, ok := parseTagParam(w, q.Get("tag"), false)
		if !ok {
			return
		}
		var collection *int64
		if s := q.Get("collection"); s != "" {
			n, err := strconv.ParseInt(s, 10, 64)
			if err != nil || n <= 0 {
				WriteError(w, http.StatusBadRequest, CodeBadRequest, "collection must be a collection id")
				return
			}
			collection = &n
		}

		ids, err := d.RBAC.ReadableIDs(r.Context(), auth.UserFromContext(r.Context()))
		if err != nil {
			internalError(w, r, d, "search: readable projects", err)
			return
		}
		if collection != nil {
			// Unlike ?project=, a collection outside the readable set is
			// 404 (an unknown one too, so existence does not leak).
			c, err := d.Notes.CollectionMeta(r.Context(), *collection)
			if errors.Is(err, notes.ErrNotFound) || (err == nil && !slices.Contains(ids, c.ProjectID)) {
				WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
				return
			}
			if err != nil {
				internalError(w, r, d, "search: load collection", err)
				return
			}
			ids = []int64{c.ProjectID} // ?project= below may narrow it to nothing
		}

		page := SearchPage{Items: []SearchHit{}}
		w.Header().Set("Cache-Control", "no-store")
		if notes.FTSQuery(query) == "" {
			WriteJSON(w, http.StatusOK, page)
			return
		}
		if only != 0 {
			if slices.Contains(ids, only) {
				ids = []int64{only}
			} else {
				ids = nil
			}
		}
		var readAs int64
		if u := auth.UserFromContext(r.Context()); !u.IsAdmin() {
			readAs = u.ID
		}
		hits, next, err := d.Notes.Search(r.Context(), notes.SearchInput{
			Query: query, ProjectIDs: ids, ReadAs: readAs, CollectionID: collection, Type: typ, Tag: tag, Cursor: q.Get("cursor"), Limit: limit,
		})
		if err != nil {
			writeNotesError(w, r, d, "search", err)
			return
		}
		for _, h := range hits {
			page.Items = append(page.Items, SearchHit{
				ID: h.ID, ProjectID: h.ProjectID, ProjectName: h.ProjectName, CollectionID: h.CollectionID, CollectionName: h.CollectionName,
				Folder: h.Folder, Dir: h.Dir, Slug: h.Slug,
				Title: h.Title, Type: string(h.Type), UpdatedAt: h.UpdatedAt, Snippet: h.Snippet,
			})
		}
		if next != "" {
			page.NextCursor = &next
		}
		WriteJSON(w, http.StatusOK, page)
	}
}
