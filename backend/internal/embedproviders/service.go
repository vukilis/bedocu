// Package embedproviders holds which embed providers are on: BEDOCU_EMBEDS
// plus the switches admins set in Admin → Integrations, which win over it
// (decided 2026-12-25, v9.0.0). The set is cached in memory (one process),
// so the CSP header and the client config read it without a query.
package embedproviders

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/embeds"
)

// ErrNotFound: no such provider in the registry.
var ErrNotFound = errors.New("embedproviders: unknown provider")

// Set is an immutable snapshot of what is on. Every change makes a new one,
// so callers can cache what they derive from it by its pointer.
type Set struct {
	// Enabled are the provider ids that are on, in registry order.
	Enabled []string
	// FrameSrc is the value of the CSP directive frame-src for them.
	FrameSrc string
}

func newSet(on func(id string) bool) *Set {
	s := &Set{Enabled: []string{}}
	for _, id := range embeds.IDs() {
		if on(id) {
			s.Enabled = append(s.Enabled, id)
		}
	}
	s.FrameSrc = embeds.FrameSrc(s.Enabled)
	return s
}

// none is the Set of a nil (or zero) Service.
var none = newSet(func(string) bool { return false })

// Status is one provider and where its state comes from.
type Status struct {
	ID      string
	Label   string
	Enabled bool
	// FromEnv: BEDOCU_EMBEDS lists it.
	FromEnv bool
	// Overridden: an admin switched it by hand; the next three say who and
	// when (UpdatedBy nil once that account is deleted).
	Overridden        bool
	UpdatedAt         int64
	UpdatedBy         *int64
	UpdatedByUsername string
}

// Service reads and switches providers. A nil Service has none on.
type Service struct {
	db  *db.DB
	env []string
	now func() time.Time

	mu      sync.Mutex // serializes changes, so the cache follows the table
	current atomic.Pointer[Set]
}

// New loads the admins' switches on top of env, the ids of BEDOCU_EMBEDS.
func New(ctx context.Context, database *db.DB, env []string) (*Service, error) {
	s := &Service{db: database, env: slices.Clone(env), now: time.Now}
	sts, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	s.store(sts)
	return s, nil
}

// Current is what is on right now. Safe on a nil Service.
func (s *Service) Current() *Set {
	if s != nil {
		if set := s.current.Load(); set != nil {
			return set
		}
	}
	return none
}

// List returns every provider in registry order.
func (s *Service) List(ctx context.Context) ([]Status, error) {
	rows, err := s.db.Read.ListEmbedProviders(ctx)
	if err != nil {
		return nil, fmt.Errorf("list embed providers: %w", err)
	}
	return s.statuses(rows), nil
}

// statuses merges the registry, BEDOCU_EMBEDS and the switches. A row of a
// provider that left the registry is ignored.
func (s *Service) statuses(rows []gen.ListEmbedProvidersRow) []Status {
	out := make([]Status, 0, len(rows))
	for _, p := range embeds.All() {
		env := slices.Contains(s.env, p.ID)
		st := Status{ID: p.ID, Label: p.Label, Enabled: env, FromEnv: env}
		if i := slices.IndexFunc(rows, func(r gen.ListEmbedProvidersRow) bool { return r.Provider == p.ID }); i >= 0 {
			r := rows[i]
			st.Enabled, st.Overridden = r.Enabled, true
			st.UpdatedAt, st.UpdatedBy, st.UpdatedByUsername = r.UpdatedAt, r.UpdatedBy, r.UpdatedByUsername
		}
		out = append(out, st)
	}
	return out
}

// store makes the cached set follow sts.
func (s *Service) store(sts []Status) {
	s.current.Store(newSet(func(id string) bool {
		return slices.ContainsFunc(sts, func(st Status) bool { return st.ID == id && st.Enabled })
	}))
}

// SetEnabled switches a provider by hand: from now on this wins over
// BEDOCU_EMBEDS, also after a restart. changed is false when that switch was
// already set this way.
func (s *Service) SetEnabled(ctx context.Context, id string, enabled bool, by int64) (st Status, changed bool, err error) {
	return s.change(ctx, id, func(q gen.Querier, before Status) (bool, error) {
		if before.Overridden && before.Enabled == enabled {
			return false, nil
		}
		return true, q.SetEmbedProvider(ctx, gen.SetEmbedProviderParams{
			Provider: id, Enabled: enabled, UpdatedBy: &by, Now: s.now().UnixMilli(),
		})
	})
}

// Reset drops an admin's switch: the provider follows BEDOCU_EMBEDS again.
// changed is false when there was no switch.
func (s *Service) Reset(ctx context.Context, id string) (st Status, changed bool, err error) {
	return s.change(ctx, id, func(q gen.Querier, before Status) (bool, error) {
		if !before.Overridden {
			return false, nil
		}
		_, err := q.DeleteEmbedProvider(ctx, id)
		return true, err
	})
}

// change runs fn with the provider's state in one transaction, updates the
// cached set after the commit and returns the state after it.
func (s *Service) change(ctx context.Context, id string, fn func(q gen.Querier, before Status) (bool, error)) (Status, bool, error) {
	if _, ok := embeds.Get(id); !ok {
		return Status{}, false, ErrNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var sts []Status
	var changed bool
	load := func(q gen.Querier) error {
		rows, err := q.ListEmbedProviders(ctx)
		sts = s.statuses(rows)
		return err
	}
	find := func() Status {
		return sts[slices.IndexFunc(sts, func(st Status) bool { return st.ID == id })]
	}
	err := s.db.WithTx(ctx, func(q gen.Querier) error {
		err := load(q)
		if err != nil {
			return err
		}
		if changed, err = fn(q, find()); err != nil || !changed {
			return err
		}
		return load(q)
	})
	if err != nil {
		return Status{}, false, fmt.Errorf("change embed provider %s: %w", id, err)
	}
	s.store(sts)
	return find(), changed, nil
}
