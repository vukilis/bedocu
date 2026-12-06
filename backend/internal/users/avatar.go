package users

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/draw"
	_ "image/gif" // registers the GIF decoder (first frame)
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // registers the WebP decoder
)

// Avatar limits.
const (
	// AvatarSize is the edge of the stored square avatar in pixels.
	AvatarSize = 256
	// maxAvatarPixels guards against decompression bombs: a tiny file that
	// declares a huge canvas would otherwise allocate gigabytes on decode.
	maxAvatarPixels = 40_000_000
	// AvatarsDirName is the avatars directory inside paths.data; it prefixes
	// users.avatar_path.
	AvatarsDirName = "avatars"
)

var (
	// ErrAvatarTooLarge: the upload is over uploads.max_avatar_kb.
	ErrAvatarTooLarge = errors.New("avatar too large")
	// ErrAvatarType: not a PNG, JPEG, GIF or WebP image.
	ErrAvatarType = errors.New("unsupported avatar type")
	// ErrAvatarInvalid: the image can't be decoded or its dimensions are unusable.
	ErrAvatarInvalid = errors.New("invalid avatar image")
)

var avatarTypes = map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true}

// ProcessAvatar reads an uploaded image (at most maxBytes), center-crops it
// to a square, scales it to at most AvatarSize×AvatarSize, applies the JPEG
// EXIF orientation and re-encodes it, which also strips all metadata.
// Opaque images become JPEG, images with transparency PNG. It returns the
// encoded bytes and the file extension (".jpg" or ".png").
func ProcessAvatar(r io.Reader, maxBytes int64) ([]byte, string, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return nil, "", fmt.Errorf("read avatar: %w", err)
	}
	if int64(len(data)) > maxBytes {
		return nil, "", ErrAvatarTooLarge
	}
	if len(data) == 0 {
		return nil, "", ErrAvatarInvalid
	}
	mt := http.DetectContentType(data)
	if !avatarTypes[mt] {
		return nil, "", ErrAvatarType
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > maxAvatarPixels {
		return nil, "", ErrAvatarInvalid
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, "", ErrAvatarInvalid
	}

	b := src.Bounds()
	side := min(b.Dx(), b.Dy())
	crop := image.Rect(0, 0, side, side).Add(b.Min).Add(image.Pt((b.Dx()-side)/2, (b.Dy()-side)/2))
	n := min(side, AvatarSize)
	dst := image.NewNRGBA(image.Rect(0, 0, n, n))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, crop, draw.Src, nil)
	if mt == "image/jpeg" {
		dst = orient(dst, jpegOrientation(data))
	}

	var out bytes.Buffer
	if dst.Opaque() {
		err = jpeg.Encode(&out, dst, &jpeg.Options{Quality: 88})
		return out.Bytes(), ".jpg", err
	}
	err = (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&out, dst)
	return out.Bytes(), ".png", err
}

// orient applies an EXIF orientation (1-8) to a square image.
func orient(img *image.NRGBA, o int) *image.NRGBA {
	if o <= 1 || o > 8 {
		return img
	}
	n := img.Bounds().Dx()
	out := image.NewNRGBA(img.Bounds())
	m := n - 1
	for y := range n {
		for x := range n {
			var sx, sy int
			switch o {
			case 2: // mirror horizontal
				sx, sy = m-x, y
			case 3: // rotate 180
				sx, sy = m-x, m-y
			case 4: // mirror vertical
				sx, sy = x, m-y
			case 5: // transpose
				sx, sy = y, x
			case 6: // rotate 90 CW
				sx, sy = y, m-x
			case 7: // transverse
				sx, sy = m-y, m-x
			case 8: // rotate 90 CCW
				sx, sy = m-y, x
			}
			si := img.PixOffset(sx, sy)
			di := out.PixOffset(x, y)
			copy(out.Pix[di:di+4], img.Pix[si:si+4])
		}
	}
	return out
}

// jpegOrientation returns the EXIF orientation tag (0x0112) of a JPEG, or 1
// when there is none or the EXIF block is malformed.
func jpegOrientation(data []byte) int {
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

// AvatarStore keeps avatar files in <paths.data>/avatars. All access goes
// through an os.Root, so a bad avatar_path can't escape the directory.
type AvatarStore struct {
	root *os.Root
}

// OpenAvatarStore creates (if needed) and opens dir.
func OpenAvatarStore(dir string) (*AvatarStore, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("create avatars directory: %w", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("open avatars directory: %w", err)
	}
	return &AvatarStore{root: root}, nil
}

// Close releases the directory handle.
func (a *AvatarStore) Close() error { return a.root.Close() }

// fileName maps an avatar_path ("avatars/<name>") to the file name inside
// the store, or "" if it is not one.
func fileName(avatarPath string) string {
	name, ok := strings.CutPrefix(avatarPath, AvatarsDirName+"/")
	if !ok || name == "" || strings.ContainsAny(name, `/\`) || name != path.Base(name) {
		return ""
	}
	return name
}

// save writes data atomically as a new file for userID and returns its
// avatar_path. A fresh random name per upload lets clients cache avatar URLs
// forever.
func (a *AvatarStore) save(userID int64, data []byte, ext string) (string, error) {
	var rnd [8]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return "", err
	}
	name := strconv.FormatInt(userID, 10) + "-" + hex.EncodeToString(rnd[:]) + ext
	tmp := ".tmp-" + name
	f, err := a.root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		return "", fmt.Errorf("create avatar: %w", err)
	}
	_, werr := f.Write(data)
	serr := f.Sync()
	cerr := f.Close()
	if err := errors.Join(werr, serr, cerr); err != nil {
		_ = a.root.Remove(tmp)
		return "", fmt.Errorf("write avatar: %w", err)
	}
	if err := a.root.Rename(tmp, name); err != nil {
		_ = a.root.Remove(tmp)
		return "", fmt.Errorf("store avatar: %w", err)
	}
	return AvatarsDirName + "/" + name, nil
}

// Open opens the avatar file of avatarPath.
func (a *AvatarStore) Open(avatarPath string) (*os.File, error) {
	name := fileName(avatarPath)
	if name == "" {
		return nil, os.ErrNotExist
	}
	return a.root.Open(name)
}

// remove deletes the avatar file of avatarPath; a missing file is fine.
func (a *AvatarStore) remove(avatarPath string) error {
	name := fileName(avatarPath)
	if name == "" {
		return nil
	}
	if err := a.root.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
