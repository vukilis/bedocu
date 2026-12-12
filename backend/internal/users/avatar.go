package users

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"os"
	"path"
	"strconv"
	"strings"

	"github.com/vukilis/bedocu/internal/imaging"
)

// Avatar limits.
const (
	// AvatarSize is the edge of the stored square avatar in pixels.
	AvatarSize = 256
	// AvatarsDirName is the avatars directory inside paths.data; it prefixes
	// users.avatar_path.
	AvatarsDirName = "avatars"
)

var (
	// ErrAvatarTooLarge: the upload is over uploads.max_avatar_kb.
	ErrAvatarTooLarge = imaging.ErrTooLarge
	// ErrAvatarType: not a PNG, JPEG, GIF or WebP image.
	ErrAvatarType = imaging.ErrType
	// ErrAvatarInvalid: the image can't be decoded or its dimensions are unusable.
	ErrAvatarInvalid = imaging.ErrInvalid
)

// ProcessAvatar reads an uploaded image (at most maxBytes), center-crops it
// to a square, scales it to at most AvatarSize×AvatarSize, applies the JPEG
// EXIF orientation and re-encodes it, which also strips all metadata.
// Opaque images become JPEG, images with transparency PNG. It returns the
// encoded bytes and the file extension (".jpg" or ".png").
func ProcessAvatar(r io.Reader, maxBytes int64) ([]byte, string, error) {
	src, err := imaging.Decode(r, maxBytes)
	if err != nil {
		return nil, "", err
	}
	b := src.Bounds()
	side := min(b.Dx(), b.Dy())
	crop := image.Rect(0, 0, side, side).Add(b.Min).Add(image.Pt((b.Dx()-side)/2, (b.Dy()-side)/2))
	n := min(side, AvatarSize)
	dst := imaging.Orient(imaging.Scale(src, crop, n, n), src.Orientation)

	if dst.Opaque() {
		var out bytes.Buffer
		err = jpeg.Encode(&out, dst, &jpeg.Options{Quality: 88})
		return out.Bytes(), ".jpg", err
	}
	data, err := imaging.EncodePNG(dst)
	return data, ".png", err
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
