package sso

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestParseGroups(t *testing.T) {
	tests := []struct {
		name string
		in   any
		want []string
		ok   bool
	}{
		{"array", []any{"Dev", " ops ", "", "dev", 3.0, "QA"}, []string{"Dev", "ops", "QA"}, true},
		{"empty array", []any{}, []string{}, true},
		{"comma string", "dev, ops,qa", []string{"dev", "ops", "qa"}, true},
		{"space string", "dev ops\tqa", []string{"dev", "ops", "qa"}, true},
		{"empty string", "", []string{}, true},
		{"number", 42.0, nil, false},
		{"object", map[string]any{"a": "b"}, nil, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ParseGroups(tc.in)
			if ok != tc.ok || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("ParseGroups(%v) = %v, %v; want %v, %v", tc.in, got, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestExchangeGroups(t *testing.T) {
	tests := []struct {
		name        string
		field       string
		info        map[string]any
		wantGroups  []string
		wantPresent bool
	}{
		{"array", "groups", map[string]any{"sub": "1", "groups": []string{"a", "b"}}, []string{"a", "b"}, true},
		{"string", "roles", map[string]any{"sub": "1", "roles": "a,b"}, []string{"a", "b"}, true},
		{"empty array counts as present", "groups", map[string]any{"sub": "1", "groups": []string{}}, []string{}, true},
		{"missing", "groups", map[string]any{"sub": "1"}, nil, false},
		{"null", "groups", map[string]any{"sub": "1", "groups": nil}, nil, false},
		{"field off", "", map[string]any{"sub": "1", "groups": []string{"a"}}, nil, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/token":
					_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok", "token_type": "Bearer"})
				case "/userinfo":
					_ = json.NewEncoder(w).Encode(tc.info)
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			p := NewOAuth2(OAuth2Config{
				ClientID: "id", ClientSecret: "secret", RedirectURL: "http://localhost/cb",
				AuthURL: srv.URL + "/auth", TokenURL: srv.URL + "/token", UserinfoURL: srv.URL + "/userinfo",
				Fields: Fields{Subject: "sub", Groups: tc.field},
			})
			c, err := p.Exchange(context.Background(), "code", NewVerifier())
			if err != nil {
				t.Fatal(err)
			}
			if c.GroupsPresent != tc.wantPresent || !reflect.DeepEqual(c.Groups, tc.wantGroups) {
				t.Fatalf("groups = %v (present %v); want %v (present %v)", c.Groups, c.GroupsPresent, tc.wantGroups, tc.wantPresent)
			}
		})
	}
}
