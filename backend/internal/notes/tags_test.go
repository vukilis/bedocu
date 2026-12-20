package notes

import (
	"reflect"
	"strings"
	"testing"
)

func TestTagNames(t *testing.T) {
	long := strings.Repeat("a", MaxTagLen)
	tests := []struct {
		name    string
		content string
		want    []string
	}{
		{"simple", "about #linux here", []string{"linux"}},
		{"nested and lower case", "#Linux/Arch", []string{"linux/arch"}},
		{"line start and dedupe", "#Go and #go, #GO", []string{"go"}},
		{"after punctuation", "(#a-b), [#c] *#d*", []string{"a-b", "c", "d"}},
		{"after a letter", "C# and foo#bar", nil},
		{"digits only", "#123 #2fa", []string{"2fa"}},
		{"followed by a non-ASCII letter", "#beleške #ok", []string{"ok"}},
		{"heading", "# Heading\n## Sub", nil},
		{"double hash", "##x", nil},
		{"fenced code", "```\n#infence\n```\n#after", []string{"after"}},
		{"inline code", "`#code` and ``#more``", nil},
		{"link target", "[a](#anchor) [b](https://x/y#z)", nil},
		{"link text", "[#label](https://x)", []string{"label"}},
		{"url fragment", "https://x.com/#frag", nil},
		{"entity", "&#35; &#x23;", nil},
		{"escaped", `\#nope`, nil},
		{"after hyphen or underscore", "a-#b c_#d", nil},
		{"reference definition", "[ref]: #target\n#real", []string{"real"}},
		{"trailing punctuation", "#tag. #tag2, #tag3!", []string{"tag", "tag2", "tag3"}},
		{"trailing separators trimmed", "#tag/ #x- #y_", []string{"tag", "x", "y"}},
		{"only separators after trim", "#1/", nil},
		{"longest tag", "#" + long, []string{long}},
		{"too long", "#" + long + "b", nil},
		{"no hash", "plain text", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tagNames(tt.content); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("tagNames(%q) = %q, want %q", tt.content, got, tt.want)
			}
		})
	}
}

func TestTagNamesCap(t *testing.T) {
	var b strings.Builder
	for i := range maxTags + 10 {
		b.WriteString(" #t")
		b.WriteString(strings.Repeat("x", i%5+1))
		b.WriteByte(byte('a' + i%26))
		b.WriteString(strings.Repeat("y", i/26+1))
	}
	if got := tagNames(b.String()); len(got) != maxTags {
		t.Errorf("len(tagNames) = %d, want %d", len(got), maxTags)
	}
}

func TestRewriteTag(t *testing.T) {
	tests := []struct {
		name, content, from, to, want string
		changed                       bool
	}{
		{"rename", "a #go b", "go", "golang", "a #golang b", true},
		{"case folded", "#Go here", "go", "rust", "#rust here", true},
		{"flat: slash is part of the name", "#linux #linux/arch", "linux", "os", "#os #linux/arch", true},
		{"flat: exact slash tag", "#linux/arch and #linux", "linux/arch", "arch", "#arch and #linux", true},
		{"trailing punctuation kept", "see #go/.", "go", "rust", "see #rust/.", true},
		{"remove", "a #go b #gopher", "go", "", "a go b #gopher", true},
		{"code skipped", "`#go` and\n```\n#go\n```\n#go", "go", "x1", "`#go` and\n```\n#go\n```\n#x1", true},
		{"link target skipped", "[x](http://h/#go) #go", "go", "x1", "[x](http://h/#go) #x1", true},
		{"reference definition skipped", "[a]: http://h/#go", "go", "x1", "[a]: http://h/#go", false},
		{"no match", "#gopher", "go", "x1", "#gopher", false},
		{"too long left alone", "#go", "go", strings.Repeat("a", MaxTagLen+1), "#go", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, changed := RewriteTag(tt.content, tt.from, tt.to)
			if got != tt.want || changed != tt.changed {
				t.Errorf("RewriteTag(%q, %q, %q) = %q, %v; want %q, %v", tt.content, tt.from, tt.to, got, changed, tt.want, tt.changed)
			}
		})
	}
}
