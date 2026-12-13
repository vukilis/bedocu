package notes

import "testing"

func TestPgTSQuery(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"", ""},
		{"  ,;  ", ""},
		{"api", "api:*"},
		{"Đorđe ćevap", "Dorde:* & ćevap:*"},
		{`a:* | !b & (c) <-> 'd'`, "a:* & b:* & c:* & d:*"}, // tsquery syntax is dropped
		{"1 2 3 4 5 6 7 8 9", "1:* & 2:* & 3:* & 4:* & 5:* & 6:* & 7:* & 8:*"},
	} {
		if got := pgTSQuery(tc.in); got != tc.want {
			t.Errorf("pgTSQuery(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
