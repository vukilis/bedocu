package notes

import (
	"archive/zip"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"path"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/events"
)

// ManifestName is the backup manifest at the zip root. It keeps what the
// file layout loses (project names, document titles). It is a dotfile, so
// a backup unzipped straight into notes/ is still picked up by reconcile.
const ManifestName = ".bedocu.json"

// manifestVersion is the version the backup writes. Version 1 (v1.x
// backups) named the project map "categories"; the reader accepts both.
//
// Version 2 also carries the collections map (v2.0.0 hierarchy, decided
// 2026-12-10). Version 2 was never released without it, so the map extends
// version 2 instead of starting a version 3; a version 2 manifest without
// "collections" (v2.0.0 pre-releases) reads like version 1: every
// first-level folder of a project becomes a collection named after its slug.
//
// The types map (document types, decided 2026-12-11) extends version 2 the
// same way: it is always written (empty when every note is documentation),
// so a manifest that has it means "absent = documentation", while one
// without it (older backups) leaves an overwritten note's type alone.
const manifestVersion = 2

// backupManifest is the content of ManifestName.
type backupManifest struct {
	Version  int               `json:"version"`
	Projects map[string]string `json:"projects"` // directory slug → project name
	// Collections: "<project>/<collection>" (zip directory) → collection
	// name. It lists every collection, empty ones too.
	Collections map[string]string `json:"collections,omitempty"`
	Documents   map[string]string `json:"documents"` // zip path → document title
	// Types: zip path → document type, only for notes that are not
	// documentation. nil: an older manifest without the map.
	Types map[string]string `json:"types"`
	// Templates: zip path (_templates/<slug>.md or
	// <project>/_templates/<slug>.md) → template name and type (v2.3.0).
	Templates map[string]manifestTemplate `json:"templates,omitempty"`
}

// manifestTemplate is a template's entry in the manifest.
type manifestTemplate struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// manifestV1 holds the v1 project map, written as "categories" by v1.x.
type manifestV1 struct {
	Categories map[string]string `json:"categories"`
}

// Import limits that don't depend on config.
const (
	MaxImportEntries  = 50_000
	maxManifestBytes  = 16 << 20
	maxImportIssues   = 200
	macOSMetadataDir  = "__MACOSX"
	importIssueOthers = "internal error"
)

// ImportConflict says what to do with a document that already exists at the
// same project, folder and file name.
type ImportConflict string

const (
	// ImportSkip keeps the existing document.
	ImportSkip ImportConflict = "skip"
	// ImportOverwrite saves the imported content over it (a new version, so
	// the old content stays in the version history).
	ImportOverwrite ImportConflict = "overwrite"
	// ImportCopy imports it next to the existing one under a suffixed name.
	ImportCopy ImportConflict = "copy"
)

// ParseImportConflict validates a conflict mode ("" = skip).
func ParseImportConflict(s string) (ImportConflict, error) {
	switch c := ImportConflict(s); c {
	case "":
		return ImportSkip, nil
	case ImportSkip, ImportOverwrite, ImportCopy:
		return c, nil
	}
	return "", invalid("conflict must be skip, overwrite or copy")
}

// ImportTarget is an existing project the importing user can write.
type ImportTarget struct {
	ID    int64
	Name  string
	Slug  string
	Owned bool
}

// ImportAttachmentFunc stores one attachment file in cat under storedName and
// reports whether it created it (false: it already exists). An
// *InvalidError's message is shown to the user as the reason for skipping.
type ImportAttachmentFunc func(ctx context.Context, cat gen.Project, storedName string, r io.Reader) (bool, error)

// ImportInput is the input of ImportBackup.
type ImportInput struct {
	UserID   int64
	Zip      *zip.Reader
	Conflict ImportConflict
	// Writable are the projects the user may write; a backup folder is
	// imported into one of them when its slug (or, for owned projects, its
	// name) matches, otherwise into a new project owned by the user.
	Writable []ImportTarget
	// CanWriteCollection (nil = always) reports whether the user may write
	// in an existing collection of a writable project (collection
	// permission overrides, v2.4.0); notes bound for one they can't are
	// reported as issues. Collections the import creates are always
	// writable.
	CanWriteCollection func(ctx context.Context, projectID, collectionID int64) (bool, error)
	// Admin may import workspace templates (_templates/*.md); for other
	// users they are reported as issues.
	Admin bool
	// Attachment stores attachment files; nil skips them.
	Attachment ImportAttachmentFunc
	// MaxBytes caps the uncompressed size of everything imported.
	MaxBytes int64
	// BeforeFile (may be nil) runs before each file, e.g. to extend deadlines.
	BeforeFile func()
}

// ImportIssue is a file that was not imported, with a reason safe to show.
type ImportIssue struct {
	Path   string
	Reason string
}

// ImportStats reports what ImportBackup did.
type ImportStats struct {
	ProjectsCreated    int
	ProjectsMatched    int
	CollectionsCreated int
	DocumentsCreated   int
	DocumentsUpdated   int
	DocumentsUnchanged int
	DocumentsSkipped   int // existed, conflict mode skip
	AttachmentsCreated int
	AttachmentsSkipped int // already present
	TemplatesCreated   int // a template whose name the scope already has is an issue
	Failed             int // files in Issues (including those past the cap)
	Issues             []ImportIssue
}

func (st *ImportStats) issue(p, reason string) {
	st.Failed++
	if len(st.Issues) < maxImportIssues {
		st.Issues = append(st.Issues, ImportIssue{Path: p, Reason: reason})
	}
}

// importDir is one top-level folder of the zip: a project.
type importDir struct {
	name        string
	docs        []*zip.File
	attachments []*zip.File
	templates   []*zip.File // <project>/_templates/<slug>.md
	// collections are the manifest's collection folders of this project
	// (raw zip names), created even when no file lies in them.
	collections []string
}

// importProj is the state of one project during the import: its
// collections, resolved by zip folder (see importCollection).
type importProj struct {
	proj    gen.Project
	dirName string
	names   map[string]string // manifest collections: zip directory → name
	colls   map[string]gen.Collection
}

// ImportBackup imports a backup zip in the WriteBackup layout
// (<project>/[<collection>/[<folder>/...]]<doc>.md,
// <project>/_attachments/<stored-name>, optional ManifestName). A
// first-level folder inside a project folder is a collection (see
// importCollection), deeper folders are its folders; this holds for v1 zips
// and zips without a manifest too, as in the v1 → v2 upgrade (migration
// 00016). Notes at the project level stay at the project root. Every file is imported on its own: a bad file is
// reported in ImportStats.Issues and the rest goes on. An error is returned
// only for a zip that can't be imported at all (*InvalidError) or an
// internal failure. The caller has authenticated the user; write access is
// limited to in.Writable and to projects the import creates.
func (s *Service) ImportBackup(ctx context.Context, in ImportInput) (ImportStats, error) {
	var st ImportStats
	if len(in.Zip.File) > MaxImportEntries {
		return st, invalid("the backup has more than %d files", MaxImportEntries)
	}
	var total int64
	for _, f := range in.Zip.File {
		if total += min(declaredSize(f), in.MaxBytes+1); total > in.MaxBytes {
			return st, invalid("the backup unpacks to more than %d MB", in.MaxBytes>>20)
		}
	}
	budget := &budgetReader{left: in.MaxBytes}

	man, dirs, wsTemplates := planImport(in.Zip, budget, &st)
	for _, f := range wsTemplates {
		if !in.Admin {
			st.issue(f.Name, "only admins can import workspace templates")
			continue
		}
		if err := s.importTemplate(ctx, in, 0, f, man, budget, &st); err != nil {
			return st, err
		}
	}
	writable := slices.Clone(in.Writable)
	for _, dir := range dirs {
		if err := ctx.Err(); err != nil {
			return st, err
		}
		cat, created, err := s.importProject(ctx, in.UserID, dir.name, man.Projects[dir.name], writable)
		if err != nil {
			var inv *InvalidError
			if !errors.As(err, &inv) {
				return st, err
			}
			for _, f := range slices.Concat(dir.attachments, dir.docs, dir.templates) {
				st.issue(f.Name, inv.Msg)
			}
			continue
		}
		if created {
			st.ProjectsCreated++
			writable = append(writable, ImportTarget{ID: cat.ID, Name: cat.Name, Slug: cat.Slug, Owned: true})
		} else {
			st.ProjectsMatched++
		}
		ip := &importProj{proj: cat, dirName: dir.name, names: man.Collections, colls: map[string]gen.Collection{}}
		for _, seg := range dir.collections {
			if _, err := s.importCollection(ctx, ip, seg, &st); err != nil {
				if err := s.importFailed(ctx, dir.name+"/"+seg+"/", err, &st); err != nil {
					return st, err
				}
			}
		}
		for _, f := range dir.attachments {
			if err := s.importAttachment(ctx, in, cat, f, budget, &st); err != nil {
				return st, err
			}
		}
		for _, f := range dir.docs {
			if err := s.importDocument(ctx, in, ip, f, man.Documents[f.Name], manifestType(man, f.Name), budget, &st); err != nil {
				return st, err
			}
		}
		for _, f := range dir.templates {
			if err := s.importTemplate(ctx, in, cat.ID, f, man, budget, &st); err != nil {
				return st, err
			}
		}
	}
	return st, nil
}

// planImport reads the manifest and sorts the zip's files into projects,
// plus the workspace templates (_templates/<slug>.md). Files outside the
// layout are reported (dotfiles and macOS metadata are ignored silently).
func planImport(zr *zip.Reader, budget *budgetReader, st *ImportStats) (backupManifest, []*importDir, []*zip.File) {
	var man backupManifest
	var wsTemplates []*zip.File
	byName := map[string]*importDir{}
	var dirs []*importDir
	getDir := func(name string) *importDir {
		dir := byName[name]
		if dir == nil {
			dir = &importDir{name: name}
			byName[name] = dir
			dirs = append(dirs, dir)
		}
		return dir
	}
	for _, f := range zr.File {
		name := f.Name
		if strings.HasSuffix(name, "/") || f.FileInfo().IsDir() {
			continue
		}
		if name == ManifestName {
			if err := readManifest(f, budget, &man); err != nil {
				st.issue(name, "invalid manifest; project names and titles are taken from the files")
			}
			continue
		}
		segs := strings.Split(name, "/")
		if hiddenEntry(segs) {
			continue
		}
		if unsafeEntry(name, segs) {
			st.issue(name, "unsafe file name")
			continue
		}
		if len(segs) < 2 {
			st.issue(name, "not inside a project folder")
			continue
		}
		if segs[0] == TemplatesDir {
			if len(segs) == 2 && strings.EqualFold(path.Ext(name), fileExt) {
				wsTemplates = append(wsTemplates, f)
			} else {
				st.issue(name, "only .md files directly in _templates are imported")
			}
			continue
		}
		dir := getDir(segs[0])
		switch {
		case segs[1] == AttachmentsDir && len(segs) == 3:
			dir.attachments = append(dir.attachments, f)
		case segs[1] == TemplatesDir && len(segs) == 3 && strings.EqualFold(path.Ext(name), fileExt):
			dir.templates = append(dir.templates, f)
		case strings.HasPrefix(segs[1], "_") || slices.ContainsFunc(segs[1:len(segs)-1], func(s string) bool { return strings.HasPrefix(s, "_") }):
			st.issue(name, "files in _ folders other than _attachments and _templates are not imported")
		case !strings.EqualFold(path.Ext(name), fileExt):
			st.issue(name, "only .md documents and _attachments files are imported")
		case len(segs)-2 > MaxFolderDepth+1: // a collection, then its folders
			st.issue(name, fmt.Sprintf("folders are nested deeper than %d levels", MaxFolderDepth))
		default:
			dir.docs = append(dir.docs, f)
		}
	}
	// Collections named by the manifest, so empty ones come back too. Keys
	// are untrusted: anything but "<project>/<collection>" with safe names
	// is ignored.
	for key := range man.Collections {
		segs := strings.Split(key, "/")
		if len(segs) != 2 || hiddenEntry(segs) || unsafeEntry(key, segs) || strings.HasPrefix(segs[1], "_") {
			continue
		}
		dir := getDir(segs[0])
		dir.collections = append(dir.collections, segs[1])
	}
	for _, d := range dirs {
		slices.Sort(d.collections)
	}
	// Keep only projects with something to import.
	dirs = slices.DeleteFunc(dirs, func(d *importDir) bool {
		return len(d.docs) == 0 && len(d.attachments) == 0 && len(d.collections) == 0 && len(d.templates) == 0
	})
	slices.SortFunc(dirs, func(a, b *importDir) int { return strings.Compare(a.name, b.name) })
	return man, dirs, wsTemplates
}

// unsafeEntry reports a zip name (split into segs) that could escape its
// folder or is not a clean slash-separated UTF-8 path.
func unsafeEntry(name string, segs []string) bool {
	return strings.Contains(name, `\`) || path.Clean(name) != name || !utf8.ValidString(name) ||
		slices.ContainsFunc(segs, func(s string) bool { return s == "" || s == "." || s == ".." })
}

// hiddenEntry reports a path that is skipped without a word: dotfiles and
// dot folders (.archive, editor files) and macOS zip metadata.
func hiddenEntry(segs []string) bool {
	if segs[0] == macOSMetadataDir {
		return true
	}
	for _, s := range segs {
		if strings.HasPrefix(s, ".") && s != "." && s != ".." {
			return true
		}
	}
	return false
}

func readManifest(f *zip.File, budget *budgetReader, man *backupManifest) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer func() { _ = rc.Close() }()
	b, err := readLimited(rc, budget, maxManifestBytes)
	if err != nil {
		return err
	}
	var m backupManifest
	if err := json.Unmarshal(b, &m); err != nil {
		return errors.New("invalid manifest")
	}
	switch m.Version {
	case 1:
		var v1 manifestV1
		if err := json.Unmarshal(b, &v1); err != nil {
			return errors.New("invalid manifest")
		}
		m.Projects = v1.Categories
	case manifestVersion:
	default:
		return errors.New("invalid manifest")
	}
	*man = m
	return nil
}

// importProject finds or creates the project for the zip folder dirName:
// a writable project with that slug, else an owned one with the name, else
// a new owned project (named " (2)", " (3)", ... if the name is taken).
func (s *Service) importProject(ctx context.Context, userID int64, dirName, manName string, writable []ImportTarget) (gen.Project, bool, error) {
	name, err := cleanProjectName(manName)
	if err != nil {
		if name, err = cleanProjectName(dirName); err != nil {
			name = Slugify(dirName, "project")
		}
	}
	var match int64
	for _, t := range writable {
		if t.Slug == dirName {
			match = t.ID
			break
		}
	}
	if match == 0 {
		for _, t := range writable {
			if t.Owned && strings.EqualFold(t.Name, name) {
				match = t.ID
				break
			}
		}
	}
	if match != 0 {
		cat, err := s.db.Read.GetProject(ctx, match)
		if err != nil {
			return gen.Project{}, false, fmt.Errorf("import: get project: %w", notFound(err))
		}
		return cat, false, nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	for n := 1; n < maxSuffix; n++ {
		cand := suffixName(name, n, MaxProjectNameLen)
		cat, err := s.createProjectLocked(ctx, userID, cand)
		if errors.Is(err, ErrNameTaken) {
			continue
		}
		if err != nil {
			return gen.Project{}, false, fmt.Errorf("import: %w", err)
		}
		return cat, true, nil
	}
	return gen.Project{}, false, invalid("no free name for project %q", name)
}

func (s *Service) importAttachment(ctx context.Context, in ImportInput, cat gen.Project, f *zip.File, budget *budgetReader, st *ImportStats) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if in.Attachment == nil {
		st.issue(f.Name, "attachments are disabled")
		return nil
	}
	if in.BeforeFile != nil {
		in.BeforeFile()
	}
	rc, err := f.Open()
	if err != nil {
		st.issue(f.Name, "unreadable zip entry")
		return nil
	}
	defer func() { _ = rc.Close() }()
	budget.r = rc
	created, err := in.Attachment(ctx, cat, path.Base(f.Name), budget)
	budget.r = nil
	if err != nil {
		return s.importFailed(ctx, f.Name, err, st)
	}
	if created {
		st.AttachmentsCreated++
	} else {
		st.AttachmentsSkipped++
	}
	return nil
}

// manifestType is the type the manifest gives zip path name: "" when the
// manifest has no types map, else the listed type, documentation when it is
// unlisted or not a known type.
func manifestType(man backupManifest, name string) DocType {
	if man.Types == nil {
		return ""
	}
	t, err := ParseDocType(man.Types[name])
	if err != nil {
		return DocTypeDocumentation
	}
	return t
}

// importTemplate imports one template file of the zip into project
// projectID (0 = the workspace). Name and type come from the manifest, else
// the first "# heading" (else the file name) and documentation. A name the
// scope already has is reported, not overwritten.
func (s *Service) importTemplate(ctx context.Context, in ImportInput, projectID int64, f *zip.File, man backupManifest, budget *budgetReader, st *ImportStats) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if in.BeforeFile != nil {
		in.BeforeFile()
	}
	if declaredSize(f) > s.opts.MaxContentBytes {
		st.issue(f.Name, fmt.Sprintf("larger than %s (notes.max_document_mb)", s.sizeLimitText()))
		return nil
	}
	rc, err := f.Open()
	if err != nil {
		st.issue(f.Name, "unreadable zip entry")
		return nil
	}
	b, err := readLimited(rc, budget, s.opts.MaxContentBytes)
	_ = rc.Close()
	if err == nil {
		err = s.checkContent(string(b))
	}
	if err != nil {
		return s.importFailed(ctx, f.Name, err, st)
	}
	stem := strings.TrimSuffix(path.Base(f.Name), path.Ext(f.Name))
	mt := man.Templates[f.Name]
	name, err := cleanTemplateName(mt.Name)
	if err != nil {
		name = templateTitle(b, stem)
	}
	typ, err := ParseDocType(mt.Type)
	if err != nil {
		typ = DocTypeDocumentation
	}
	s.mu.Lock()
	id, err := s.insertTemplate(ctx, in.UserID, projectID, "", name, typ, b, 0)
	if err == nil {
		s.publishTemplate(events.TemplateCreated, in.UserID, projectID, id, name, nil)
	}
	s.mu.Unlock()
	switch {
	case errors.Is(err, ErrTemplateNameTaken):
		st.issue(f.Name, "a template with this name already exists")
	case err != nil:
		return s.importFailed(ctx, f.Name, err, st)
	default:
		st.TemplatesCreated++
	}
	return nil
}

// importDocument imports one Markdown file of the zip. manType is the type
// from the manifest ("" = none given: documentation for a new note, the
// current type on overwrite).
func (s *Service) importDocument(ctx context.Context, in ImportInput, ip *importProj, f *zip.File, manTitle string, manType DocType, budget *budgetReader, st *ImportStats) error {
	cat := ip.proj
	if err := ctx.Err(); err != nil {
		return err
	}
	if in.BeforeFile != nil {
		in.BeforeFile()
	}
	if declaredSize(f) > s.opts.MaxContentBytes {
		st.issue(f.Name, fmt.Sprintf("larger than %s (notes.max_document_mb)", s.sizeLimitText()))
		return nil
	}
	rc, err := f.Open()
	if err != nil {
		st.issue(f.Name, "unreadable zip entry")
		return nil
	}
	b, err := readLimited(rc, budget, s.opts.MaxContentBytes)
	_ = rc.Close()
	if err != nil {
		return s.importFailed(ctx, f.Name, err, st)
	}
	content := string(b)

	// A first-level folder of the zip is a collection (created if needed),
	// deeper ones are its folders.
	segs := strings.Split(f.Name, "/")
	p := place{project: cat}
	if len(segs) > 2 {
		folder, err := CleanFolder(strings.Join(segs[2:len(segs)-1], "/"))
		if err != nil {
			return s.importFailed(ctx, f.Name, err, st)
		}
		c, err := s.importCollection(ctx, ip, segs[1], st)
		if err != nil {
			return s.importFailed(ctx, f.Name, err, st)
		}
		if in.CanWriteCollection != nil {
			ok, err := in.CanWriteCollection(ctx, cat.ID, c.ID)
			if err != nil {
				return fmt.Errorf("import: collection access: %w", err)
			}
			if !ok {
				st.issue(f.Name, "you can't write in this collection")
				return nil
			}
		}
		p.collection, p.folder, p.dir = &c, folder, JoinDir(c.Slug, folder)
	}
	stem := strings.TrimSuffix(segs[len(segs)-1], path.Ext(f.Name))
	slug := Slugify(stem, "untitled")
	title := manTitle
	if title == "" {
		if title = titleFromContent(b); title == "" {
			title = stem
		}
	}
	if title, err = cleanTitle(title); err != nil {
		title = slug
	}

	cur, err := s.db.Read.GetActiveDocumentBySlug(ctx, gen.GetActiveDocumentBySlugParams{
		ProjectID: cat.ID, CollectionKey: p.collectionKey(), Folder: p.folder, Slug: slug,
	})
	exists := err == nil
	if err != nil && !errors.Is(notFound(err), ErrNotFound) {
		return fmt.Errorf("import: find document: %w", err)
	}
	switch {
	case exists && cur.ContentHash == hashContent(b) && cur.MissingAt == nil && (manType == "" || string(manType) == cur.Type):
		st.DocumentsUnchanged++
	case exists && in.Conflict == ImportSkip:
		st.DocumentsSkipped++
	case !exists || in.Conflict == ImportCopy:
		_, err = s.createDocument(ctx, in.UserID, CreateInput{Location: p.location(), Title: title, Content: content, Type: manType, Quiet: true}, slug)
		if err == nil {
			st.DocumentsCreated++
		}
	default: // overwrite; without a manifest title the current title stays
		if manTitle == "" {
			title = cur.Title
		}
		_, err = s.UpdateDocument(ctx, in.UserID, cur.ID, cur.Version, UpdateInput{Title: title, Content: content, Type: manType, Quiet: true})
		if err == nil {
			st.DocumentsUpdated++
		}
	}
	if err != nil {
		return s.importFailed(ctx, f.Name, err, st)
	}
	return nil
}

// importCollection finds or creates the collection for the zip folder seg
// (a first-level folder inside the project folder ip.dirName): the
// project's collection with the same slug, else the one named as in the
// manifest, else a new collection named from the manifest, else after the
// folder (CollectionNameFromSlug for a slug; " (2)", " (3)", ... if the
// name is taken). Results are cached per zip folder.
func (s *Service) importCollection(ctx context.Context, ip *importProj, seg string, st *ImportStats) (gen.Collection, error) {
	if c, ok := ip.colls[seg]; ok {
		return c, nil
	}
	slug := Slugify(seg, "folder")
	name, err := cleanCollectionImportName(ip.names[ip.dirName+"/"+seg])
	fromManifest := err == nil
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := s.db.Read.GetCollectionBySlug(ctx, gen.GetCollectionBySlugParams{ProjectID: ip.proj.ID, Slug: slug})
	if errors.Is(err, sql.ErrNoRows) && fromManifest {
		c, err = s.db.Read.GetCollectionByName(ctx, gen.GetCollectionByNameParams{ProjectID: ip.proj.ID, Name: name})
	}
	switch {
	case err == nil:
	case !errors.Is(err, sql.ErrNoRows):
		return c, fmt.Errorf("import: find collection: %w", err)
	default:
		if !fromManifest {
			// A hand-made zip may use a readable folder name ("API Docs").
			if name, err = cleanCollectionImportName(seg); err != nil || ValidSlug(seg) {
				name = CollectionNameFromSlug(slug)
			}
		}
		if c, err = s.insertCollection(ctx, ip.proj, newCollection{name: name, dedup: true, slug: slug}); err != nil {
			return c, fmt.Errorf("import: %w", err)
		}
		st.CollectionsCreated++
		s.publishCollection(events.CollectionCreated, actorID(ctx, 0), c, nil)
	}
	ip.colls[seg] = c
	return c, nil
}

// cleanCollectionImportName validates a collection name from a backup
// (same rules as project names).
func cleanCollectionImportName(s string) (string, error) { return cleanProjectName(s) }

// suffixName is name for n = 1, else name + " (n)", cut so the result has
// at most maxLen runes.
func suffixName(name string, n, maxLen int) string {
	if n <= 1 {
		return name
	}
	suffix := fmt.Sprintf(" (%d)", n)
	r := []rune(name)
	if len(r)+utf8.RuneCountInString(suffix) > maxLen {
		r = r[:maxLen-utf8.RuneCountInString(suffix)]
	}
	return strings.TrimSpace(string(r)) + suffix
}

// importFailed records err as the reason file p was not imported. Errors
// that are not the file's fault (cancellation) are returned.
func (s *Service) importFailed(ctx context.Context, p string, err error, st *ImportStats) error {
	var inv *InvalidError
	var conflict *ConflictError
	var blocked *ContentBlockedError
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.As(err, &blocked):
		st.issue(p, fmt.Sprintf("blocked by the content blacklist (matched %q)", blocked.Match.Text))
	case errors.Is(err, errBudget):
		return invalid("the backup unpacks to more than its declared size allows")
	case errors.As(err, &inv):
		st.issue(p, inv.Msg)
	case errors.As(err, &conflict):
		st.issue(p, "the document changed during the import")
	case errors.Is(err, zip.ErrFormat), errors.Is(err, zip.ErrChecksum), errors.Is(err, zip.ErrAlgorithm):
		st.issue(p, "corrupt zip entry")
	default:
		s.logger.ErrorContext(ctx, "import backup", "path", p, "err", err)
		st.issue(p, importIssueOthers)
	}
	return nil
}

// declaredSize is the uncompressed size the zip header claims (not trusted:
// reads go through budgetReader too).
func declaredSize(f *zip.File) int64 {
	if f.UncompressedSize64 > math.MaxInt64 {
		return math.MaxInt64
	}
	return int64(f.UncompressedSize64)
}

// errBudget: more bytes were unpacked than the import allows (the zip's
// headers understated the sizes).
var errBudget = errors.New("import size budget exceeded")

// budgetReader reads from r and fails once more than left bytes in total
// have been read across all files.
type budgetReader struct {
	r    io.Reader
	left int64
}

func (b *budgetReader) Read(p []byte) (int, error) {
	if b.left <= 0 {
		// The budget is used up: fine only if this file is too.
		var one [1]byte
		if n, err := b.r.Read(one[:]); n == 0 && errors.Is(err, io.EOF) {
			return 0, io.EOF
		}
		return 0, errBudget
	}
	if int64(len(p)) > b.left {
		p = p[:b.left]
	}
	n, err := b.r.Read(p)
	b.left -= int64(n)
	return n, err
}

// readLimited reads r whole through the budget; more than limit bytes is an
// *InvalidError.
func readLimited(r io.Reader, budget *budgetReader, limit int64) ([]byte, error) {
	budget.r = io.LimitReader(r, limit+1)
	defer func() { budget.r = nil }()
	b, err := io.ReadAll(budget)
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, invalid("larger than %d bytes", limit)
	}
	return b, nil
}
