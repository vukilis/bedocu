// Package imaging decodes uploaded images (avatars, custom emojis) safely
// and re-encodes them: the uploaded bytes are never stored, which also
// strips every bit of metadata.
package imaging

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/draw"
	_ "image/gif" // registers the GIF decoder (first frame)
	_ "image/jpeg"
	"image/png"
	"io"
	"net/http"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // registers the WebP decoder
)

// MaxPixels guards against decompression bombs: a tiny file that declares a
// huge canvas would otherwise allocate gigabytes on decode.
const MaxPixels = 40_000_000

var (
	// ErrTooLarge: the upload is over its byte limit.
	ErrTooLarge = errors.New("image too large")
	// ErrType: not a PNG, JPEG, GIF or WebP image.
	ErrType = errors.New("unsupported image type")
	// ErrInvalid: the image can't be decoded or its dimensions are unusable.
	ErrInvalid = errors.New("invalid image")
)

var types = map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true}

// Image is a decoded upload.
type Image struct {
	image.Image
	// MIME is the sniffed type: image/png, image/jpeg, image/gif or image/webp.
	MIME string
	// Orientation is the JPEG EXIF orientation (1-8; 1 = as stored).
	Orientation int
}

// Decode reads an uploaded image of at most maxBytes and decodes it (the
// first frame of an animated GIF). Errors: ErrTooLarge, ErrType, ErrInvalid.
func Decode(r io.Reader, maxBytes int64) (Image, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return Image{}, fmt.Errorf("read image: %w", err)
	}
	if int64(len(data)) > maxBytes {
		return Image{}, ErrTooLarge
	}
	if len(data) == 0 {
		return Image{}, ErrInvalid
	}
	mt := http.DetectContentType(data)
	if !types[mt] {
		return Image{}, ErrType
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > MaxPixels {
		return Image{}, ErrInvalid
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return Image{}, ErrInvalid
	}
	o := 1
	if mt == "image/jpeg" {
		o = JPEGOrientation(data)
	}
	return Image{Image: src, MIME: mt, Orientation: o}, nil
}

// Scale draws the crop rectangle of src into a new w×h image with a
// high-quality filter.
func Scale(src image.Image, crop image.Rectangle, w, h int) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, crop, draw.Src, nil)
	return dst
}

// Fit scales img down (never up) to fit into maxW×maxH, keeping its aspect
// ratio, and applies its EXIF orientation.
func Fit(img Image, maxW, maxH int) *image.NRGBA {
	b := img.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if img.Orientation >= 5 { // rotated by 90°: the box applies to the turned image
		maxW, maxH = maxH, maxW
	}
	w, h := sw, sh
	if w > maxW || h > maxH {
		if sw*maxH > sh*maxW { // wider than the box
			w, h = maxW, max(1, sh*maxW/sw)
		} else {
			w, h = max(1, sw*maxH/sh), maxH
		}
	}
	return Orient(Scale(img, b, w, h), img.Orientation)
}

// EncodePNG encodes img as PNG (keeps transparency).
func EncodePNG(img image.Image) ([]byte, error) {
	var out bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// Orient applies an EXIF orientation (1-8) to img; 5-8 swap width and height.
func Orient(img *image.NRGBA, o int) *image.NRGBA {
	if o <= 1 || o > 8 {
		return img
	}
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	ow, oh := w, h
	if o >= 5 {
		ow, oh = h, w
	}
	out := image.NewNRGBA(image.Rect(0, 0, ow, oh))
	for y := range oh {
		for x := range ow {
			var sx, sy int
			switch o {
			case 2: // mirror horizontal
				sx, sy = w-1-x, y
			case 3: // rotate 180
				sx, sy = w-1-x, h-1-y
			case 4: // mirror vertical
				sx, sy = x, h-1-y
			case 5: // transpose
				sx, sy = y, x
			case 6: // rotate 90 CW
				sx, sy = y, h-1-x
			case 7: // transverse
				sx, sy = w-1-y, h-1-x
			case 8: // rotate 90 CCW
				sx, sy = w-1-y, x
			}
			si := img.PixOffset(sx, sy)
			di := out.PixOffset(x, y)
			copy(out.Pix[di:di+4], img.Pix[si:si+4])
		}
	}
	return out
}

// JPEGOrientation returns the EXIF orientation tag (0x0112) of a JPEG, or 1
// when there is none or the EXIF block is malformed.
func JPEGOrientation(data []byte) int {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return 1
	}
	i := 2
	for i+4 <= len(data) {
		if data[i] != 0xFF {
			return 1
		}
		marker := data[i+1]
		if marker == 0xDA || marker == 0xD9 { // start of scan / end of image
			return 1
		}
		size := int(binary.BigEndian.Uint16(data[i+2:]))
		if size < 2 || i+2+size > len(data) {
			return 1
		}
		seg := data[i+4 : i+2+size]
		if marker == 0xE1 && len(seg) >= 6 && string(seg[:6]) == "Exif\x00\x00" {
			return exifOrientation(seg[6:])
		}
		i += 2 + size
	}
	return 1
}

func exifOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var bo binary.ByteOrder
	switch string(tiff[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 1
	}
	off := int(bo.Uint32(tiff[4:]))
	if off < 8 || off+2 > len(tiff) {
		return 1
	}
	count := int(bo.Uint16(tiff[off:]))
	for k := range count {
		e := off + 2 + 12*k
		if e+12 > len(tiff) {
			return 1
		}
		if bo.Uint16(tiff[e:]) == 0x0112 {
			v := int(bo.Uint16(tiff[e+8:]))
			if v >= 1 && v <= 8 {
				return v
			}
			return 1
		}
	}
	return 1
}
