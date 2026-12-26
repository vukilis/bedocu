package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/events"
	"github.com/vukilis/bedocu/internal/locks"
	"github.com/vukilis/bedocu/internal/notes"
	"github.com/vukilis/bedocu/internal/rbac"
)

// CodeInvalidTag: 400, a tag rename to something that can't be a tag.
const CodeInvalidTag = "invalid_tag"

// Tag is one row of the tag list: a tag and how many notes use it.
// Keep in sync with Tag in frontend/src/lib/api/types.ts.
type Tag struct {
	Tag   string `json:"tag" doc:"Without #, lower case"`
	Count int64  `json:"count" doc:"Documents that use it"`
}

// TagList is the answer of GET /api/v1/tags.
type TagList struct {
	Items []Tag `json:"items"`
}

// TagDocumentsPage is the answer of GET /api/v1/tags/documents: rows in the
// recent-list shape.
type TagDocumentsPage struct {
	Items []RecentDocument `json:"items"`
	// NextCursor: the next page, null on the last one.
	NextCursor *string `json:"next_cursor" doc:"null = the last page"`
}

// maxTagOffset caps the offset cursor of a tag's notes.
const maxTagOffset = 100_000

func registerTagRoutes(api *routeTable, d Deps) {
	api.handleFunc("GET /api/v1/tags", ResTags, Read, handleListTags(d),
		doc("List tags", returns(TagList{}), query("q", "string", "Only tags that start like this"), ofProject(), ofType(),
			limited(notes.DefaultTags, notes.MaxTags), fails(CodeNotFound, CodeInvalidType),
			detail("The tags of the documents you can read, by name.")))
	api.handleFunc("GET /api/v1/tags/documents", ResTags, Read, handleTagDocuments(d),
		doc("List the documents with a tag", returns(TagDocumentsPage{}), needsQuery("tag", "string", "The tag, without `#`"), ofProject(), ofType(),
			paged(notes.DefaultTagDocuments, notes.MaxTagDocuments), fails(CodeNotFound, CodeInvalidType),
			detail("By title, only those you can read.")))
	api.handleFunc("POST /api/v1/tags/rename", ResTags, Write, handleRenameTag(d),
		doc("Rename or merge a tag", takes(RenameTagRequest{}), returns(TagRewriteResult{}), fails(CodeInvalidTag),
			detail("Rewrites `#from` to `#to` in every document you can write; a `to` already in use merges the two.")))
	api.handleFunc("POST /api/v1/tags/remove", ResTags, Write, handleRemoveTag(d),
		doc("Remove a tag", takes(RemoveTagRequest{}), returns(TagRewriteResult{}),
			detail("Drops the `#` in every document you can write; the word stays as plain text.")))
}

// normalizeTagInput lower-cases s and drops spaces and a leading '#'. ok is
// false when what is left holds a character no tag can (so it can't match
// anything) or is longer than a tag.
func normalizeTagInput(s string) (string, bool) {
	s = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(s), "#"))
	if len(s) > notes.MaxTagLen {
		return "", false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !isTagAlnum(c) && c != '_' && c != '/' && c != '-' {
			return "", false
		}
	}
	return s, true
}

// parseTagParam parses a ?tag= filter ("" = none unless required): "#Linux/"
// means "linux".
func parseTagParam(w http.ResponseWriter, s string, required bool) (string, bool) {
	t, ok := normalizeTagInput(s)
	t = strings.TrimRight(t, "/-_")
	switch {
	case !ok:
		WriteError(w, http.StatusBadRequest, CodeBadRequest, "tag must be a tag (letters, digits, _, - and /, at most 50)")
		return "", false
	case required && t == "":
		WriteError(w, http.StatusBadRequest, CodeBadRequest, "tag is required")
		return "", false
	}
	return t, true
}

// parseTagFilter parses the project_id and type filters shared by the tag
// routes: a project the user can't view answers 404, an unknown type 400
// invalid_type.
func parseTagFilter(w http.ResponseWriter, r *http.Request, d Deps) (notes.TagFilter, bool) {
	q := r.URL.Query()
	var f notes.TagFilter
	if s := q.Get("type"); s != "" {
		t, ok := parseDocType(w, s)
		if !ok {
			return f, false
		}
		f.DocType = t
	}
	projectID, ok := parseViewableProject(w, r, d, q.Get("project_id"))
	if !ok {
		return f, false
	}
	f.ProjectID = projectID
	return f, true
}

// parseLimit parses an optional positive ?limit= (0 = the default).
func parseLimit(w http.ResponseWriter, s string) (int, bool) {
	if s == "" {
		return 0, true
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 {
		WriteError(w, http.StatusBadRequest, CodeBadRequest, "limit must be a positive integer")
		return 0, false
	}
	return n, true
}

// GET /api/v1/tags?project_id=&type=&q=&limit=: the tags of the active notes
// the user can read at their location (admin: all), sorted by tag, with the
// number of notes using each. q is a prefix ("#lin" or "lin"); limit
// defaults to 500, max 1000. project_id narrows it to one project (hidden:
// 404), type to one document type.
func handleListTags(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		limit, ok := parseLimit(w, q.Get("limit"))
		if !ok {
			return
		}
		f, ok := parseTagFilter(w, r, d)
		if !ok {
			return
		}
		out := TagList{Items: []Tag{}}
		w.Header().Set("Cache-Control", "no-store")
		prefix, ok := normalizeTagInput(q.Get("q"))
		if !ok {
			WriteJSON(w, http.StatusOK, out) // no tag starts like that
			return
		}
		u := auth.UserFromContext(r.Context())
		rows, err := d.Notes.Tags(r.Context(), u.ID, u.IsAdmin(), f, prefix, limit)
		if err != nil {
			internalError(w, r, d, "list tags", err)
			return
		}
		for _, row := range rows {
			out.Items = append(out.Items, Tag{Tag: row.Tag, Count: row.Count})
		}
		WriteJSON(w, http.StatusOK, out)
	}
}

// GET /api/v1/tags/documents?tag=&project_id=&type=&cursor=&limit=: the
// active notes the user can read at their location (admin: all) tagged exactly tag
// ("linux" does not list "#linux/arch"), sorted by
// title, in the recent-list row shape. limit defaults to 50, max 100; the
// cursor is the offset of the next page (decimal), next_cursor null on the
// last page.
func handleTagDocuments(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		tag, ok := parseTagParam(w, q.Get("tag"), true)
		if !ok {
			return
		}
		limit, ok := parseLimit(w, q.Get("limit"))
		if !ok {
			return
		}
		offset := 0
		if s := q.Get("cursor"); s != "" {
			n, err := strconv.Atoi(s)
			if err != nil || n < 0 || n > maxTagOffset {
				WriteError(w, http.StatusBadRequest, CodeBadRequest, "invalid cursor")
				return
			}
			offset = n
		}
		f, ok := parseTagFilter(w, r, d)
		if !ok {
			return
		}
		u := auth.UserFromContext(r.Context())
		rows, more, err := d.Notes.TagDocuments(r.Context(), u.ID, u.IsAdmin(), f, tag, offset, limit)
		if err != nil {
			internalError(w, r, d, "tag documents", err)
			return
		}
		out := TagDocumentsPage{Items: make([]RecentDocument, len(rows))}
		for i, row := range rows {
			out.Items[i] = recentDocument(row)
		}
		if next := offset + len(rows); more && next <= maxTagOffset {
			c := strconv.Itoa(next)
			out.NextCursor = &c
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, out)
	}
}

// maxTagRewrite caps the notes one tag rename or remove rewrites; the rest
// are left for another call (the answer's remaining is true).
const maxTagRewrite = 1000

// RenameTagRequest is the body of POST /api/v1/tags/rename.
type RenameTagRequest struct {
	From string `json:"from" api:"required"`
	To   string `json:"to" doc:"Letters, digits, _, - and /, at most 50" api:"required"`
}

// RemoveTagRequest is the body of POST /api/v1/tags/remove.
type RemoveTagRequest struct {
	Tag string `json:"tag" api:"required"`
}

// TagRewriteSkip is a note a tag rename or remove left alone. Reason:
// read_only (no write access there), locked (another user is editing it),
// conflict (it changed meanwhile), content_blocked (a blacklist rule
// rejects the result) or error.
type TagRewriteSkip struct {
	ID     int64  `json:"id"`
	Title  string `json:"title"`
	Reason string `json:"reason" enum:"read_only,locked,conflict,content_blocked,error"`
}

// TagRewriteResult answers a tag rename or remove. Keep in sync with
// TagRewriteResult in frontend/src/lib/api/types.ts.
type TagRewriteResult struct {
	// Changed is the number of notes rewritten.
	Changed int              `json:"changed" doc:"Documents that were rewritten"`
	Skipped []TagRewriteSkip `json:"skipped" doc:"Documents that were left alone"`
	// Remaining: more notes than one call rewrites carry the tag; call again.
	Remaining bool `json:"remaining" doc:"More documents have the tag: call again"`
}

// isTagAlnum reports whether c is a lower-case ASCII letter or a digit.
func isTagAlnum(c byte) bool { return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' }

// validTag reports whether t (normalized) can be written as a tag: it
// starts with a letter or digit, holds a letter and has no trailing
// '/', '-' or '_'.
func validTag(t string) bool {
	if t == "" || !isTagAlnum(t[0]) || strings.TrimRight(t, "/-_") != t {
		return false
	}
	return strings.ContainsFunc(t, func(r rune) bool { return r >= 'a' && r <= 'z' })
}

// POST /api/v1/tags/rename {from, to}: rewrites "#from" to "#to" (exact
// matches: "#from/x" is another tag) in every active note the user can write at its
// location; renaming onto a tag in use merges them. Each note is saved
// like any edit (a version, If-Match semantics), quietly (no follower
// notifications). Notes the user can only read, notes another user is
// editing and notes that changed meanwhile are skipped and listed.
func handleRenameTag(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req RenameTagRequest
		if !decodeJSON(w, r, 4<<10, &req) {
			return
		}
		from, ok := parseTagParam(w, req.From, true)
		if !ok {
			return
		}
		to, ok := normalizeTagInput(req.To)
		if !ok || !validTag(to) {
			WriteError(w, http.StatusBadRequest, CodeInvalidTag, "the new name must be a tag: it starts with a letter or digit, holds a letter and uses only letters, digits, _, - and / (at most 50)")
			return
		}
		if to == from {
			WriteError(w, http.StatusBadRequest, CodeInvalidTag, "the new name is the same tag")
			return
		}
		rewriteTag(w, r, d, from, to, "tag_rename")
	}
}

// POST /api/v1/tags/remove {tag}: drops the '#' of "#tag" in every active note the user can write at its
// location, so the word stays as plain text. Same rules as the rename.
func handleRemoveTag(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req RemoveTagRequest
		if !decodeJSON(w, r, 4<<10, &req) {
			return
		}
		tag, ok := parseTagParam(w, req.Tag, true)
		if !ok {
			return
		}
		rewriteTag(w, r, d, tag, "", "tag_remove")
	}
}

func rewriteTag(w http.ResponseWriter, r *http.Request, d Deps, from, to, action string) {
	ctx := r.Context()
	u := auth.UserFromContext(ctx)
	ids, err := d.Notes.TagDocumentIDs(ctx, u.ID, u.IsAdmin(), from, maxTagRewrite+1)
	if err != nil {
		internalError(w, r, d, "tag rewrite", err)
		return
	}
	out := TagRewriteResult{Skipped: []TagRewriteSkip{}}
	if len(ids) > maxTagRewrite {
		ids, out.Remaining = ids[:maxTagRewrite], true
	}
	for _, id := range ids {
		doc, err := d.Notes.GetDocument(ctx, id)
		if err != nil {
			if !errors.Is(err, notes.ErrNotFound) {
				out.Skipped = append(out.Skipped, TagRewriteSkip{ID: id, Reason: "error"})
				d.Logger.Warn("tag rewrite: load", "document_id", id, "err", err)
			}
			continue
		}
		skip := func(reason string) {
			out.Skipped = append(out.Skipped, TagRewriteSkip{ID: id, Title: doc.Title, Reason: reason})
		}
		if doc.Missing {
			continue
		}
		can, err := d.RBAC.CanAt(ctx, u, rbac.Write, doc.ProjectID, doc.CollectionID)
		if err != nil {
			internalError(w, r, d, "rbac", err)
			return
		}
		if !can {
			skip("read_only")
			continue
		}
		if d.Locks != nil {
			if _, ok := d.Locks.Check(id, locks.Owner{UserID: u.ID, Username: u.Username}); !ok {
				skip("locked")
				continue
			}
		}
		content, changed := notes.RewriteTag(doc.Content, from, to)
		if !changed {
			continue
		}
		_, err = d.Notes.UpdateDocument(ctx, u.ID, id, doc.Version, notes.UpdateInput{Title: doc.Title, Content: content, Quiet: true})
		var ce *notes.ConflictError
		var blocked *notes.ContentBlockedError
		switch {
		case errors.As(err, &ce):
			skip("conflict")
		case errors.As(err, &blocked):
			skip("content_blocked")
		case err != nil:
			skip("error")
			d.Logger.Warn("tag rewrite: save", "document_id", id, "err", err)
		default:
			out.Changed++
		}
	}
	meta := map[string]any{"tag": from, "changed": out.Changed, "skipped": len(out.Skipped)}
	if to != "" {
		meta["to"] = to
	}
	record(d, r, audit.Entry{Category: audit.CatDocument, Action: action, TargetType: "tag", Meta: meta})
	typ := events.TagRenamed
	if to == "" {
		typ = events.TagRemoved
	}
	evMeta := map[string]any{"tag": from, "changed": out.Changed}
	if to != "" {
		evMeta["to"] = to
	}
	emit(d, r, events.Event{Type: typ, Meta: evMeta})
	WriteJSON(w, http.StatusOK, out)
}
