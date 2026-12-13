// Package prefs resolves user preferences: the user's user_preferences row
// merged over the server defaults from config (a NULL column, or no row at
// all, means "use the default").
package prefs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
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
	ViewerInsights bool   `json:"viewer_insights"`
	// SilentNotifications: notifications still arrive, but the bell shows no badge.
	SilentNotifications bool `json:"silent_notifications"`
	// TocPosition: where the table of contents shows (right|left|off).
	TocPosition string `json:"toc_position"`
	// Shortcuts are the user's keyboard shortcut overrides (action id →
	// combo, "" = disabled); never nil. The client merges them over its
	// built-in defaults.
	Shortcuts map[string]string `json:"shortcuts"`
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
		NoteTextSize: d.NoteTextSize, SyntaxTheme: d.SyntaxTheme, ViewerInsights: d.ViewerInsights,
		SilentNotifications: d.SilentNotifications, TocPosition: d.TocPosition,
		Shortcuts: map[string]string{},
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
	p, _, err := s.Update(ctx, userID, Patch{Theme: &theme})
	return p, err
}

// Patch changes some preferences; nil fields are kept.
type Patch struct {
	Theme               *string `json:"theme"`
	DateFormat          *string `json:"date_format"`
	TimeFormat          *string `json:"time_format"`
	FirstDayOfWeek      *string `json:"first_day_of_week"`
	Autosave            *bool   `json:"autosave"`
	NoteTextSize        *int    `json:"note_text_size"`
	SyntaxTheme         *string `json:"syntax_theme"`
	ViewerInsights      *bool   `json:"viewer_insights"`
	SilentNotifications *bool   `json:"silent_notifications"`
	TocPosition         *string `json:"toc_position"`
	// Shortcuts, when set, replaces the whole override map ({} clears it).
	Shortcuts *map[string]string `json:"shortcuts"`
}

// Empty reports whether the patch changes nothing.
func (p Patch) Empty() bool {
	return p.Theme == nil && p.DateFormat == nil && p.TimeFormat == nil && p.FirstDayOfWeek == nil &&
		p.Autosave == nil && p.NoteTextSize == nil && p.SyntaxTheme == nil && p.ViewerInsights == nil &&
		p.SilentNotifications == nil && p.TocPosition == nil && p.Shortcuts == nil
}

// InvalidError names the preference that has a bad value.
type InvalidError struct {
	Field string
	Msg   string
}

func (e *InvalidError) Error() string { return "prefs: " + e.Field + ": " + e.Msg }

// Unwrap makes errors.Is(err, ErrInvalid) work.
func (e *InvalidError) Unwrap() error { return ErrInvalid }

func oneOf(field string, v *string, allowed []string) error {
	if v != nil && !slices.Contains(allowed, *v) {
		return &InvalidError{Field: field, Msg: "must be one of " + strings.Join(allowed, ", ")}
	}
	return nil
}

// Validate checks every set field.
func (p Patch) Validate() error {
	if err := oneOf("theme", p.Theme, config.Themes); err != nil {
		return err
	}
	if err := oneOf("date_format", p.DateFormat, config.DateFormats); err != nil {
		return err
	}
	if err := oneOf("time_format", p.TimeFormat, config.TimeFormats); err != nil {
		return err
	}
	if err := oneOf("first_day_of_week", p.FirstDayOfWeek, config.FirstDays); err != nil {
		return err
	}
	if err := oneOf("syntax_theme", p.SyntaxTheme, config.SyntaxThemes); err != nil {
		return err
	}
	if err := oneOf("toc_position", p.TocPosition, config.TocPositions); err != nil {
		return err
	}
	if err := validateShortcuts(p.Shortcuts); err != nil {
		return err
	}
	if n := p.NoteTextSize; n != nil && (*n < config.MinNoteTextPx || *n > config.MaxNoteTextPx) {
		return &InvalidError{Field: "note_text_size", Msg: fmt.Sprintf("must be between %d and %d", config.MinNoteTextPx, config.MaxNoteTextPx)}
	}
	return nil
}

// Update stores the set fields of p and returns the new effective
// preferences plus the names of the preferences whose effective value
// changed. Errors: *InvalidError (wraps ErrInvalid).
func (s *Service) Update(ctx context.Context, userID int64, p Patch) (Preferences, []string, error) {
	if err := p.Validate(); err != nil {
		return Preferences{}, nil, err
	}
	before, err := s.Get(ctx, userID)
	if err != nil {
		return Preferences{}, nil, err
	}
	var size *int64
	if p.NoteTextSize != nil {
		n := int64(*p.NoteTextSize)
		size = &n
	}
	var shortcuts *string
	if p.Shortcuts != nil {
		m := *p.Shortcuts
		if m == nil {
			m = map[string]string{}
		}
		b, err := json.Marshal(m)
		if err != nil {
			return Preferences{}, nil, fmt.Errorf("prefs: encode shortcuts: %w", err)
		}
		js := string(b)
		shortcuts = &js
	}
	err = s.db.Write.UpdateUserPreferences(ctx, gen.UpdateUserPreferencesParams{
		UserID: userID, Theme: p.Theme, DateFormat: p.DateFormat, TimeFormat: p.TimeFormat,
		FirstDayOfWeek: p.FirstDayOfWeek, Autosave: p.Autosave, NoteTextSize: size, SyntaxTheme: p.SyntaxTheme,
		ViewerInsights: p.ViewerInsights, SilentNotifications: p.SilentNotifications, TocPosition: p.TocPosition,
		Shortcuts: shortcuts, Now: s.now().UnixMilli(),
	})
	if err != nil {
		return Preferences{}, nil, fmt.Errorf("prefs: update user %d: %w", userID, err)
	}
	after, err := s.Get(ctx, userID)
	if err != nil {
		return Preferences{}, nil, err
	}
	return after, changed(before, after), nil
}

func changed(a, b Preferences) []string {
	var out []string
	add := func(name string, diff bool) {
		if diff {
			out = append(out, name)
		}
	}
	add("theme", a.Theme != b.Theme)
	add("date_format", a.DateFormat != b.DateFormat)
	add("time_format", a.TimeFormat != b.TimeFormat)
	add("first_day_of_week", a.FirstDayOfWeek != b.FirstDayOfWeek)
	add("autosave", a.Autosave != b.Autosave)
	add("note_text_size", a.NoteTextSize != b.NoteTextSize)
	add("syntax_theme", a.SyntaxTheme != b.SyntaxTheme)
	add("viewer_insights", a.ViewerInsights != b.ViewerInsights)
	add("silent_notifications", a.SilentNotifications != b.SilentNotifications)
	add("toc_position", a.TocPosition != b.TocPosition)
	add("shortcuts", !maps.Equal(a.Shortcuts, b.Shortcuts))
	return out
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
	if row.ViewerInsights != nil {
		p.ViewerInsights = *row.ViewerInsights
	}
	if row.SilentNotifications != nil {
		p.SilentNotifications = *row.SilentNotifications
	}
	if row.TocPosition != nil {
		p.TocPosition = *row.TocPosition
	}
	p.Shortcuts = map[string]string{}
	if row.Shortcuts != nil {
		var m map[string]string
		// A corrupt value is ignored rather than failing Get.
		if json.Unmarshal([]byte(*row.Shortcuts), &m) == nil && m != nil {
			p.Shortcuts = m
		}
	}
	return p
}
