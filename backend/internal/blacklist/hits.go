package blacklist

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/vukilis/bedocu/internal/db/gen"
)

// Hit counter (v6.0.0, migration SQLite 00036, Postgres/MariaDB 00016):
// blacklist_rules.hit_count and last_hit_at count how often a rule blocked
// a sign-up, rejected a save or flagged a note. Like the audit writer, a
// hit never waits on the database: RecordHit queues it without blocking,
// and RunHits sums the queue per rule and writes it every HitFlushInterval
// (and on Close). A hit that finds the queue full is dropped.

// Hit writer settings.
const (
	HitQueueSize     = 1024
	HitFlushInterval = time.Second
)

type hit struct{ id, at int64 }

type hitWriter struct {
	queue chan hit
	fmu   sync.Mutex // one flush at a time
	stop  chan struct{}
	done  chan struct{}
	once  sync.Once
	start sync.Once
}

func newHitWriter() *hitWriter {
	return &hitWriter{queue: make(chan hit, HitQueueSize), stop: make(chan struct{}), done: make(chan struct{})}
}

// RecordHit queues a hit of rule id (nil-safe, never blocks).
func (s *Service) RecordHit(id int64) {
	if s == nil || id <= 0 {
		return
	}
	select {
	case s.hits.queue <- hit{id: id, at: s.now().UnixMilli()}:
	default:
	}
}

// FlushHits writes the queued hits now.
func (s *Service) FlushHits(ctx context.Context) error {
	w := s.hits
	w.fmu.Lock()
	defer w.fmu.Unlock()
	last := map[int64]int64{} // rule id → time of its last hit
	n := map[int64]int64{}    // rule id → hits
drain:
	for {
		select {
		case h := <-w.queue:
			n[h.id]++
			last[h.id] = max(last[h.id], h.at)
		default:
			break drain
		}
	}
	var errs []error
	for id, c := range n {
		if err := s.db.Write.AddBlacklistRuleHits(ctx, gen.AddBlacklistRuleHitsParams{N: c, At: last[id], ID: id}); err != nil {
			errs = append(errs, err)
		}
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("blacklist: write hits: %w", err)
	}
	return nil
}

// RunHits writes queued hits every HitFlushInterval until ctx is done or
// Close is called, then writes what is left. Call it once, in its own
// goroutine.
func (s *Service) RunHits(ctx context.Context) {
	w := s.hits
	started := false
	w.start.Do(func() { started = true })
	if !started {
		return
	}
	defer close(w.done)
	t := time.NewTicker(HitFlushInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			_ = s.FlushHits(context.WithoutCancel(ctx))
			return
		case <-w.stop:
			return
		case <-t.C:
			_ = s.FlushHits(ctx)
		}
	}
}

// Close stops RunHits and writes the queued hits (also without RunHits).
// Safe to call more than once.
func (s *Service) Close(ctx context.Context) error {
	w := s.hits
	w.once.Do(func() { close(w.stop) })
	ran := true
	w.start.Do(func() { ran = false; close(w.done) })
	if ran {
		select {
		case <-w.done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return s.FlushHits(ctx)
}
