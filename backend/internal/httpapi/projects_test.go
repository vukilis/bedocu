package httpapi

import (
	"fmt"
	"net/http"
	"testing"
)

// TestDeprecatedCategoryAliases: every v1 /categories path answers like its
// /projects successor and carries Deprecation and a successor Link.
func TestDeprecatedCategoryAliases(t *testing.T) {
	e := newAdminEnv(t)
	wantStatus(t, e.as("admin", http.MethodPost, "/api/v1/admin/users",
		`{"username":"alice","password":"`+testPassword+`"}`), http.StatusCreated, "")
	e.login(t, "alice", testPassword)

	wantDeprecated := func(t *testing.T, rec interface{ Result() *http.Response }, successor string) {
		t.Helper()
		h := rec.Result().Header
		if h.Get("Deprecation") != "true" {
			t.Fatalf("Deprecation = %q", h.Get("Deprecation"))
		}
		if want := "<" + successor + `>; rel="successor-version"`; h.Get("Link") != want {
			t.Fatalf("Link = %q, want %q", h.Get("Link"), want)
		}
	}

	// Create through the alias.
	rec := e.as("alice", http.MethodPost, "/api/v1/categories", `{"name":"Docs"}`)
	wantStatus(t, rec, http.StatusCreated, "")
	wantDeprecated(t, rec, "/api/v1/projects")
	p := decodeBody[ProjectResponse](t, rec)
	if p.Name != "Docs" || !p.Owned {
		t.Fatalf("created = %+v", p)
	}

	rec = e.as("admin", http.MethodPost, "/api/v1/admin/roles", `{"name":"Team"}`)
	wantStatus(t, rec, http.StatusCreated, "")
	role := decodeBody[RoleResponse](t, rec)

	for _, tc := range []struct{ user, method, old, new, body string }{
		{"alice", http.MethodGet, "/api/v1/categories", "/api/v1/projects", ""},
		{"alice", http.MethodGet, fmt.Sprintf("/api/v1/categories/%d/documents", p.ID), fmt.Sprintf("/api/v1/projects/%d/documents", p.ID), ""},
		{"alice", http.MethodGet, fmt.Sprintf("/api/v1/categories/%d/members", p.ID), fmt.Sprintf("/api/v1/projects/%d/members", p.ID), ""},
		{"admin", http.MethodGet, "/api/v1/admin/categories", "/api/v1/admin/projects", ""},
		{"admin", http.MethodPut, fmt.Sprintf("/api/v1/admin/roles/%d/categories/%d", role.ID, p.ID), fmt.Sprintf("/api/v1/admin/roles/%d/projects/%d", role.ID, p.ID), `{"can_view":true}`},
		// Auth still applies: the admin route stays admin-only.
		{"alice", http.MethodGet, "/api/v1/admin/categories", "/api/v1/admin/projects", ""},
	} {
		t.Run(tc.user+" "+tc.method+" "+tc.old, func(t *testing.T) {
			want := e.as(tc.user, tc.method, tc.new, tc.body)
			if want.Header().Get("Deprecation") != "" {
				t.Fatal("successor route marked deprecated")
			}
			got := e.as(tc.user, tc.method, tc.old, tc.body)
			if got.Code != want.Code || got.Body.String() != want.Body.String() {
				t.Fatalf("alias = %d %s, want %d %s", got.Code, got.Body.String(), want.Code, want.Body.String())
			}
			wantDeprecated(t, got, tc.new)
		})
	}
	wantStatus(t, e.as("alice", http.MethodGet, "/api/v1/admin/categories", ""), http.StatusForbidden, CodeForbidden)
}
