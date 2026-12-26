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
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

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
	// PinnedTabs: how pinned tabs show (icon|short|full).
	PinnedTabs string `json:"pinned_tabs"`
	// ShowTabs: open notes are tabs above the note.
	ShowTabs bool `json:"show_tabs"`
	// TabsMode: how large the tabs are (normal|compact).
	TabsMode string `json:"tabs_mode"`
	// NoteWidth: how wide the read view's text is (normal|wide|full).
	NoteWidth string `json:"note_width"`
	// NoteFont: the font of rendered notes (sans|serif|mono).
	NoteFont string `json:"note_font"`
	// EditorTextSize: px in the editor; 0 = the same as NoteTextSize.
	EditorTextSize int `json:"editor_text_size"`
	// EditorLineNumbers: the editor shows line numbers.
	EditorLineNumbers bool `json:"editor_line_numbers"`
	// EditorWordWrap: the editor wraps long lines.
	EditorWordWrap bool `json:"editor_word_wrap"`
	// NewNoteType: the type a new note starts with (config.NoteTypes).
	NewNoteType string `json:"new_note_type"`
	// SidebarCalendar, SidebarTemplates: the sidebar shows these sections.
	SidebarCalendar  bool `json:"sidebar_calendar"`
	SidebarTemplates bool `json:"sidebar_templates"`
	// SidebarDensity: how tall the sidebar's rows are (normal|compact).
	SidebarDensity string `json:"sidebar_density"`
	// EmbedsAutoload: embeds load when scrolled into view, without a click.
	EmbedsAutoload bool `json:"embeds_autoload"`
	// Shortcuts are the user's keyboard shortcut overrides (action id →
	// combo, "" = disabled); never nil. The client merges them over its
	// built-in defaults.
	Shortcuts map[string]string `json:"shortcuts"`
	// ColorTheme is the colour palette (config.ColorThemes).
	ColorTheme string `json:"color_theme"`
	// AccentColor, AccentTextColor: #rrggbb, "" = the palette's own.
	AccentColor     string `json:"accent_color"`
	AccentTextColor string `json:"accent_text_color"`
	// StartView: what / opens (config.ValidStartView).
	StartView string `json:"start_view"`
	// NotifyMention, NotifyChange: in_app | off.
	NotifyMention string `json:"notify_mention"`
	NotifyChange  string `json:"notify_change"`
	// BrandName: the user's personal name, else DefaultBrandName (v4.0.0).
	// BrandDescription: the user's own, else DefaultBrandDescription (what
	// the app is).
	BrandName        string `json:"brand_name"`
	BrandDescription string `json:"brand_description"`
	// BrandLogoURL: the user's own logo, else nil (the built-in logo).
	BrandLogoURL *string `json:"brand_logo_url"`
}

// DefaultBrandName is the brand name of a user who set none, and the name
// on the login and public share pages.
const DefaultBrandName = "BeDocu"

// DefaultBrandDescription is what the app is: the description on Home for a
// user who set none.
const DefaultBrandDescription = "BeDocu is a self-hosted web app for writing project documentation in Markdown"

// MaxBrandNameRunes and MaxBrandDescriptionRunes cap the personal branding.
const (
	MaxBrandNameRunes        = 64
	MaxBrandDescriptionRunes = 280
)

// UserLogoURL is the URL of a user's own logo stored under file (?v= is the
// file name without its extension, new for every upload).
func UserLogoURL(file string) string {
	return "/api/v1/me/logo?v=" + strings.TrimSuffix(file, path.Ext(file))
}

// ValidLogoFile reports whether name can be a stored logo file name (a
// bare name, no directory parts).
func ValidLogoFile(name string) bool {
	return name != "" && name == path.Base(name) && !strings.ContainsAny(name, `/\`) && name != "." && name != ".."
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

// Defaults returns the default preferences (config: code < env).
func (s *Service) Defaults() Preferences {
	d := s.defaults
	p := Preferences{
		Theme: d.Theme, DateFormat: d.DateFormat, TimeFormat: d.TimeFormat,
		FirstDayOfWeek: d.FirstDayOfWeek, Autosave: d.Autosave,
		NoteTextSize: d.NoteTextSize, SyntaxTheme: d.SyntaxTheme, ViewerInsights: d.ViewerInsights,
		SilentNotifications: d.SilentNotifications, TocPosition: d.TocPosition, PinnedTabs: d.PinnedTabs, ShowTabs: d.ShowTabs, TabsMode: d.TabsMode,
		NoteWidth:         d.NoteWidth,
		NoteFont:          d.NoteFont,
		EditorTextSize:    d.EditorTextSize,
		EditorLineNumbers: d.EditorLineNumbers,
		EditorWordWrap:    d.EditorWordWrap,
		NewNoteType:       d.NewNoteType,
		SidebarCalendar:   d.SidebarCalendar,
		SidebarTemplates:  d.SidebarTemplates,
		SidebarDensity:    d.SidebarDensity,
		EmbedsAutoload:    d.EmbedsAutoload,
		Shortcuts:         map[string]string{},
		ColorTheme:        d.ColorTheme, StartView: d.StartView,
		NotifyMention: d.NotifyMention, NotifyChange: d.NotifyChange,
		BrandName: DefaultBrandName, BrandDescription: DefaultBrandDescription,
	}
	return p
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
	PinnedTabs          *string `json:"pinned_tabs"`
	ShowTabs            *bool   `json:"show_tabs"`
	TabsMode            *string `json:"tabs_mode"`
	NoteWidth           *string `json:"note_width"`
	NoteFont            *string `json:"note_font"`
	EditorTextSize      *int    `json:"editor_text_size"`
	EditorLineNumbers   *bool   `json:"editor_line_numbers"`
	EditorWordWrap      *bool   `json:"editor_word_wrap"`
	NewNoteType         *string `json:"new_note_type"`
	SidebarCalendar     *bool   `json:"sidebar_calendar"`
	SidebarTemplates    *bool   `json:"sidebar_templates"`
	SidebarDensity      *string `json:"sidebar_density"`
	EmbedsAutoload      *bool   `json:"embeds_autoload"`
	// Shortcuts, when set, replaces the whole override map ({} clears it).
	Shortcuts *map[string]string `json:"shortcuts"`
	// ColorTheme, AccentColor, AccentTextColor, StartView: "" stores NULL
	// (back to the config default).
	ColorTheme      *string `json:"color_theme"`
	AccentColor     *string `json:"accent_color"`
	AccentTextColor *string `json:"accent_text_color"`
	StartView       *string `json:"start_view"`
	NotifyMention   *string `json:"notify_mention"`
	NotifyChange    *string `json:"notify_change"`
	// BrandName (one line, trimmed) and BrandDescription (trimmed): ""
	// stores NULL (back to DefaultBrandName / DefaultBrandDescription).
	BrandName        *string `json:"brand_name"`
	BrandDescription *string `json:"brand_description"`
}

// Empty reports whether the patch changes nothing.
func (p Patch) Empty() bool {
	return p.Theme == nil && p.DateFormat == nil && p.TimeFormat == nil && p.FirstDayOfWeek == nil &&
		p.Autosave == nil && p.NoteTextSize == nil && p.SyntaxTheme == nil && p.ViewerInsights == nil &&
		p.SilentNotifications == nil && p.TocPosition == nil && p.PinnedTabs == nil && p.ShowTabs == nil && p.TabsMode == nil && p.Shortcuts == nil &&
		p.NoteWidth == nil && p.NoteFont == nil && p.EditorTextSize == nil && p.EditorLineNumbers == nil && p.EditorWordWrap == nil &&
		p.NewNoteType == nil && p.SidebarCalendar == nil && p.SidebarTemplates == nil && p.SidebarDensity == nil && p.EmbedsAutoload == nil &&
		p.ColorTheme == nil && p.AccentColor == nil && p.AccentTextColor == nil && p.StartView == nil &&
		p.NotifyMention == nil && p.NotifyChange == nil && p.BrandName == nil && p.BrandDescription == nil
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
	if err := oneOf("tabs_mode", p.TabsMode, config.TabsModes); err != nil {
		return err
	}
	if err := oneOf("note_width", p.NoteWidth, config.NoteWidths); err != nil {
		return err
	}
	if err := oneOf("note_font", p.NoteFont, config.NoteFonts); err != nil {
		return err
	}
	if err := oneOf("new_note_type", p.NewNoteType, config.NoteTypes); err != nil {
		return err
	}
	if err := oneOf("sidebar_density", p.SidebarDensity, config.SidebarDensities); err != nil {
		return err
	}
	if err := oneOf("pinned_tabs", p.PinnedTabs, config.PinnedTabModes); err != nil {
		return err
	}
	if err := validateShortcuts(p.Shortcuts); err != nil {
		return err
	}
	if v := p.ColorTheme; v != nil && *v != "" {
		if err := oneOf("color_theme", v, config.ColorThemes); err != nil {
			return err
		}
	}
	for _, c := range []struct {
		field string
		v     *string
	}{{"accent_color", p.AccentColor}, {"accent_text_color", p.AccentTextColor}} {
		if c.v != nil && *c.v != "" && !config.ValidColor(*c.v) {
			return &InvalidError{Field: c.field, Msg: "must be a colour like #1a2b3c (lowercase) or empty"}
		}
	}
	if v := p.StartView; v != nil && *v != "" && !config.ValidStartView(*v) {
		return &InvalidError{Field: "start_view", Msg: "must be home, last, search, recent, project:<id> or document:<id>"}
	}
	if err := oneOf("notify_mention", p.NotifyMention, config.NotifyModes); err != nil {
		return err
	}
	if err := oneOf("notify_change", p.NotifyChange, config.NotifyModes); err != nil {
		return err
	}
	if v := p.BrandName; v != nil && (!utf8.ValidString(*v) || utf8.RuneCountInString(*v) > MaxBrandNameRunes || strings.ContainsAny(*v, "\r\n\x00")) {
		return &InvalidError{Field: "brand_name", Msg: fmt.Sprintf("must be at most %d characters on one line", MaxBrandNameRunes)}
	}
	if v := p.BrandDescription; v != nil && (!utf8.ValidString(*v) || utf8.RuneCountInString(*v) > MaxBrandDescriptionRunes || strings.ContainsRune(*v, 0)) {
		return &InvalidError{Field: "brand_description", Msg: fmt.Sprintf("must be at most %d characters", MaxBrandDescriptionRunes)}
	}
	if n := p.NoteTextSize; n != nil && (*n < config.MinNoteTextPx || *n > config.MaxNoteTextPx) {
		return &InvalidError{Field: "note_text_size", Msg: fmt.Sprintf("must be between %d and %d", config.MinNoteTextPx, config.MaxNoteTextPx)}
	}
	if n := p.EditorTextSize; n != nil && !config.ValidEditorTextSize(*n) {
		return &InvalidError{Field: "editor_text_size", Msg: fmt.Sprintf("must be 0 (same as the note text size) or between %d and %d", config.MinNoteTextPx, config.MaxNoteTextPx)}
	}
	return nil
}

// Update stores the set fields of p and returns the new effective
// preferences plus the names of the preferences whose effective value
// changed. Errors: *InvalidError (wraps ErrInvalid).
func (s *Service) Update(ctx context.Context, userID int64, p Patch) (Preferences, []string, error) {
	_, after, changed, err := s.UpdateDiff(ctx, userID, p)
	return after, changed, err
}

// UpdateDiff is Update that also returns the effective preferences before
// the change.
func (s *Service) UpdateDiff(ctx context.Context, userID int64, p Patch) (before, after Preferences, changedNames []string, err error) {
	if p.BrandName != nil {
		v := strings.TrimSpace(*p.BrandName)
		p.BrandName = &v
	}
	if p.BrandDescription != nil {
		v := strings.TrimSpace(*p.BrandDescription)
		p.BrandDescription = &v
	}
	if err := p.Validate(); err != nil {
		return Preferences{}, Preferences{}, nil, err
	}
	before, err = s.Get(ctx, userID)
	if err != nil {
		return Preferences{}, Preferences{}, nil, err
	}
	px := func(v *int) *int64 {
		if v == nil {
			return nil
		}
		n := int64(*v)
		return &n
	}
	var shortcuts *string
	if p.Shortcuts != nil {
		m := *p.Shortcuts
		if m == nil {
			m = map[string]string{}
		}
		b, err := json.Marshal(m)
		if err != nil {
			return Preferences{}, Preferences{}, nil, fmt.Errorf("prefs: encode shortcuts: %w", err)
		}
		js := string(b)
		shortcuts = &js
	}
	now := s.now().UnixMilli()
	// "" resets a preference to its config default: the upsert keeps the
	// column (nil), then the reset query stores NULL.
	set := func(v *string) *string {
		if v == nil || *v == "" {
			return nil
		}
		return v
	}
	resets := []struct {
		v     *string
		reset func(context.Context, gen.Querier) error
	}{
		{p.ColorTheme, func(ctx context.Context, q gen.Querier) error {
			return q.ResetUserPreferenceColorTheme(ctx, gen.ResetUserPreferenceColorThemeParams{UserID: userID, Now: now})
		}},
		{p.AccentColor, func(ctx context.Context, q gen.Querier) error {
			return q.ResetUserPreferenceAccentColor(ctx, gen.ResetUserPreferenceAccentColorParams{UserID: userID, Now: now})
		}},
		{p.AccentTextColor, func(ctx context.Context, q gen.Querier) error {
			return q.ResetUserPreferenceAccentTextColor(ctx, gen.ResetUserPreferenceAccentTextColorParams{UserID: userID, Now: now})
		}},
		{p.StartView, func(ctx context.Context, q gen.Querier) error {
			return q.ResetUserPreferenceStartView(ctx, gen.ResetUserPreferenceStartViewParams{UserID: userID, Now: now})
		}},
		{p.BrandName, func(ctx context.Context, q gen.Querier) error {
			return q.ResetUserPreferenceBrandName(ctx, gen.ResetUserPreferenceBrandNameParams{UserID: userID, Now: now})
		}},
		{p.BrandDescription, func(ctx context.Context, q gen.Querier) error {
			return q.ResetUserPreferenceBrandDescription(ctx, gen.ResetUserPreferenceBrandDescriptionParams{UserID: userID, Now: now})
		}},
	}
	err = s.db.WithTx(ctx, func(q gen.Querier) error {
		if err := q.UpdateUserPreferences(ctx, gen.UpdateUserPreferencesParams{
			UserID: userID, Theme: p.Theme, DateFormat: p.DateFormat, TimeFormat: p.TimeFormat,
			FirstDayOfWeek: p.FirstDayOfWeek, Autosave: p.Autosave, NoteTextSize: px(p.NoteTextSize), SyntaxTheme: p.SyntaxTheme,
			ViewerInsights: p.ViewerInsights, SilentNotifications: p.SilentNotifications, TocPosition: p.TocPosition,
			PinnedTabs: p.PinnedTabs, ShowTabs: p.ShowTabs, TabsMode: p.TabsMode,
			NoteWidth:         p.NoteWidth,
			NoteFont:          p.NoteFont,
			EditorTextSize:    px(p.EditorTextSize),
			EditorLineNumbers: p.EditorLineNumbers,
			EditorWordWrap:    p.EditorWordWrap,
			NewNoteType:       p.NewNoteType,
			SidebarCalendar:   p.SidebarCalendar,
			SidebarTemplates:  p.SidebarTemplates,
			SidebarDensity:    p.SidebarDensity,
			EmbedsAutoload:    p.EmbedsAutoload,
			Shortcuts:         shortcuts, ColorTheme: set(p.ColorTheme), AccentColor: set(p.AccentColor),
			AccentTextColor: set(p.AccentTextColor), StartView: set(p.StartView),
			NotifyMention: p.NotifyMention, NotifyChange: p.NotifyChange,
			BrandName: set(p.BrandName), BrandDescription: set(p.BrandDescription), Now: now,
		}); err != nil {
			return err
		}
		for _, r := range resets {
			if r.v != nil && *r.v == "" {
				if err := r.reset(ctx, q); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return Preferences{}, Preferences{}, nil, fmt.Errorf("prefs: update user %d: %w", userID, err)
	}
	after, err = s.Get(ctx, userID)
	if err != nil {
		return Preferences{}, Preferences{}, nil, err
	}
	return before, after, changed(before, after), nil
}

// Reset puts every preference of the Preferences page back to its default
// (shortcuts and the logo file are left alone) and reports what changed.
func (s *Service) Reset(ctx context.Context, userID int64) (before, after Preferences, changedNames []string, err error) {
	before, err = s.Get(ctx, userID)
	if err != nil {
		return Preferences{}, Preferences{}, nil, err
	}
	now := s.now().UnixMilli()
	if err := s.db.WithTx(ctx, func(q gen.Querier) error {
		return q.ResetUserPreferences(ctx, gen.ResetUserPreferencesParams{UserID: userID, Now: now})
	}); err != nil {
		return Preferences{}, Preferences{}, nil, fmt.Errorf("prefs: reset user %d: %w", userID, err)
	}
	after, err = s.Get(ctx, userID)
	if err != nil {
		return Preferences{}, Preferences{}, nil, err
	}
	return before, after, changed(before, after), nil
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
	add("pinned_tabs", a.PinnedTabs != b.PinnedTabs)
	add("show_tabs", a.ShowTabs != b.ShowTabs)
	add("tabs_mode", a.TabsMode != b.TabsMode)
	add("note_width", a.NoteWidth != b.NoteWidth)
	add("note_font", a.NoteFont != b.NoteFont)
	add("editor_text_size", a.EditorTextSize != b.EditorTextSize)
	add("editor_line_numbers", a.EditorLineNumbers != b.EditorLineNumbers)
	add("editor_word_wrap", a.EditorWordWrap != b.EditorWordWrap)
	add("new_note_type", a.NewNoteType != b.NewNoteType)
	add("sidebar_calendar", a.SidebarCalendar != b.SidebarCalendar)
	add("sidebar_templates", a.SidebarTemplates != b.SidebarTemplates)
	add("sidebar_density", a.SidebarDensity != b.SidebarDensity)
	add("embeds_autoload", a.EmbedsAutoload != b.EmbedsAutoload)
	add("shortcuts", !maps.Equal(a.Shortcuts, b.Shortcuts))
	add("color_theme", a.ColorTheme != b.ColorTheme)
	add("accent_color", a.AccentColor != b.AccentColor)
	add("accent_text_color", a.AccentTextColor != b.AccentTextColor)
	add("start_view", a.StartView != b.StartView)
	add("notify_mention", a.NotifyMention != b.NotifyMention)
	add("notify_change", a.NotifyChange != b.NotifyChange)
	add("brand_name", a.BrandName != b.BrandName)
	add("brand_description", a.BrandDescription != b.BrandDescription)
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
	if row.PinnedTabs != nil {
		p.PinnedTabs = *row.PinnedTabs
	}
	if row.TabsMode != nil {
		p.TabsMode = *row.TabsMode
	}
	if row.ShowTabs != nil {
		p.ShowTabs = *row.ShowTabs
	}
	if row.NoteWidth != nil {
		p.NoteWidth = *row.NoteWidth
	}
	if row.NoteFont != nil {
		p.NoteFont = *row.NoteFont
	}
	if row.EditorTextSize != nil {
		p.EditorTextSize = int(*row.EditorTextSize)
	}
	if row.EditorLineNumbers != nil {
		p.EditorLineNumbers = *row.EditorLineNumbers
	}
	if row.EditorWordWrap != nil {
		p.EditorWordWrap = *row.EditorWordWrap
	}
	if row.SidebarCalendar != nil {
		p.SidebarCalendar = *row.SidebarCalendar
	}
	if row.SidebarTemplates != nil {
		p.SidebarTemplates = *row.SidebarTemplates
	}
	if row.SidebarDensity != nil {
		p.SidebarDensity = *row.SidebarDensity
	}
	if row.EmbedsAutoload != nil {
		p.EmbedsAutoload = *row.EmbedsAutoload
	}
	// Stored values no longer valid (e.g. a removed palette) fall back.
	if v := row.ColorTheme; v != nil && slices.Contains(config.ColorThemes, *v) {
		p.ColorTheme = *v
	}
	if v := row.NewNoteType; v != nil && slices.Contains(config.NoteTypes, *v) {
		p.NewNoteType = *v
	}
	if v := row.AccentColor; v != nil && config.ValidColor(*v) {
		p.AccentColor = *v
	}
	if v := row.AccentTextColor; v != nil && config.ValidColor(*v) {
		p.AccentTextColor = *v
	}
	if v := row.StartView; v != nil && config.ValidStartView(*v) {
		p.StartView = *v
	}
	if row.NotifyMention != nil {
		p.NotifyMention = *row.NotifyMention
	}
	if row.NotifyChange != nil {
		p.NotifyChange = *row.NotifyChange
	}
	if v := row.BrandName; v != nil && *v != "" {
		p.BrandName = *v
	}
	if v := row.BrandDescription; v != nil && *v != "" {
		p.BrandDescription = *v
	}
	if v := row.BrandLogo; v != nil && ValidLogoFile(*v) {
		u := UserLogoURL(*v)
		p.BrandLogoURL = &u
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
