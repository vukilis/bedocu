package imaging

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func pngOf(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.NRGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestFit(t *testing.T) {
	tests := []struct {
		name         string
		w, h, orient int
		wantW, wantH int
	}{
		{"wide", 300, 100, 1, 128, 42},
		{"tall", 100, 400, 1, 32, 128},
		{"small stays", 20, 10, 1, 20, 10},
		{"rotated 90", 300, 100, 6, 42, 128},
		{"mirrored", 300, 100, 2, 128, 42},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			img, err := Decode(bytes.NewReader(pngOf(t, tc.w, tc.h)), 1<<20)
			if err != nil {
				t.Fatal(err)
			}
			img.Orientation = tc.orient
			got := Fit(img, 128, 128).Bounds()
			if got.Dx() != tc.wantW || got.Dy() != tc.wantH {
				t.Fatalf("size %dx%d, want %dx%d", got.Dx(), got.Dy(), tc.wantW, tc.wantH)
			}
		})
	}
}

func TestOrientNonSquare(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 3, 2))
	img.Set(0, 0, color.NRGBA{R: 255, A: 255}) // top-left
	// Rotate 90° clockwise: top-left goes to top-right of a 2x3 image.
	out := Orient(img, 6)
	if out.Bounds().Dx() != 2 || out.Bounds().Dy() != 3 || out.NRGBAAt(1, 0).R != 255 {
		t.Fatalf("orient 6: %v, (1,0)=%v", out.Bounds(), out.NRGBAAt(1, 0))
	}
	// Rotate 90° counter-clockwise: top-left goes to bottom-left.
	if out := Orient(img, 8); out.NRGBAAt(0, 2).R != 255 {
		t.Fatalf("orient 8: (0,2)=%v", out.NRGBAAt(0, 2))
	}
}

func TestDecodeErrors(t *testing.T) {
	tests := []struct {
		name string
		data []byte
		max  int64
		want error
	}{
		{"empty", nil, 10, ErrInvalid},
		{"too large", bytes.Repeat([]byte{1}, 20), 10, ErrTooLarge},
		{"not an image", []byte("hello, world"), 100, ErrType},
		{"truncated png", pngOf(t, 4, 4)[:20], 1 << 20, ErrInvalid},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Decode(bytes.NewReader(tc.data), tc.max); !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}
