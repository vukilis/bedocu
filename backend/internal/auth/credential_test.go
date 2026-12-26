package auth

import (
	"slices"
	"testing"
)

func TestScopes(t *testing.T) {
	s := ParseScopes([]string{"tags:read", "documents:write", "documents:read", "tags:read"})
	if want := (Scopes{"documents:write", "tags:read"}); !slices.Equal(s, want) {
		t.Fatalf("normalized = %v, want %v", s, want)
	}
	if got := ScopesFromString(s.String()); !slices.Equal(got, s) {
		t.Errorf("round trip = %v", got)
	}
	for scope, want := range map[string]bool{
		"documents:read": true, "documents:write": true, "tags:read": true, "tags:write": false,
		"projects:read": false, "documents": false, "": false,
	} {
		if s.Allows(scope) != want {
			t.Errorf("Allows(%q) = %v", scope, !want)
		}
	}
	if len(ScopesFromString("")) != 0 {
		t.Error("empty string has scopes")
	}
}
