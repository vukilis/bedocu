package httpapi

import (
	"errors"
	"io"
	"net/http"
)

// readJSONBody reads a request body of at most limit bytes and rewrites its
// object keys to snake_case (see normalizeJSONKeys), so clients may send
// camelCase, PascalCase or kebab-case field names. On failure it writes the
// error response (413 over the limit, 400 otherwise) and returns ok=false.
func readJSONBody(w http.ResponseWriter, r *http.Request, limit int64) ([]byte, bool) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			WriteError(w, http.StatusRequestEntityTooLarge, CodeBadRequest, "request body too large")
			return nil, false
		}
		WriteError(w, http.StatusBadRequest, CodeBadRequest, "invalid JSON body")
		return nil, false
	}
	return normalizeJSONKeys(data), true
}

// normalizeJSONKeys returns b with every object key converted to snake_case
// (snakeKey). Values are never touched, and keys containing escape sequences
// are left as they are. Malformed JSON is passed through for the decoder to
// reject. When no key needs a change, b itself is returned (no allocation).
//
// Every key at every depth is rewritten, so a request field must never be a
// map whose keys are user data.
func normalizeJSONKeys(b []byte) []byte {
	var out []byte // nil until the first key changes
	last := 0      // b[last:] has not been copied to out yet
	for i := 0; i < len(b); i++ {
		if b[i] != '"' {
			continue
		}
		start := i
		escaped := false
		for i++; i < len(b) && b[i] != '"'; i++ {
			if b[i] == '\\' {
				escaped = true
				i++
			}
		}
		if i >= len(b) {
			break // unterminated string
		}
		end := i // closing quote
		j := i + 1
		for j < len(b) && (b[j] == ' ' || b[j] == '\t' || b[j] == '\n' || b[j] == '\r') {
			j++
		}
		if escaped || j >= len(b) || b[j] != ':' {
			continue // a value, or a key we leave alone
		}
		key := b[start+1 : end]
		if !needsSnake(key) {
			continue
		}
		out = append(out, b[last:start+1]...)
		out = appendSnake(out, key)
		last = end
	}
	if out == nil {
		return b
	}
	return append(out, b[last:]...)
}

func needsSnake(key []byte) bool {
	for _, c := range key {
		if isUpper(c) || c == '-' {
			return true
		}
	}
	return false
}

// appendSnake appends key in snake_case: a word boundary is an upper-case
// letter after a lower-case letter or digit, or the last upper-case letter
// of a run that a lower-case letter follows (so acronyms stay one word);
// '-' becomes '_'. categoryId, CategoryID, category-id and CATEGORY_ID all
// become category_id; HTMLTitle becomes html_title.
func appendSnake(dst, key []byte) []byte {
	for i, c := range key {
		switch {
		case c == '-':
			dst = append(dst, '_')
		case isUpper(c):
			if i > 0 {
				prev := key[i-1]
				nextLower := i+1 < len(key) && isLower(key[i+1])
				if isLower(prev) || isDigit(prev) || (isUpper(prev) && nextLower) {
					dst = append(dst, '_')
				}
			}
			dst = append(dst, c+('a'-'A'))
		default:
			dst = append(dst, c)
		}
	}
	return dst
}

func isUpper(c byte) bool { return c >= 'A' && c <= 'Z' }
func isLower(c byte) bool { return c >= 'a' && c <= 'z' }
func isDigit(c byte) bool { return c >= '0' && c <= '9' }
