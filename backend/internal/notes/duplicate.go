package notes

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"
)

// maxDuplicateTitles bounds the "(copy N)" search, so a location full of
// copies can't make a duplicate loop for long.
const maxDuplicateTitles = 1000

// DuplicateDocument copies an active note into its own location: same type
// and content, title "<title> (copy)" (then "(copy 2)", ... while an active
// note there has that title), slug suffixed like any taken slug. Versions,
// shares, followers and views are not copied, and mentions notify nobody.
// The caller has checked read access to the source and write at its location.
func (s *Service) DuplicateDocument(ctx context.Context, userID, id int64) (Document, error) {
	src, err := s.GetDocument(ctx, id)
	if err != nil {
		return Document{}, err
	}
	if src.ArchivedAt != nil || src.Missing {
		return Document{}, ErrNotFound
	}
	taken, err := s.locationTitles(ctx, src.ProjectID, src.CollectionID, src.Folder)
	if err != nil {
		return Document{}, err
	}
	return s.createDocument(ctx, userID, CreateInput{
		Location: Location{ProjectID: src.ProjectID, CollectionID: src.CollectionID, Folder: src.Folder},
		Title:    copyTitle(src.Title, taken),
		Content:  src.Content,
		Type:     DocType(src.Type),
		Quiet:    true,

		duplicateOf: src.ID,
	}, "")
}

// locationTitles returns the lower-cased titles of the active notes at one
// location (project root, collection root or folder).
func (s *Service) locationTitles(ctx context.Context, projectID int64, collectionID *int64, folder string) (map[string]bool, error) {
	titles := map[string]bool{}
	cursor := ""
	for {
		rows, next, err := s.ListDocuments(ctx, projectID, cursor, MaxPageSize)
		if err != nil {
			return nil, fmt.Errorf("duplicate document: %w", err)
		}
		for _, r := range rows {
			if idOf(r.CollectionID) == idOf(collectionID) && r.Folder == folder {
				titles[strings.ToLower(r.Title)] = true
			}
		}
		if next == "" {
			return titles, nil
		}
		cursor = next
	}
}

// copyTitle is "<title> (copy)", or "(copy N)" with the first N >= 2 not in
// taken (lower-cased titles). The base is cut so the result fits MaxTitleLen.
func copyTitle(title string, taken map[string]bool) string {
	for n := 1; n <= maxDuplicateTitles; n++ {
		suffix := " (copy)"
		if n > 1 {
			suffix = fmt.Sprintf(" (copy %d)", n)
		}
		base := title
		if limit := MaxTitleLen - utf8.RuneCountInString(suffix); utf8.RuneCountInString(base) > limit {
			base = strings.TrimSpace(string([]rune(base)[:limit]))
		}
		t := base + suffix
		if !taken[strings.ToLower(t)] {
			return t
		}
	}
	return title + " (copy)"
}

// createdMeta is the meta of a document.created event.
func createdMeta(title string, typ DocType, duplicateOf int64) map[string]any {
	m := map[string]any{"title": title, "type": string(typ)}
	if duplicateOf != 0 {
		m["duplicate_of"] = duplicateOf
	}
	return m
}
