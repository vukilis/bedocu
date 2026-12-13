package httpapi

import (
	"net/http"
	"strconv"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/notes"
	"github.com/vukilis/bedocu/internal/rbac"
)

// RecentDocument is one row of the recent changes list: a search hit
// without the snippet, plus who changed it last.
// Keep in sync with RecentDocument in frontend/src/lib/api/types.ts.
type RecentDocument struct {
	ID          int64  `json:"id"`
	ProjectID   int64  `json:"project_id"`
	ProjectName string `json:"project_name"`
	// CollectionID: null = the project root; CollectionName is "" then.
	CollectionID   *int64   `json:"collection_id"`
	CollectionName string   `json:"collection_name"`
	Folder         string   `json:"folder"`
	Dir            string   `json:"dir"`
	Slug           string   `json:"slug"`
	Title          string   `json:"title"`
	Type           string   `json:"type"`
	UpdatedAt      int64    `json:"updated_at"`
	UpdatedBy      *UserRef `json:"updated_by"` // null = deleted user / outside edit
}

// RecentList is the answer of GET /api/v1/documents/recent.
type RecentList struct {
	Items []RecentDocument `json:"items"`
}

// GET /api/v1/documents/recent?project_id=&limit=: active notes in the
// projects the user can view, newest updated_at first (default 20, max 50,
// no cursor). project_id narrows it to one project (hidden: 404).
func handleRecentDocuments(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		limit := 20
		if s := q.Get("limit"); s != "" {
			n, err := strconv.Atoi(s)
			if err != nil || n < 1 {
				WriteError(w, http.StatusBadRequest, CodeBadRequest, "limit must be a positive integer")
				return
			}
			limit = min(n, notes.MaxRecent)
		}
		var projectID int64
		if s := q.Get("project_id"); s != "" {
			n, err := strconv.ParseInt(s, 10, 64)
			if err != nil || n <= 0 {
				WriteError(w, http.StatusBadRequest, CodeBadRequest, "project_id must be a project id")
				return
			}
			if !authorize(w, r, d, rbac.View, n) {
				return
			}
			projectID = n
		}
		u := auth.UserFromContext(r.Context())
		rows, err := d.Notes.RecentDocuments(r.Context(), u.ID, u.IsAdmin(), projectID, limit)
		if err != nil {
			internalError(w, r, d, "recent documents", err)
			return
		}
		out := RecentList{Items: make([]RecentDocument, len(rows))}
		for i, row := range rows {
			out.Items[i] = RecentDocument{
				ID: row.ID, ProjectID: row.ProjectID, ProjectName: row.ProjectName, CollectionID: row.CollectionID,
				CollectionName: row.CollectionName, Folder: row.Folder, Dir: row.Dir, Slug: row.Slug, Title: row.Title,
				Type: row.Type, UpdatedAt: row.UpdatedAt, UpdatedBy: userRef(row.UpdatedBy, row.UpdatedByUsername),
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, out)
	}
}
