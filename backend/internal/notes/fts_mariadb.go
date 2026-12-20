package notes

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
)

// Full-text search on MariaDB (AGENTS.md -> v3.0.0 decisions -> Full-text
// search): table documents_fts(id, title, content) of migration
// mariadb/00002_fts.sql with InnoDB FULLTEXT indexes, the same invariant as
// SQLite's (see fts.go). Matching is boolean mode with a required prefix
// term per word; ranking is 10 × the title's relevance + the content's, the
// weights of SQLite's bm25 (InnoDB's tf-idf does not saturate, so with 2 × a
// body that repeats a word outranks a title that holds it). Snippets are cut
// in Go (makeSnippet), since MariaDB has no snippet().

func ftsIndexMariaDB(ctx context.Context, ex db.Runner, id int64, title, content string) error {
	if _, err := ex.ExecContext(ctx, `INSERT INTO documents_fts (id, title, content) VALUES (?, ?, ?)
		ON DUPLICATE KEY UPDATE title = VALUES(title), content = VALUES(content)`,
		id, foldText(title), foldText(plainText(content))); err != nil {
		return fmt.Errorf("fts upsert %d: %w", id, err)
	}
	return nil
}

func ftsRemoveMariaDB(ctx context.Context, ex db.Runner, id int64) error {
	if _, err := ex.ExecContext(ctx, `DELETE FROM documents_fts WHERE id = ?`, id); err != nil {
		return fmt.Errorf("fts delete %d: %w", id, err)
	}
	return nil
}

// syncFTSMariaDB is syncFTS for MariaDB: drop entries of documents that are
// archived or missing (gone ones cascade), index active ones without an
// entry, in batches of ftsBatch per transaction.
func (s *Service) syncFTSMariaDB(ctx context.Context) (added, removed int, err error) {
	res, err := s.db.Writer().ExecContext(ctx, `DELETE f FROM documents_fts f
		LEFT JOIN documents d ON d.id = f.id AND d.archived_at IS NULL AND d.missing_at IS NULL
		WHERE d.id IS NULL`)
	if err != nil {
		return 0, 0, fmt.Errorf("fts prune: %w", err)
	}
	n, _ := res.RowsAffected()
	removed = int(n)

	list, err := s.unindexedDocsMariaDB(ctx)
	if err != nil {
		return 0, removed, err
	}

	for start := 0; start < len(list); start += ftsBatch {
		batch := list[start:min(start+ftsBatch, len(list))]
		err := s.db.WithRawTx(ctx, func(tx *db.Tx, _ gen.Querier) error {
			for _, t := range batch {
				b, err := s.store.Read(t.path)
				if errors.Is(err, fs.ErrNotExist) || errors.Is(err, ErrUnsafePath) {
					continue // reconcile marks it missing on the next start
				}
				if err != nil {
					return fmt.Errorf("read %s: %w", t.path, err)
				}
				if err := ftsIndexMariaDB(ctx, tx, t.id, t.title, string(b)); err != nil {
					return err
				}
				added++
			}
			return nil
		})
		if err != nil {
			return added, removed, fmt.Errorf("fts index: %w", err)
		}
	}
	return added, removed, nil
}

// unindexedDocsMariaDB lists active, present documents without an index entry.
func (s *Service) unindexedDocsMariaDB(ctx context.Context) ([]unindexedDoc, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT d.id, d.title, d.path FROM documents d
		WHERE d.archived_at IS NULL AND d.missing_at IS NULL
		  AND NOT EXISTS (SELECT 1 FROM documents_fts f WHERE f.id = d.id)
		ORDER BY d.id`)
	if err != nil {
		return nil, fmt.Errorf("fts list unindexed: %w", err)
	}
	defer rows.Close()
	var list []unindexedDoc
	for rows.Next() {
		var t unindexedDoc
		if err := rows.Scan(&t.id, &t.title, &t.path); err != nil {
			return nil, fmt.Errorf("fts list unindexed: %w", err)
		}
		list = append(list, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("fts list unindexed: %w", err)
	}
	return list, nil
}

// ftsTerms splits a query into folded words like FTSQuery: runs of letters
// and digits, at most MaxSearchTerms, each at most maxSearchTermLen runes.
// Words hold no boolean-mode operator characters.
func ftsTerms(q string) []string {
	var terms []string
	for w := range strings.FieldsFuncSeq(q, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }) {
		if len(terms) == MaxSearchTerms {
			break
		}
		if utf8.RuneCountInString(w) > maxSearchTermLen {
			w = string([]rune(w)[:maxSearchTermLen])
		}
		terms = append(terms, foldText(w))
	}
	return terms
}

// mariadbBoolean builds a boolean-mode query: "+w*" for every term when
// required (the filter), "w*" otherwise (ranking, where a column that holds
// only some of the words still scores).
func mariadbBoolean(terms []string, required bool) string {
	var b strings.Builder
	for i, t := range terms {
		if i > 0 {
			b.WriteByte(' ')
		}
		if required {
			b.WriteByte('+')
		}
		b.WriteString(t)
		b.WriteByte('*')
	}
	return b.String()
}

// searchMariaDBSQL is searchSQL for MariaDB; %s is the placeholder list of
// the readable project ids. FULLTEXT(title, content) finds the matches (all
// words, spread over both columns like an FTS5 row match), the single-column
// indexes rank them (10 × title + content). The excerpt is cut from the indexed content in Go.
const searchMariaDBSQL = `SELECT d.id, d.project_id, c.name, d.collection_id, COALESCE(co.name, ''), d.folder,
       TRIM(BOTH '/' FROM CONCAT(COALESCE(co.slug, ''), '/', d.folder)), d.slug, d.title, d.type, d.updated_at, d.path,
       f.content
FROM documents_fts f
JOIN documents d ON d.id = f.id
JOIN projects c ON c.id = d.project_id
LEFT JOIN collections co ON co.id = d.collection_id
WHERE MATCH(f.title, f.content) AGAINST (? IN BOOLEAN MODE)
  AND d.archived_at IS NULL AND d.missing_at IS NULL
  AND d.project_id IN (%s)
  AND (? IS NULL OR d.collection_id = ?)
  AND (? = '' OR d.type = ?)
  AND (? = 0 OR c.owner_id = ? OR COALESCE((SELECT MAX(COALESCE(
            (SELECT cg.lvl FROM acl_collection_grants cg
             WHERE cg.user_id = pg.user_id AND cg.kind = pg.kind AND cg.subject_id = pg.subject_id
               AND cg.collection_id = d.collection_id),
            pg.lvl))
          FROM acl_project_grants pg
          WHERE pg.user_id = ? AND pg.project_id = d.project_id), 0) >= 2)
  AND (? = '' OR EXISTS (SELECT 1 FROM document_tags t
        WHERE t.document_id = d.id AND t.tag = ?))
ORDER BY 10 * MATCH(f.title) AGAINST (? IN BOOLEAN MODE) + MATCH(f.content) AGAINST (? IN BOOLEAN MODE) DESC, d.id
LIMIT ? OFFSET ?`

// searchRowsMariaDB returns hits, their file paths and raw snippets (with the
// markEllipsis/markOpen/markClose markers), like searchRows. query is the
// user's raw query; projectIDs the readable projects.
func (s *Service) searchRowsMariaDB(ctx context.Context, query string, projectIDs []int64, readAs int64, collectionID *int64, typ DocType, tag string, limit, offset int) (hits []SearchHit, paths, snips []string, err error) {
	terms := ftsTerms(query)
	if len(terms) == 0 || len(projectIDs) == 0 {
		return nil, nil, nil, nil
	}
	rank := mariadbBoolean(terms, false)
	args := make([]any, 0, len(projectIDs)+16)
	args = append(args, mariadbBoolean(terms, true))
	for _, id := range projectIDs {
		args = append(args, id)
	}
	args = append(args, collectionID, collectionID, string(typ), string(typ), readAs, readAs, readAs, tag, tag, rank, rank, limit, offset)
	in := strings.Repeat("?,", len(projectIDs))
	rows, err := s.db.Reader().QueryContext(ctx, fmt.Sprintf(searchMariaDBSQL, in[:len(in)-1]), args...)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("search: %w", err)
	}
	defer rows.Close()
	hits = make([]SearchHit, 0, limit)
	paths = make([]string, 0, limit)
	snips = make([]string, 0, limit)
	keys := make([]string, len(terms))
	for i, t := range terms {
		keys[i] = matchKey(t)
	}
	for rows.Next() {
		var h SearchHit
		var path, content string
		if err := rows.Scan(&h.ID, &h.ProjectID, &h.ProjectName, &h.CollectionID, &h.CollectionName, &h.Folder, &h.Dir, &h.Slug, &h.Title, &h.Type, &h.UpdatedAt, &path, &content); err != nil {
			return nil, nil, nil, fmt.Errorf("search: %w", err)
		}
		hits, paths, snips = append(hits, h), append(paths, path), append(snips, makeSnippet(content, keys))
	}
	if err := rows.Err(); err != nil {
		return nil, nil, nil, fmt.Errorf("search: %w", err)
	}
	return hits, paths, snips, nil
}

// snippetTokens is the excerpt length in tokens, as in searchSQL's snippet().
const snippetTokens = 16

// matchKey lower-cases s and strips Latin diacritics (the translit table),
// approximating the accent- and case-insensitive collation the index
// matches with, so makeSnippet highlights what MariaDB matched.
func matchKey(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		r = unicode.ToLower(r)
		if r < 0x400 { // Latin only: Cyrillic letters are not accents of Latin ones
			if t, ok := translit[r]; ok {
				b.WriteString(t)
				continue
			}
		}
		b.WriteRune(r)
	}
	return b.String()
}

// makeSnippet cuts an excerpt of up to snippetTokens tokens (runs of letters
// and digits) from content, the folded indexed text: the window with the
// most distinct query terms (then the most hits, then the earliest),
// centred on its hits. Tokens that start with a term (keys: matchKey of the
// query terms) are wrapped in markOpen/markClose, and markEllipsis stands
// where text was cut, like SQLite's snippet(). Without a hit in content
// (a title match) it is the start of the content.
func makeSnippet(content string, keys []string) string {
	type token struct {
		start, end int // byte offsets
		hit        int // index of the matching term, -1 = none
	}
	var toks []token
	start := -1
	flush := func(end int) {
		if start < 0 {
			return
		}
		t := token{start: start, end: end, hit: -1}
		k := matchKey(content[start:end])
		for i, key := range keys {
			if key != "" && strings.HasPrefix(k, key) {
				t.hit = i
				break
			}
		}
		toks = append(toks, t)
		start = -1
	}
	for i, r := range content {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			if start < 0 {
				start = i
			}
			continue
		}
		flush(i)
	}
	flush(len(content))
	if len(toks) == 0 {
		return ""
	}

	// Best window: most distinct terms, then most hits, then earliest.
	n := min(snippetTokens, len(toks))
	// A sliding window: per-term hit counts, updated as it moves.
	counts := make([]int, len(keys))
	hits, distinct := 0, 0
	add := func(t token, d int) {
		if t.hit < 0 {
			return
		}
		if counts[t.hit] == 0 && d > 0 {
			distinct++
		}
		counts[t.hit] += d
		if counts[t.hit] == 0 {
			distinct--
		}
		hits += d
	}
	for _, t := range toks[:n] {
		add(t, 1)
	}
	best, bestDistinct, bestHits := 0, distinct, hits
	for s := 1; s+n <= len(toks); s++ {
		add(toks[s-1], -1)
		add(toks[s+n-1], 1)
		if distinct > bestDistinct || (distinct == bestDistinct && hits > bestHits) {
			best, bestDistinct, bestHits = s, distinct, hits
		}
	}
	// Centre the window on its hits.
	if bestHits > 0 {
		first, last := -1, -1
		for i := best; i < best+n; i++ {
			if toks[i].hit >= 0 {
				if first < 0 {
					first = i
				}
				last = i
			}
		}
		best = max(0, min(first-(n-(last-first+1))/2, len(toks)-n))
	}

	var b strings.Builder
	from := toks[best].start
	if best == 0 {
		from = 0
	} else {
		b.WriteString(markEllipsis)
	}
	to := toks[best+n-1].end
	if best+n == len(toks) {
		to = len(content)
	}
	pos := from
	for _, t := range toks[best : best+n] {
		if t.hit < 0 {
			continue
		}
		b.WriteString(content[pos:t.start])
		b.WriteString(markOpen)
		b.WriteString(content[t.start:t.end])
		b.WriteString(markClose)
		pos = t.end
	}
	b.WriteString(content[pos:to])
	if best+n < len(toks) {
		b.WriteString(markEllipsis)
	}
	return b.String()
}
