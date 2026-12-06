package prefs

import (
	"context"
	"errors"
	"path/filepath"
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
				SyntaxTheme: ptr("nord"),
			},
			func(p *Preferences) {
				*p = Preferences{
					Theme: "dark", DateFormat: "YYYY-MM-DD", TimeFormat: "12h",
					FirstDayOfWeek: "sunday", Autosave: false, NoteTextSize: 20, SyntaxTheme: "nord",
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
					 autosave, note_text_size, syntax_theme, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1)`,
					uid, r.Theme, r.DateFormat, r.TimeFormat, r.FirstDayOfWeek, r.Autosave, r.NoteTextSize, r.SyntaxTheme)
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
