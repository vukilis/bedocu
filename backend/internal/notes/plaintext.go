package notes

import (
	"strings"
	"unicode"
)

// plainText blanks Markdown syntax in s so the search index (and its
// snippets) hold readable text: heading and list markers, quote markers,
// emphasis and code marks, table pipes, fence lines, thematic breaks, link
// and image targets ("[text](url)" keeps only "text"), and reference
// definitions. Fenced and indented code keeps its text.
//
// Every removed rune becomes one space, so the result has the same runes at
// the same offsets as s (restoreSnippet relies on it) and still splits into
// the same lines. It is not a full CommonMark parser: it only needs to be
// good enough for an excerpt.
func plainText(s string) string {
	if s == "" {
		return s
	}
	rs := []rune(s)
	var fence rune // '`' or '~' while inside a fenced block
	fenceLen := 0
	for start := 0; start < len(rs); {
		end := start
		for end < len(rs) && rs[end] != '\n' {
			end++
		}
		line := rs[start:end]
		start = end + 1

		ind := 0
		for ind < len(line) && line[ind] == ' ' {
			ind++
		}
		if ind <= 3 {
			if c, n := fenceRun(line[ind:]); n >= 3 {
				switch {
				case fence == 0:
					fence, fenceLen = c, n
					blank(line, 0, len(line))
					continue
				case c == fence && n >= fenceLen && isBlank(line[ind+n:]):
					fence, fenceLen = 0, 0
					blank(line, 0, len(line))
					continue
				}
			}
		}
		if fence != 0 || ind >= 4 {
			continue // code: keep as is
		}
		body := line[ind:]
		if isRuleLine(body) || isTableRule(body) || isLinkDefinition(body) {
			blank(line, 0, len(line))
			continue
		}
		blockPrefix(line, ind)
		inlinePlain(line)
	}
	return string(rs)
}

func blank(rs []rune, from, to int) {
	for i := from; i < to; i++ {
		if rs[i] != '\n' {
			rs[i] = ' '
		}
	}
}

func isBlank(rs []rune) bool {
	for _, r := range rs {
		if r != ' ' && r != '\t' {
			return false
		}
	}
	return true
}

// fenceRun returns the fence character and run length at the start of rs.
func fenceRun(rs []rune) (rune, int) {
	if len(rs) == 0 || (rs[0] != '`' && rs[0] != '~') {
		return 0, 0
	}
	n := 0
	for n < len(rs) && rs[n] == rs[0] {
		n++
	}
	return rs[0], n
}

// isRuleLine: a thematic break (---, ***, ___) or a setext underline (===).
func isRuleLine(rs []rune) bool {
	var c rune
	n := 0
	for _, r := range rs {
		switch {
		case r == ' ' || r == '\t':
		case (r == '-' || r == '*' || r == '_' || r == '=') && (c == 0 || c == r):
			c = r
			n++
		default:
			return false
		}
	}
	return n >= 3 || (c == '=' && n > 0)
}

// isTableRule: a table delimiter row such as "| --- | :-: |".
func isTableRule(rs []rune) bool {
	dash, pipe := false, false
	for _, r := range rs {
		switch r {
		case '-':
			dash = true
		case '|':
			pipe = true
		case ':', ' ', '\t':
		default:
			return false
		}
	}
	return dash && pipe
}

// isLinkDefinition: "[label]: url".
func isLinkDefinition(rs []rune) bool {
	if len(rs) < 4 || rs[0] != '[' || (len(rs) > 1 && rs[1] == '^') {
		return false
	}
	j := closing(rs, 0, '[', ']')
	return j > 1 && j+1 < len(rs) && rs[j+1] == ':'
}

// blockPrefix blanks quote, heading, list and task markers at the start of
// line (from offset at).
func blockPrefix(line []rune, at int) {
	skip := func() {
		for at < len(line) && (line[at] == ' ' || line[at] == '\t') {
			at++
		}
	}
	for at < len(line) && line[at] == '>' { // nested quotes
		line[at] = ' '
		at++
		skip()
	}
	space := func(i int) bool { return i >= len(line) || line[i] == ' ' || line[i] == '\t' }
	// Heading: 1–6 '#' then space or end of line; closing #s are left.
	h := at
	for h < len(line) && line[h] == '#' {
		h++
	}
	if h > at && h-at <= 6 && space(h) {
		blank(line, at, h)
		return
	}
	// List item: -, *, + or 1. / 1) followed by a space.
	switch {
	case at < len(line) && (line[at] == '-' || line[at] == '*' || line[at] == '+') && space(at+1):
		line[at] = ' '
		at++
	default:
		d := at
		for d < len(line) && d-at < 9 && line[d] >= '0' && line[d] <= '9' {
			d++
		}
		if d == at || d >= len(line) || (line[d] != '.' && line[d] != ')') || !space(d+1) {
			return
		}
		line[d] = ' '
		at = d + 1
	}
	skip()
	// Task box: [ ] or [x].
	if at+2 < len(line) && line[at] == '[' && line[at+2] == ']' && strings.ContainsRune(" xX", line[at+1]) && space(at+3) {
		blank(line, at, at+3)
	}
}

// inlinePlain blanks inline syntax: escapes, emphasis and code marks, pipes,
// autolink brackets, and link/image syntax including the target.
func inlinePlain(line []rune) {
	alnum := func(i int) bool {
		return i >= 0 && i < len(line) && (unicode.IsLetter(line[i]) || unicode.IsNumber(line[i]))
	}
	for i := 0; i < len(line); i++ {
		switch r := line[i]; r {
		case '\\':
			// CommonMark escapes any ASCII punctuation.
			if i+1 < len(line) && line[i+1] < 128 && (unicode.IsPunct(line[i+1]) || unicode.IsSymbol(line[i+1])) {
				line[i] = ' '
				i++ // keep the escaped character
			}
		case '`', '*', '~', '|':
			line[i] = ' '
		case '_':
			// Emphasis, not snake_case.
			if !alnum(i-1) || !alnum(i+1) {
				line[i] = ' '
			}
		case '<':
			// Autolink <https://…> / <a@b.c>: keep the address, drop the brackets.
			if j := indexRune(line, i+1, '>'); j > i+1 && !strings.ContainsRune(string(line[i+1:j]), ' ') &&
				(strings.Contains(string(line[i+1:j]), ":") || strings.ContainsRune(string(line[i+1:j]), '@')) {
				line[i], line[j] = ' ', ' '
				i = j
			}
		case '[':
			j := closing(line, i, '[', ']')
			if j < 0 || j+1 >= len(line) {
				continue
			}
			var k int
			switch line[j+1] {
			case '(':
				k = closing(line, j+1, '(', ')')
			case '[':
				k = closing(line, j+1, '[', ']')
			default:
				continue
			}
			if k < 0 {
				continue
			}
			if i > 0 && line[i-1] == '!' {
				line[i-1] = ' '
			}
			line[i] = ' '
			blank(line, j, k+1) // "](target)" or "][ref]"; the text is scanned on
		}
	}
}

func indexRune(rs []rune, from int, r rune) int {
	for i := from; i < len(rs); i++ {
		if rs[i] == r {
			return i
		}
	}
	return -1
}

// closing returns the index of the bracket that closes rs[at] (open), or -1;
// backslash-escaped brackets don't count.
func closing(rs []rune, at int, open, close rune) int {
	depth := 0
	for i := at; i < len(rs); i++ {
		switch rs[i] {
		case '\\':
			i++
		case open:
			depth++
		case close:
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}
