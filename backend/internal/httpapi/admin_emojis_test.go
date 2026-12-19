package httpapi

import (
	"archive/zip"
	"bytes"
	"fmt"
	"net/http"
	"testing"

	"github.com/vukilis/bedocu/internal/emojis"
)

func (e *shareEnv) uploadEmoji(t *testing.T, name string) EmojiResponse {
	t.Helper()
	body, ct := multipartBody(t, "file", "e.png", testPNG(t, 8))
	rec := e.as("admin", http.MethodPost, "/api/v1/admin/emojis?name="+name, body, withHeader("Content-Type", ct))
	wantStatus(t, rec, http.StatusCreated, "")
	return decodeBody[EmojiResponse](t, rec)
}

func (e *shareEnv) adminEmojis(t *testing.T) map[string]AdminEmojiResponse {
	t.Helper()
	rec := e.as("admin", http.MethodGet, "/api/v1/admin/emojis", "")
	wantStatus(t, rec, http.StatusOK, "")
	out := map[string]AdminEmojiResponse{}
	for _, it := range decodeBody[struct{ Items []AdminEmojiResponse }](t, rec).Items {
		out[it.Name] = it
	}
	return out
}

func TestAdminEmojisUsageAndRename(t *testing.T) {
	e := newShareEnv(t, true, 1000)
	party := e.uploadEmoji(t, "party")
	e.uploadEmoji(t, "x_")
	e.uploadEmoji(t, "unused")
	p := e.createProject(t, "alice", "Docs")
	e.createDocument(t, "alice", p.ID, "One", "Hi :party: :party: and :x_:")
	e.createDocument(t, "alice", p.ID, "Two", "**:party:**")
	arch := e.createDocument(t, "alice", p.ID, "Three", ":party:")
	wantStatus(t, e.as("alice", http.MethodDelete, fmt.Sprintf("/api/v1/documents/%d", arch.ID), ""), http.StatusNoContent, "")

	list := e.adminEmojis(t)
	for name, want := range map[string]int64{"party": 2, "x_": 1, "unused": 0} {
		if list[name].UsageCount != want {
			t.Errorf("%s usage = %d, want %d", name, list[name].UsageCount, want)
		}
	}
	wantStatus(t, e.as("alice", http.MethodGet, "/api/v1/admin/emojis", ""), http.StatusForbidden, "")

	// Rename: same rules as upload; notes keep the old text.
	url := fmt.Sprintf("/api/v1/admin/emojis/%d", party.ID)
	for _, tc := range []struct {
		body   string
		status int
		code   string
	}{
		{`{"name":"Bad Name"}`, http.StatusBadRequest, CodeInvalidName},
		{`{"name":"123"}`, http.StatusBadRequest, CodeInvalidName},
		{`{"name":"unused"}`, http.StatusConflict, CodeEmojiNameTaken},
		{`{"name":"party"}`, http.StatusOK, ""},
		{`{"name":"tada"}`, http.StatusOK, ""},
	} {
		wantStatus(t, e.as("admin", http.MethodPatch, url, tc.body), tc.status, tc.code)
	}
	wantStatus(t, e.as("admin", http.MethodPatch, "/api/v1/admin/emojis/999", `{"name":"zzz"}`), http.StatusNotFound, CodeNotFound)
	wantStatus(t, e.as("alice", http.MethodPatch, url, `{"name":"zzz"}`), http.StatusForbidden, "")
	list = e.adminEmojis(t)
	if _, ok := list["party"]; ok || list["tada"].UsageCount != 0 || list["tada"].ID != party.ID {
		t.Errorf("after rename = %+v", list)
	}
	wantStatus(t, e.as("bob", http.MethodGet, "/api/v1/emojis/tada", ""), http.StatusOK, "")
	if n := e.auditCount(t, "admin", "emoji_rename"); n != 1 {
		t.Errorf("emoji_rename entries = %d", n)
	}
}

func zipOf(t *testing.T, files map[string][]byte) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, b := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(b); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func TestAdminEmojisImport(t *testing.T) {
	e := newShareEnv(t, true, 1000)
	e.uploadEmoji(t, "taken")
	body := zipOf(t, map[string][]byte{
		"pack/Party Parrot.PNG":  testPNG(t, 8),
		"pack/taken.png":         testPNG(t, 8),
		"pack/readme.txt":        []byte("hi"),
		"pack/broken.gif":        []byte("not a gif"),
		"pack/123.png":           testPNG(t, 8),
		"__MACOSX/pack/._x.png":  []byte("junk"),
		"pack/.hidden.png":       testPNG(t, 8),
		"pack/huge.webp":         bytes.Repeat([]byte{1}, 70<<10),
		"other/thumbs-up+1.jpeg": testPNG(t, 8), // sniffed, not trusted by extension
	})
	rec := e.as("admin", http.MethodPost, "/api/v1/admin/emojis/import", body, withHeader("Content-Type", "application/zip"))
	wantStatus(t, rec, http.StatusOK, "")
	res := decodeBody[emojis.ImportResult](t, rec)
	created := map[string]bool{}
	for _, n := range res.Created {
		created[n] = true
	}
	if len(res.Created) != 2 || !created["party_parrot"] || !created["thumbs-up+1"] {
		t.Errorf("created = %v", res.Created)
	}
	if len(res.Skipped) != 1 || res.Skipped[0].Name != "taken" {
		t.Errorf("skipped = %+v", res.Skipped)
	}
	issues := map[string]string{}
	for _, i := range res.Issues {
		issues[i.File] = i.Error
	}
	for _, f := range []string{"pack/readme.txt", "pack/broken.gif", "pack/123.png", "pack/huge.webp"} {
		if issues[f] == "" {
			t.Errorf("no issue for %s: %+v", f, res.Issues)
		}
	}
	if len(res.Issues) != 4 {
		t.Errorf("issues = %+v", res.Issues)
	}
	if n := len(e.adminEmojis(t)); n != 3 {
		t.Errorf("emojis = %d", n)
	}
	wantStatus(t, e.as("admin", http.MethodPost, "/api/v1/admin/emojis/import", "not a zip"), http.StatusBadRequest, CodeBadRequest)
	wantStatus(t, e.as("alice", http.MethodPost, "/api/v1/admin/emojis/import", body), http.StatusForbidden, "")
	if n := e.auditCount(t, "admin", "emoji_import"); n != 1 {
		t.Errorf("emoji_import entries = %d", n)
	}
}

func TestEmojiImportName(t *testing.T) {
	for in, want := range map[string]string{
		"Party Parrot.png": "party_parrot", "a/b/thumbs-up+1.GIF": "thumbs-up+1", "__x__.png": "x",
		"Ćevapi!!.webp": "evapi", "...png": "", "a  -  b.png": "a_-_b",
		"0123456789012345678901234567890123456789.png": "01234567890123456789012345678901",
	} {
		if got := emojis.ImportName(in); got != want {
			t.Errorf("ImportName(%q) = %q, want %q", in, got, want)
		}
	}
}
