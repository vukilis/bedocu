package notes

import (
	"path"
	"regexp"
	"strings"
)

// Documents link to attachments relative to their own file
// (AGENTS.md): "_attachments/x.png" from the category root,
// "../../_attachments/x.png" from folder "api/v2". When a document moves to
// another folder those links must gain or lose "../"; when it moves to
// another category the files must be copied along (see UpdateDocument).

var (
	// Inline links and images: ](target) or ](<target>).
	inlineLinkRe = regexp.MustCompile(`\]\(\s*(<[^>\n]*>|[^\s)]+)`)
	// Reference definitions: [id]: target, up to 3 spaces of indent.
	refDefRe = regexp.MustCompile(`^ {0,3}\[[^\]\n]+\]:[ \t]*(<[^>\n]*>|\S+)`)
	// Opening or closing code fence (``` or ~~~, up to 3 spaces of indent).
	fenceRe = regexp.MustCompile("^ {0,3}(```+|~~~+)")
)

// attachmentName returns the stored name a link target points to when it
// resolves, from a document in folder, to <category>/_attachments/<name>.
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
// blocks and links that don't resolve into the category's _attachments/ are
// left alone.
func RebaseAttachmentLinks(content, from, to string) (string, []string) {
	if !strings.Contains(content, AttachmentsDir+"/") {
		return content, nil
	}
	var (
		out   strings.Builder
		names []string
		seen  = map[string]bool{}
		fence string // the open fence marker, "" outside code blocks
	)
	out.Grow(len(content) + 64)
	rewrite := func(line string, re *regexp.Regexp) string {
		locs := re.FindAllStringSubmatchIndex(line, -1)
		if locs == nil {
			return line
		}
		var b strings.Builder
		last := 0
		for _, l := range locs {
			start, end := l[2], l[3]
			target, open, close := line[start:end], "", ""
			if strings.HasPrefix(target, "<") {
				target, open, close = target[1:len(target)-1], "<", ">"
			}
			name, suffix := attachmentName(from, target)
			if name == "" {
				continue
			}
			if !seen[name] {
				seen[name] = true
				names = append(names, name)
			}
			b.WriteString(line[last:start])
			b.WriteString(open + attachmentLink(to, name) + suffix + close)
			last = end
		}
		b.WriteString(line[last:])
		return b.String()
	}
	for line := range strings.SplitAfterSeq(content, "\n") {
		if m := fenceRe.FindStringSubmatch(line); m != nil {
			marker := m[1]
			switch {
			case fence == "":
				fence = marker
			case marker[0] == fence[0] && len(marker) >= len(fence) &&
				strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), string(marker[0]))) == "":
				fence = ""
			}
			out.WriteString(line)
			continue
		}
		if fence != "" {
			out.WriteString(line)
			continue
		}
		out.WriteString(rewrite(rewrite(line, refDefRe), inlineLinkRe))
	}
	return out.String(), names
}
