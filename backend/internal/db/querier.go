package db

import (
	"errors"
	"fmt"

	"github.com/vukilis/bedocu/internal/db/gen"
)

// ErrNotWired: the engine connects and migrates, but its queries have no
// gen.Querier adapter yet.
var ErrNotWired = errors.New("queries not wired yet")

// newQuerier binds the engine's queries to a pool or transaction. SQLite
// uses the gen package directly; the server engines get their adapters from
// internal/db/gen/<engine> (a later step).
func newQuerier(engine Engine, dbtx gen.DBTX) (gen.Querier, error) {
	switch engine {
	case EngineSQLite:
		return gen.New(dbtx), nil
	case EnginePostgres:
		return newPostgresQuerier(dbtx), nil
	case EngineMariaDB:
		return newMariadbQuerier(dbtx), nil
	}
	return nil, fmt.Errorf("unknown engine %q", engine)
}
