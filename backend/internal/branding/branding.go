// Package branding stores the users' personal logos (v4.0.0): every user may
// set their own logo, shown only to them. A logo is never stored as
// uploaded: it is decoded, fitted into LogoSize×LogoSize without upscaling
// and re-encoded as PNG (package imaging), under a random name in
// <paths.data>/branding, opened through an os.Root. The file name lives in
// user_preferences.brand_logo.
package branding

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/imaging"
	"github.com/vukilis/bedocu/internal/prefs"
)

const (
	// LogoSize is the box a stored logo fits into, in pixels.
	LogoSize = 256
	// DirName is the branding directory inside paths.data.
	DirName = "branding"
	// DefaultMaxLogoBytes is the upload limit when Config.MaxLogoBytes is 0.
	DefaultMaxLogoBytes = 1 << 20
)

var (
	// ErrNoLogo: the user has no logo (or its file is gone).
	ErrNoLogo = errors.New("branding: no logo")
	// ErrTooLarge, ErrType, ErrInvalidImage: see package imaging.
	ErrTooLarge     = imaging.ErrTooLarge
	ErrType         = imaging.ErrType
	ErrInvalidImage = imaging.ErrInvalid
)

// Config configures a Service.
type Config struct {
	DB           *db.DB
	Dir          string // <paths.data>/branding, created if needed
	MaxLogoBytes int64  // uploads.max_logo_kb in bytes; 0 = DefaultMaxLogoBytes
	Logger       *slog.Logger
	Now          func() time.Time
}

// Service stores the personal logos.
type Service struct {
	db       *db.DB
	root     *os.Root
	maxBytes int64
	logger   *slog.Logger
	now      func() time.Time

	mu sync.Mutex // serializes writes (DB row + logo file)
}

// Open creates (if needed) the branding directory and removes the files in
// it that no user's preferences name (e.g. the workspace logo of v4.0.0,
// or a file left by a crash).
func Open(ctx context.Context, c Config) (*Service, error) {
	if err := os.MkdirAll(c.Dir, 0o750); err != nil {
		return nil, fmt.Errorf("create branding directory: %w", err)
	}
	root, err := os.OpenRoot(c.Dir)
	if err != nil {
		return nil, fmt.Errorf("open branding directory: %w", err)
	}
	s := &Service{db: c.DB, root: root, maxBytes: c.MaxLogoBytes, logger: c.Logger, now: c.Now}
	if s.maxBytes <= 0 {
		s.maxBytes = DefaultMaxLogoBytes
	}
	if s.logger == nil {
		s.logger = slog.Default()
	}
	if s.now == nil {
		s.now = time.Now
	}
	if err := s.removeOrphans(ctx); err != nil {
		_ = root.Close()
		return nil, err
	}
	return s, nil
}

// Close releases the directory handle.
func (s *Service) Close() error { return s.root.Close() }

// MaxLogoBytes is the logo upload limit in bytes.
func (s *Service) MaxLogoBytes() int64 { return s.maxBytes }

// removeOrphans deletes every regular file in the directory that no
// user_preferences.brand_logo references.
func (s *Service) removeOrphans(ctx context.Context) error {
	used, err := s.db.Read.ListUserBrandLogos(ctx)
	if err != nil {
		return fmt.Errorf("list user logos: %w", err)
	}
	keep := make(map[string]bool, len(used))
	for _, name := range used {
		if name != nil {
			keep[*name] = true
		}
	}
	dir, err := s.root.Open(".")
	if err != nil {
		return fmt.Errorf("read branding directory: %w", err)
	}
	entries, err := dir.ReadDir(-1)
	_ = dir.Close()
	if err != nil {
		return fmt.Errorf("read branding directory: %w", err)
	}
	for _, e := range entries {
		if !e.Type().IsRegular() || keep[e.Name()] {
			continue
		}
		if err := s.root.Remove(e.Name()); err != nil {
			s.logger.WarnContext(ctx, "branding: remove unused file", "file", e.Name(), "err", err)
			continue
		}
		s.logger.InfoContext(ctx, "branding: removed unused file", "file", e.Name())
	}
	return nil
}

// SetUserLogo processes the image in r and makes it userID's personal logo
// (the old file is removed). Errors: ErrTooLarge, ErrType, ErrInvalidImage.
func (s *Service) SetUserLogo(ctx context.Context, userID int64, r io.Reader) error {
	img, err := imaging.Decode(r, s.maxBytes)
	if err != nil {
		return err
	}
	data, err := imaging.EncodePNG(imaging.Fit(img, LogoSize, LogoSize))
	if err != nil {
		return fmt.Errorf("encode logo: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	file, err := s.save(data)
	if err != nil {
		return err
	}
	old, err := s.replaceUserLogo(ctx, userID, &file)
	if err != nil {
		_ = s.root.Remove(file)
		return err
	}
	s.removeFile(old)
	return nil
}

// DeleteUserLogo removes userID's personal logo (back to the built-in
// logo). Errors: ErrNoLogo.
func (s *Service) DeleteUserLogo(ctx context.Context, userID int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, err := s.userLogo(ctx, userID)
	if err != nil {
		return err
	}
	if old == "" {
		return ErrNoLogo
	}
	if _, err := s.replaceUserLogo(ctx, userID, nil); err != nil {
		return err
	}
	s.removeFile(old)
	return nil
}

// replaceUserLogo stores file (nil = none) as userID's logo and returns the
// previous file name.
func (s *Service) replaceUserLogo(ctx context.Context, userID int64, file *string) (string, error) {
	var old string
	err := s.db.WithTx(ctx, func(q gen.Querier) error {
		row, err := q.GetUserPreferences(ctx, userID)
		switch {
		case err == nil:
			if row.BrandLogo != nil {
				old = *row.BrandLogo
			}
		case errors.Is(err, sql.ErrNoRows):
		default:
			return err
		}
		return q.SetUserPreferenceBrandLogo(ctx, gen.SetUserPreferenceBrandLogoParams{
			UserID: userID, BrandLogo: file, Now: s.now().UnixMilli(),
		})
	})
	if err != nil {
		return "", fmt.Errorf("store user logo: %w", err)
	}
	return old, nil
}

// userLogo returns userID's logo file name ("" = none).
func (s *Service) userLogo(ctx context.Context, userID int64) (string, error) {
	row, err := s.db.Read.GetUserPreferences(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read user logo: %w", err)
	}
	if row.BrandLogo == nil || !prefs.ValidLogoFile(*row.BrandLogo) {
		return "", nil
	}
	return *row.BrandLogo, nil
}

// OpenUserLogo opens userID's personal logo and returns its version (the
// ?v= of its URL). Errors: ErrNoLogo.
func (s *Service) OpenUserLogo(ctx context.Context, userID int64) (string, *os.File, error) {
	name, err := s.userLogo(ctx, userID)
	if err != nil {
		return "", nil, err
	}
	if name == "" {
		return "", nil, ErrNoLogo
	}
	f, err := s.root.Open(name)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil, ErrNoLogo
	}
	if err != nil {
		return "", nil, fmt.Errorf("open user logo: %w", err)
	}
	return strings.TrimSuffix(name, path.Ext(name)), f, nil
}

// RemoveFile deletes a stored logo file by name; best effort. Used when a
// user account (and with it its preferences row) is deleted.
func (s *Service) RemoveFile(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.removeFile(name)
}

// removeFile deletes a stored logo file; best effort (a leftover file is
// harmless and removed at the next start).
func (s *Service) removeFile(name string) {
	if !prefs.ValidLogoFile(name) {
		return
	}
	_ = s.root.Remove(name)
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
		return "", fmt.Errorf("create logo file: %w", err)
	}
	_, werr := f.Write(data)
	serr := f.Sync()
	cerr := f.Close()
	if err := errors.Join(werr, serr, cerr); err != nil {
		_ = s.root.Remove(tmp)
		return "", fmt.Errorf("write logo file: %w", err)
	}
	if err := s.root.Rename(tmp, name); err != nil {
		_ = s.root.Remove(tmp)
		return "", fmt.Errorf("store logo file: %w", err)
	}
	return name, nil
}
