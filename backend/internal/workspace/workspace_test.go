package workspace

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/dbtest"
	"github.com/vukilis/bedocu/internal/db/gen"
)

func open(t *testing.T, d *db.DB, dir string) *Service {
	t.Helper()
	s, err := Open(context.Background(), Config{DB: d, Dir: dir, MaxLogoBytes: 64 << 10, Defaults: config.Default().Defaults})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func newService(t *testing.T) (*Service, *db.DB, int64, string) {
	t.Helper()
	d := dbtest.Open(t)
	u, err := d.Write.CreateUser(context.Background(), gen.CreateUserParams{Username: "admin", PasswordHash: "x", Now: 1})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), DirName)
	return open(t, d, dir), d, u.ID, dir
}

func ptr(s string) *string { return &s }

func TestDefaults(t *testing.T) {
	s, _, _, _ := newService(t)
	def := config.Default().Defaults
	want := Settings{Name: DefaultName, Description: DefaultDescription, ColorTheme: def.ColorTheme, TocPosition: def.TocPosition, StartView: def.StartView}
	if got := s.Get(); got != want {
		t.Fatalf("Get = %+v, want %+v", got, want)
	}
	if s.Get().LogoURL() != "" {
		t.Error("logo URL without a logo")
	}
}

func TestUpdateValidation(t *testing.T) {
	tests := []struct {
		name  string
		patch Patch
		field string // "" = valid
	}{
		{"name", Patch{Name: ptr("  Acme Docs  ")}, ""},
		{"name 64 runes", Patch{Name: ptr(strings.Repeat("ž", 64))}, ""},
		{"name too long", Patch{Name: ptr(strings.Repeat("a", 65))}, KeyName},
		{"name two lines", Patch{Name: ptr("a\nb")}, KeyName},
		{"description", Patch{Description: ptr(strings.Repeat("d", 280))}, ""},
		{"description too long", Patch{Description: ptr(strings.Repeat("d", 281))}, KeyDescription},
		{"color theme", Patch{ColorTheme: ptr("ocean")}, ""},
		{"bad color theme", Patch{ColorTheme: ptr("neon")}, KeyColorTheme},
		{"accent", Patch{AccentColor: ptr("#12ab9f"), AccentTextColor: ptr("#ffffff")}, ""},
		{"accent uppercase", Patch{AccentColor: ptr("#12AB9F")}, KeyAccentColor},
		{"accent short", Patch{AccentTextColor: ptr("#fff")}, KeyAccentTextColor},
		{"toc", Patch{TocPosition: ptr("left")}, ""},
		{"bad toc", Patch{TocPosition: ptr("top")}, KeyTocPosition},
		{"start view project", Patch{StartView: ptr("project:12")}, ""},
		{"start view document", Patch{StartView: ptr("document:3")}, ""},
		{"start view recent", Patch{StartView: ptr("recent")}, ""},
		{"bad start view id", Patch{StartView: ptr("project:0")}, KeyStartView},
		{"bad start view", Patch{StartView: ptr("dashboard")}, KeyStartView},
		{"empty deletes", Patch{ColorTheme: ptr(""), StartView: ptr("")}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, _, uid, _ := newService(t)
			_, _, err := s.Update(context.Background(), uid, tt.patch)
			var inv *InvalidError
			switch {
			case tt.field == "" && err != nil:
				t.Fatalf("err = %v", err)
			case tt.field != "" && (!errors.As(err, &inv) || inv.Field != tt.field || !errors.Is(err, ErrInvalid)):
				t.Fatalf("err = %v, want InvalidError on %s", err, tt.field)
			}
		})
	}
}

func TestUpdatePersists(t *testing.T) {
	ctx := context.Background()
	s, d, uid, dir := newService(t)
	st, changes, err := s.Update(ctx, uid, Patch{
		Name: ptr(" Acme "), Description: ptr("Docs"), ColorTheme: ptr("forest"), AccentColor: ptr("#112233"),
		TocPosition: ptr("right"), StartView: ptr("search"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if st.Name != "Acme" || st.ColorTheme != "forest" || st.AccentColor != "#112233" || st.StartView != "search" {
		t.Fatalf("settings = %+v", st)
	}
	var keys []string
	for _, c := range changes {
		keys = append(keys, c.Key+"="+c.Old+">"+c.New)
	}
	// toc_position "right" equals the default: stored, but no change.
	if got := strings.Join(keys, ","); got != "name=bedocu>Acme,description="+DefaultDescription+">Docs,color_theme=neutral>forest,accent_color=>#112233,start_view=home>search" {
		t.Fatalf("changes = %s", got)
	}

	// A fresh service (restart) reads the same settings.
	if got := open(t, d, dir).Get(); got != st {
		t.Fatalf("after reload %+v, want %+v", got, st)
	}

	// "" and a blank name delete the keys.
	st, changes, err = s.Update(ctx, uid, Patch{Name: ptr("   "), ColorTheme: ptr(""), AccentColor: ptr("")})
	if err != nil {
		t.Fatal(err)
	}
	if st.Name != DefaultName || st.ColorTheme != "neutral" || st.AccentColor != "" || len(changes) != 3 {
		t.Fatalf("after reset %+v %+v", st, changes)
	}
	var n int
	if err := d.Reader().QueryRowContext(ctx, `SELECT COUNT(*) FROM workspace_settings`).Scan(&n); err != nil || n != 3 {
		t.Fatalf("rows = %d, %v (want description, toc_position, start_view)", n, err)
	}
	if got := open(t, d, dir).Get(); got != st {
		t.Fatalf("after reload %+v, want %+v", got, st)
	}
}

func testPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for x := range w {
		img.Set(x, 0, color.NRGBA{R: 200, A: 255})
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestLogo(t *testing.T) {
	ctx := context.Background()
	s, d, uid, dir := newService(t)
	if _, _, err := s.OpenLogo(); !errors.Is(err, ErrNoLogo) {
		t.Fatalf("OpenLogo without logo: %v", err)
	}
	if _, err := s.DeleteLogo(ctx, uid); !errors.Is(err, ErrNoLogo) {
		t.Fatalf("DeleteLogo without logo: %v", err)
	}
	if _, err := s.SetLogo(ctx, uid, strings.NewReader("not an image")); !errors.Is(err, ErrType) {
		t.Fatalf("text: %v", err)
	}
	if _, err := s.SetLogo(ctx, uid, bytes.NewReader(make([]byte, 65<<10))); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("too large: %v", err)
	}

	tests := []struct {
		name       string
		w, h       int
		wantW, wnH int
	}{
		{"wide is fitted", 600, 300, 256, 128},
		{"small is not upscaled", 40, 20, 40, 20},
	}
	var prev string
	for _, tt := range tests {
		st, err := s.SetLogo(ctx, uid, bytes.NewReader(testPNG(t, tt.w, tt.h)))
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
		if st.Logo == "" || st.Logo == prev || !strings.HasPrefix(st.LogoURL(), "/api/v1/branding/logo?v="+st.LogoVersion()) {
			t.Fatalf("%s: settings %+v", tt.name, st)
		}
		_, f, err := s.OpenLogo()
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(f)
		_ = f.Close()
		if err != nil || img.Bounds() != image.Rect(0, 0, tt.wantW, tt.wnH) {
			t.Fatalf("%s: bounds %v, %v", tt.name, img.Bounds(), err)
		}
		if prev != "" {
			if _, err := os.Stat(filepath.Join(dir, prev)); !os.IsNotExist(err) {
				t.Errorf("%s: old logo file kept: %v", tt.name, err)
			}
		}
		prev = st.Logo
	}
	if got := open(t, d, dir).Get().Logo; got != prev {
		t.Fatalf("after reload logo %q, want %q", got, prev)
	}
	st, err := s.DeleteLogo(ctx, uid)
	if err != nil || st.Logo != "" {
		t.Fatalf("DeleteLogo: %+v %v", st, err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Errorf("branding dir not empty: %v", entries)
	}
}
