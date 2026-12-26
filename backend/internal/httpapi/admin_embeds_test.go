package httpapi

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/apikeys"
	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/embedproviders"
	"github.com/vukilis/bedocu/internal/embeds"
	"github.com/vukilis/bedocu/internal/rbac"
	"github.com/vukilis/bedocu/internal/shares"
)

type embedEnv struct {
	*notesEnv
	shares *shares.Service
}

// newEmbedEnv: admin, alice and bob, public sharing on, BEDOCU_EMBEDS = env.
func newEmbedEnv(t *testing.T, env ...string) *embedEnv {
	t.Helper()
	e := &embedEnv{notesEnv: newNotesEnv(t)}
	e.shares = shares.NewService(e.db, e.ns, shares.Options{Logger: slog.New(slog.DiscardHandler)})
	e.restart(t, env...)
	return e
}

// restart builds the router again on the same database.
func (e *embedEnv) restart(t *testing.T, env ...string) {
	t.Helper()
	svc, err := embedproviders.New(context.Background(), e.db, env)
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.DiscardHandler)
	cfg := config.Default()
	cfg.Sharing.PublicLinks = true
	cfg.Sharing.PublicRateLimitPerMin = 1000
	spa := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("spa")) })
	e.h = NewRouter(Deps{
		Logger: logger, DB: e.db, Auth: e.svc, Notes: e.ns, RBAC: rbac.New(e.db), Config: &cfg, Shares: e.shares,
		SPA: spa, Audit: e.audit, Embeds: svc, APIKeys: apikeys.New(e.db, logger, time.Now),
	})
}

// frameSrc is the CSP's frame-src value of an anonymous request for path.
func (e *embedEnv) frameSrc(t *testing.T, path string) string {
	t.Helper()
	csp := e.do(http.MethodGet, path, "").Header().Get("Content-Security-Policy")
	if strings.Count(csp, "frame-src") != 1 || !strings.Contains(csp, "frame-ancestors 'none'; ") || !strings.HasPrefix(csp, "default-src 'self'; script-src 'self'; ") {
		t.Fatalf("CSP = %q", csp)
	}
	_, v, _ := strings.Cut(csp, "frame-src ")
	v, _, _ = strings.Cut(v, ";")
	return v
}

func TestAdminEmbeds(t *testing.T) {
	e := newEmbedEnv(t, "youtube")
	const path = "/api/v1/admin/embeds"
	list := func() map[string]EmbedProviderResponse {
		t.Helper()
		rec := e.as("admin", http.MethodGet, path, "")
		wantStatus(t, rec, http.StatusOK, "")
		out := map[string]EmbedProviderResponse{}
		for i, p := range decodeBody[struct {
			Items []EmbedProviderResponse `json:"items"`
		}](t, rec).Items {
			if p.ID != embeds.IDs()[i] {
				t.Fatalf("item %d = %s", i, p.ID)
			}
			out[p.ID] = p
		}
		return out
	}

	got := list()
	if yt := got["youtube"]; len(got) != len(embeds.IDs()) || !yt.Enabled || !yt.FromEnv || yt.Overridden || yt.UpdatedAt != nil || yt.UpdatedBy != nil {
		t.Fatalf("list = %+v", got)
	}
	if v := got["vimeo"]; v.Enabled || v.FromEnv || v.Overridden || v.Label != "Vimeo" {
		t.Fatalf("vimeo = %+v", v)
	}

	rec := e.as("admin", http.MethodPatch, path+"/vimeo", `{"enabled":true}`)
	wantStatus(t, rec, http.StatusOK, "")
	if v := decodeBody[EmbedProviderResponse](t, rec); !v.Enabled || v.FromEnv || !v.Overridden || v.UpdatedAt == nil || v.UpdatedBy == nil || v.UpdatedBy.Username != "admin" {
		t.Fatalf("vimeo on = %+v", v)
	}
	wantStatus(t, e.as("admin", http.MethodPatch, path+"/vimeo", `{"enabled":true}`), http.StatusOK, "") // no change, not logged
	wantStatus(t, e.as("admin", http.MethodPatch, path+"/youtube", `{"enabled":false}`), http.StatusOK, "")
	wantStatus(t, e.as("admin", http.MethodDelete, path+"/youtube", ""), http.StatusNoContent, "")
	wantStatus(t, e.as("admin", http.MethodDelete, path+"/youtube", ""), http.StatusNoContent, "") // nothing to reset
	if yt := list()["youtube"]; !yt.Enabled || yt.Overridden {
		t.Fatalf("youtube after the reset = %+v", yt)
	}

	var log []string
	for _, a := range e.auditEntries(t, "embed_provider") {
		log = append(log, fmt.Sprint(a.Category, " ", a.Action, " ", a.TargetID, " ", a.Meta["provider"], " ", a.Meta["enabled"], " ", a.Meta["reset"]))
	}
	want := []string{
		"admin embed_update vimeo Vimeo true false",
		"admin embed_update youtube YouTube false false",
		"admin embed_update youtube YouTube true true",
	}
	if !slices.Equal(log, want) {
		t.Errorf("audit = %q", log)
	}

	// Refusals.
	for _, body := range []string{`{}`, `{"enabled":null}`, `{"enabled":"yes"}`, ``} {
		wantStatus(t, e.as("admin", http.MethodPatch, path+"/loom", body), http.StatusBadRequest, CodeBadRequest)
	}
	for _, id := range []string{"tiktok", "YouTube", "https:%2F%2Fevil.example"} {
		wantStatus(t, e.as("admin", http.MethodPatch, path+"/"+id, `{"enabled":true}`), http.StatusNotFound, CodeNotFound)
		wantStatus(t, e.as("admin", http.MethodDelete, path+"/"+id, ""), http.StatusNotFound, CodeNotFound)
	}
	key := decodeBody[CreatedAPIKeyResponse](t, e.as("admin", http.MethodPost, "/api/v1/me/api-keys", `{"name":"k","scopes":["me:write"]}`)).Key
	if key == "" {
		t.Fatal("no key")
	}
	for _, r := range []struct{ method, path, body string }{
		{http.MethodGet, path, ""}, {http.MethodPatch, path + "/loom", `{"enabled":true}`}, {http.MethodDelete, path + "/vimeo", ""},
	} {
		wantStatus(t, e.do(r.method, r.path, r.body), http.StatusUnauthorized, "")
		wantStatus(t, e.as("alice", r.method, r.path, r.body), http.StatusForbidden, CodeForbidden)
		wantStatus(t, e.do(r.method, r.path, r.body, withHeader("Authorization", "Bearer "+key)), http.StatusForbidden, CodeSessionRequired)
	}
	if got := list(); got["loom"].Enabled || !got["vimeo"].Enabled {
		t.Errorf("a refused request changed something: %+v", got)
	}
}

// The CSP, the client config and the public share answer follow the
// switches without a restart, and the switches survive one.
func TestEmbedsFollowSwitches(t *testing.T) {
	e := newEmbedEnv(t)
	project := e.createProject(t, "alice", "Docs")
	doc := e.createDocument(t, "alice", project.ID, "Guide", "https://youtu.be/M7lc1UVf-VE")
	share := decodeBody[ShareResponse](t, e.as("alice", http.MethodPost, fmt.Sprintf("/api/v1/documents/%d/shares", doc.ID), `{}`))

	check := func(ids ...string) {
		t.Helper()
		for _, p := range []string{"/", "/s/" + share.Token, "/healthz", "/api/v1/nope", "/api/v1/config"} {
			if got := e.frameSrc(t, p); got != embeds.FrameSrc(ids) {
				t.Errorf("%s: frame-src %q, want %q", p, got, embeds.FrameSrc(ids))
			}
		}
		if got := e.frameSrc(t, "/"); len(ids) == 0 && got != "'none'" {
			t.Errorf("frame-src with everything off = %q", got)
		} else {
			for _, p := range embeds.All() {
				for _, src := range p.FrameSources {
					if slices.Contains(strings.Fields(got), src) != slices.Contains(ids, p.ID) {
						t.Errorf("frame-src %q and %s (%s): on = %v", got, p.ID, src, slices.Contains(ids, p.ID))
					}
				}
			}
		}
		if ids == nil {
			ids = []string{}
		}
		if got := decodeBody[ClientConfig](t, e.as("bob", http.MethodGet, "/api/v1/config", "")).Embeds; got == nil || !slices.Equal(got, ids) {
			t.Errorf("config embeds = %v, want %v", got, ids)
		}
		if got := decodeBody[PublicDocumentResponse](t, e.do(http.MethodGet, "/api/v1/public/shares/"+share.Token, "")).Embeds; got == nil || !slices.Equal(got, ids) {
			t.Errorf("public share embeds = %v, want %v", got, ids)
		}
	}
	set := func(id string, on bool) {
		t.Helper()
		wantStatus(t, e.as("admin", http.MethodPatch, "/api/v1/admin/embeds/"+id, fmt.Sprintf(`{"enabled":%v}`, on)), http.StatusOK, "")
	}

	check()
	set("figma", true)
	check("figma")
	set("googlesheets", true) // not the other two on docs.google.com
	check("figma", "googlesheets")
	set("figma", false)
	check("googlesheets")
	e.restart(t, "figma", "youtube")
	check("youtube", "googlesheets")
	wantStatus(t, e.as("admin", http.MethodDelete, "/api/v1/admin/embeds/figma", ""), http.StatusNoContent, "")
	wantStatus(t, e.as("admin", http.MethodDelete, "/api/v1/admin/embeds/googlesheets", ""), http.StatusNoContent, "")
	check("youtube", "figma")
}

func TestCSPHeaderDoesNotAllocate(t *testing.T) {
	c := &cspHeader{}
	if v := c.value(); !strings.HasSuffix(v, "; frame-src 'none'") {
		t.Fatalf("CSP = %q", v)
	}
	if n := testing.AllocsPerRun(100, func() { _ = c.value() }); n != 0 {
		t.Errorf("%v allocations per response", n)
	}
}
