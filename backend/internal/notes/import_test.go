package notes

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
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
			if err := e.d.ReadDB.QueryRowContext(ctx, "SELECT title FROM documents").Scan(&title); err != nil || title != tc.title {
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
