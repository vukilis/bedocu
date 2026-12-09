package httpapi

import (
	"fmt"
	"log/slog"
	"net/http"
	"testing"

	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/insights"
	"github.com/vukilis/bedocu/internal/locks"
	"github.com/vukilis/bedocu/internal/notes"
	"github.com/vukilis/bedocu/internal/prefs"
	"github.com/vukilis/bedocu/internal/rbac"
)

// newInsightsEnv is newNotesEnv plus preferences and viewer insights, both
// with defaultOn as the server default of viewer_insights.
func newInsightsEnv(t *testing.T, defaultOn bool) *notesEnv {
	t.Helper()
	e := newNotesEnv(t)
	logger := slog.New(slog.DiscardHandler)
	store, err := notes.OpenStore(e.root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	defaults := config.Default().Defaults
	defaults.ViewerInsights = defaultOn
	e.h = NewRouter(Deps{
		Logger: logger, DB: e.db, Auth: e.svc, RBAC: rbac.New(e.db), Locks: locks.New(),
		Notes:    notes.NewService(e.db, store, notes.Options{MaxVersionsPerDoc: 10, Logger: logger}),
		Prefs:    prefs.NewService(e.db, defaults),
		Insights: insights.NewService(e.db, defaultOn),
	})
	return e
}

func TestViewerInsightsAPI(t *testing.T) {
	e := newInsightsEnv(t, true)
	cat := e.createCategory(t, "alice", "Docs")
	doc := e.createDocument(t, "alice", cat.ID, "Guide", "# Guide")
	base := fmt.Sprintf("/api/v1/documents/%d/views", doc.ID)
	list := func(user string) ViewerInsights {
		t.Helper()
		rec := e.as(user, http.MethodGet, base, "")
		wantStatus(t, rec, http.StatusOK, "")
		return decodeBody[ViewerInsights](t, rec)
	}

	// Recording needs read access; hidden → 404, view-only → 403.
	wantStatus(t, e.as("bob", http.MethodPost, base, ""), http.StatusNotFound, CodeNotFound)
	e.grantView(t, "bob", cat.ID)
	wantStatus(t, e.as("bob", http.MethodPost, base, ""), http.StatusForbidden, "")
	e.grant(t, "bob", cat.ID, false)
	wantStatus(t, e.as("bob", http.MethodPost, base, ""), http.StatusNoContent, "")
	wantStatus(t, e.as("bob", http.MethodPost, base, ""), http.StatusNoContent, "") // within ViewGap
	wantStatus(t, e.as("alice", http.MethodPost, base, ""), http.StatusNoContent, "")

	// Listing needs write access.
	wantStatus(t, e.as("bob", http.MethodGet, base, ""), http.StatusForbidden, CodeForbidden)
	got := list("alice")
	if got.Viewers != 2 || got.Views != 2 || len(got.Items) != 2 || got.NextCursor != nil {
		t.Fatalf("insights = %+v", got)
	}
	for _, v := range got.Items {
		if v.ViewCount != 1 || v.FirstViewedAt == 0 || v.LastViewedAt < v.FirstViewedAt {
			t.Errorf("viewer %+v", v)
		}
	}
	if admin := list("admin"); admin.Viewers != 2 {
		t.Errorf("admin sees %d viewers", admin.Viewers)
	}

	// Paging.
	rec := e.as("alice", http.MethodGet, base+"?limit=1", "")
	wantStatus(t, rec, http.StatusOK, "")
	p1 := decodeBody[ViewerInsights](t, rec)
	if len(p1.Items) != 1 || p1.NextCursor == nil {
		t.Fatalf("page 1 = %+v", p1)
	}
	rec = e.as("alice", http.MethodGet, base+"?limit=1&cursor="+*p1.NextCursor, "")
	wantStatus(t, rec, http.StatusOK, "")
	p2 := decodeBody[ViewerInsights](t, rec)
	if len(p2.Items) != 1 || p2.NextCursor != nil || p2.Items[0].User.ID == p1.Items[0].User.ID {
		t.Fatalf("page 2 = %+v", p2)
	}
	wantStatus(t, e.as("alice", http.MethodGet, base+"?cursor=x", ""), http.StatusBadRequest, CodeBadRequest)

	// Bob opts out: not recorded, his past views are hidden.
	wantStatus(t, e.as("bob", http.MethodPatch, "/api/v1/me/preferences", `{"viewer_insights":false}`), http.StatusOK, "")
	wantStatus(t, e.as("bob", http.MethodPost, base, ""), http.StatusNoContent, "")
	if got := list("alice"); got.Viewers != 1 || got.Items[0].User.Username != "alice" {
		t.Fatalf("after opt-out = %+v", got)
	}
	// Opting back in shows them again.
	wantStatus(t, e.as("bob", http.MethodPatch, "/api/v1/me/preferences", `{"viewerInsights":true}`), http.StatusOK, "")
	if got := list("alice"); got.Viewers != 2 {
		t.Fatalf("after opt-in = %+v", got)
	}

	// Alice opts out: she can't see insights either.
	wantStatus(t, e.as("alice", http.MethodPatch, "/api/v1/me/preferences", `{"viewer_insights":false}`), http.StatusOK, "")
	wantStatus(t, e.as("alice", http.MethodGet, base, ""), http.StatusForbidden, CodeInsightsDisabled)
}

func TestViewerInsightsDefaultOff(t *testing.T) {
	e := newInsightsEnv(t, false)
	cat := e.createCategory(t, "alice", "Docs")
	doc := e.createDocument(t, "alice", cat.ID, "Guide", "# Guide")
	base := fmt.Sprintf("/api/v1/documents/%d/views", doc.ID)

	wantStatus(t, e.as("alice", http.MethodPost, base, ""), http.StatusNoContent, "")
	wantStatus(t, e.as("alice", http.MethodGet, base, ""), http.StatusForbidden, CodeInsightsDisabled)
	wantStatus(t, e.as("admin", http.MethodPatch, "/api/v1/me/preferences", `{"viewer_insights":true}`), http.StatusOK, "")
	wantStatus(t, e.as("admin", http.MethodPost, base, ""), http.StatusNoContent, "")
	rec := e.as("admin", http.MethodGet, base, "")
	wantStatus(t, rec, http.StatusOK, "")
	// Alice's view was never recorded; only the opted-in admin counts.
	if got := decodeBody[ViewerInsights](t, rec); got.Viewers != 1 || got.Items[0].User.Username != "admin" {
		t.Fatalf("insights = %+v", got)
	}
}

func TestPresenceAPI(t *testing.T) {
	e := newInsightsEnv(t, true)
	cat := e.createCategory(t, "alice", "Docs")
	doc := e.createDocument(t, "alice", cat.ID, "Guide", "# Guide")
	base := fmt.Sprintf("/api/v1/documents/%d/presence", doc.ID)
	views := fmt.Sprintf("/api/v1/documents/%d/views", doc.ID)
	const aliceTok, bobTok = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	beat := func(user, token string) []UserRef {
		t.Helper()
		rec := e.as(user, http.MethodPut, base, `{"token":"`+token+`"}`)
		wantStatus(t, rec, http.StatusOK, "")
		return decodeBody[PresenceResponse](t, rec).Online
	}
	names := func(us []UserRef) (out []string) {
		for _, u := range us {
			out = append(out, u.Username)
		}
		return out
	}

	wantStatus(t, e.as("bob", http.MethodPut, base, `{"token":"`+bobTok+`"}`), http.StatusNotFound, CodeNotFound)
	wantStatus(t, e.as("alice", http.MethodPut, base, `{"token":"x"}`), http.StatusBadRequest, CodeBadRequest)
	e.grant(t, "bob", cat.ID, false)

	if got := beat("alice", aliceTok); len(got) != 0 {
		t.Fatalf("alice alone sees %v", names(got))
	}
	// Bob (read-only) is online but sees nobody; alice (writer) sees bob.
	if got := beat("bob", bobTok); len(got) != 0 {
		t.Fatalf("reader sees %v", names(got))
	}
	if got := beat("alice", aliceTok); len(got) != 1 || got[0].Username != "bob" {
		t.Fatalf("alice sees %v", names(got))
	}
	// The viewer list marks online users (bob never recorded a view here, so
	// record one).
	wantStatus(t, e.as("bob", http.MethodPost, views, ""), http.StatusNoContent, "")
	rec := e.as("alice", http.MethodGet, views, "")
	wantStatus(t, rec, http.StatusOK, "")
	if items := decodeBody[ViewerInsights](t, rec).Items; len(items) != 1 || !items[0].Online {
		t.Fatalf("viewers = %+v", items)
	}

	// Another user's token can't take bob offline; his own DELETE can.
	wantStatus(t, e.as("alice", http.MethodDelete, base, "", withHeader(PresenceTokenHeader, bobTok)), http.StatusNoContent, "")
	if got := beat("alice", aliceTok); len(got) != 1 {
		t.Fatalf("after foreign leave alice sees %v", names(got))
	}
	wantStatus(t, e.as("bob", http.MethodDelete, base, "", withHeader(PresenceTokenHeader, bobTok)), http.StatusNoContent, "")
	if got := beat("alice", aliceTok); len(got) != 0 {
		t.Fatalf("after leave alice sees %v", names(got))
	}

	// Opting out takes bob offline at once and keeps him offline.
	beat("bob", bobTok)
	wantStatus(t, e.as("bob", http.MethodPatch, "/api/v1/me/preferences", `{"viewer_insights":false}`), http.StatusOK, "")
	beat("bob", bobTok)
	if got := beat("alice", aliceTok); len(got) != 0 {
		t.Fatalf("opted-out bob shown: %v", names(got))
	}
}
