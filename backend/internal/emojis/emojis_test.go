package emojis

import "testing"

func TestValidName(t *testing.T) {
	tests := []struct {
		name string
		want bool
	}{
		{"party", true},
		{"ship_it", true},
		{"+1", true},
		{"30", false}, // "10:30:" must never read as an emoji
		{"a1", true},
		{"x+", true},
		{"", false},
		{"Party", false},
		{"with space", false},
		{"abcdefghijklmnopqrstuvwxyz012345", true},
		{"abcdefghijklmnopqrstuvwxyz0123456", false},
	}
	for _, tt := range tests {
		if got := ValidName(tt.name); got != tt.want {
			t.Errorf("ValidName(%q) = %v, want %v", tt.name, got, tt.want)
		}
	}
}
