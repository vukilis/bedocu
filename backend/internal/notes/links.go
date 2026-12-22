package notes

import (
	"path"
	"regexp"
	"strings"
)

// Documents link to attachments relative to their own file
// (AGENTS.md): "_attachments/x.png" from the project root,
// "../../_attachments/x.png" from dir "api/v2" (collection "api", folder
// "v2"); _attachments/ is at the project level. When a document moves to
// another depth those links must gain or lose "../"; when it moves to
// another project the files must be copied along (see UpdateDocument).
// The "folder" arguments below are dirs relative to the project.

var (
	// Inline links and images: ](target) or ](<target>).
	inlineLinkRe = regexp.MustCompile(`\]\(\s*(<[^>\n]*>|[^\s)]+)`)
	// Reference definitions: [id]: target, up to 3 spaces of indent.
	refDefRe = regexp.MustCompile(`^ {0,3}\[[^\]\n]+\]:[ \t]*(<[^>\n]*>|\S+)`)
	// Opening or closing code fence (``` or ~~~, up to 3 spaces of indent).
	fenceRe = regexp.MustCompile("^ {0,3}(```+|~~~+)")
)

// attachmentName returns the stored name a link target points to when it
// resolves, from a document in folder, to <project>/_attachments/<name>.
// Targets with a scheme, an absolute path or anything else return "".
func attachmentName(folder, target string) (name, suffix string) {
	t := target
	if i := strings.IndexAny(t, "?#"); i >= 0 {
		t, suffix = t[:i], t[i:]
	}
	if !strings.Contains(t, AttachmentsDir+"/") || strings.HasPrefix(t, "/") || strings.Contains(t, ":") {
		return "", ""
	}
	clean := path.Clean(path.Join(folder, t))
	rest, ok := strings.CutPrefix(clean, AttachmentsDir+"/")
	if !ok || rest == "" || strings.Contains(rest, "/") {
		return "", ""
	}
	return rest, suffix
}

// attachmentLink is the canonical link from a document in folder to an attachment.
func attachmentLink(folder, name string) string {
	depth := 0
	if folder != "" {
		depth = strings.Count(folder, "/") + 1
	}
	return strings.Repeat("../", depth) + AttachmentsDir + "/" + name
}

// RebaseAttachmentLinks rewrites the attachment links of a document that
// moves from folder from to folder to, and returns the stored names of every
// attachment it links to (in order of first use). Links inside fenced code
// blocks and links that don't resolve into the project's _attachments/ are
// left alone.
func RebaseAttachmentLinks(content, from, to string) (string, []string) {
	if !strings.Contains(content, AttachmentsDir+"/") {
		return content, nil
	}
	var (
		names []string
		seen  = map[string]bool{}
	)
	out := mapLinkTargets(content, func(target string) (string, bool) {
		name, suffix := attachmentName(from, target)
		if name == "" {
			return "", false
		}
		if !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
		return attachmentLink(to, name) + suffix, true
	})
	return out, names
}

// mapLinkTargets calls fn with the target of every inline link, image and
// reference definition outside fenced code blocks and inline code spans (without the <> of an
// angle-bracketed target). When fn returns ok, its result replaces the
// target (brackets kept). Content without a change is returned as is.
func mapLinkTargets(content string, fn func(target string) (string, bool)) string {
	var (
		out     strings.Builder
		fence   string // the open fence marker, "" outside code blocks
		changed bool
	)
	out.Grow(len(content) + 64)
	rewrite := func(line string, re *regexp.Regexp) string {
		locs := re.FindAllStringSubmatchIndex(line, -1)
		if locs == nil {
			return line
		}
		var (
			b     strings.Builder
			spans [][2]int
		)
		if strings.Contains(line, "`") {
			spans = codeSpans(line)
		}
		last := 0
		for _, l := range locs {
			start, end := l[2], l[3]
			if inSpans(spans, l[0]) {
				continue // inside an inline code span: text, not a link
			}
			target, open, close := line[start:end], "", ""
			if strings.HasPrefix(target, "<") {
				target, open, close = target[1:len(target)-1], "<", ">"
			}
			repl, ok := fn(target)
			if !ok || repl == target {
				continue
			}
			changed = true
			b.WriteString(line[last:start])
			b.WriteString(open + repl + close)
			last = end
		}
		if last == 0 {
			return line
		}
		b.WriteString(line[last:])
		return b.String()
	}
	forEachLine(content, func(line string, code bool) {
		if code {
			out.WriteString(line)
			return
		}
		out.WriteString(rewrite(rewrite(line, refDefRe), inlineLinkRe))
	}, &fence)
	if !changed {
		return content
	}
	return out.String()
}

// codeSpans returns the [start, end) byte ranges of the inline code spans
// of line: a run of n backticks opens a span that the next run of exactly n
// backticks closes; a run without a closing one is literal text.
func codeSpans(line string) [][2]int {
	var out [][2]int
	run := func(i int) int { // length of the backtick run at i
		j := i
		for j < len(line) && line[j] == '`' {
			j++
		}
		return j - i
	}
	for i := 0; i < len(line); {
		if line[i] != '`' {
			i++
			continue
		}
		n := run(i)
		closed := false
		for j := i + n; j < len(line); {
			if line[j] != '`' {
				j++
				continue
			}
			m := run(j)
			if m == n {
				out = append(out, [2]int{i, j + m})
				i, closed = j+m, true
				break
			}
			j += m
		}
		if !closed {
			i += n
		}
	}
	return out
}

// inSpans reports whether byte offset i lies inside one of spans.
func inSpans(spans [][2]int, i int) bool {
	for _, s := range spans {
		if i >= s[0] && i < s[1] {
			return true
		}
	}
	return false
}

// forEachLine calls fn with every line of content (newline included) and
// whether it belongs to a fenced code block (fence lines count as code).
func forEachLine(content string, fn func(line string, code bool), fence *string) {
	for line := range strings.SplitAfterSeq(content, "\n") {
		if m := fenceRe.FindStringSubmatch(line); m != nil {
			marker := m[1]
			switch {
			case *fence == "":
				*fence = marker
			case marker[0] == (*fence)[0] && len(marker) >= len(*fence) &&
				strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), string(marker[0]))) == "":
				*fence = ""
			}
			fn(line, true)
			continue
		}
		fn(line, *fence != "")
	}
}
