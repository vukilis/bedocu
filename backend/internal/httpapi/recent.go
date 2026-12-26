package httpapi

import (
	"encoding/base64"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/db/gen"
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
	CollectionID   *int64   `json:"collection_id" doc:"null = the project root"`
	CollectionName string   `json:"collection_name" doc:"Empty at the project root"`
	Folder         string   `json:"folder" doc:"Folder path inside the collection, empty = its root"`
	Dir            string   `json:"dir" doc:"Directory inside the project: collection and folder slugs"`
	Slug           string   `json:"slug"`
	Title          string   `json:"title"`
	Type           string   `json:"type" enum:"$doctype"`
	UpdatedAt      int64    `json:"updated_at"`
	UpdatedBy      *UserRef `json:"updated_by" doc:"null = a deleted user, or the file was changed outside bedocu"`
	CreatedAt      int64    `json:"created_at"`
	CreatedBy      *UserRef `json:"created_by" doc:"null = a deleted user, or the file was found on disk"`
}

// RecentList is the answer of GET /api/v1/documents/recent.
// Keep in sync with RecentList in frontend/src/lib/api/types.ts.
type RecentList struct {
	Items []RecentDocument `json:"items"`
	// NextCursor: the next page of a ranged list; always null without a
	// range.
	NextCursor *string `json:"next_cursor" doc:"null = the last page, always null without from and to"`
}

// maxRecentRange caps the from/to range of the recent list (366 days).
const maxRecentRange = 366 * 24 * int64(time.Hour/time.Millisecond)

// GET /api/v1/documents/recent?project_id=&limit=&from=&to=&field=&cursor=:
// active notes in the projects the user can view (default 20, max 50).
// project_id narrows it to one project (hidden: 404). Without a range:
// newest updated_at first, no cursor. With from and to (unix ms, from
// inclusive, to exclusive, at most 366 days; v7.0.0 calendar): notes whose
// field (created default | updated) is in the range, newest first, paged
// with an opaque keyset cursor.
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
		ranged := q.Get("from") != "" || q.Get("to") != ""
		var rng notes.RecentRange
		if ranged {
			from, to, ok := parseRange(w, q.Get("from"), q.Get("to"), maxRecentRange)
			if !ok {
				return
			}
			field, ok := parseDateField(w, q.Get("field"))
			if !ok {
				return
			}
			rng = notes.RecentRange{Field: field, From: from, To: to}
			if s := q.Get("cursor"); s != "" {
				ts, id, ok := decodeRecentCursor(s)
				if !ok {
					WriteError(w, http.StatusBadRequest, CodeBadRequest, "invalid cursor")
					return
				}
				rng.BeforeTS, rng.BeforeID = ts, id
			}
		} else if q.Get("cursor") != "" || (q.Get("field") != "" && q.Get("field") != string(notes.FieldUpdated)) {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "field and cursor need from and to")
			return
		}
		projectID, ok := parseViewableProject(w, r, d, q.Get("project_id"))
		if !ok {
			return
		}
		u := auth.UserFromContext(r.Context())
		var rows []gen.ListRecentDocumentsRow
		var more bool
		var err error
		if ranged {
			rows, more, err = d.Notes.RecentDocumentsInRange(r.Context(), u.ID, u.IsAdmin(), projectID, rng, limit)
		} else {
			rows, err = d.Notes.RecentDocuments(r.Context(), u.ID, u.IsAdmin(), projectID, limit)
		}
		if err != nil {
			internalError(w, r, d, "recent documents", err)
			return
		}
		out := RecentList{Items: make([]RecentDocument, len(rows))}
		for i, row := range rows {
			out.Items[i] = recentDocument(row)
		}
		if more && len(rows) > 0 {
			last := rows[len(rows)-1]
			ts := last.CreatedAt
			switch rng.Field {
			case notes.FieldUpdated, notes.FieldModified:
				ts = last.UpdatedAt
			case notes.FieldAny:
				ts = notes.ActivityKey(last.CreatedAt, last.UpdatedAt, rng.To)
			}
			c := encodeRecentCursor(ts, last.ID)
			out.NextCursor = &c
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, out)
	}
}

// recentDocument is the JSON shape of one recent-list row (also the rows of
// GET /api/v1/tags/documents).
func recentDocument(row gen.ListRecentDocumentsRow) RecentDocument {
	return RecentDocument{
		ID: row.ID, ProjectID: row.ProjectID, ProjectName: row.ProjectName, CollectionID: row.CollectionID,
		CollectionName: row.CollectionName, Folder: row.Folder, Dir: row.Dir, Slug: row.Slug, Title: row.Title,
		Type: row.Type, UpdatedAt: row.UpdatedAt, UpdatedBy: userRef(row.UpdatedBy, row.UpdatedByUsername),
		CreatedAt: row.CreatedAt, CreatedBy: userRef(row.CreatedBy, row.CreatedByUsername),
	}
}

// parseViewableProject parses an optional project_id filter: "" = 0 (every
// visible project); a project the user can't view answers 404.
func parseViewableProject(w http.ResponseWriter, r *http.Request, d Deps, s string) (int64, bool) {
	if s == "" {
		return 0, true
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 {
		WriteError(w, http.StatusBadRequest, CodeBadRequest, "project_id must be a project id")
		return 0, false
	}
	if !authorize(w, r, d, rbac.View, n) {
		return 0, false
	}
	return n, true
}

// parseRange parses a required [from, to) range of unix milliseconds, at
// most maxLen long.
func parseRange(w http.ResponseWriter, fromS, toS string, maxLen int64) (from, to int64, ok bool) {
	from, err1 := strconv.ParseInt(fromS, 10, 64)
	to, err2 := strconv.ParseInt(toS, 10, 64)
	switch {
	case fromS == "" || toS == "":
		WriteError(w, http.StatusBadRequest, CodeBadRequest, "from and to are both required")
	case err1 != nil || err2 != nil || from < 0:
		WriteError(w, http.StatusBadRequest, CodeBadRequest, "from and to must be unix milliseconds")
	case to <= from:
		WriteError(w, http.StatusBadRequest, CodeBadRequest, "to must be after from")
	case to-from > maxLen:
		WriteError(w, http.StatusBadRequest, CodeBadRequest, "the range is too long")
	default:
		return from, to, true
	}
	return 0, 0, false
}

// parseDateField parses field: "" = created.
func parseDateField(w http.ResponseWriter, s string) (notes.DateField, bool) {
	switch f := notes.DateField(s); f {
	case "":
		return notes.FieldCreated, true
	case notes.FieldCreated, notes.FieldUpdated, notes.FieldAny, notes.FieldModified:
		return f, true
	}
	WriteError(w, http.StatusBadRequest, CodeBadRequest, "field must be created, updated, modified or any")
	return "", false
}

// encodeRecentCursor makes the opaque cursor of the ranged recent list:
// base64url of "<timestamp>:<id>" of the last row.
func encodeRecentCursor(ts, id int64) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(ts, 10) + ":" + strconv.FormatInt(id, 10)))
}

func decodeRecentCursor(s string) (ts, id int64, ok bool) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return 0, 0, false
	}
	tsS, idS, found := strings.Cut(string(b), ":")
	if !found {
		return 0, 0, false
	}
	ts, err1 := strconv.ParseInt(tsS, 10, 64)
	id, err2 := strconv.ParseInt(idS, 10, 64)
	if err1 != nil || err2 != nil || ts <= 0 || id <= 0 {
		return 0, 0, false
	}
	return ts, id, true
}
