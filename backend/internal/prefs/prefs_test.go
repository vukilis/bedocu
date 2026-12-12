package prefs

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
)

func newTestService(t *testing.T) (*Service, int64) {
	t.Helper()
	ctx := context.Background()
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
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
					ViewerInsights: false, SilentNotifications: true, TocPosition: "left",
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
				_, err := s.db.WriteDB.ExecContext(ctx,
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
			if got != want {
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
		{NoteTextSize: ptr(100)}, {SyntaxTheme: ptr("")}, {TocPosition: ptr("top")}, {TocPosition: ptr("")},
	} {
		if _, _, err := s.Update(ctx, uid, patch); !errors.As(err, &inv) || !errors.Is(err, ErrInvalid) {
			t.Errorf("Update(%+v) err = %v, want InvalidError", patch, err)
		}
	}
	p, changed, err = s.Update(ctx, uid, Patch{TocPosition: ptr("off")})
	if err != nil || p.TocPosition != "off" || strings.Join(changed, ",") != "toc_position" {
		t.Fatalf("toc_position update: %v %+v %v", err, p, changed)
	}
	if !(Patch{}).Empty() || (Patch{Autosave: ptr(true)}).Empty() || (Patch{TocPosition: ptr("left")}).Empty() {
		t.Error("Empty")
	}
}
