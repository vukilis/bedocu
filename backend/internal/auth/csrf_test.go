package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCSRF(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	h := CSRF("https://docs.example.com")(ok)

	tests := []struct {
		name    string
		method  string
		host    string
		xrw     string
		origin  string
		referer string
		want    int
	}{
		{"GET passes without headers", http.MethodGet, "app.local", "", "", "", 204},
		{"HEAD passes", http.MethodHead, "app.local", "", "", "", 204},
		{"POST same host", http.MethodPost, "app.local:8080", "bedocu", "http://app.local:8080", "", 204},
		{"POST host case-insensitive", http.MethodPost, "App.Local", "bedocu", "http://app.local", "", 204},
		{"POST base url origin", http.MethodPost, "internal:8080", "bedocu", "https://docs.example.com", "", 204},
		{"POST base url wrong scheme", http.MethodPost, "internal:8080", "bedocu", "http://docs.example.com", "", 403},
		{"POST referer fallback", http.MethodPost, "app.local", "bedocu", "", "http://app.local/login?x=1", 204},
		{"POST null origin uses referer", http.MethodPost, "app.local", "bedocu", "null", "http://app.local/", 204},
		{"POST missing header", http.MethodPost, "app.local", "", "http://app.local", "", 403},
		{"POST wrong header value", http.MethodPost, "app.local", "XMLHttpRequest", "http://app.local", "", 403},
		{"POST foreign origin", http.MethodPost, "app.local", "bedocu", "http://evil.example", "", 403},
		{"POST foreign origin, good referer", http.MethodPost, "app.local", "bedocu", "http://evil.example", "http://app.local/", 403},
		{"POST no origin no referer", http.MethodPost, "app.local", "bedocu", "", "", 403},
		{"POST port mismatch", http.MethodPost, "app.local:8080", "bedocu", "http://app.local:9090", "", 403},
		{"POST non-http origin", http.MethodPost, "app.local", "bedocu", "file://app.local", "", 403},
		{"PUT checked", http.MethodPut, "app.local", "", "", "", 403},
		{"PATCH checked", http.MethodPatch, "app.local", "", "", "", 403},
		{"DELETE checked", http.MethodDelete, "app.local", "bedocu", "http://app.local", "", 204},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(tt.method, "/api/v1/x", nil)
			r.Host = tt.host
			if tt.xrw != "" {
				r.Header.Set(CSRFHeader, tt.xrw)
			}
			if tt.origin != "" {
				r.Header.Set("Origin", tt.origin)
			}
			if tt.referer != "" {
				r.Header.Set("Referer", tt.referer)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, r)
			if rec.Code != tt.want {
				t.Fatalf("status %d, want %d (%s)", rec.Code, tt.want, rec.Body.String())
			}
		})
	}
}
