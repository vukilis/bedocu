// Package prefs resolves user preferences: the user's user_preferences row
// merged over the server defaults from config (a NULL column, or no row at
// all, means "use the default").
package prefs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
)

// ErrInvalid is returned for a preference value outside its allowed set.
var ErrInvalid = errors.New("prefs: invalid value")

// Preferences are a user's effective preferences.
// Keep in sync with Preferences in frontend/src/lib/api/types.ts.
type Preferences struct {
	Theme          string `json:"theme"`
	DateFormat     string `json:"date_format"`
	TimeFormat     string `json:"time_format"`
	FirstDayOfWeek string `json:"first_day_of_week"`
	Autosave       bool   `json:"autosave"`
	NoteTextSize   int    `json:"note_text_size"`
	SyntaxTheme    string `json:"syntax_theme"`
}

// Service reads and writes user preferences.
type Service struct {
	db       *db.DB
	defaults config.Defaults
	now      func() time.Time
}

// NewService returns a Service backed by d, falling back to defaults.
func NewService(d *db.DB, defaults config.Defaults) *Service {
	return &Service{db: d, defaults: defaults, now: time.Now}
}

// Defaults returns the server-wide default preferences.
func (s *Service) Defaults() Preferences {
	d := s.defaults
	return Preferences{
		Theme: d.Theme, DateFormat: d.DateFormat, TimeFormat: d.TimeFormat,
		FirstDayOfWeek: d.FirstDayOfWeek, Autosave: d.Autosave,
		NoteTextSize: d.NoteTextSize, SyntaxTheme: d.SyntaxTheme,
	}
}

// Get returns userID's effective preferences.
func (s *Service) Get(ctx context.Context, userID int64) (Preferences, error) {
	row, err := s.db.Read.GetUserPreferences(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return s.Defaults(), nil
	}
	if err != nil {
		return Preferences{}, fmt.Errorf("prefs: get user %d: %w", userID, err)
	}
	return merge(s.Defaults(), row), nil
}

// SetTheme stores userID's theme (light|dark|system) and returns the new
// effective preferences.
func (s *Service) SetTheme(ctx context.Context, userID int64, theme string) (Preferences, error) {
	if !slices.Contains(config.Themes, theme) {
		return Preferences{}, fmt.Errorf("%w: theme %q", ErrInvalid, theme)
	}
	err := s.db.Write.SetUserTheme(ctx, gen.SetUserThemeParams{
		UserID: userID, Theme: &theme, Now: s.now().UnixMilli(),
	})
	if err != nil {
		return Preferences{}, fmt.Errorf("prefs: set theme for user %d: %w", userID, err)
	}
	return s.Get(ctx, userID)
}

// merge overlays the non-NULL columns of row on p.
func merge(p Preferences, row gen.UserPreference) Preferences {
	if row.Theme != nil {
		p.Theme = *row.Theme
	}
	if row.DateFormat != nil {
		p.DateFormat = *row.DateFormat
	}
	if row.TimeFormat != nil {
		p.TimeFormat = *row.TimeFormat
	}
	if row.FirstDayOfWeek != nil {
		p.FirstDayOfWeek = *row.FirstDayOfWeek
	}
	if row.Autosave != nil {
		p.Autosave = *row.Autosave
	}
	if row.NoteTextSize != nil {
		p.NoteTextSize = int(*row.NoteTextSize)
	}
	if row.SyntaxTheme != nil {
		p.SyntaxTheme = *row.SyntaxTheme
	}
	return p
}
