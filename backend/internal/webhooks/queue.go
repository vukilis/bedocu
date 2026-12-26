package webhooks

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/events"
	"github.com/vukilis/bedocu/internal/live"
)

// Matcher tuning.
const (
	// busBuffer is how many events may wait while a batch is written.
	busBuffer = 4096
	// A batch is written batchWait after its first event, or sooner with
	// batchMax events.
	batchWait = 200 * time.Millisecond
	batchMax  = 500
	// insertRows is how many deliveries one transaction (one INSERT) holds;
	// other writes get their turn between two.
	insertRows = 250
	insertTry  = 4
)

// hook is an enabled webhook as events are matched against it.
type hook struct {
	id      int64
	owner   int64
	types   map[events.Type]bool
	project int64 // 0 = every project
}

// wants reports whether h subscribed to e, visibility aside.
func (h *hook) wants(e *events.Event) bool {
	return h.types[e.Type] &&
		(h.project == 0 || h.project == e.ProjectID || h.project == e.PrevProjectID)
}

// owner is a user with enabled webhooks.
type owner struct {
	filter *live.Filter
	// blocked: disabled, or has to change the password first.
	blocked bool
	listed  bool // seen in the last loadOwners
}

// matcher turns events into deliveries. It runs on one goroutine.
type matcher struct {
	s      *Service
	hooks  []hook
	owners map[int64]*owner
	stale  bool // hooks must be read again
	seq    uint64
}

// delivery is a row about to be written to the queue.
type delivery struct {
	webhook int64
	seq     uint64
	typ     events.Type
	payload string
}

// runMatcher reads the bus until it is closed and drained.
func (s *Service) runMatcher() {
	defer close(s.matcherDone)
	ctx := context.Background() // Close bounds the wait
	m := &matcher{s: s, owners: map[int64]*owner{}, stale: true}
	m.settle(ctx)
	batch := make([]events.Event, 0, batchMax)
	for {
		select {
		case <-s.reload:
			m.stale = true
			m.settle(ctx)
		case e, ok := <-s.sub.C:
			if !ok {
				return
			}
			batch = append(batch[:0], e)
			open := true
			wait := time.NewTimer(batchWait)
			for open && len(batch) < batchMax {
				select {
				case e, ok = <-s.sub.C:
					if open = ok; ok {
						batch = append(batch, e)
					}
					continue
				case <-wait.C:
				}
				break
			}
			wait.Stop()
			// A webhook changed before these events were published has
			// signalled already.
			select {
			case <-s.reload:
				m.stale = true
			default:
			}
			m.handle(ctx, batch)
			if !open {
				return
			}
			m.settle(ctx)
		}
	}
}

// settle reads what the last batch made stale now rather than on the next
// event: a deleted project has to be judged with the state before it.
func (m *matcher) settle(ctx context.Context) {
	if err := m.load(ctx); err != nil {
		m.s.logger.ErrorContext(ctx, "webhooks: load", "err", err)
		return
	}
	for id, o := range m.owners {
		if err := o.filter.Refresh(ctx); err != nil {
			m.s.logger.ErrorContext(ctx, "webhooks: refresh visible projects", "user_id", id, "err", err)
		}
	}
}

// load reads the enabled webhooks again if they changed. Those that can't
// send anything (secret unreadable, project gone) are left out.
func (m *matcher) load(ctx context.Context) error {
	if !m.stale {
		return nil
	}
	rows, err := m.s.db.Read.ListEnabledWebhooks(ctx)
	if err != nil {
		return fmt.Errorf("list enabled webhooks: %w", err)
	}
	m.hooks = m.hooks[:0]
	for _, r := range rows {
		h := hook{id: r.ID, types: map[events.Type]bool{}}
		if r.UserID != nil {
			h.owner = *r.UserID
		}
		if r.ProjectLimited {
			if r.ProjectID == nil {
				continue
			}
			h.project = *r.ProjectID
		}
		if _, err := m.s.open(r.Secret); err != nil {
			m.s.logger.WarnContext(ctx, "webhook sends nothing: its signing secret can't be read (BEDOCU_SECRET_KEY changed or missing?)", "webhook_id", r.ID)
			continue
		}
		offered := OfferedTypes(h.owner == Instance)
		for _, t := range strings.Fields(r.EventTypes) {
			if slices.Contains(offered, events.Type(t)) {
				h.types[events.Type(t)] = true
			}
		}
		m.hooks = append(m.hooks, h)
	}
	m.stale = false
	return m.loadOwners(ctx)
}

// loadOwners reads the state of the webhook owners and keeps the filters of
// those already known.
func (m *matcher) loadOwners(ctx context.Context) error {
	rows, err := m.s.db.Read.ListWebhookOwners(ctx)
	if err != nil {
		return fmt.Errorf("list webhook owners: %w", err)
	}
	for _, o := range m.owners {
		o.listed = false
	}
	for _, r := range rows {
		u := &auth.User{ID: r.ID, Username: r.Username}
		if r.RoleNames != "" {
			u.Roles = strings.Split(r.RoleNames, "\x1f")
			slices.Sort(u.Roles)
		}
		o := m.owners[r.ID]
		if o == nil {
			o = &owner{filter: live.NewFilter(u, m.s.opts.Visible)}
			m.owners[r.ID] = o
		} else if !slices.Equal(o.filter.User().Roles, u.Roles) {
			o.filter.SetUser(u)
		}
		o.listed = true
		o.blocked = r.DisabledAt != nil || (r.MustChangePassword && r.HasPassword)
	}
	for id, o := range m.owners {
		if !o.listed {
			delete(m.owners, id)
		}
	}
	return nil
}

// handle matches a batch and writes the deliveries.
func (m *matcher) handle(ctx context.Context, batch []events.Event) {
	if gap := m.gap(batch); gap > 0 {
		m.s.logger.WarnContext(ctx, "webhook events dropped: too many at once", "count", gap, "dropped_total", m.s.Dropped())
		// One of them may have changed who sees what.
		m.stale = true
		for _, o := range m.owners {
			o.filter.Invalidate()
		}
	}
	if err := m.load(ctx); err != nil {
		m.s.logger.ErrorContext(ctx, "webhooks: load", "err", err)
	}
	if len(m.hooks) > 0 {
		var rows []delivery
		if err := m.loadOwners(ctx); err != nil {
			m.s.logger.ErrorContext(ctx, "webhooks: load owners", "err", err)
		}
		for i := range batch {
			rows = m.match(ctx, rows, &batch[i])
		}
		m.s.enqueue(ctx, rows)
	}
	for i := range batch {
		// The project a webhook is limited to may be gone now.
		m.stale = m.stale || batch[i].Type == events.ProjectDeleted
	}
}

// gap counts the events missing before and inside batch and remembers its end.
func (m *matcher) gap(batch []events.Event) (n uint64) {
	for i := range batch {
		if m.seq != 0 && batch[i].Seq > m.seq+1 {
			n += batch[i].Seq - m.seq - 1
		}
		m.seq = batch[i].Seq
	}
	return n
}

// match appends one delivery per webhook that gets e.
func (m *matcher) match(ctx context.Context, rows []delivery, e *events.Event) []delivery {
	// Every filter must see these, wanted or not (live.Filter).
	changesAccess := strings.HasPrefix(string(e.Type), "project.") || e.Type == events.AccessChanged
	allowed := map[int64]bool{} // per owner
	var bodies [4]string        // per hidden side
	for i := range m.hooks {
		h := &m.hooks[i]
		if !h.wants(e) {
			continue
		}
		hide := hidden{}
		if h.owner != Instance {
			o := m.owners[h.owner]
			if o == nil || o.blocked {
				continue
			}
			ok, known := allowed[h.owner]
			if !known {
				var err error
				if ok, err = o.filter.Allow(ctx, e); err != nil {
					m.s.logger.ErrorContext(ctx, "webhooks: check access", "webhook_id", h.id, "event", string(e.Type), "err", err)
					m.s.lost.Add(1)
				}
				allowed[h.owner] = ok
			}
			if !ok {
				continue
			}
			var err error
			if hide, err = hiddenSides(ctx, o.filter, e); err != nil {
				m.s.logger.ErrorContext(ctx, "webhooks: check access", "webhook_id", h.id, "event", string(e.Type), "err", err)
				m.s.lost.Add(1)
				continue
			}
			// Limited to the side the owner can't see: nothing to tell.
			if h.project != 0 && ((hide.current && h.project == e.ProjectID) || (hide.previous && h.project == e.PrevProjectID)) {
				continue
			}
		}
		k := 0
		if hide.current {
			k |= 1
		}
		if hide.previous {
			k |= 2
		}
		if bodies[k] == "" {
			bodies[k] = payload(m.s.opts.Bus.Epoch(), e, hide)
		}
		rows = append(rows, delivery{webhook: h.id, seq: e.Seq, typ: e.Type, payload: bodies[k]})
	}
	if changesAccess {
		for _, o := range m.owners {
			o.filter.Invalidate()
		}
	}
	return rows
}

// hiddenSides says which project of a move between two the user can't view.
func hiddenSides(ctx context.Context, f *live.Filter, e *events.Event) (hidden, error) {
	if e.PrevProjectID == 0 || e.PrevProjectID == e.ProjectID || e.ProjectID == 0 {
		return hidden{}, nil
	}
	now, err := f.Sees(ctx, e.ProjectID)
	if err != nil {
		return hidden{}, err
	}
	before, err := f.Sees(ctx, e.PrevProjectID)
	return hidden{current: !now, previous: !before}, err
}

// enqueue writes deliveries to the queue in short transactions and wakes
// the sender. What the database keeps refusing is dropped and counted.
func (s *Service) enqueue(ctx context.Context, rows []delivery) {
	for chunk := range slices.Chunk(rows, insertRows) {
		var err error
		for try := range insertTry {
			if try > 0 {
				time.Sleep(time.Duration(try*try) * 100 * time.Millisecond)
			}
			var ids []int64
			if ids, err = s.insert(ctx, chunk); err == nil {
				s.sender.poke(ids, false)
				break
			}
		}
		if err != nil {
			n := s.lost.Add(int64(len(chunk)))
			s.logger.ErrorContext(ctx, "webhook deliveries dropped: can't write the queue", "count", len(chunk), "dropped_total", n, "err", err)
		}
	}
}

// insert writes one chunk and returns the webhooks it holds rows for. Rows
// of webhooks that were deleted or switched off meanwhile are left out.
func (s *Service) insert(ctx context.Context, rows []delivery) ([]int64, error) {
	var ids []int64
	err := s.db.WithRawTx(ctx, func(tx *db.Tx, q gen.Querier) error {
		enabled, err := q.ListEnabledWebhookIDs(ctx)
		if err != nil {
			return fmt.Errorf("list enabled webhooks: %w", err)
		}
		on := make(map[int64]bool, len(enabled))
		for _, id := range enabled {
			on[id] = true
		}
		ids = ids[:0]
		args := make([]any, 0, 6*len(rows))
		now := s.now().UnixMilli()
		for _, r := range rows {
			if !on[r.webhook] {
				continue
			}
			if !slices.Contains(ids, r.webhook) {
				ids = append(ids, r.webhook)
			}
			args = append(args, r.webhook, int64(r.seq), string(r.typ), r.payload, now, now) //nolint:gosec // a process never publishes 2^63 events
		}
		if len(args) == 0 {
			return nil
		}
		query := "INSERT INTO webhook_deliveries (webhook_id, event_seq, event_type, payload, status, next_attempt_at, created_at) VALUES " +
			strings.TrimSuffix(strings.Repeat("(?, ?, ?, ?, 'pending', ?, ?), ", len(args)/6), ", ")
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			return fmt.Errorf("insert deliveries: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("queue webhook deliveries: %w", err)
	}
	return ids, nil
}
