package httpapi

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"testing"

	"github.com/vukilis/bedocu/internal/config"
)

func TestAuthMethods(t *testing.T) {
	tests := []struct {
		name      string
		methods   []string
		want      []string
		loginCode int
	}{
		{"default", []string{config.MethodPassword}, []string{config.MethodPassword}, http.StatusOK},
		{"none", []string{}, []string{}, http.StatusForbidden},
		// Configured but not implemented yet: not offered.
		{"not implemented", []string{config.MethodPasskey}, []string{}, http.StatusForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newAuthEnv(t, false)
			cfg := config.Default()
			cfg.Auth.Methods = tt.methods
			e.h = NewRouter(Deps{Logger: slog.New(slog.DiscardHandler), DB: e.db, Auth: e.svc, Config: &cfg})

			rec := e.do(http.MethodGet, "/api/v1/auth/methods", "")
			if rec.Code != http.StatusOK {
				t.Fatalf("GET methods = %d %s", rec.Code, rec.Body)
			}
			var res AuthMethodsResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
				t.Fatal(err)
			}
			got := []string{}
			for _, m := range res.Methods {
				got = append(got, m.ID)
				if m.Label == "" {
					t.Errorf("method %s has no label", m.ID)
				}
			}
			if len(got) != len(tt.want) || (len(got) > 0 && got[0] != tt.want[0]) {
				t.Errorf("methods = %v, want %v", got, tt.want)
			}

			rec = e.do(http.MethodPost, "/api/v1/auth/login", `{"username":"admin","password":"`+testPassword+`"}`)
			if rec.Code != tt.loginCode {
				t.Errorf("password login = %d, want %d: %s", rec.Code, tt.loginCode, rec.Body)
			}
		})
	}
}
