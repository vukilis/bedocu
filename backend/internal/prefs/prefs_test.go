package prefs

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"strings"
	"testing"

	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/db/dbtest"
	"github.com/vukilis/bedocu/internal/db/gen"
)

func newTestService(t *testing.T) (*Service, int64) {
	t.Helper()
	ctx := context.Background()
	d := dbtest.Open(t)
	u, err := d.Write.CreateUser(ctx, gen.CreateUserParams{Username: "alice", PasswordHash: "x", Now: 1})
	if err != nil {
		t.Fatal(err)
	}
	return NewService(d, config.Default().Defaults), u.ID
}

func ptr[T any](v T) *T { return &v }

func TestGet(t *testing.T) {
	defaults := NewService(nil, config.Default().Defaults).Defaults()
	tests := []struct {
		name string
		row  *gen.UserPreference // nil = no row
		want func(p *Preferences)
	}{
		{"no row uses defaults", nil, func(*Preferences) {}},
		{"all NULL uses defaults", &gen.UserPreference{}, func(*Preferences) {}},
		{
			"row overrides",
			&gen.UserPreference{
				Theme: ptr("dark"), DateFormat: ptr("YYYY-MM-DD"), TimeFormat: ptr("12h"),
				FirstDayOfWeek: ptr("sunday"), Autosave: ptr(false), NoteTextSize: ptr[int64](20),
				SyntaxTheme: ptr("nord"), ViewerInsights: ptr(false), SilentNotifications: ptr(true),
				TocPosition: ptr("left"),
			},
			func(p *Preferences) {
				*p = Preferences{
					Theme: "dark", DateFormat: "YYYY-MM-DD", TimeFormat: "12h",
					FirstDayOfWeek: "sunday", Autosave: false, NoteTextSize: 20, SyntaxTheme: "nord",
					ViewerInsights: false, SilentNotifications: true, TocPosition: "left", PinnedTabs: "short", ShowTabs: true, TabsMode: "normal",
					NoteWidth: "normal", NoteFont: "sans", EditorWordWrap: true, NewNoteType: "documentation",
					SidebarCalendar: true, SidebarTemplates: true, SidebarDensity: "normal",
					Shortcuts: map[string]string{}, ColorTheme: "neutral", StartView: "home",
					NotifyMention: "in_app", NotifyChange: "in_app", BrandName: DefaultBrandName,
					BrandDescription: DefaultBrandDescription,
				}
			},
		},
		{
			"partial row",
			&gen.UserPreference{Theme: ptr("light"), NoteTextSize: ptr[int64](12)},
			func(p *Preferences) { p.Theme, p.NoteTextSize = "light", 12 },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			s, uid := newTestService(t)
			if r := tt.row; r != nil {
				_, err := s.db.Writer().ExecContext(ctx,
					`INSERT INTO user_preferences (user_id, theme, date_format, time_format, first_day_of_week,
					 autosave, note_text_size, syntax_theme, viewer_insights, silent_notifications, toc_position, updated_at)
					 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1)`,
					uid, r.Theme, r.DateFormat, r.TimeFormat, r.FirstDayOfWeek, r.Autosave, r.NoteTextSize, r.SyntaxTheme, r.ViewerInsights,
					r.SilentNotifications, r.TocPosition)
				if err != nil {
					t.Fatal(err)
				}
			}
			got, err := s.Get(ctx, uid)
			if err != nil {
				t.Fatal(err)
			}
			want := defaults
			tt.want(&want)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("got %+v, want %+v", got, want)
			}
		})
	}
}

func TestSetTheme(t *testing.T) {
	ctx := context.Background()
	s, uid := newTestService(t)

	if _, err := s.SetTheme(ctx, uid, "neon"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid theme: err = %v, want ErrInvalid", err)
	}
	for _, theme := range []string{"dark", "light"} { // insert, then update
		p, err := s.SetTheme(ctx, uid, theme)
		if err != nil {
			t.Fatal(err)
		}
		if p.Theme != theme || p.DateFormat != s.Defaults().DateFormat {
			t.Errorf("after SetTheme(%q): %+v", theme, p)
		}
	}
}

func TestUpdate(t *testing.T) {
	ctx := context.Background()
	s, uid := newTestService(t)

	// Setting a value equal to the default stores it but changes nothing effective.
	p, changed, err := s.Update(ctx, uid, Patch{Theme: ptr("system"), NoteTextSize: ptr(20), SyntaxTheme: ptr("nord")})
	if err != nil {
		t.Fatal(err)
	}
	if p.NoteTextSize != 20 || p.SyntaxTheme != "nord" || p.Theme != "system" {
		t.Fatalf("after update: %+v", p)
	}
	if strings.Join(changed, ",") != "note_text_size,syntax_theme" {
		t.Errorf("changed = %v", changed)
	}
	// Later patches keep earlier values.
	p, changed, err = s.Update(ctx, uid, Patch{Autosave: ptr(false)})
	if err != nil || p.NoteTextSize != 20 || p.Autosave || strings.Join(changed, ",") != "autosave" {
		t.Fatalf("second update: %v %+v %v", err, p, changed)
	}

	var inv *InvalidError
	for _, patch := range []Patch{
		{DateFormat: ptr("YY")}, {TimeFormat: ptr("13h")}, {FirstDayOfWeek: ptr("friday")},
		{NoteTextSize: ptr(100)}, {SyntaxTheme: ptr("")}, {TocPosition: ptr("top")}, {PinnedTabs: ptr("tiny")}, {TabsMode: ptr("tiny")}, {TocPosition: ptr("")},
	} {
		if _, _, err := s.Update(ctx, uid, patch); !errors.As(err, &inv) || !errors.Is(err, ErrInvalid) {
			t.Errorf("Update(%+v) err = %v, want InvalidError", patch, err)
		}
	}
	p, changed, err = s.Update(ctx, uid, Patch{TocPosition: ptr("off")})
	if err != nil || p.TocPosition != "off" || strings.Join(changed, ",") != "toc_position" {
		t.Fatalf("toc_position update: %v %+v %v", err, p, changed)
	}
	p, changed, err = s.Update(ctx, uid, Patch{PinnedTabs: ptr("full")})
	if err != nil || p.PinnedTabs != "full" || p.TocPosition != "off" || strings.Join(changed, ",") != "pinned_tabs" {
		t.Fatalf("pinned_tabs update: %v %+v %v", err, p, changed)
	}
	p, changed, err = s.Update(ctx, uid, Patch{ShowTabs: ptr(false)})
	if err != nil || p.ShowTabs || strings.Join(changed, ",") != "show_tabs" {
		t.Fatalf("show_tabs update: %v %+v %v", err, p, changed)
	}
	p, changed, err = s.Update(ctx, uid, Patch{TabsMode: ptr("compact")})
	if err != nil || p.TabsMode != "compact" || p.PinnedTabs != "full" || strings.Join(changed, ",") != "tabs_mode" {
		t.Fatalf("tabs_mode update: %v %+v %v", err, p, changed)
	}
	if (Patch{TabsMode: ptr("normal")}).Empty() {
		t.Fatal("patch with tabs_mode is empty")
	}
	if (Patch{ShowTabs: ptr(false)}).Empty() {
		t.Fatal("patch with show_tabs is empty")
	}
	if (Patch{PinnedTabs: ptr("icon")}).Empty() {
		t.Fatal("patch with pinned_tabs is empty")
	}
	if !(Patch{}).Empty() || (Patch{Autosave: ptr(true)}).Empty() || (Patch{TocPosition: ptr("left")}).Empty() {
		t.Error("Empty")
	}
}

func TestUpdateReadingAndSidebar(t *testing.T) {
	ctx := context.Background()
	s, uid := newTestService(t)
	set := Patch{
		NoteWidth: ptr("full"), NoteFont: ptr("mono"), EditorTextSize: ptr(14), EditorLineNumbers: ptr(true),
		EditorWordWrap: ptr(false), NewNoteType: ptr("todo"), SidebarCalendar: ptr(false),
		SidebarTemplates: ptr(false), SidebarDensity: ptr("compact"), EmbedsAutoload: ptr(true),
	}
	names := "note_width,note_font,editor_text_size,editor_line_numbers,editor_word_wrap,new_note_type,sidebar_calendar,sidebar_templates,sidebar_density,embeds_autoload"
	want := s.Defaults()
	want.NoteWidth, want.NoteFont, want.EditorTextSize, want.EditorLineNumbers = "full", "mono", 14, true
	want.EditorWordWrap, want.NewNoteType, want.SidebarCalendar = false, "todo", false
	want.SidebarTemplates, want.SidebarDensity, want.EmbedsAutoload = false, "compact", true
	p, changed, err := s.Update(ctx, uid, set)
	if err != nil || !reflect.DeepEqual(p, want) || strings.Join(changed, ",") != names {
		t.Fatalf("update: %v %+v %v", err, p, changed)
	}
	// Another preference keeps them; 0 makes the editor follow the note text size again.
	p, changed, err = s.Update(ctx, uid, Patch{EditorTextSize: ptr(0)})
	if want.EditorTextSize = 0; err != nil || !reflect.DeepEqual(p, want) || strings.Join(changed, ",") != "editor_text_size" {
		t.Fatalf("editor_text_size 0: %v %+v %v", err, p, changed)
	}
	for _, one := range []Patch{
		{NoteWidth: set.NoteWidth}, {NoteFont: set.NoteFont}, {EditorTextSize: set.EditorTextSize},
		{EditorLineNumbers: set.EditorLineNumbers}, {EditorWordWrap: set.EditorWordWrap}, {NewNoteType: set.NewNoteType},
		{SidebarCalendar: set.SidebarCalendar}, {SidebarTemplates: set.SidebarTemplates}, {SidebarDensity: set.SidebarDensity},
		{EmbedsAutoload: set.EmbedsAutoload},
	} {
		if one.Empty() {
			t.Errorf("Empty(%+v)", one)
		}
	}
	for _, bad := range []Patch{
		{NoteWidth: ptr("huge")}, {NoteFont: ptr("")}, {EditorTextSize: ptr(9)}, {EditorTextSize: ptr(33)},
		{EditorTextSize: ptr(-1)}, {NewNoteType: ptr("recipe")}, {SidebarDensity: ptr("tiny")},
	} {
		if _, _, err := s.Update(ctx, uid, bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("Update(%+v) err = %v, want ErrInvalid", bad, err)
		}
	}
	// A stored type that no longer exists falls back.
	if _, err := s.db.Writer().ExecContext(ctx, `UPDATE user_preferences SET new_note_type = 'gone' WHERE user_id = ?`, uid); err != nil {
		t.Fatal(err)
	}
	if p, err = s.Get(ctx, uid); err != nil || p.NewNoteType != "documentation" {
		t.Fatalf("stale type: %v %q", err, p.NewNoteType)
	}
	if _, p, _, err = s.Reset(ctx, uid); err != nil || !reflect.DeepEqual(p, s.Defaults()) {
		t.Fatalf("reset: %v %+v", err, p)
	}
}

func TestValidShortcut(t *testing.T) {
	tests := []struct {
		combo string
		want  bool
	}{
		{"Mod+B", true}, {"Mod+Alt+1", true}, {"Mod+Shift+.", true}, {"E", true}, {"F2", true},
		{"Alt+Shift+F5", true}, {"F12", true}, {"Mod+Alt+Shift+Z", true}, {"Shift+`", true},
		{"Mod+\\", true}, {"Mod+'", true}, {"Mod+[", true}, {"Mod+=", true}, {"Mod+-", true},
		{"Shift+Mod+B", false}, {"Mod+b", false}, {"Ctrl+B", false}, {"Mod+", false},
		{"Mod+Mod+B", false}, {"Mod+AB", false}, {"", false}, {"F13", false}, {"F0", false},
		{"F01", false}, {"Mod++", false}, {"+", false}, {"Alt+Mod+B", false}, {"Mod+ ", false},
		{"Shift+Shift+A", false}, {"mod+B", false}, {"Mod+Space", false},
	}
	for _, tt := range tests {
		if got := ValidShortcut(tt.combo); got != tt.want {
			t.Errorf("ValidShortcut(%q) = %v, want %v", tt.combo, got, tt.want)
		}
	}
}

func TestUpdateShortcuts(t *testing.T) {
	ctx := context.Background()
	s, uid := newTestService(t)

	p, err := s.Get(ctx, uid)
	if err != nil || p.Shortcuts == nil || len(p.Shortcuts) != 0 {
		t.Fatalf("fresh: %v %#v", err, p.Shortcuts)
	}
	steps := []struct {
		name        string
		set         map[string]string
		want        map[string]string
		wantChanged string
	}{
		{"set", map[string]string{"bold": "Mod+B", "h1": ""}, map[string]string{"bold": "Mod+B", "h1": ""}, "shortcuts"},
		{"same again", map[string]string{"h1": "", "bold": "Mod+B"}, map[string]string{"bold": "Mod+B", "h1": ""}, ""},
		{"replace", map[string]string{"toggle_sidebar": "Mod+Shift+B"}, map[string]string{"toggle_sidebar": "Mod+Shift+B"}, "shortcuts"},
		{"clear", map[string]string{}, map[string]string{}, "shortcuts"},
		{"nil clears too", nil, map[string]string{}, ""},
	}
	for _, st := range steps {
		p, changed, err := s.Update(ctx, uid, Patch{Shortcuts: &st.set})
		if err != nil {
			t.Fatalf("%s: %v", st.name, err)
		}
		if p.Shortcuts == nil || !maps.Equal(p.Shortcuts, st.want) {
			t.Errorf("%s: shortcuts = %#v, want %#v", st.name, p.Shortcuts, st.want)
		}
		if strings.Join(changed, ",") != st.wantChanged {
			t.Errorf("%s: changed = %v, want %q", st.name, changed, st.wantChanged)
		}
	}

	// Another preference leaves the overrides alone.
	if _, _, err := s.Update(ctx, uid, Patch{Shortcuts: &map[string]string{"save": "Mod+S"}}); err != nil {
		t.Fatal(err)
	}
	if p, _, err := s.Update(ctx, uid, Patch{Theme: ptr("dark")}); err != nil || p.Shortcuts["save"] != "Mod+S" {
		t.Fatalf("theme patch: %v %#v", err, p.Shortcuts)
	}

	var inv *InvalidError
	for _, m := range []map[string]string{
		{"nope": "Mod+B"}, {"bold": "Ctrl+B"}, {"bold": "Mod+b"}, {"save": "Mod+S", "italic": "Shift+Mod+I"},
	} {
		if _, _, err := s.Update(ctx, uid, Patch{Shortcuts: &m}); !errors.As(err, &inv) || inv.Field != "shortcuts" {
			t.Errorf("Update(%v) err = %v, want InvalidError on shortcuts", m, err)
		}
	}
	if (Patch{Shortcuts: &map[string]string{}}).Empty() {
		t.Error("Empty with shortcuts")
	}

	// Every action id is accepted.
	all := map[string]string{}
	for _, a := range ShortcutActions {
		all[a] = ""
	}
	if _, _, err := s.Update(ctx, uid, Patch{Shortcuts: &all}); err != nil {
		t.Fatalf("all actions: %v", err)
	}

	// A corrupt stored value reads as no overrides instead of failing Get.
	if _, err := s.db.Writer().ExecContext(ctx, `UPDATE user_preferences SET shortcuts = 'not json' WHERE user_id = ?`, uid); err != nil {
		t.Fatal(err)
	}
	p, err = s.Get(ctx, uid)
	if err != nil || p.Shortcuts == nil || len(p.Shortcuts) != 0 {
		t.Fatalf("corrupt: %v %#v", err, p.Shortcuts)
	}
}

func TestAppearancePrecedence(t *testing.T) {
	ctx := context.Background()
	s, uid := newTestService(t)

	// Config only.
	p, err := s.Get(ctx, uid)
	if err != nil || p.ColorTheme != "neutral" || p.StartView != "home" || p.TocPosition != "right" || p.PinnedTabs != "short" || !p.ShowTabs || p.TabsMode != "normal" ||
		p.AccentColor != "" || p.NotifyMention != "in_app" || p.NotifyChange != "in_app" {
		t.Fatalf("config defaults: %v %+v", err, p)
	}
	// The user overrides config.
	p, changed, err := s.Update(ctx, uid, Patch{
		ColorTheme: ptr("rose"), AccentColor: ptr("#abcdef"), AccentTextColor: ptr("#000000"),
		StartView: ptr("project:7"), NotifyMention: ptr("off"),
	})
	if err != nil || p.ColorTheme != "rose" || p.AccentColor != "#abcdef" || p.StartView != "project:7" || p.NotifyMention != "off" {
		t.Fatalf("user override: %v %+v", err, p)
	}
	if strings.Join(changed, ",") != "color_theme,accent_color,accent_text_color,start_view,notify_mention" {
		t.Errorf("changed = %v", changed)
	}
	// "" resets to the config default (stores NULL), other fields stay.
	p, changed, err = s.Update(ctx, uid, Patch{ColorTheme: ptr(""), AccentColor: ptr(""), StartView: ptr(""), AccentTextColor: ptr("")})
	if err != nil || p.ColorTheme != "neutral" || p.AccentColor != "" || p.AccentTextColor != "" || p.StartView != "home" || p.NotifyMention != "off" {
		t.Fatalf("reset: %v %+v", err, p)
	}
	if strings.Join(changed, ",") != "color_theme,accent_color,accent_text_color,start_view" {
		t.Errorf("changed after reset = %v", changed)
	}
	var nulls int
	if err := s.db.Reader().QueryRowContext(ctx, `SELECT COUNT(*) FROM user_preferences
		WHERE user_id = ? AND color_theme IS NULL AND accent_color IS NULL AND accent_text_color IS NULL AND start_view IS NULL`, uid).Scan(&nulls); err != nil || nulls != 1 {
		t.Fatalf("reset columns not NULL: %d %v", nulls, err)
	}
	if p, _, err := s.Update(ctx, uid, Patch{NotifyChange: ptr("off")}); err != nil || p.NotifyChange != "off" {
		t.Fatalf("notify_change: %v %+v", err, p)
	}

	var inv *InvalidError
	for _, patch := range []Patch{
		{ColorTheme: ptr("neon")}, {AccentColor: ptr("#ABCDEF")}, {AccentTextColor: ptr("red")},
		{StartView: ptr("project:x")}, {StartView: ptr("document:-1")}, {NotifyMention: ptr("")},
		{NotifyChange: ptr("email")},
	} {
		if _, _, err := s.Update(ctx, uid, patch); !errors.As(err, &inv) {
			t.Errorf("Update(%+v) err = %v, want InvalidError", patch, err)
		}
	}
	if (Patch{ColorTheme: ptr("")}).Empty() || (Patch{NotifyChange: ptr("off")}).Empty() {
		t.Error("Empty")
	}
}

func TestBrandPrecedence(t *testing.T) {
	ctx := context.Background()
	s, uid := newTestService(t)

	p, err := s.Get(ctx, uid)
	if err != nil || p.BrandName != DefaultBrandName || p.BrandDescription != DefaultBrandDescription || p.BrandLogoURL != nil {
		t.Fatalf("config defaults: %v %+v", err, p)
	}
	before, p, changed, err := s.UpdateDiff(ctx, uid, Patch{BrandName: ptr(" Mine "), BrandDescription: ptr("Hello")})
	if err != nil || before.BrandName != DefaultBrandName || p.BrandName != "Mine" || p.BrandDescription != "Hello" {
		t.Fatalf("user: %v %+v", err, p)
	}
	if strings.Join(changed, ",") != "brand_name,brand_description" {
		t.Errorf("changed = %v", changed)
	}
	// The user's logo replaces the built-in one.
	if _, err := s.db.Writer().ExecContext(ctx, `UPDATE user_preferences SET brand_logo = 'abc.png' WHERE user_id = ?`, uid); err != nil {
		t.Fatal(err)
	}
	if p, _ = s.Get(ctx, uid); p.BrandLogoURL == nil || *p.BrandLogoURL != "/api/v1/me/logo?v=abc" {
		t.Fatalf("user logo: %+v", p.BrandLogoURL)
	}
	// "" (also after trimming) resets to the defaults.
	if p, _, err = s.Update(ctx, uid, Patch{BrandName: ptr(""), BrandDescription: ptr("  ")}); err != nil || p.BrandName != DefaultBrandName || p.BrandDescription != DefaultBrandDescription {
		t.Fatalf("reset: %v %+v", err, p)
	}
	var inv *InvalidError
	for _, patch := range []Patch{
		{BrandName: ptr(strings.Repeat("é", 65))}, {BrandName: ptr("a\nb")},
		{BrandDescription: ptr(strings.Repeat("x", 281))},
	} {
		if _, _, err := s.Update(ctx, uid, patch); !errors.As(err, &inv) {
			t.Errorf("Update(%+v) err = %v, want InvalidError", patch, err)
		}
	}
	if _, _, err := s.Update(ctx, uid, Patch{BrandName: ptr(strings.Repeat("é", 64))}); err != nil {
		t.Errorf("64 runes: %v", err)
	}
}
