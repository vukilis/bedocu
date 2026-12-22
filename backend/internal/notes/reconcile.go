package notes

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"unicode"

	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
)

// ReconcileStats summarizes one Reconcile run.
type ReconcileStats struct {
	ProjectsCreated    int // directories without a project row
	CollectionsCreated int // directories directly under a project without a collection row
	LocationsFixed     int // rows whose collection_id/folder were repaired from their path
	Indexed            int // .md files without a document row
	ChangedOnDisk      int // files edited outside bedocu (new hash, version bumped)
	MarkedMissing      int // rows whose file disappeared
	Reappeared         int // rows whose missing file came back
	FoldersRenamed     int // folder directories inside projects renamed to their slug
	Renamed            int // directories/files renamed to their slug
	Skipped            int // entries ignored (symlinks, no admin to own a project, errors)
	Unchanged          int // files whose size and mtime matched (no read)
	SearchIndexed      int // documents added to the search index by the final repair pass
	SearchRemoved      int // stale search index entries dropped
	RefsIndexed        int // notes whose links and mentions were indexed (see syncPendingRefs)
	TemplatesAdopted   int // template files in _templates directories without a row
	TemplatesDropped   int // template rows whose file is gone
}

type reconcileRow = gen.ListReconcileDocumentsRow

// Reconcile brings the DB in line with the notes directory. It runs at
// startup, before the HTTP server accepts requests, and is idempotent:
//
//   - top-level directories (except dotfiles such as .archive, and
//     _-prefixed names) without a project row become projects owned by the
//     first admin; names that are not slugs are renamed to their slug;
//   - a directory directly under a project is a collection: one without a
//     row is adopted, even when empty (a name that is not a slug is renamed
//     to its slug and kept as the collection name); deeper directories are
//     its folders, walked up to MaxFolderDepth levels, and folder names
//     that are not slugs are renamed to their slug. Dotfiles, _-prefixed
//     names and symlinks are skipped;
//   - .md files without a document row are indexed at every level (project
//     root, collection root, folders; title from the first "# heading",
//     else the file name; version 1). A known row whose collection_id/folder
//     disagree with where its file was found is repaired (see fixLocation);
//   - known files whose size or mtime changed are hashed; a new hash updates
//     content_hash/updated_at and bumps the version (open editors then get a
//     409 instead of overwriting the outside edit). Unchanged stat = no read;
//   - rows whose file is gone get missing_at; it is cleared when the file is
//     back;
//   - the search index (documents_fts) is repaired: see syncFTS;
//   - template files are adopted and rows of missing ones dropped: see
//     reconcileTemplates.
func (s *Service) Reconcile(ctx context.Context) (ReconcileStats, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var st ReconcileStats
	cats, err := s.db.Read.ListProjects(ctx)
	if err != nil {
		return st, fmt.Errorf("reconcile: list projects: %w", err)
	}
	bySlug := make(map[string]gen.Project, len(cats))
	for _, c := range cats {
		bySlug[c.Slug] = c
	}
	docs, err := s.db.Read.ListReconcileDocuments(ctx)
	if err != nil {
		return st, fmt.Errorf("reconcile: list documents: %w", err)
	}
	byPath := make(map[string]reconcileRow, len(docs))
	for _, d := range docs {
		byPath[d.Path] = d
	}
	seen := make(map[int64]bool, len(docs))

	entries, err := s.store.ReadDir(".")
	if err != nil {
		return st, fmt.Errorf("reconcile: read notes root: %w", err)
	}
	adminID := int64(-1) // -1: not looked up yet; 0: no admin
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
			continue
		}
		if !e.IsDir() { // files and symlinks at the top level are not projects
			if e.Type()&fs.ModeSymlink != 0 {
				st.Skipped++
			}
			continue
		}
		slug := name
		cat, ok := bySlug[slug]
		if !ok {
			if adminID < 0 {
				adminID, err = s.firstAdmin(ctx)
				if err != nil {
					return st, err
				}
			}
			if adminID == 0 {
				s.logger.WarnContext(ctx, "reconcile: no admin to own a project found on disk; skipped", "dir", name)
				st.Skipped++
				continue
			}
			if !ValidSlug(slug) {
				newSlug, err := s.allocProjectSlug(ctx, Slugify(name, "project"))
				if err == nil {
					err = s.store.Rename(name, newSlug)
				}
				if err != nil {
					s.logger.WarnContext(ctx, "reconcile: cannot rename directory to a slug; skipped", "dir", name, "err", err)
					st.Skipped++
					continue
				}
				s.logger.InfoContext(ctx, "reconcile: renamed directory", "from", name, "to", newSlug)
				st.Renamed++
				slug = newSlug
			}
			cat, err = s.createReconciledProject(ctx, adminID, name, slug)
			if err != nil {
				return st, err
			}
			bySlug[slug] = cat
			st.ProjectsCreated++
		}
		if err := s.reconcileProject(ctx, cat, byPath, seen, &st); err != nil {
			return st, err
		}
	}

	// Rows not seen in the walk: archived files, or files that are gone.
	now := s.now().UnixMilli()
	for _, d := range docs {
		if seen[d.ID] {
			continue
		}
		fi, err := s.store.Stat(d.Path)
		switch {
		case err == nil && fi.Mode().IsRegular():
			if d.MissingAt != nil {
				if err := s.db.Write.SetDocumentFileStat(ctx, gen.SetDocumentFileStatParams{
					FileSize: d.FileSize, FileMtime: d.FileMtime, ID: d.ID,
				}); err != nil {
					return st, fmt.Errorf("reconcile: clear missing: %w", err)
				}
				st.Reappeared++
			}
		case err == nil || errors.Is(err, fs.ErrNotExist) || errors.Is(err, ErrUnsafePath):
			if d.MissingAt == nil {
				if err := s.db.Write.SetDocumentMissing(ctx, gen.SetDocumentMissingParams{Now: now, ID: d.ID}); err != nil {
					return st, fmt.Errorf("reconcile: mark missing: %w", err)
				}
				st.MarkedMissing++
			}
		default:
			return st, fmt.Errorf("reconcile: stat %s: %w", d.Path, err)
		}
	}

	// Search index: drop entries of archived/missing/deleted documents and
	// index active ones that have none (e.g. the first start after the FTS
	// migration).
	if st.SearchIndexed, st.SearchRemoved, err = s.syncFTS(ctx); err != nil {
		return st, fmt.Errorf("reconcile: %w", err)
	}
	// Links and mentions of notes not indexed yet (the first start after
	// migration 00011).
	if st.RefsIndexed, err = s.syncPendingRefs(ctx); err != nil {
		return st, fmt.Errorf("reconcile: %w", err)
	}
	// Templates (notes/_templates, notes/<project>/_templates).
	if err := s.reconcileTemplates(ctx, &st); err != nil {
		return st, err
	}
	return st, nil
}

func (s *Service) firstAdmin(ctx context.Context) (int64, error) {
	id, err := s.db.Read.FirstAdminID(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("reconcile: first admin: %w", err)
	}
	return id, nil
}

// createReconciledProject inserts a row for an existing directory; the name
// is the directory name, suffixed " (2)", " (3)", ... if the admin already
// has a project with that name.
func (s *Service) createReconciledProject(ctx context.Context, ownerID int64, dirName, slug string) (gen.Project, error) {
	base, err := cleanProjectName(dirName)
	if err != nil {
		base = slug
	}
	for n := 1; n < maxSuffix; n++ {
		name := base
		if n > 1 {
			name = fmt.Sprintf("%s (%d)", base, n)
		}
		taken, err := s.db.Read.ProjectNameTaken(ctx, gen.ProjectNameTakenParams{OwnerID: ownerID, Name: name})
		if err != nil {
			return gen.Project{}, fmt.Errorf("reconcile: project name: %w", err)
		}
		if taken {
			continue
		}
		c, err := s.db.Write.CreateProject(ctx, gen.CreateProjectParams{
			OwnerID: ownerID, Name: name, Slug: slug, Now: s.now().UnixMilli(),
		})
		if err != nil {
			return gen.Project{}, fmt.Errorf("reconcile: create project %q: %w", slug, err)
		}
		s.logger.InfoContext(ctx, "reconcile: project created from directory", "slug", slug, "name", name)
		return c, nil
	}
	return gen.Project{}, fmt.Errorf("reconcile: no free name for project %q", slug)
}

// reconcileProject walks one project directory: its .md files are indexed
// at the project root, and every directory directly under it is a
// collection (adopted as a row if it has none, see adoptCollection), walked
// by reconcileDir.
func (s *Service) reconcileProject(ctx context.Context, proj gen.Project, byPath map[string]reconcileRow, seen map[int64]bool, st *ReconcileStats) error {
	colls, err := s.db.Read.ListProjectCollections(ctx, proj.ID)
	if err != nil {
		return fmt.Errorf("reconcile: list collections of %s: %w", proj.Slug, err)
	}
	bySlug := make(map[string]gen.Collection, len(colls))
	for _, c := range colls {
		bySlug[c.Slug] = c
	}
	subdirs, err := s.reconcileFiles(ctx, place{project: proj}, byPath, seen, st)
	if err != nil {
		return err
	}
	for _, name := range subdirs {
		c, ok, err := s.adoptCollection(ctx, proj, name, bySlug, st)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		p := place{project: proj, collection: &c, dir: c.Slug}
		if err := s.reconcileDir(ctx, p, byPath, seen, st); err != nil {
			return err
		}
	}
	return nil
}

// adoptCollection returns the collection of directory name directly under
// project proj, creating its row if there is none. A name that is not a slug
// is renamed on disk first (to a slug free both on disk and among the
// project's collections) and kept as the collection's name; a slug name
// gets CollectionNameFromSlug. ok is false if the directory was skipped.
func (s *Service) adoptCollection(ctx context.Context, proj gen.Project, name string, bySlug map[string]gen.Collection, st *ReconcileStats) (gen.Collection, bool, error) {
	if c, ok := bySlug[name]; ok {
		return c, true, nil
	}
	slug, base := name, CollectionNameFromSlug(name)
	if !ValidSlug(name) {
		var err error
		slug, err = s.allocCollectionDir(ctx, proj, Slugify(name, "collection"))
		if err == nil {
			err = s.store.Rename(proj.Slug+"/"+name, proj.Slug+"/"+slug)
		}
		if err != nil {
			s.logger.WarnContext(ctx, "reconcile: cannot rename collection directory to a slug; skipped", "dir", proj.Slug+"/"+name, "err", err)
			st.Skipped++
			return gen.Collection{}, false, nil
		}
		s.logger.InfoContext(ctx, "reconcile: renamed directory", "from", proj.Slug+"/"+name, "to", proj.Slug+"/"+slug)
		st.Renamed++
		if base, err = cleanProjectName(name); err != nil {
			base = CollectionNameFromSlug(slug)
		}
	}
	c, err := s.insertCollection(ctx, proj, newCollection{name: base, dedup: true, slug: slug})
	if err != nil {
		return gen.Collection{}, false, err
	}
	s.logger.InfoContext(ctx, "collection created from directory", "project_id", proj.ID, "slug", slug, "name", c.Name)
	bySlug[slug] = c
	st.CollectionsCreated++
	return c, true, nil
}

// allocCollectionDir returns the first slug base, base-2, ... that is
// neither a directory in project proj nor the slug of one of its
// collections (a row whose directory is missing keeps its slug). Caller
// holds mu.
func (s *Service) allocCollectionDir(ctx context.Context, proj gen.Project, base string) (string, error) {
	for n := 1; n < maxSuffix; n++ {
		cand := withSuffix(base, n)
		ex, err := s.store.Exists(proj.Slug + "/" + cand)
		if err != nil {
			return "", err
		}
		if ex {
			continue
		}
		taken, err := s.db.Read.CollectionSlugTaken(ctx, gen.CollectionSlugTakenParams{ProjectID: proj.ID, Slug: cand})
		if err != nil {
			return "", err
		}
		if !taken {
			return cand, nil
		}
	}
	return "", fmt.Errorf("no free collection slug for %q in %s", base, proj.Slug)
}

// reconcileDir handles a collection directory or one of its folders (p has
// a collection): its .md files, then its sub-directories (folders, up to
// MaxFolderDepth levels inside the collection), recursively.
func (s *Service) reconcileDir(ctx context.Context, p place, byPath map[string]reconcileRow, seen map[int64]bool, st *ReconcileStats) error {
	subdirs, err := s.reconcileFiles(ctx, p, byPath, seen, st)
	if err != nil {
		return err
	}
	dir, err := DirRel(p.project.Slug, p.dir)
	if err != nil {
		return err
	}
	depth := 0 // of p.folder inside the collection
	if p.folder != "" {
		depth = strings.Count(p.folder, "/") + 1
	}
	for _, name := range subdirs {
		if depth+1 > MaxFolderDepth {
			s.logger.WarnContext(ctx, "reconcile: folder nested too deep; skipped", "dir", dir+"/"+name, "max_depth", MaxFolderDepth)
			st.Skipped++
			continue
		}
		slug := name
		if !ValidSlug(name) {
			newSlug, err := s.allocFolderSlug(dir, Slugify(name, "folder"))
			if err == nil {
				err = s.store.Rename(dir+"/"+name, dir+"/"+newSlug)
			}
			if err != nil {
				s.logger.WarnContext(ctx, "reconcile: cannot rename folder to a slug; skipped", "dir", dir+"/"+name, "err", err)
				st.Skipped++
				continue
			}
			s.logger.InfoContext(ctx, "reconcile: renamed folder", "from", dir+"/"+name, "to", dir+"/"+newSlug)
			st.FoldersRenamed++
			slug = newSlug
		}
		next := p
		next.folder = slug
		if p.folder != "" {
			next.folder = p.folder + "/" + slug
		}
		next.dir = JoinDir(p.collection.Slug, next.folder)
		if err := s.reconcileDir(ctx, next, byPath, seen, st); err != nil {
			return err
		}
	}
	return nil
}

// reconcileFiles handles the .md files of the directory of p: known ones
// are checked (reconcileKnown), unknown ones indexed. It returns the names
// of the sub-directories to walk (not dotfiles, _-prefixed names or
// symlinks).
func (s *Service) reconcileFiles(ctx context.Context, p place, byPath map[string]reconcileRow, seen map[int64]bool, st *ReconcileStats) ([]string, error) {
	dir, err := DirRel(p.project.Slug, p.dir)
	if err != nil {
		return nil, err
	}
	entries, err := s.store.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("reconcile: read %s: %w", dir, err)
	}
	var subdirs []string
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		if e.Type()&fs.ModeSymlink != 0 {
			st.Skipped++
			continue
		}
		if e.IsDir() {
			if !strings.HasPrefix(name, "_") { // _attachments and other reserved dirs
				subdirs = append(subdirs, name)
			}
			continue
		}
		if !strings.HasSuffix(name, fileExt) || !e.Type().IsRegular() {
			continue
		}
		rel := dir + "/" + name
		fi, err := e.Info()
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return nil, fmt.Errorf("reconcile: stat %s: %w", rel, err)
		}
		if row, ok := byPath[rel]; ok {
			seen[row.ID] = true
			s.fixLocation(ctx, row, p, st)
			if err := s.reconcileKnown(ctx, row, fi, st); err != nil {
				return nil, err
			}
			continue
		}
		if err := s.indexFile(ctx, p, name, st); err != nil {
			s.logger.WarnContext(ctx, "reconcile: cannot index file; skipped", "path", rel, "err", err)
			st.Skipped++
		}
	}
	return subdirs, nil
}

// fixLocation repairs an active row whose collection_id/folder disagree
// with where its file was found (p): the path wins. Rows are written with
// both together, so this only catches hand-edited or damaged data.
func (s *Service) fixLocation(ctx context.Context, row reconcileRow, p place, st *ReconcileStats) {
	if row.ArchivedAt != nil || (sameID(row.CollectionID, p.collectionID()) && row.Folder == p.folder) {
		return
	}
	if row.ProjectID != p.project.ID {
		// The path names another project than the row: leave it to an admin.
		s.logger.WarnContext(ctx, "reconcile: document row and path disagree on the project", "id", row.ID, "path", row.Path)
		return
	}
	if err := s.db.Write.SetDocumentLocationFromPath(ctx, gen.SetDocumentLocationFromPathParams{
		CollectionID: p.collectionID(), Folder: p.folder, ID: row.ID,
	}); err != nil {
		s.logger.WarnContext(ctx, "reconcile: cannot repair document location", "id", row.ID, "path", row.Path, "err", err)
		st.Skipped++
		return
	}
	s.logger.InfoContext(ctx, "reconcile: repaired document location from its path", "id", row.ID, "path", row.Path)
	st.LocationsFixed++
}

// allocFolderSlug returns the first name base, base-2, ... that does not
// exist in directory dir. Caller holds mu.
func (s *Service) allocFolderSlug(dir, base string) (string, error) {
	for n := 1; n < maxSuffix; n++ {
		cand := withSuffix(base, n)
		ex, err := s.store.Exists(dir + "/" + cand)
		if err != nil {
			return "", err
		}
		if !ex {
			return cand, nil
		}
	}
	return "", fmt.Errorf("no free folder name for %q in %s", base, dir)
}

func (s *Service) reconcileKnown(ctx context.Context, row reconcileRow, fi fs.FileInfo, st *ReconcileStats) error {
	size, mtime := fi.Size(), fi.ModTime().UnixNano()
	if size == row.FileSize && mtime == row.FileMtime && row.MissingAt == nil {
		st.Unchanged++
		return nil
	}
	b, err := s.store.Read(row.Path)
	if err != nil {
		return fmt.Errorf("reconcile: read %s: %w", row.Path, err)
	}
	hash := hashContent(b)
	if row.MissingAt != nil {
		st.Reappeared++
	}
	if hash == row.ContentHash {
		if err := s.db.Write.SetDocumentFileStat(ctx, gen.SetDocumentFileStatParams{FileSize: size, FileMtime: mtime, ID: row.ID}); err != nil {
			return fmt.Errorf("reconcile: update stat: %w", err)
		}
		return nil
	}
	err = s.db.WithRawTx(ctx, func(tx *db.Tx, q gen.Querier) error {
		if err := q.SetDocumentChangedOnDisk(ctx, gen.SetDocumentChangedOnDiskParams{
			ContentHash: hash, FileSize: size, FileMtime: mtime, UpdatedAt: fi.ModTime().UnixMilli(),
			ExternalEditAt: ptr(fi.ModTime().UnixMilli()), ID: row.ID,
		}); err != nil {
			return err
		}
		if _, err := syncRefs(ctx, q, row.ID, noteDir(row.Path), string(b), nil, s.now().UnixMilli(), 1); err != nil {
			return err
		}
		if row.ArchivedAt != nil {
			return nil
		}
		return FTSIndex(ctx, tx, row.ID, row.Title, string(b))
	})
	if err != nil {
		return fmt.Errorf("reconcile: update changed file: %w", err)
	}
	st.ChangedOnDisk++
	return nil
}

// indexFile creates a document row for an untracked file in the directory
// of p, renaming the file to its slug first if needed.
func (s *Service) indexFile(ctx context.Context, p place, name string, st *ReconcileStats) error {
	cat := p.project
	stem := strings.TrimSuffix(name, fileExt)
	rel, err := DirRel(cat.Slug, p.dir)
	if err != nil {
		return err
	}
	rel += "/" + name
	b, err := s.store.Read(rel)
	if err != nil {
		return err
	}
	if int64(len(b)) > s.opts.MaxContentBytes {
		return fmt.Errorf("file is larger than %s (notes.max_document_mb)", s.sizeLimitText())
	}
	slug := stem
	if !ValidSlug(stem) {
		slug, err = s.allocDocSlug(ctx, p, Slugify(stem, "untitled"), "")
		if err != nil {
			return err
		}
		newRel, err := DocumentRel(cat.Slug, p.dir, slug)
		if err != nil {
			return err
		}
		if err := s.store.Rename(rel, newRel); err != nil {
			return err
		}
		s.logger.InfoContext(ctx, "reconcile: renamed file", "from", rel, "to", newRel)
		st.Renamed++
		rel = newRel
	} else if taken, err := s.db.Read.DocumentSlugTaken(ctx, gen.DocumentSlugTakenParams{
		ProjectID: cat.ID, CollectionKey: p.collectionKey(), Folder: p.folder, Slug: slug,
	}); err != nil || taken {
		if err != nil {
			return err
		}
		// Row with this slug but another path (should not happen): leave the file alone.
		return fmt.Errorf("slug %q already used in project %q", slug, cat.Slug)
	}
	fi, err := s.store.Stat(rel)
	if err != nil {
		return err
	}
	title := titleFromContent(b)
	if title == "" {
		title = stem
	}
	if title, err = cleanTitle(title); err != nil {
		title = slug
	}
	err = s.db.WithRawTx(ctx, func(tx *db.Tx, q gen.Querier) error {
		id, err := q.CreateDocument(ctx, gen.CreateDocumentParams{
			ProjectID: cat.ID, CollectionID: p.collectionID(), Folder: p.folder, Slug: slug, Title: title, Type: string(DocTypeDocumentation), Path: rel,
			Now:         fi.ModTime().UnixMilli(),
			ContentHash: hashContent(b), FileSize: fi.Size(), FileMtime: fi.ModTime().UnixNano(),
		})
		if err != nil {
			return err
		}
		if _, err := syncRefs(ctx, q, id, noteDir(rel), string(b), nil, s.now().UnixMilli(), 1); err != nil {
			return err
		}
		return FTSIndex(ctx, tx, id, title, string(b))
	})
	if err != nil {
		return fmt.Errorf("insert: %w", err)
	}
	st.Indexed++
	return nil
}

// titleFromContent returns the text of the first ATX level-1 heading
// ("# Title"), or "" if there is none. Fenced code blocks are skipped.
func titleFromContent(b []byte) string {
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 0, 4096), 1<<20)
	fenced := false
	for sc.Scan() {
		line := strings.TrimLeftFunc(sc.Text(), unicode.IsSpace)
		if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		rest, ok := strings.CutPrefix(line, "#")
		if !ok || (rest != "" && rest[0] != ' ' && rest[0] != '\t') {
			continue
		}
		t := strings.TrimSpace(strings.TrimRight(strings.TrimSpace(rest), "#"))
		t = strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return -1
			}
			return r
		}, t)
		if t != "" {
			return t
		}
	}
	return ""
}
