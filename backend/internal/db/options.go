package db

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib" // registers the "pgx" database/sql driver
)

// Engine is a database engine.
type Engine string

// Supported engines; the values match config.Database.Driver.
const (
	EngineSQLite   Engine = "sqlite"
	EnginePostgres Engine = "postgres"
	EngineMariaDB  Engine = "mariadb"
)

// Server reports whether e is a database server (not SQLite).
func (e Engine) Server() bool { return e == EnginePostgres || e == EngineMariaDB }

// DefaultConnectTimeout bounds the connection retries of a server engine
// when Options.ConnectTimeout is 0.
const DefaultConnectTimeout = 60 * time.Second

// dialTimeout bounds one connection attempt to a server.
const dialTimeout = 10 * time.Second

// Options say which database Open connects to.
type Options struct {
	Engine Engine // "" = EngineSQLite
	// Path is the SQLite database file (EngineSQLite only).
	Path string

	// Server engines only.
	Host     string
	Port     int
	Name     string
	User     string
	Password string
	SSLMode  string // disable (default) | require | verify-full
	// ConnectTimeout bounds the startup connection retries (0 = 60 s).
	ConnectTimeout time.Duration

	// Logger receives connection attempts and migration results (nil = discard).
	Logger *slog.Logger
}

func (o Options) engine() Engine {
	if o.Engine == "" {
		return EngineSQLite
	}
	return o.Engine
}

// Addr names the database for messages: host:port of a server, the file of
// SQLite. It never contains the password.
func (o Options) Addr() string {
	if o.engine() == EngineSQLite {
		return o.Path
	}
	return net.JoinHostPort(o.Host, strconv.Itoa(o.Port))
}

// Pragmas applied to every SQLite connection (both pools). modernc.org/sqlite
// runs each _pragma DSN parameter on every new connection, in order.
var commonPragmas = []string{
	"busy_timeout(5000)",
	"foreign_keys(1)",
	"synchronous(NORMAL)",
}

// DSN returns the database/sql driver name and data source name for o: the
// write pool's, or the read pool's when readOnly is set (SQLite query_only,
// Postgres default_transaction_read_only, MariaDB tx_read_only). The DSN
// contains the password; never log it.
func DSN(o Options, readOnly bool) (driver, dsn string, err error) {
	switch o.engine() {
	case EngineSQLite:
		if o.Path == "" {
			return "", "", errors.New("db: empty database path")
		}
		if readOnly {
			return "sqlite", sqliteDSN(o.Path, slices.Concat(commonPragmas, []string{"query_only(1)"}), false), nil
		}
		return "sqlite", sqliteDSN(o.Path, slices.Concat([]string{"journal_mode(WAL)"}, commonPragmas), true), nil
	case EnginePostgres:
		return postgresDSN(o, readOnly)
	case EngineMariaDB:
		return mariadbDSN(o, readOnly)
	}
	return "", "", fmt.Errorf("db: unknown engine %q", o.Engine)
}

func sqliteDSN(path string, pragmas []string, write bool) string {
	q := url.Values{}
	for _, p := range pragmas {
		q.Add("_pragma", p)
	}
	if write {
		// Take the write lock at BEGIN, so a transaction never fails halfway
		// with SQLITE_BUSY when upgrading from a read to a write lock.
		q.Set("_txlock", "immediate")
	}
	return "file:" + filepath.ToSlash(path) + "?" + q.Encode()
}

// postgresDSN builds a pgx URL. Query parameters pgx doesn't know are sent
// as run-time parameters, which is how the read pool gets
// default_transaction_read_only.
func postgresDSN(o Options, readOnly bool) (string, string, error) {
	mode := o.SSLMode
	switch mode {
	case "":
		mode = "disable"
	case "disable", "require", "verify-full":
	default:
		return "", "", fmt.Errorf("db: unsupported sslmode %q for postgres", o.SSLMode)
	}
	q := url.Values{}
	q.Set("sslmode", mode)
	q.Set("connect_timeout", strconv.Itoa(int(dialTimeout/time.Second)))
	if readOnly {
		q.Set("default_transaction_read_only", "on")
	}
	u := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(o.User, o.Password),
		Host:     net.JoinHostPort(o.Host, strconv.Itoa(o.Port)),
		Path:     "/" + o.Name,
		RawQuery: q.Encode(),
	}
	return "pgx", u.String(), nil
}

// mariadbDSN builds a go-sql-driver/mysql DSN. Timestamps are BIGINT unix
// milliseconds, so parseTime is not needed; goose splits migrations into
// single statements, so multiStatements stays off. ClientFoundRows makes
// UPDATE report matched rows (like SQLite and Postgres), not changed ones.
func mariadbDSN(o Options, readOnly bool) (string, string, error) {
	c := mysql.NewConfig()
	c.User = o.User
	c.Passwd = o.Password
	c.Net = "tcp"
	c.Addr = net.JoinHostPort(o.Host, strconv.Itoa(o.Port))
	c.DBName = o.Name
	c.Timeout = dialTimeout
	c.ClientFoundRows = true
	switch o.SSLMode {
	case "", "disable":
		c.TLSConfig = "false"
	case "require":
		// Encrypted but unverified, like libpq's sslmode=require.
		c.TLSConfig = "skip-verify"
	case "verify-full":
		c.TLSConfig = "true"
	default:
		return "", "", fmt.Errorf("db: unsupported sslmode %q for mariadb", o.SSLMode)
	}
	if readOnly {
		c.Params = map[string]string{"tx_read_only": "1"}
	}
	return "mysql", c.FormatDSN(), nil
}
