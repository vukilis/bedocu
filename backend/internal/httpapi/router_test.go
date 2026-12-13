package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/vukilis/bedocu/internal/db/dbtest"
)

func TestRouter(t *testing.T) {
	t.Parallel()

	spa := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("spa"))
	})
	h := NewRouter(Deps{SPA: spa})

	tests := []struct {
		name       string
		method     string
		path       string
		wantStatus int
		wantJSON   bool
		wantBody   string // substring
	}{
		{"healthz", http.MethodGet, "/healthz", http.StatusOK, true, `{"status":"ok"}`},
		{"healthz head", http.MethodHead, "/healthz", http.StatusOK, true, ""},
		{"unknown api route", http.MethodGet, "/api/v1/nope", http.StatusNotFound, true, `"code":"not_found"`},
		{"unknown api post", http.MethodPost, "/api/v1/nope/deeper", http.StatusNotFound, true, `"code":"not_found"`},
		{"api root", http.MethodGet, "/api/v1", http.StatusNotFound, true, `"code":"not_found"`},
		{"spa root", http.MethodGet, "/", http.StatusOK, false, "spa"},
		{"spa client route", http.MethodGet, "/some/spa/route", http.StatusOK, false, "spa"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(tt.method, tt.path, nil))

			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d (body %q)", rec.Code, tt.wantStatus, rec.Body.String())
			}
			isJSON := strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json")
			if isJSON != tt.wantJSON {
				t.Fatalf("Content-Type = %q, wantJSON %v", rec.Header().Get("Content-Type"), tt.wantJSON)
			}
			if !strings.Contains(rec.Body.String(), tt.wantBody) {
				t.Fatalf("body = %q, want substring %q", rec.Body.String(), tt.wantBody)
			}
		})
	}
}

func TestRouterNilSPA(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()
	NewRouter(Deps{}).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/x", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestWriteErrorShape(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()
	WriteError(rec, http.StatusConflict, CodeConflict, "stale version")

	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d", rec.Code)
	}
	var got map[string]map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	want := map[string]string{"code": "conflict", "message": "stale version"}
	if len(got) != 1 || got["error"]["code"] != want["code"] || got["error"]["message"] != want["message"] {
		t.Fatalf("body = %v, want {error: %v}", got, want)
	}
}

type fakePinger struct{ err error }

func (f fakePinger) Ping(context.Context) error { return f.err }

func TestHealthzDatabase(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		db         pinger
		wantStatus int
		wantBody   string
	}{
		{"no database", nil, http.StatusOK, `{"status":"ok"}`},
		{"reachable", fakePinger{}, http.StatusOK, `{"status":"ok"}`},
		{"unreachable", fakePinger{errors.New("connection refused")}, http.StatusServiceUnavailable, `{"database":"unreachable","status":"unavailable"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rec := httptest.NewRecorder()
			handleHealthz(tt.db, slog.New(slog.DiscardHandler)).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
			if rec.Code != tt.wantStatus || strings.TrimSpace(rec.Body.String()) != tt.wantBody {
				t.Errorf("got %d %s, want %d %s", rec.Code, rec.Body.String(), tt.wantStatus, tt.wantBody)
			}
		})
	}
}

// A real database: /healthz pings it through the router.
func TestHealthzRouterPingsDB(t *testing.T) {
	t.Parallel()
	d := dbtest.Open(t)
	rec := httptest.NewRecorder()
	NewRouter(Deps{DB: d}).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
}
