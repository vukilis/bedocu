package oauthapps

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"image"
	"image/png"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/dbtest"
	"github.com/vukilis/bedocu/internal/db/gen"
)

const (
	callback = "https://app.example.com/cb"
	verifier = "dBjftJeZ4CVP-mBnY1zRkP2oL9qXw3sT5uV7yA0bCdE"
)

type env struct {
	*Service
	db   *db.DB
	dir  string
	t    *testing.T
	time time.Time // the service's clock
	user int64
	app  App
}

func newEnv(t *testing.T) *env {
	t.Helper()
	d := dbtest.Open(t)
	e := &env{db: d, dir: filepath.Join(t.TempDir(), "oauth-logos"), t: t, time: time.UnixMilli(1_700_000_000_000)}
	e.open()
	u, err := d.Write.CreateUser(t.Context(), gen.CreateUserParams{Username: "alice", PasswordHash: "x", Now: 1})
	if err != nil {
		t.Fatal(err)
	}
	e.user = u.ID
	if e.app, _, err = e.Create(t.Context(), e.user, "Notes app", []string{callback}); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *env) open() {
	e.t.Helper()
	s, err := Open(context.Background(), Config{
		DB: e.db, LogoDir: e.dir, MaxLogoBytes: 64 << 10, Logger: slog.New(slog.DiscardHandler), Now: func() time.Time { return e.time },
	})
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { _ = s.Close() })
	e.Service = s
}

// code runs an approved authorization request.
func (e *env) code() string {
	e.t.Helper()
	sum := sha256.Sum256([]byte(verifier))
	q := url.Values{
		"response_type": {"code"}, "client_id": {e.app.ClientID}, "redirect_uri": {callback}, "scope": {"me:read"},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"},
	}
	r, err := e.ParseAuthRequest(e.t.Context(), q.Encode(), func(s string) bool { return s == "me:read" })
	if err != nil {
		e.t.Fatal(err)
	}
	location, _, err := e.Approve(e.t.Context(), r, e.user, "https://docs.example.com", false)
	if err != nil {
		e.t.Fatal(err)
	}
	u, err := url.Parse(location)
	if err != nil {
		e.t.Fatal(err)
	}
	return u.Query().Get("code")
}

func (e *env) count(table string) (n int) {
	e.t.Helper()
	if err := e.db.Reader().QueryRowContext(e.t.Context(), "SELECT COUNT(*) FROM "+table).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func TestCheckRedirectURI(t *testing.T) {
	good := []string{
		"https://app.example.com/cb", "https://app.example.com", "https://app.example.com:8443/cb?tenant=a&b=%20",
		"https://192.0.2.1/cb", "http://localhost/cb", "http://localhost:3000/cb", "http://127.0.0.1:9/", "http://[::1]:3000/cb",
	}
	for _, s := range good {
		if problem := checkRedirectURI(s); problem != "" {
			t.Errorf("%s %s", s, problem)
		}
	}
	bad := []string{
		"", "/cb", "app.example.com/cb", "https:///cb", "https:app.example.com", "https://:443/cb",
		"http://app.example.com/cb", "http://localhost.example.com/cb", "http://127.0.0.1.example.com/", "http://127.0.0.2/cb",
		"HTTPS://app.example.com/cb#", "https://app.example.com/cb#frag", "https://user@app.example.com/cb", "https://user:pw@app.example.com/cb",
		"javascript:alert(1)", "data:text/html,x", "myapp://cb", "ftp://app.example.com/cb", "https://*.example.com/cb",
		"https://app.example.com/a b", "https://app.example.com/\n", "https://app.example.com\\@evil.example.com/", "https://пример.example/cb",
		"https://app.example.com/%zz", "https://app.example.com/" + strings.Repeat("a", MaxRedirectURILen),
	}
	for _, s := range bad {
		if checkRedirectURI(s) == "" {
			t.Errorf("%q accepted", s)
		}
	}
}

func TestCleanRedirectURIs(t *testing.T) {
	got, err := cleanRedirectURIs([]string{" " + callback + " ", "", callback, "http://localhost:3000/cb"})
	if err != nil || strings.Join(got, "|") != callback+"|http://localhost:3000/cb" {
		t.Errorf("%v %v", got, err)
	}
	many := make([]string, MaxRedirectURIs+1)
	for i := range many {
		many[i] = callback + strings.Repeat("a", i)
	}
	var inv *InvalidError
	for _, uris := range [][]string{nil, {" "}, many, {callback, "http://app.example.com"}} {
		if _, err := cleanRedirectURIs(uris); !errors.As(err, &inv) {
			t.Errorf("%v: %v", uris, err)
		}
	}
	if _, err := cleanRedirectURIs(many[:MaxRedirectURIs]); err != nil {
		t.Error(err)
	}
}

func TestCleanName(t *testing.T) {
	for in, want := range map[string]string{" Notes app ": "Notes app", "Белешке č": "Белешке č", strings.Repeat("č", MaxNameLen): strings.Repeat("č", MaxNameLen)} {
		if got, err := cleanName(in); err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	for _, in := range []string{"", "  ", strings.Repeat("a", MaxNameLen+1), "a\nb", "a\x00", "bad\u202eeman", "a\xff"} {
		if got, err := cleanName(in); err == nil {
			t.Errorf("%q accepted as %q", in, got)
		}
	}
}

// TestConcurrentExchange: of simultaneous exchanges of one code at most one
// succeeds, and then the reuse takes its tokens back.
func TestConcurrentExchange(t *testing.T) {
	e := newEnv(t)
	code := e.code()
	var wg sync.WaitGroup
	var mu sync.Mutex
	won := 0
	for range 8 {
		wg.Go(func() {
			tok, err := e.Exchange(context.Background(), e.app, code, callback, verifier)
			var bad *ProtocolError
			mu.Lock()
			defer mu.Unlock()
			if err == nil && tok != nil {
				won++
			} else if !errors.As(err, &bad) || bad.Code != ErrCodeInvalidGrant || bad.Reason != ReasonCodeReused {
				t.Errorf("err = %v", err)
			}
		})
	}
	wg.Wait()
	if n := e.count("oauth_tokens"); won != 1 || n != 0 {
		t.Errorf("%d exchanges succeeded, %d tokens left", won, n)
	}
}

func TestSweep(t *testing.T) {
	e := newEnv(t)
	tok, err := e.Exchange(t.Context(), e.app, e.code(), callback, verifier)
	if err != nil {
		t.Fatal(err)
	}
	sweep := func(codes, tokens int) {
		t.Helper()
		if err := e.Sweep(t.Context()); err != nil {
			t.Fatal(err)
		}
		if c, n := e.count("oauth_codes"), e.count("oauth_tokens"); c != codes || n != tokens {
			t.Errorf("%d codes and %d tokens left, want %d and %d", c, n, codes, tokens)
		}
	}
	sweep(1, 2)
	e.time = e.time.Add(CodeTTL + sweepKeep + time.Second)
	sweep(0, 2)
	e.time = e.time.Add(AccessTokenTTL)
	sweep(0, 1)
	// The refresh token is worth something as long as it lives.
	if _, err := e.Refresh(t.Context(), e.app, tok.Refresh, ""); err != nil {
		t.Fatal(err)
	}
	e.time = e.time.Add(RefreshTokenTTL + sweepKeep + time.Second)
	sweep(0, 0)
	// The user's consent has no end.
	if n := e.count("oauth_grants"); n != 1 {
		t.Errorf("%d grants", n)
	}
}

func TestLogoFiles(t *testing.T) {
	e := newEnv(t)
	var img bytes.Buffer
	if err := png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 600, 300))); err != nil {
		t.Fatal(err)
	}
	files := func() int {
		t.Helper()
		list, err := os.ReadDir(e.dir)
		if err != nil {
			t.Fatal(err)
		}
		return len(list)
	}
	for range 2 {
		if _, err := e.SetLogo(t.Context(), e.app.ID, bytes.NewReader(img.Bytes())); err != nil {
			t.Fatal(err)
		}
	}
	if files() != 1 {
		t.Errorf("%d files after replacing", files())
	}
	if _, err := e.SetLogo(t.Context(), 999, bytes.NewReader(img.Bytes())); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown app: %v", err)
	}
	if _, err := e.SetLogo(t.Context(), e.app.ID, strings.NewReader("<svg/>")); !errors.Is(err, ErrType) {
		t.Errorf("svg: %v", err)
	}
	if _, err := e.SetLogo(t.Context(), e.app.ID, bytes.NewReader(make([]byte, 65<<10))); !errors.Is(err, ErrTooLarge) {
		t.Errorf("large: %v", err)
	}
	// Leftovers of a crash go at the next start, the logo in use stays.
	if err := os.WriteFile(filepath.Join(e.dir, "0123456789abcdef01234567.png"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.open()
	if files() != 1 {
		t.Errorf("%d files after a restart", files())
	}
	_, f, err := e.OpenLogo(t.Context(), e.app.ID)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := png.DecodeConfig(f)
	_ = f.Close()
	if err != nil || cfg.Width != 256 || cfg.Height != 128 {
		t.Errorf("logo %dx%d %v", cfg.Width, cfg.Height, err)
	}
	if _, err := e.Delete(t.Context(), e.app.ID); err != nil {
		t.Fatal(err)
	}
	if files() != 0 {
		t.Errorf("%d files after deleting the app", files())
	}
}
