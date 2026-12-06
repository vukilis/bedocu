package users

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vukilis/bedocu/internal/rbac"
)

func ptr[T any](v T) *T { return &v }

func TestUpdateProfile(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	alice := e.create(t, "alice")
	e.create(t, "bob")

	ch, err := e.svc.UpdateProfile(ctx, alice.ID, ProfileInput{DisplayName: ptr("  Alice A. "), Email: ptr("alice@example.com")})
	if err != nil {
		t.Fatal(err)
	}
	if ch.User.DisplayName != "Alice A." || ch.User.Email != "alice@example.com" || ch.User.Username != "alice" {
		t.Fatalf("profile = %+v", ch.User)
	}
	if strings.Join(ch.Fields, ",") != "email,display_name" {
		t.Errorf("fields = %v", ch.Fields)
	}

	// Nothing changed: no fields.
	ch, err = e.svc.UpdateProfile(ctx, alice.ID, ProfileInput{Email: ptr("alice@example.com")})
	if err != nil || len(ch.Fields) != 0 {
		t.Fatalf("no-op update: %v, fields %v", err, ch.Fields)
	}

	// Username: taken by another user (case-insensitive) → ErrUsernameTaken.
	if _, err := e.svc.UpdateProfile(ctx, alice.ID, ProfileInput{Username: ptr("BOB")}); !errors.Is(err, ErrUsernameTaken) {
		t.Fatalf("taken username: %v", err)
	}
	// Changing only the case of your own username is allowed.
	ch, err = e.svc.UpdateProfile(ctx, alice.ID, ProfileInput{Username: ptr("Alice")})
	if err != nil || ch.User.Username != "Alice" || ch.OldUsername != "alice" {
		t.Fatalf("case change: %v %+v", err, ch)
	}
	ch, err = e.svc.UpdateProfile(ctx, alice.ID, ProfileInput{Username: ptr("alice2")})
	if err != nil || ch.User.Username != "alice2" {
		t.Fatalf("rename: %v %+v", err, ch)
	}
	if err := e.login(t, "alice2"); err != nil {
		t.Fatalf("login with the new username: %v", err)
	}

	// Empty display name falls back to the username.
	ch, err = e.svc.UpdateProfile(ctx, alice.ID, ProfileInput{DisplayName: ptr("")})
	if err != nil || ch.User.DisplayName != "alice2" {
		t.Fatalf("empty display name: %v %+v", err, ch.User)
	}

	var inv *InvalidError
	for _, in := range []ProfileInput{
		{Username: ptr("a")},
		{Username: ptr("no spaces")},
		{Email: ptr("not-an-email")},
		{DisplayName: ptr(strings.Repeat("x", MaxDisplayNameLen+1))},
		{DisplayName: ptr("tab\there")},
	} {
		if _, err := e.svc.UpdateProfile(ctx, alice.ID, in); !errors.As(err, &inv) {
			t.Errorf("UpdateProfile(%+v) err = %v, want InvalidError", in, err)
		}
	}
	if _, err := e.svc.UpdateProfile(ctx, 9999, ProfileInput{Email: ptr("")}); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown user: %v", err)
	}
}

func TestDeleteSelf(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	alice := e.create(t, "alice")
	cat, err := e.notes.CreateCategory(ctx, alice.ID, "Ideas")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.SetAvatar(ctx, alice.ID, bytes.NewReader(pngBytes(t, 64, 64, true))); err != nil {
		t.Fatal(err)
	}

	// The only admin can't delete their own account.
	if _, err := e.svc.DeleteSelf(ctx, e.admin.ID); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("last admin: %v", err)
	}
	res, err := e.svc.DeleteSelf(ctx, alice.ID)
	if err != nil {
		t.Fatal(err)
	}
	if res.CategoriesTransferred != 1 || res.NewOwnerID != e.admin.ID {
		t.Fatalf("result = %+v", res)
	}
	got, err := e.d.Read.GetCategory(ctx, cat.ID)
	if err != nil || got.OwnerID != e.admin.ID {
		t.Fatalf("category owner = %d (%v), want admin", got.OwnerID, err)
	}
	if n := countFiles(t, e.avatars); n != 0 {
		t.Errorf("%d avatar files left after delete", n)
	}

	// A second admin can delete their own account.
	other := e.create(t, "root2", rbac.AdminRoleID)
	if _, err := e.svc.DeleteSelf(ctx, other.ID); err != nil {
		t.Fatal(err)
	}
}

func countFiles(t *testing.T, dir string) int {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	return len(entries)
}

func pngBytes(t *testing.T, w, h int, transparent bool) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			a := uint8(255)
			if transparent && x < w/2 {
				a = 0
			}
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x), G: uint8(y), B: 100, A: a})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// jpegWithOrientation encodes a w×h image whose left half is red and right
// half blue, with an EXIF orientation tag.
func jpegWithOrientation(t *testing.T, w, h, orientation int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.RGBA{R: 255, A: 255}
			if x >= w/2 {
				c = color.RGBA{B: 255, A: 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	var enc bytes.Buffer
	if err := jpeg.Encode(&enc, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	// APP1 Exif segment: big-endian TIFF with one IFD0 entry (0x0112, SHORT).
	var tiff bytes.Buffer
	tiff.WriteString("MM")
	_ = binary.Write(&tiff, binary.BigEndian, uint16(42))
	_ = binary.Write(&tiff, binary.BigEndian, uint32(8))
	_ = binary.Write(&tiff, binary.BigEndian, uint16(1))
	_ = binary.Write(&tiff, binary.BigEndian, uint16(0x0112))
	_ = binary.Write(&tiff, binary.BigEndian, uint16(3))
	_ = binary.Write(&tiff, binary.BigEndian, uint32(1))
	_ = binary.Write(&tiff, binary.BigEndian, uint16(orientation))
	_ = binary.Write(&tiff, binary.BigEndian, uint16(0))
	_ = binary.Write(&tiff, binary.BigEndian, uint32(0))
	seg := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
	var out bytes.Buffer
	out.Write(enc.Bytes()[:2]) // SOI
	out.Write([]byte{0xFF, 0xE1})
	_ = binary.Write(&out, binary.BigEndian, uint16(len(seg)+2))
	out.Write(seg)
	out.Write(enc.Bytes()[2:])
	return out.Bytes()
}

func TestProcessAvatar(t *testing.T) {
	var gifBuf bytes.Buffer
	pal := image.NewPaletted(image.Rect(0, 0, 40, 20), []color.Color{color.Black, color.White})
	if err := gif.Encode(&gifBuf, pal, nil); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name    string
		data    []byte
		wantExt string
		wantErr error
		wantDim int
	}{
		{"opaque png → jpeg, downscaled", pngBytes(t, 600, 400, false), ".jpg", nil, AvatarSize},
		{"transparent png stays png", pngBytes(t, 300, 300, true), ".png", nil, AvatarSize},
		{"small image is not upscaled", pngBytes(t, 40, 90, false), ".jpg", nil, 40},
		{"gif", gifBuf.Bytes(), ".jpg", nil, 20},
		{"jpeg", jpegWithOrientation(t, 300, 300, 1), ".jpg", nil, AvatarSize},
		{"not an image", []byte("hello, this is plain text"), "", ErrAvatarType, 0},
		{"svg is refused", []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`), "", ErrAvatarType, 0},
		{"empty", nil, "", ErrAvatarInvalid, 0},
		{"truncated png", pngBytes(t, 50, 50, false)[:60], "", ErrAvatarInvalid, 0},
		{"too large", bytes.Repeat([]byte{0}, 300<<10), "", ErrAvatarTooLarge, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, ext, err := ProcessAvatar(bytes.NewReader(tt.data), 256<<10)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if ext != tt.wantExt {
				t.Errorf("ext %q, want %q", ext, tt.wantExt)
			}
			cfg, _, err := image.DecodeConfig(bytes.NewReader(out))
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Width != tt.wantDim || cfg.Height != tt.wantDim {
				t.Errorf("size %dx%d, want %dx%d", cfg.Width, cfg.Height, tt.wantDim, tt.wantDim)
			}
		})
	}
}

func TestProcessAvatarDecompressionBomb(t *testing.T) {
	// A PNG header that declares 50000×50000 pixels: refused from the header
	// alone, before any pixel allocation.
	data := pngBytes(t, 1, 1, false)
	binary.BigEndian.PutUint32(data[16:], 50000)
	binary.BigEndian.PutUint32(data[20:], 50000)
	if _, _, err := ProcessAvatar(bytes.NewReader(data), 256<<10); !errors.Is(err, ErrAvatarInvalid) {
		t.Fatalf("err = %v, want ErrAvatarInvalid", err)
	}
}

func TestProcessAvatarEXIFOrientation(t *testing.T) {
	// Stored: red left, blue right. Orientation 6 (rotate 90° CW to display)
	// puts red on top; 8 (rotate CCW) puts red at the bottom.
	isRed := func(c color.Color) bool { r, _, b, _ := c.RGBA(); return r > 0xC000 && b < 0x4000 }
	for _, tt := range []struct {
		o          int
		redTop     bool
		redLeft    bool
		checkTopVs bool
	}{
		{1, false, true, false},
		{6, true, false, true},
		{8, false, false, true},
		{3, false, false, false}, // 180°: red right
	} {
		out, _, err := ProcessAvatar(bytes.NewReader(jpegWithOrientation(t, 200, 200, tt.o)), 256<<10)
		if err != nil {
			t.Fatal(err)
		}
		img, err := jpeg.Decode(bytes.NewReader(out))
		if err != nil {
			t.Fatal(err)
		}
		n := img.Bounds().Dx()
		if tt.checkTopVs {
			if got := isRed(img.At(n/2, n/8)); got != tt.redTop {
				t.Errorf("orientation %d: top is red = %v, want %v", tt.o, got, tt.redTop)
			}
			continue
		}
		if got := isRed(img.At(n/8, n/2)); got != tt.redLeft {
			t.Errorf("orientation %d: left is red = %v, want %v", tt.o, got, tt.redLeft)
		}
	}
}

func TestSetAndRemoveAvatar(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	alice := e.create(t, "alice")

	if _, _, err := e.svc.OpenAvatar(ctx, alice.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("no avatar yet: %v", err)
	}
	u, err := e.svc.SetAvatar(ctx, alice.ID, bytes.NewReader(pngBytes(t, 400, 400, false)))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(u.AvatarPath, AvatarsDirName+"/") || !strings.HasSuffix(u.AvatarPath, ".jpg") {
		t.Fatalf("avatar path %q", u.AvatarPath)
	}
	first := u.AvatarPath
	_, f, err := e.svc.OpenAvatar(ctx, alice.ID)
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	// A new upload replaces the file (new name) and removes the old one.
	u, err = e.svc.SetAvatar(ctx, alice.ID, bytes.NewReader(pngBytes(t, 100, 100, true)))
	if err != nil {
		t.Fatal(err)
	}
	if u.AvatarPath == first || !strings.HasSuffix(u.AvatarPath, ".png") {
		t.Fatalf("second avatar path %q (first %q)", u.AvatarPath, first)
	}
	if n := countFiles(t, e.avatars); n != 1 {
		t.Fatalf("%d avatar files, want 1", n)
	}
	// A rejected upload leaves the current avatar alone.
	if _, err := e.svc.SetAvatar(ctx, alice.ID, strings.NewReader("nope")); !errors.Is(err, ErrAvatarType) {
		t.Fatalf("bad upload: %v", err)
	}
	if p, _ := e.svc.Profile(ctx, alice.ID); p.AvatarPath != u.AvatarPath {
		t.Fatalf("avatar changed by a failed upload: %q", p.AvatarPath)
	}

	u, err = e.svc.RemoveAvatar(ctx, alice.ID)
	if err != nil || u.AvatarPath != "" {
		t.Fatalf("remove: %v %q", err, u.AvatarPath)
	}
	if n := countFiles(t, e.avatars); n != 0 {
		t.Fatalf("%d avatar files after remove", n)
	}
}

func TestAvatarStorePaths(t *testing.T) {
	for _, p := range []string{"", "avatars/", "avatars/../users.db", "avatars/a/b.jpg", "other/x.jpg", `avatars/..\x`} {
		if got := fileName(p); got != "" {
			t.Errorf("fileName(%q) = %q, want \"\"", p, got)
		}
	}
	if got := fileName("avatars/12-abc.jpg"); got != "12-abc.jpg" {
		t.Errorf("fileName = %q", got)
	}
	s, err := OpenAvatarStore(filepath.Join(t.TempDir(), "avatars"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	if _, err := s.Open("avatars/../../etc/passwd"); err == nil {
		t.Fatal("escaping path opened")
	}
}
