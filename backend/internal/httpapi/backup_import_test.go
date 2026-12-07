package httpapi

import (
	"archive/zip"
	"bytes"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func (e *accountEnv) importBackup(t *testing.T, user, conflict string, zipBytes []byte) ImportResponse {
	t.Helper()
	rec := e.as(user, http.MethodPost, "/api/v1/me/backup/import?conflict="+conflict, string(zipBytes),
		withHeader("Content-Type", "application/zip"))
	wantStatus(t, rec, http.StatusOK, "")
	return decodeBody[ImportResponse](t, rec)
}

func (e *accountEnv) categoriesOf(t *testing.T, user string) []CategoryResponse {
	t.Helper()
	rec := e.as(user, http.MethodGet, "/api/v1/categories", "")
	wantStatus(t, rec, http.StatusOK, "")
	return decodeBody[struct {
		Items []CategoryResponse `json:"items"`
	}](t, rec).Items
}

func (e *accountEnv) documentsOf(t *testing.T, user string, catID int64) []DocumentSummary {
	t.Helper()
	rec := e.as(user, http.MethodGet, fmt.Sprintf("/api/v1/categories/%d/documents", catID), "")
	wantStatus(t, rec, http.StatusOK, "")
	return decodeBody[DocumentPage](t, rec).Items
}

func makeZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		w, err := zw.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(files[n])); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// TestBackupImportRoundTrip: alice's backup restores into bob's account
// (names, titles, folders, attachments) and into her own without duplicates;
// the conflict modes behave as documented.
func TestBackupImportRoundTrip(t *testing.T) {
	e := newAccountEnv(t)
	cat := e.createCategory(t, "alice", "Alice Docs")
	body, ct := multipartBody(t, "file", "pic.png", testPNG(t, 8))
	rec := e.as("alice", http.MethodPost, fmt.Sprintf("/api/v1/categories/%d/attachments", cat.ID), body, withHeader("Content-Type", ct))
	wantStatus(t, rec, http.StatusCreated, "")
	att := decodeBody[AttachmentResponse](t, rec)
	plan := e.createDocument(t, "alice", cat.ID, "Project Plan", "# Plan\n")
	rec = e.as("alice", http.MethodPost, "/api/v1/documents", fmt.Sprintf(`{"category_id":%d,"folder":"api","title":"Deep","content":%s}`,
		cat.ID, jsonString("![p](../_attachments/"+att.StoredName+")")))
	wantStatus(t, rec, http.StatusCreated, "")

	rec = e.as("alice", http.MethodGet, "/api/v1/me/backup", "")
	wantStatus(t, rec, http.StatusOK, "")
	backup := rec.Body.Bytes()

	// Into another account: a new category with the original name.
	got := e.importBackup(t, "bob", "", backup)
	if got.CategoriesCreated != 1 || got.DocumentsCreated != 2 || got.AttachmentsCreated != 1 || got.Failed != 0 {
		t.Fatalf("bob import = %+v", got)
	}
	cats := e.categoriesOf(t, "bob")
	if len(cats) != 1 || cats[0].Name != "Alice Docs" || cats[0].Slug == cat.Slug {
		t.Fatalf("bob categories = %+v", cats)
	}
	docs := e.documentsOf(t, "bob", cats[0].ID)
	var titles []string
	for _, d := range docs {
		titles = append(titles, d.Folder+"|"+d.Title)
	}
	slices.Sort(titles)
	if !slices.Equal(titles, []string{"api|Deep", "|Project Plan"}) {
		t.Fatalf("bob documents = %v", titles)
	}
	if !e.exists(cats[0].Slug + "/_attachments/" + att.StoredName) {
		t.Fatal("attachment file not imported")
	}
	wantStatus(t, e.as("bob", http.MethodGet, fmt.Sprintf("/api/v1/categories/%d/attachments/%s", cats[0].ID, att.StoredName), ""), http.StatusOK, "")
	if bobCats := e.categoriesOf(t, "alice"); len(bobCats) != 1 {
		t.Fatalf("alice sees %+v after bob's import", bobCats)
	}

	// Into the same account: everything matches.
	got = e.importBackup(t, "alice", "skip", backup)
	if got.CategoriesMatched != 1 || got.CategoriesCreated != 0 || got.DocumentsUnchanged != 2 || got.AttachmentsSkipped != 1 || got.DocumentsCreated != 0 {
		t.Fatalf("alice re-import = %+v", got)
	}

	edit := func() {
		t.Helper()
		cur := decodeBody[DocumentResponse](t, e.as("alice", http.MethodGet, fmt.Sprintf("/api/v1/documents/%d", plan.ID), ""))
		rec := e.as("alice", http.MethodPut, fmt.Sprintf("/api/v1/documents/%d", plan.ID),
			fmt.Sprintf(`{"category_id":%d,"title":"Project Plan","content":"changed"}`, cat.ID),
			withHeader("If-Match", fmt.Sprint(cur.Version)))
		wantStatus(t, rec, http.StatusOK, "")
	}
	content := func() string {
		t.Helper()
		return decodeBody[DocumentResponse](t, e.as("alice", http.MethodGet, fmt.Sprintf("/api/v1/documents/%d", plan.ID), "")).Content
	}

	edit()
	if got = e.importBackup(t, "alice", "skip", backup); got.DocumentsSkipped != 1 || content() != "changed" {
		t.Fatalf("skip: %+v, content %q", got, content())
	}
	if got = e.importBackup(t, "alice", "overwrite", backup); got.DocumentsUpdated != 1 || content() != "# Plan\n" {
		t.Fatalf("overwrite: %+v, content %q", got, content())
	}
	edit()
	if got = e.importBackup(t, "alice", "copy", backup); got.DocumentsCreated != 1 || content() != "changed" {
		t.Fatalf("copy: %+v, content %q", got, content())
	}
	if !e.exists(cat.Slug + "/project-plan-2.md") {
		t.Fatal("copy not written as project-plan-2.md")
	}

	logs := e.logs(t, "alice", "category=document")
	if len(logs) == 0 || logs[0].Action != "backup_import" {
		t.Fatalf("document log = %v", actions(logs))
	}
}

// TestBackupImportForeignZip: a hand-made zip without a manifest; files
// outside the layout are reported and never written.
func TestBackupImportForeignZip(t *testing.T) {
	e := newAccountEnv(t)
	z := makeZip(t, map[string]string{
		"../evil.md":                             "x",
		"top.md":                                 "x",
		"Moje Beleške/notes.txt":                 "x",
		"Moje Beleške/Ideja Jedan.md":            "# Prva ideja\nbody",
		"Moje Beleške/Pod Folder/a.md":           "no heading",
		"Moje Beleške/bin.md":                    "\xff\xfe",
		"Moje Beleške/_drafts/d.md":              "x",
		"Moje Beleške/_attachments/bad name.png": "x",
		"__MACOSX/Moje Beleške/._Ideja Jedan.md": "x",
		".DS_Store":                              "x",
	})
	got := e.importBackup(t, "alice", "", z)
	if got.CategoriesCreated != 1 || got.DocumentsCreated != 2 || got.Failed != 6 {
		t.Fatalf("import = %+v", got)
	}
	reasons := map[string]string{}
	for _, is := range got.Issues {
		reasons[is.Path] = is.Reason
	}
	for _, p := range []string{"../evil.md", "top.md", "Moje Beleške/notes.txt", "Moje Beleške/bin.md", "Moje Beleške/_drafts/d.md", "Moje Beleške/_attachments/bad name.png"} {
		if reasons[p] == "" {
			t.Errorf("no issue for %s: %v", p, got.Issues)
		}
	}
	cats := e.categoriesOf(t, "alice")
	if len(cats) != 1 || cats[0].Name != "Moje Beleške" || cats[0].Slug != "moje-beleske" {
		t.Fatalf("categories = %+v", cats)
	}
	var titles []string
	for _, d := range e.documentsOf(t, "alice", cats[0].ID) {
		titles = append(titles, d.Folder+"|"+d.Slug+"|"+d.Title)
	}
	slices.Sort(titles)
	if !slices.Equal(titles, []string{"pod-folder|a|a", "|ideja-jedan|Prva ideja"}) {
		t.Fatalf("documents = %v", titles)
	}
	if e.exists("../evil.md") || e.exists("evil.md") {
		t.Fatal("path traversal wrote a file")
	}
}

func TestBackupImportRejects(t *testing.T) {
	e := newAccountEnv(t)
	wantStatus(t, e.as("alice", http.MethodPost, "/api/v1/me/backup/import", "not a zip"), http.StatusBadRequest, CodeBadRequest)
	rec := e.as("alice", http.MethodPost, "/api/v1/me/backup/import?conflict=merge", string(makeZip(t, map[string]string{"a/b.md": "x"})))
	wantStatus(t, rec, http.StatusBadRequest, CodeBadRequest)
	if !strings.Contains(rec.Body.String(), "conflict") {
		t.Fatalf("body %s", rec.Body.String())
	}
	wantStatus(t, e.as("alice", http.MethodPost, "/api/v1/me/backup/import", "", noCSRFHeader()), http.StatusForbidden, "")
	if cats := e.categoriesOf(t, "alice"); len(cats) != 0 {
		t.Fatalf("categories = %+v", cats)
	}
}
