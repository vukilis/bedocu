package notes

import (
	"strings"
	"testing"
)

func TestMakeSnippet(t *testing.T) {
	long := strings.Repeat("filler ", 40)
	tests := []struct {
		name, content, query, want string
	}{
		{"empty", "", "x", ""},
		{"no hit: start", "one two three", "zzz", "one two three"},
		{"short, whole", "Install the agent now", "agent", "Install the \x02agent\x03 now"},
		{"prefix and accents", "Café crème brûlée", "cafe bru", "\x02Café\x03 crème \x02brûlée\x03"},
		{"cut both ends", long + "the deploy step " + long, "deploy",
			"\x01filler filler filler filler filler filler the \x02deploy\x03 step filler filler filler filler filler filler filler\x01"},
		{"cut at start only", long + "end word", "word",
			"\x01filler filler filler filler filler filler filler filler filler filler filler filler filler filler end \x02word\x03"},
		{"most distinct terms win", "alpha " + long + "alpha beta", "alpha beta",
			"\x01filler filler filler filler filler filler filler filler filler filler filler filler filler filler \x02alpha\x03 \x02beta\x03"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			terms := ftsTerms(tc.query)
			keys := make([]string, len(terms))
			for i, w := range terms {
				keys[i] = matchKey(w)
			}
			if got := makeSnippet(tc.content, keys); got != tc.want {
				t.Errorf("makeSnippet(%q) =\n%q\nwant\n%q", tc.query, got, tc.want)
			}
		})
	}
}

func TestMariaDBBoolean(t *testing.T) {
	terms := ftsTerms(`+foo* "bar" -baz~ (qux) Đak`)
	if got, want := mariadbBoolean(terms, true), "+foo* +bar* +baz* +qux* +Dak*"; got != want {
		t.Errorf("required = %q, want %q", got, want)
	}
	if got, want := mariadbBoolean(terms, false), "foo* bar* baz* qux* Dak*"; got != want {
		t.Errorf("ranking = %q, want %q", got, want)
	}
}
