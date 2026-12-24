package notes

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/db/gen"
)

func TestParseDocType(t *testing.T) {
	tests := []struct {
		in   string
		want DocType
		ok   bool
	}{
		{"", DocTypeDocumentation, true},
		{"documentation", DocTypeDocumentation, true},
		{"install", DocTypeInstall, true},
		{"diagram", DocTypeDiagram, true},
		{"todo", DocTypeTodo, true},
		{"Install", "", false},
		{"recipe", "", false},
	}
	for _, tt := range tests {
		got, err := ParseDocType(tt.in)
		if got != tt.want || (err == nil) != tt.ok || (err != nil && !errors.Is(err, ErrInvalidType)) {
			t.Errorf("ParseDocType(%q) = %q, %v", tt.in, got, err)
		}
	}
}

// config.NoteTypes (the new_note_type preference) lists only valid types.
func TestConfigNoteTypes(t *testing.T) {
	for _, s := range config.NoteTypes {
		if got, err := ParseDocType(s); err != nil || string(got) != s {
			t.Errorf("ParseDocType(%q) = %q, %v", s, got, err)
		}
	}
}

func TestDocumentTypes(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	p, err := e.svc.CreateProject(ctx, e.user, "Types")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		in   DocType
		want string
		err  error
	}{
		{"default", "", "documentation", nil},
		{"documentation", DocTypeDocumentation, "documentation", nil},
		{"install", DocTypeInstall, "install", nil},
		{"diagram", DocTypeDiagram, "diagram", nil},
		{"todo", DocTypeTodo, "todo", nil},
		{"invalid", "recipe", "", ErrInvalidType},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: at(p.ID, nil, ""), Title: tt.name, Content: "x"})
			if tt.in != "" {
				d, err = e.svc.CreateDocument(ctx, e.user, CreateInput{Location: at(p.ID, nil, ""), Title: tt.name, Content: "x", Type: tt.in})
			}
			if !errors.Is(err, tt.err) {
				t.Fatalf("create: %v, want %v", err, tt.err)
			}
			if err == nil && d.Type != tt.want {
				t.Fatalf("type = %q, want %q", d.Type, tt.want)
			}
		})
	}

	d, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: at(p.ID, nil, ""), Title: "Setup", Content: "steps"})
	if err != nil {
		t.Fatal(err)
	}
	// A type-only change is saved and bumps the version.
	u, err := e.svc.UpdateDocument(ctx, e.user, d.ID, d.Version, UpdateInput{Title: d.Title, Content: d.Content, Type: DocTypeInstall, Autosave: true})
	if err != nil || u.Type != "install" || u.Version != d.Version+1 {
		t.Fatalf("type-only update = %q v%d, %v", u.Type, u.Version, err)
	}
	// An absent type keeps the current one.
	u2, err := e.svc.UpdateDocument(ctx, e.user, d.ID, u.Version, UpdateInput{Title: "Setup guide", Content: d.Content})
	if err != nil || u2.Type != "install" {
		t.Fatalf("update without type = %q, %v", u2.Type, err)
	}
	if _, err := e.svc.UpdateDocument(ctx, e.user, d.ID, u2.Version, UpdateInput{Title: d.Title, Content: d.Content, Type: "bogus"}); !errors.Is(err, ErrInvalidType) {
		t.Fatalf("invalid type update: %v", err)
	}
	// A move and a version restore keep the type.
	m, err := e.svc.MoveDocument(ctx, e.user, d.ID, u2.Version, at(p.ID, nil, ""))
	if err != nil || m.Type != "install" {
		t.Fatalf("move = %q, %v", m.Type, err)
	}
	// A template may be a to-do list too (templates.type CHECK).
	tpl, err := e.svc.CreateTemplate(ctx, e.user, TemplateInput{ProjectID: p.ID, Name: "Checklist", Type: DocTypeTodo, Content: "- [ ] a\n"})
	if err != nil || tpl.Type != "todo" {
		t.Fatalf("todo template = %+v, %v", tpl, err)
	}
}

func TestSearchType(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	p, _ := e.svc.CreateProject(ctx, e.user, "Search types")
	for _, d := range []struct {
		title string
		typ   DocType
	}{{"Server docs", ""}, {"Server install", DocTypeInstall}, {"Server diagram", DocTypeDiagram}} {
		if _, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: at(p.ID, nil, ""), Title: d.title, Content: "server", Type: d.typ}); err != nil {
			t.Fatal(err)
		}
	}
	tests := []struct {
		typ  DocType
		want []string
	}{
		{"", []string{"Server diagram", "Server docs", "Server install"}},
		{DocTypeDocumentation, []string{"Server docs"}},
		{DocTypeInstall, []string{"Server install"}},
		{DocTypeDiagram, []string{"Server diagram"}},
	}
	for _, tt := range tests {
		hits, _, err := e.svc.Search(ctx, SearchInput{Query: "server", ProjectIDs: []int64{p.ID}, Type: tt.typ})
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]bool{}
		for _, h := range hits {
			got[h.Title] = true
			if tt.typ != "" && h.Type != tt.typ {
				t.Errorf("type %q: hit %q has type %q", tt.typ, h.Title, h.Type)
			}
		}
		if len(got) != len(tt.want) {
			t.Errorf("type %q: hits = %v, want %v", tt.typ, titles(hits), tt.want)
		}
		for _, w := range tt.want {
			if !got[w] {
				t.Errorf("type %q: missing %q in %v", tt.typ, w, titles(hits))
			}
		}
	}
	if _, _, err := e.svc.Search(ctx, SearchInput{Query: "server", ProjectIDs: []int64{p.ID}, Type: "bogus"}); !errors.Is(err, ErrInvalidType) {
		t.Fatalf("invalid type: %v", err)
	}
}

func TestBackupTypesRoundTrip(t *testing.T) {
	ctx := context.Background()
	src := newEnv(t)
	p, _ := src.svc.CreateProject(ctx, src.user, "Typed")
	for _, d := range []struct {
		title string
		typ   DocType
	}{{"Readme", ""}, {"Install", DocTypeInstall}, {"Flow", DocTypeDiagram}} {
		if _, err := src.svc.CreateDocument(ctx, src.user, CreateInput{Location: at(p.ID, nil, ""), Title: d.title, Content: d.title + "\n", Type: d.typ}); err != nil {
			t.Fatal(err)
		}
	}
	var buf bytes.Buffer
	if _, err := src.svc.WriteBackup(ctx, &buf, []BackupProject{{ID: p.ID, Slug: p.Slug, Name: p.Name}}, nil); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var man backupManifest
	if err := readManifest(zr.File[len(zr.File)-1], &budgetReader{left: 1 << 20}, &man); err != nil {
		t.Fatal(err)
	}
	wantTypes := map[string]string{p.Slug + "/install.md": "install", p.Slug + "/flow.md": "diagram"}
	if b, _ := json.Marshal(man.Types); string(b) != mustJSON(t, wantTypes) {
		t.Fatalf("manifest types = %s", b)
	}

	dst := newEnv(t)
	st := dst.importZip(t, zr)
	if st.DocumentsCreated != 3 {
		t.Fatalf("import = %+v", st)
	}
	types := func(e *env, projectID int64) map[string]string {
		rows, _, err := e.svc.ListDocuments(ctx, projectID, "", 100)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, r := range rows {
			out[r.Title] = r.Type
		}
		return out
	}
	dp, err := dst.d.Read.ListOwnedProjects(ctx, dst.user)
	if err != nil || len(dp) != 1 {
		t.Fatalf("projects = %v, %v", dp, err)
	}
	want := map[string]string{"Readme": "documentation", "Install": "install", "Flow": "diagram"}
	if got := types(dst, dp[0].ID); mustJSON(t, got) != mustJSON(t, want) {
		t.Fatalf("imported types = %v", got)
	}

	// Overwrite applies the manifest type even when the content is the same;
	// a manifest without a types map leaves the type alone.
	readme, err := dst.d.Read.GetActiveDocumentBySlug(ctx, gen.GetActiveDocumentBySlugParams{ProjectID: dp[0].ID, Slug: "readme"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dst.svc.UpdateDocument(ctx, dst.user, readme.ID, readme.Version, UpdateInput{Title: "Readme", Content: "Readme\n", Type: DocTypeDiagram}); err != nil {
		t.Fatal(err)
	}
	ow := func(zr *zip.Reader) {
		t.Helper()
		if _, err := dst.svc.ImportBackup(ctx, ImportInput{
			UserID: dst.user, Zip: zr, Conflict: ImportOverwrite, MaxBytes: 1 << 20,
			Writable: []ImportTarget{{ID: dp[0].ID, Slug: dp[0].Slug, Name: dp[0].Name, Owned: true}},
		}); err != nil {
			t.Fatal(err)
		}
	}
	old := testZip(t, p.Slug+"/readme.md", "Readme\n", ManifestName, `{"version":2,"projects":{"`+p.Slug+`":"Typed"},"documents":{}}`)
	ow(old)
	if got := types(dst, dp[0].ID)["Readme"]; got != "diagram" {
		t.Fatalf("overwrite without types: %q", got)
	}
	bad := testZip(t, p.Slug+"/readme.md", "Readme\n", ManifestName,
		`{"version":2,"projects":{"`+p.Slug+`":"Typed"},"documents":{},"types":{"`+p.Slug+`/readme.md":"recipe"}}`)
	ow(bad)
	if got := types(dst, dp[0].ID)["Readme"]; got != "documentation" {
		t.Fatalf("overwrite with invalid type: %q", got)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
