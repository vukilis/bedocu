package main

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunDispatch(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		args       []string
		wantErr    string
		wantUsage  bool
		wantStdout string
	}{
		{"no command", nil, "missing command", true, ""},
		{"unknown", []string{"frobnicate"}, `unknown command "frobnicate"`, true, ""},
		{"help", []string{"help"}, "", false, "Usage: bedocu"},
		{"version", []string{"version"}, "", false, "bedocu dev (built unknown)"},
		{"reset-admin bad flag", []string{"reset-admin", "-nope"}, "flag provided but not defined", true, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			err := run(context.Background(), tt.args, &stdout, &stderr)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("err = %v, want %q", err, tt.wantErr)
			}
			if tt.wantUsage != errors.Is(err, errUsage) {
				t.Fatalf("errors.Is(err, errUsage) = %v, want %v", !tt.wantUsage, tt.wantUsage)
			}
			if !strings.Contains(stdout.String(), tt.wantStdout) {
				t.Fatalf("stdout = %q, want %q", stdout.String(), tt.wantStdout)
			}
		})
	}
}

func TestProbe(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		status  int
		body    string
		wantErr string
	}{
		{"ok", http.StatusOK, `{"status":"ok"}`, ""},
		{"unhealthy", http.StatusServiceUnavailable, "", "returned 503"},
		{"database unreachable", http.StatusServiceUnavailable, `{"status":"unavailable","database":"unreachable"}`, "healthcheck: database unreachable"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/healthz" {
					http.NotFound(w, r)
					return
				}
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer srv.Close()
			err := probe(context.Background(), srv.URL+"/healthz")
			if (err != nil) != (tt.wantErr != "") || (err != nil && !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("probe err = %v, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestProbeConnectionRefused(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL + "/healthz"
	srv.Close()
	if err := probe(context.Background(), url); err == nil {
		t.Fatal("expected error for closed server")
	}
}

func TestHealthcheckURL(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	yamlPath := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(yamlPath, []byte("server:\n  port: 9123\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		env  map[string]string
		want string
	}{
		// Tests run in cmd/bedocu, where the default ./config.yaml does not exist.
		{"defaults", map[string]string{}, "http://127.0.0.1:8080/healthz"},
		{"config.yaml port", map[string]string{"BEDOCU_CONFIG": yamlPath}, "http://127.0.0.1:9123/healthz"},
		{"env beats yaml", map[string]string{"BEDOCU_CONFIG": yamlPath, "BEDOCU_PORT": "9200"}, "http://127.0.0.1:9200/healthz"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			lookup := func(k string) (string, bool) { v, ok := tt.env[k]; return v, ok }
			got, err := healthcheckURL(lookup)
			if err != nil {
				t.Fatalf("healthcheckURL: %v", err)
			}
			if got != tt.want {
				t.Fatalf("url = %q, want %q", got, tt.want)
			}
		})
	}
}
