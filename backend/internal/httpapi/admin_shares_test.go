package httpapi

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

// Admin → Public links: status/project/creator filters, bulk revoke and
// changing the expiry of a live link.
func TestAdminSharesFiltersBulkAndExpiry(t *testing.T) {
	e := newShareEnv(t, true, 1000)
	docs := e.createProject(t, "alice", "Docs")
	other := e.createProject(t, "bob", "Other")
	mk := func(user string, projectID int64, title, body string) ShareResponse {
		t.Helper()
		d := e.createDocument(t, user, projectID, title, "x")
		rec := e.as(user, http.MethodPost, fmt.Sprintf("/api/v1/documents/%d/shares", d.ID), body)
		wantStatus(t, rec, http.StatusCreated, "")
		return decodeBody[ShareResponse](t, rec)
	}
	live := mk("alice", docs.ID, "Live", `{}`)
	expiring := mk("alice", docs.ID, "Expiring", `{"expires_in_days":1}`)
	revoked := mk("alice", docs.ID, "Revoked", `{"expires_in_days":30}`)
	bobs := mk("bob", other.ID, "Bobs", `{}`)
	wantStatus(t, e.as("admin", http.MethodDelete, fmt.Sprintf("/api/v1/admin/shares/%d", revoked.ID), ""), http.StatusNoContent, "")
	*e.clock = e.clock.Add(25 * time.Hour) // "Expiring" is past its expiry, not swept yet

	list := func(q string) []int64 {
		t.Helper()
		rec := e.as("admin", http.MethodGet, "/api/v1/admin/shares"+q, "")
		wantStatus(t, rec, http.StatusOK, "")
		var ids []int64
		for _, it := range decodeBody[struct{ Items []AdminShareResponse }](t, rec).Items {
			ids = append(ids, it.ID)
		}
		return ids
	}
	ids := func(s ...ShareResponse) []int64 {
		out := make([]int64, len(s))
		for i, x := range s {
			out[i] = x.ID
		}
		return out
	}
	for _, tc := range []struct {
		q    string
		want []int64
	}{
		{"", ids(bobs, live)},
		{"?status=live", ids(bobs, live)},
		{"?status=expired", ids(expiring)},
		{"?status=revoked", ids(revoked)},
		{fmt.Sprintf("?project_id=%d", docs.ID), ids(live)},
		{fmt.Sprintf("?created_by=%d", e.ids["bob"]), ids(bobs)},
		{fmt.Sprintf("?status=revoked&created_by=%d", e.ids["bob"]), nil},
	} {
		if got := list(tc.q); fmt.Sprint(got) != fmt.Sprint(tc.want) {
			t.Errorf("list %q = %v, want %v", tc.q, got, tc.want)
		}
	}
	// The sweep revokes at expires_at: still "expired", not "revoked".
	if _, err := e.shares.ExpireDue(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := list("?status=expired"); fmt.Sprint(got) != fmt.Sprint(ids(expiring)) {
		t.Errorf("expired after sweep = %v", got)
	}
	wantStatus(t, e.as("admin", http.MethodGet, "/api/v1/admin/shares?status=old", ""), http.StatusBadRequest, CodeBadRequest)
	wantStatus(t, e.as("admin", http.MethodGet, "/api/v1/admin/shares?project_id=x", ""), http.StatusBadRequest, CodeBadRequest)

	// Expiry: live links only, future times only, null = never.
	patch := func(id int64, body string) int {
		return e.as("admin", http.MethodPatch, fmt.Sprintf("/api/v1/admin/shares/%d", id), body).Code
	}
	future := e.clock.Add(48 * time.Hour).UnixMilli()
	past := e.clock.Add(-time.Hour).UnixMilli()
	for _, tc := range []struct {
		id   int64
		body string
		want int
	}{
		{live.ID, fmt.Sprintf(`{"expires_at":%d}`, future), http.StatusOK},
		{live.ID, fmt.Sprintf(`{"expires_at":%d}`, past), http.StatusBadRequest},
		{expiring.ID, `{"expires_at":null}`, http.StatusNotFound},
		{revoked.ID, `{"expires_at":null}`, http.StatusNotFound},
		{9999, `{"expires_at":null}`, http.StatusNotFound},
	} {
		if got := patch(tc.id, tc.body); got != tc.want {
			t.Errorf("patch %d %s = %d, want %d", tc.id, tc.body, got, tc.want)
		}
	}
	wantStatus(t, e.as("alice", http.MethodPatch, fmt.Sprintf("/api/v1/admin/shares/%d", live.ID), `{"expires_at":null}`), http.StatusForbidden, "")
	*e.clock = e.clock.Add(72 * time.Hour)
	if got := list(""); fmt.Sprint(got) != fmt.Sprint(ids(bobs)) {
		t.Errorf("live after new expiry passed = %v", got)
	}

	// Bulk revoke: each link on its own.
	rec := e.as("admin", http.MethodPost, "/api/v1/admin/shares/revoke", fmt.Sprintf(`{"ids":[%d,%d,%d]}`, bobs.ID, live.ID, bobs.ID))
	wantStatus(t, rec, http.StatusOK, "")
	res := decodeBody[struct{ Items []ShareBulkResult }](t, rec).Items
	if len(res) != 2 || !res[0].OK || res[1].OK || res[1].Error != CodeNotFound {
		t.Fatalf("bulk = %+v", res)
	}
	if got := list(""); len(got) != 0 {
		t.Errorf("live after bulk = %v", got)
	}
	wantStatus(t, e.as("admin", http.MethodPost, "/api/v1/admin/shares/revoke", `{"ids":[]}`), http.StatusBadRequest, CodeBadRequest)
	wantStatus(t, e.as("alice", http.MethodPost, "/api/v1/admin/shares/revoke", `{"ids":[1]}`), http.StatusForbidden, "")
	if n := e.auditCount(t, "admin", "share_update"); n != 1 {
		t.Errorf("share_update entries = %d", n)
	}
	if n := e.auditCount(t, "admin", "share_revoke"); n != 2 {
		t.Errorf("share_revoke entries = %d", n)
	}
}
