package oauthapps

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/imaging"
)

// App logos, stored like the personal logos (package branding): never the
// uploaded bytes but a PNG that fits logoSize×logoSize, under a random name
// in LogoDir, opened through an os.Root.

const logoSize = 256

var (
	// ErrNoLogo: the app has no logo (or its file is gone).
	ErrNoLogo = errors.New("oauth app has no logo")
	// ErrTooLarge, ErrType, ErrInvalidImage: see package imaging.
	ErrTooLarge     = imaging.ErrTooLarge
	ErrType         = imaging.ErrType
	ErrInvalidImage = imaging.ErrInvalid

	logoFile = regexp.MustCompile(`^[0-9a-f]{24}\.png$`)
)

// MaxLogoBytes is the logo upload limit in bytes.
func (s *Service) MaxLogoBytes() int64 { return s.maxLogoBytes }

// LogoVersion is the ?v= of a logo file's URL.
func LogoVersion(file string) string { return strings.TrimSuffix(file, ".png") }

func (s *Service) openLogos(ctx context.Context, dir string) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("create oauth logo directory: %w", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("open oauth logo directory: %w", err)
	}
	s.logos = root
	if err := s.removeOrphanLogos(ctx); err != nil {
		_ = root.Close()
		return err
	}
	return nil
}

// removeOrphanLogos deletes the files no app names (left by a crash).
func (s *Service) removeOrphanLogos(ctx context.Context) error {
	used, err := s.db.Read.ListOAuthAppLogos(ctx)
	if err != nil {
		return fmt.Errorf("list oauth logos: %w", err)
	}
	keep := make(map[string]bool, len(used))
	for _, name := range used {
		if name != nil {
			keep[*name] = true
		}
	}
	dir, err := s.logos.Open(".")
	if err != nil {
		return fmt.Errorf("read oauth logo directory: %w", err)
	}
	entries, err := dir.ReadDir(-1)
	_ = dir.Close()
	if err != nil {
		return fmt.Errorf("read oauth logo directory: %w", err)
	}
	for _, e := range entries {
		if e.Type().IsRegular() && !keep[e.Name()] {
			if err := s.logos.Remove(e.Name()); err != nil {
				s.logger.WarnContext(ctx, "oauth logos: remove unused file", "file", e.Name(), "err", err)
			}
		}
	}
	return nil
}

// SetLogo processes the image in r and makes it the app's logo (the old
// file is removed). Errors: ErrNotFound, ErrTooLarge, ErrType,
// ErrInvalidImage.
func (s *Service) SetLogo(ctx context.Context, id int64, r io.Reader) (App, error) {
	img, err := imaging.Decode(r, s.maxLogoBytes)
	if err != nil {
		return App{}, err
	}
	data, err := imaging.EncodePNG(imaging.Fit(img, logoSize, logoSize))
	if err != nil {
		return App{}, fmt.Errorf("encode logo: %w", err)
	}
	s.logoMu.Lock()
	defer s.logoMu.Unlock()
	file, err := s.saveLogo(data)
	if err != nil {
		return App{}, err
	}
	old, app, err := s.replaceLogo(ctx, id, file)
	if err != nil {
		s.removeLogo(file)
		return App{}, err
	}
	s.removeLogo(old)
	return app, nil
}

// DeleteLogo removes the app's logo. Errors: ErrNotFound, ErrNoLogo.
func (s *Service) DeleteLogo(ctx context.Context, id int64) (App, error) {
	s.logoMu.Lock()
	defer s.logoMu.Unlock()
	app, err := s.Get(ctx, id)
	if err != nil {
		return App{}, err
	}
	if app.Logo == "" {
		return app, ErrNoLogo
	}
	old, app, err := s.replaceLogo(ctx, id, "")
	if err != nil {
		return App{}, err
	}
	s.removeLogo(old)
	return app, nil
}

// replaceLogo stores file ("" = none) as the app's logo and returns the
// previous file name and the changed app.
func (s *Service) replaceLogo(ctx context.Context, id int64, file string) (old string, app App, err error) {
	now := s.now().UnixMilli()
	var logo *string
	if file != "" {
		logo = &file
	}
	err = s.db.WithTx(ctx, func(q gen.Querier) (err error) {
		if app, err = getApp(ctx, q, id); err != nil {
			return err
		}
		old, app.Logo, app.UpdatedAt = app.Logo, file, now
		return q.SetOAuthAppLogo(ctx, gen.SetOAuthAppLogoParams{Logo: logo, Now: now, ID: id})
	})
	if err != nil {
		return "", App{}, fmt.Errorf("store oauth app logo: %w", err)
	}
	return old, app, nil
}

// OpenLogo opens an app's logo and returns its version (see LogoVersion).
// Errors: ErrNoLogo (also for an unknown app).
func (s *Service) OpenLogo(ctx context.Context, id int64) (string, *os.File, error) {
	app, err := s.Get(ctx, id)
	if errors.Is(err, ErrNotFound) || (err == nil && !logoFile.MatchString(app.Logo)) {
		return "", nil, ErrNoLogo
	}
	if err != nil {
		return "", nil, err
	}
	f, err := s.logos.Open(app.Logo)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil, ErrNoLogo
	}
	if err != nil {
		return "", nil, fmt.Errorf("open oauth app logo: %w", err)
	}
	return LogoVersion(app.Logo), f, nil
}

// removeLogo deletes a logo file; best effort (a leftover file is removed
// at the next start).
func (s *Service) removeLogo(name string) {
	if logoFile.MatchString(name) {
		_ = s.logos.Remove(name)
	}
}

// saveLogo writes data atomically under a new random name and returns it.
func (s *Service) saveLogo(data []byte) (string, error) {
	var rnd [12]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return "", fmt.Errorf("read random: %w", err)
	}
	name := hex.EncodeToString(rnd[:]) + ".png"
	tmp := ".tmp-" + name
	f, err := s.logos.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		return "", fmt.Errorf("create logo file: %w", err)
	}
	_, werr := f.Write(data)
	serr := f.Sync()
	cerr := f.Close()
	if err := errors.Join(werr, serr, cerr); err != nil {
		_ = s.logos.Remove(tmp)
		return "", fmt.Errorf("write logo file: %w", err)
	}
	if err := s.logos.Rename(tmp, name); err != nil {
		_ = s.logos.Remove(tmp)
		return "", fmt.Errorf("store logo file: %w", err)
	}
	return name, nil
}
