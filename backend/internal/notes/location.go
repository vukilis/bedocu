package notes

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/vukilis/bedocu/internal/db/gen"
)

// Where a document lives (v2.0.0 hierarchy, migration 00016): at the root of
// a project, at the root of one of its collections, or in a folder of a
// collection. Folders exist only inside a collection. On disk:
// notes/<project>/[<collection>/[<folder>/...]]<doc>.md; the part between
// the project and the file is the document's dir (JoinDir).

// Location names a document's place in the hierarchy.
type Location struct {
	ProjectID int64
	// CollectionID: nil = the project root (Folder must then be "").
	CollectionID *int64
	// Folder is the path inside the collection. In inputs it is raw user
	// input ("API docs/v2"), see CleanFolder.
	Folder string
}

// Origin is where content was written: a project and the dir inside it
// (JoinDir). Relative links in the content resolve from there.
type Origin struct {
	ProjectID int64
	Dir       string
}

// place is a resolved and validated Location.
type place struct {
	project    gen.Project
	collection *gen.Collection // nil = the project root
	folder     string          // clean, relative to the collection
	dir        string          // relative to the project
}

func (p place) collectionID() *int64 {
	if p.collection == nil {
		return nil
	}
	id := p.collection.ID
	return &id
}

// collectionKey is the collection id, 0 for the project root (the key of
// the documents_location_slug index).
func (p place) collectionKey() int64 {
	if p.collection == nil {
		return 0
	}
	return p.collection.ID
}

func (p place) location() Location {
	return Location{ProjectID: p.project.ID, CollectionID: p.collectionID(), Folder: p.folder}
}

func (p place) origin() Origin { return Origin{ProjectID: p.project.ID, Dir: p.dir} }

// sameID reports whether two optional ids are equal (both nil counts).
func sameID(a, b *int64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// resolveLocation loads loc's project and collection. loc.Folder must be
// clean (CleanFolder). A missing project is ErrNotFound; a collection that
// is missing or belongs to another project, and a folder without a
// collection, are ErrInvalidLocation.
func resolveLocation(ctx context.Context, q *gen.Queries, loc Location) (place, error) {
	if !ValidFolder(loc.Folder) {
		return place{}, ErrInvalidLocation
	}
	proj, err := q.GetProject(ctx, loc.ProjectID)
	if err != nil {
		return place{}, notFound(err)
	}
	p := place{project: proj, folder: loc.Folder}
	if loc.CollectionID == nil {
		if loc.Folder != "" {
			return place{}, ErrInvalidLocation
		}
		return p, nil
	}
	c, err := q.GetCollection(ctx, *loc.CollectionID)
	if errors.Is(err, sql.ErrNoRows) {
		return place{}, ErrInvalidLocation
	}
	if err != nil {
		return place{}, fmt.Errorf("load collection: %w", err)
	}
	if c.ProjectID != proj.ID {
		return place{}, ErrInvalidLocation
	}
	p.collection = &c
	p.dir = JoinDir(c.Slug, loc.Folder)
	return p, nil
}

// documentPlace is the resolved location of a document row.
func documentPlace(ctx context.Context, q *gen.Queries, row gen.GetDocumentRow) (place, error) {
	return resolveLocation(ctx, q, Location{ProjectID: row.ProjectID, CollectionID: row.CollectionID, Folder: row.Folder})
}

// CollectionMeta returns collection id (ErrNotFound if there is none).
// Handlers use it to find the project for rbac.
func (s *Service) CollectionMeta(ctx context.Context, id int64) (gen.Collection, error) {
	c, err := s.db.Read.GetCollection(ctx, id)
	if err != nil {
		return c, notFound(err)
	}
	return c, nil
}

// CollectionNameFromSlug is the name a collection found as a directory gets
// (the v1 upgrade in migration 00016 does the same in SQL): dashes become
// spaces and the first letter is upper case ("api-docs" → "Api docs").
func CollectionNameFromSlug(slug string) string {
	s := strings.ReplaceAll(slug, "-", " ")
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 {
		return s
	}
	return string(unicode.ToUpper(r)) + s[n:]
}
