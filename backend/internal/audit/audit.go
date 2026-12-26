// Package audit is the user activity log (Settings → User Logs).
//
// Handlers call Log, which never blocks: entries go into a buffered channel
// and a single goroutine inserts them in batches (every FlushInterval or
// BatchSize entries, whichever comes first) through the write pool. Close
// drains the buffer; run it after the HTTP server has stopped and before the
// database is closed. If the buffer is full (the DB is stuck), entries are
// dropped and counted rather than slowing requests down.
package audit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
)

// Level is the severity of an entry.
type Level string

// Levels.
const (
	Info  Level = "info"
	Warn  Level = "warn"
	Error Level = "error"
)

// Levels lists every level (filter validation, frontend contract).
var Levels = []Level{Info, Warn, Error}

// Category groups entries by area.
type Category string

// Categories.
const (
	CatAuth       Category = "auth"
	CatDocument   Category = "document"
	CatProject    Category = "project"
	CatSettings   Category = "settings"
	CatAdmin      Category = "admin"
	CatAttachment Category = "attachment"
	CatSession    Category = "session"
)

// Categories lists every category (filter validation, frontend contract).
var Categories = []Category{CatAuth, CatDocument, CatProject, CatSettings, CatAdmin, CatAttachment, CatSession}

// Collection actions (v2.0.0 hierarchy): logged in area CatProject with
// target type TargetCollection. Keep the labels in
// frontend/src/features/settings/log-labels.ts in sync.
const (
	TargetCollection       = "collection"
	ActionCollectionCreate = "collection_create"
	ActionCollectionRename = "collection_rename"
	ActionCollectionMove   = "collection_move"
	ActionCollectionDelete = "collection_delete"
)

// Permission and appearance actions (v2.4.0 side panel): area CatProject,
// target type TargetProject or TargetCollection. Keep the labels in
// frontend/src/features/settings/log-labels.ts in sync.
const (
	TargetProject          = "project"
	ActionPermissionSet    = "permission_set"
	ActionPermissionDelete = "permission_delete"
	ActionAppearanceUpdate = "appearance_update"
)

// Group actions (v5.1.0): area CatAdmin, target type TargetGroup (meta
// name, username). Keep the labels in
// frontend/src/features/settings/log-labels.ts in sync.
const (
	TargetGroup             = "group"
	ActionGroupCreate       = "group_create"
	ActionGroupRename       = "group_rename"
	ActionGroupDelete       = "group_delete"
	ActionGroupMemberAdd    = "group_member_add"
	ActionGroupMemberRemove = "group_member_remove"
)

// ActionSSOGroupSync (v5.1.0, area CatAuth, target type "user"): an SSO
// sign-in changed the user's groups or admin role (meta provider, added,
// removed, admin). Logged only when something changed.
const ActionSSOGroupSync = "sso_group_sync"

// Blacklist actions (v5.1.0): rule and flag changes in area CatAdmin
// (target types TargetBlacklistRule, TargetBlacklistFlag), sign-ups stopped
// by a rule in CatAuth, content rejected or flagged in CatDocument. Keep the
// labels in frontend/src/features/settings/log-labels.ts in sync.
const (
	TargetBlacklistRule        = "blacklist_rule"
	TargetBlacklistFlag        = "blacklist_flag"
	ActionBlacklistRuleCreate  = "blacklist_rule_create"
	ActionBlacklistRuleUpdate  = "blacklist_rule_update"
	ActionBlacklistRuleDelete  = "blacklist_rule_delete"
	ActionBlacklistFlagResolve = "blacklist_flag_resolve"
	ActionSignupBlocked        = "signup_blocked"
	ActionContentBlocked       = "content_blocked"
	ActionContentFlagged       = "content_flagged"
)

// ActionLogsExport (v6.0.0, area CatAdmin): an admin downloaded the log as
// CSV (meta: the filters that were set, rows, error when interrupted). Keep
// the labels in frontend/src/features/settings/log-labels.ts in sync.
const ActionLogsExport = "logs_export"

// ActionEmbedUpdate (v9.0.0, area CatAdmin, target TargetEmbedProvider): an
// admin switched an embed provider or reset its switch (meta provider,
// enabled, reset). Keep the label in
// frontend/src/features/settings/log-labels.ts in sync.
const (
	TargetEmbedProvider = "embed_provider"
	ActionEmbedUpdate   = "embed_update"
)

// Tuning.
const (
	BatchSize     = 100
	FlushInterval = time.Second
	BufferSize    = 4096
	MaxPageSize   = 100
	// retentionChunk bounds how many rows one retention DELETE removes, so
	// the write lock is held only briefly.
	retentionChunk = 5000
)

// Entry is one log entry.
type Entry struct {
	// UserID is the acting user; <= 0 = none (anonymous / system).
	// httpapi.record fills 0 with the request's user; pass Anonymous to keep
	// an entry unattributed.
	UserID   int64
	Level    Level // "" = Info
	Category Category
	Action   string // snake_case, e.g. "login_failed"
	// TargetType and TargetID name what was acted on ("document", "42").
	TargetType string
	TargetID   string
	IP         string
	// Meta is stored as JSON; nil = {}.
	Meta map[string]any
	// At is when it happened; zero = now.
	At time.Time
}

// Anonymous is an Entry.UserID that stays unattributed.
const Anonymous int64 = -1

// ID formats an id for Entry.TargetID.
func ID(id int64) string { return strconv.FormatInt(id, 10) }

// Options configure a Service.
type Options struct {
	Logger *slog.Logger     // nil: slog.Default()
	Now    func() time.Time // nil: time.Now
	// FlushInterval and BatchSize override the defaults (tests).
	FlushInterval time.Duration
	BatchSize     int
	BufferSize    int
}

// Service writes and reads the audit log.
type Service struct {
	db     *db.DB
	logger *slog.Logger
	now    func() time.Time
	every  time.Duration
	batch  int

	ch      chan Entry
	flushCh chan chan struct{}
	stop    chan struct{}
	done    chan struct{}
	once    sync.Once
	dropped atomic.Int64
}

// New starts the background writer. Call Close to flush and stop it.
func New(d *db.DB, opts Options) *Service {
	s := &Service{
		db: d, logger: opts.Logger, now: opts.Now,
		every: opts.FlushInterval, batch: opts.BatchSize,
		stop: make(chan struct{}), done: make(chan struct{}), flushCh: make(chan chan struct{}),
	}
	if s.logger == nil {
		s.logger = slog.Default()
	}
	if s.now == nil {
		s.now = time.Now
	}
	if s.every <= 0 {
		s.every = FlushInterval
	}
	if s.batch <= 0 {
		s.batch = BatchSize
	}
	size := opts.BufferSize
	if size <= 0 {
		size = BufferSize
	}
	s.ch = make(chan Entry, size)
	go s.run()
	return s
}

// Log queues e without blocking. Safe on a nil Service (no-op), so handlers
// and tests without an audit log need no checks.
func (s *Service) Log(e Entry) {
	if s == nil {
		return
	}
	if e.At.IsZero() {
		e.At = s.now()
	}
	select {
	case s.ch <- e:
	default:
		if s.dropped.Add(1)%100 == 1 {
			s.logger.Warn("audit log buffer full, dropping entries", "dropped_total", s.dropped.Load())
		}
	}
}

// Flush waits until everything logged before the call is in the database.
func (s *Service) Flush(ctx context.Context) error {
	reply := make(chan struct{})
	select {
	case s.flushCh <- reply:
	case <-s.done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("audit: flush: %w", ctx.Err())
	}
	select {
	case <-reply:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("audit: flush: %w", ctx.Err())
	}
}

// Close stops the writer after flushing everything queued so far. Entries
// logged after Close are dropped.
func (s *Service) Close(ctx context.Context) error {
	s.once.Do(func() { close(s.stop) })
	select {
	case <-s.done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("audit: flush: %w", ctx.Err())
	}
}

func (s *Service) run() {
	defer close(s.done)
	t := time.NewTicker(s.every)
	defer t.Stop()
	buf := make([]Entry, 0, s.batch)
	flush := func() {
		if len(buf) == 0 {
			return
		}
		if err := s.insert(context.Background(), buf); err != nil {
			s.logger.Error("audit log: insert batch", "entries", len(buf), "err", err)
		}
		buf = buf[:0]
	}
	// drain writes everything queued right now.
	drain := func() {
		for {
			select {
			case e := <-s.ch:
				buf = append(buf, e)
				if len(buf) >= s.batch {
					flush()
				}
			default:
				flush()
				return
			}
		}
	}
	for {
		select {
		case e := <-s.ch:
			buf = append(buf, e)
			if len(buf) >= s.batch {
				flush()
			}
		case <-t.C:
			flush()
		case reply := <-s.flushCh:
			drain()
			close(reply)
		case <-s.stop:
			drain()
			return
		}
	}
}

// insert writes entries in one transaction.
func (s *Service) insert(ctx context.Context, entries []Entry) error {
	return s.db.WithTx(ctx, func(q gen.Querier) error {
		for _, e := range entries {
			if err := q.InsertAuditLog(ctx, toParams(e, s.now)); err != nil {
				return err
			}
		}
		return nil
	})
}

// Insert writes entries synchronously, for code paths without a running
// writer (the reset-admin CLI).
func Insert(ctx context.Context, d *db.DB, entries ...Entry) error {
	err := d.WithTx(ctx, func(q gen.Querier) error {
		for _, e := range entries {
			if err := q.InsertAuditLog(ctx, toParams(e, time.Now)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("audit: insert: %w", err)
	}
	return nil
}

func toParams(e Entry, now func() time.Time) gen.InsertAuditLogParams {
	if e.Level == "" {
		e.Level = Info
	}
	at := e.At
	if at.IsZero() {
		at = now()
	}
	meta := "{}"
	if len(e.Meta) > 0 {
		if b, err := json.Marshal(e.Meta); err == nil {
			meta = string(b)
		}
	}
	var uid *int64
	if e.UserID > 0 {
		uid = &e.UserID
	}
	return gen.InsertAuditLogParams{
		UserID: uid, CreatedAt: at.UnixMilli(), Level: string(e.Level), Category: string(e.Category),
		Action: e.Action, TargetType: e.TargetType, TargetID: e.TargetID, Ip: e.IP, MetaJson: meta,
	}
}

// DeleteOlderThan removes entries created before cutoff and returns how many.
func (s *Service) DeleteOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	var total int64
	for {
		n, err := s.db.Write.DeleteAuditLogsBefore(ctx, gen.DeleteAuditLogsBeforeParams{
			Before: cutoff.UnixMilli(), Lim: retentionChunk,
		})
		if err != nil {
			return total, fmt.Errorf("audit: retention: %w", err)
		}
		total += n
		if n < retentionChunk {
			return total, nil
		}
	}
}

// RunRetention deletes entries older than retention right away and then
// every interval, until ctx is done.
func (s *Service) RunRetention(ctx context.Context, retention, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		if n, err := s.DeleteOlderThan(ctx, s.now().Add(-retention)); err != nil {
			if ctx.Err() == nil {
				s.logger.ErrorContext(ctx, "audit log retention", "err", err)
			}
		} else if n > 0 {
			s.logger.InfoContext(ctx, "old audit log entries removed", "count", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// ---------------------------------------------------------------- reading

// ErrInvalidFilter is returned for a malformed filter or cursor.
var ErrInvalidFilter = errors.New("audit: invalid filter")

// Filter selects entries for List.
type Filter struct {
	// UserID restricts the list to one user; 0 = everyone (admin view).
	UserID int64
	// From and To bound created_at (unix ms, inclusive); 0 = unbounded.
	From, To int64
	Level    Level    // "" = any
	Category Category // "" = any
	// Action is one action name (snake_case, e.g. "login"); "" = any.
	Action string
	Cursor string
	Limit  int // <= 0 or > MaxPageSize: MaxPageSize
}

// Record is one stored entry.
type Record struct {
	ID         int64
	UserID     *int64 // nil = anonymous / system / deleted user
	Username   string // "" when UserID is nil
	CreatedAt  int64
	Level      Level
	Category   Category
	Action     string
	TargetType string
	TargetID   string
	IP         string
	Meta       json.RawMessage
}

// ValidLevel reports whether l is a known level.
func ValidLevel(l Level) bool { return slices.Contains(Levels, l) }

// ValidCategory reports whether c is a known category.
func ValidCategory(c Category) bool { return slices.Contains(Categories, c) }

func encodeCursor(at, id int64) string {
	return strconv.FormatInt(at, 10) + "." + strconv.FormatInt(id, 10)
}

func decodeCursor(c string) (at, id int64, err error) {
	a, b, ok := strings.Cut(c, ".")
	if !ok {
		return 0, 0, ErrInvalidFilter
	}
	at, err1 := strconv.ParseInt(a, 10, 64)
	id, err2 := strconv.ParseInt(b, 10, 64)
	if err1 != nil || err2 != nil || id <= 0 {
		return 0, 0, ErrInvalidFilter
	}
	return at, id, nil
}

// validAction reports whether a is a plausible action name: 1–64 of
// [a-z0-9_]. Unknown names are fine (they just match nothing).
func validAction(a string) bool {
	if len(a) == 0 || len(a) > 64 {
		return false
	}
	for _, c := range []byte(a) {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '_' {
			return false
		}
	}
	return true
}

// ValidateFilter checks f's level, category, action and range (not the
// cursor); it returns ErrInvalidFilter when one is malformed.
func ValidateFilter(f Filter) error {
	if (f.Level != "" && !ValidLevel(f.Level)) || (f.Category != "" && !ValidCategory(f.Category)) ||
		(f.Action != "" && !validAction(f.Action)) ||
		f.From < 0 || f.To < 0 || (f.To > 0 && f.From > f.To) {
		return ErrInvalidFilter
	}
	return nil
}

// List returns up to f.Limit entries, newest first, and the cursor of the
// next page ("" = last page).
func (s *Service) List(ctx context.Context, f Filter) ([]Record, string, error) {
	limit := f.Limit
	if limit <= 0 || limit > MaxPageSize {
		limit = MaxPageSize
	}
	return s.list(ctx, f, limit)
}

// exportBatch is how many entries Each reads per query.
const exportBatch = 500

// Each calls fn for every entry matching f (f.Limit is ignored), newest
// first, reading exportBatch entries per query so a large log is never held
// in memory; batch is called before each batch (e.g. to extend a write
// deadline). It stops at the first error of fn.
func (s *Service) Each(ctx context.Context, f Filter, batch func(), fn func(Record) error) error {
	for {
		if batch != nil {
			batch()
		}
		list, next, err := s.list(ctx, f, exportBatch)
		if err != nil {
			return err
		}
		for _, r := range list {
			if err := fn(r); err != nil {
				return err
			}
		}
		if next == "" {
			return nil
		}
		f.Cursor = next
	}
}

// list is List with any limit > 0.
func (s *Service) list(ctx context.Context, f Filter, limit int) ([]Record, string, error) {
	if err := ValidateFilter(f); err != nil {
		return nil, "", err
	}
	beforeAt, beforeID := int64(math.MaxInt64), int64(math.MaxInt64)
	if f.To > 0 {
		// Inclusive upper bound: everything at To sorts before (To, MaxInt64).
		beforeAt = f.To
	}
	if f.Cursor != "" {
		at, id, err := decodeCursor(f.Cursor)
		if err != nil {
			return nil, "", err
		}
		if at < beforeAt || (at == beforeAt && id < beforeID) {
			beforeAt, beforeID = at, id
		}
	}
	lim := int64(limit) + 1
	var out []Record
	if f.UserID > 0 {
		uid := f.UserID
		rows, err := s.db.Read.ListUserAuditLogs(ctx, gen.ListUserAuditLogsParams{
			UserID: &uid, BeforeAt: beforeAt, BeforeID: beforeID, FromAt: f.From,
			Level: string(f.Level), Category: string(f.Category), Action: f.Action, Lim: lim,
		})
		if err != nil {
			return nil, "", fmt.Errorf("audit: list: %w", err)
		}
		out = make([]Record, len(rows))
		for i, r := range rows {
			out[i] = record(gen.ListAuditLogsRow(r))
		}
	} else {
		rows, err := s.db.Read.ListAuditLogs(ctx, gen.ListAuditLogsParams{
			BeforeAt: beforeAt, BeforeID: beforeID, FromAt: f.From,
			Level: string(f.Level), Category: string(f.Category), Action: f.Action, Lim: lim,
		})
		if err != nil {
			return nil, "", fmt.Errorf("audit: list: %w", err)
		}
		out = make([]Record, len(rows))
		for i, r := range rows {
			out[i] = record(r)
		}
	}
	next := ""
	if len(out) > limit {
		out = out[:limit]
		last := out[len(out)-1]
		next = encodeCursor(last.CreatedAt, last.ID)
	}
	return out, next, nil
}

func record(r gen.ListAuditLogsRow) Record {
	meta := json.RawMessage(r.MetaJson)
	if !json.Valid(meta) {
		meta = json.RawMessage("{}")
	}
	return Record{
		ID: r.ID, UserID: r.UserID, Username: r.Username, CreatedAt: r.CreatedAt,
		Level: Level(r.Level), Category: Category(r.Category), Action: r.Action,
		TargetType: r.TargetType, TargetID: r.TargetID, IP: r.Ip, Meta: meta,
	}
}
