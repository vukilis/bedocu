package branding

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/dbtest"
	"github.com/vukilis/bedocu/internal/db/gen"
)

func open(t *testing.T, d *db.DB, dir string) *Service {
	t.Helper()
	s, err := Open(context.Background(), Config{DB: d, Dir: dir, MaxLogoBytes: 64 << 10, Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func newService(t *testing.T) (*Service, *db.DB, int64, string) {
	t.Helper()
	d := dbtest.Open(t)
	u, err := d.Write.CreateUser(context.Background(), gen.CreateUserParams{Username: "alice", PasswordHash: "x", Now: 1})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), DirName)
	return open(t, d, dir), d, u.ID, dir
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

func TestUserLogo(t *testing.T) {
	ctx := context.Background()
	s, d, uid, dir := newService(t)
	if _, _, err := s.OpenUserLogo(ctx, uid); !errors.Is(err, ErrNoLogo) {
		t.Fatalf("OpenUserLogo without logo: %v", err)
	}
	if err := s.DeleteUserLogo(ctx, uid); !errors.Is(err, ErrNoLogo) {
		t.Fatalf("DeleteUserLogo without logo: %v", err)
	}
	if err := s.SetUserLogo(ctx, uid, strings.NewReader("not an image")); !errors.Is(err, ErrType) {
		t.Fatalf("text: %v", err)
	}
	if err := s.SetUserLogo(ctx, uid, bytes.NewReader(make([]byte, 65<<10))); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("too large: %v", err)
	}

	tests := []struct {
		name        string
		w, h        int
		wantW, wntH int
	}{
		{"wide is fitted", 600, 300, 256, 128},
		{"small is not upscaled", 40, 20, 40, 20},
	}
	var prev string
	for _, tt := range tests {
		if err := s.SetUserLogo(ctx, uid, bytes.NewReader(testPNG(t, tt.w, tt.h))); err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
		ver, f, err := s.OpenUserLogo(ctx, uid)
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(f)
		_ = f.Close()
		if err != nil || img.Bounds() != image.Rect(0, 0, tt.wantW, tt.wntH) {
			t.Fatalf("%s: bounds %v, %v", tt.name, img.Bounds(), err)
		}
		if ver == "" || ver == prev {
			t.Fatalf("%s: version %q (previous %q)", tt.name, ver, prev)
		}
		if prev != "" {
			if _, err := os.Stat(filepath.Join(dir, prev+".png")); !os.IsNotExist(err) {
				t.Errorf("%s: old logo file kept: %v", tt.name, err)
			}
		}
		prev = ver
	}
	// A restart keeps the referenced file.
	if ver, f, err := open(t, d, dir).OpenUserLogo(ctx, uid); err != nil || ver != prev {
		t.Fatalf("after reopen: %q %v", ver, err)
	} else {
		_ = f.Close()
	}
	if err := s.DeleteUserLogo(ctx, uid); err != nil {
		t.Fatalf("DeleteUserLogo: %v", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("branding dir not empty: %v", entries)
	}
}

func TestOpenRemovesUnusedFiles(t *testing.T) {
	ctx := context.Background()
	s, d, uid, dir := newService(t)
	if err := s.SetUserLogo(ctx, uid, bytes.NewReader(testPNG(t, 8, 8))); err != nil {
		t.Fatal(err)
	}
	ver, f, err := s.OpenUserLogo(ctx, uid)
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	// An old workspace logo and a leftover temp file.
	for _, name := range []string{"0123456789abcdef01234567.png", ".tmp-x.png"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	open(t, d, dir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != ver+".png" {
		t.Fatalf("after reopen: %v, want only %s.png", entries, ver)
	}
}

func TestRemoveFile(t *testing.T) {
	ctx := context.Background()
	s, _, uid, dir := newService(t)
	if err := s.SetUserLogo(ctx, uid, bytes.NewReader(testPNG(t, 8, 8))); err != nil {
		t.Fatal(err)
	}
	ver, f, err := s.OpenUserLogo(ctx, uid)
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	s.RemoveFile("../" + ver + ".png") // not a bare name: ignored
	if _, err := os.Stat(filepath.Join(dir, ver+".png")); err != nil {
		t.Fatalf("file removed by a path: %v", err)
	}
	s.RemoveFile(ver + ".png")
	if _, err := os.Stat(filepath.Join(dir, ver+".png")); !os.IsNotExist(err) {
		t.Fatalf("file kept: %v", err)
	}
}
