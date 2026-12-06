// Package web serves the embedded single-page frontend built by Vite.
package web

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"
)

// dist is filled by `pnpm build` (Vite outDir). It always contains .gitkeep so
// the embed directive compiles before the frontend has been built.
//
//go:embed all:dist
var dist embed.FS

const (
	indexFile    = "index.html"
	assetsPrefix = "assets/"

	cacheImmutable = "public, max-age=31536000, immutable"
	cacheNoCache   = "no-cache"
	// Non-hashed public files (favicon, robots.txt, ...) may change between releases.
	cacheShort = "public, max-age=3600"
)

// FS returns the embedded dist directory as an fs.FS rooted at dist/.
func FS() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil { // only possible if the embed directive is broken
		panic(fmt.Sprintf("web: dist sub-fs: %v", err))
	}
	return sub
}

// Handler serves the embedded frontend.
func Handler() (http.Handler, error) {
	return NewHandler(FS())
}

// file is the precomputed metadata of a static file; br/gz are its
// precompressed siblings. Content is opened from the FS per request (embed
// files are seekable, so nothing is copied onto the heap).
type file struct {
	name        string
	etag        string
	size        int64
	contentType string
	cache       string
	br, gz      *file
}

type handler struct {
	fsys  fs.FS
	files map[string]*file
	index *file
}

// NewHandler builds an SPA handler over fsys. All files are hashed once up front
// (for ETags), so requests only do a map lookup plus an Open. If fsys has no index.html (the
// frontend hasn't been built), every request gets 503.
func NewHandler(fsys fs.FS) (http.Handler, error) {
	h := &handler{fsys: fsys, files: map[string]*file{}}
	err := fs.WalkDir(fsys, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || strings.HasPrefix(d.Name(), ".") {
			return nil
		}
		etag, size, err := hashFile(fsys, name)
		if err != nil {
			return err
		}
		h.files[name] = &file{
			name:        name,
			etag:        etag,
			size:        size,
			contentType: contentType(name),
			cache:       cacheControl(name),
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("web: walk dist: %w", err)
	}
	// Link precompressed siblings to their originals. Variants keep the
	// original's content type and cache policy.
	for name, f := range h.files {
		for _, enc := range []string{".br", ".gz"} {
			v, ok := h.files[name+enc]
			if !ok {
				continue
			}
			v.contentType, v.cache = f.contentType, f.cache
			if enc == ".br" {
				f.br = v
			} else {
				f.gz = v
			}
		}
	}
	h.index = h.files[indexFile]
	return h, nil
}

// hashFile returns a strong ETag derived from the file's SHA-256, and its size.
func hashFile(fsys fs.FS, name string) (string, int64, error) {
	f, err := fsys.Open(name)
	if err != nil {
		return "", 0, fmt.Errorf("open %s: %w", name, err)
	}
	defer f.Close()
	sum := sha256.New()
	n, err := io.Copy(sum, f)
	if err != nil {
		return "", 0, fmt.Errorf("hash %s: %w", name, err)
	}
	return `"` + base64.RawURLEncoding.EncodeToString(sum.Sum(nil)[:12]) + `"`, n, nil
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if h.index == nil {
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "frontend not built: run `just build`", http.StatusServiceUnavailable)
		return
	}

	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if name == "" {
		name = indexFile
	}
	f, ok := h.files[name]
	if !ok {
		// A missing hashed asset is a real 404 (stale tab after a deploy);
		// answering with HTML would only produce a confusing MIME error.
		if strings.HasPrefix(name, assetsPrefix) {
			http.NotFound(w, r)
			return
		}
		f = h.index // SPA fallback: client-side route
	}
	h.serve(w, r, f)
}

func (h *handler) serve(w http.ResponseWriter, r *http.Request, f *file) {
	hdr := w.Header()
	if f.br != nil || f.gz != nil {
		hdr.Add("Vary", "Accept-Encoding")
		ae := r.Header.Get("Accept-Encoding")
		switch {
		case f.br != nil && acceptsEncoding(ae, "br"):
			hdr.Set("Content-Encoding", "br")
			f = f.br
		case f.gz != nil && acceptsEncoding(ae, "gzip"):
			hdr.Set("Content-Encoding", "gzip")
			f = f.gz
		}
	}
	hdr.Set("Content-Type", f.contentType)
	hdr.Set("Cache-Control", f.cache)
	hdr.Set("ETag", f.etag)
	hdr.Set("X-Content-Type-Options", "nosniff")

	content, err := h.open(f.name)
	if err != nil {
		for _, k := range []string{"Content-Encoding", "ETag", "Cache-Control"} {
			hdr.Del(k)
		}
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if c, ok := content.(io.Closer); ok {
		defer c.Close()
	}
	// ServeContent omits Content-Length when Content-Encoding is set (to stay
	// correct for range requests); set it for full responses to avoid chunking.
	// It is dropped again for 304s and replaced for 206s.
	if hdr.Get("Content-Encoding") != "" && r.Header.Get("Range") == "" {
		hdr.Set("Content-Length", strconv.FormatInt(f.size, 10))
	}
	http.ServeContent(w, r, "", time.Time{}, content)
}

func (h *handler) open(name string) (io.ReadSeeker, error) {
	f, err := h.fsys.Open(name)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", name, err)
	}
	if rs, ok := f.(io.ReadSeeker); ok {
		return struct {
			io.ReadSeeker
			io.Closer
		}{rs, f}, nil
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	return bytes.NewReader(data), nil
}

// acceptsEncoding reports whether the Accept-Encoding header value allows enc
// (exact token or "*", with q != 0).
func acceptsEncoding(header, enc string) bool {
	for part := range strings.SplitSeq(header, ",") {
		token, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		token = strings.TrimSpace(token)
		if !strings.EqualFold(token, enc) && token != "*" {
			continue
		}
		if q, ok := strings.CutPrefix(strings.ReplaceAll(params, " ", ""), "q="); ok && isZeroQ(q) {
			if token == "*" {
				continue
			}
			return false
		}
		return true
	}
	return false
}

func isZeroQ(q string) bool {
	v, err := strconv.ParseFloat(q, 64)
	return err == nil && v == 0
}

// Types the Go builtin table lacks; distroless has no /etc/mime.types.
var extraTypes = map[string]string{
	".woff2":       "font/woff2",
	".woff":        "font/woff",
	".ttf":         "font/ttf",
	".otf":         "font/otf",
	".ico":         "image/x-icon",
	".txt":         "text/plain; charset=utf-8",
	".map":         "application/json",
	".webmanifest": "application/manifest+json",
}

func contentType(name string) string {
	ext := strings.ToLower(path.Ext(name))
	if t, ok := extraTypes[ext]; ok {
		return t
	}
	if t := mime.TypeByExtension(ext); t != "" {
		return t
	}
	return "application/octet-stream"
}

func cacheControl(name string) string {
	switch {
	case strings.HasPrefix(name, assetsPrefix):
		return cacheImmutable
	case name == indexFile:
		return cacheNoCache
	default:
		return cacheShort
	}
}
