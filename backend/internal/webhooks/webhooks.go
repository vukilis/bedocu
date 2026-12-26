// Package webhooks sends what happens in bedocu to URLs that users and
// admins register (v9.0.0, decided 2026-12-25).
//
// The parts:
//   - webhooks.go: the registered webhooks (create, change, rotate, log).
//   - payload.go: the offered event types, the JSON body (ids and changed
//     field names, never names or content) and its signature.
//   - queue.go: a bus subscriber that matches events to webhooks, applies
//     the owner's visibility (live.Filter) and writes one row per delivery
//     to webhook_deliveries.
//   - sender.go: sends the due rows, retries failed ones and switches off
//     webhooks that keep failing. A restart goes on with the pending rows.
//   - guard.go: the HTTP client, which only connects to public addresses.
package webhooks

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/events"
	"github.com/vukilis/bedocu/internal/live"
	"github.com/vukilis/bedocu/internal/secretbox"
)

// Limits and timing (decided 2026-12-25).
const (
	// MaxPerOwner is how many webhooks a user may have, and how many
	// instance-wide ones there may be.
	MaxPerOwner = 20
	MaxNameLen  = 64
	MaxURLLen   = 2048
	// MaxAttempts is how often a delivery is tried before it counts as
	// failed; Backoff is the wait after each failed attempt but the last.
	MaxAttempts = 8
	// MaxFailures failed deliveries in a row switch a webhook off.
	MaxFailures = 20
	// Timeout bounds one attempt, the answer's body included.
	Timeout = 10 * time.Second
	// Retention is how long the delivery log is kept.
	Retention = 14 * 24 * time.Hour
	// RetentionInterval is how often old deliveries are deleted.
	RetentionInterval = 24 * time.Hour
	// MaxPageSize caps a page of the delivery log.
	MaxPageSize = 100

	defaultPageSize = 25
	retentionChunk  = 5000
	secretPrefix    = "whsec_"
	secretBytes     = 32
)

// Backoff is the wait after failed attempt 1, 2, ... (about four times
// longer each time; the last attempt is some 9 hours after the first).
var Backoff = [MaxAttempts - 1]time.Duration{
	10 * time.Second, 40 * time.Second, 2 * time.Minute, 8 * time.Minute,
	30 * time.Minute, 2 * time.Hour, 6 * time.Hour,
}

// Instance is the owner id of the instance-wide webhooks, which admins
// manage and which get the events of every project.
const Instance int64 = 0

// Reasons bedocu switches a webhook off (webhooks.disabled_reason).
const (
	ReasonFailures = "failures" // MaxFailures failed deliveries in a row
	ReasonGone     = "gone"     // the receiver answered 410 Gone
)

// Problems that keep an enabled webhook from sending anything.
const (
	// ProblemSecret: the signing secret can't be read (BEDOCU_SECRET_KEY
	// changed or missing); it is never sent unsigned instead.
	ProblemSecret = "secret"
	// ProblemProject: it is limited to a project that was deleted.
	ProblemProject = "project"
)

// NotificationKind is the kind of the notification about a switched-off webhook.
const NotificationKind = "webhook_disabled"

var (
	// ErrNotFound: no such webhook (or delivery) of that owner.
	ErrNotFound = errors.New("webhook not found")
	// ErrLimit: the owner has MaxPerOwner webhooks already.
	ErrLimit = errors.New("too many webhooks")
	// ErrNoSecretKey: signing secrets can't be stored without BEDOCU_SECRET_KEY.
	ErrNoSecretKey = errors.New("BEDOCU_SECRET_KEY is not set")
	// ErrDisabled: a switched-off webhook sends nothing again.
	ErrDisabled = errors.New("webhook is switched off")
	// ErrInvalidCursor: the delivery log's cursor is malformed.
	ErrInvalidCursor = errors.New("invalid cursor")
)

// InvalidError is a validation failure; Msg is safe to show to the user.
type InvalidError struct{ Msg string }

func (e *InvalidError) Error() string { return e.Msg }

// Webhook is a registered webhook, without its secret.
type Webhook struct {
	ID         int64
	Owner      int64 // Instance or the user's id
	Name       string
	URL        string
	EventTypes []string // in catalogue order
	// ProjectID limits it to one project; nil with ProjectLimited means
	// that project was deleted and nothing is sent.
	ProjectID      *int64
	ProjectName    string // only filled by List
	ProjectLimited bool
	Enabled        bool
	DisabledReason string // "" | ReasonFailures | ReasonGone
	Problem        string // "" | ProblemSecret | ProblemProject
	FailureCount   int64  // failed deliveries in a row
	Pending        int64  // deliveries still to be sent (List)
	Retrying       int64  // those of them that failed before (List)
	CreatedBy      *int64
	CreatedByName  string // List
	CreatedAt      int64
	UpdatedAt      int64
}

// Host is the URL's host, for the activity log: the whole URL may hold a token.
func (w Webhook) Host() string {
	u, err := url.Parse(w.URL)
	if err != nil {
		return ""
	}
	return u.Host
}

// Delivery is one entry of a webhook's delivery log.
type Delivery struct {
	ID        int64
	Key       string // X-Bedocu-Delivery
	EventType string
	Payload   string // the JSON body
	Status    string // pending | ok | failed
	Attempts  int64
	// NextAttemptAt: nil when no further attempt is planned.
	NextAttemptAt *int64
	StatusCode    *int64 // the receiver's last answer; nil = none
	Error         string
	CreatedAt     int64
	DeliveredAt   *int64
}

// Delivery states (webhook_deliveries.status).
const (
	StatusPending = "pending"
	StatusOK      = "ok"
	StatusFailed  = "failed"
)

// Disabled tells OnDisabled which webhook was switched off and why.
type Disabled struct {
	Webhook Webhook // ID, Owner, Name and URL only
	Reason  string
}

// Options configures a Service.
type Options struct {
	DB  *db.DB
	Bus *events.Bus // nil: no events (tests)
	// Visible lists the projects a user can view (httpapi.LiveVisible).
	Visible live.VisibleFunc
	// SecretKey is BEDOCU_SECRET_KEY; "" = webhooks can't be created and
	// existing ones send nothing.
	SecretKey string
	// AllowPrivate allows http:// URLs and private addresses
	// (BEDOCU_WEBHOOK_ALLOW_PRIVATE).
	AllowPrivate bool
	Version      string // User-Agent: bedocu-webhooks/<version>
	Logger       *slog.Logger
	Now          func() time.Time
	// OnDisabled is called after a webhook was switched off automatically.
	OnDisabled func(Disabled)
}

// Service manages webhooks and sends their deliveries (after Start).
type Service struct {
	opts   Options
	db     *db.DB
	box    *secretbox.Box // nil without a secret key
	logger *slog.Logger
	now    func() time.Time
	client *http.Client
	agent  string

	sub    *events.Subscription
	lost   atomic.Int64  // events that could not be written to the queue
	reload chan struct{} // the webhooks changed (capacity 1)

	matcherDone chan struct{}
	sender      *sender
	startOnce   sync.Once
	closeOnce   sync.Once
}

// New builds a Service; call Start to receive events and send deliveries.
func New(opts Options) (*Service, error) {
	s := &Service{
		opts: opts, db: opts.DB, logger: opts.Logger, now: opts.Now,
		client: newClient(opts.AllowPrivate, nil), agent: "bedocu-webhooks/" + opts.Version,
		reload: make(chan struct{}, 1), matcherDone: make(chan struct{}),
	}
	if s.logger == nil {
		s.logger = slog.Default()
	}
	if s.now == nil {
		s.now = time.Now
	}
	if opts.SecretKey != "" {
		box, err := secretbox.New(opts.SecretKey)
		if err != nil {
			return nil, fmt.Errorf("webhooks: %w", err)
		}
		s.box = box
	}
	s.sender = newSender(s)
	return s, nil
}

// Start subscribes to the bus and starts sending, beginning with the
// deliveries an earlier process left behind.
func (s *Service) Start() {
	s.startOnce.Do(func() {
		s.sub = s.opts.Bus.Subscribe("webhooks", busBuffer)
		if s.sub == nil {
			close(s.matcherDone)
		} else {
			go s.runMatcher()
		}
		go s.sender.run()
	})
}

// Close writes the events still buffered to the queue, waits a moment for
// requests in flight and stops. Run it after the bus is closed and before
// the database is; unsent deliveries stay queued for the next start.
func (s *Service) Close(ctx context.Context) error {
	s.startOnce.Do(func() { // never started
		close(s.matcherDone)
		close(s.sender.done)
	})
	s.opts.Bus.Unsubscribe(s.sub)
	select {
	case <-s.matcherDone:
	case <-ctx.Done():
	}
	s.closeOnce.Do(func() { close(s.sender.stop) })
	select {
	case <-s.sender.done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("webhooks: close: %w", ctx.Err())
	}
}

// Dropped counts the events that never became deliveries since the start,
// because the queue could not keep up or the database refused them.
func (s *Service) Dropped() int64 {
	if s == nil {
		return 0
	}
	return s.sub.Dropped() + s.lost.Load()
}

// KeyConfigured reports whether signing secrets can be stored.
func (s *Service) KeyConfigured() bool { return s.box != nil }

// AllowPrivate reports whether http:// and private addresses are allowed.
func (s *Service) AllowPrivate() bool { return s.opts.AllowPrivate }

// Input is what a new webhook is made of. The caller has checked that the
// owner can view ProjectID.
type Input struct {
	Name       string
	URL        string
	EventTypes []string
	ProjectID  *int64 // nil = every project
	Enabled    bool
}

// Patch changes a webhook; nil fields stay as they are.
type Patch struct {
	Name       *string
	URL        *string
	EventTypes []string
	// Project, when set, replaces the project limit (ID nil = none).
	Project *ProjectLimit
	Enabled *bool
}

// ProjectLimit is a new project limit in a Patch.
type ProjectLimit struct{ ID *int64 }

func cleanName(name string) (string, error) {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		return "", &InvalidError{Msg: "name is required"}
	case utf8.RuneCountInString(name) > MaxNameLen:
		return "", &InvalidError{Msg: fmt.Sprintf("name must be at most %d characters", MaxNameLen)}
	case !utf8.ValidString(name) || strings.ContainsFunc(name, unicode.IsControl):
		return "", &InvalidError{Msg: "name contains invalid characters"}
	}
	return name, nil
}

// cleanTypes checks the event types against the ones offered to owner and
// returns them in catalogue order without repeats.
func cleanTypes(owner int64, types []string) ([]string, error) {
	offered := OfferedTypes(owner == Instance)
	for _, t := range types {
		if !slices.Contains(offered, events.Type(t)) {
			return nil, &InvalidError{Msg: "unknown event type " + strconv.Quote(t)}
		}
	}
	out := make([]string, 0, len(types))
	for _, t := range offered {
		if slices.Contains(types, string(t)) {
			out = append(out, string(t))
		}
	}
	if len(out) == 0 {
		return nil, &InvalidError{Msg: "pick at least one event"}
	}
	return out, nil
}

func newSecret() (string, error) {
	raw := make([]byte, secretBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("read random: %w", err)
	}
	return secretPrefix + base64.RawURLEncoding.EncodeToString(raw), nil
}

// seal makes a signing secret and its stored form.
func (s *Service) seal() (secret, sealed string, err error) {
	if s.box == nil {
		return "", "", ErrNoSecretKey
	}
	if secret, err = newSecret(); err != nil {
		return "", "", err
	}
	if sealed, err = s.box.Encrypt(secret); err != nil {
		return "", "", fmt.Errorf("seal secret: %w", err)
	}
	return secret, sealed, nil
}

// open reads a stored signing secret.
func (s *Service) open(sealed string) (string, error) {
	if s.box == nil {
		return "", ErrNoSecretKey
	}
	secret, err := s.box.Decrypt(sealed)
	if err != nil {
		return "", fmt.Errorf("open secret: %w", err)
	}
	return secret, nil
}

func (s *Service) fromRow(r gen.Webhook) Webhook {
	w := Webhook{
		ID: r.ID, Name: r.Name, URL: r.Url, EventTypes: strings.Fields(r.EventTypes),
		ProjectID: r.ProjectID, ProjectLimited: r.ProjectLimited, Enabled: r.Enabled,
		DisabledReason: r.DisabledReason, FailureCount: r.FailureCount,
		CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
	if r.UserID != nil {
		w.Owner = *r.UserID
	}
	if _, err := s.open(r.Secret); err != nil {
		w.Problem = ProblemSecret
	} else if r.ProjectLimited && r.ProjectID == nil {
		w.Problem = ProblemProject
	}
	return w
}

// List returns owner's webhooks, oldest first.
func (s *Service) List(ctx context.Context, owner int64) ([]Webhook, error) {
	rows, err := s.db.Read.ListWebhooks(ctx, owner)
	if err != nil {
		return nil, fmt.Errorf("list webhooks: %w", err)
	}
	backlogs, err := s.db.Read.ListWebhookBacklogs(ctx, owner)
	if err != nil {
		return nil, fmt.Errorf("list webhook backlogs: %w", err)
	}
	out := make([]Webhook, len(rows))
	for i, r := range rows {
		w := s.fromRow(gen.Webhook{
			ID: r.ID, UserID: r.UserID, Name: r.Name, Url: r.Url, Secret: r.Secret, EventTypes: r.EventTypes,
			ProjectID: r.ProjectID, ProjectLimited: r.ProjectLimited, Enabled: r.Enabled,
			FailureCount: r.FailureCount, DisabledReason: r.DisabledReason,
			CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		})
		w.ProjectName, w.CreatedByName = r.ProjectName, r.CreatedByUsername
		for _, b := range backlogs {
			if b.WebhookID == w.ID {
				w.Pending, w.Retrying = b.Pending, b.Retrying
			}
		}
		out[i] = w
	}
	return out, nil
}

// get reads one of owner's webhooks through q.
func get(ctx context.Context, q gen.Querier, owner, id int64) (gen.Webhook, error) {
	row, err := q.GetWebhook(ctx, gen.GetWebhookParams{ID: id, OwnerID: owner})
	if errors.Is(err, sql.ErrNoRows) {
		return gen.Webhook{}, ErrNotFound
	}
	if err != nil {
		return gen.Webhook{}, fmt.Errorf("get webhook: %w", err)
	}
	return row, nil
}

// Create registers a webhook of owner, made by user by, and returns it with
// its signing secret, which can't be read again. Errors: *InvalidError,
// ErrLimit, ErrNoSecretKey.
func (s *Service) Create(ctx context.Context, owner, by int64, in Input) (Webhook, string, error) {
	name, err := cleanName(in.Name)
	if err != nil {
		return Webhook{}, "", err
	}
	target, err := s.cleanURL(in.URL)
	if err != nil {
		return Webhook{}, "", err
	}
	types, err := cleanTypes(owner, in.EventTypes)
	if err != nil {
		return Webhook{}, "", err
	}
	secret, sealed, err := s.seal()
	if err != nil {
		return Webhook{}, "", err
	}
	var row gen.Webhook
	err = s.db.WithTx(ctx, func(q gen.Querier) error {
		n, err := q.CountWebhooks(ctx, owner)
		if err != nil {
			return fmt.Errorf("count: %w", err)
		}
		if n >= MaxPerOwner {
			return ErrLimit
		}
		p := gen.CreateWebhookParams{
			Name: name, Url: target, Secret: sealed, EventTypes: strings.Join(types, " "),
			ProjectID: in.ProjectID, ProjectLimited: in.ProjectID != nil, Enabled: in.Enabled,
			CreatedBy: &by, Now: s.now().UnixMilli(),
		}
		if owner != Instance {
			p.UserID = &owner
		}
		id, err := q.CreateWebhook(ctx, p)
		if err != nil {
			return fmt.Errorf("insert: %w", err)
		}
		row, err = get(ctx, q, owner, id)
		return err
	})
	if err != nil {
		return Webhook{}, "", fmt.Errorf("create webhook: %w", err)
	}
	s.changed(row.ID)
	return s.fromRow(row), secret, nil
}

// changed makes the matcher and the sender pick up a change to webhook id.
func (s *Service) changed(id int64) {
	select {
	case s.reload <- struct{}{}:
	default: // a reload is waiting already
	}
	s.sender.poke([]int64{id}, true)
}

// Update changes one of owner's webhooks and returns it before and after.
// Switching it on again forgets earlier failures; switching it off gives up
// on what it still had to send. Errors: *InvalidError, ErrNotFound.
func (s *Service) Update(ctx context.Context, owner, id int64, p Patch) (before, after Webhook, err error) {
	var name, target string
	var types []string
	if p.Name != nil {
		if name, err = cleanName(*p.Name); err != nil {
			return before, after, err
		}
	}
	if p.URL != nil {
		if target, err = s.cleanURL(*p.URL); err != nil {
			return before, after, err
		}
	}
	if p.EventTypes != nil {
		if types, err = cleanTypes(owner, p.EventTypes); err != nil {
			return before, after, err
		}
	}
	err = s.db.WithTx(ctx, func(q gen.Querier) error {
		old, err := get(ctx, q, owner, id)
		if err != nil {
			return err
		}
		row := old
		if p.Name != nil {
			row.Name = name
		}
		if p.URL != nil && target != row.Url {
			row.Url, row.FailureCount = target, 0
		}
		if p.EventTypes != nil {
			row.EventTypes = strings.Join(types, " ")
		}
		if p.Project != nil {
			row.ProjectID, row.ProjectLimited = p.Project.ID, p.Project.ID != nil
		}
		if p.Enabled != nil && *p.Enabled != row.Enabled {
			row.Enabled, row.FailureCount, row.DisabledReason = *p.Enabled, 0, ""
			if !row.Enabled {
				if _, err := q.CancelWebhookDeliveries(ctx, gen.CancelWebhookDeliveriesParams{
					LastError: errSwitchedOff, WebhookID: id,
				}); err != nil {
					return fmt.Errorf("cancel deliveries: %w", err)
				}
			}
		}
		row.UpdatedAt = s.now().UnixMilli()
		if err := q.UpdateWebhook(ctx, gen.UpdateWebhookParams{
			Name: row.Name, Url: row.Url, EventTypes: row.EventTypes, ProjectID: row.ProjectID,
			ProjectLimited: row.ProjectLimited, Enabled: row.Enabled, FailureCount: row.FailureCount,
			DisabledReason: row.DisabledReason, Now: row.UpdatedAt, ID: id,
		}); err != nil {
			return fmt.Errorf("update: %w", err)
		}
		before, after = s.fromRow(old), s.fromRow(row)
		return nil
	})
	if err != nil {
		return Webhook{}, Webhook{}, fmt.Errorf("update webhook: %w", err)
	}
	s.changed(id)
	return before, after, nil
}

// Delete removes one of owner's webhooks with its delivery log.
func (s *Service) Delete(ctx context.Context, owner, id int64) (Webhook, error) {
	var row gen.Webhook
	err := s.db.WithTx(ctx, func(q gen.Querier) error {
		var err error
		if row, err = get(ctx, q, owner, id); err != nil {
			return err
		}
		return q.DeleteWebhook(ctx, id)
	})
	if err != nil {
		return Webhook{}, fmt.Errorf("delete webhook: %w", err)
	}
	s.changed(id)
	return s.fromRow(row), nil
}

// RotateSecret replaces the signing secret of one of owner's webhooks and
// returns the new one. Errors: ErrNotFound, ErrNoSecretKey.
func (s *Service) RotateSecret(ctx context.Context, owner, id int64) (Webhook, string, error) {
	secret, sealed, err := s.seal()
	if err != nil {
		return Webhook{}, "", err
	}
	var row gen.Webhook
	err = s.db.WithTx(ctx, func(q gen.Querier) error {
		var err error
		if row, err = get(ctx, q, owner, id); err != nil {
			return err
		}
		row.Secret, row.UpdatedAt = sealed, s.now().UnixMilli()
		return q.UpdateWebhookSecret(ctx, gen.UpdateWebhookSecretParams{Secret: sealed, Now: row.UpdatedAt, ID: id})
	})
	if err != nil {
		return Webhook{}, "", fmt.Errorf("rotate webhook secret: %w", err)
	}
	s.changed(id)
	return s.fromRow(row), secret, nil
}

// deliveryKey is the X-Bedocu-Delivery header: the same for every attempt
// of a delivery. Ids alone could be reused after a webhook is deleted.
func deliveryKey(id, createdAt int64) string {
	return strconv.FormatInt(id, 10) + "-" + strconv.FormatInt(createdAt, 36)
}

func deliveryFromRow(r gen.WebhookDelivery) Delivery {
	return Delivery{
		ID: r.ID, Key: deliveryKey(r.ID, r.CreatedAt), EventType: r.EventType, Payload: r.Payload,
		Status: r.Status, Attempts: r.Attempts, NextAttemptAt: r.NextAttemptAt, StatusCode: r.LastStatusCode,
		Error: r.LastError, CreatedAt: r.CreatedAt, DeliveredAt: r.DeliveredAt,
	}
}

// Deliveries returns one page of a webhook's delivery log, newest first,
// and the next cursor ("" = last page). Errors: ErrNotFound, ErrInvalidCursor.
func (s *Service) Deliveries(ctx context.Context, owner, id int64, cursor string, limit int) ([]Delivery, string, error) {
	if limit <= 0 {
		limit = defaultPageSize
	}
	limit = min(limit, MaxPageSize)
	var before int64
	if cursor != "" {
		n, err := strconv.ParseInt(cursor, 10, 64)
		if err != nil || n <= 0 {
			return nil, "", ErrInvalidCursor
		}
		before = n
	}
	if _, err := get(ctx, s.db.Read, owner, id); err != nil {
		return nil, "", err
	}
	rows, err := s.db.Read.ListWebhookDeliveries(ctx, gen.ListWebhookDeliveriesParams{
		WebhookID: id, BeforeID: before, Lim: int64(limit) + 1,
	})
	if err != nil {
		return nil, "", fmt.Errorf("list webhook deliveries: %w", err)
	}
	next := ""
	if len(rows) > limit {
		rows = rows[:limit]
		next = strconv.FormatInt(rows[limit-1].ID, 10)
	}
	out := make([]Delivery, len(rows))
	for i, r := range rows {
		out[i] = deliveryFromRow(r)
	}
	return out, next, nil
}

// Redeliver queues a delivery again, whatever became of it, with the same
// body and delivery key. Errors: ErrNotFound, ErrDisabled.
func (s *Service) Redeliver(ctx context.Context, owner, id, deliveryID int64) (Webhook, Delivery, error) {
	var w Webhook
	var d gen.WebhookDelivery
	err := s.db.WithTx(ctx, func(q gen.Querier) error {
		row, err := get(ctx, q, owner, id)
		if err != nil {
			return err
		}
		if !row.Enabled {
			return ErrDisabled
		}
		w = s.fromRow(row)
		p := gen.GetWebhookDeliveryParams{ID: deliveryID, WebhookID: id}
		if _, err = q.GetWebhookDelivery(ctx, p); errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return fmt.Errorf("get delivery: %w", err)
		}
		now := s.now().UnixMilli()
		if err := q.RequeueWebhookDelivery(ctx, gen.RequeueWebhookDeliveryParams{Now: &now, ID: deliveryID}); err != nil {
			return fmt.Errorf("requeue: %w", err)
		}
		d, err = q.GetWebhookDelivery(ctx, p)
		return err
	})
	if err != nil {
		return Webhook{}, Delivery{}, fmt.Errorf("redeliver: %w", err)
	}
	s.sender.poke([]int64{id}, true)
	return w, deliveryFromRow(d), nil
}

// Test sends a ping to one of owner's webhooks right now, once, also when it
// is switched off, and returns the logged result. It never counts as a
// failure of the webhook. Errors: ErrNotFound.
func (s *Service) Test(ctx context.Context, owner, id int64) (Webhook, Delivery, error) {
	row, err := get(ctx, s.db.Read, owner, id)
	if err != nil {
		return Webhook{}, Delivery{}, err
	}
	now := s.now().UnixMilli()
	body := pingPayload(id, now)
	did, err := s.db.Write.CreateWebhookDelivery(ctx, gen.CreateWebhookDeliveryParams{
		WebhookID: id, EventType: TypePing, Payload: body, LastError: "interrupted", Now: now,
	})
	if err != nil {
		return Webhook{}, Delivery{}, fmt.Errorf("log webhook test: %w", err)
	}
	d := Delivery{
		ID: did, Key: deliveryKey(did, now), EventType: TypePing, Payload: body,
		Status: StatusFailed, Attempts: 1, CreatedAt: now,
	}
	var res attempt
	if secret, err := s.open(row.Secret); err != nil {
		res.err = errNoSecret
	} else {
		res = s.post(ctx, row.Url, secret, d.Key, TypePing, body)
	}
	d.StatusCode, d.Error = res.code, res.err
	if res.ok() {
		done := s.now().UnixMilli()
		d.Status, d.DeliveredAt = StatusOK, &done
	}
	// The result is kept even when the caller has gone away meanwhile.
	if err := s.db.Write.SaveWebhookAttempt(context.WithoutCancel(ctx), gen.SaveWebhookAttemptParams{
		Status: d.Status, Attempts: 1, LastStatusCode: d.StatusCode, LastError: d.Error,
		DeliveredAt: d.DeliveredAt, ID: did, Final: 1,
	}); err != nil {
		return Webhook{}, Delivery{}, fmt.Errorf("log webhook test: %w", err)
	}
	return s.fromRow(row), d, nil
}

// RunRetention deletes deliveries older than Retention now and then every
// interval, until ctx is done.
func (s *Service) RunRetention(ctx context.Context, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		n, err := s.DeleteOld(ctx)
		switch {
		case err != nil && ctx.Err() == nil:
			s.logger.ErrorContext(ctx, "webhook delivery retention", "err", err)
		case n > 0:
			s.logger.InfoContext(ctx, "old webhook deliveries removed", "count", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// DeleteOld deletes deliveries older than Retention, in chunks so the write
// connection is held only briefly.
func (s *Service) DeleteOld(ctx context.Context) (int64, error) {
	cutoff := s.now().Add(-Retention).UnixMilli()
	var total int64
	for {
		n, err := s.db.Write.DeleteOldWebhookDeliveries(ctx, gen.DeleteOldWebhookDeliveriesParams{Cutoff: cutoff, Lim: retentionChunk})
		if err != nil {
			return total, fmt.Errorf("delete old webhook deliveries: %w", err)
		}
		total += n
		if n < retentionChunk {
			return total, nil
		}
	}
}
