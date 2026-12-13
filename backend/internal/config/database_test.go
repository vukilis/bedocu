package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseDatabaseURL(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		want    Database
		wantErr string
	}{
		{"postgres full", "postgres://bedocu:s3cr%40t@db:5433/docs?sslmode=require&connect_timeout=30",
			Database{Driver: DriverPostgres, Host: "db", Port: 5433, Name: "docs", User: "bedocu", Password: "s3cr@t", SSLMode: "require", ConnectTimeout: 30 * time.Second}, ""},
		{"postgresql scheme", "postgresql://u@h/n", Database{Driver: DriverPostgres, Host: "h", Name: "n", User: "u"}, ""},
		{"mariadb", "mariadb://root:pw@127.0.0.1:3307/bedocu?connect_timeout=2m",
			Database{Driver: DriverMariaDB, Host: "127.0.0.1", Port: 3307, Name: "bedocu", User: "root", Password: "pw", ConnectTimeout: 2 * time.Minute}, ""},
		{"mysql scheme, no name", "mysql://root@db/", Database{Driver: DriverMariaDB, Host: "db", User: "root"}, ""},
		{"ipv6 host", "postgres://u:p@[::1]:5432/n", Database{Driver: DriverPostgres, Host: "::1", Port: 5432, Name: "n", User: "u", Password: "p"}, ""},
		{"upper sslmode", "postgres://u@h/n?sslmode=VERIFY-FULL", Database{Driver: DriverPostgres, Host: "h", Name: "n", User: "u", SSLMode: "verify-full"}, ""},
		{"unknown scheme", "sqlserver://u:p@h/n", Database{}, "unsupported scheme"},
		{"bad port", "postgres://u:p@h:99999/n", Database{}, "invalid"},
		{"nested name", "postgres://u:p@h/a/b", Database{}, "invalid database name"},
		{"unknown param", "postgres://u:p@h/n?application_name=x", Database{}, "unsupported query parameter"},
		{"bad timeout", "postgres://u:p@h/n?connect_timeout=soon", Database{}, "invalid connect_timeout"},
		{"unparsable", "postgres://u:hunter2@h:port/n", Database{}, "invalid"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseDatabaseURL(tt.raw)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				if strings.Contains(err.Error(), "hunter2") || strings.Contains(err.Error(), ":p@") {
					t.Errorf("error leaks the password: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("got %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

func TestLoadDatabase(t *testing.T) {
	pwFile := filepath.Join(t.TempDir(), "pw")
	if err := os.WriteFile(pwFile, []byte("from file \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	yamlPath := writeYAML(t, `
database:
  driver: postgres
  host: yaml-host
  user: yaml-user
  connectTimeout: 5s
`)
	server := map[string]string{"BEDOCU_DB_DRIVER": "postgres", "BEDOCU_DB_HOST": "db", "BEDOCU_DB_USER": "bedocu"}
	with := func(extra map[string]string) map[string]string {
		m := map[string]string{}
		for k, v := range server {
			m[k] = v
		}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	tests := []struct {
		name string
		env  map[string]string
		want Database
	}{
		{"default sqlite", map[string]string{},
			Database{Driver: "sqlite", Name: "bedocu", SSLMode: "disable", ConnectTimeout: time.Minute}},
		{"sqlite ignores the rest", map[string]string{"BEDOCU_DB_HOST": "x", "BEDOCU_DB_SSLMODE": "bogus"},
			Database{Driver: "sqlite", Host: "x", Name: "bedocu", SSLMode: "bogus", ConnectTimeout: time.Minute}},
		{"yaml", map[string]string{"BEDOCU_CONFIG": yamlPath},
			Database{Driver: "postgres", Host: "yaml-host", Port: 5432, Name: "bedocu", User: "yaml-user", SSLMode: "disable", ConnectTimeout: 5 * time.Second}},
		{"env parts, mariadb default port", map[string]string{"BEDOCU_DB_DRIVER": "MariaDB", "BEDOCU_DB_HOST": "db", "BEDOCU_DB_USER": "u",
			"BEDOCU_DB_PASSWORD": " spaced ", "BEDOCU_DB_NAME": "docs", "BEDOCU_DB_SSLMODE": "require", "BEDOCU_DB_CONNECT_TIMEOUT": "90s"},
			Database{Driver: "mariadb", Host: "db", Port: 3306, Name: "docs", User: "u", Password: " spaced ", SSLMode: "require", ConnectTimeout: 90 * time.Second}},
		{"password file wins", with(map[string]string{"BEDOCU_DB_PASSWORD": "env", "BEDOCU_DB_PASSWORD_FILE": pwFile}),
			Database{Driver: "postgres", Host: "db", Port: 5432, Name: "bedocu", User: "bedocu", Password: "from file ", SSLMode: "disable", ConnectTimeout: time.Minute}},
		{"url overrides parts", with(map[string]string{"BEDOCU_DB_PORT": "6000", "BEDOCU_DB_PASSWORD": "env",
			"BEDOCU_DB_URL": "mariadb://root:url@maria/docs?sslmode=verify-full"}),
			Database{Driver: "mariadb", Host: "maria", Port: 6000, Name: "docs", User: "root", Password: "url", SSLMode: "verify-full", ConnectTimeout: time.Minute}},
		{"url alone", map[string]string{"BEDOCU_DB_URL": "postgres://a:b@pg:5444/x"},
			Database{Driver: "postgres", Host: "pg", Port: 5444, Name: "x", User: "a", Password: "b", SSLMode: "disable", ConnectTimeout: time.Minute}},
		{"other casing", map[string]string{"bedocuDbDriver": "postgres", "bedocu-db-host": "h", "BedocuDbUser": "u"},
			Database{Driver: "postgres", Host: "h", Port: 5432, Name: "bedocu", User: "u", SSLMode: "disable", ConnectTimeout: time.Minute}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var environ []string
			for k, v := range tt.env {
				environ = append(environ, k+"="+v)
			}
			c, err := Load(EnvLookup(environ))
			if err != nil {
				t.Fatal(err)
			}
			if c.Database != tt.want {
				t.Errorf("got  %+v\nwant %+v", c.Database, tt.want)
			}
		})
	}
}

func TestLoadDatabaseErrors(t *testing.T) {
	yamlPw := writeYAML(t, "database:\n  password: x\n")
	tests := []struct {
		name string
		env  map[string]string
		want []string
	}{
		{"unknown driver", map[string]string{"BEDOCU_DB_DRIVER": "oracle"}, []string{"BEDOCU_DB_DRIVER must be one of sqlite|postgres|mariadb"}},
		{"server without host and user", map[string]string{"BEDOCU_DB_DRIVER": "postgres"},
			[]string{"BEDOCU_DB_HOST must be set for postgres", "BEDOCU_DB_USER must be set for postgres"}},
		{"bad sslmode", map[string]string{"BEDOCU_DB_DRIVER": "mariadb", "BEDOCU_DB_HOST": "h", "BEDOCU_DB_USER": "u", "BEDOCU_DB_SSLMODE": "prefer"},
			[]string{"BEDOCU_DB_SSLMODE must be one of disable|require|verify-full"}},
		{"bad port", map[string]string{"BEDOCU_DB_DRIVER": "postgres", "BEDOCU_DB_HOST": "h", "BEDOCU_DB_USER": "u", "BEDOCU_DB_PORT": "70000"},
			[]string{"BEDOCU_DB_PORT must be between 1 and 65535"}},
		{"bad timeout", map[string]string{"BEDOCU_DB_DRIVER": "postgres", "BEDOCU_DB_HOST": "h", "BEDOCU_DB_USER": "u", "BEDOCU_DB_CONNECT_TIMEOUT": "0s"},
			[]string{"BEDOCU_DB_CONNECT_TIMEOUT must be greater than 0"}},
		{"empty name", map[string]string{"BEDOCU_DB_URL": "postgres://u@h/", "BEDOCU_DB_NAME": ""}, nil}, // name keeps its default
		{"missing password file", map[string]string{"BEDOCU_DB_PASSWORD_FILE": "/nonexistent/pw"}, []string{"BEDOCU_DB_PASSWORD_FILE: read password file"}},
		{"bad url", map[string]string{"BEDOCU_DB_URL": "redis://h"}, []string{"BEDOCU_DB_URL: unsupported scheme"}},
		{"password is env only", map[string]string{"BEDOCU_CONFIG": yamlPw}, []string{"password"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Load(env(tt.env))
			if len(tt.want) == 0 {
				if err != nil {
					t.Fatalf("Load: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("Load succeeded, want an error")
			}
			for _, w := range tt.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error %q does not contain %q", err, w)
				}
			}
		})
	}
}
