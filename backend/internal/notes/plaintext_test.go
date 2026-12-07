package notes

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestPlainText(t *testing.T) {
	// Collapse spaces so cases read like the excerpt the user sees.
	squash := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	tests := []struct{ name, in, want string }{
		{"empty", "", ""},
		{"heading", "## Uvod u API", "Uvod u API"},
		{"heading needs space", "#hashtag", "#hashtag"},
		{"emphasis", "**bold**, *it*, ~~del~~ and _em_", "bold , it , del and em"},
		{"snake_case kept", "call my_func_name now", "call my_func_name now"},
		{"inline code", "run `go test` here", "run go test here"},
		{"link", "see [the docs](https://example.com/a?b=c) now", "see the docs now"},
		{"image", "![Šema baze](../_attachments/1-sema.png)", "Šema baze"},
		{"nested link text", "[**bold** link](x)", "bold link"},
		{"reference link", "[text][ref] and [ref]: https://x.y", "text and [ref]: https://x.y"},
		{"link definition line", "[ref]: https://example.com", ""},
		{"brackets without target", "array[0] and [note]", "array[0] and [note]"},
		{"autolink", "mail <a@b.rs> or <https://x.rs>", "mail a@b.rs or https://x.rs"},
		{"escape", `1\*2 and \[x\]`, "1 *2 and [x ]"},
		{"quote list task", "> - [x] gotovo\n> 2. drugi", "gotovo\n2 drugi"},
		{"table", "| a | b |\n| --- | :-: |\n| 1 | 2 |", "a b\n1 2"},
		{"rules", "Naslov\n===\ntext\n---\n***", "Naslov\ntext"},
		{"fenced code keeps text", "```go\nx := a*b // `q`\n```\nafter", "x := a*b // `q`\nafter"},
		{"tilde fence", "~~~\n# not a heading\n~~~", "# not a heading"},
		{"indented code", "    **raw**", "**raw**"},
		{"unclosed fence", "```\n*a*", "*a*"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := plainText(tt.in)
			if utf8.RuneCountInString(got) != utf8.RuneCountInString(tt.in) ||
				strings.Count(got, "\n") != strings.Count(tt.in, "\n") {
				t.Fatalf("runes/lines not preserved: %q → %q", tt.in, got)
			}
			var lines []string
			for l := range strings.SplitSeq(got, "\n") {
				if l = squash(l); l != "" {
					lines = append(lines, l)
				}
			}
			if s := strings.Join(lines, "\n"); s != tt.want {
				t.Fatalf("plainText(%q) = %q, want %q", tt.in, s, tt.want)
			}
		})
	}
}
