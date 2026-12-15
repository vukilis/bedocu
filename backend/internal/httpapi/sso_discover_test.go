package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/vukilis/bedocu/internal/users"
)

func TestSSOProviderDiscover(t *testing.T) {
	s := newSSOEnv(t, ssoTestKey, nil)
	const path = "/api/v1/admin/auth/providers/discover"

	// One fake issuer per path segment; srv.URL is http://127.0.0.1:<port>.
	docs := map[string]string{}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{issuer}/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		doc, ok := docs[r.PathValue("issuer")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(doc))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	base := srv.URL
	endpoints := func(issuer string) map[string]string {
		return map[string]string{
			"issuer": issuer, "authorization_endpoint": issuer + "/auth",
			"token_endpoint": issuer + "/token", "userinfo_endpoint": issuer + "/userinfo",
		}
	}
	set := func(name string, edit func(m map[string]string)) {
		m := endpoints(base + "/" + name)
		if edit != nil {
			edit(m)
		}
		raw, _ := json.Marshal(m)
		docs[name] = string(raw)
	}
	set("ok", nil)
	set("slash", func(m map[string]string) { m["issuer"] += "/" })
	set("mismatch", func(m map[string]string) { m["issuer"] = "https://evil.example.com" })
	set("nouserinfo", func(m map[string]string) { delete(m, "userinfo_endpoint") })
	set("badendpoint", func(m map[string]string) { m["token_endpoint"] = "http://idp.example.com/token" })
	docs["badjson"] = `{"issuer":`

	body := func(issuer string) string {
		raw, _ := json.Marshal(map[string]string{"issuer": issuer})
		return string(raw)
	}
	tests := []struct {
		name   string
		issuer string
		status int
		code   string
	}{
		{"ok", base + "/ok", http.StatusOK, ""},
		{"trailing slash on both sides", base + "/slash/", http.StatusOK, ""},
		{"issuer mismatch", base + "/mismatch", http.StatusBadGateway, CodeDiscoveryFailed},
		{"no userinfo endpoint", base + "/nouserinfo", http.StatusBadRequest, CodeInvalidProvider},
		{"endpoint not https", base + "/badendpoint", http.StatusBadGateway, CodeDiscoveryFailed},
		{"bad JSON", base + "/badjson", http.StatusBadGateway, CodeDiscoveryFailed},
		{"not found", base + "/missing", http.StatusBadGateway, CodeDiscoveryFailed},
		{"plain http elsewhere", "http://idp.example.com", http.StatusBadRequest, CodeInvalidProvider},
		{"empty issuer", "", http.StatusBadRequest, CodeInvalidProvider},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := s.do(http.MethodPost, path, body(tt.issuer), s.admin)
			if rec.Code != tt.status {
				t.Fatalf("status = %d %s, want %d", rec.Code, rec.Body, tt.status)
			}
			if tt.code != "" {
				if !strings.Contains(rec.Body.String(), `"code":"`+tt.code+`"`) {
					t.Errorf("body = %s, want code %s", rec.Body, tt.code)
				}
				return
			}
			var res DiscoverResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
				t.Fatal(err)
			}
			iss := strings.TrimRight(tt.issuer, "/")
			want := DiscoverResponse{AuthURL: iss + "/auth", TokenURL: iss + "/token", UserinfoURL: iss + "/userinfo"}
			if res != want {
				t.Errorf("endpoints = %+v, want %+v", res, want)
			}
		})
	}

	// Admins only.
	if _, err := s.us.Create(context.Background(), users.CreateInput{Username: "bob", Password: "a-long-password-1"}); err != nil {
		t.Fatal(err)
	}
	bob := withCookie(newSession(s.do(http.MethodPost, "/api/v1/auth/login", `{"username":"bob","password":"a-long-password-1"}`)))
	if rec := s.do(http.MethodPost, path, body(base+"/ok"), bob); rec.Code != http.StatusForbidden {
		t.Errorf("non-admin discover = %d", rec.Code)
	}
}
