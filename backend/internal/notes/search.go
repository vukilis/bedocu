package notes

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/vukilis/bedocu/internal/db"
)

// Search limits.
const (
	MaxSearchTerms   = 8
	maxSearchTermLen = 64 // runes per term
	maxSearchOffset  = 1000
)

// SearchInput is the input of Search.
type SearchInput struct {
	Query string
	// ProjectIDs is the permission filter: only documents of these
	// projects are returned (the caller passes the user's readable set,
	// optionally narrowed to one project). Empty = no results.
	ProjectIDs []int64
	// ReadAs applies the per-location rule (collection overrides, v2.4.0)
	// for this user inside the query: a note is returned only if the user
	// owns its project or can read at its location. 0 = no such filter
	// (admins, tests): ProjectIDs alone decides.
	ReadAs int64
	// CollectionID narrows the results to one collection (nil = no
	// filter). It does not widen access: ProjectIDs still applies.
	CollectionID *int64
	// Type narrows the results to one document type ("" = every type).
	Type DocType
	// Tag narrows the results to notes tagged exactly Tag
	// ("" = no filter; lower case, without '#').
	Tag    string
	Cursor string
	Limit  int
}

// SnippetPart is a piece of a result excerpt; Match marks query hits.
type SnippetPart struct {
	Text  string `json:"text"`
	Match bool   `json:"match"`
}

// SearchHit is one search result.
type SearchHit struct {
	ID          int64
	ProjectID   int64
	ProjectName string
	// CollectionID: nil = the project root; CollectionName is "" then.
	CollectionID   *int64
	CollectionName string
	Folder         string // inside the collection
	Dir            string // relative to the project ([<collection>/][<folder>])
	Slug           string
	Title          string
	Type           DocType
	UpdatedAt      int64
	Snippet        []SnippetPart
}

// searchSQL ranks matches with bm25, a title match weighing 10× a content
// match, and filters inside the query, so LIMIT/OFFSET pages stay correct:
// by the readable projects (?2), the optional collection (?5) and document
// type (?6), the reader's level at each note's location (?7, the LVL
// fragment of db/queries/permissions.sql; 0 = off) and the tag (?8, exact match; empty = off). The filters are checked
// on the documents row each FTS match fetches by its primary key, so none
// scans documents. The excerpt is up to 16 tokens of content (\x02/\x03
// around hits, \x01 where text was cut).
const searchSQL = `SELECT d.id, d.project_id, c.name, d.collection_id, COALESCE(co.name, ''), d.folder,
       trim(COALESCE(co.slug, '') || '/' || d.folder, '/'), d.slug, d.title, d.type, d.updated_at, d.path,
       snippet(documents_fts, 1, char(2), char(3), char(1), 16)
FROM documents_fts
JOIN documents d ON d.id = documents_fts.rowid
JOIN projects c ON c.id = d.project_id
LEFT JOIN collections co ON co.id = d.collection_id
WHERE documents_fts MATCH ?1
  AND d.archived_at IS NULL AND d.missing_at IS NULL
  AND d.project_id IN (SELECT value FROM json_each(?2))
  AND (?5 IS NULL OR d.collection_id = ?5)
  AND (?6 = '' OR d.type = ?6)
  AND (?7 = 0 OR c.owner_id = ?7 OR COALESCE((SELECT MAX(COALESCE(
            (SELECT cg.lvl FROM acl_collection_grants cg
             WHERE cg.user_id = pg.user_id AND cg.kind = pg.kind AND cg.subject_id = pg.subject_id
               AND cg.collection_id = d.collection_id),
            pg.lvl))
          FROM acl_project_grants pg
          WHERE pg.user_id = ?7 AND pg.project_id = d.project_id), 0) >= 2)
  AND (?8 = '' OR EXISTS (SELECT 1 FROM document_tags t
        WHERE t.document_id = d.id AND t.tag = ?8))
ORDER BY bm25(documents_fts, 10.0, 1.0), d.id
LIMIT ?3 OFFSET ?4`

// FTSQuery turns user input into an FTS5 query: every word becomes a quoted
// prefix term ("word"*), all of which must match. Words are split on
// anything that is not a letter or digit (as unicode61 does) and folded like
// the index (đ → d); unicode61 removes the other diacritics itself. Returns
// "" when the input has no words.
func FTSQuery(q string) string {
	var b strings.Builder
	n := 0
	for w := range strings.FieldsFuncSeq(q, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }) {
		if n == MaxSearchTerms {
			break
		}
		if utf8.RuneCountInString(w) > maxSearchTermLen {
			w = string([]rune(w)[:maxSearchTermLen])
		}
		if n > 0 {
			b.WriteByte(' ')
		}
		b.WriteByte('"')
		b.WriteString(foldText(w)) // letters and digits only: no quote to escape
		b.WriteString(`"*`)
		n++
	}
	return b.String()
}

func encodeOffset(n int) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.Itoa(n)))
}

func decodeOffset(c string) (int, error) {
	b, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil {
		return 0, invalid("invalid cursor")
	}
	n, err := strconv.Atoi(string(b))
	if err != nil || n < 0 || n > maxSearchOffset {
		return 0, invalid("invalid cursor")
	}
	return n, nil
}

// Search runs a full-text query over the active documents of
// in.ProjectIDs, best matches first, and returns one page plus the cursor
// of the next one ("" = last page). Results are ranked by bm25 (corpus
// statistics can shift between pages, so the cursor is a plain offset).
func (s *Service) Search(ctx context.Context, in SearchInput) ([]SearchHit, string, error) {
	limit := in.Limit
	if limit <= 0 || limit > MaxPageSize {
		limit = MaxPageSize
	}
	offset := 0
	if in.Cursor != "" {
		var err error
		if offset, err = decodeOffset(in.Cursor); err != nil {
			return nil, "", err
		}
	}
	if in.Type != "" {
		if _, err := ParseDocType(string(in.Type)); err != nil {
			return nil, "", err
		}
	}
	match := FTSQuery(in.Query)
	if match == "" || len(in.ProjectIDs) == 0 {
		return []SearchHit{}, "", nil
	}
	ids, err := json.Marshal(in.ProjectIDs)
	if err != nil {
		return nil, "", fmt.Errorf("search: %w", err)
	}
	var hits []SearchHit
	var paths, snips []string
	switch e := s.db.Engine(); e {
	case db.EnginePostgres:
		hits, paths, snips, err = s.searchRowsPostgres(ctx, in.Query, in.ProjectIDs, in.ReadAs, in.CollectionID, in.Type, in.Tag, limit+1, offset)
	case db.EngineMariaDB:
		hits, paths, snips, err = s.searchRowsMariaDB(ctx, in.Query, in.ProjectIDs, in.ReadAs, in.CollectionID, in.Type, in.Tag, limit+1, offset)
	default:
		hits, paths, snips, err = s.searchRows(ctx, match, string(ids), in.ReadAs, in.CollectionID, in.Type, in.Tag, limit+1, offset)
	}
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(hits) > limit {
		hits = hits[:limit]
		if offset+limit <= maxSearchOffset {
			next = encodeOffset(offset + limit)
		}
	}
	for i := range hits {
		hits[i].Snippet = splitSnippet(s.unfoldSnippet(snips[i], paths[i]))
	}
	return hits, next, nil
}

// searchRows runs searchSQL; paths and snips (raw snippet() output) are
// parallel to hits.
func (s *Service) searchRows(ctx context.Context, match, ids string, readAs int64, collectionID *int64, typ DocType, tag string, limit, offset int) (hits []SearchHit, paths, snips []string, err error) {
	if e := s.db.Engine(); e != db.EngineSQLite {
		return nil, nil, nil, ftsUnsupported(e)
	}
	rows, err := s.db.Reader().QueryContext(ctx, searchSQL, match, ids, limit, offset, collectionID, string(typ), readAs, tag)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("search: %w", err)
	}
	defer rows.Close()
	hits = make([]SearchHit, 0, limit)
	paths = make([]string, 0, limit)
	snips = make([]string, 0, limit)
	for rows.Next() {
		var h SearchHit
		var path, snip string
		if err := rows.Scan(&h.ID, &h.ProjectID, &h.ProjectName, &h.CollectionID, &h.CollectionName, &h.Folder, &h.Dir, &h.Slug, &h.Title, &h.Type, &h.UpdatedAt, &path, &snip); err != nil {
			return nil, nil, nil, fmt.Errorf("search: %w", err)
		}
		hits, paths, snips = append(hits, h), append(paths, path), append(snips, snip)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, nil, fmt.Errorf("search: %w", err)
	}
	return hits, paths, snips, nil
}

// unfoldSnippet maps a snippet of the folded index text back to the
// document's text as indexed (plainText of the file, so "medu" shows as
// "među" and Markdown syntax stays blanked). It reads the file only when the
// excerpt could contain a folded letter; if the file changed since it was
// indexed and the excerpt can't be found, the folded excerpt is returned.
func (s *Service) unfoldSnippet(snip, rel string) string {
	if !strings.ContainsAny(snip, "dD") {
		return snip
	}
	b, err := s.store.Read(rel)
	if err != nil {
		return snip
	}
	return restoreSnippet(snip, plainText(string(b)))
}

// restoreSnippet replaces the text of snip (folded text with marker
// characters) by the same rune range of original. foldText maps rune to
// rune, so offsets line up.
func restoreSnippet(snip, original string) string {
	if !strings.ContainsAny(original, "đĐ") {
		return snip
	}
	// Plain folded text of the excerpt, and where the markers sit in it (rune offsets).
	type mark struct {
		at int
		r  rune
	}
	var plain strings.Builder
	var marks []mark
	n := 0
	for _, r := range snip {
		switch r {
		case 1, 2, 3:
			marks = append(marks, mark{n, r})
		default:
			plain.WriteRune(r)
			n++
		}
	}
	p := plain.String()
	if p == "" {
		return snip
	}
	folded := foldText(original)
	at := strings.Index(folded, p)
	if at < 0 {
		return snip
	}
	// Rune offset of the excerpt in folded == rune offset in original.
	start := utf8.RuneCountInString(folded[:at])
	var out strings.Builder
	out.Grow(len(snip) + 8)
	i, mi := 0, 0
	for _, r := range original {
		if i >= start+n {
			break
		}
		if i >= start {
			for mi < len(marks) && marks[mi].at == i-start {
				out.WriteRune(marks[mi].r)
				mi++
			}
			out.WriteRune(r)
		}
		i++
	}
	for ; mi < len(marks); mi++ {
		out.WriteRune(marks[mi].r)
	}
	return out.String()
}

// splitSnippet turns snippet() output into parts: \x02...\x03 are matches,
// \x01 (text cut off) becomes "…", whitespace runs become one space.
func splitSnippet(snip string) []SnippetPart {
	parts := []SnippetPart{}
	var cur strings.Builder
	match, space := false, false
	flush := func() {
		if cur.Len() > 0 {
			parts = append(parts, SnippetPart{Text: cur.String(), Match: match})
			cur.Reset()
		}
	}
	for _, r := range snip {
		switch r {
		case 1:
			cur.WriteString("…")
		case 2:
			flush()
			match = true
		case 3:
			flush()
			match = false
		default:
			if unicode.IsSpace(r) {
				// Line breaks and indentation collapse to one space.
				if !space {
					cur.WriteByte(' ')
				}
				space = true
				continue
			}
			cur.WriteRune(r)
		}
		space = false
	}
	flush()
	// Blanked Markdown syntax can leave a space at either end.
	if len(parts) > 0 && !parts[0].Match {
		if parts[0].Text = strings.TrimLeft(parts[0].Text, " "); parts[0].Text == "" {
			parts = parts[1:]
		}
	}
	if n := len(parts); n > 0 && !parts[n-1].Match {
		if parts[n-1].Text = strings.TrimRight(parts[n-1].Text, " "); parts[n-1].Text == "" {
			parts = parts[:n-1]
		}
	}
	return parts
}
