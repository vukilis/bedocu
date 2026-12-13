package db

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/vukilis/bedocu/internal/db/gen"
)

func TestRebind(t *testing.T) {
	tests := []struct {
		name, in, want string
	}{
		{"none", "SELECT 1", "SELECT 1"},
		{"simple", "SELECT * FROM t WHERE a = ? AND b IN (?, ?)", "SELECT * FROM t WHERE a = $1 AND b IN ($2, $3)"},
		{"string literal", "SELECT '?', a FROM t WHERE b = ? AND c = 'it''s ?'", "SELECT '?', a FROM t WHERE b = $1 AND c = 'it''s ?'"},
		{"quoted identifier", `SELECT "a?b" FROM t WHERE x = ?`, `SELECT "a?b" FROM t WHERE x = $1`},
		{"line comment", "SELECT ? -- what?\nFROM t WHERE y = ?", "SELECT $1 -- what?\nFROM t WHERE y = $2"},
		{"trailing comment", "SELECT ? -- what?", "SELECT $1 -- what?"},
		{"block comment", "SELECT /* ? */ ?", "SELECT /* ? */ $1"},
		{"unterminated block", "SELECT ? /* ?", "SELECT $1 /* ?"},
		{"unterminated string", "SELECT ?, 'abc?", "SELECT $1, 'abc?"},
		{"numbered", "SELECT ?1, ?2, ?1", "SELECT $1, $2, $1"},
		{"minus is not a comment", "SELECT a-? FROM t", "SELECT a-$1 FROM t"},
		{"slash is not a comment", "SELECT a/? FROM t", "SELECT a/$1 FROM t"},
		{"utf8", "SELECT 'đ?' || ?", "SELECT 'đ?' || $1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Rebind(EnginePostgres, tt.in); got != tt.want {
				t.Errorf("Rebind(postgres) = %q, want %q", got, tt.want)
			}
			for _, e := range []Engine{EngineSQLite, EngineMariaDB} {
				if got := Rebind(e, tt.in); got != tt.in {
					t.Errorf("Rebind(%s) changed the query: %q", e, got)
				}
			}
		})
	}
}

func TestDSN(t *testing.T) {
	server := Options{Host: "db", Port: 5432, Name: "bedocu", User: "bed ocu", Password: "p@ss:w/rd"}
	with := func(e Engine, port int, ssl string) Options {
		o := server
		o.Engine, o.Port, o.SSLMode = e, port, ssl
		return o
	}
	tests := []struct {
		name       string
		o          Options
		readOnly   bool
		wantDriver string
		check      func(t *testing.T, dsn string)
		wantErr    bool
	}{
		{"sqlite write", Options{Path: "/data/bedocu.db"}, false, "sqlite", func(t *testing.T, dsn string) {
			want := "file:/data/bedocu.db?_pragma=journal_mode%28WAL%29&_pragma=busy_timeout%285000%29&_pragma=foreign_keys%281%29&_pragma=synchronous%28NORMAL%29&_txlock=immediate"
			if dsn != want {
				t.Errorf("dsn = %s\nwant  %s", dsn, want)
			}
		}, false},
		{"sqlite read", Options{Engine: EngineSQLite, Path: "/data/bedocu.db"}, true, "sqlite", func(t *testing.T, dsn string) {
			if !strings.Contains(dsn, "query_only%281%29") || strings.Contains(dsn, "_txlock") || strings.Contains(dsn, "WAL") {
				t.Errorf("dsn = %s", dsn)
			}
		}, false},
		{"sqlite empty path", Options{}, false, "", nil, true},
		{"postgres write", with(EnginePostgres, 5432, ""), false, "pgx", func(t *testing.T, dsn string) {
			cfg, err := pgx.ParseConfig(dsn)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Host != "db" || cfg.Port != 5432 || cfg.Database != "bedocu" || cfg.User != "bed ocu" || cfg.Password != "p@ss:w/rd" || cfg.TLSConfig != nil {
				t.Errorf("config = %s:%d/%s user %q pw %q tls %v", cfg.Host, cfg.Port, cfg.Database, cfg.User, cfg.Password, cfg.TLSConfig != nil)
			}
			if _, ok := cfg.RuntimeParams["default_transaction_read_only"]; ok {
				t.Error("write pool is read-only")
			}
		}, false},
		{"postgres read require", with(EnginePostgres, 6543, "require"), true, "pgx", func(t *testing.T, dsn string) {
			cfg, err := pgx.ParseConfig(dsn)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.RuntimeParams["default_transaction_read_only"] != "on" || cfg.Port != 6543 || cfg.TLSConfig == nil || !cfg.TLSConfig.InsecureSkipVerify {
				t.Errorf("runtime %v port %d tls %+v", cfg.RuntimeParams, cfg.Port, cfg.TLSConfig)
			}
		}, false},
		{"postgres verify-full", with(EnginePostgres, 5432, "verify-full"), false, "pgx", func(t *testing.T, dsn string) {
			u, _ := url.Parse(dsn)
			if u.Query().Get("sslmode") != "verify-full" {
				t.Errorf("dsn = %s", dsn)
			}
		}, false},
		{"postgres bad sslmode", with(EnginePostgres, 5432, "prefer"), false, "", nil, true},
		{"mariadb write", with(EngineMariaDB, 3306, ""), false, "mysql", func(t *testing.T, dsn string) {
			c, err := mysql.ParseDSN(dsn)
			if err != nil {
				t.Fatal(err)
			}
			if c.Addr != "db:3306" || c.DBName != "bedocu" || c.User != "bed ocu" || c.Passwd != "p@ss:w/rd" || c.MultiStatements || c.ParseTime || !c.ClientFoundRows || c.TLSConfig != "false" {
				t.Errorf("config = %+v", c)
			}
			if _, ok := c.Params["tx_read_only"]; ok {
				t.Error("write pool is read-only")
			}
		}, false},
		{"mariadb read require", with(EngineMariaDB, 3307, "require"), true, "mysql", func(t *testing.T, dsn string) {
			c, err := mysql.ParseDSN(dsn)
			if err != nil {
				t.Fatal(err)
			}
			if c.Params["tx_read_only"] != "1" || c.TLSConfig != "skip-verify" || c.Addr != "db:3307" {
				t.Errorf("config = %+v", c)
			}
		}, false},
		{"mariadb verify-full", with(EngineMariaDB, 3306, "verify-full"), false, "mysql", func(t *testing.T, dsn string) {
			c, err := mysql.ParseDSN(dsn)
			if err != nil || c.TLSConfig != "true" {
				t.Errorf("tls = %q, %v", c.TLSConfig, err)
			}
		}, false},
		{"mariadb ipv6", Options{Engine: EngineMariaDB, Host: "::1", Port: 3306, User: "u"}, false, "mysql", func(t *testing.T, dsn string) {
			c, err := mysql.ParseDSN(dsn)
			if err != nil || c.Addr != "[::1]:3306" {
				t.Errorf("addr = %q, %v", c.Addr, err)
			}
		}, false},
		{"unknown engine", Options{Engine: "oracle"}, false, "", nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			driver, dsn, err := DSN(tt.o, tt.readOnly)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr {
				return
			}
			if driver != tt.wantDriver {
				t.Errorf("driver = %q, want %q", driver, tt.wantDriver)
			}
			tt.check(t, dsn)
		})
	}
}

func TestErrorClassification(t *testing.T) {
	d, _ := openTest(t)
	ctx := t.Context()
	insert := "INSERT INTO roles (name, created_at) VALUES ('dup', 0)"
	if _, err := d.Writer().ExecContext(ctx, insert); err != nil {
		t.Fatal(err)
	}
	_, sqliteUnique := d.Writer().ExecContext(ctx, insert)
	_, sqliteFK := d.Writer().ExecContext(ctx, "INSERT INTO user_roles (user_id, role_id) VALUES (9999, 1)")

	tests := []struct {
		name              string
		err               error
		unique, retryable bool
	}{
		{"nil", nil, false, false},
		{"plain", errors.New("x"), false, false},
		{"sqlite unique", sqliteUnique, true, false},
		{"sqlite unique wrapped", fmt.Errorf("save: %w", sqliteUnique), true, false},
		{"sqlite foreign key", sqliteFK, false, false},
		{"postgres unique", &pgconn.PgError{Code: "23505"}, true, false},
		{"postgres serialization", fmt.Errorf("tx: %w", &pgconn.PgError{Code: "40001"}), false, true},
		{"postgres deadlock", &pgconn.PgError{Code: "40P01"}, false, true},
		{"postgres fk", &pgconn.PgError{Code: "23503"}, false, false},
		{"mariadb duplicate", &mysql.MySQLError{Number: 1062}, true, false},
		{"mariadb deadlock", &mysql.MySQLError{Number: 1213}, false, true},
		{"mariadb lock wait", &mysql.MySQLError{Number: 1205}, false, true},
		{"mariadb other", &mysql.MySQLError{Number: 1452}, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := IsUniqueViolation(tt.err); got != tt.unique {
				t.Errorf("IsUniqueViolation(%v) = %v", tt.err, got)
			}
			if got := IsRetryable(tt.err); got != tt.retryable {
				t.Errorf("IsRetryable(%v) = %v", tt.err, got)
			}
		})
	}
	if sqliteUnique == nil || sqliteFK == nil {
		t.Fatal("expected constraint errors from SQLite")
	}
}

func TestWithTxRetry(t *testing.T) {
	d, _ := openTest(t)
	ctx := t.Context()
	retryable := &pgconn.PgError{Code: "40001"}
	tests := []struct {
		name      string
		failures  int   // attempts that fail before one succeeds
		failWith  error // error of a failing attempt
		wantRuns  int
		wantErr   bool
		wantStore bool
	}{
		{"success", 0, nil, 1, false, true},
		{"retried twice", 2, retryable, 3, false, true},
		{"gives up after 3 retries", 10, retryable, 4, true, false},
		{"not retryable", 10, errors.New("boom"), 1, true, false},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			name := fmt.Sprintf("retry-%d", i)
			runs := 0
			err := d.WithTx(ctx, func(q gen.Querier) error {
				runs++
				if _, err := q.CreateRole(ctx, gen.CreateRoleParams{Name: name, CreatedAt: NowMillis()}); err != nil {
					return err
				}
				if runs <= tt.failures {
					return fmt.Errorf("attempt %d: %w", runs, tt.failWith)
				}
				return nil
			})
			if (err != nil) != tt.wantErr || runs != tt.wantRuns {
				t.Errorf("err = %v, runs = %d; want err %v, runs %d", err, runs, tt.wantErr, tt.wantRuns)
			}
			_, gerr := d.Read.GetRoleByName(ctx, name)
			if (gerr == nil) != tt.wantStore {
				t.Errorf("role stored = %v, want %v", gerr == nil, tt.wantStore)
			}
		})
	}
}

func TestRawTxAndConnEngine(t *testing.T) {
	d, _ := openTest(t)
	ctx := t.Context()
	if d.Engine() != EngineSQLite || d.Writer().Engine() != EngineSQLite || d.Reader().Engine() != EngineSQLite {
		t.Fatalf("engine = %s", d.Engine())
	}
	if err := d.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	err := d.WithRawTx(ctx, func(tx *Tx, q gen.Querier) error {
		if tx.Engine() != EngineSQLite {
			t.Errorf("tx engine = %s", tx.Engine())
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO roles (name, created_at) VALUES (?, ?)", "raw", 1); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM roles WHERE name = ?", "raw").Scan(&n); err != nil || n != 1 {
			return fmt.Errorf("count in tx = %d, %w", n, err)
		}
		_, err := q.GetRoleByName(ctx, "raw") // the queries share the transaction
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := d.Reader().QueryContext(ctx, "SELECT name FROM roles WHERE name = ?", "raw")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		t.Error("raw insert not committed")
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}

func TestOpenErrors(t *testing.T) {
	if _, err := Open(t.Context(), Options{}); err == nil {
		t.Error("Open without a path succeeded")
	}
	if _, err := Open(t.Context(), Options{Engine: "oracle"}); err == nil || !strings.Contains(err.Error(), "unknown engine") {
		t.Errorf("unknown engine: err = %v", err)
	}
	for _, e := range []Engine{EngineSQLite, EnginePostgres, EngineMariaDB} {
		if q, err := newQuerier(e, nil); q == nil || err != nil {
			t.Errorf("newQuerier(%s) = %v, %v", e, q, err)
		}
	}
	if _, err := newQuerier("oracle", nil); err == nil || !strings.Contains(err.Error(), "unknown engine") {
		t.Errorf("newQuerier(oracle) = %v", err)
	}
}

// A server that never answers: the retries stop at the connect timeout and
// the error names the engine and address, never the password.
func TestConnectRetriesUntilTimeout(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().(*net.TCPAddr)
	_ = ln.Close() // nothing listens there now: connection refused

	for _, e := range []Engine{EnginePostgres, EngineMariaDB} {
		t.Run(string(e), func(t *testing.T) {
			var logs bytes.Buffer
			start := time.Now()
			_, err := Open(t.Context(), Options{
				Engine: e, Host: "127.0.0.1", Port: addr.Port, Name: "bedocu", User: "u", Password: "s3cret-pw",
				ConnectTimeout: 900 * time.Millisecond, Logger: slog.New(slog.NewTextHandler(&logs, nil)),
			})
			elapsed := time.Since(start)
			if err == nil {
				t.Fatal("Open succeeded")
			}
			want := fmt.Sprintf("cannot connect to %s at 127.0.0.1:%d", e, addr.Port)
			if !strings.Contains(err.Error(), want) {
				t.Errorf("err = %v, want it to contain %q", err, want)
			}
			if strings.Contains(err.Error(), "s3cret-pw") || strings.Contains(logs.String(), "s3cret-pw") {
				t.Error("password leaked")
			}
			if n := strings.Count(logs.String(), "retrying"); n < 2 {
				t.Errorf("logged %d retries, want at least 2:\n%s", n, logs.String())
			}
			if elapsed < 800*time.Millisecond || elapsed > 5*time.Second {
				t.Errorf("gave up after %s, want about 900ms", elapsed)
			}
		})
	}
}

func TestRedact(t *testing.T) {
	base := errors.New(`connect "u:hunter2@h": refused`)
	err := redact(base, "hunter2")
	if strings.Contains(err.Error(), "hunter2") || !errors.Is(err, base) {
		t.Errorf("redact = %q", err)
	}
	if err := redact(base, ""); err.Error() != base.Error() || redact(nil, "x") != nil {
		t.Error("redact changed an error with no secret")
	}
}

func TestOpenCreatesNestedDir(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a", "b", FileName)
	d, err := Open(t.Context(), Options{Engine: EngineSQLite, Path: path})
	if err != nil {
		t.Fatal(err)
	}
	_ = d.Close()
}
