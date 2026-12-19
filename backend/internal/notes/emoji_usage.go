package notes

import (
	"context"
	"fmt"
	"strings"

	"github.com/vukilis/bedocu/internal/db"
)

// Emoji usage (v6.0.0, Admin → Emojis): how many active notes contain
// `:name:`. One pass over the search index (documents_fts holds
// foldText(plainText(content)) of every active, present note on all three
// engines), so no note file is read. plainText keeps colons and every
// emoji name character except an underscore next to a non-letter
// (`:x_:` is indexed as `:x :`), so each name is looked up in the form the
// index holds it (plainToken); the form is unique per name, since only
// underscores turn into spaces and names have no spaces.

// maxEmojiName bounds the text between two colons worth a lookup.
const maxEmojiName = 32

// plainToken is `:name:` as plainText writes it into the index, without
// the outer colons.
func plainToken(name string) string {
	rs := []rune(":" + name + ":")
	inlinePlain(rs)
	return string(rs[1 : len(rs)-1])
}

// EmojiUsage counts, for each of names, the active notes whose content
// contains `:name:` (code blocks included).
func (s *Service) EmojiUsage(ctx context.Context, names []string) (map[string]int64, error) {
	out := make(map[string]int64, len(names))
	if len(names) == 0 {
		return out, nil
	}
	byToken := make(map[string]string, len(names))
	for _, n := range names {
		out[n] = 0
		byToken[foldText(plainToken(n))] = n
	}
	key := "f.rowid"
	if e := s.db.Engine(); e == db.EnginePostgres || e == db.EngineMariaDB {
		key = "f.id"
	}
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT f.content FROM documents_fts f
		JOIN documents d ON d.id = `+key+`
		WHERE d.archived_at IS NULL AND d.missing_at IS NULL`)
	if err != nil {
		return nil, fmt.Errorf("emoji usage: %w", err)
	}
	defer func() { _ = rows.Close() }()
	seen := map[string]bool{}
	for rows.Next() {
		var content string
		if err := rows.Scan(&content); err != nil {
			return nil, fmt.Errorf("emoji usage: %w", err)
		}
		clear(seen)
		for i := strings.IndexByte(content, ':'); i >= 0; {
			j := strings.IndexByte(content[i+1:], ':')
			if j < 0 {
				break
			}
			j += i + 1
			if n := j - i - 1; n >= 1 && n <= maxEmojiName {
				if name, ok := byToken[content[i+1:j]]; ok && !seen[name] {
					seen[name] = true
					out[name]++
				}
			}
			i = j // the closing colon may open the next token
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("emoji usage: %w", err)
	}
	return out, nil
}
