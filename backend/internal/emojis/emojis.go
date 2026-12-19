// Package emojis manages custom emojis (v2.3.0, migration 00020): images
// admins upload, which `:name:` renders in notes. The uploaded bytes are
// never stored: the image is decoded, scaled to fit Size×Size (keeping its
// aspect ratio; the first frame of an animated GIF) and re-encoded as PNG,
// which also strips its metadata. Files live in <paths.data>/emojis under a
// random name per upload, opened through an os.Root.
package emojis

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/imaging"
)

const (
	// Size is the box a stored emoji fits into, in pixels.
	Size = 128
	// DirName is the emojis directory inside paths.data.
	DirName = "emojis"
	// DefaultMaxBytes is the upload limit when Config.MaxBytes is 0.
	DefaultMaxBytes = 256 << 10
)

var (
	// ErrInvalidName: the name is not [a-z0-9_+-]{1,32}.
	ErrInvalidName = errors.New("invalid emoji name")
	// ErrNameTaken: an emoji with this name exists.
	ErrNameTaken = errors.New("emoji name taken")
	// ErrNotFound: no such emoji.
	ErrNotFound = errors.New("emoji not found")
	// ErrInvalidZip: an import body is not a zip file.
	ErrInvalidZip = errors.New("not a zip file")
	// ErrTooLarge, ErrType, ErrInvalidImage: see package imaging.
	ErrTooLarge     = imaging.ErrTooLarge
	ErrType         = imaging.ErrType
	ErrInvalidImage = imaging.ErrInvalid
)

var nameRE = regexp.MustCompile(`^[a-z0-9_+-]{1,32}$`)

// ValidName reports whether name is a valid emoji name: [a-z0-9_+-]{1,32}
// and not only digits, so a time like "10:30:" never reads as an emoji.
func ValidName(name string) bool {
	return nameRE.MatchString(name) && strings.Trim(name, "0123456789") != ""
}

// Config configures a Service.
type Config struct {
	DB       *db.DB
	Dir      string           // <paths.data>/emojis, created if needed
	MaxBytes int64            // upload limit (uploads.max_emoji_kb); 0 = DefaultMaxBytes
	Now      func() time.Time // nil: time.Now
}

// Service stores custom emojis.
type Service struct {
	db       *db.DB
	root     *os.Root
	maxBytes int64
	now      func() time.Time
	mu       sync.Mutex // serializes "name free → write file → insert row"
}

// Open creates (if needed) and opens the emojis directory.
func Open(c Config) (*Service, error) {
	if err := os.MkdirAll(c.Dir, 0o750); err != nil {
		return nil, fmt.Errorf("create emojis directory: %w", err)
	}
	root, err := os.OpenRoot(c.Dir)
	if err != nil {
		return nil, fmt.Errorf("open emojis directory: %w", err)
	}
	s := &Service{db: c.DB, root: root, maxBytes: c.MaxBytes, now: c.Now}
	if s.maxBytes <= 0 {
		s.maxBytes = DefaultMaxBytes
	}
	if s.now == nil {
		s.now = time.Now
	}
	return s, nil
}

// Close releases the directory handle.
func (s *Service) Close() error { return s.root.Close() }

// MaxBytes is the upload limit in bytes.
func (s *Service) MaxBytes() int64 { return s.maxBytes }

// Version is the cache-busting value of an emoji's URL (?v=): its file name
// without the extension, new for every upload.
func Version(e gen.CustomEmoji) string { return strings.TrimSuffix(e.File, path.Ext(e.File)) }

// List returns every emoji by name.
func (s *Service) List(ctx context.Context) ([]gen.CustomEmoji, error) {
	list, err := s.db.Read.ListCustomEmojis(ctx)
	if err != nil {
		return nil, fmt.Errorf("list emojis: %w", err)
	}
	return list, nil
}

// UsedIn returns the emojis whose `:name:` appears in content.
func (s *Service) UsedIn(ctx context.Context, content string) ([]gen.CustomEmoji, error) {
	if !strings.Contains(content, ":") {
		return []gen.CustomEmoji{}, nil
	}
	all, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	out := all[:0]
	for _, e := range all {
		if strings.Contains(content, ":"+e.Name+":") {
			out = append(out, e)
		}
	}
	return out, nil
}

// Create processes the image in r and stores it as emoji name. Errors:
// ErrInvalidName, ErrNameTaken, ErrTooLarge, ErrType, ErrInvalidImage.
func (s *Service) Create(ctx context.Context, userID int64, name string, r io.Reader) (gen.CustomEmoji, error) {
	if !ValidName(name) {
		return gen.CustomEmoji{}, ErrInvalidName
	}
	if _, err := s.db.Read.GetCustomEmojiByName(ctx, name); err == nil {
		return gen.CustomEmoji{}, ErrNameTaken // before the decode work
	}
	img, err := imaging.Decode(r, s.maxBytes)
	if err != nil {
		return gen.CustomEmoji{}, err
	}
	data, err := imaging.EncodePNG(imaging.Fit(img, Size, Size))
	if err != nil {
		return gen.CustomEmoji{}, fmt.Errorf("encode emoji: %w", err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	_, err = s.db.Read.GetCustomEmojiByName(ctx, name)
	switch {
	case err == nil:
		return gen.CustomEmoji{}, ErrNameTaken
	case !errors.Is(err, sql.ErrNoRows):
		return gen.CustomEmoji{}, fmt.Errorf("find emoji: %w", err)
	}
	file, err := s.save(data)
	if err != nil {
		return gen.CustomEmoji{}, err
	}
	var by *int64
	if userID > 0 {
		by = &userID
	}
	e, err := s.db.Write.CreateCustomEmoji(ctx, gen.CreateCustomEmojiParams{
		Name: name, File: file, CreatedBy: by, Now: s.now().UnixMilli(),
	})
	if err != nil {
		_ = s.root.Remove(file)
		return gen.CustomEmoji{}, fmt.Errorf("create emoji: %w", err)
	}
	return e, nil
}

// save writes data atomically under a new random name and returns it.
func (s *Service) save(data []byte) (string, error) {
	var rnd [12]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return "", err
	}
	name := hex.EncodeToString(rnd[:]) + ".png"
	tmp := ".tmp-" + name
	f, err := s.root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		return "", fmt.Errorf("create emoji file: %w", err)
	}
	_, werr := f.Write(data)
	serr := f.Sync()
	cerr := f.Close()
	if err := errors.Join(werr, serr, cerr); err != nil {
		_ = s.root.Remove(tmp)
		return "", fmt.Errorf("write emoji file: %w", err)
	}
	if err := s.root.Rename(tmp, name); err != nil {
		_ = s.root.Remove(tmp)
		return "", fmt.Errorf("store emoji file: %w", err)
	}
	return name, nil
}

// Delete deletes emoji id and its file and returns what it was.
func (s *Service) Delete(ctx context.Context, id int64) (gen.CustomEmoji, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, err := s.db.Read.GetCustomEmoji(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return e, ErrNotFound
	}
	if err != nil {
		return e, fmt.Errorf("get emoji: %w", err)
	}
	if err := s.db.Write.DeleteCustomEmoji(ctx, id); err != nil {
		return e, fmt.Errorf("delete emoji: %w", err)
	}
	if err := s.root.Remove(e.File); err != nil && !errors.Is(err, os.ErrNotExist) {
		return e, fmt.Errorf("delete emoji file: %w", err)
	}
	return e, nil
}

// OpenByName opens the image of emoji name.
func (s *Service) OpenByName(ctx context.Context, name string) (gen.CustomEmoji, *os.File, error) {
	if !ValidName(name) {
		return gen.CustomEmoji{}, nil, ErrNotFound
	}
	e, err := s.db.Read.GetCustomEmojiByName(ctx, name)
	if errors.Is(err, sql.ErrNoRows) {
		return e, nil, ErrNotFound
	}
	if err != nil {
		return e, nil, fmt.Errorf("get emoji: %w", err)
	}
	if e.File == "" || e.File != path.Base(e.File) || strings.ContainsAny(e.File, `/\`) {
		return e, nil, ErrNotFound
	}
	f, err := s.root.Open(e.File)
	if errors.Is(err, os.ErrNotExist) {
		return e, nil, ErrNotFound
	}
	if err != nil {
		return e, nil, fmt.Errorf("open emoji: %w", err)
	}
	return e, f, nil
}
