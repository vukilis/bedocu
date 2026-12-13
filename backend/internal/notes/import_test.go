package notes

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/vukilis/bedocu/internal/db/gen"
)

func testZip(t *testing.T, files ...string) *zip.Reader {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for i := 0; i < len(files); i += 2 {
		w, err := zw.Create(files[i])
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(files[i+1]))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	return zr
}

func TestImportSizeLimit(t *testing.T) {
	e := newEnv(t)
	zr := testZip(t, "c/a.md", strings.Repeat("x", 100), "c/b.md", strings.Repeat("y", 100))
	_, err := e.svc.ImportBackup(context.Background(), ImportInput{UserID: e.user, Zip: zr, Conflict: ImportSkip, MaxBytes: 150})
	var inv *InvalidError
	if !errors.As(err, &inv) {
		t.Fatalf("err = %v, want InvalidError", err)
	}
	st, err := e.svc.ImportBackup(context.Background(), ImportInput{UserID: e.user, Zip: zr, Conflict: ImportSkip, MaxBytes: 200})
	if err != nil || st.DocumentsCreated != 2 {
		t.Fatalf("exact budget: %+v, %v", st, err)
	}
}

func TestBudgetReader(t *testing.T) {
	for _, tc := range []struct {
		data  string
		limit int64
		err   error
	}{
		{"abc", 3, nil},
		{"abc", 10, nil},
		{"abcd", 3, errBudget},
	} {
		b := &budgetReader{r: strings.NewReader(tc.data), left: tc.limit}
		_, err := io.ReadAll(b)
		if !errors.Is(err, tc.err) {
			t.Errorf("%q limit %d: err %v, want %v", tc.data, tc.limit, err, tc.err)
		}
	}
}

func TestParseImportConflict(t *testing.T) {
	for in, want := range map[string]ImportConflict{"": ImportSkip, "skip": ImportSkip, "overwrite": ImportOverwrite, "copy": ImportCopy} {
		if got, err := ParseImportConflict(in); err != nil || got != want {
			t.Errorf("%q → %q, %v", in, got, err)
		}
	}
	if _, err := ParseImportConflict("merge"); err == nil {
		t.Error("merge accepted")
	}
}

// TestImportManifestVersions: a v1 manifest names the project map
// "categories", a v2 manifest "projects"; both set the project name and the
// titles. An unknown version is reported and the files still import.
func TestImportManifestVersions(t *testing.T) {
	for _, tc := range []struct {
		name, manifest  string
		project, title  string
		wantManifestErr bool
	}{
		{"v1", `{"version":1,"categories":{"ideas":"My Ideas"},"documents":{"ideas/plan.md":"The Plan"}}`, "My Ideas", "The Plan", false},
		{"v2", `{"version":2,"projects":{"ideas":"My Ideas"},"documents":{"ideas/plan.md":"The Plan"}}`, "My Ideas", "The Plan", false},
		{"v2 ignores categories", `{"version":2,"categories":{"ideas":"Old"},"documents":{}}`, "ideas", "plan", false},
		{"unknown version", `{"version":3,"projects":{"ideas":"My Ideas"}}`, "ideas", "plan", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			ctx := context.Background()
			zr := testZip(t, "ideas/plan.md", "body\n", ManifestName, tc.manifest)
			st, err := e.svc.ImportBackup(ctx, ImportInput{UserID: e.user, Zip: zr, Conflict: ImportSkip, MaxBytes: 1 << 20})
			if err != nil || st.ProjectsCreated != 1 || st.DocumentsCreated != 1 {
				t.Fatalf("import: %+v, %v", st, err)
			}
			if gotErr := st.Failed == 1 && strings.Contains(st.Issues[0].Reason, "manifest"); gotErr != tc.wantManifestErr {
				t.Fatalf("manifest issue = %v, want %v (%+v)", gotErr, tc.wantManifestErr, st.Issues)
			}
			projects, err := e.d.Read.ListOwnedProjects(ctx, e.user)
			if err != nil || len(projects) != 1 || projects[0].Name != tc.project {
				t.Fatalf("projects = %+v, %v; want name %q", projects, err, tc.project)
			}
			var title string
			if err := e.d.Reader().QueryRowContext(ctx, "SELECT title FROM documents").Scan(&title); err != nil || title != tc.title {
				t.Fatalf("title = %q, %v; want %q", title, err, tc.title)
			}
		})
	}
}

// TestBackupManifestV2: the backup writes a version 2 manifest with a
// "projects" map.
func TestBackupManifestV2(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	p, err := e.svc.CreateProject(ctx, e.user, "My Ideas")
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if _, err := e.svc.WriteBackup(ctx, &buf, []BackupProject{{ID: p.ID, Slug: p.Slug, Name: p.Name}}, nil); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	f := zr.File[len(zr.File)-1]
	rc, err := f.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rc.Close() }()
	var raw map[string]json.RawMessage
	if err := json.NewDecoder(rc).Decode(&raw); err != nil || f.Name != ManifestName {
		t.Fatalf("manifest %s: %v", f.Name, err)
	}
	if string(raw["version"]) != "2" || string(raw["projects"]) != `{"`+p.Slug+`":"My Ideas"}` || raw["categories"] != nil {
		t.Fatalf("manifest = %s", raw)
	}
}

// importZip imports zr into e as e.user with conflict mode skip; attachment
// files are written straight into the project's _attachments directory.
func (e *env) importZip(t *testing.T, zr *zip.Reader, writable ...ImportTarget) ImportStats {
	t.Helper()
	att := func(_ context.Context, p gen.Project, name string, r io.Reader) (bool, error) {
		rel, err := AttachmentRel(p.Slug, name)
		if err != nil {
			return false, err
		}
		dst := filepath.Join(e.root, filepath.FromSlash(rel))
		if _, err := os.Stat(dst); err == nil {
			return false, nil
		}
		b, err := io.ReadAll(r)
		if err != nil {
			return false, err
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
			return false, err
		}
		return true, os.WriteFile(dst, b, 0o640)
	}
	st, err := e.svc.ImportBackup(context.Background(), ImportInput{
		UserID: e.user, Zip: zr, Conflict: ImportSkip, MaxBytes: 1 << 20, Writable: writable, Attachment: att,
	})
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// placedDoc is where a document landed: "<collection name>|<folder>|<title>".
func (e *env) placedDocs(t *testing.T, projectID int64) []string {
	t.Helper()
	rows, err := e.d.Reader().QueryContext(context.Background(), `SELECT COALESCE(c.name, ''), d.folder, d.title
		FROM documents d LEFT JOIN collections c ON c.id = d.collection_id
		WHERE d.project_id = ? AND d.archived_at IS NULL ORDER BY d.path`, projectID)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var c, f, title string
		if err := rows.Scan(&c, &f, &title); err != nil {
			t.Fatal(err)
		}
		out = append(out, c+"|"+f+"|"+title)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// collectionNames maps slug → name of a project's collections.
func (e *env) collectionNames(t *testing.T, projectID int64) map[string]string {
	t.Helper()
	cs, err := e.d.Read.ListProjectCollections(context.Background(), projectID)
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]string{}
	for _, c := range cs {
		m[c.Slug] = c.Name
	}
	return m
}

// TestBackupImportRoundTrip: a backup imported into a fresh instance brings
// back the project, its collections (named, empty ones too), notes at the
// project root, a collection root and a deep folder, and the attachments
// their links point to. A second import changes nothing.
func TestBackupImportRoundTrip(t *testing.T) {
	ctx := context.Background()
	src := newEnv(t)
	p, err := src.svc.CreateProject(ctx, src.user, "Alice Docs")
	if err != nil {
		t.Fatal(err)
	}
	mkColl := func(slug, name string) *int64 {
		c, err := src.d.Write.CreateCollection(ctx, gen.CreateCollectionParams{ProjectID: p.ID, Name: name, Slug: slug, Now: 1})
		if err != nil {
			t.Fatal(err)
		}
		return &c.ID
	}
	api := mkColl("api", "API Reference")
	mkColl("empty", "Nothing Yet")
	src.attach(t, p, "abc-diagram.png")
	docs := []struct {
		loc            Location
		title, content string
	}{
		{at(p.ID, nil, ""), "Plan", "# Plan\n\nroot\n"},
		{at(p.ID, api, ""), "Overview", "collection root\n"},
		{at(p.ID, api, "v2/beta"), "Endpoints", "![d](../../../_attachments/abc-diagram.png)\n"},
	}
	for _, d := range docs {
		if _, err := src.svc.CreateDocument(ctx, src.user, CreateInput{Location: d.loc, Title: d.title, Content: d.content}); err != nil {
			t.Fatal(err)
		}
	}
	var buf bytes.Buffer
	bst, err := src.svc.WriteBackup(ctx, &buf, []BackupProject{{ID: p.ID, Slug: p.Slug, Name: p.Name}}, nil)
	if err != nil || bst.Documents != 3 || bst.Attachments != 1 {
		t.Fatalf("backup = %+v, %v", bst, err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}

	dst := newEnv(t)
	st := dst.importZip(t, zr)
	if st.ProjectsCreated != 1 || st.CollectionsCreated != 2 || st.DocumentsCreated != 3 || st.AttachmentsCreated != 1 || st.Failed != 0 {
		t.Fatalf("import = %+v", st)
	}
	projects, err := dst.d.Read.ListOwnedProjects(ctx, dst.user)
	if err != nil || len(projects) != 1 || projects[0].Name != "Alice Docs" {
		t.Fatalf("projects = %+v, %v", projects, err)
	}
	q := projects[0]
	if got := dst.collectionNames(t, q.ID); !maps.Equal(got, map[string]string{"api": "API Reference", "empty": "Nothing Yet"}) {
		t.Fatalf("collections = %v", got)
	}
	want := []string{"API Reference|v2/beta|Endpoints", "API Reference||Overview", "||Plan"}
	got := dst.placedDocs(t, q.ID)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("documents = %v, want %v", got, want)
	}
	for _, d := range docs {
		rel := q.Slug + "/" + JoinDir(map[bool]string{true: "api"}[d.loc.CollectionID != nil], d.loc.Folder)
		rel = strings.TrimSuffix(rel, "/") + "/" + Slugify(d.title, "") + fileExt
		if c, ok := dst.file(t, rel); !ok || c != d.content {
			t.Fatalf("%s = %q, %v", rel, c, ok)
		}
	}
	if _, ok := dst.file(t, q.Slug+"/_attachments/abc-diagram.png"); !ok {
		t.Fatal("attachment not imported")
	}

	// Again, into the now existing project: everything is unchanged.
	st = dst.importZip(t, zr, ImportTarget{ID: q.ID, Name: q.Name, Slug: q.Slug, Owned: true})
	if st.ProjectsMatched != 1 || st.CollectionsCreated != 0 || st.DocumentsUnchanged != 3 || st.AttachmentsSkipped != 1 || st.Failed != 0 {
		t.Fatalf("second import = %+v", st)
	}
}

// TestImportCollections: a first-level folder inside a project folder is a
// collection, also in v1 zips and zips without a manifest (as in the v1 →
// v2 upgrade); deeper folders are its folders and project-level notes stay
// at the project root. A collection is matched by slug, then by manifest
// name, and a new one gets a suffix when its name is taken.
func TestImportCollections(t *testing.T) {
	files := []string{"ideas/root.md", "r", "ideas/api-docs/a.md", "a", "ideas/api-docs/v2/x/b.md", "b", "ideas/Team Notes/c.md", "c"}
	for _, tc := range []struct {
		name     string
		manifest string
		existing map[string]string // collections in the target project before: slug → name
		colls    map[string]string // after
		docs     []string          // collection name|folder|title
		created  int
	}{
		{
			name:    "no manifest",
			colls:   map[string]string{"api-docs": "Api docs", "team-notes": "Team Notes"},
			docs:    []string{"||root", "Api docs||a", "Api docs|v2/x|b", "Team Notes||c"},
			created: 2,
		},
		{
			name:     "v1 manifest",
			manifest: `{"version":1,"categories":{"ideas":"Ideas"},"documents":{"ideas/api-docs/a.md":"A"}}`,
			colls:    map[string]string{"api-docs": "Api docs", "team-notes": "Team Notes"},
			docs:     []string{"||root", "Api docs||A", "Api docs|v2/x|b", "Team Notes||c"},
			created:  2,
		},
		{
			name:     "matched by slug",
			existing: map[string]string{"api-docs": "Interfaces"},
			colls:    map[string]string{"api-docs": "Interfaces", "team-notes": "Team Notes"},
			docs:     []string{"||root", "Interfaces||a", "Interfaces|v2/x|b", "Team Notes||c"},
			created:  1,
		},
		{
			name:     "matched by manifest name",
			manifest: `{"version":2,"projects":{"ideas":"Ideas"},"collections":{"ideas/api-docs":"Interfaces"}}`,
			existing: map[string]string{"iface": "interfaces"},
			colls:    map[string]string{"iface": "interfaces", "team-notes": "Team Notes"},
			docs:     []string{"interfaces||a", "interfaces|v2/x|b", "||root", "Team Notes||c"},
			created:  1,
		},
		{
			name:     "name collision",
			existing: map[string]string{"other": "Api docs", "more": "Team Notes"},
			colls:    map[string]string{"other": "Api docs", "more": "Team Notes", "api-docs": "Api docs (2)", "team-notes": "Team Notes (2)"},
			docs:     []string{"||root", "Api docs (2)||a", "Api docs (2)|v2/x|b", "Team Notes (2)||c"},
			created:  2,
		},
		{
			name:     "manifest name collision",
			manifest: `{"version":2,"projects":{"ideas":"Ideas"},"collections":{"ideas/team-notes":"Shared","ideas/Team Notes":"Shared"}}`,
			existing: map[string]string{"shared": "Old"},
			colls:    map[string]string{"shared": "Old", "api-docs": "Api docs", "team-notes": "Shared"},
			docs:     []string{"||root", "Api docs||a", "Api docs|v2/x|b", "Shared||c"},
			created:  2,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			e := newEnv(t)
			p, err := e.svc.CreateProject(ctx, e.user, "Ideas")
			if err != nil || p.Slug != "ideas" {
				t.Fatalf("project %+v, %v", p, err)
			}
			for slug, name := range tc.existing {
				if _, err := e.d.Write.CreateCollection(ctx, gen.CreateCollectionParams{ProjectID: p.ID, Name: name, Slug: slug, Now: 1}); err != nil {
					t.Fatal(err)
				}
			}
			zf := slices.Clone(files)
			if tc.manifest != "" {
				zf = append(zf, ManifestName, tc.manifest)
			}
			st := e.importZip(t, testZip(t, zf...), ImportTarget{ID: p.ID, Name: p.Name, Slug: p.Slug, Owned: true})
			if st.ProjectsMatched != 1 || st.DocumentsCreated != 4 || st.CollectionsCreated != tc.created || st.Failed != 0 {
				t.Fatalf("import = %+v", st)
			}
			if got := e.collectionNames(t, p.ID); !maps.Equal(got, tc.colls) {
				t.Fatalf("collections = %v, want %v", got, tc.colls)
			}
			got, want := e.placedDocs(t, p.ID), slices.Clone(tc.docs)
			slices.Sort(got)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Fatalf("documents = %v, want %v", got, tc.docs)
			}
		})
	}
}

// TestImportConflictByLocation: notes with the same file name in different
// collections or folders are different notes; the conflict modes apply per
// (project, collection, folder, slug).
func TestImportConflictByLocation(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	zr := testZip(t, "p/a.md", "root", "p/c/a.md", "coll", "p/c/f/a.md", "folder")
	if st := e.importZip(t, zr); st.DocumentsCreated != 3 {
		t.Fatalf("first import = %+v", st)
	}
	p, err := e.d.Read.ListOwnedProjects(ctx, e.user)
	if err != nil || len(p) != 1 {
		t.Fatalf("projects = %+v, %v", p, err)
	}
	target := ImportTarget{ID: p[0].ID, Name: p[0].Name, Slug: p[0].Slug, Owned: true}
	zr = testZip(t, "p/a.md", "root", "p/c/a.md", "changed", "p/c/f/a.md", "folder")
	for _, mode := range []ImportConflict{ImportSkip, ImportCopy, ImportOverwrite} {
		st, err := e.svc.ImportBackup(ctx, ImportInput{UserID: e.user, Zip: zr, Conflict: mode, MaxBytes: 1 << 20, Writable: []ImportTarget{target}})
		if err != nil || st.DocumentsUnchanged != 2 || st.DocumentsSkipped+st.DocumentsCreated+st.DocumentsUpdated != 1 {
			t.Fatalf("%s: %+v, %v", mode, st, err)
		}
	}
	if c, ok := e.file(t, "p/c/a.md"); !ok || c != "changed" {
		t.Fatalf("overwritten = %q", c)
	}
	if c, ok := e.file(t, "p/c/a-2.md"); !ok || c != "changed" {
		t.Fatalf("copy = %q", c)
	}
}
