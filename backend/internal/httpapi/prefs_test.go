package httpapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/audit"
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
	if got := decodePrefs(t, rec.Body.Bytes()); !reflect.DeepEqual(got, defaults) {
		t.Errorf("no row: got %+v, want defaults %+v", got, defaults)
	}

	// A stored row overrides the defaults; NULL columns keep them.
	if _, err := e.db.Writer().ExecContext(t.Context(),
		`INSERT INTO user_preferences (user_id, theme, autosave, note_text_size, updated_at)
		 SELECT id, 'dark', false, 20, 1 FROM users WHERE username = 'admin'`); err != nil {
		t.Fatal(err)
	}
	rec = e.do(http.MethodGet, "/api/v1/me/preferences", "", withCookie(cookie))
	want := defaults
	want.Theme, want.Autosave, want.NoteTextSize = "dark", false, 20
	if got := decodePrefs(t, rec.Body.Bytes()); !reflect.DeepEqual(got, want) {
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
		`"autosave":false,"note_text_size":20,"syntax_theme":"nord","viewer_insights":false,"silent_notifications":true,"toc_position":"left","pinned_tabs":"icon","show_tabs":true,"tabs_mode":"compact",` +
		`"note_width":"wide","note_font":"serif","editor_text_size":14,"editor_line_numbers":true,"editor_word_wrap":false,"new_note_type":"install","sidebar_calendar":false,"sidebar_templates":true,"sidebar_density":"compact","embeds_autoload":true,` +
		`"brand_name":"Mine","brand_description":"About"}`
	rec := e.do(http.MethodPatch, "/api/v1/me/preferences", body, withCookie(cookie))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	want := prefs.Preferences{
		Theme: "dark", DateFormat: "YYYY-MM-DD", TimeFormat: "12h", FirstDayOfWeek: "sunday",
		Autosave: false, NoteTextSize: 20, SyntaxTheme: "nord", SilentNotifications: true, TocPosition: "left", PinnedTabs: "icon", ShowTabs: true, TabsMode: "compact",
		NoteWidth: "wide", NoteFont: "serif", EditorTextSize: 14, EditorLineNumbers: true, NewNoteType: "install", SidebarTemplates: true, SidebarDensity: "compact", EmbedsAutoload: true,
		Shortcuts: map[string]string{}, ColorTheme: "neutral", StartView: "home",
		NotifyMention: "in_app", NotifyChange: "in_app", BrandName: "Mine", BrandDescription: "About",
	}
	if got := decodePrefs(t, rec.Body.Bytes()); !reflect.DeepEqual(got, want) {
		t.Fatalf("PATCH response %+v, want %+v", got, want)
	}
	// A partial patch keeps everything else.
	rec = e.do(http.MethodPatch, "/api/v1/me/preferences", `{"time_format":"24h"}`, withCookie(cookie))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	want.TimeFormat = "24h"
	rec = e.do(http.MethodGet, "/api/v1/me/preferences", "", withCookie(cookie))
	if got := decodePrefs(t, rec.Body.Bytes()); !reflect.DeepEqual(got, want) {
		t.Fatalf("GET after partial PATCH %+v, want %+v", got, want)
	}
}

func TestPreferencesShortcuts(t *testing.T) {
	e := newAuthEnv(t, false)
	auditLog := audit.New(e.db, audit.Options{Logger: slog.New(slog.DiscardHandler), FlushInterval: time.Hour})
	t.Cleanup(func() { _ = auditLog.Close(context.Background()) })
	e.h = NewRouter(Deps{DB: e.db, Auth: e.svc, Prefs: prefs.NewService(e.db, config.Default().Defaults), Audit: auditLog})
	rec := e.do(http.MethodPost, "/api/v1/auth/login", goodLogin)
	c := sessionCookie(t, rec)
	if rec.Code != http.StatusOK || c == nil {
		t.Fatalf("login: %d %s", rec.Code, rec.Body)
	}
	cookie := withCookie(c.Value)

	shortcutsOf := func(body []byte) json.RawMessage {
		t.Helper()
		var p struct {
			Shortcuts json.RawMessage `json:"shortcuts"`
		}
		if err := json.Unmarshal(body, &p); err != nil {
			t.Fatal(err)
		}
		return p.Shortcuts
	}
	// A fresh user has no overrides: an empty object, never null.
	rec = e.do(http.MethodGet, "/api/v1/me/preferences", "", cookie)
	if got := string(shortcutsOf(rec.Body.Bytes())); got != "{}" {
		t.Fatalf("fresh user shortcuts = %s, want {}", got)
	}

	// Snake_case action ids survive the key normalization unchanged.
	steps := []struct {
		body, want string
		code       int
	}{
		{`{"shortcuts":{"toggle_sidebar":"Mod+Shift+B","h1":""}}`, `{"h1":"","toggle_sidebar":"Mod+Shift+B"}`, http.StatusOK},
		{`{"shortcuts":{"bold":"Mod+Alt+1"}}`, `{"bold":"Mod+Alt+1"}`, http.StatusOK}, // replaces the whole map
		{`{"shortcuts":{"bold":"Ctrl+B"}}`, `{"bold":"Mod+Alt+1"}`, http.StatusBadRequest},
		{`{"shortcuts":{"nope":"Mod+B"}}`, `{"bold":"Mod+Alt+1"}`, http.StatusBadRequest},
		{`{"shortcuts":{}}`, `{}`, http.StatusOK}, // clears
	}
	for _, st := range steps {
		rec := e.do(http.MethodPatch, "/api/v1/me/preferences", st.body, cookie)
		if rec.Code != st.code {
			t.Fatalf("PATCH %s: %d %s", st.body, rec.Code, rec.Body)
		}
		rec = e.do(http.MethodGet, "/api/v1/me/preferences", "", cookie)
		if got := string(shortcutsOf(rec.Body.Bytes())); got != st.want {
			t.Errorf("after PATCH %s: shortcuts = %s, want %s", st.body, got, st.want)
		}
	}

	// Each effective change is audit-logged with "shortcuts" among the changed names.
	if err := auditLog.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	rows, err := e.db.Reader().QueryContext(context.Background(),
		"SELECT meta_json FROM audit_logs WHERE action = 'preferences_update' ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	n := 0
	for rows.Next() {
		var meta string
		if err := rows.Scan(&meta); err != nil {
			t.Fatal(err)
		}
		if meta != `{"changed":["shortcuts"]}` {
			t.Errorf("audit meta = %s", meta)
		}
		n++
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if n != 3 {
		t.Errorf("%d preferences_update entries, want 3", n)
	}
}
