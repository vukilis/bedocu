package httpapi

import (
	"context"
	"encoding/csv"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/vukilis/bedocu/internal/audit"
)

func TestCSVCell(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"", ""},
		{"alice", "alice"},
		{"=1+1", "'=1+1"},
		{"+x", "'+x"},
		{"-x", "'-x"},
		{"@SUM(A1)", "'@SUM(A1)"},
		{"\tx", "'\tx"},
		{`{"title":"=x"}`, `{"title":"=x"}`},
	} {
		if got := csvCell(tc.in); got != tc.want {
			t.Errorf("csvCell(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestAdminLogsActionFilter(t *testing.T) {
	e := newAccountEnv(t)
	cat := e.createProject(t, "alice", "Notes")
	e.createDocument(t, "alice", cat.ID, "Doc", "x")

	got := actions(e.logs(t, "admin", fmt.Sprintf("admin=1&user_id=%d&category=document&action=create", e.ids["alice"])))
	if !slices.Equal(got, []string{"document/create"}) {
		t.Fatalf("action filter = %v", got)
	}
	// action alone spans areas: project/create and document/create.
	if got := actions(e.logs(t, "admin", "admin=1&action=create")); !slices.Equal(got, []string{"document/create", "project/create"}) {
		t.Fatalf("action=create = %v", got)
	}
	// The user's own log takes it too.
	if got := actions(e.logs(t, "alice", "action=login")); !slices.Equal(got, []string{"auth/login"}) {
		t.Fatalf("own action filter = %v", got)
	}
	wantStatus(t, e.as("admin", http.MethodGet, "/api/v1/admin/logs?action=Bad%20Name", ""), http.StatusBadRequest, CodeBadRequest)
}

func TestAdminLogsExport(t *testing.T) {
	e := newAccountEnv(t)
	cat := e.createProject(t, "alice", "=cmd")
	e.createDocument(t, "alice", cat.ID, "Doc", "x")
	if err := e.audit.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}

	// Admin only, filters validated before anything is written.
	wantStatus(t, e.as("alice", http.MethodGet, "/api/v1/admin/logs/export", ""), http.StatusForbidden, "")
	wantStatus(t, e.as("admin", http.MethodGet, "/api/v1/admin/logs/export?level=fatal", ""), http.StatusBadRequest, CodeBadRequest)

	read := func(query string) [][]string {
		t.Helper()
		rec := e.as("admin", http.MethodGet, "/api/v1/admin/logs/export?"+query, "")
		wantStatus(t, rec, http.StatusOK, "")
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/csv") {
			t.Fatalf("content type %q", ct)
		}
		if cd := rec.Header().Get("Content-Disposition"); !strings.HasPrefix(cd, `attachment; filename="bedocu-logs-`) {
			t.Fatalf("content disposition %q", cd)
		}
		rows, err := csv.NewReader(rec.Body).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) == 0 || !slices.Equal(rows[0], logsCSVHeader) {
			t.Fatalf("header = %v", rows)
		}
		return rows[1:]
	}

	// Same filters as the list: alice's entries, newest first.
	rows := read(fmt.Sprintf("user_id=%d", e.ids["alice"]))
	want := e.logs(t, "admin", fmt.Sprintf("admin=1&user_id=%d", e.ids["alice"]))
	if len(rows) != len(want) {
		t.Fatalf("export has %d rows, list %d", len(rows), len(want))
	}
	for i, r := range rows {
		if r[0] != fmt.Sprint(want[i].ID) || r[3] != "alice" || r[5]+"/"+r[6] != want[i].Category+"/"+want[i].Action {
			t.Fatalf("row %d = %v, want entry %+v", i, r, want[i])
		}
	}
	// The project name in meta starts with "=": the cell is not a formula.
	created := read("category=project&action=create")
	if len(created) != 1 || !strings.Contains(created[0][10], `"=cmd"`) {
		t.Fatalf("project rows = %v", created)
	}
	// Nothing matches: only the header.
	if rows := read("category=attachment"); len(rows) != 0 {
		t.Fatalf("attachment rows = %v", rows)
	}

	// Each export is logged with its filters and row count.
	if err := e.audit.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	ex := e.logs(t, "admin", "admin=1&category=admin&action="+audit.ActionLogsExport)
	if len(ex) != 3 {
		t.Fatalf("export entries = %d, want 3", len(ex))
	}
	m, _ := ex[0].Meta.(map[string]any)
	if m["category"] != "attachment" || m["rows"] != float64(0) {
		t.Fatalf("export meta = %v", ex[0].Meta)
	}
}
