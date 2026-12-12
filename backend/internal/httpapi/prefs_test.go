package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/prefs"
)

func newPrefsEnv(t *testing.T) (*authEnv, string) {
	t.Helper()
	e := newAuthEnv(t, false)
	e.h = NewRouter(Deps{DB: e.db, Auth: e.svc, Prefs: prefs.NewService(e.db, config.Default().Defaults)})
	rec := e.do(http.MethodPost, "/api/v1/auth/login", goodLogin)
	c := sessionCookie(t, rec)
	if rec.Code != http.StatusOK || c == nil {
		t.Fatalf("login: %d %s", rec.Code, rec.Body)
	}
	return e, c.Value
}

func decodePrefs(t *testing.T, body []byte) prefs.Preferences {
	t.Helper()
	var p prefs.Preferences
	if err := json.Unmarshal(body, &p); err != nil {
		t.Fatalf("decode %q: %v", body, err)
	}
	return p
}

func TestGetPreferences(t *testing.T) {
	e, cookie := newPrefsEnv(t)
	defaults := prefs.NewService(nil, config.Default().Defaults).Defaults()

	if rec := e.do(http.MethodGet, "/api/v1/me/preferences", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d, want 401", rec.Code)
	}

	rec := e.do(http.MethodGet, "/api/v1/me/preferences", "", withCookie(cookie))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET: %d %s", rec.Code, rec.Body)
	}
	if got := decodePrefs(t, rec.Body.Bytes()); got != defaults {
		t.Errorf("no row: got %+v, want defaults %+v", got, defaults)
	}

	// A stored row overrides the defaults; NULL columns keep them.
	if _, err := e.db.WriteDB.ExecContext(t.Context(),
		`INSERT INTO user_preferences (user_id, theme, autosave, note_text_size, updated_at)
		 SELECT id, 'dark', 0, 20, 1 FROM users WHERE username = 'admin'`); err != nil {
		t.Fatal(err)
	}
	rec = e.do(http.MethodGet, "/api/v1/me/preferences", "", withCookie(cookie))
	want := defaults
	want.Theme, want.Autosave, want.NoteTextSize = "dark", false, 20
	if got := decodePrefs(t, rec.Body.Bytes()); got != want {
		t.Errorf("with row: got %+v, want %+v", got, want)
	}
}

func TestPatchPreferences(t *testing.T) {
	e, cookie := newPrefsEnv(t)
	tests := []struct {
		name      string
		body      string
		opts      []reqOpt
		want      int
		wantTheme string
	}{
		{"anonymous", `{"theme":"dark"}`, nil, http.StatusUnauthorized, ""},
		{"no CSRF header", `{"theme":"dark"}`, []reqOpt{withCookie(cookie), noCSRFHeader()}, http.StatusForbidden, ""},
		{"invalid theme", `{"theme":"neon"}`, []reqOpt{withCookie(cookie)}, http.StatusBadRequest, ""},
		{"unknown field", `{"color":"red"}`, []reqOpt{withCookie(cookie)}, http.StatusBadRequest, ""},
		{"invalid date format", `{"date_format":"DD/MM/YY"}`, []reqOpt{withCookie(cookie)}, http.StatusBadRequest, ""},
		{"invalid syntax theme", `{"syntax_theme":"neon"}`, []reqOpt{withCookie(cookie)}, http.StatusBadRequest, ""},
		{"invalid toc position", `{"toc_position":"top"}`, []reqOpt{withCookie(cookie)}, http.StatusBadRequest, ""},
		{"text size too small", `{"note_text_size":9}`, []reqOpt{withCookie(cookie)}, http.StatusBadRequest, ""},
		{"text size too large", `{"note_text_size":33}`, []reqOpt{withCookie(cookie)}, http.StatusBadRequest, ""},
		{"empty", `{}`, []reqOpt{withCookie(cookie)}, http.StatusBadRequest, ""},
		{"dark", `{"theme":"dark"}`, []reqOpt{withCookie(cookie)}, http.StatusOK, "dark"},
		{"light", `{"theme":"light"}`, []reqOpt{withCookie(cookie)}, http.StatusOK, "light"},
		// Keys in other cases are rewritten to snake_case before the strict decode.
		{"camelCase key", `{"syntaxTheme":"nord","theme":"dark"}`, []reqOpt{withCookie(cookie)}, http.StatusOK, "dark"},
		{"PascalCase key", `{"NoteTextSize":18,"Theme":"light"}`, []reqOpt{withCookie(cookie)}, http.StatusOK, "light"},
		{"kebab-case key", `{"first-day-of-week":"sunday","theme":"dark"}`, []reqOpt{withCookie(cookie)}, http.StatusOK, "dark"},
		{"unknown camelCase field", `{"fontColor":"red"}`, []reqOpt{withCookie(cookie)}, http.StatusBadRequest, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := e.do(http.MethodPatch, "/api/v1/me/preferences", tt.body, tt.opts...)
			if rec.Code != tt.want {
				t.Fatalf("status %d, want %d: %s", rec.Code, tt.want, rec.Body)
			}
			if tt.wantTheme == "" {
				return
			}
			if got := decodePrefs(t, rec.Body.Bytes()).Theme; got != tt.wantTheme {
				t.Errorf("PATCH response theme %q, want %q", got, tt.wantTheme)
			}
			rec = e.do(http.MethodGet, "/api/v1/me/preferences", "", withCookie(cookie))
			if got := decodePrefs(t, rec.Body.Bytes()).Theme; got != tt.wantTheme {
				t.Errorf("GET after PATCH theme %q, want %q", got, tt.wantTheme)
			}
		})
	}
}

func TestPatchPreferencesAllFields(t *testing.T) {
	e, cookie := newPrefsEnv(t)
	body := `{"theme":"dark","date_format":"YYYY-MM-DD","time_format":"12h","first_day_of_week":"sunday",` +
		`"autosave":false,"note_text_size":20,"syntax_theme":"nord","viewer_insights":false,"silent_notifications":true,"toc_position":"left"}`
	rec := e.do(http.MethodPatch, "/api/v1/me/preferences", body, withCookie(cookie))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	want := prefs.Preferences{
		Theme: "dark", DateFormat: "YYYY-MM-DD", TimeFormat: "12h", FirstDayOfWeek: "sunday",
		Autosave: false, NoteTextSize: 20, SyntaxTheme: "nord", SilentNotifications: true, TocPosition: "left",
	}
	if got := decodePrefs(t, rec.Body.Bytes()); got != want {
		t.Fatalf("PATCH response %+v, want %+v", got, want)
	}
	// A partial patch keeps everything else.
	rec = e.do(http.MethodPatch, "/api/v1/me/preferences", `{"time_format":"24h"}`, withCookie(cookie))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	want.TimeFormat = "24h"
	rec = e.do(http.MethodGet, "/api/v1/me/preferences", "", withCookie(cookie))
	if got := decodePrefs(t, rec.Body.Bytes()); got != want {
		t.Fatalf("GET after partial PATCH %+v, want %+v", got, want)
	}
}
