package notes

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/blacklist"
	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/events"
)

// Limits for user input.
const (
	MaxProjectNameLen = 100 // runes
	MaxTitleLen       = 200 // runes
	MaxPageSize       = 100
	// DefaultMaxContentBytes is the document size limit when
	// Options.MaxContentBytes is 0 (config: notes.max_document_mb).
	DefaultMaxContentBytes = 5 << 20
	defaultTitle           = "Untitled"
	maxSuffix              = 10000 // slug suffix attempts before giving up
)

// Options configures a Service.
type Options struct {
	// VersionInterval is the minimum gap between autosave-created versions.
	VersionInterval time.Duration
	// MaxVersionsPerDoc caps document_versions rows per document (0 = keep all).
	MaxVersionsPerDoc int
	// MaxContentBytes is the size limit of one document (0: DefaultMaxContentBytes).
	MaxContentBytes int64
	// NotifyMentionOff, NotifyChangeOff: the config defaults of the
	// notify_mention / notify_change preferences are "off" (zero value:
	// in_app). A user's own preference wins.
	NotifyMentionOff bool
	NotifyChangeOff  bool
	// Content checks document titles and contents against the content
	// blacklist on create, save and import (nil: no rules).
	Content ContentChecker
	// Events receives what changed, after each commit (nil: no events).
	// The startup reconcile publishes nothing.
	Events *events.Bus
	// Audit records system-side changes to notes, e.g. the links a rename
	// rewrote in other notes (nil: none).
	Audit  *audit.Service
	Logger *slog.Logger     // nil: slog.Default()
	Now    func() time.Time // nil: time.Now
}

// Service implements projects and documents on top of the Store and SQLite.
//
// Concurrency: every filesystem mutation and its DB transaction run under one
// process-wide lock (mu). Writes are rare and short (one small file plus one
// write transaction, which SQLite serializes anyway through the single-conn
// write pool), so a global lock costs nothing measurable, while it makes slug
// allocation, "check free → create file → insert row", project directory
// renames and document moves race-free without per-project lock bookkeeping
// (a move touches two projects). Reads that pair a row with its file take
// the read lock so they never see a row whose file is mid-rename.
type Service struct {
	db     *db.DB
	store  *Store
	opts   Options
	logger *slog.Logger
	now    func() time.Time
	mu     sync.RWMutex
}

// NewService returns a Service. The caller owns d and store.
func NewService(d *db.DB, store *Store, opts Options) *Service {
	s := &Service{db: d, store: store, opts: opts, logger: opts.Logger, now: opts.Now}
	if s.logger == nil {
		s.logger = slog.Default()
	}
	if s.now == nil {
		s.now = time.Now
	}
	if s.opts.MaxContentBytes <= 0 {
		s.opts.MaxContentBytes = DefaultMaxContentBytes
	}
	return s
}

// MaxContentBytes is the size limit of one document in bytes.
func (s *Service) MaxContentBytes() int64 { return s.opts.MaxContentBytes }

// sizeLimitText formats the document size limit for error messages.
func (s *Service) sizeLimitText() string {
	if n := s.opts.MaxContentBytes; n%(1<<20) == 0 {
		return fmt.Sprintf("%d MiB", n>>20)
	}
	return fmt.Sprintf("%d bytes", s.opts.MaxContentBytes)
}

// Store returns the underlying file store.
func (s *Service) Store() *Store { return s.store }

// Document is a document's metadata plus its current content.
type Document struct {
	gen.GetDocumentRow
	Content string
	// Missing: the file is not on disk (content is empty).
	Missing bool
	// Flagged: content flag rules this save matched for the first time
	// (an open flag was recorded); never part of an API answer.
	Flagged []blacklist.Match `json:"-"`
}

func hashContent(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// ---------------------------------------------------------------- validation

func cleanName(s string, maxLen int, what string) (string, error) {
	s = strings.TrimSpace(s)
	if !utf8.ValidString(s) {
		return "", invalid("%s is not valid UTF-8", what)
	}
	if strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return "", invalid("%s must not contain control characters", what)
	}
	if n := utf8.RuneCountInString(s); n > maxLen {
		return "", invalid("%s is longer than %d characters", what, maxLen)
	}
	return s, nil
}

func cleanProjectName(s string) (string, error) {
	s, err := cleanName(s, MaxProjectNameLen, "name")
	if err == nil && s == "" {
		err = invalid("name is required")
	}
	return s, err
}

func cleanTitle(s string) (string, error) {
	s, err := cleanName(s, MaxTitleLen, "title")
	if err == nil && s == "" {
		s = defaultTitle
	}
	return s, err
}

// maxFolderInput caps the raw folder input before it is slugified.
const maxFolderInput = 1024

// CleanFolder turns user input such as "API docs / v2" into a folder path
// as stored in documents.folder ("api-docs/v2"): segments are slugified and
// empty ones dropped, so "" or "/" mean the collection root. ".." is refused.
func CleanFolder(s string) (string, error) { return cleanSlugPath(s, MaxFolderDepth) }

func cleanSlugPath(s string, maxDepth int) (string, error) {
	s = strings.TrimSpace(s)
	if !utf8.ValidString(s) {
		return "", invalid("folder is not valid UTF-8")
	}
	if strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return "", invalid("folder must not contain control characters")
	}
	if len(s) > maxFolderInput {
		return "", invalid("folder is longer than %d bytes", maxFolderInput)
	}
	var parts []string
	for _, p := range strings.Split(strings.ReplaceAll(s, `\`, "/"), "/") {
		p = strings.TrimSpace(p)
		switch p {
		case "", ".":
			continue
		case "..":
			return "", invalid(`folder must not contain ".."`)
		}
		parts = append(parts, Slugify(p, "folder"))
	}
	if len(parts) > maxDepth {
		return "", invalid("folder is nested deeper than %d levels", MaxFolderDepth)
	}
	return strings.Join(parts, "/"), nil
}

func (s *Service) checkContent(c string) error {
	if int64(len(c)) > s.opts.MaxContentBytes {
		return invalid("content is larger than %s", s.sizeLimitText())
	}
	if !utf8.ValidString(c) {
		return invalid("content is not valid UTF-8")
	}
	return nil
}

// slugMatches reports whether cur is base or base with a numeric suffix
// (base-2, base-3, ...), i.e. a rename to a title with the same base slug
// can keep the current file name.
func slugMatches(cur, base string) bool {
	if cur == base {
		return true
	}
	rest, ok := strings.CutPrefix(cur, base+"-")
	if !ok || rest == "" {
		return false
	}
	_, err := strconv.Atoi(rest)
	return err == nil && rest[0] != '0'
}

func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// ---------------------------------------------------------------- projects

// allocProjectSlug returns the first free slug base, base-2, ... A slug is
// free when no project row uses it and neither notes/<slug> nor
// notes/.archive/<slug> exists. Hidden projects are never revealed: the
// caller just gets a suffixed slug. Caller holds mu.
func (s *Service) allocProjectSlug(ctx context.Context, base string) (string, error) {
	for n := 1; n < maxSuffix; n++ {
		cand := withSuffix(base, n)
		taken, err := s.db.Read.ProjectSlugTaken(ctx, cand)
		if err != nil {
			return "", fmt.Errorf("slug taken: %w", err)
		}
		if taken {
			continue
		}
		if ex, err := s.store.Exists(cand); err != nil || ex {
			if err != nil {
				return "", err
			}
			continue
		}
		if ex, err := s.store.Exists(ArchiveDir + "/" + cand); err != nil || ex {
			if err != nil {
				return "", err
			}
			continue
		}
		return cand, nil
	}
	return "", fmt.Errorf("no free slug for %q", base)
}

// CreateProject creates a project owned by ownerID and its directory.
func (s *Service) CreateProject(ctx context.Context, ownerID int64, name string) (gen.Project, error) {
	name, err := cleanProjectName(name)
	if err != nil {
		return gen.Project{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.createProjectLocked(ctx, ownerID, name)
}

func (s *Service) createProjectLocked(ctx context.Context, ownerID int64, name string) (gen.Project, error) {
	taken, err := s.db.Read.ProjectNameTaken(ctx, gen.ProjectNameTakenParams{OwnerID: ownerID, Name: name})
	if err != nil {
		return gen.Project{}, fmt.Errorf("create project: %w", err)
	}
	if taken {
		return gen.Project{}, ErrNameTaken
	}
	slug, err := s.allocProjectSlug(ctx, Slugify(name, "project"))
	if err != nil {
		return gen.Project{}, fmt.Errorf("create project: %w", err)
	}
	if err := s.store.MkdirAll(slug); err != nil {
		return gen.Project{}, fmt.Errorf("create project dir: %w", err)
	}
	c, err := s.db.Write.CreateProject(ctx, gen.CreateProjectParams{
		OwnerID: ownerID, Name: name, Slug: slug, Now: s.now().UnixMilli(),
	})
	if err != nil {
		_ = s.store.Remove(slug)
		return gen.Project{}, fmt.Errorf("create project: %w", err)
	}
	s.publish(events.Event{
		Type: events.ProjectCreated, ActorID: actorID(ctx, ownerID), ProjectID: c.ID,
		Meta: map[string]any{"name": c.Name, "owner_id": c.OwnerID},
	})
	return c, nil
}

// RenameProject renames project id; if the slug changes, its directory
// (and its archive directory) move and document paths are rewritten.
func (s *Service) RenameProject(ctx context.Context, id int64, name string) (gen.Project, error) {
	name, err := cleanProjectName(name)
	if err != nil {
		return gen.Project{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	c, err := s.db.Read.GetProject(ctx, id)
	if err != nil {
		return gen.Project{}, notFound(err)
	}
	taken, err := s.db.Read.ProjectNameTaken(ctx, gen.ProjectNameTakenParams{OwnerID: c.OwnerID, Name: name, ExcludeID: id})
	if err != nil {
		return gen.Project{}, fmt.Errorf("rename project: %w", err)
	}
	if taken {
		return gen.Project{}, ErrNameTaken
	}
	now := s.now().UnixMilli()
	base := Slugify(name, "project")
	if slugMatches(c.Slug, base) {
		if err := s.db.Write.RenameProject(ctx, gen.RenameProjectParams{Name: name, Slug: c.Slug, Now: now, ID: id}); err != nil {
			return gen.Project{}, fmt.Errorf("rename project: %w", err)
		}
		c.Name, c.UpdatedAt = name, now
		s.publishProjectRenamed(ctx, c)
		return c, nil
	}

	newSlug, err := s.allocProjectSlug(ctx, base)
	if err != nil {
		return gen.Project{}, fmt.Errorf("rename project: %w", err)
	}
	// Move directories first; undo on failure.
	type move struct{ from, to string }
	var done []move
	undo := func() {
		for i := len(done) - 1; i >= 0; i-- {
			if err := s.store.Rename(done[i].to, done[i].from); err != nil {
				s.logger.ErrorContext(ctx, "rename project: undo move failed", "from", done[i].to, "to", done[i].from, "err", err)
			}
		}
	}
	for _, m := range []move{{c.Slug, newSlug}, {ArchiveDir + "/" + c.Slug, ArchiveDir + "/" + newSlug}} {
		ex, err := s.store.Exists(m.from)
		if err != nil {
			undo()
			return gen.Project{}, err
		}
		if !ex {
			continue
		}
		if err := s.store.Rename(m.from, m.to); err != nil {
			undo()
			return gen.Project{}, fmt.Errorf("rename project dir: %w", err)
		}
		done = append(done, m)
	}
	err = s.db.WithTx(ctx, func(q gen.Querier) error {
		if err := q.RenameProject(ctx, gen.RenameProjectParams{Name: name, Slug: newSlug, Now: now, ID: id}); err != nil {
			return err
		}
		if err := q.ReplaceProjectPathPrefix(ctx, gen.ReplaceProjectPathPrefixParams{
			NewPrefix: newSlug + "/", OldPrefix: c.Slug + "/", ProjectID: id,
		}); err != nil {
			return err
		}
		if err := q.ReplaceProjectPathPrefix(ctx, gen.ReplaceProjectPathPrefixParams{
			NewPrefix: ArchiveDir + "/" + newSlug + "/", OldPrefix: ArchiveDir + "/" + c.Slug + "/", ProjectID: id,
		}); err != nil {
			return err
		}
		return retargetLinks(ctx, q, c.Slug, newSlug, true)
	})
	if err != nil {
		undo()
		return gen.Project{}, fmt.Errorf("rename project: %w", err)
	}
	s.relinkSources(ctx, newSlug, true, linkChange{
		Reason: LinkReasonRename, TargetType: "project", Name: name, From: c.Slug, To: newSlug,
	})
	c.Name, c.Slug, c.UpdatedAt = name, newSlug, now
	s.publishProjectRenamed(ctx, c)
	return c, nil
}

func (s *Service) publishProjectRenamed(ctx context.Context, c gen.Project) {
	s.publish(events.Event{
		Type: events.ProjectUpdated, ActorID: actorID(ctx, 0), ProjectID: c.ID,
		Fields: []string{"name"}, Meta: map[string]any{"name": c.Name},
	})
}

// SetProjectAppearance sets a project's icon and color (validated by the
// caller; empty = default).
func (s *Service) SetProjectAppearance(ctx context.Context, id int64, icon, color string) error {
	if err := s.db.Write.SetProjectAppearance(ctx, gen.SetProjectAppearanceParams{
		Icon: icon, Color: color, Now: s.now().UnixMilli(), ID: id,
	}); err != nil {
		return fmt.Errorf("set project appearance: %w", err)
	}
	s.publish(events.Event{
		Type: events.ProjectUpdated, ActorID: actorID(ctx, 0), ProjectID: id,
		Fields: []string{"icon", "color"},
	})
	return nil
}

// DeleteProject deletes an empty project and its (empty) directories.
func (s *Service) DeleteProject(ctx context.Context, id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	c, err := s.db.Read.GetProject(ctx, id)
	if err != nil {
		return notFound(err)
	}
	n, err := s.db.Read.CountProjectContent(ctx, id)
	if err != nil {
		return fmt.Errorf("delete project: %w", err)
	}
	if n > 0 {
		return ErrNotEmpty
	}
	// Templates don't keep a project: their files go with it (the rows
	// cascade). They are moved aside first and put back if the delete fails.
	restoreTemplates, err := s.stashProjectTemplates(c.Slug)
	if err != nil {
		return fmt.Errorf("delete project templates: %w", err)
	}
	// Empty folder and _attachments dirs may be left over; files we don't
	// track keep the project (reconcile would otherwise re-create it on next
	// start).
	s.removeEmptyDirs(c.Slug, 0)
	s.removeEmptyDirs(ArchiveDir+"/"+c.Slug, 0)
	if err := s.store.Remove(c.Slug); err != nil {
		restoreTemplates(false)
		if isNotEmpty(err) {
			return ErrNotEmpty
		}
		return fmt.Errorf("delete project dir: %w", err)
	}
	_ = s.store.Remove(ArchiveDir + "/" + c.Slug)
	if err := s.db.Write.DeleteProject(ctx, id); err != nil {
		_ = s.store.MkdirAll(c.Slug)
		restoreTemplates(false)
		return fmt.Errorf("delete project: %w", err)
	}
	restoreTemplates(true)
	s.publish(events.Event{
		Type: events.ProjectDeleted, ActorID: actorID(ctx, 0), ProjectID: id,
		Meta: map[string]any{"name": c.Name},
	})
	return nil
}

// removeEmptyDirs removes every empty directory below rel, bottom-up. It
// never removes files: a directory that still holds one stays. Caller holds mu.
func (s *Service) removeEmptyDirs(rel string, depth int) {
	if depth > MaxFolderDepth {
		return
	}
	entries, err := s.store.ReadDir(rel)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() { // symlinks report !IsDir and are left alone
			continue
		}
		child := rel + "/" + e.Name()
		s.removeEmptyDirs(child, depth+1)
		_ = s.store.Remove(child) // fails harmlessly while it still holds files
	}
}

// pruneEmptyFolders removes the folder directories above the file rel that
// became empty. It stops at the collection directory of an active note (a
// collection's directory stays while its row exists) and at the project
// directory under the archive. Caller holds mu.
func (s *Service) pruneEmptyFolders(ctx context.Context, rel string) {
	// <project>/<collection>/... and .archive/<project>/...: two slashes.
	const keep = 2
	for dir := path.Dir(rel); strings.Count(dir, "/") >= keep; dir = path.Dir(dir) {
		if err := s.store.Remove(dir); err != nil {
			if !isNotEmpty(err) {
				s.logger.WarnContext(ctx, "remove empty folder", "dir", dir, "err", err)
			}
			return
		}
	}
}

// ---------------------------------------------------------------- documents

// allocDocSlug returns the first free document slug base, base-2, ... at
// place p. keep, if non-empty, is the document's current slug there and is
// returned when it matches base. Caller holds mu.
func (s *Service) allocDocSlug(ctx context.Context, p place, base, keep string) (string, error) {
	if keep != "" && slugMatches(keep, base) {
		return keep, nil
	}
	for n := 1; n < maxSuffix; n++ {
		cand := withSuffix(base, n)
		taken, err := s.db.Read.DocumentSlugTaken(ctx, gen.DocumentSlugTakenParams{
			ProjectID: p.project.ID, CollectionKey: p.collectionKey(), Folder: p.folder, Slug: cand,
		})
		if err != nil {
			return "", fmt.Errorf("doc slug taken: %w", err)
		}
		if taken {
			continue
		}
		rel, err := DocumentRel(p.project.Slug, p.dir, cand)
		if err != nil {
			return "", err
		}
		if taken, err = s.db.Read.DocumentPathTaken(ctx, rel); err != nil {
			return "", fmt.Errorf("doc path taken: %w", err)
		}
		if taken {
			continue
		}
		ex, err := s.store.Exists(rel)
		if err != nil {
			return "", err
		}
		if !ex {
			return cand, nil
		}
	}
	return "", fmt.Errorf("no free document slug for %q", base)
}

// readContent reads a document file; a missing file yields ("", true).
func (s *Service) readContent(rel string) (string, bool, error) {
	b, err := s.store.Read(rel)
	if errors.Is(err, fs.ErrNotExist) {
		return "", true, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read %s: %w", rel, err)
	}
	return string(b), false, nil
}

// DocumentMeta returns the metadata of an active document (ErrNotFound for
// missing or archived ones). Handlers use it to find the project for rbac.
func (s *Service) DocumentMeta(ctx context.Context, id int64) (gen.GetDocumentRow, error) {
	row, err := s.db.Read.GetDocument(ctx, id)
	if err != nil {
		return row, notFound(err)
	}
	if row.ArchivedAt != nil {
		return row, ErrNotFound
	}
	return row, nil
}

// ResolvePath finds the active document a readable /docs/... link names:
// the one at (projectSlug, dir, docSlug) now, else the last one that lived
// there before a rename or move (document_paths). It returns the document's
// id and project for the caller's permission check; an invalid path is
// ErrNotFound, like an unknown one.
func (s *Service) ResolvePath(ctx context.Context, projectSlug, dir, docSlug string) (id, projectID int64, err error) {
	rel, err := DocumentRel(projectSlug, dir, docSlug)
	if err != nil {
		return 0, 0, ErrNotFound
	}
	row, err := s.db.Read.ResolveDocumentPath(ctx, rel)
	if err != nil {
		return 0, 0, notFound(err)
	}
	return row.ID, row.ProjectID, nil
}

// GetDocument returns an active document with its content.
func (s *Service) GetDocument(ctx context.Context, id int64) (Document, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.loadDocument(ctx, s.db.Read, id)
}

func (s *Service) loadDocument(ctx context.Context, q gen.Querier, id int64) (Document, error) {
	row, err := q.GetDocument(ctx, id)
	if err != nil {
		return Document{}, notFound(err)
	}
	if row.ArchivedAt != nil {
		return Document{}, ErrNotFound
	}
	content, missing, err := s.readContent(row.Path)
	if err != nil {
		return Document{}, err
	}
	return Document{GetDocumentRow: row, Content: content, Missing: missing}, nil
}

// Cursor of ListDocuments: base64url("<id>:<title>").
func encodeCursor(id int64, title string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(id, 10) + ":" + title))
}

func decodeCursor(c string) (int64, string, error) {
	b, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil {
		return 0, "", invalid("invalid cursor")
	}
	idStr, title, ok := strings.Cut(string(b), ":")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if !ok || err != nil || id <= 0 {
		return 0, "", invalid("invalid cursor")
	}
	return id, title, nil
}

// ListDocuments returns one page of a project's active documents sorted by
// title, and the cursor of the next page ("" = last page).
func (s *Service) ListDocuments(ctx context.Context, projectID int64, cursor string, limit int) ([]gen.ListProjectDocumentsRow, string, error) {
	if limit <= 0 || limit > MaxPageSize {
		limit = MaxPageSize
	}
	p := gen.ListProjectDocumentsParams{ProjectID: projectID, Lim: int64(limit) + 1}
	if cursor != "" {
		id, title, err := decodeCursor(cursor)
		if err != nil {
			return nil, "", err
		}
		p.AfterID, p.AfterTitle = id, title
	}
	rows, err := s.db.Read.ListProjectDocuments(ctx, p)
	if err != nil {
		return nil, "", fmt.Errorf("list documents: %w", err)
	}
	next := ""
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[limit-1]
		next = encodeCursor(last.ID, last.Title)
	}
	return rows, next, nil
}

// CreateInput is the input of CreateDocument.
type CreateInput struct {
	// Location: Folder is raw user input ("API docs/v2"); see CleanFolder.
	Location Location
	Title    string
	Content  string
	// Type: "" is DocTypeDocumentation.
	Type DocType
	// Quiet: mentions notify nobody (backup import).
	Quiet bool
	// FromTemplate, if not 0, is the template Content was made from: its
	// relative links resolve from the template's file, so they are rebased
	// for the new note, and attachments of another project are copied into
	// the note's project. The caller has checked read access to it.
	FromTemplate int64
	// duplicateOf, if not 0, is the note this one copies (DuplicateDocument);
	// the document.created event carries it as meta.duplicate_of.
	duplicateOf int64
}

// CreateDocument writes a new document file and its row (version 1, with a
// first version snapshot). The caller has checked write access.
func (s *Service) CreateDocument(ctx context.Context, userID int64, in CreateInput) (Document, error) {
	return s.createDocument(ctx, userID, in, "")
}

// createDocument is CreateDocument with the file name's slug base given
// (slugBase, "" = slugified title), so an imported file keeps its name.
func (s *Service) createDocument(ctx context.Context, userID int64, in CreateInput, slugBase string) (Document, error) {
	title, err := cleanTitle(in.Title)
	if err != nil {
		return Document{}, err
	}
	typ, err := docTypeOr(in.Type, DocTypeDocumentation)
	if err != nil {
		return Document{}, err
	}
	if err := s.checkContent(in.Content); err != nil {
		return Document{}, err
	}
	loc := in.Location
	if loc.Folder, err = CleanFolder(loc.Folder); err != nil {
		return Document{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	p, err := resolveLocation(ctx, s.db.Read, loc)
	if err != nil {
		return Document{}, err
	}
	if slugBase == "" {
		slugBase = Slugify(title, "untitled")
	}
	slug, err := s.allocDocSlug(ctx, p, slugBase, "")
	if err != nil {
		return Document{}, fmt.Errorf("create document: %w", err)
	}
	rel, err := DocumentRel(p.project.Slug, p.dir, slug)
	if err != nil {
		return Document{}, err
	}
	dir := path.Dir(rel)
	fromDir := dir
	var (
		fromProject         *gen.Project
		attachments, copied []string
	)
	if in.FromTemplate != 0 {
		if fromDir, fromProject, err = s.templateOrigin(ctx, in.FromTemplate); err != nil {
			return Document{}, err
		}
		if fromProject != nil {
			var linked []string
			in.Content, linked = RebaseAttachmentLinks(in.Content, TemplatesDir, p.dir)
			if fromProject.ID != p.project.ID && len(linked) > 0 {
				if attachments, copied, err = s.copyLinkedAttachments(ctx, *fromProject, p.project, linked); err != nil {
					return Document{}, fmt.Errorf("create document: %w", err)
				}
			}
		}
	}
	if in.Content, err = rewriteNoteLinks(ctx, s.db.Read, in.Content, fromDir, dir); err != nil {
		s.removeFiles(ctx, copied)
		return Document{}, fmt.Errorf("create document: %w", err)
	}
	if err := s.checkContent(in.Content); err != nil {
		s.removeFiles(ctx, copied)
		return Document{}, err
	}
	flags, err := s.checkBlacklist(title, in.Content)
	if err != nil {
		s.removeFiles(ctx, copied)
		return Document{}, err
	}
	data := []byte(in.Content)
	fi, err := s.store.WriteAtomic(rel, data)
	if err != nil {
		s.removeFiles(ctx, copied)
		return Document{}, fmt.Errorf("create document: %w", err)
	}
	hash, now, uid := hashContent(data), s.now().UnixMilli(), &userID
	var (
		id      int64
		flagged []blacklist.Match
	)
	var mentioned []int64
	err = s.db.WithRawTx(ctx, func(tx *db.Tx, q gen.Querier) error {
		mentioned = nil
		var err error
		id, err = q.CreateDocument(ctx, gen.CreateDocumentParams{
			ProjectID: p.project.ID, CollectionID: p.collectionID(), Folder: p.folder, Slug: slug, Title: title, Type: string(typ), Path: rel,
			UserID: uid, Now: now, ContentHash: hash, FileSize: fi.Size(), FileMtime: fi.ModTime().UnixNano(),
		})
		if err != nil {
			return err
		}
		if err := q.CreateDocumentVersion(ctx, gen.CreateDocumentVersionParams{
			DocumentID: id, Version: 1, Title: title, Content: in.Content, ContentHash: hash, UserID: uid, Now: now,
			ProjectID: &p.project.ID, Dir: &p.dir, Type: ptr(string(typ)),
		}); err != nil {
			return err
		}
		for _, name := range attachments {
			if err := q.CopyAttachmentToProject(ctx, gen.CopyAttachmentToProjectParams{
				ToProjectID: p.project.ID, DocumentID: &id, Now: now, FromProjectID: fromProject.ID, StoredName: name,
			}); err != nil {
				return err
			}
		}
		if mentioned, err = syncRefs(ctx, q, id, dir, in.Content, actorOf(uid, in.Quiet), now, onFlag(!s.opts.NotifyMentionOff)); err != nil {
			return err
		}
		if flagged, err = recordFlags(ctx, q, id, userID, flags, now); err != nil {
			return err
		}
		return FTSIndex(ctx, tx, id, title, in.Content)
	})
	if err != nil {
		s.removeFiles(ctx, copied)
		if rerr := s.store.Remove(rel); rerr != nil {
			s.logger.ErrorContext(ctx, "create document: remove orphan file", "path", rel, "err", rerr)
		}
		s.pruneEmptyFolders(ctx, rel)
		return Document{}, fmt.Errorf("create document: %w", err)
	}
	s.publish(events.Event{
		Type: events.DocumentCreated, ActorID: userID, ProjectID: p.project.ID, CollectionID: idOf(p.collectionID()),
		DocumentID: id, Meta: createdMeta(title, typ, in.duplicateOf),
	})
	s.publishMentions(userID, p.project.ID, id, mentioned)
	doc, err := s.loadDocument(ctx, s.db.Write, id)
	doc.Flagged = flagged
	s.recordHits(flagged...)
	return doc, err
}

// publishMentions announces the mention notifications a save created.
func (s *Service) publishMentions(actor, projectID, docID int64, users []int64) {
	if len(users) == 0 {
		return
	}
	s.publish(events.Event{
		Type: events.NotificationCreated, ActorID: actor, ProjectID: projectID, DocumentID: docID,
		UserIDs: users, Meta: map[string]any{"kind": "mention"},
	})
}

// UpdateInput is the input of UpdateDocument.
type UpdateInput struct {
	// Location is where the document goes (Folder is raw user input, see
	// CleanFolder); nil keeps the current location.
	Location *Location
	Title    string
	Content  string
	// Type: "" keeps the current type.
	Type DocType
	// Autosave: snapshot a version only if the newest one is older than
	// Options.VersionInterval (explicit saves always snapshot changed content).
	Autosave bool
	// From is where Content was written (its relative attachment links
	// resolve from there); nil means the document's current location.
	// RestoreVersion sets it to the version's project and dir.
	From *Origin
	// Quiet: mentions and subscriptions notify nobody (backup import).
	Quiet bool
	// versionID is the version RestoreVersion brings back (events meta).
	versionID int64
}

// UpdateDocument saves a document if it is still at expectedVersion
// (otherwise *ConflictError). A title change renames the file, a project
// change moves it. A folder or project change also rebases the content's
// relative attachment links, and a project change copies the linked
// attachments into the new project (see RebaseAttachmentLinks), so the
// returned content can differ from in.Content. "Change" is measured from
// in.From when set, else from the document's current location. The caller has checked write
// access to both projects.
func (s *Service) UpdateDocument(ctx context.Context, userID, id, expectedVersion int64, in UpdateInput) (Document, error) {
	title, err := cleanTitle(in.Title)
	if err != nil {
		return Document{}, err
	}
	if _, err := docTypeOr(in.Type, DocTypeDocumentation); err != nil {
		return Document{}, err
	}
	if err := s.checkContent(in.Content); err != nil {
		return Document{}, err
	}
	var target *Location
	if in.Location != nil {
		loc := *in.Location
		if loc.Folder, err = CleanFolder(loc.Folder); err != nil {
			return Document{}, err
		}
		target = &loc
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	cur, err := s.loadDocument(ctx, s.db.Read, id)
	if err != nil {
		return Document{}, err
	}
	if cur.Version != expectedVersion {
		return Document{}, &ConflictError{Current: cur}
	}
	typ := in.Type
	if typ == "" {
		typ = DocType(cur.Type)
	}
	if target == nil {
		target = &Location{ProjectID: cur.ProjectID, CollectionID: cur.CollectionID, Folder: cur.Folder}
	}
	p, err := resolveLocation(ctx, s.db.Read, *target)
	if err != nil {
		return Document{}, err
	}
	from := Origin{ProjectID: cur.ProjectID, Dir: cur.Dir}
	if in.From != nil {
		from = *in.From
	}
	// Content written for another directory gets its relative attachment
	// links rebased (by depth); for another project, the linked files are
	// copied along below (the originals stay: other documents may link to them).
	var linked []string
	if p.dir != from.Dir || p.project.ID != from.ProjectID {
		in.Content, linked = RebaseAttachmentLinks(in.Content, from.Dir, p.dir)
	}
	// Note links: rebased like attachment links, and healed when they point
	// at a path a note has left.
	toDir, err := DirRel(p.project.Slug, p.dir)
	if err != nil {
		return Document{}, err
	}
	fromDir := toDir
	if from.ProjectID == cur.ProjectID {
		fromDir, err = DirRel(strings.SplitN(cur.Path, "/", 2)[0], from.Dir)
	} else if fc, ferr := s.db.Read.GetProject(ctx, from.ProjectID); ferr == nil {
		fromDir, err = DirRel(fc.Slug, from.Dir)
	} else if !errors.Is(ferr, sql.ErrNoRows) {
		err = ferr
	}
	if err != nil {
		return Document{}, fmt.Errorf("update document: %w", err)
	}
	if in.Content, err = rewriteNoteLinks(ctx, s.db.Read, in.Content, fromDir, toDir); err != nil {
		return Document{}, fmt.Errorf("update document: %w", err)
	}
	if err := s.checkContent(in.Content); err != nil {
		return Document{}, err
	}
	data := []byte(in.Content)
	hash := hashContent(data)
	sameLocation := p.project.ID == cur.ProjectID && sameID(p.collectionID(), cur.CollectionID) && p.folder == cur.Folder
	if title == cur.Title && string(typ) == cur.Type && sameLocation && hash == cur.ContentHash && !cur.Missing {
		// Nothing to save; keep the version. An explicit save still records a
		// snapshot if autosaves skipped this content (snapshotVersion dedups).
		if !in.Autosave {
			err := s.db.WithTx(ctx, func(q gen.Querier) error {
				if err := s.snapshotVersion(ctx, q, id, cur.Version, cur.Title, cur.Content, hash, &userID, s.now().UnixMilli(), false,
					Origin{ProjectID: cur.ProjectID, Dir: cur.Dir}, typ, cur.ExternalEditAt); err != nil {
					return err
				}
				if cur.ExternalEditAt != nil { // saved from the app now: the version above marks the outside edit
					return q.ClearDocumentExternalEdit(ctx, id)
				}
				return nil
			})
			if err != nil {
				return Document{}, fmt.Errorf("update document: snapshot: %w", err)
			}
			cur.ExternalEditAt = nil
		}
		return cur, nil
	}

	// The blacklist judges changed text only: a move or a type change of
	// text saved before a rule existed goes through.
	var flags []blacklist.Match
	if hash != cur.ContentHash || title != cur.Title {
		if flags, err = s.checkBlacklist(title, in.Content); err != nil {
			return Document{}, err
		}
	}
	keep := ""
	if sameLocation {
		keep = cur.Slug
	}
	slug, err := s.allocDocSlug(ctx, p, Slugify(title, "untitled"), keep)
	if err != nil {
		return Document{}, fmt.Errorf("update document: %w", err)
	}
	rel, err := DocumentRel(p.project.Slug, p.dir, slug)
	if err != nil {
		return Document{}, err
	}
	moved := rel != cur.Path

	var attachments, copied []string
	if p.project.ID != from.ProjectID && len(linked) > 0 {
		oldCat, err := s.db.Read.GetProject(ctx, from.ProjectID)
		switch {
		case errors.Is(err, sql.ErrNoRows) && in.From != nil:
			// The version's project was deleted (it held no attachments then).
		case err != nil:
			return Document{}, fmt.Errorf("update document: %w", err)
		default:
			if attachments, copied, err = s.copyLinkedAttachments(ctx, oldCat, p.project, linked); err != nil {
				return Document{}, fmt.Errorf("update document: %w", err)
			}
		}
	}

	// Write the file first, then the row; undo the file on DB failure.
	fi, err := s.store.WriteAtomic(rel, data)
	if err != nil {
		s.removeFiles(ctx, copied)
		return Document{}, fmt.Errorf("update document: %w", err)
	}
	restore := func() {
		s.removeFiles(ctx, copied)
		var rerr error
		switch {
		case moved:
			rerr = s.store.Remove(rel) // the old file is untouched
			if rerr == nil {
				s.pruneEmptyFolders(ctx, rel)
			}
		case cur.Missing:
			rerr = s.store.Remove(rel)
		default:
			_, rerr = s.store.WriteAtomic(rel, []byte(cur.Content))
		}
		if rerr != nil {
			s.logger.ErrorContext(ctx, "update document: restore file failed", "path", rel, "err", rerr)
		}
	}

	now, uid := s.now().UnixMilli(), &userID
	newVersion := cur.Version + 1
	var (
		flagged           []blacklist.Match
		mentioned         []int64
		followersNotified bool
	)
	err = s.db.WithRawTx(ctx, func(tx *db.Tx, q gen.Querier) error {
		mentioned, followersNotified = nil, false
		n, err := q.UpdateDocument(ctx, gen.UpdateDocumentParams{
			ProjectID: p.project.ID, CollectionID: p.collectionID(), Folder: p.folder, Slug: slug, Title: title, Type: string(typ), Path: rel,
			UserID: uid, Now: now,
			ContentHash: hash, FileSize: fi.Size(), FileMtime: fi.ModTime().UnixNano(),
			ID: id, ExpectedVersion: expectedVersion,
		})
		if err != nil {
			return err
		}
		if n != 1 {
			return errStaleRow
		}
		for _, name := range attachments {
			if err := q.CopyAttachmentToProject(ctx, gen.CopyAttachmentToProjectParams{
				ToProjectID: p.project.ID, DocumentID: &id, Now: now, FromProjectID: from.ProjectID, StoredName: name,
			}); err != nil {
				return err
			}
		}
		if err := FTSIndex(ctx, tx, id, title, in.Content); err != nil {
			return err
		}
		if mentioned, err = syncRefs(ctx, q, id, toDir, in.Content, actorOf(uid, in.Quiet), now, onFlag(!s.opts.NotifyMentionOff)); err != nil {
			return err
		}
		if actor := actorOf(uid, in.Quiet); actor != nil && (hash != cur.ContentHash || title != cur.Title) {
			if err := notifySubscribers(ctx, q, id, actor, now, onFlag(!s.opts.NotifyChangeOff)); err != nil {
				return err
			}
			followersNotified = true
		}
		if moved {
			if err := retargetLinks(ctx, q, cur.Path, rel, false); err != nil {
				return err
			}
		}
		if flagged, err = recordFlags(ctx, q, id, userID, flags, now); err != nil {
			return err
		}
		return s.snapshotVersion(ctx, q, id, newVersion, title, in.Content, hash, uid, now, in.Autosave, p.origin(), typ, cur.ExternalEditAt)
	})
	if err != nil {
		restore()
		if errors.Is(err, errStaleRow) {
			if latest, lerr := s.loadDocument(ctx, s.db.Write, id); lerr == nil {
				return Document{}, &ConflictError{Current: latest}
			}
			return Document{}, ErrNotFound
		}
		return Document{}, fmt.Errorf("update document: %w", err)
	}
	if moved {
		if !cur.Missing {
			if err := s.store.Remove(cur.Path); err != nil {
				s.logger.WarnContext(ctx, "update document: remove old file", "path", cur.Path, "err", err)
			}
		}
		s.pruneEmptyFolders(ctx, cur.Path)
		reason := LinkReasonMove
		if path.Dir(cur.Path) == path.Dir(rel) {
			reason = LinkReasonRename
		}
		s.relinkSources(ctx, rel, false, linkChange{
			Actor: userID, Reason: reason, TargetType: "document", Name: title, From: cur.Path, To: rel,
		})
	}
	s.publishSaved(cur, userID, p, in, savedState{title: title, typ: typ, hash: hash, id: id}, sameLocation, followersNotified)
	s.publishMentions(userID, p.project.ID, id, mentioned)
	doc, err := s.savedDocument(ctx, cur, userID, p, savedState{
		id: id, slug: slug, title: title, typ: typ, rel: rel, content: in.Content, hash: hash,
		version: newVersion, now: now, fi: fi,
	})
	doc.Flagged = flagged
	s.recordHits(flagged...)
	return doc, err
}

// publishSaved announces a committed UpdateDocument: document.moved when
// the location changed (Fields include "location"), else document.updated.
func (s *Service) publishSaved(cur Document, userID int64, p place, in UpdateInput, w savedState, sameLocation, followersNotified bool) {
	var fields []string
	if w.title != cur.Title {
		fields = append(fields, "title")
	}
	if w.hash != cur.ContentHash || cur.Missing {
		fields = append(fields, "content")
	}
	if string(w.typ) != cur.Type {
		fields = append(fields, "type")
	}
	meta := map[string]any{"title": w.title}
	if followersNotified {
		meta["followers_notified"] = true
	}
	if in.versionID != 0 {
		meta["version_id"] = in.versionID
	}
	e := events.Event{
		Type: events.DocumentUpdated, ActorID: userID, ProjectID: p.project.ID, CollectionID: idOf(p.collectionID()),
		DocumentID: w.id, Fields: fields, Meta: meta,
	}
	if !sameLocation {
		e.Type = events.DocumentMoved
		e.Fields = append(e.Fields, "location")
		e.PrevProjectID, e.PrevCollectionID = cur.ProjectID, idOf(cur.CollectionID)
		meta["folder"], meta["prev_folder"] = p.folder, cur.Folder
	}
	s.publish(e)
}

// savedState is what UpdateDocument wrote, for savedDocument.
type savedState struct {
	id, version, now                int64
	slug, title, rel, content, hash string
	typ                             DocType
	fi                              fs.FileInfo
}

// savedDocument answers a successful save without reading the row back: every
// field the UPDATE set is known, the rest carries over from cur (created_by,
// created_at, collection name from p). Only when another user saved last is
// their username read. If that lookup fails, the row is read as a fallback.
// Document rows are not reloaded per save, so a save costs one row read (cur).
func (s *Service) savedDocument(ctx context.Context, cur Document, userID int64, p place, w savedState) (Document, error) {
	updater := cur.UpdatedByUsername
	if cur.UpdatedBy == nil || *cur.UpdatedBy != userID {
		u, err := s.db.Read.GetUserByID(ctx, userID)
		if err != nil {
			return s.loadDocument(ctx, s.db.Write, w.id)
		}
		updater = u.Username
	}
	uid := userID
	collectionName := ""
	if p.collection != nil {
		collectionName = p.collection.Name
	}
	return Document{
		GetDocumentRow: gen.GetDocumentRow{
			ID: w.id, ProjectID: p.project.ID, Slug: w.slug, Title: w.title, Path: w.rel,
			CreatedBy: cur.CreatedBy, UpdatedBy: &uid, CreatedAt: cur.CreatedAt, UpdatedAt: w.now,
			ContentHash: w.hash, Version: w.version, FileSize: w.fi.Size(), FileMtime: w.fi.ModTime().UnixNano(),
			Folder: p.folder, CollectionID: p.collectionID(), Type: string(w.typ), Dir: p.dir,
			CollectionName: collectionName, CreatedByUsername: cur.CreatedByUsername, UpdatedByUsername: updater,
		},
		Content: w.content,
	}, nil
}

// actorOf is who notifications of a save come from (nil: nobody is notified).
func actorOf(uid *int64, quiet bool) *int64 {
	if quiet {
		return nil
	}
	return uid
}

// MoveDocument moves a document at expectedVersion (otherwise *ConflictError)
// to loc (another project, collection and/or folder), keeping its title and
// content (apart from the rebased links, see UpdateDocument). A move alone is
// not a content edit, so the version snapshot follows the autosave rule.
// loc.Folder is raw user input (see CleanFolder). A document whose file is
// missing can't be moved. The caller has checked write access to both projects.
func (s *Service) MoveDocument(ctx context.Context, userID, id, expectedVersion int64, loc Location) (Document, error) {
	cur, err := s.GetDocument(ctx, id)
	if err != nil {
		return Document{}, err
	}
	if cur.Version != expectedVersion {
		return Document{}, &ConflictError{Current: cur}
	}
	if cur.Missing {
		return Document{}, invalid("the document's file is missing")
	}
	// UpdateDocument re-checks the version under the write lock, so a save
	// between here and there is a conflict, never a lost edit.
	return s.UpdateDocument(ctx, userID, id, expectedVersion, UpdateInput{
		Location: &loc, Title: cur.Title, Content: cur.Content, Autosave: true,
	})
}

var errStaleRow = errors.New("document row changed concurrently")

// snapshotVersion records a document_versions row per AGENTS.md: skip if the
// content equals the newest version; on autosave also skip if the newest
// version is younger than VersionInterval. Then prune to MaxVersionsPerDoc.
// at is where content was written, so a restore can rebase its links; typ
// is the note's type then. external is the note's external_edit_at before
// this save: the first save after an edit outside bedocu always records a
// version (autosave interval ignored), marked with it, so version history
// can show where the outside edit lies.
func (s *Service) snapshotVersion(ctx context.Context, q gen.Querier, docID, version int64, title, content, hash string, uid *int64, now int64, autosave bool, at Origin, typ DocType, external *int64) error {
	last, err := q.LatestDocumentVersion(ctx, docID)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return err
	default:
		if last.ContentHash == hash {
			return nil
		}
		if autosave && external == nil && now-last.CreatedAt < s.opts.VersionInterval.Milliseconds() {
			return nil
		}
	}
	if err := q.CreateDocumentVersion(ctx, gen.CreateDocumentVersionParams{
		DocumentID: docID, Version: version, Title: title, Content: content, ContentHash: hash, UserID: uid, Now: now,
		ProjectID: &at.ProjectID, Dir: &at.Dir, Type: ptr(string(typ)), ExternalEditAt: external,
	}); err != nil {
		return err
	}
	if s.opts.MaxVersionsPerDoc > 0 {
		if _, err := q.PruneDocumentVersions(ctx, gen.PruneDocumentVersionsParams{
			DocumentID: docID, Keep: int64(s.opts.MaxVersionsPerDoc),
		}); err != nil {
			return err
		}
	}
	return nil
}

// ArchiveDocument moves an active document to
// notes/.archive/<project>/[<dir>/]<doc>.md and sets archived_at (the
// collection and folder stay in the row, so a restore puts it back). The caller has checked write access.
func (s *Service) ArchiveDocument(ctx context.Context, userID, id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	row, err := s.db.Read.GetDocument(ctx, id)
	if err != nil {
		return notFound(err)
	}
	if row.ArchivedAt != nil {
		return ErrNotFound
	}
	cat, err := s.db.Read.GetProject(ctx, row.ProjectID)
	if err != nil {
		return fmt.Errorf("archive document: %w", err)
	}
	// Free archive path: .archive/<project>/<dir>/<slug>.md, -2, -3, ... if taken.
	var dest string
	for n := 1; ; n++ {
		if n >= maxSuffix {
			return fmt.Errorf("archive document: no free archive path for %q", row.Slug)
		}
		cand, err := ArchiveRel(cat.Slug, row.Dir, withSuffix(row.Slug, n))
		if err != nil {
			return err
		}
		taken, err := s.db.Read.DocumentPathTaken(ctx, cand)
		if err != nil {
			return fmt.Errorf("archive document: %w", err)
		}
		if taken {
			continue
		}
		ex, err := s.store.Exists(cand)
		if err != nil {
			return err
		}
		if !ex {
			dest = cand
			break
		}
	}

	ex, err := s.store.Exists(row.Path)
	if err != nil {
		return err
	}
	if ex {
		if err := s.store.Rename(row.Path, dest); err != nil {
			return fmt.Errorf("archive document: %w", err)
		}
	}
	// Archived documents leave the search index and their public links stop
	// working (revoked, so a restore does not re-publish them).
	now := s.now().UnixMilli()
	err = s.db.WithRawTx(ctx, func(tx *db.Tx, q gen.Querier) error {
		n, err := q.ArchiveDocument(ctx, gen.ArchiveDocumentParams{
			Path: dest, Now: now, UserID: &userID, ID: id,
		})
		if err == nil && n != 1 {
			err = errStaleRow
		}
		if err != nil {
			return err
		}
		if _, err := q.RevokeAllDocumentShares(ctx, gen.RevokeAllDocumentSharesParams{Now: now, DocumentID: id}); err != nil {
			return err
		}
		return FTSRemove(ctx, tx, id)
	})
	if err != nil {
		if ex {
			if rerr := s.store.Rename(dest, row.Path); rerr != nil {
				s.logger.ErrorContext(ctx, "archive document: undo move failed", "from", dest, "to", row.Path, "err", rerr)
			}
		}
		return fmt.Errorf("archive document: %w", err)
	}
	s.pruneEmptyFolders(ctx, row.Path)
	s.publish(events.Event{
		Type: events.DocumentArchived, ActorID: userID, ProjectID: row.ProjectID, CollectionID: idOf(row.CollectionID),
		DocumentID: id, Meta: map[string]any{"title": row.Title},
	})
	return nil
}
