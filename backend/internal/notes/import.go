package notes

import (
	"archive/zip"
	"context"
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
)

// ManifestName is the backup manifest at the zip root. It keeps what the
// file layout loses (project names, document titles). It is a dotfile, so
// a backup unzipped straight into notes/ is still picked up by reconcile.
const ManifestName = ".bedocu.json"

// manifestVersion is the version the backup writes. Version 1 (v1.x
// backups) named the project map "categories"; the reader accepts both.
const manifestVersion = 2

// backupManifest is the content of ManifestName.
type backupManifest struct {
	Version   int               `json:"version"`
	Projects  map[string]string `json:"projects"`  // directory slug → project name
	Documents map[string]string `json:"documents"` // zip path → document title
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
	DocumentsCreated   int
	DocumentsUpdated   int
	DocumentsUnchanged int
	DocumentsSkipped   int // existed, conflict mode skip
	AttachmentsCreated int
	AttachmentsSkipped int // already present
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
}

// ImportBackup imports a backup zip in the WriteBackup layout
// (<project>/[<folder>/]<doc>.md, <project>/_attachments/<stored-name>,
// optional ManifestName). Every file is imported on its own: a bad file is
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

	man, dirs := planImport(in.Zip, budget, &st)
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
			for _, f := range append(dir.attachments, dir.docs...) {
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
		for _, f := range dir.attachments {
			if err := s.importAttachment(ctx, in, cat, f, budget, &st); err != nil {
				return st, err
			}
		}
		for _, f := range dir.docs {
			if err := s.importDocument(ctx, in, cat, f, man.Documents[f.Name], budget, &st); err != nil {
				return st, err
			}
		}
	}
	return st, nil
}

// planImport reads the manifest and sorts the zip's files into projects.
// Files outside the layout are reported (dotfiles and macOS metadata are
// ignored silently).
func planImport(zr *zip.Reader, budget *budgetReader, st *ImportStats) (backupManifest, []*importDir) {
	var man backupManifest
	byName := map[string]*importDir{}
	var dirs []*importDir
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
		if strings.Contains(name, `\`) || path.Clean(name) != name || !utf8.ValidString(name) ||
			slices.ContainsFunc(segs, func(s string) bool { return s == "" || s == "." || s == ".." }) {
			st.issue(name, "unsafe file name")
			continue
		}
		if len(segs) < 2 {
			st.issue(name, "not inside a project folder")
			continue
		}
		dir := byName[segs[0]]
		if dir == nil {
			dir = &importDir{name: segs[0]}
			byName[segs[0]] = dir
			dirs = append(dirs, dir)
		}
		switch {
		case segs[1] == AttachmentsDir && len(segs) == 3:
			dir.attachments = append(dir.attachments, f)
		case strings.HasPrefix(segs[1], "_") || slices.ContainsFunc(segs[1:len(segs)-1], func(s string) bool { return strings.HasPrefix(s, "_") }):
			st.issue(name, "files in _ folders other than _attachments are not imported")
		case !strings.EqualFold(path.Ext(name), fileExt):
			st.issue(name, "only .md documents and _attachments files are imported")
		case len(segs)-2 > MaxFolderDepth:
			st.issue(name, fmt.Sprintf("folders are nested deeper than %d levels", MaxFolderDepth))
		default:
			dir.docs = append(dir.docs, f)
		}
	}
	// Keep only projects with something to import.
	dirs = slices.DeleteFunc(dirs, func(d *importDir) bool { return len(d.docs) == 0 && len(d.attachments) == 0 })
	slices.SortFunc(dirs, func(a, b *importDir) int { return strings.Compare(a.name, b.name) })
	return man, dirs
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
		cand := name
		if n > 1 {
			suffix := fmt.Sprintf(" (%d)", n)
			r := []rune(name)
			if len(r)+utf8.RuneCountInString(suffix) > MaxProjectNameLen {
				r = r[:MaxProjectNameLen-utf8.RuneCountInString(suffix)]
			}
			cand = strings.TrimSpace(string(r)) + suffix
		}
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

func (s *Service) importDocument(ctx context.Context, in ImportInput, cat gen.Project, f *zip.File, manTitle string, budget *budgetReader, st *ImportStats) error {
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

	segs := strings.Split(f.Name, "/")
	folder, err := CleanFolder(strings.Join(segs[1:len(segs)-1], "/"))
	if err != nil {
		return s.importFailed(ctx, f.Name, err, st)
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

	cur, err := s.db.Read.GetActiveDocumentBySlug(ctx, gen.GetActiveDocumentBySlugParams{ProjectID: cat.ID, Folder: folder, Slug: slug})
	exists := err == nil
	if err != nil && !errors.Is(notFound(err), ErrNotFound) {
		return fmt.Errorf("import: find document: %w", err)
	}
	switch {
	case exists && cur.ContentHash == hashContent(b) && cur.MissingAt == nil:
		st.DocumentsUnchanged++
	case exists && in.Conflict == ImportSkip:
		st.DocumentsSkipped++
	case !exists || in.Conflict == ImportCopy:
		_, err = s.createDocument(ctx, in.UserID, CreateInput{ProjectID: cat.ID, Folder: folder, Title: title, Content: content, Quiet: true}, slug)
		if err == nil {
			st.DocumentsCreated++
		}
	default: // overwrite; without a manifest title the current title stays
		if manTitle == "" {
			title = cur.Title
		}
		_, err = s.UpdateDocument(ctx, in.UserID, cur.ID, cur.Version, UpdateInput{ProjectID: cat.ID, Title: title, Content: content, Quiet: true})
		if err == nil {
			st.DocumentsUpdated++
		}
	}
	if err != nil {
		return s.importFailed(ctx, f.Name, err, st)
	}
	return nil
}

// importFailed records err as the reason file p was not imported. Errors
// that are not the file's fault (cancellation) are returned.
func (s *Service) importFailed(ctx context.Context, p string, err error, st *ImportStats) error {
	var inv *InvalidError
	var conflict *ConflictError
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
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
