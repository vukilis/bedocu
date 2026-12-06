package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func testFS() fstest.MapFS {
	return fstest.MapFS{
		"index.html":                 {Data: []byte("<!doctype html><title>bedocu</title>")},
		"favicon.svg":                {Data: []byte("<svg/>")},
		"assets/index-abc123.js":     {Data: []byte("console.log(1)")},
		"assets/index-abc123.js.br":  {Data: []byte("BR")},
		"assets/index-abc123.js.gz":  {Data: []byte("GZ")},
		"assets/style-def456.css":    {Data: []byte("body{}")},
		"assets/style-def456.css.gz": {Data: []byte("GZCSS")},
		"assets/font-1.woff2":        {Data: []byte("woff2")},
		".gitkeep":                   {Data: nil},
	}
}

func TestHandler(t *testing.T) {
	t.Parallel()
	h, err := NewHandler(testFS())
	if err != nil {
		t.Fatal(err)
	}

	const (
		html = "text/html; charset=utf-8"
		js   = "text/javascript; charset=utf-8"
	)
	tests := []struct {
		name         string
		method       string
		path         string
		acceptEnc    string
		wantStatus   int
		wantBody     string
		wantType     string
		wantCache    string
		wantEncoding string
		wantVary     bool
	}{
		{"root is index", http.MethodGet, "/", "", 200, "<!doctype html>", html, cacheNoCache, "", false},
		{"index explicit", http.MethodGet, "/index.html", "", 200, "<!doctype html>", html, cacheNoCache, "", false},
		{"spa fallback", http.MethodGet, "/some/spa/route", "", 200, "<!doctype html>", html, cacheNoCache, "", false},
		{"spa fallback dotted", http.MethodGet, "/docs/v1.2", "", 200, "<!doctype html>", html, cacheNoCache, "", false},
		{"traversal stays inside", http.MethodGet, "/../../etc/passwd", "", 200, "<!doctype html>", html, cacheNoCache, "", false},
		{"public file", http.MethodGet, "/favicon.svg", "", 200, "<svg/>", "image/svg+xml", cacheShort, "", false},
		{"asset identity", http.MethodGet, "/assets/index-abc123.js", "", 200, "console.log(1)", js, cacheImmutable, "", true},
		{"asset brotli", http.MethodGet, "/assets/index-abc123.js", "gzip, deflate, br", 200, "BR", js, cacheImmutable, "br", true},
		{"asset gzip", http.MethodGet, "/assets/index-abc123.js", "gzip", 200, "GZ", js, cacheImmutable, "gzip", true},
		{"asset br refused", http.MethodGet, "/assets/index-abc123.js", "br;q=0, gzip", 200, "GZ", js, cacheImmutable, "gzip", true},
		{"asset wildcard", http.MethodGet, "/assets/index-abc123.js", "*", 200, "BR", js, cacheImmutable, "br", true},
		{"asset gz only", http.MethodGet, "/assets/style-def456.css", "br, gzip", 200, "GZCSS", "text/css; charset=utf-8", cacheImmutable, "gzip", true},
		{"font type", http.MethodGet, "/assets/font-1.woff2", "", 200, "woff2", "font/woff2", cacheImmutable, "", false},
		{"missing asset is 404", http.MethodGet, "/assets/gone-000.js", "", 404, "404", "text/plain; charset=utf-8", "", "", false},
		{"dotfile hidden", http.MethodGet, "/.gitkeep", "", 200, "<!doctype html>", html, cacheNoCache, "", false},
		{"head", http.MethodHead, "/", "", 200, "", html, cacheNoCache, "", false},
		{"post rejected", http.MethodPost, "/", "", 405, "method not allowed", "text/plain; charset=utf-8", "", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			req := httptest.NewRequest(tt.method, tt.path, nil)
			if tt.acceptEnc != "" {
				req.Header.Set("Accept-Encoding", tt.acceptEnc)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if body := rec.Body.String(); !strings.Contains(body, tt.wantBody) || (tt.method == http.MethodHead && body != "") {
				t.Errorf("body = %q, want substring %q", body, tt.wantBody)
			}
			if got := rec.Header().Get("Content-Type"); got != tt.wantType {
				t.Errorf("Content-Type = %q, want %q", got, tt.wantType)
			}
			if got := rec.Header().Get("Cache-Control"); got != tt.wantCache {
				t.Errorf("Cache-Control = %q, want %q", got, tt.wantCache)
			}
			if got := rec.Header().Get("Content-Encoding"); got != tt.wantEncoding {
				t.Errorf("Content-Encoding = %q, want %q", got, tt.wantEncoding)
			}
			if got := rec.Header().Get("Vary") == "Accept-Encoding"; got != tt.wantVary {
				t.Errorf("Vary = %q, wantVary %v", rec.Header().Get("Vary"), tt.wantVary)
			}
		})
	}
}

func TestHandlerETag(t *testing.T) {
	t.Parallel()
	h, err := NewHandler(testFS())
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	etag := rec.Header().Get("ETag")
	if etag == "" {
		t.Fatal("missing ETag")
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("If-None-Match", etag)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotModified {
		t.Fatalf("status = %d, want 304", rec.Code)
	}

	// Precompressed responses carry their own Content-Length (no chunking).
	req = httptest.NewRequest(http.MethodGet, "/assets/index-abc123.js", nil)
	req.Header.Set("Accept-Encoding", "br")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if got := rec.Header().Get("Content-Length"); got != "2" {
		t.Fatalf("br Content-Length = %q, want 2", got)
	}

	// Encoded variants must carry a different ETag than the identity body.
	req = httptest.NewRequest(http.MethodGet, "/assets/index-abc123.js", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	req.Header.Set("Accept-Encoding", "br")
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req)
	if rec.Header().Get("ETag") == rec2.Header().Get("ETag") {
		t.Fatal("identity and br variants share an ETag")
	}
}

func TestHandlerNotBuilt(t *testing.T) {
	t.Parallel()
	h, err := NewHandler(fstest.MapFS{".gitkeep": {}})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"/", "/assets/x.js", "/route"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "frontend not built") {
			t.Errorf("%s: status = %d body = %q, want 503 frontend not built", p, rec.Code, rec.Body.String())
		}
	}
}

func TestEmbeddedFSLoads(t *testing.T) {
	t.Parallel()
	if _, err := Handler(); err != nil {
		t.Fatal(err)
	}
}

func TestAcceptsEncoding(t *testing.T) {
	t.Parallel()
	tests := []struct {
		header, enc string
		want        bool
	}{
		{"", "br", false},
		{"br", "br", true},
		{"gzip, deflate, br, zstd", "br", true},
		{"BR", "br", true},
		{"br;q=0", "br", false},
		{"br; q=0.0", "br", false},
		{"br;q=0.5", "br", true},
		{"*", "gzip", true},
		{"*;q=0", "gzip", false},
		{"gzip;q=0, *", "gzip", false},
		{"brotli", "br", false},
	}
	for _, tt := range tests {
		if got := acceptsEncoding(tt.header, tt.enc); got != tt.want {
			t.Errorf("acceptsEncoding(%q, %q) = %v, want %v", tt.header, tt.enc, got, tt.want)
		}
	}
}
