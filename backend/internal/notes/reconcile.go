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

	"github.com/vukilis/bedocu/internal/db/gen"
)

// ReconcileStats summarizes one Reconcile run.
type ReconcileStats struct {
	CategoriesCreated int // directories without a category row
	Indexed           int // .md files without a document row
	ChangedOnDisk     int // files edited outside bedocu (new hash, version bumped)
	MarkedMissing     int // rows whose file disappeared
	Reappeared        int // rows whose missing file came back
	FoldersRenamed    int // folder directories inside categories renamed to their slug
	Renamed           int // directories/files renamed to their slug
	Skipped           int // entries ignored (symlinks, no admin to own a category, errors)
	Unchanged         int // files whose size and mtime matched (no read)
	SearchIndexed     int // documents added to the search index by the final repair pass
	SearchRemoved     int // stale search index entries dropped
	RefsIndexed       int // notes whose links and mentions were indexed (see syncPendingRefs)
}

// Reconcile brings the DB in line with the notes directory. It runs at
// startup, before the HTTP server accepts requests, and is idempotent:
//
//   - top-level directories (except dotfiles such as .archive, and
//     _-prefixed names) without a category row become categories owned by the
//     first admin; names that are not slugs are renamed to their slug;
//   - <category>/**/*.md files without a document row are indexed (title
//     from the first "# heading", else the file name; version 1). Folders
//     inside a category are walked up to MaxFolderDepth levels; dotfiles,
//     _-prefixed names and symlinks are skipped, and folder names that are
//     not slugs are renamed to their slug;
//   - known files whose size or mtime changed are hashed; a new hash updates
//     content_hash/updated_at and bumps the version (open editors then get a
//     409 instead of overwriting the outside edit). Unchanged stat = no read;
//   - rows whose file is gone get missing_at; it is cleared when the file is
//     back;
//   - the search index (documents_fts) is repaired: see syncFTS.
func (s *Service) Reconcile(ctx context.Context) (ReconcileStats, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var st ReconcileStats
	cats, err := s.db.Read.ListCategories(ctx)
	if err != nil {
		return st, fmt.Errorf("reconcile: list categories: %w", err)
	}
	bySlug := make(map[string]gen.Category, len(cats))
	for _, c := range cats {
		bySlug[c.Slug] = c
	}
	docs, err := s.db.Read.ListDocumentsForReconcile(ctx)
	if err != nil {
		return st, fmt.Errorf("reconcile: list documents: %w", err)
	}
	byPath := make(map[string]gen.ListDocumentsForReconcileRow, len(docs))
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
		if !e.IsDir() { // files and symlinks at the top level are not categories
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
				s.logger.WarnContext(ctx, "reconcile: no admin to own a category found on disk; skipped", "dir", name)
				st.Skipped++
				continue
			}
			if !ValidSlug(slug) {
				newSlug, err := s.allocCategorySlug(ctx, Slugify(name, "category"))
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
			cat, err = s.createReconciledCategory(ctx, adminID, name, slug)
			if err != nil {
				return st, err
			}
			bySlug[slug] = cat
			st.CategoriesCreated++
		}
		if err := s.reconcileDir(ctx, cat, "", byPath, seen, &st); err != nil {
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

// createReconciledCategory inserts a row for an existing directory; the name
// is the directory name, suffixed " (2)", " (3)", ... if the admin already
// has a category with that name.
func (s *Service) createReconciledCategory(ctx context.Context, ownerID int64, dirName, slug string) (gen.Category, error) {
	base, err := cleanCategoryName(dirName)
	if err != nil {
		base = slug
	}
	for n := 1; n < maxSuffix; n++ {
		name := base
		if n > 1 {
			name = fmt.Sprintf("%s (%d)", base, n)
		}
		taken, err := s.db.Read.CategoryNameTaken(ctx, gen.CategoryNameTakenParams{OwnerID: ownerID, Name: name})
		if err != nil {
			return gen.Category{}, fmt.Errorf("reconcile: category name: %w", err)
		}
		if taken {
			continue
		}
		c, err := s.db.Write.CreateCategory(ctx, gen.CreateCategoryParams{
			OwnerID: ownerID, Name: name, Slug: slug, Now: s.now().UnixMilli(),
		})
		if err != nil {
			return gen.Category{}, fmt.Errorf("reconcile: create category %q: %w", slug, err)
		}
		s.logger.InfoContext(ctx, "reconcile: category created from directory", "slug", slug, "name", name)
		return c, nil
	}
	return gen.Category{}, fmt.Errorf("reconcile: no free name for category %q", slug)
}

// reconcileDir handles one folder of a category ("" = the category
// directory): its .md files, then its sub-folders, recursively.
func (s *Service) reconcileDir(ctx context.Context, cat gen.Category, folder string, byPath map[string]gen.ListDocumentsForReconcileRow, seen map[int64]bool, st *ReconcileStats) error {
	dir, err := FolderRel(cat.Slug, folder)
	if err != nil {
		return err
	}
	entries, err := s.store.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("reconcile: read %s: %w", dir, err)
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
			return fmt.Errorf("reconcile: stat %s: %w", rel, err)
		}
		if row, ok := byPath[rel]; ok {
			seen[row.ID] = true
			if err := s.reconcileKnown(ctx, row, fi, st); err != nil {
				return err
			}
			continue
		}
		if err := s.indexFile(ctx, cat, folder, name, st); err != nil {
			s.logger.WarnContext(ctx, "reconcile: cannot index file; skipped", "path", rel, "err", err)
			st.Skipped++
		}
	}

	depth := 0
	if folder != "" {
		depth = strings.Count(folder, "/") + 1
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
		sub := slug
		if folder != "" {
			sub = folder + "/" + slug
		}
		if err := s.reconcileDir(ctx, cat, sub, byPath, seen, st); err != nil {
			return err
		}
	}
	return nil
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

func (s *Service) reconcileKnown(ctx context.Context, row gen.ListDocumentsForReconcileRow, fi fs.FileInfo, st *ReconcileStats) error {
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
	err = s.db.WithRawTx(ctx, func(tx *sql.Tx, q *gen.Queries) error {
		if err := q.SetDocumentChangedOnDisk(ctx, gen.SetDocumentChangedOnDiskParams{
			ContentHash: hash, FileSize: size, FileMtime: mtime, UpdatedAt: fi.ModTime().UnixMilli(), ID: row.ID,
		}); err != nil {
			return err
		}
		if err := syncRefs(ctx, q, row.ID, noteDir(row.Path), string(b), nil, s.now().UnixMilli()); err != nil {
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

// indexFile creates a document row for an untracked file, renaming the file
// to its slug first if needed.
func (s *Service) indexFile(ctx context.Context, cat gen.Category, folder, name string, st *ReconcileStats) error {
	stem := strings.TrimSuffix(name, fileExt)
	rel, err := FolderRel(cat.Slug, folder)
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
		slug, err = s.allocDocSlug(ctx, cat.ID, cat.Slug, folder, Slugify(stem, "untitled"), "")
		if err != nil {
			return err
		}
		newRel, err := DocumentRel(cat.Slug, folder, slug)
		if err != nil {
			return err
		}
		if err := s.store.Rename(rel, newRel); err != nil {
			return err
		}
		s.logger.InfoContext(ctx, "reconcile: renamed file", "from", rel, "to", newRel)
		st.Renamed++
		rel = newRel
	} else if taken, err := s.db.Read.DocumentSlugTaken(ctx, gen.DocumentSlugTakenParams{CategoryID: cat.ID, Folder: folder, Slug: slug}); err != nil || taken {
		if err != nil {
			return err
		}
		// Row with this slug but another path (should not happen): leave the file alone.
		return fmt.Errorf("slug %q already used in category %q", slug, cat.Slug)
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
	err = s.db.WithRawTx(ctx, func(tx *sql.Tx, q *gen.Queries) error {
		id, err := q.CreateDocument(ctx, gen.CreateDocumentParams{
			CategoryID: cat.ID, Folder: folder, Slug: slug, Title: title, Path: rel, Now: fi.ModTime().UnixMilli(),
			ContentHash: hashContent(b), FileSize: fi.Size(), FileMtime: fi.ModTime().UnixNano(),
		})
		if err != nil {
			return err
		}
		if err := syncRefs(ctx, q, id, noteDir(rel), string(b), nil, s.now().UnixMilli()); err != nil {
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
