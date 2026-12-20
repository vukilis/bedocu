package notes

import (
	"context"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/vukilis/bedocu/internal/db/gen"
)

// Document tags (v7.0.0, decided 2026-12-19, migration 00039).
//
// "#tag" written inline in a note's body tags it; a tag exists while a note
// uses it, there is no tag entity, and the file stays plain Markdown. Tags
// are flat: "/" is an ordinary character, so "#linux/arch" is one tag
// (decided 2026-12-19). document_tags holds a note's
// current tags, replaced by syncRefs in the save transaction. The client
// parses with the same rules (frontend/src/features/tags/parse.ts).

const (
	// MaxTagLen is the longest tag (ASCII, so bytes = characters).
	MaxTagLen = 50
	// maxTags caps the distinct tags of one note.
	maxTags = 64

	// MaxTags caps the tag list; DefaultTags is its default size.
	MaxTags     = 1000
	DefaultTags = 500
	// MaxTagDocuments caps one page of a tag's notes; DefaultTagDocuments is
	// its default size.
	MaxTagDocuments     = 100
	DefaultTagDocuments = 50
)

// isTagChar reports whether b may appear in a tag after its first character.
func isTagChar(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '_' || b == '/' || b == '-'
}

func isASCIIAlnum(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}

// tagStartsAfter reports whether a '#' may start a tag after rune r: at the
// start of a word, not inside one, a path, an entity ("&#35;"), a run of
// '#', an escape or a hyphenated word.
func tagStartsAfter(r rune) bool {
	if unicode.IsLetter(r) || unicode.IsDigit(r) {
		return false
	}
	switch r {
	case '_', '/', '&', '#', '\\', '-':
		return false
	}
	return true
}

// lineTags calls add with every tag of one line (code spans and link targets
// already blanked).
func lineTags(line string, add func(string)) {
	lineTagSpans(line, func(start, end int) { add(line[start:end]) })
}

// lineTagSpans calls fn with the byte range [start, end) of every raw tag of
// one line (after its '#', trailing '/', '-' and '_' included).
func lineTagSpans(line string, fn func(start, end int)) {
	for i := 0; i < len(line); i++ {
		if line[i] != '#' {
			continue
		}
		if i > 0 {
			if r, _ := utf8.DecodeLastRuneInString(line[:i]); !tagStartsAfter(r) {
				continue
			}
		}
		start := i + 1
		if start >= len(line) || !isASCIIAlnum(line[start]) {
			continue
		}
		end := start
		for end < len(line) && isTagChar(line[end]) {
			end++
		}
		i = end - 1
		if end-start > MaxTagLen {
			continue // too long: no tag, not a truncated one
		}
		if end < len(line) {
			// A letter or digit right after ("#beleške") means the word goes
			// on beyond what a tag can hold: no tag.
			if r, _ := utf8.DecodeRuneInString(line[end:]); unicode.IsLetter(r) || unicode.IsDigit(r) {
				continue
			}
		}
		fn(start, end)
	}
}

// normalizeTag trims trailing '/', '-' and '_' and lowercases t; "" when no
// ASCII letter is left (a tag must hold a letter: "#123" is no tag).
func normalizeTag(t string) string {
	t = strings.ToLower(strings.TrimRight(t, "/-_"))
	for i := 0; i < len(t); i++ {
		if t[i] >= 'a' && t[i] <= 'z' {
			return t
		}
	}
	return ""
}

// tagNames returns the distinct tags of content (lower case, in order of
// first use, at most maxTags), skipping fenced code, inline code, link
// targets and reference definitions like mentionNames. "# Heading" has a
// space after the '#', so it is never a tag.
func tagNames(content string) []string {
	if !strings.Contains(content, "#") {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	add := func(t string) {
		t = normalizeTag(t)
		if t != "" && !seen[t] && len(out) < maxTags {
			seen[t] = true
			out = append(out, t)
		}
	}
	var fence string
	forEachLine(content, func(line string, code bool) {
		if code || !strings.Contains(line, "#") {
			return
		}
		line = codeSpanRe.ReplaceAllLiteralString(line, " ")
		line = inlineLinkRe.ReplaceAllLiteralString(line, "](")
		if refDefRe.MatchString(line) {
			return
		}
		lineTags(line, add)
	}, &fence)
	return out
}

// syncTags replaces document docID's tags with those of content. Call it in
// the transaction that writes the document row (syncRefs does).
func syncTags(ctx context.Context, q gen.Querier, docID int64, content string) error {
	want := map[string]bool{}
	for _, t := range tagNames(content) {
		want[t] = true
	}
	have, err := q.ListDocumentTags(ctx, docID)
	if err != nil {
		return fmt.Errorf("sync tags: %w", err)
	}
	for _, t := range have {
		if want[t] {
			delete(want, t)
			continue
		}
		if err := q.DeleteDocumentTag(ctx, gen.DeleteDocumentTagParams{DocumentID: docID, Tag: t}); err != nil {
			return fmt.Errorf("sync tags: %w", err)
		}
	}
	for t := range want {
		if err := q.InsertDocumentTag(ctx, gen.InsertDocumentTagParams{DocumentID: docID, Tag: t}); err != nil {
			return fmt.Errorf("sync tags: %w", err)
		}
	}
	return nil
}

// TagFilter narrows the tag lists: ProjectID 0 = every project the user can
// read in, DocType "" = every type.
type TagFilter struct {
	ProjectID int64
	DocType   DocType
}

// Tags lists the tags starting with prefix ("" = all) of the active notes
// userID can read at their location (admin: all), sorted by tag, with the
// number of notes using each; at most limit rows (DefaultTags when < 1,
// capped at MaxTags).
func (s *Service) Tags(ctx context.Context, userID int64, admin bool, f TagFilter, prefix string, limit int) ([]gen.ListTagsRow, error) {
	if limit < 1 {
		limit = DefaultTags
	}
	// '~' sorts after every tag character, so [prefix, prefix+"~") holds
	// exactly the tags starting with prefix.
	rows, err := s.db.Read.ListTags(ctx, gen.ListTagsParams{
		Lo: prefix, Hi: prefix + "~", ProjectID: f.ProjectID, DocType: string(f.DocType),
		UserID: userID, IsAdmin: boolInt(admin), Lim: int64(min(limit, MaxTags)),
	})
	if err != nil {
		return nil, fmt.Errorf("list tags: %w", err)
	}
	return rows, nil
}

// TagDocuments lists one page of the active notes userID can read at their
// location (admin: all) tagged exactly tag, sorted by
// title, skipping offset rows; at most limit rows (DefaultTagDocuments when
// < 1, capped at MaxTagDocuments). more reports whether another page follows.
func (s *Service) TagDocuments(ctx context.Context, userID int64, admin bool, f TagFilter, tag string, offset, limit int) (rows []gen.ListRecentDocumentsRow, more bool, err error) {
	if limit < 1 {
		limit = DefaultTagDocuments
	}
	limit = min(limit, MaxTagDocuments)
	got, err := s.db.Read.ListTagDocuments(ctx, gen.ListTagDocumentsParams{
		Tag:       tag,
		ProjectID: f.ProjectID, DocType: string(f.DocType), UserID: userID, IsAdmin: boolInt(admin),
		Off: int64(max(offset, 0)), Lim: int64(limit) + 1, // one extra row tells whether a next page exists
	})
	if err != nil {
		return nil, false, fmt.Errorf("list tag documents: %w", err)
	}
	rows = make([]gen.ListRecentDocumentsRow, len(got))
	for i, g := range got {
		rows[i] = gen.ListRecentDocumentsRow(g)
	}
	if len(rows) > limit {
		return rows[:limit], true, nil
	}
	return rows, false, nil
}

// maskLine blanks the code spans and inline link targets of line with
// spaces of the same length, so tag positions found in the result are
// positions in line.
func maskLine(line string) string {
	b := []byte(line)
	for _, m := range codeSpanRe.FindAllStringIndex(line, -1) {
		for i := m[0]; i < m[1]; i++ {
			b[i] = ' '
		}
	}
	for _, m := range inlineLinkRe.FindAllStringSubmatchIndex(line, -1) {
		for i := m[2]; i < m[3]; i++ {
			b[i] = ' '
		}
	}
	return string(b)
}

// RewriteTag rewrites tag from (normalized) in content, exact matches
// only: with to != "" "#from" becomes "#to"
// (rename, or merge when to is in use); with to == "" the '#' is dropped,
// so the word stays as plain text (remove). Code, link targets and
// reference definitions are left alone, like tagNames skips them. A renamed
// tag that would grow past MaxTagLen is left as it is. changed reports
// whether anything was rewritten.
func RewriteTag(content, from, to string) (out string, changed bool) {
	if from == "" || !strings.Contains(content, "#") {
		return content, false
	}
	var b strings.Builder
	var fence string
	forEachLine(content, func(line string, code bool) {
		if code || !strings.Contains(line, "#") || refDefRe.MatchString(line) {
			b.WriteString(line)
			return
		}
		last := 0
		lineTagSpans(maskLine(line), func(start, end int) {
			raw := line[start:end]
			norm := normalizeTag(raw)
			if norm != from {
				return
			}
			if to == "" {
				b.WriteString(line[last : start-1]) // drop the '#'
				b.WriteString(raw)
			} else {
				repl := to + raw[len(from):] // ASCII: lower case keeps the length
				if len(strings.TrimRight(repl, "/-_")) > MaxTagLen {
					return
				}
				b.WriteString(line[last:start])
				b.WriteString(repl)
			}
			last = end
			changed = true
		})
		b.WriteString(line[last:])
	}, &fence)
	if !changed {
		return content, false
	}
	return b.String(), true
}

// TagDocumentIDs returns the ids of the active notes userID can read at
// their location (admin: all) tagged exactly tag, at most
// limit of them.
func (s *Service) TagDocumentIDs(ctx context.Context, userID int64, admin bool, tag string, limit int) ([]int64, error) {
	rows, err := s.db.Read.ListTagDocuments(ctx, gen.ListTagDocumentsParams{
		Tag:    tag,
		UserID: userID, IsAdmin: boolInt(admin), Off: 0, Lim: int64(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("list tag documents: %w", err)
	}
	ids := make([]int64, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	return ids, nil
}
