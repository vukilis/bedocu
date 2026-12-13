// Package dbcopy copies a SQLite instance into an empty PostgreSQL or
// MariaDB database (`bedocu migrate-db`, see AGENTS.md "Switching
// engines").
//
// Every table of the SQLite schema (except goose's version table, SQLite's
// internal tables and the FTS5 search index, which is rebuilt from the
// files afterwards) is copied in foreign-key dependency order inside one
// target transaction, so an error leaves the target as it was. Columns are
// listed explicitly (those both sides have, without the target's generated
// and invisible ones), ids are kept, and Postgres identity sequences are
// moved past the copied ids.
package dbcopy

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
)

// gooseTable is goose's version table; each engine's migrations fill their own.
const gooseTable = "goose_db_version"

// Batch limits of one multi-row INSERT: placeholders (Postgres and MariaDB
// allow 65535 per statement), rows, and bytes of the values (well below
// MariaDB's default max_allowed_packet of 16 MiB).
const (
	maxParams     = 60000
	maxBatchRows  = 500
	maxBatchBytes = 4 << 20
)

// ErrTargetNotEmpty is returned when the target already holds data.
var ErrTargetNotEmpty = errors.New("target database is not empty")

// Table is how many rows of one table were copied.
type Table struct {
	Name string
	Rows int64
}

// Result lists the copied tables in the order they were copied.
type Result struct {
	Tables []Table
}

// Rows is the total number of copied rows.
func (r Result) Rows() int64 {
	var n int64
	for _, t := range r.Tables {
		n += t.Rows
	}
	return n
}

// Copy copies every table of src (SQLite) into dst (Postgres or MariaDB),
// whose schema must be migrated and which must hold no data besides the
// built-in roles its migrations seed. The search index is not copied: run
// the notes reconcile on dst afterwards. src is only read.
func Copy(ctx context.Context, src, dst *db.DB) (Result, error) {
	if src.Engine() != db.EngineSQLite {
		return Result{}, fmt.Errorf("dbcopy: source must be sqlite, not %s", src.Engine())
	}
	if !dst.Engine().Server() {
		return Result{}, fmt.Errorf("dbcopy: target must be postgres or mariadb, not %s", dst.Engine())
	}
	tables, err := Tables(ctx, src)
	if err != nil {
		return Result{}, err
	}
	seqs, err := sqliteSequences(ctx, src)
	if err != nil {
		return Result{}, err
	}

	var res Result
	err = dst.WithRawTx(ctx, func(tx *db.Tx, _ gen.Querier) error {
		res = Result{} // WithRawTx may run this again after a retryable error
		if err := checkEmpty(ctx, tx); err != nil {
			return err
		}
		// The migrations seed the built-in roles; the source has its own
		// rows (same ids), and nothing references them yet.
		if _, err := tx.ExecContext(ctx, `DELETE FROM roles`); err != nil {
			return fmt.Errorf("dbcopy: clear seeded roles: %w", err)
		}
		for _, table := range tables {
			n, err := copyTable(ctx, src, tx, table)
			if err != nil {
				return err
			}
			res.Tables = append(res.Tables, Table{Name: table, Rows: n})
		}
		if tx.Engine() == db.EnginePostgres {
			return resetPostgresSequences(ctx, tx, seqs)
		}
		return nil
	})
	if err != nil {
		return Result{}, err
	}
	// InnoDB moves AUTO_INCREMENT past every id inserted explicitly; only
	// ids SQLite handed out and that were deleted since (sqlite_sequence
	// above max(id)) need a nudge, so they are not reused. ALTER TABLE
	// commits implicitly in MariaDB, which is why this runs after the copy.
	if dst.Engine() == db.EngineMariaDB {
		if err := bumpMariaDBAutoIncrement(ctx, dst.Writer(), seqs); err != nil {
			return res, err
		}
	}
	return res, nil
}

// Tables lists the SQLite tables to copy in foreign-key dependency order
// (referenced tables first; ties by name). goose's version table, sqlite_*
// tables and the FTS5 index (documents_fts and its shadow tables) are left
// out.
func Tables(ctx context.Context, src *db.DB) ([]string, error) {
	r := src.Reader()
	names, err := strings1(ctx, r, `SELECT name FROM sqlite_schema WHERE type = 'table'
		AND name NOT LIKE 'sqlite\_%' ESCAPE '\' AND name NOT LIKE 'documents\_fts%' ESCAPE '\'
		AND name <> ? ORDER BY name`, gooseTable)
	if err != nil {
		return nil, fmt.Errorf("dbcopy: list tables: %w", err)
	}
	deps := make(map[string][]string, len(names))
	for _, n := range names {
		refs, err := strings1(ctx, r, `SELECT DISTINCT "table" FROM pragma_foreign_key_list(?)`, n)
		if err != nil {
			return nil, fmt.Errorf("dbcopy: foreign keys of %s: %w", n, err)
		}
		deps[n] = refs
	}
	return topoSort(names, deps)
}

// topoSort orders names so that each comes after the tables it references
// (self-references ignored); among ready tables the alphabetically first
// goes next, so the order is stable.
func topoSort(names []string, deps map[string][]string) ([]string, error) {
	done := make(map[string]bool, len(names))
	known := make(map[string]bool, len(names))
	for _, n := range names {
		known[n] = true
	}
	out := make([]string, 0, len(names))
	for len(out) < len(names) {
		progress := false
		for _, n := range names {
			if done[n] {
				continue
			}
			ready := true
			for _, d := range deps[n] {
				if d != n && known[d] && !done[d] {
					ready = false
					break
				}
			}
			if ready {
				done[n] = true
				out = append(out, n)
				progress = true
				break
			}
		}
		if !progress {
			var left []string
			for _, n := range names {
				if !done[n] {
					left = append(left, n)
				}
			}
			return nil, fmt.Errorf("dbcopy: foreign key cycle between %v", left)
		}
	}
	return out, nil
}

// checkEmpty fails with ErrTargetNotEmpty if any table of the target holds
// rows, apart from the built-in roles the migrations seed.
func checkEmpty(ctx context.Context, tx *db.Tx) error {
	tables, err := targetTables(ctx, tx)
	if err != nil {
		return err
	}
	var full []string
	for _, t := range tables {
		q := `SELECT COUNT(*) FROM ` + quote(tx.Engine(), t)
		if t == "roles" {
			q += ` WHERE NOT builtin`
		}
		var n int64
		if err := tx.QueryRowContext(ctx, q).Scan(&n); err != nil {
			return fmt.Errorf("dbcopy: count %s: %w", t, err)
		}
		if n > 0 {
			full = append(full, fmt.Sprintf("%s (%d)", t, n))
		}
	}
	if len(full) > 0 {
		return fmt.Errorf("%w: %s hold rows; migrate-db only copies into a fresh database (drop and recreate it, and don't start bedocu on it before the copy)",
			ErrTargetNotEmpty, strings.Join(full, ", "))
	}
	return nil
}

// targetTables lists the base tables of the target database, without
// goose's version table.
func targetTables(ctx context.Context, tx *db.Tx) ([]string, error) {
	q := `SELECT table_name FROM information_schema.tables
		WHERE table_schema = current_schema() AND table_type = 'BASE TABLE' AND table_name <> ? ORDER BY table_name`
	if tx.Engine() == db.EngineMariaDB {
		q = `SELECT table_name FROM information_schema.tables
			WHERE table_schema = DATABASE() AND table_type = 'BASE TABLE' AND table_name <> ? ORDER BY table_name`
	}
	names, err := strings1(ctx, tx, q, gooseTable)
	if err != nil {
		return nil, fmt.Errorf("dbcopy: list target tables: %w", err)
	}
	return names, nil
}

// column is a target column that is copied.
type column struct {
	name string
	kind kind
}

type kind int

const (
	kindOther kind = iota
	kindBool       // Postgres boolean: SQLite 0/1 → false/true
	kindText       // text column: a []byte from SQLite is sent as a string
)

// targetColumns lists the target table's writable columns (generated and
// MariaDB INVISIBLE columns left out), keyed by name.
func targetColumns(ctx context.Context, tx *db.Tx, table string) (map[string]kind, error) {
	q := `SELECT column_name, data_type FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = ? AND is_generated = 'NEVER'`
	if tx.Engine() == db.EngineMariaDB {
		q = `SELECT column_name, data_type FROM information_schema.columns
			WHERE table_schema = DATABASE() AND table_name = ? AND is_generated = 'NEVER'
			  AND extra NOT LIKE '%INVISIBLE%' AND extra NOT LIKE '%GENERATED%'`
	}
	rows, err := tx.QueryContext(ctx, q, table)
	if err != nil {
		return nil, fmt.Errorf("dbcopy: columns of target %s: %w", table, err)
	}
	defer rows.Close()
	cols := map[string]kind{}
	for rows.Next() {
		var name, typ string
		if err := rows.Scan(&name, &typ); err != nil {
			return nil, fmt.Errorf("dbcopy: columns of target %s: %w", table, err)
		}
		switch strings.ToLower(typ) {
		case "boolean":
			cols[name] = kindBool
		case "text", "character varying", "character", "varchar", "char", "tinytext", "mediumtext", "longtext":
			cols[name] = kindText
		default:
			cols[name] = kindOther
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("dbcopy: columns of target %s: %w", table, err)
	}
	return cols, nil
}

// copyTable copies one table in batched multi-row INSERTs and returns the
// row count, checked against the source's.
func copyTable(ctx context.Context, src *db.DB, tx *db.Tx, table string) (int64, error) {
	target, err := targetColumns(ctx, tx, table)
	if err != nil {
		return 0, err
	}
	if len(target) == 0 {
		return 0, fmt.Errorf("dbcopy: the target has no table %s (is it migrated by the same bedocu version?)", table)
	}
	// Source columns in table order, generated (hidden) ones left out.
	srcCols, err := strings1(ctx, src.Reader(), `SELECT name FROM pragma_table_xinfo(?) WHERE hidden = 0 ORDER BY cid`, table)
	if err != nil {
		return 0, fmt.Errorf("dbcopy: columns of %s: %w", table, err)
	}
	var cols []column
	for _, c := range srcCols {
		if k, ok := target[c]; ok {
			cols = append(cols, column{name: c, kind: k})
		}
	}
	if len(cols) == 0 {
		return 0, fmt.Errorf("dbcopy: %s: no column in common with the target", table)
	}

	e := tx.Engine()
	names := make([]string, len(cols))
	for i, c := range cols {
		names[i] = quote(db.EngineSQLite, c.name)
	}
	order := ""
	if slices.Contains(srcCols, "id") {
		order = ` ORDER BY id`
	}
	rows, err := src.Reader().QueryContext(ctx, `SELECT `+strings.Join(names, ", ")+` FROM `+quote(db.EngineSQLite, table)+order)
	if err != nil {
		return 0, fmt.Errorf("dbcopy: read %s: %w", table, err)
	}
	defer rows.Close()

	for i, c := range cols {
		names[i] = quote(e, c.name)
	}
	head := `INSERT INTO ` + quote(e, table) + ` (` + strings.Join(names, ", ") + `) VALUES `
	tuple := `(` + strings.TrimSuffix(strings.Repeat("?, ", len(cols)), ", ") + `)`
	perBatch := min(maxBatchRows, maxParams/len(cols))

	var (
		total int64
		args  = make([]any, 0, perBatch*len(cols))
		nrows int
		size  int
	)
	flush := func() error {
		if nrows == 0 {
			return nil
		}
		q := head + strings.TrimSuffix(strings.Repeat(tuple+", ", nrows), ", ")
		if _, err := tx.ExecContext(ctx, q, args...); err != nil {
			return fmt.Errorf("dbcopy: insert into %s (rows %d-%d): %w", table, total+1, total+int64(nrows), err)
		}
		total += int64(nrows)
		args, nrows, size = args[:0], 0, 0
		return nil
	}
	vals := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			return 0, fmt.Errorf("dbcopy: read %s: %w", table, err)
		}
		for i, v := range vals {
			v = convert(v, cols[i].kind)
			switch x := v.(type) {
			case string:
				size += len(x)
			case []byte:
				size += len(x)
			default:
				size += 8
			}
			args = append(args, v)
		}
		nrows++
		if nrows >= perBatch || size >= maxBatchBytes {
			if err := flush(); err != nil {
				return 0, err
			}
		}
	}
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("dbcopy: read %s: %w", table, err)
	}
	if err := flush(); err != nil {
		return 0, err
	}

	var want int64
	if err := src.Reader().QueryRowContext(ctx, `SELECT COUNT(*) FROM `+quote(db.EngineSQLite, table)).Scan(&want); err != nil {
		return 0, fmt.Errorf("dbcopy: count %s: %w", table, err)
	}
	if want != total {
		return 0, fmt.Errorf("dbcopy: %s: copied %d rows, the source has %d (was bedocu running?)", table, total, want)
	}
	return total, nil
}

// convert maps a SQLite value to what the target column takes.
func convert(v any, k kind) any {
	switch k {
	case kindBool:
		switch x := v.(type) {
		case int64:
			return x != 0
		case float64:
			return x != 0
		}
	case kindText:
		if b, ok := v.([]byte); ok {
			return string(b)
		}
	}
	return v
}

// sqliteSequences reads sqlite_sequence (the highest id each AUTOINCREMENT
// table has handed out); empty if the schema has no such table.
func sqliteSequences(ctx context.Context, src *db.DB) (map[string]int64, error) {
	r := src.Reader()
	var n int
	if err := r.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_schema WHERE name = 'sqlite_sequence'`).Scan(&n); err != nil {
		return nil, fmt.Errorf("dbcopy: sqlite_sequence: %w", err)
	}
	seqs := map[string]int64{}
	if n == 0 {
		return seqs, nil
	}
	rows, err := r.QueryContext(ctx, `SELECT name, seq FROM sqlite_sequence`)
	if err != nil {
		return nil, fmt.Errorf("dbcopy: sqlite_sequence: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		var seq int64
		if err := rows.Scan(&name, &seq); err != nil {
			return nil, fmt.Errorf("dbcopy: sqlite_sequence: %w", err)
		}
		seqs[name] = seq
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("dbcopy: sqlite_sequence: %w", err)
	}
	return seqs, nil
}

// resetPostgresSequences moves every identity sequence past the highest
// copied id (or the highest id SQLite handed out, if that is larger), so
// the next insert doesn't collide with a copied row.
func resetPostgresSequences(ctx context.Context, tx *db.Tx, seqs map[string]int64) error {
	rows, err := tx.QueryContext(ctx, `SELECT table_name, column_name FROM information_schema.columns
		WHERE table_schema = current_schema() AND is_identity = 'YES' ORDER BY table_name`)
	if err != nil {
		return fmt.Errorf("dbcopy: identity columns: %w", err)
	}
	type ident struct{ table, column string }
	var idents []ident
	for rows.Next() {
		var i ident
		if err := rows.Scan(&i.table, &i.column); err != nil {
			_ = rows.Close()
			return fmt.Errorf("dbcopy: identity columns: %w", err)
		}
		idents = append(idents, i)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("dbcopy: identity columns: %w", err)
	}
	for _, i := range idents {
		var maxID int64
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(`+quote(db.EnginePostgres, i.column)+`), 0) FROM `+
			quote(db.EnginePostgres, i.table)).Scan(&maxID); err != nil {
			return fmt.Errorf("dbcopy: max id of %s: %w", i.table, err)
		}
		maxID = max(maxID, seqs[i.table])
		// setval(seq, n, false): the next value is n.
		if _, err := tx.ExecContext(ctx, `SELECT setval(pg_get_serial_sequence(?, ?), ?, false)`,
			quote(db.EnginePostgres, i.table), i.column, maxID+1); err != nil {
			return fmt.Errorf("dbcopy: reset sequence of %s: %w", i.table, err)
		}
	}
	return nil
}

// bumpMariaDBAutoIncrement raises AUTO_INCREMENT past sqlite_sequence where
// SQLite handed out ids above the copied ones.
func bumpMariaDBAutoIncrement(ctx context.Context, w db.Conn, seqs map[string]int64) error {
	names := make([]string, 0, len(seqs))
	for n := range seqs {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, table := range names {
		var maxID int64
		err := w.QueryRowContext(ctx, `SELECT COALESCE(MAX(id), 0) FROM `+quote(db.EngineMariaDB, table)).Scan(&maxID)
		if err != nil {
			return fmt.Errorf("dbcopy: max id of %s: %w", table, err)
		}
		if seqs[table] <= maxID {
			continue
		}
		if _, err := w.ExecContext(ctx, fmt.Sprintf(`ALTER TABLE %s AUTO_INCREMENT = %d`, quote(db.EngineMariaDB, table), seqs[table]+1)); err != nil {
			return fmt.Errorf("dbcopy: AUTO_INCREMENT of %s: %w", table, err)
		}
	}
	return nil
}

// quote quotes an identifier for the engine. Names come from the schemas,
// never from user input.
func quote(e db.Engine, name string) string {
	if e == db.EngineMariaDB {
		return "`" + strings.ReplaceAll(name, "`", "``") + "`"
	}
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// strings1 runs a query returning one text column.
func strings1(ctx context.Context, r db.Runner, q string, args ...any) ([]string, error) {
	rows, err := r.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
