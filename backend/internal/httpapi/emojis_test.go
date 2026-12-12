package httpapi

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"strings"
	"testing"
)

func TestEmojisAPI(t *testing.T) {
	e := newShareEnv(t, true, 1000)
	post := func(user, name string, img []byte) (int, string, EmojiResponse) {
		t.Helper()
		body, ct := multipartBody(t, "file", "e.png", img)
		rec := e.as(user, http.MethodPost, "/api/v1/admin/emojis?name="+name, body, withHeader("Content-Type", ct))
		var out EmojiResponse
		code := ""
		if rec.Code == http.StatusCreated {
			out = decodeBody[EmojiResponse](t, rec)
		} else {
			code = errorCode(t, rec)
		}
		return rec.Code, code, out
	}

	tests := []struct {
		name, user, emoji string
		img               []byte
		status            int
		code              string
	}{
		{"admin uploads", "admin", "party_parrot", testPNG(t, 300), http.StatusCreated, ""},
		{"not an admin", "alice", "nope", testPNG(t, 8), http.StatusForbidden, ""},
		{"bad name", "admin", "Bad:Name", testPNG(t, 8), http.StatusBadRequest, CodeInvalidName},
		{"empty name", "admin", "", testPNG(t, 8), http.StatusBadRequest, CodeInvalidName},
		{"name taken", "admin", "party_parrot", testPNG(t, 8), http.StatusConflict, CodeEmojiNameTaken},
		{"not an image", "admin", "txt", []byte("plain text, not an image"), http.StatusUnsupportedMediaType, CodeUnsupportedType},
		{"too large", "admin", "big", bytes.Repeat([]byte{0x89}, 70<<10), http.StatusRequestEntityTooLarge, CodeTooLarge},
	}
	var created EmojiResponse
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			status, code, out := post(tc.user, tc.emoji, tc.img)
			if status != tc.status || (tc.code != "" && code != tc.code) {
				t.Fatalf("status %d %q, want %d %q", status, code, tc.status, tc.code)
			}
			if status == http.StatusCreated {
				created = out
			}
		})
	}
	if created.Name != "party_parrot" || !strings.HasPrefix(created.URL, "/api/v1/emojis/party_parrot?v=") || created.CreatedBy == nil {
		t.Fatalf("created = %+v", created)
	}

	// Any user lists and loads them; the stored image fits 128x128.
	rec := e.as("bob", http.MethodGet, "/api/v1/emojis", "")
	wantStatus(t, rec, http.StatusOK, "")
	if l := decodeBody[EmojiList](t, rec); len(l.Items) != 1 || l.Items[0].URL != created.URL {
		t.Fatalf("list = %+v", l)
	}
	rec = e.as("bob", http.MethodGet, created.URL, "")
	wantStatus(t, rec, http.StatusOK, "")
	h := rec.Header()
	if h.Get("Content-Type") != "image/png" || h.Get("X-Content-Type-Options") != "nosniff" ||
		h.Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Fatalf("headers = %v", h)
	}
	img, err := png.Decode(bytes.NewReader(rec.Body.Bytes()))
	if err != nil || img.Bounds() != image.Rect(0, 0, 128, 128) {
		t.Fatalf("image = %v, %v", img.Bounds(), err)
	}
	rec = e.as("bob", http.MethodGet, "/api/v1/emojis/party_parrot", "")
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "public, no-cache" {
		t.Fatalf("unversioned: %d %v", rec.Code, rec.Header())
	}
	wantStatus(t, e.as("bob", http.MethodGet, "/api/v1/emojis/nope", ""), http.StatusNotFound, CodeNotFound)
	wantStatus(t, e.do(http.MethodGet, "/api/v1/emojis", ""), http.StatusUnauthorized, "")

	// Public share: only the emojis the note uses, under the token.
	cat := e.createProject(t, "alice", "Docs")
	doc := e.createDocument(t, "alice", cat.ID, "Fun", "Hi :party_parrot: and :unknown: `:x:`")
	rec = e.as("alice", http.MethodPost, fmt.Sprintf("/api/v1/documents/%d/shares", doc.ID), `{}`)
	wantStatus(t, rec, http.StatusCreated, "")
	token := decodeBody[ShareResponse](t, rec).Token
	rec = e.do(http.MethodGet, "/api/v1/public/shares/"+token, "")
	wantStatus(t, rec, http.StatusOK, "")
	pub := decodeBody[PublicDocumentResponse](t, rec)
	url := pub.Emojis["party_parrot"]
	if len(pub.Emojis) != 1 || !strings.HasPrefix(url, "/api/v1/public/shares/"+token+"/emojis/party_parrot?v=") {
		t.Fatalf("public emojis = %v", pub.Emojis)
	}
	rec = e.do(http.MethodGet, url, "")
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("public emoji: %d %v", rec.Code, rec.Header())
	}
	wantStatus(t, e.do(http.MethodGet, "/api/v1/public/shares/"+token+"/emojis/other", ""), http.StatusNotFound, CodeNotFound)
	wantStatus(t, e.do(http.MethodGet, "/api/v1/public/shares/bad-token/emojis/party_parrot", ""), http.StatusNotFound, "")

	// Delete: admins only.
	del := fmt.Sprintf("/api/v1/admin/emojis/%d", created.ID)
	if rec := e.as("alice", http.MethodDelete, del, ""); rec.Code != http.StatusForbidden {
		t.Fatalf("alice delete: %d", rec.Code)
	}
	wantStatus(t, e.as("admin", http.MethodDelete, del, ""), http.StatusNoContent, "")
	wantStatus(t, e.as("admin", http.MethodDelete, del, ""), http.StatusNotFound, CodeNotFound)
	wantStatus(t, e.as("bob", http.MethodGet, created.URL, ""), http.StatusNotFound, CodeNotFound)

	var actions []string
	for _, a := range e.auditEntries(t, "emoji") {
		actions = append(actions, a.Category+"/"+a.Action+":"+fmt.Sprint(a.Meta["name"]))
	}
	if strings.Join(actions, ",") != "admin/emoji_create:party_parrot,admin/emoji_delete:party_parrot" {
		t.Fatalf("audit = %v", actions)
	}
}
