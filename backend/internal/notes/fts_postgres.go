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

// Full-text search on Postgres: see AGENTS.md -> v3.0.0 decisions -> Full-text
// search. documents_fts (postgres migration 00002) holds the folded title and
// content (the same text as the SQLite index) and a generated tsvector built
// with the bedocu_fts configuration (simple + unaccent), title weight A,
// content weight B. The invariant is the one described in fts.go.

func ftsIndexPostgres(ctx context.Context, ex db.Runner, id int64, title, content string) error {
	if _, err := ex.ExecContext(ctx, `INSERT INTO documents_fts (id, title, content) VALUES (?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET title = EXCLUDED.title, content = EXCLUDED.content`,
		id, pgText(foldText(title)), pgText(foldText(plainText(content)))); err != nil {
		return fmt.Errorf("fts upsert %d: %w", id, err)
	}
	return nil
}

func ftsRemovePostgres(ctx context.Context, ex db.Runner, id int64) error {
	if _, err := ex.ExecContext(ctx, `DELETE FROM documents_fts WHERE id = ?`, id); err != nil {
		return fmt.Errorf("fts delete %d: %w", id, err)
	}
	return nil
}

// pgText drops NUL bytes, which Postgres text cannot store (SQLite can), and
// replaces invalid UTF-8, which Postgres refuses.
func pgText(s string) string {
	if strings.IndexByte(s, 0) >= 0 {
		s = strings.ReplaceAll(s, "\x00", " ")
	}
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "�")
	}
	return s
}

// syncFTSPostgres is syncFTS for Postgres (see there).
func (s *Service) syncFTSPostgres(ctx context.Context) (added, removed int, err error) {
	res, err := s.db.Writer().ExecContext(ctx, `DELETE FROM documents_fts f WHERE NOT EXISTS (
		SELECT 1 FROM documents d WHERE d.id = f.id AND d.archived_at IS NULL AND d.missing_at IS NULL)`)
	if err != nil {
		return 0, 0, fmt.Errorf("fts prune: %w", err)
	}
	n, _ := res.RowsAffected()
	removed = int(n)

	list, err := s.unindexedDocsPostgres(ctx)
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
				if err := ftsIndexPostgres(ctx, tx, t.id, t.title, string(b)); err != nil {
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

// unindexedDocsPostgres is unindexedDocs with documents_fts keyed by id
// (SQLite's FTS5 table uses rowid).
func (s *Service) unindexedDocsPostgres(ctx context.Context) ([]unindexedDoc, error) {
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

// pgTSQuery turns user input into a to_tsquery string: every word (split and
// folded like FTSQuery) becomes a prefix term word:*, all of which must
// match. Words hold only letters and digits, so no tsquery syntax can get
// through; to_tsquery with bedocu_fts unaccents and lowercases them. Returns
// "" when the input has no words.
func pgTSQuery(q string) string {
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
			b.WriteString(" & ")
		}
		b.WriteString(foldText(w))
		b.WriteString(":*")
		n++
	}
	return b.String()
}

// pgHeadlineOptions makes ts_headline cut one fragment of about the length
// of the SQLite snippet (16 tokens) with the snippet() markers around hits.
const pgHeadlineOptions = "StartSel=\x02, StopSel=\x03, MaxFragments=1, MaxWords=16, MinWords=12, FragmentDelimiter=\x01, HighlightAll=false"

// searchSQLPostgres is searchSQL for Postgres: the same filters (readable
// projects $2, collection $5, type $6, reader's level at the note's location
// $7 with 0 = off, tag $9, exact) and output columns. The inner query ranks and pages with
// ts_rank (title weight A = 1.0, content weight B = 0.1, so a title match
// weighs 10x like bm25(documents_fts, 10.0, 1.0)), the outer one cuts the
// headline only for the rows of the page. ts_headline does not mark text
// cut at either end, so cut_start/cut_end say whether the excerpt starts
// after or ends before non-blank content.
const searchSQLPostgres = `WITH q AS (SELECT to_tsquery('bedocu_fts'::regconfig, ?1) AS q)
SELECT p.id, p.project_id, p.project_name, p.collection_id, p.collection_name, p.folder, p.dir,
       p.slug, p.title, p.type, p.updated_at, p.path, h.snip,
       COALESCE(btrim(left(p.content, x.at - 1)) <> '', false),
       COALESCE(btrim(substr(p.content, x.at + length(x.plain))) <> '', false)
FROM (
    SELECT d.id, d.project_id, c.name AS project_name, d.collection_id, COALESCE(co.name, '') AS collection_name,
           d.folder, btrim(COALESCE(co.slug, '') || '/' || d.folder, '/') AS dir, d.slug, d.title, d.type,
           d.updated_at, d.path, f.content, ts_rank('{0, 0, 0.1, 1.0}', f.tsv, q.q) AS rank
    FROM q, documents_fts f
    JOIN documents d ON d.id = f.id
    JOIN projects c ON c.id = d.project_id
    LEFT JOIN collections co ON co.id = d.collection_id
    WHERE f.tsv @@ q.q
      AND d.archived_at IS NULL AND d.missing_at IS NULL
      AND d.project_id = ANY(?2::bigint[])
      AND (?5::bigint IS NULL OR d.collection_id = ?5::bigint)
      AND (?6::text = '' OR d.type = ?6::text)
      AND (?7::bigint = 0 OR c.owner_id = ?7::bigint OR COALESCE((SELECT MAX(COALESCE(
            (SELECT cg.lvl FROM acl_collection_grants cg
             WHERE cg.user_id = pg.user_id AND cg.kind = pg.kind AND cg.subject_id = pg.subject_id
               AND cg.collection_id = d.collection_id),
            pg.lvl))
          FROM acl_project_grants pg
          WHERE pg.user_id = ?7::bigint AND pg.project_id = d.project_id), 0) >= 2)
      AND (?9::text = '' OR EXISTS (SELECT 1 FROM document_tags t
            WHERE t.document_id = d.id AND t.tag = ?9::text))
    ORDER BY rank DESC, d.id
    LIMIT ?3 OFFSET ?4
) p
CROSS JOIN q
CROSS JOIN LATERAL (SELECT ts_headline('bedocu_fts'::regconfig, p.content, q.q, ?8) AS snip) h
CROSS JOIN LATERAL (SELECT replace(replace(h.snip, chr(2), ''), chr(3), '') AS plain) y
CROSS JOIN LATERAL (SELECT NULLIF(strpos(p.content, y.plain), 0) AS at, y.plain) x
ORDER BY p.rank DESC, p.id`

// searchRowsPostgres returns hits, their file paths and raw snippets (with the
// markEllipsis/markOpen/markClose markers), like searchRows. query is the
// user's raw query; projectIDs the readable projects.
func (s *Service) searchRowsPostgres(ctx context.Context, query string, projectIDs []int64, readAs int64, collectionID *int64, typ DocType, tag string, limit, offset int) (hits []SearchHit, paths, snips []string, err error) {
	tsq := pgTSQuery(query)
	if tsq == "" {
		return []SearchHit{}, nil, nil, nil
	}
	rows, err := s.db.Reader().QueryContext(ctx, searchSQLPostgres, tsq, projectIDs, limit, offset, collectionID, string(typ), readAs, pgHeadlineOptions, tag)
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
		var cutStart, cutEnd bool
		if err := rows.Scan(&h.ID, &h.ProjectID, &h.ProjectName, &h.CollectionID, &h.CollectionName, &h.Folder, &h.Dir, &h.Slug, &h.Title, &h.Type, &h.UpdatedAt, &path, &snip, &cutStart, &cutEnd); err != nil {
			return nil, nil, nil, fmt.Errorf("search: %w", err)
		}
		if snip != "" {
			if cutStart {
				snip = markEllipsis + snip
			}
			if cutEnd {
				snip += markEllipsis
			}
		}
		hits, paths, snips = append(hits, h), append(paths, path), append(snips, snip)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, nil, fmt.Errorf("search: %w", err)
	}
	return hits, paths, snips, nil
}
