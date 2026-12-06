package auth

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestTokenRoundTrip(t *testing.T) {
	tok, hash, err := NewToken()
	if err != nil {
		t.Fatal(err)
	}
	if len(tok) != 43 || len(hash) != 32 {
		t.Fatalf("token len %d, hash len %d", len(tok), len(hash))
	}
	got, err := HashToken(tok)
	if err != nil || !bytes.Equal(got, hash) {
		t.Fatalf("HashToken mismatch: %v", err)
	}
	tok2, _, _ := NewToken()
	if tok == tok2 {
		t.Fatal("tokens not random")
	}

	for _, bad := range []string{"", "abc", tok + "A", tok[:42] + "=", "+" + tok[1:]} {
		if _, err := HashToken(bad); err == nil {
			t.Errorf("HashToken(%q) should fail", bad)
		}
	}
}

func TestSessionCookieFlags(t *testing.T) {
	for _, secure := range []bool{false, true} {
		rec := httptest.NewRecorder()
		now := time.Now()
		SetSessionCookie(rec, "tok", now, now.Add(time.Hour), secure)
		cs := rec.Result().Cookies()
		if len(cs) != 1 {
			t.Fatalf("want 1 cookie, got %d", len(cs))
		}
		c := cs[0]
		if c.Name != CookieName || c.Value != "tok" || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode ||
			c.Path != "/" || c.Secure != secure || c.MaxAge != 3600 {
			t.Fatalf("bad cookie %+v", c)
		}

		rec = httptest.NewRecorder()
		ClearSessionCookie(rec, secure)
		c = rec.Result().Cookies()[0]
		if c.MaxAge != -1 || c.Value != "" {
			t.Fatalf("bad clear cookie %+v", c)
		}
	}
}
