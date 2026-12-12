package notes

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func (e *env) templateNames(t *testing.T, projectID int64, withWorkspace bool) []string {
	t.Helper()
	rows, err := e.svc.ListTemplates(context.Background(), e.admin, true, projectID, withWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.ProjectSlug + "|" + r.Name + "|" + r.Type
	}
	return out
}

func TestTemplateLifecycle(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	p, err := e.svc.CreateProject(ctx, e.user, "Docs")
	if err != nil {
		t.Fatal(err)
	}

	ws, err := e.svc.CreateTemplate(ctx, e.admin, TemplateInput{Name: "Meeting Notes", Content: "# {{title}}\n"})
	if err != nil {
		t.Fatal(err)
	}
	if ws.ProjectID != nil || ws.Slug != "meeting-notes" || ws.Type != "documentation" || ws.Content != "# {{title}}\n" {
		t.Fatalf("workspace template = %+v", ws)
	}
	if got, ok := e.file(t, "_templates/meeting-notes.md"); !ok || got != ws.Content {
		t.Fatalf("workspace file = %q, %v", got, ok)
	}
	pt, err := e.svc.CreateTemplate(ctx, e.user, TemplateInput{ProjectID: p.ID, Name: "Install", Type: DocTypeInstall, Content: "steps"})
	if err != nil {
		t.Fatal(err)
	}
	if pt.ProjectName != "Docs" || pt.CreatedByUsername != "alice" {
		t.Fatalf("project template = %+v", pt)
	}
	if _, ok := e.file(t, "docs/_templates/install.md"); !ok {
		t.Fatal("project template file missing")
	}

	isInvalid := func(err error) bool {
		var inv *InvalidError
		return errors.As(err, &inv)
	}
	is := func(target error) func(error) bool { return func(err error) bool { return errors.Is(err, target) } }
	tests := []struct {
		name string
		in   TemplateInput
		ok   func(error) bool
	}{
		{"name taken (case-insensitive)", TemplateInput{Name: "meeting notes"}, is(ErrTemplateNameTaken)},
		{"same name in a project is fine", TemplateInput{ProjectID: p.ID, Name: "Meeting Notes"}, func(err error) bool { return err == nil }},
		{"empty name", TemplateInput{Name: "  "}, isInvalid},
		{"bad type", TemplateInput{Name: "X", Type: "poem"}, is(ErrInvalidType)},
		{"missing project", TemplateInput{ProjectID: 999, Name: "X"}, is(ErrNotFound)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := e.svc.CreateTemplate(ctx, e.admin, tc.in); !tc.ok(err) {
				t.Fatalf("err = %v", err)
			}
		})
	}

	// Rename: the file follows the slug; content and type change.
	name, content, typ := "Weekly Meeting", "new body", DocTypeDiagram
	before, after, err := e.svc.UpdateTemplate(ctx, e.user, ws.ID, TemplatePatch{Name: &name, Content: &content, Type: &typ})
	if err != nil {
		t.Fatal(err)
	}
	if before.Name != "Meeting Notes" || after.Slug != "weekly-meeting" || after.Content != content || after.Type != "diagram" || after.UpdatedByUsername != "alice" {
		t.Fatalf("update: before %+v after %+v", before, after)
	}
	if _, ok := e.file(t, "_templates/meeting-notes.md"); ok {
		t.Fatal("old template file still there")
	}
	if got, _ := e.file(t, "_templates/weekly-meeting.md"); got != content {
		t.Fatalf("renamed file = %q", got)
	}
	// Name only: content stays.
	name = "Weekly Sync"
	if _, after, err = e.svc.UpdateTemplate(ctx, e.user, ws.ID, TemplatePatch{Name: &name}); err != nil || after.Content != content {
		t.Fatalf("name-only update: %+v %v", after, err)
	}
	// Taken name.
	taken := "install"
	if _, _, err := e.svc.UpdateTemplate(ctx, e.user, pt.ID, TemplatePatch{Name: &taken}); err != nil {
		t.Fatalf("own name in another case: %v", err)
	}
	taken = "Meeting Notes"
	if _, _, err := e.svc.UpdateTemplate(ctx, e.user, pt.ID, TemplatePatch{Name: &taken}); !errors.Is(err, ErrTemplateNameTaken) {
		t.Fatalf("taken name: %v", err)
	}

	if got := e.templateNames(t, 0, true); strings.Join(got, ",") != "|Weekly Sync|diagram,docs|install|install,docs|Meeting Notes|documentation" {
		t.Fatalf("list = %v", got)
	}
	if got := e.templateNames(t, p.ID, false); len(got) != 2 {
		t.Fatalf("project list = %v", got)
	}

	if _, err := e.svc.DeleteTemplate(ctx, ws.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.file(t, "_templates/weekly-sync.md"); ok {
		t.Fatal("deleted template file still there")
	}
	if _, err := e.svc.GetTemplate(ctx, ws.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get deleted: %v", err)
	}

	// Templates don't keep a project from being deleted; they go with it.
	if err := e.svc.DeleteProject(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.file(t, "docs"); ok {
		t.Fatal("project directory still there")
	}
	if got := e.templateNames(t, 0, true); len(got) != 0 {
		t.Fatalf("templates after project delete = %v", got)
	}
	entries, _ := filepath.Glob(filepath.Join(e.root, ".tmp-*"))
	if len(entries) != 0 {
		t.Fatalf("leftovers: %v", entries)
	}
}

func TestDeleteProjectKeepsTemplatesWhenNotEmpty(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	p, _ := e.svc.CreateProject(ctx, e.user, "Docs")
	if _, err := e.svc.CreateTemplate(ctx, e.user, TemplateInput{ProjectID: p.ID, Name: "T", Content: "x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: Location{ProjectID: p.ID}, Title: "Doc"}); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.DeleteProject(ctx, p.ID); !errors.Is(err, ErrNotEmpty) {
		t.Fatalf("delete = %v", err)
	}
	if got, ok := e.file(t, "docs/_templates/t.md"); !ok || got != "x" {
		t.Fatalf("template file after refused delete = %q, %v", got, ok)
	}
}

func TestReconcileTemplates(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	p, _ := e.svc.CreateProject(ctx, e.user, "Docs")
	gone, err := e.svc.CreateTemplate(ctx, e.admin, TemplateInput{Name: "Gone", Content: "x"})
	if err != nil {
		t.Fatal(err)
	}
	kept, err := e.svc.CreateTemplate(ctx, e.user, TemplateInput{ProjectID: p.ID, Name: "Kept", Content: "x"})
	if err != nil {
		t.Fatal(err)
	}

	writeFile(t, filepath.Join(e.root, TemplatesDir, "bug-report.md"), "# Bug Report\n\nsteps")
	writeFile(t, filepath.Join(e.root, TemplatesDir, "Release Notes.md"), "no heading")
	writeFile(t, filepath.Join(e.root, TemplatesDir, ".hidden.md"), "ignored")
	writeFile(t, filepath.Join(e.root, TemplatesDir, "notes.txt"), "ignored")
	writeFile(t, filepath.Join(e.root, "docs", TemplatesDir, "kept-2.md"), "# Kept\n")
	if err := os.Remove(filepath.Join(e.root, TemplatesDir, "gone.md")); err != nil {
		t.Fatal(err)
	}

	st, err := e.svc.Reconcile(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.TemplatesAdopted != 3 || st.TemplatesDropped != 1 {
		t.Fatalf("stats = %+v", st)
	}
	// _templates is not a project.
	projects, _ := e.d.Read.ListProjects(ctx)
	if len(projects) != 1 {
		t.Fatalf("projects = %+v", projects)
	}
	got := e.templateNames(t, 0, true)
	sort.Strings(got)
	want := []string{"docs|Kept|documentation", "docs|Kept (2)|documentation", "|Bug Report|documentation", "|Release Notes|documentation"}
	sort.Strings(want)
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("templates = %v, want %v", got, want)
	}
	if _, ok := e.file(t, "_templates/release-notes.md"); !ok {
		t.Fatal("non-slug template file not renamed")
	}
	if _, err := e.svc.GetTemplate(ctx, gone.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing template row kept: %v", err)
	}
	if tp, err := e.svc.GetTemplate(ctx, kept.ID); err != nil || tp.Content != "x" {
		t.Fatalf("kept template = %+v, %v", tp, err)
	}
	// Idempotent.
	st, err = e.svc.Reconcile(ctx)
	if err != nil || st.TemplatesAdopted != 0 || st.TemplatesDropped != 0 {
		t.Fatalf("second run = %+v, %v", st, err)
	}
}

func TestTemplatesBackupRoundTrip(t *testing.T) {
	ctx := context.Background()
	src := newEnv(t)
	p, _ := src.svc.CreateProject(ctx, src.user, "Docs")
	if _, err := src.svc.CreateTemplate(ctx, src.admin, TemplateInput{Name: "Workspace One", Type: DocTypeInstall, Content: "ws"}); err != nil {
		t.Fatal(err)
	}
	if _, err := src.svc.CreateTemplate(ctx, src.user, TemplateInput{ProjectID: p.ID, Name: "Project One", Type: DocTypeDiagram, Content: "pt"}); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	bst, err := src.svc.WriteBackup(ctx, &buf, []BackupProject{{ID: p.ID, Slug: p.Slug, Name: p.Name}}, nil)
	if err != nil || bst.Templates != 2 {
		t.Fatalf("backup = %+v, %v", bst, err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var man backupManifest
	for _, f := range zr.File {
		if f.Name != ManifestName {
			continue
		}
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		_ = rc.Close()
		if err := json.Unmarshal(b, &man); err != nil {
			t.Fatal(err)
		}
	}
	if man.Templates["_templates/workspace-one.md"] != (manifestTemplate{Name: "Workspace One", Type: "install"}) ||
		man.Templates["docs/_templates/project-one.md"] != (manifestTemplate{Name: "Project One", Type: "diagram"}) {
		t.Fatalf("manifest templates = %+v", man.Templates)
	}

	tests := []struct {
		name    string
		admin   bool
		want    []string
		created int
		issues  int
	}{
		{"admin restores both", true, []string{"docs|Project One|diagram", "|Workspace One|install"}, 2, 0},
		{"user skips workspace templates", false, []string{"docs|Project One|diagram"}, 1, 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dst := newEnv(t)
			in := ImportInput{UserID: dst.user, Zip: zr, Conflict: ImportSkip, MaxBytes: 1 << 20, Admin: tc.admin}
			if tc.admin {
				in.UserID = dst.admin
			}
			st, err := dst.svc.ImportBackup(ctx, in)
			if err != nil {
				t.Fatal(err)
			}
			if st.TemplatesCreated != tc.created || len(st.Issues) != tc.issues {
				t.Fatalf("stats = %+v", st)
			}
			got := dst.templateNames(t, 0, true)
			sort.Strings(got)
			if strings.Join(got, ",") != strings.Join(tc.want, ",") {
				t.Fatalf("templates = %v, want %v", got, tc.want)
			}
			// Importing again (into the same project) skips the existing
			// names, reported as issues.
			projects, _ := dst.d.Read.ListProjects(ctx)
			for _, p := range projects {
				in.Writable = append(in.Writable, ImportTarget{ID: p.ID, Name: p.Name, Slug: p.Slug, Owned: true})
			}
			st, err = dst.svc.ImportBackup(ctx, in)
			if err != nil {
				t.Fatal(err)
			}
			if st.TemplatesCreated != 0 || len(st.Issues) != tc.created+tc.issues {
				t.Fatalf("second import = %+v", st)
			}
		})
	}
}
