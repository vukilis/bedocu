package notes

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"

	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/events"
)

// Templates (v2.3.0, migration 00019): note templates. The body is a plain
// Markdown file, notes/_templates/<slug>.md for a workspace template
// (project_id NULL) or notes/<project>/_templates/<slug>.md for a project
// template; the metadata (name, type, authors) lives in the templates table.
// The notes reconcile skips _-prefixed directories; ReconcileTemplates
// adopts untracked files there. Who may use or manage a template is checked
// by the caller (rbac): workspace templates are managed by admins, project
// templates by anyone with write access to the project.

// TemplatesDir is the directory of template files, at the notes root
// (workspace templates) and in each project directory.
const TemplatesDir = "_templates"

// MaxTemplateNameLen is the longest template name, in runes.
const MaxTemplateNameLen = MaxTitleLen

// ErrTemplateNameTaken: the scope (the workspace or the project) already has
// a template with this name (case-insensitive).
var ErrTemplateNameTaken = errors.New("template name taken")

// TemplateRow is a template's metadata with its project and authors.
type TemplateRow = gen.GetTemplateRow

// Template is a template's metadata plus its content.
type Template struct {
	TemplateRow
	Content string
	// Missing: the file is not on disk (content is empty).
	Missing bool
}

// TemplateInput creates a template.
type TemplateInput struct {
	ProjectID int64 // 0 = workspace template
	Name      string
	Type      DocType // "" = documentation
	Content   string
	// AttachmentsFrom, if not 0 and not ProjectID, is a project the content's
	// attachment links ("../_attachments/<name>") were uploaded into: the
	// linked files and rows are copied into ProjectID (the originals stay).
	// Ignored for a workspace template. The caller has checked read access.
	AttachmentsFrom int64
}

// TemplatePatch changes a template; nil fields are kept.
type TemplatePatch struct {
	Name    *string
	Type    *DocType
	Content *string
	// Scope moves the template: 0 = the workspace, else that project. The
	// caller checks manage rights on both scopes.
	Scope *int64
}

// TemplateRel is the path of a template file relative to the notes root;
// projectSlug "" is the workspace.
func TemplateRel(projectSlug, slug string) (string, error) {
	if !ValidSlug(slug) || (projectSlug != "" && !ValidSlug(projectSlug)) {
		return "", fmt.Errorf("%w: template %q/%q", ErrUnsafePath, projectSlug, slug)
	}
	if projectSlug == "" {
		return TemplatesDir + "/" + slug + fileExt, nil
	}
	return projectSlug + "/" + TemplatesDir + "/" + slug + fileExt, nil
}

func templatesDirRel(projectSlug string) string {
	if projectSlug == "" {
		return TemplatesDir
	}
	return projectSlug + "/" + TemplatesDir
}

func cleanTemplateName(s string) (string, error) {
	s, err := cleanName(s, MaxTemplateNameLen, "name")
	if err == nil && s == "" {
		err = invalid("name is required")
	}
	return s, err
}

func userPtr(uid int64) *int64 {
	if uid <= 0 {
		return nil
	}
	return &uid
}

func scopeOf(projectID *int64) int64 {
	if projectID == nil {
		return 0
	}
	return *projectID
}

// ListTemplates returns the workspace templates and the templates of the
// projects the user can read (admin: all), workspace ones first.
// onlyProject > 0 narrows it to that project's templates (the caller checks
// read access); withWorkspace false leaves the workspace ones out.
func (s *Service) ListTemplates(ctx context.Context, userID int64, isAdmin bool, onlyProject int64, withWorkspace bool) ([]TemplateRow, error) {
	rows, err := s.db.Read.ListTemplates(ctx, gen.ListTemplatesParams{
		WithWorkspace: boolInt(withWorkspace), OnlyProject: onlyProject, UserID: userID, IsAdmin: boolInt(isAdmin),
	})
	if err != nil {
		return nil, fmt.Errorf("list templates: %w", err)
	}
	out := make([]TemplateRow, len(rows))
	for i, r := range rows {
		out[i] = TemplateRow(r)
	}
	return out, nil
}

// TemplateMeta returns template id without its content.
func (s *Service) TemplateMeta(ctx context.Context, id int64) (TemplateRow, error) {
	t, err := s.db.Read.GetTemplate(ctx, id)
	if err != nil {
		return TemplateRow{}, notFound(err)
	}
	return t, nil
}

// GetTemplate returns template id with its content.
func (s *Service) GetTemplate(ctx context.Context, id int64) (Template, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.loadTemplate(ctx, id)
}

// loadTemplate reads template id and its file. Caller holds mu.
func (s *Service) loadTemplate(ctx context.Context, id int64) (Template, error) {
	row, err := s.TemplateMeta(ctx, id)
	if err != nil {
		return Template{}, err
	}
	rel, err := TemplateRel(row.ProjectSlug, row.Slug)
	if err != nil {
		return Template{}, err
	}
	b, err := s.store.Read(rel)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return Template{TemplateRow: row, Missing: true}, nil
	case err != nil:
		return Template{}, fmt.Errorf("read template: %w", err)
	}
	return Template{TemplateRow: row, Content: string(b)}, nil
}

// allocTemplateSlug returns the first free slug base, base-2, ... in the
// scope (projectID 0 = workspace, whose files are under projectSlug ""). keep,
// if non-empty, is the template's current slug and is returned when it comes
// up. Caller holds mu.
func (s *Service) allocTemplateSlug(ctx context.Context, projectID int64, projectSlug, base, keep string) (string, error) {
	for n := 1; n < maxSuffix; n++ {
		cand := withSuffix(base, n)
		if cand == keep {
			return cand, nil
		}
		taken, err := s.db.Read.TemplateSlugTaken(ctx, gen.TemplateSlugTakenParams{ProjectID: projectID, Slug: cand})
		if err != nil {
			return "", fmt.Errorf("template slug taken: %w", err)
		}
		if taken {
			continue
		}
		rel, err := TemplateRel(projectSlug, cand)
		if err != nil {
			return "", err
		}
		ex, err := s.store.Exists(rel)
		if err != nil {
			return "", err
		}
		if !ex {
			return cand, nil
		}
	}
	return "", fmt.Errorf("no free template slug for %q", base)
}

func (s *Service) templateNameTaken(ctx context.Context, projectID int64, name string, excludeID int64) error {
	taken, err := s.db.Read.TemplateNameTaken(ctx, gen.TemplateNameTakenParams{ProjectID: projectID, Name: name, ExcludeID: excludeID})
	if err != nil {
		return fmt.Errorf("template name taken: %w", err)
	}
	if taken {
		return ErrTemplateNameTaken
	}
	return nil
}

// CreateTemplate creates a template and its file. The slug comes from the
// name and gets a silent suffix if taken. Errors: *InvalidError,
// ErrInvalidType, ErrNotFound (project), ErrTemplateNameTaken.
func (s *Service) CreateTemplate(ctx context.Context, uid int64, in TemplateInput) (Template, error) {
	name, err := cleanTemplateName(in.Name)
	if err != nil {
		return Template{}, err
	}
	typ, err := docTypeOr(in.Type, DocTypeDocumentation)
	if err != nil {
		return Template{}, err
	}
	if err := s.checkContent(in.Content); err != nil {
		return Template{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var attachments, copied []string
	var from gen.Project
	if in.AttachmentsFrom != 0 && in.ProjectID != 0 && in.AttachmentsFrom != in.ProjectID {
		if _, names := RebaseAttachmentLinks(in.Content, TemplatesDir, TemplatesDir); len(names) > 0 {
			if from, err = s.db.Read.GetProject(ctx, in.AttachmentsFrom); err != nil {
				return Template{}, notFound(err)
			}
			to, err := s.db.Read.GetProject(ctx, in.ProjectID)
			if err != nil {
				return Template{}, notFound(err)
			}
			if attachments, copied, err = s.copyLinkedAttachments(ctx, from, to, names); err != nil {
				return Template{}, fmt.Errorf("create template: %w", err)
			}
		}
	}
	id, err := s.insertTemplate(ctx, uid, in.ProjectID, "", name, typ, []byte(in.Content), 0)
	if err != nil {
		s.removeFiles(ctx, copied)
		return Template{}, err
	}
	if len(attachments) > 0 {
		now := s.now().UnixMilli()
		err := s.db.WithTx(ctx, func(q gen.Querier) error {
			for _, n := range attachments {
				if err := q.CopyAttachmentToProject(ctx, gen.CopyAttachmentToProjectParams{
					ToProjectID: in.ProjectID, Now: now, FromProjectID: from.ID, StoredName: n,
				}); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			s.removeFiles(ctx, copied)
			s.dropTemplate(ctx, id)
			return Template{}, fmt.Errorf("create template: %w", err)
		}
	}
	s.publishTemplate(events.TemplateCreated, uid, in.ProjectID, id, name, nil)
	return s.loadTemplate(ctx, id)
}

// dropTemplate removes a just-created template (row and file) after a later
// step of its creation failed. Best effort: failures are logged.
func (s *Service) dropTemplate(ctx context.Context, id int64) {
	t, err := s.TemplateMeta(ctx, id)
	if err == nil {
		if rel, rerr := TemplateRel(t.ProjectSlug, t.Slug); rerr == nil {
			s.removeFiles(ctx, []string{rel})
		}
	}
	if err := s.db.Write.DeleteTemplate(ctx, id); err != nil {
		s.logger.ErrorContext(ctx, "create template: drop row", "id", id, "err", err)
	}
}

// insertTemplate writes a template file and its row in project projectID
// (0 = workspace). slug "" allocates one from the name. createdAt 0 = now.
// Caller holds mu and has cleaned name and type.
func (s *Service) insertTemplate(ctx context.Context, uid, projectID int64, slug, name string, typ DocType, content []byte, createdAt int64) (int64, error) {
	projSlug := ""
	var pid *int64
	if projectID != 0 {
		p, err := s.db.Read.GetProject(ctx, projectID)
		if err != nil {
			return 0, notFound(err)
		}
		projSlug, pid = p.Slug, &p.ID
	}
	if err := s.templateNameTaken(ctx, projectID, name, 0); err != nil {
		return 0, err
	}
	writeFile := slug == ""
	if writeFile {
		var err error
		if slug, err = s.allocTemplateSlug(ctx, projectID, projSlug, Slugify(name, "template"), ""); err != nil {
			return 0, err
		}
	}
	rel, err := TemplateRel(projSlug, slug)
	if err != nil {
		return 0, err
	}
	if writeFile {
		if _, err := s.store.WriteAtomic(rel, content); err != nil {
			return 0, err
		}
	}
	now := s.now().UnixMilli()
	if createdAt == 0 {
		createdAt = now
	}
	id, err := s.db.Write.CreateTemplate(ctx, gen.CreateTemplateParams{
		ProjectID: pid, Slug: slug, Name: name, Type: string(typ), UserID: userPtr(uid), Now: createdAt,
	})
	if err != nil {
		if writeFile {
			_ = s.store.Remove(rel)
		}
		return 0, fmt.Errorf("create template: %w", err)
	}
	return id, nil
}

// UpdateTemplate changes template id. A new name whose slug differs renames
// the file; a new scope (Patch.Scope) moves it to the other _templates
// directory (the slug gets a silent suffix if taken there), rebases its
// note links and copies its linked attachments into the target project (the
// originals stay). It returns the template before and after the change.
// Errors: ErrNotFound (template or target project), *InvalidError,
// ErrInvalidType, ErrTemplateNameTaken.
func (s *Service) UpdateTemplate(ctx context.Context, uid, id int64, p TemplatePatch) (before TemplateRow, after Template, err error) {
	var name string
	if p.Name != nil {
		if name, err = cleanTemplateName(*p.Name); err != nil {
			return before, after, err
		}
	}
	var typ DocType
	if p.Type != nil {
		if typ, err = ParseDocType(string(*p.Type)); err != nil {
			return before, after, err
		}
	}
	if p.Content != nil {
		if err := s.checkContent(*p.Content); err != nil {
			return before, after, err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	before, err = s.TemplateMeta(ctx, id)
	if err != nil {
		return before, after, err
	}
	if p.Name == nil {
		name = before.Name
	}
	if p.Type == nil {
		typ = DocType(before.Type)
	}
	scope := scopeOf(before.ProjectID)
	target, targetSlug := scope, before.ProjectSlug
	var targetProject gen.Project
	if p.Scope != nil && *p.Scope != scope {
		target = *p.Scope
		targetSlug = ""
		if target != 0 {
			if targetProject, err = s.db.Read.GetProject(ctx, target); err != nil {
				return before, after, notFound(err)
			}
			targetSlug = targetProject.Slug
		}
	}
	moved := target != scope
	slug := before.Slug
	if name != before.Name || moved {
		if err := s.templateNameTaken(ctx, target, name, id); err != nil {
			return before, after, err
		}
		base := Slugify(name, "template")
		switch {
		case moved:
			if slug, err = s.allocTemplateSlug(ctx, target, targetSlug, base, ""); err != nil {
				return before, after, err
			}
		case !slugMatches(slug, base):
			if slug, err = s.allocTemplateSlug(ctx, scope, before.ProjectSlug, base, slug); err != nil {
				return before, after, err
			}
		}
	}
	oldRel, err := TemplateRel(before.ProjectSlug, before.Slug)
	if err != nil {
		return before, after, err
	}
	newRel, err := TemplateRel(targetSlug, slug)
	if err != nil {
		return before, after, err
	}
	prev, rerr := s.store.Read(oldRel)
	if rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
		return before, after, fmt.Errorf("read template: %w", rerr)
	}
	content := prev
	if p.Content != nil {
		content = []byte(*p.Content)
	}

	// A move rebases the note links for the other directory and takes the
	// linked attachments along to the other project.
	var attachments, copied []string
	if moved {
		text, err := rewriteNoteLinks(ctx, s.db.Read, string(content), templatesDirRel(before.ProjectSlug), templatesDirRel(targetSlug))
		if err != nil {
			return before, after, fmt.Errorf("update template: %w", err)
		}
		if err := s.checkContent(text); err != nil {
			return before, after, err
		}
		content = []byte(text)
		if scope != 0 && target != 0 {
			if _, names := RebaseAttachmentLinks(text, TemplatesDir, TemplatesDir); len(names) > 0 {
				from, err := s.db.Read.GetProject(ctx, scope)
				if err != nil {
					return before, after, fmt.Errorf("update template: %w", err)
				}
				if attachments, copied, err = s.copyLinkedAttachments(ctx, from, targetProject, names); err != nil {
					return before, after, fmt.Errorf("update template: %w", err)
				}
			}
		}
	}

	wrote := p.Content != nil || newRel != oldRel
	if wrote {
		if _, err := s.store.WriteAtomic(newRel, content); err != nil {
			s.removeFiles(ctx, copied)
			return before, after, err
		}
	}
	now := s.now().UnixMilli()
	var pid *int64
	if target != 0 {
		pid = &target
	}
	err = s.db.WithTx(ctx, func(q gen.Querier) error {
		if err := q.UpdateTemplate(ctx, gen.UpdateTemplateParams{
			ID: id, ProjectID: pid, Slug: slug, Name: name, Type: string(typ), UserID: userPtr(uid), Now: now,
		}); err != nil {
			return err
		}
		for _, n := range attachments {
			if err := q.CopyAttachmentToProject(ctx, gen.CopyAttachmentToProjectParams{
				ToProjectID: target, Now: now, FromProjectID: scope, StoredName: n,
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		s.removeFiles(ctx, copied)
		switch {
		case !wrote:
		case newRel != oldRel:
			_ = s.store.Remove(newRel)
		case rerr == nil:
			_, _ = s.store.WriteAtomic(oldRel, prev)
		}
		return before, after, fmt.Errorf("update template: %w", err)
	}
	if newRel != oldRel {
		if err := s.store.Remove(oldRel); err != nil && !errors.Is(err, fs.ErrNotExist) {
			s.logger.WarnContext(ctx, "remove moved template file", "path", oldRel, "err", err)
		}
	}
	var fields []string
	if name != before.Name {
		fields = append(fields, "name")
	}
	if string(typ) != before.Type {
		fields = append(fields, "type")
	}
	if p.Content != nil {
		fields = append(fields, "content")
	}
	if moved {
		fields = append(fields, "scope")
	}
	e := events.Event{
		Type: events.TemplateUpdated, ActorID: uid, ProjectID: target, Fields: fields,
		Meta: map[string]any{"template_id": id, "name": name},
	}
	if moved {
		e.PrevProjectID = scope // 0 = it was a workspace template
	}
	s.publish(e)
	after, err = s.loadTemplate(ctx, id)
	return before, after, err
}

// templateOrigin returns the directory (relative to the notes root) a
// template's links are written from and its project (nil = workspace).
// Caller holds mu.
func (s *Service) templateOrigin(ctx context.Context, id int64) (noteDir string, project *gen.Project, err error) {
	t, err := s.TemplateMeta(ctx, id)
	if err != nil {
		return "", nil, err
	}
	if t.ProjectID == nil {
		return templatesDirRel(""), nil, nil
	}
	p, err := s.db.Read.GetProject(ctx, *t.ProjectID)
	if err != nil {
		return "", nil, notFound(err)
	}
	return templatesDirRel(p.Slug), &p, nil
}

// DeleteTemplate deletes template id and its file and returns what it was.
func (s *Service) DeleteTemplate(ctx context.Context, id int64) (TemplateRow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.TemplateMeta(ctx, id)
	if err != nil {
		return t, err
	}
	rel, err := TemplateRel(t.ProjectSlug, t.Slug)
	if err != nil {
		return t, err
	}
	prev, rerr := s.store.Read(rel)
	if err := s.store.Remove(rel); err != nil {
		return t, fmt.Errorf("delete template file: %w", err)
	}
	if err := s.db.Write.DeleteTemplate(ctx, id); err != nil {
		if rerr == nil {
			_, _ = s.store.WriteAtomic(rel, prev)
		}
		return t, fmt.Errorf("delete template: %w", err)
	}
	s.publishTemplate(events.TemplateDeleted, actorID(ctx, 0), scopeOf(t.ProjectID), id, t.Name, nil)
	return t, nil
}

// publishTemplate announces a committed template change; projectID 0 is the
// workspace.
func (s *Service) publishTemplate(typ events.Type, actor, projectID, id int64, name string, fields []string) {
	s.publish(events.Event{
		Type: typ, ActorID: actor, ProjectID: projectID, Fields: fields,
		Meta: map[string]any{"template_id": id, "name": name},
	})
}

// stashProjectTemplates moves notes/<project>/_templates aside (to a dotfile
// at the notes root, which reconcile ignores) so an otherwise empty project
// can be deleted; the template rows go with the project (ON DELETE
// CASCADE). It returns a func that puts the directory back (on failure) or
// removes it (on success). Caller holds mu.
func (s *Service) stashProjectTemplates(projectSlug string) (restore func(ok bool), err error) {
	noop := func(bool) {}
	src := templatesDirRel(projectSlug)
	ex, err := s.store.Exists(src)
	if err != nil || !ex {
		return noop, err
	}
	var rnd [8]byte
	_, _ = rand.Read(rnd[:])
	dst := tmpPrefix + "templates-" + hex.EncodeToString(rnd[:])
	if err := s.store.Rename(src, dst); err != nil {
		return noop, err
	}
	return func(ok bool) {
		if !ok {
			_ = s.store.Rename(dst, src)
			return
		}
		entries, _ := s.store.ReadDir(dst)
		for _, e := range entries {
			_ = s.store.Remove(dst + "/" + e.Name())
		}
		_ = s.store.Remove(dst)
	}, nil
}

// reconcileTemplates adopts untracked *.md files in the _templates
// directories (the workspace's and each project's) and drops rows whose
// file is gone. A file name that is not a slug is renamed to its slug. The
// name comes from the first "# heading", else the file name; a name the
// scope already has gets " (2)", " (3)", ... The creator is the first admin
// (NULL when there is none). Caller holds mu.
func (s *Service) reconcileTemplates(ctx context.Context, st *ReconcileStats) error {
	rows, err := s.db.Read.ListAllTemplates(ctx)
	if err != nil {
		return fmt.Errorf("reconcile templates: list: %w", err)
	}
	known := make(map[string]int64, len(rows))
	for _, r := range rows {
		known[r.ProjectSlug+"/"+r.Slug] = r.ID
	}
	seen := make(map[int64]bool, len(rows))

	projects, err := s.db.Read.ListProjects(ctx)
	if err != nil {
		return fmt.Errorf("reconcile templates: list projects: %w", err)
	}
	scopes := make([]gen.Project, 0, len(projects)+1)
	scopes = append(scopes, gen.Project{}) // the workspace
	scopes = append(scopes, projects...)
	adminID := int64(-1)
	for _, p := range scopes {
		dir := templatesDirRel(p.Slug)
		entries, err := s.store.ReadDir(dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			s.logger.WarnContext(ctx, "reconcile templates: read dir", "dir", dir, "err", err)
			continue
		}
		for _, e := range entries {
			name := e.Name()
			if strings.HasPrefix(name, ".") || !e.Type().IsRegular() || !strings.EqualFold(path.Ext(name), fileExt) {
				continue
			}
			stem := strings.TrimSuffix(name, path.Ext(name))
			if id, ok := known[p.Slug+"/"+stem]; ok && path.Ext(name) == fileExt {
				seen[id] = true
				continue
			}
			if adminID < 0 {
				if adminID, err = s.firstAdmin(ctx); err != nil {
					return err
				}
			}
			if err := s.adoptTemplate(ctx, p, dir, name, stem, adminID); err != nil {
				s.logger.WarnContext(ctx, "reconcile templates: skipped file", "path", dir+"/"+name, "err", err)
				st.Skipped++
				continue
			}
			st.TemplatesAdopted++
		}
	}
	for _, r := range rows {
		if seen[r.ID] {
			continue
		}
		if err := s.db.Write.DeleteTemplate(ctx, r.ID); err != nil {
			return fmt.Errorf("reconcile templates: drop %d: %w", r.ID, err)
		}
		s.logger.InfoContext(ctx, "reconcile: template file missing; row dropped", "project", r.ProjectSlug, "slug", r.Slug)
		st.TemplatesDropped++
	}
	return nil
}

// adoptTemplate gives the untracked file dir/fileName a template row in
// project p (zero p = the workspace). Caller holds mu.
func (s *Service) adoptTemplate(ctx context.Context, p gen.Project, dir, fileName, stem string, adminID int64) error {
	b, err := s.store.Read(dir + "/" + fileName)
	if err != nil {
		return err
	}
	if int64(len(b)) > s.opts.MaxContentBytes {
		return fmt.Errorf("file is larger than %s (notes.max_document_mb)", s.sizeLimitText())
	}
	slug := stem
	if !ValidSlug(stem) || path.Ext(fileName) != fileExt {
		if slug, err = s.allocTemplateSlug(ctx, p.ID, p.Slug, Slugify(stem, "template"), ""); err != nil {
			return err
		}
		to, err := TemplateRel(p.Slug, slug)
		if err != nil {
			return err
		}
		if err := s.store.Rename(dir+"/"+fileName, to); err != nil {
			return err
		}
		s.logger.InfoContext(ctx, "reconcile: renamed template file", "from", dir+"/"+fileName, "to", to)
	}
	name, err := s.freeTemplateName(ctx, p.ID, templateTitle(b, stem))
	if err != nil {
		return err
	}
	_, err = s.insertTemplate(ctx, max(adminID, 0), p.ID, slug, name, DocTypeDocumentation, nil, 0)
	return err
}

// templateTitle is the name of a template found as a file: its first
// "# heading", else the file name.
func templateTitle(b []byte, stem string) string {
	t := titleFromContent(b)
	if t == "" {
		t = stem
	}
	if t, err := cleanTemplateName(t); err == nil {
		return t
	}
	return Slugify(stem, "template")
}

// freeTemplateName is name, or name " (2)", " (3)", ... if the scope already
// has it. Caller holds mu.
func (s *Service) freeTemplateName(ctx context.Context, projectID int64, name string) (string, error) {
	for n := 1; n < maxSuffix; n++ {
		cand := suffixName(name, n, MaxTemplateNameLen)
		err := s.templateNameTaken(ctx, projectID, cand, 0)
		if err == nil {
			return cand, nil
		}
		if !errors.Is(err, ErrTemplateNameTaken) {
			return "", err
		}
	}
	return "", fmt.Errorf("no free template name for %q", name)
}
