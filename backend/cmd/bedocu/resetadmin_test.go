package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/db"
)

// testConfig writes a config.yaml that points paths into a temp dir and
// returns its path and the data dir.
func testConfig(t *testing.T) (cfgPath, dataDir string) {
	t.Helper()
	dir := t.TempDir()
	dataDir = filepath.Join(dir, "data")
	cfgPath = filepath.Join(dir, "config.yaml")
	yaml := "paths:\n  data: " + dataDir + "\n  notes: " + filepath.Join(dir, "notes") + "\n"
	if err := os.WriteFile(cfgPath, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	return cfgPath, dataDir
}

func TestResetAdminCommand(t *testing.T) {
	cfgPath, _ := testConfig(t)
	logger := slog.New(slog.DiscardHandler)

	tests := []struct {
		name      string
		args      []string
		env       map[string]string
		stdin     string
		wantErr   string
		wantUsage bool
		wantOut   string
	}{
		{"no username", nil, nil, "", "set -username", true, ""},
		{"no password", []string{"-username", "root"}, nil, "", "BEDOCU_ADMIN_PASSWORD", true, ""},
		{"short password", []string{"-username", "root"}, map[string]string{"BEDOCU_ADMIN_PASSWORD": "short"}, "", "too short", false, ""},
		{"creates from env", nil, map[string]string{"BEDOCU_ADMIN_USERNAME": "root", "BEDOCU_ADMIN_PASSWORD": "first long password"}, "", "", false, `created admin user "root"`},
		{"resets from stdin", []string{"-username", "ROOT", "-password-stdin"}, nil, "second long password\n", "", false, `reset admin user "ROOT"`},
		{"help", []string{"-h"}, nil, "", "", false, "Usage: bedocu reset-admin"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := map[string]string{"BEDOCU_CONFIG": cfgPath}
			for k, v := range tt.env {
				env[k] = v
			}
			lookup := func(k string) (string, bool) {
				v, ok := env[k]
				return v, ok
			}
			var out bytes.Buffer
			err := resetAdmin(context.Background(), tt.args, strings.NewReader(tt.stdin), &out, lookup, logger)
			if tt.wantErr == "" && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("err = %v, want %q", err, tt.wantErr)
			}
			if errors.Is(err, errUsage) != tt.wantUsage {
				t.Fatalf("usage error = %v, want %v", errors.Is(err, errUsage), tt.wantUsage)
			}
			if !strings.Contains(out.String(), tt.wantOut) {
				t.Fatalf("stdout = %q, want %q", out.String(), tt.wantOut)
			}
		})
	}
}

// TestResetAdminState checks the end state in the DB after a reset.
func TestResetAdminState(t *testing.T) {
	ctx := context.Background()
	cfgPath, dataDir := testConfig(t)
	lookup := func(k string) (string, bool) {
		switch k {
		case "BEDOCU_CONFIG":
			return cfgPath, true
		case "BEDOCU_ADMIN_PASSWORD":
			return "a long new password", true
		}
		return "", false
	}
	if err := resetAdmin(ctx, []string{"-username", "admin"}, strings.NewReader(""), io.Discard, lookup, nil); err != nil {
		t.Fatal(err)
	}
	d, err := db.Open(ctx, db.Options{Path: filepath.Join(dataDir, db.FileName)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Close() }()
	u, err := d.Read.GetUserByUsername(ctx, "admin")
	if err != nil {
		t.Fatal(err)
	}
	roles, _ := d.Read.ListUserRoleNames(ctx, u.ID)
	if len(roles) != 1 || roles[0] != auth.RoleAdmin || u.DisabledAt != nil {
		t.Fatalf("user %+v roles %v", u, roles)
	}
	if ok, _ := auth.NewHasher(auth.DefaultArgon2Params).Verify("a long new password", u.PasswordHash); !ok {
		t.Fatal("password not set")
	}
}
