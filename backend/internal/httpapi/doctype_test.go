package httpapi

import (
	"fmt"
	"net/http"
	"testing"
)

func TestDocumentTypesAPI(t *testing.T) {
	e := newNotesEnv(t)
	p := e.createProject(t, "alice", "Typed")

	// Create: absent type = documentation, each type, invalid → 400.
	tests := []struct {
		name, body string
		status     int
		code, want string
	}{
		{"absent", `{"project_id":%d,"title":"Absent","content":"server"}`, http.StatusCreated, "", "documentation"},
		{"empty", `{"project_id":%d,"title":"Empty","content":"server","type":""}`, http.StatusCreated, "", "documentation"},
		{"documentation", `{"project_id":%d,"title":"Docs","content":"server","type":"documentation"}`, http.StatusCreated, "", "documentation"},
		{"install", `{"project_id":%d,"title":"Install","content":"server","type":"install"}`, http.StatusCreated, "", "install"},
		{"diagram", `{"project_id":%d,"title":"Diagram","content":"server","type":"diagram"}`, http.StatusCreated, "", "diagram"},
		{"invalid", `{"project_id":%d,"title":"Bad","content":"server","type":"recipe"}`, http.StatusBadRequest, CodeInvalidType, ""},
	}
	ids := map[string]int64{}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := e.as("alice", http.MethodPost, "/api/v1/documents", fmt.Sprintf(tt.body, p.ID))
			wantStatus(t, rec, tt.status, tt.code)
			if tt.status != http.StatusCreated {
				return
			}
			d := decodeBody[DocumentResponse](t, rec)
			if d.Type != tt.want {
				t.Fatalf("type = %q, want %q", d.Type, tt.want)
			}
			ids[tt.name] = d.ID
			rec = e.as("alice", http.MethodGet, fmt.Sprintf("/api/v1/documents/%d", d.ID), "")
			wantStatus(t, rec, http.StatusOK, "")
			if g := decodeBody[DocumentResponse](t, rec); g.Type != tt.want {
				t.Fatalf("GET type = %q", g.Type)
			}
		})
	}

	// A type-only change is saved, bumps the version and is audit-logged
	// (also as an autosave); absent type keeps it, invalid is 400.
	docURL := fmt.Sprintf("/api/v1/documents/%d", ids["absent"])
	rec := e.as("alice", http.MethodPut, docURL+"?autosave=1", `{"title":"Absent","content":"server","type":"install"}`, withHeader("If-Match", "1"))
	wantStatus(t, rec, http.StatusOK, "")
	if d := decodeBody[DocumentResponse](t, rec); d.Type != "install" || d.Version != 2 {
		t.Fatalf("type-only update = %q v%d", d.Type, d.Version)
	}
	rec = e.as("alice", http.MethodPut, docURL, `{"title":"Absent","content":"server"}`, withHeader("If-Match", "2"))
	wantStatus(t, rec, http.StatusOK, "")
	if d := decodeBody[DocumentResponse](t, rec); d.Type != "install" {
		t.Fatalf("update without type = %q", d.Type)
	}
	wantStatus(t, e.as("alice", http.MethodPut, docURL, `{"title":"Absent","content":"server","type":"nope"}`, withHeader("If-Match", "2")),
		http.StatusBadRequest, CodeInvalidType)
	var created, retyped bool
	for _, a := range e.auditEntries(t, "document") {
		if a.Action == "create" && a.Meta["title"] == "Install" && a.Meta["type"] == "install" {
			created = true
		}
		if a.Action == "update" && a.Meta["type"] == "install" && a.Meta["old_type"] == "documentation" && a.Meta["autosave"] == true {
			retyped = true
		}
	}
	if !created || !retyped {
		t.Fatalf("audit: create %v, retype %v", created, retyped)
	}

	// Project document list.
	rec = e.as("alice", http.MethodGet, fmt.Sprintf("/api/v1/projects/%d/documents", p.ID), "")
	wantStatus(t, rec, http.StatusOK, "")
	for _, d := range decodeBody[DocumentPage](t, rec).Items {
		if d.ID == ids["diagram"] && d.Type != "diagram" {
			t.Fatalf("list type = %q", d.Type)
		}
	}

	// View-only summary.
	e.grantView(t, "bob", p.ID)
	rec = e.as("bob", http.MethodGet, fmt.Sprintf("/api/v1/documents/%d", ids["diagram"]), "")
	wantStatus(t, rec, http.StatusForbidden, CodeViewOnly)
	if b := decodeBody[ViewOnlyBody](t, rec); b.Document.Type != "diagram" {
		t.Fatalf("view-only type = %q", b.Document.Type)
	}

	// Search ?type=.
	for _, c := range []struct {
		typ  string
		want int
	}{{"", 5}, {"documentation", 2}, {"install", 2}, {"diagram", 1}} {
		rec = e.as("alice", http.MethodGet, "/api/v1/search?q=server&type="+c.typ, "")
		wantStatus(t, rec, http.StatusOK, "")
		page := decodeBody[SearchPage](t, rec)
		if len(page.Items) != c.want {
			t.Fatalf("search type=%q: %d hits, want %d", c.typ, len(page.Items), c.want)
		}
		for _, h := range page.Items {
			if c.typ != "" && h.Type != c.typ {
				t.Fatalf("search type=%q: hit type %q", c.typ, h.Type)
			}
		}
	}
	wantStatus(t, e.as("alice", http.MethodGet, "/api/v1/search?q=server&type=recipe", ""), http.StatusBadRequest, CodeInvalidType)

	// Backlinks.
	e.createDocument(t, "alice", p.ID, "Linker", "[d](diagram.md)")
	rec = e.as("alice", http.MethodGet, fmt.Sprintf("/api/v1/documents/%d/backlinks", ids["diagram"]), "")
	wantStatus(t, rec, http.StatusOK, "")
	if b := decodeBody[BacklinksResponse](t, rec); len(b.Items) != 1 || b.Items[0].Type != "documentation" {
		t.Fatalf("backlinks = %+v", b)
	}

	// Archive list.
	wantStatus(t, e.as("alice", http.MethodDelete, fmt.Sprintf("/api/v1/documents/%d", ids["install"]), ""), http.StatusNoContent, "")
	rec = e.as("alice", http.MethodGet, "/api/v1/archive", "")
	wantStatus(t, rec, http.StatusOK, "")
	if a := decodeBody[struct{ Items []ArchivedDocumentResponse }](t, rec); len(a.Items) != 1 || a.Items[0].Type != "install" {
		t.Fatalf("archive = %+v", a)
	}
}

func TestPublicShareType(t *testing.T) {
	e := newShareEnv(t, true, 1000)
	p := e.createProject(t, "alice", "Docs")
	rec := e.as("alice", http.MethodPost, "/api/v1/documents", fmt.Sprintf(`{"project_id":%d,"title":"Setup","content":"x","type":"install"}`, p.ID))
	wantStatus(t, rec, http.StatusCreated, "")
	doc := decodeBody[DocumentResponse](t, rec)
	rec = e.as("alice", http.MethodPost, fmt.Sprintf("/api/v1/documents/%d/shares", doc.ID), `{}`)
	wantStatus(t, rec, http.StatusCreated, "")
	s := decodeBody[ShareResponse](t, rec)
	rec = e.do(http.MethodGet, "/api/v1/public/shares/"+s.Token, "")
	wantStatus(t, rec, http.StatusOK, "")
	if pub := decodeBody[PublicDocumentResponse](t, rec); pub.Type != "install" {
		t.Fatalf("public type = %q", pub.Type)
	}
}
