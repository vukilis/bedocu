// Package workspace holds the instance-wide settings admins change at
// runtime (v4.0.0, migration 00023): the workspace name, description and
// logo, and the workspace defaults for colour theme, accent colours, TOC
// position and start view. Precedence of every default: code < env
// (config.Defaults) < workspace setting < user preference.
//
// Settings live in the workspace_settings table (one row per key; a missing
// key means the config default). The Service loads them at startup and
// keeps them in memory; every write goes through it (one process per
// database). The logo is never stored as uploaded: it is decoded, fitted
// into LogoSize×LogoSize without upscaling and re-encoded as PNG (package
// imaging), under a random name in <paths.data>/branding, opened through
// an os.Root.
package workspace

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
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/imaging"
	"github.com/vukilis/bedocu/internal/prefs"
)

// Setting keys (workspace_settings.key).
const (
	KeyName            = "name"
	KeyDescription     = "description"
	KeyLogo            = "logo"
	KeyColorTheme      = "color_theme"
	KeyAccentColor     = "accent_color"
	KeyAccentTextColor = "accent_text_color"
	KeyTocPosition     = "toc_position"
	KeyStartView       = "start_view"
)

const (
	// DefaultName is the workspace name when none is set.
	DefaultName = "bedocu"
	// DefaultDescription is the workspace description when none is set: what
	// the app is, shown on the login page and (until a user sets their own)
	// under the welcome line on Home.
	DefaultDescription = prefs.DefaultBrandDescription
	// MaxNameRunes and MaxDescriptionRunes cap the free-text settings.
	MaxNameRunes        = 64
	MaxDescriptionRunes = 280
	// LogoSize is the box a stored logo fits into, in pixels.
	LogoSize = 256
	// DirName is the branding directory inside paths.data.
	DirName = "branding"
	// DefaultMaxLogoBytes is the upload limit when Config.MaxLogoBytes is 0.
	DefaultMaxLogoBytes = 1 << 20
)

var (
	// ErrInvalid: a setting has a bad value (see InvalidError).
	ErrInvalid = errors.New("workspace: invalid value")
	// ErrNoLogo: no logo is set (or its file is gone).
	ErrNoLogo = errors.New("workspace: no logo")
	// ErrTooLarge, ErrType, ErrInvalidImage: see package imaging.
	ErrTooLarge     = imaging.ErrTooLarge
	ErrType         = imaging.ErrType
	ErrInvalidImage = imaging.ErrInvalid
)

// InvalidError names the setting that has a bad value.
type InvalidError struct {
	Field string
	Msg   string
}

func (e *InvalidError) Error() string { return "workspace: " + e.Field + ": " + e.Msg }

// Unwrap makes errors.Is(err, ErrInvalid) work.
func (e *InvalidError) Unwrap() error { return ErrInvalid }

// Settings are the effective workspace settings (config defaults overlaid
// with the stored keys).
type Settings struct {
	Name        string
	Description string
	// Logo is the file name in the branding directory, "" = built-in logo.
	Logo            string
	ColorTheme      string
	AccentColor     string // "" = the palette's own
	AccentTextColor string // "" = the palette's own
	TocPosition     string
	StartView       string
}

// LogoVersion is the cache-busting value of the logo URL (?v=): the file
// name without the extension, new for every upload; "" without a logo.
func (s Settings) LogoVersion() string { return strings.TrimSuffix(s.Logo, path.Ext(s.Logo)) }

// LogoURL is the logo's URL, "" without a logo.
func (s Settings) LogoURL() string {
	if s.Logo == "" {
		return ""
	}
	return "/api/v1/branding/logo?v=" + s.LogoVersion()
}

// Patch changes some settings: nil fields are kept, "" deletes the key (back
// to the config default).
type Patch struct {
	Name            *string `json:"name"`
	Description     *string `json:"description"`
	ColorTheme      *string `json:"color_theme"`
	AccentColor     *string `json:"accent_color"`
	AccentTextColor *string `json:"accent_text_color"`
	TocPosition     *string `json:"toc_position"`
	StartView       *string `json:"start_view"`
}

// Change is one changed key: its effective value before and after.
type Change struct {
	Key string
	Old string
	New string
}

// Config configures a Service.
type Config struct {
	DB           *db.DB
	Dir          string          // <paths.data>/branding, created if needed
	MaxLogoBytes int64           // uploads.max_logo_kb in bytes; 0 = DefaultMaxLogoBytes
	Defaults     config.Defaults // the config layer below the workspace
	Now          func() time.Time
}

// Service caches and writes the workspace settings.
type Service struct {
	db       *db.DB
	root     *os.Root
	maxBytes int64
	defaults config.Defaults
	now      func() time.Time

	wmu sync.Mutex // serializes writes (DB + cache + logo file)
	mu  sync.RWMutex
	raw map[string]string // the stored keys
}

// Open creates (if needed) the branding directory and loads the settings.
func Open(ctx context.Context, c Config) (*Service, error) {
	if err := os.MkdirAll(c.Dir, 0o750); err != nil {
		return nil, fmt.Errorf("create branding directory: %w", err)
	}
	root, err := os.OpenRoot(c.Dir)
	if err != nil {
		return nil, fmt.Errorf("open branding directory: %w", err)
	}
	s := &Service{db: c.DB, root: root, maxBytes: c.MaxLogoBytes, defaults: c.Defaults, now: c.Now}
	if s.maxBytes <= 0 {
		s.maxBytes = DefaultMaxLogoBytes
	}
	if s.now == nil {
		s.now = time.Now
	}
	if err := s.Load(ctx); err != nil {
		_ = root.Close()
		return nil, err
	}
	return s, nil
}

// Close releases the directory handle.
func (s *Service) Close() error { return s.root.Close() }

// MaxLogoBytes is the logo upload limit in bytes.
func (s *Service) MaxLogoBytes() int64 { return s.maxBytes }

// Load (re)reads the stored settings into memory.
func (s *Service) Load(ctx context.Context) error {
	rows, err := s.db.Read.ListWorkspaceSettings(ctx)
	if err != nil {
		return fmt.Errorf("load workspace settings: %w", err)
	}
	raw := make(map[string]string, len(rows))
	for _, r := range rows {
		raw[r.Key] = r.Value
	}
	s.mu.Lock()
	s.raw = raw
	s.mu.Unlock()
	return nil
}

// Get returns the effective settings.
func (s *Service) Get() Settings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.effective(s.raw)
}

// effective overlays raw on the defaults. Stored values that are no longer
// valid (e.g. a colour theme removed in a later version) fall back.
func (s *Service) effective(raw map[string]string) Settings {
	d := s.defaults
	out := Settings{
		Name: DefaultName, Description: DefaultDescription,
		ColorTheme: d.ColorTheme, TocPosition: d.TocPosition, StartView: d.StartView,
	}
	if v := raw[KeyName]; v != "" {
		out.Name = v
	}
	if v := raw[KeyDescription]; v != "" {
		out.Description = v
	}
	if v := raw[KeyLogo]; v != "" && v == path.Base(v) && !strings.ContainsAny(v, `/\`) {
		out.Logo = v
	}
	if v := raw[KeyColorTheme]; slices.Contains(config.ColorThemes, v) {
		out.ColorTheme = v
	}
	if v := raw[KeyAccentColor]; config.ValidColor(v) {
		out.AccentColor = v
	}
	if v := raw[KeyAccentTextColor]; config.ValidColor(v) {
		out.AccentTextColor = v
	}
	if v := raw[KeyTocPosition]; slices.Contains(config.TocPositions, v) {
		out.TocPosition = v
	}
	if v := raw[KeyStartView]; config.ValidStartView(v) {
		out.StartView = v
	}
	return out
}

// field returns the effective value of key.
func (st Settings) field(key string) string {
	switch key {
	case KeyName:
		return st.Name
	case KeyDescription:
		return st.Description
	case KeyLogo:
		return st.Logo
	case KeyColorTheme:
		return st.ColorTheme
	case KeyAccentColor:
		return st.AccentColor
	case KeyAccentTextColor:
		return st.AccentTextColor
	case KeyTocPosition:
		return st.TocPosition
	case KeyStartView:
		return st.StartView
	}
	return ""
}

// entries lists the patch's set fields as key → normalized value ("" =
// delete), validating each. Errors: *InvalidError.
func (p Patch) entries() ([]keyValue, error) {
	var out []keyValue
	add := func(key string, v *string, check func(string) error) error {
		if v == nil {
			return nil
		}
		val := *v
		if val != "" && check != nil {
			if err := check(val); err != nil {
				return err
			}
		}
		out = append(out, keyValue{key, val})
		return nil
	}
	if p.Name != nil {
		n := strings.TrimSpace(*p.Name)
		p.Name = &n
	}
	if p.Description != nil {
		desc := strings.TrimSpace(*p.Description)
		p.Description = &desc
	}
	checks := []struct {
		key   string
		v     *string
		check func(string) error
	}{
		{KeyName, p.Name, func(v string) error {
			if !utf8.ValidString(v) || utf8.RuneCountInString(v) > MaxNameRunes || strings.ContainsAny(v, "\r\n\x00") {
				return &InvalidError{Field: KeyName, Msg: fmt.Sprintf("must be at most %d characters on one line", MaxNameRunes)}
			}
			return nil
		}},
		{KeyDescription, p.Description, func(v string) error {
			if !utf8.ValidString(v) || utf8.RuneCountInString(v) > MaxDescriptionRunes || strings.ContainsRune(v, 0) {
				return &InvalidError{Field: KeyDescription, Msg: fmt.Sprintf("must be at most %d characters", MaxDescriptionRunes)}
			}
			return nil
		}},
		{KeyColorTheme, p.ColorTheme, oneOf(KeyColorTheme, config.ColorThemes)},
		{KeyAccentColor, p.AccentColor, colorCheck(KeyAccentColor)},
		{KeyAccentTextColor, p.AccentTextColor, colorCheck(KeyAccentTextColor)},
		{KeyTocPosition, p.TocPosition, oneOf(KeyTocPosition, config.TocPositions)},
		{KeyStartView, p.StartView, func(v string) error {
			if !config.ValidStartView(v) {
				return &InvalidError{Field: KeyStartView, Msg: "must be home, last, search, recent, project:<id> or document:<id>"}
			}
			return nil
		}},
	}
	for _, c := range checks {
		if err := add(c.key, c.v, c.check); err != nil {
			return nil, err
		}
	}
	return out, nil
}

type keyValue struct{ key, value string }

func oneOf(field string, allowed []string) func(string) error {
	return func(v string) error {
		if !slices.Contains(allowed, v) {
			return &InvalidError{Field: field, Msg: "must be one of " + strings.Join(allowed, ", ")}
		}
		return nil
	}
}

func colorCheck(field string) func(string) error {
	return func(v string) error {
		if !config.ValidColor(v) {
			return &InvalidError{Field: field, Msg: "must be a colour like #1a2b3c (lowercase) or empty"}
		}
		return nil
	}
}

// Empty reports whether the patch changes nothing.
func (p Patch) Empty() bool {
	return p.Name == nil && p.Description == nil && p.ColorTheme == nil && p.AccentColor == nil &&
		p.AccentTextColor == nil && p.TocPosition == nil && p.StartView == nil
}

// Update stores the set fields of p ("" deletes the key) and returns the new
// effective settings and the keys whose effective value changed. Errors:
// *InvalidError (wraps ErrInvalid).
func (s *Service) Update(ctx context.Context, actorID int64, p Patch) (Settings, []Change, error) {
	entries, err := p.entries()
	if err != nil {
		return Settings{}, nil, err
	}
	s.wmu.Lock()
	defer s.wmu.Unlock()
	s.mu.RLock()
	raw := cloneRaw(s.raw)
	s.mu.RUnlock()
	before := s.effective(raw)
	for _, e := range entries {
		if e.value == "" {
			delete(raw, e.key)
		} else {
			raw[e.key] = e.value
		}
	}
	if err := s.write(ctx, actorID, entries); err != nil {
		return Settings{}, nil, err
	}
	s.mu.Lock()
	s.raw = raw
	s.mu.Unlock()
	after := s.effective(raw)
	var changes []Change
	for _, e := range entries {
		if o, n := before.field(e.key), after.field(e.key); o != n {
			changes = append(changes, Change{Key: e.key, Old: o, New: n})
		}
	}
	return after, changes, nil
}

// write stores entries in one transaction ("" deletes the key).
func (s *Service) write(ctx context.Context, actorID int64, entries []keyValue) error {
	var by *int64
	if actorID > 0 {
		by = &actorID
	}
	now := s.now().UnixMilli()
	err := s.db.WithTx(ctx, func(q gen.Querier) error {
		for _, e := range entries {
			if e.value == "" {
				if err := q.DeleteWorkspaceSetting(ctx, e.key); err != nil {
					return err
				}
				continue
			}
			if err := q.SetWorkspaceSetting(ctx, gen.SetWorkspaceSettingParams{
				Setting: e.key, Value: e.value, UpdatedBy: by, Now: now,
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("write workspace settings: %w", err)
	}
	return nil
}

func cloneRaw(m map[string]string) map[string]string {
	out := make(map[string]string, len(m)+1)
	for k, v := range m {
		out[k] = v
	}
	return out
}

// SetLogo processes the image in r, stores it as the logo (the old file is
// removed) and returns the new settings. Errors: ErrTooLarge, ErrType,
// ErrInvalidImage.
func (s *Service) SetLogo(ctx context.Context, actorID int64, r io.Reader) (Settings, error) {
	img, err := imaging.Decode(r, s.maxBytes)
	if err != nil {
		return Settings{}, err
	}
	data, err := imaging.EncodePNG(imaging.Fit(img, LogoSize, LogoSize))
	if err != nil {
		return Settings{}, fmt.Errorf("encode logo: %w", err)
	}
	s.wmu.Lock()
	defer s.wmu.Unlock()
	file, err := s.save(data)
	if err != nil {
		return Settings{}, err
	}
	s.mu.RLock()
	raw := cloneRaw(s.raw)
	s.mu.RUnlock()
	old := raw[KeyLogo]
	if err := s.write(ctx, actorID, []keyValue{{KeyLogo, file}}); err != nil {
		_ = s.root.Remove(file)
		return Settings{}, err
	}
	raw[KeyLogo] = file
	s.mu.Lock()
	s.raw = raw
	s.mu.Unlock()
	s.removeFile(old)
	return s.effective(raw), nil
}

// DeleteLogo removes the logo (back to the built-in one). Errors: ErrNoLogo.
func (s *Service) DeleteLogo(ctx context.Context, actorID int64) (Settings, error) {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	s.mu.RLock()
	raw := cloneRaw(s.raw)
	s.mu.RUnlock()
	old, ok := raw[KeyLogo]
	if !ok {
		return s.effective(raw), ErrNoLogo
	}
	if err := s.write(ctx, actorID, []keyValue{{KeyLogo, ""}}); err != nil {
		return Settings{}, err
	}
	delete(raw, KeyLogo)
	s.mu.Lock()
	s.raw = raw
	s.mu.Unlock()
	s.removeFile(old)
	return s.effective(raw), nil
}

// removeFile deletes a stored logo file; best effort (a leftover file is
// harmless, the setting no longer names it).
func (s *Service) removeFile(name string) {
	if name == "" || name != path.Base(name) || strings.ContainsAny(name, `/\`) {
		return
	}
	_ = s.root.Remove(name)
}

// OpenLogo opens the current logo. Errors: ErrNoLogo.
func (s *Service) OpenLogo() (Settings, *os.File, error) {
	st := s.Get()
	if st.Logo == "" {
		return st, nil, ErrNoLogo
	}
	f, err := s.root.Open(st.Logo)
	if errors.Is(err, os.ErrNotExist) {
		return st, nil, ErrNoLogo
	}
	if err != nil {
		return st, nil, fmt.Errorf("open logo: %w", err)
	}
	return st, f, nil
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

// PrefsDefaults returns the workspace defaults of the user preferences, for
// prefs.Service.SetWorkspace.
func (s *Service) PrefsDefaults() prefs.Workspace {
	st := s.Get()
	return prefs.Workspace{
		ColorTheme: st.ColorTheme, AccentColor: st.AccentColor, AccentTextColor: st.AccentTextColor,
		TocPosition: st.TocPosition, StartView: st.StartView,
		Name: st.Name, Description: st.Description, LogoURL: st.LogoURL(),
	}
}

// User logos (personal branding, v4.0.0): processed like the workspace
// logo and stored in the same directory under a random name; the file name
// lives in user_preferences.brand_logo.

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
	s.wmu.Lock()
	defer s.wmu.Unlock()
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

// DeleteUserLogo removes userID's personal logo (back to the workspace
// logo). Errors: ErrNoLogo.
func (s *Service) DeleteUserLogo(ctx context.Context, userID int64) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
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
	s.wmu.Lock()
	defer s.wmu.Unlock()
	s.removeFile(name)
}
