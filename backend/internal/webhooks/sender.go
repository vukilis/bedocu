package webhooks

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/events"
)

// Sender tuning. One webhook has one request in flight, so a receiver gets
// its events roughly in order; the limits per host and per owner keep a slow
// receiver from using up all requests.
const (
	maxInFlight  = 32
	maxPerHost   = 4
	maxPerOwner  = 4 // not for instance-wide webhooks
	laneRows     = 50
	laneMaxAge   = 5 * time.Second // then the rows and the webhook are read again
	saveMax      = 100             // results per transaction
	saveWait     = 250 * time.Millisecond
	dbRetry      = time.Second
	idleWait     = time.Minute
	shutdownWait = 3 * time.Second // for requests in flight
)

// lane is the queue of one webhook. Only the sender's goroutine uses it.
type lane struct {
	id    int64
	due   int64 // unix ms before which there is nothing to do; 0 = look now
	rows  []gen.ListDueWebhookDeliveriesRow
	read  time.Time // when rows and the fields below were read
	owner int64
	name  string
	url   string
	host  string
	// secret is the signing secret in clear.
	secret  string
	busy    bool // a request is in flight; release ends it
	release func()
	// unsaved results: the rows can't be read again before they are saved.
	unsaved int
	dead    bool // nothing left to send
}

// result is a finished attempt of one delivery.
type result struct {
	lane *lane
	row  gen.ListDueWebhookDeliveriesRow
	res  attempt
	at   int64
}

// sender sends the due deliveries of every webhook. One goroutine decides
// (run); each request has its own.
type sender struct {
	s *Service

	mu     sync.Mutex
	poked  map[int64]bool // webhook → its settings changed
	wake   chan struct{}  // capacity 1
	stop   chan struct{}
	done   chan struct{}
	result chan result // capacity maxInFlight: never blocks a request

	// Only run uses these.
	lanes    map[int64]*lane
	order    []*lane // round robin from next
	next     int
	inFlight int
	hosts    map[string]int
	owners   map[int64]int
	saves    []result
	saveAt   time.Time // when saves are due
	broken   bool      // the last save failed: nothing new is sent
}

func newSender(s *Service) *sender {
	return &sender{
		s: s, poked: map[int64]bool{}, wake: make(chan struct{}, 1),
		stop: make(chan struct{}), done: make(chan struct{}), result: make(chan result, maxInFlight),
		lanes: map[int64]*lane{}, hosts: map[string]int{}, owners: map[int64]int{},
	}
}

// poke says that webhooks have something new to send; changed: they were
// edited, so what was read before is out of date. Never blocks.
func (d *sender) poke(ids []int64, changed bool) {
	d.mu.Lock()
	for _, id := range ids {
		d.poked[id] = d.poked[id] || changed
	}
	d.mu.Unlock()
	select {
	case d.wake <- struct{}{}:
	default:
	}
}

func (d *sender) lane(id int64) *lane {
	l := d.lanes[id]
	if l == nil {
		l = &lane{id: id}
		d.lanes[id] = l
		d.order = append(d.order, l)
	}
	return l
}

// takePokes moves the pokes into the lanes.
func (d *sender) takePokes() {
	d.mu.Lock()
	poked := d.poked
	d.poked = map[int64]bool{}
	d.mu.Unlock()
	for id, changed := range poked {
		l := d.lane(id)
		l.due = 0
		if changed {
			l.rows = nil
		}
	}
}

// run sends until stop is closed.
func (d *sender) run() {
	defer close(d.done)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	d.resume(ctx)
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		d.takePokes()
		if len(d.saves) >= saveMax || (len(d.saves) > 0 && !time.Now().Before(d.saveAt)) {
			d.save(ctx)
		}
		d.schedule(ctx)
		timer.Reset(d.wait())
		select {
		case <-d.stop:
			d.shutdown(ctx, cancel)
			return
		case r := <-d.result:
			d.finish(r)
			for len(d.result) > 0 {
				d.finish(<-d.result)
			}
		case <-d.wake:
		case <-timer.C:
		}
	}
}

// resume opens a lane for every webhook an earlier process left deliveries of.
func (d *sender) resume(ctx context.Context) {
	rows, err := d.s.db.Read.ListWebhookQueues(ctx)
	if err != nil {
		d.s.logger.ErrorContext(ctx, "webhooks: read the queue", "err", err)
		return
	}
	for _, r := range rows {
		d.lane(r.WebhookID).due = r.Due
	}
}

// wait is how long run may sleep when nothing happens.
func (d *sender) wait() time.Duration {
	w := idleWait
	if len(d.saves) > 0 {
		w = min(w, time.Until(d.saveAt))
	}
	if !d.broken && d.inFlight < maxInFlight {
		now := d.s.now().UnixMilli()
		for _, l := range d.order {
			// Lanes that wait for a request, for a save or for a limit are
			// looked at again when that is over.
			if !l.busy && l.unsaved == 0 && len(l.rows) == 0 {
				w = min(w, time.Duration(l.due-now)*time.Millisecond)
			}
		}
	}
	return max(w, 0)
}

// schedule starts as many requests as the limits allow.
func (d *sender) schedule(ctx context.Context) {
	if d.broken {
		return
	}
	now := d.s.now().UnixMilli()
	n := len(d.order)
	start := d.next
	for i := 0; i < n && d.inFlight < maxInFlight; i++ {
		k := (start + i) % n
		l := d.order[k]
		if l.busy {
			continue
		}
		if len(l.rows) > 0 && time.Since(l.read) > laneMaxAge {
			l.rows, l.due = nil, 0
		}
		if len(l.rows) == 0 && (l.due > now || l.unsaved > 0 || !d.read(ctx, l, now)) {
			continue
		}
		if d.hosts[l.host] >= maxPerHost || (l.owner != Instance && d.owners[l.owner] >= maxPerOwner) {
			continue
		}
		d.send(ctx, l)
		d.next = k + 1
	}
	d.order = slices.DeleteFunc(d.order, func(l *lane) bool {
		if l.dead {
			delete(d.lanes, l.id)
		}
		return l.dead
	})
}

// read fills a lane from the database and reports whether it has a delivery
// to send now.
func (d *sender) read(ctx context.Context, l *lane, now int64) bool {
	retry := func(err error) bool {
		d.s.logger.ErrorContext(ctx, "webhooks: read deliveries", "webhook_id", l.id, "err", err)
		l.due = now + dbRetry.Milliseconds()
		return false
	}
	t, err := d.s.db.Read.GetWebhookTarget(ctx, l.id)
	if errors.Is(err, sql.ErrNoRows) { // deleted, its deliveries with it
		l.dead = true
		return false
	}
	if err != nil {
		return retry(err)
	}
	reason := ""
	secret, serr := d.s.open(t.Secret)
	switch {
	case !t.Enabled:
		reason = errSwitchedOff
	case t.DisabledAt != nil || (t.MustChangePassword && t.HasPassword):
		reason = errOwnerBlocked
	case serr != nil:
		reason = errNoSecret
	}
	if reason != "" {
		if _, err := d.s.db.Write.CancelWebhookDeliveries(ctx, gen.CancelWebhookDeliveriesParams{LastError: reason, WebhookID: l.id}); err != nil {
			return retry(err)
		}
		l.dead = true
		return false
	}
	rows, err := d.s.db.Read.ListDueWebhookDeliveries(ctx, gen.ListDueWebhookDeliveriesParams{WebhookID: l.id, Now: &now, Lim: laneRows})
	if err != nil {
		return retry(err)
	}
	if len(rows) == 0 {
		if l.due, err = d.s.db.Read.NextWebhookAttempt(ctx, l.id); err != nil {
			return retry(err)
		}
		l.dead = l.due == 0
		return false
	}
	l.rows, l.read = rows, time.Now()
	l.owner, l.name, l.url, l.host, l.secret = Instance, t.Name, t.Url, "", secret
	if t.UserID != nil {
		l.owner = *t.UserID
	}
	if u, err := url.Parse(t.Url); err == nil {
		l.host = strings.ToLower(u.Host)
	}
	return true
}

// send starts the lane's next request.
func (d *sender) send(ctx context.Context, l *lane) {
	row := l.rows[0]
	if l.rows = l.rows[1:]; len(l.rows) == 0 {
		l.due = 0 // look again afterwards
	}
	l.busy = true
	d.inFlight++
	d.hosts[l.host]++
	d.owners[l.owner]++
	target, secret, host, owner := l.url, l.secret, l.host, l.owner
	go func() {
		res := d.s.post(ctx, target, secret, deliveryKey(row.ID, row.CreatedAt), row.EventType, row.Payload)
		d.result <- result{lane: l, row: row, res: res, at: d.s.now().UnixMilli()}
	}()
	// The lane may be read again (other host) while the request runs.
	l.release = func() {
		l.busy = false
		d.inFlight--
		if d.hosts[host]--; d.hosts[host] == 0 {
			delete(d.hosts, host)
		}
		if d.owners[owner]--; d.owners[owner] == 0 {
			delete(d.owners, owner)
		}
	}
}

// finish takes a result; it is saved with the next batch.
func (d *sender) finish(r result) {
	r.lane.release()
	r.lane.unsaved++
	if len(d.saves) == 0 {
		d.saveAt = time.Now().Add(saveWait)
	}
	d.saves = append(d.saves, r)
}

// outcome is what an attempt makes of its delivery.
func outcome(r result) gen.SaveWebhookAttemptParams {
	p := gen.SaveWebhookAttemptParams{
		Status: StatusFailed, Attempts: r.row.Attempts + 1,
		LastStatusCode: r.res.code, LastError: r.res.err, ID: r.row.ID, Final: 1,
	}
	switch {
	case r.res.ok():
		p.Status, p.DeliveredAt = StatusOK, &r.at
	case !r.res.gone() && p.Attempts < MaxAttempts:
		next := r.at + Backoff[p.Attempts-1].Milliseconds()
		p.Status, p.NextAttemptAt, p.Final = StatusPending, &next, 0
	}
	return p
}

// save writes the finished attempts and switches off webhooks whose
// receiver is gone or keeps failing.
func (d *sender) save(ctx context.Context) {
	var off []Disabled
	var told []int64
	err := d.s.db.WithTx(ctx, func(q gen.Querier) error {
		off, told = nil, nil
		reset := map[int64]bool{} // failure count known to be 0
		for _, r := range d.saves {
			p := outcome(r)
			if err := q.SaveWebhookAttempt(ctx, p); err != nil {
				return fmt.Errorf("save attempt: %w", err)
			}
			switch p.Status {
			case StatusPending:
				continue
			case StatusOK:
				if !reset[r.lane.id] {
					if err := q.ResetWebhookFailures(ctx, r.lane.id); err != nil {
						return fmt.Errorf("reset failures: %w", err)
					}
					reset[r.lane.id] = true
				}
				continue
			}
			delete(reset, r.lane.id)
			reason, err := countFailure(ctx, q, r)
			if err != nil {
				return err
			}
			if reason == "" {
				continue
			}
			users, switched, err := d.s.disable(ctx, q, r.lane.id, reason)
			if err != nil {
				return err
			}
			if switched {
				told = append(told, users...)
				off = append(off, Disabled{
					Webhook: Webhook{ID: r.lane.id, Owner: r.lane.owner, Name: r.lane.name, URL: r.lane.url}, Reason: reason,
				})
			}
		}
		return nil
	})
	if err != nil {
		d.s.logger.ErrorContext(ctx, "webhooks: save results", "count", len(d.saves), "err", err)
		d.broken, d.saveAt = true, time.Now().Add(dbRetry)
		return
	}
	for _, r := range d.saves {
		r.lane.unsaved = 0
	}
	d.saves, d.broken = d.saves[:0], false
	for _, o := range off {
		d.s.logger.WarnContext(ctx, "webhook switched off", "webhook_id", o.Webhook.ID, "reason", o.Reason)
		if l := d.lanes[o.Webhook.ID]; l != nil {
			l.rows, l.due = nil, 0
		}
		if d.s.opts.OnDisabled != nil {
			d.s.opts.OnDisabled(o)
		}
	}
	if len(off) > 0 {
		select {
		case d.s.reload <- struct{}{}:
		default:
		}
	}
	if len(told) > 0 {
		slices.Sort(told)
		d.s.opts.Bus.Publish(events.Event{
			Type: events.NotificationCreated, UserIDs: slices.Compact(told), Meta: map[string]any{"kind": NotificationKind},
		})
	}
}

// countFailure adds a failed delivery to its webhook and answers why the
// webhook has to be switched off now ("" = it doesn't).
func countFailure(ctx context.Context, q gen.Querier, r result) (string, error) {
	if err := q.BumpWebhookFailures(ctx, r.lane.id); err != nil {
		return "", fmt.Errorf("count failure: %w", err)
	}
	if r.res.gone() {
		return ReasonGone, nil
	}
	n, err := q.GetWebhookFailures(ctx, r.lane.id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) { // deleted meanwhile
		return "", fmt.Errorf("read failures: %w", err)
	}
	if n >= MaxFailures {
		return ReasonFailures, nil
	}
	return "", nil
}

// disable switches a webhook off, gives up on its queue and notifies its
// owner (or the admins). switched is false when it was off already.
func (s *Service) disable(ctx context.Context, q gen.Querier, id int64, reason string) (users []int64, switched bool, err error) {
	now := s.now().UnixMilli()
	n, err := q.DisableWebhook(ctx, gen.DisableWebhookParams{Reason: reason, Now: now, ID: id})
	if err != nil {
		return nil, false, fmt.Errorf("disable webhook: %w", err)
	}
	if n == 0 {
		return nil, false, nil
	}
	if _, err := q.CancelWebhookDeliveries(ctx, gen.CancelWebhookDeliveriesParams{LastError: errSwitchedOff, WebhookID: id}); err != nil {
		return nil, false, fmt.Errorf("cancel deliveries: %w", err)
	}
	if users, err = q.ListWebhookRecipients(ctx, id); err != nil {
		return nil, false, fmt.Errorf("list recipients: %w", err)
	}
	for _, uid := range users {
		if err := q.CreateWebhookNotification(ctx, gen.CreateWebhookNotificationParams{UserID: uid, WebhookID: &id, Now: now}); err != nil {
			return nil, false, fmt.Errorf("notify: %w", err)
		}
	}
	return users, true, nil
}

// shutdown lets requests in flight finish for a moment, saves what is known
// and leaves the rest queued.
func (d *sender) shutdown(ctx context.Context, cancel context.CancelFunc) {
	grace := time.After(shutdownWait)
	for d.inFlight > 0 {
		select {
		case r := <-d.result:
			d.finish(r)
		case <-grace:
			cancel()
			for d.inFlight > 0 { // cut off: stay pending
				(<-d.result).lane.release()
			}
		}
	}
	if len(d.saves) > 0 {
		d.save(context.WithoutCancel(ctx))
	}
	d.s.client.CloseIdleConnections()
}
