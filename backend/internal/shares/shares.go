// Package shares implements public read-only document links (/s/<token>,
// AGENTS.md "Public share links").
//
// A link belongs to one document and works while it is not revoked, not
// expired, and the document is active. Archiving a document revokes its
// links (notes.ArchiveDocument, same transaction); deleting it removes them
// (FK cascade). A document has at most one live link at a time. Who may
// create, list or revoke a document's links (admin, owner, role can_write)
// is decided by the caller through rbac.
//
// Every successful change publishes one event on Options.Events after it is
// committed (share.created, share.revoked, share.updated, share.expired);
// archiving revokes links in the notes transaction and is covered by
// document.archived instead.
package shares

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/events"
	"github.com/vukilis/bedocu/internal/notes"
)

// Errors.
var (
	// ErrNotFound: no such link, or it is revoked/expired, or its document
	// is archived, missing or gone.
	ErrNotFound = errors.New("shares: not found")
	// ErrExists: the document already has a live link.
	ErrExists = errors.New("shares: document already has a public link")
	// ErrInvalid: bad input (expiry, cursor).
	ErrInvalid = errors.New("shares: invalid input")
)

// tokenBytes is the random part of a token; base64url without padding gives
// 43 characters.
const (
	tokenBytes = 32
	tokenLen   = 43
	// MaxPageSize caps the admin list page.
	MaxPageSize = 100
)

// AllowedExpiryDays are the expiry choices offered by the UI (0 = never).
var AllowedExpiryDays = []int{0, 1, 7, 30}

// Options configure a Service.
type Options struct {
	Logger *slog.Logger     // nil: slog.Default()
	Now    func() time.Time // nil: time.Now
	Events *events.Bus      // nil: no events
}

// Service manages document_shares.
type Service struct {
	db     *db.DB
	notes  *notes.Service
	logger *slog.Logger
	now    func() time.Time
	events *events.Bus
}

// NewService returns a Service.
func NewService(d *db.DB, n *notes.Service, opts Options) *Service {
	s := &Service{db: d, notes: n, logger: opts.Logger, now: opts.Now, events: opts.Events}
	if s.logger == nil {
		s.logger = slog.Default()
	}
	if s.now == nil {
		s.now = time.Now
	}
	return s
}

func newToken() (string, error) {
	b := make([]byte, tokenBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("shares: token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// validToken is a cheap shape check before any DB lookup.
func validToken(t string) bool {
	if len(t) != tokenLen {
		return false
	}
	for i := 0; i < len(t); i++ {
		c := t[i]
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '-' && c != '_' {
			return false
		}
	}
	return true
}

// Create makes a public link for active document docID, valid for
// expiryDays days (0 = never; one of AllowedExpiryDays). ErrExists if the
// document already has a live link. The caller has checked permission.
func (s *Service) Create(ctx context.Context, userID, docID int64, expiryDays int) (gen.DocumentShare, error) {
	if !slices.Contains(AllowedExpiryDays, expiryDays) {
		return gen.DocumentShare{}, fmt.Errorf("%w: expiry must be one of %v days", ErrInvalid, AllowedExpiryDays)
	}
	token, err := newToken()
	if err != nil {
		return gen.DocumentShare{}, err
	}
	now := s.now()
	var expires *int64
	if expiryDays > 0 {
		e := now.Add(time.Duration(expiryDays) * 24 * time.Hour).UnixMilli()
		expires = &e
	}
	var (
		share     gen.DocumentShare
		projectID int64
	)
	// The check and the insert share one write transaction (BEGIN
	// IMMEDIATE), so two concurrent creates cannot both succeed.
	err = s.db.WithTx(ctx, func(q gen.Querier) error {
		doc, err := q.GetDocument(ctx, docID)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && doc.ArchivedAt != nil) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		projectID = doc.ProjectID
		live, err := q.ListLiveDocumentShares(ctx, gen.ListLiveDocumentSharesParams{DocumentID: docID, Now: now.UnixMilli()})
		if err != nil {
			return err
		}
		if len(live) > 0 {
			return ErrExists
		}
		uid := userID
		share, err = q.CreateDocumentShare(ctx, gen.CreateDocumentShareParams{
			DocumentID: docID, Token: token, CreatedBy: &uid, Now: now.UnixMilli(), ExpiresAt: expires,
		})
		return err
	})
	if err != nil {
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrExists) {
			return gen.DocumentShare{}, err
		}
		return gen.DocumentShare{}, fmt.Errorf("shares: create: %w", err)
	}
	s.publish(ctx, events.ShareCreated, userID, share.ID, docID, projectID, nil)
	return share, nil
}

// ListLive returns the live links of document docID, newest first.
func (s *Service) ListLive(ctx context.Context, docID int64) ([]gen.ListLiveDocumentSharesRow, error) {
	rows, err := s.db.Read.ListLiveDocumentShares(ctx, gen.ListLiveDocumentSharesParams{DocumentID: docID, Now: s.now().UnixMilli()})
	if err != nil {
		return nil, fmt.Errorf("shares: list: %w", err)
	}
	return rows, nil
}

// Get returns link id (in any state).
func (s *Service) Get(ctx context.Context, id int64) (gen.DocumentShare, error) {
	sh, err := s.db.Read.GetDocumentShare(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return sh, ErrNotFound
	}
	if err != nil {
		return sh, fmt.Errorf("shares: get: %w", err)
	}
	return sh, nil
}

// Revoke ends link id. ErrNotFound if it does not exist or was already
// revoked or expired. The event's actor is the context's user (auth), if any.
func (s *Service) Revoke(ctx context.Context, id int64) error {
	now := s.now().UnixMilli()
	sh, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if sh.ExpiresAt != nil && *sh.ExpiresAt <= now {
		return ErrNotFound
	}
	n, err := s.db.Write.RevokeDocumentShare(ctx, gen.RevokeDocumentShareParams{Now: now, ID: id})
	if err != nil {
		return fmt.Errorf("shares: revoke: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	s.publish(ctx, events.ShareRevoked, actor(ctx), id, sh.DocumentID, 0, nil)
	return nil
}

// Cursor of ListAll: base64url("<created_at>:<id>").
func encodeCursor(at, id int64) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(at, 10) + ":" + strconv.FormatInt(id, 10)))
}

func decodeCursor(c string) (at, id int64, err error) {
	b, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil {
		return 0, 0, ErrInvalid
	}
	atStr, idStr, ok := strings.Cut(string(b), ":")
	at, err1 := strconv.ParseInt(atStr, 10, 64)
	id, err2 := strconv.ParseInt(idStr, 10, 64)
	if !ok || err1 != nil || err2 != nil || id <= 0 {
		return 0, 0, ErrInvalid
	}
	return at, id, nil
}

// Status selects the links ListAll returns.
type Status int64

// Link states (values of the ListAdminShares status argument).
const (
	StatusLive    Status = 1
	StatusExpired Status = 2
	StatusRevoked Status = 3
)

// ParseStatus maps "live" (also ""), "expired" and "revoked" to a Status.
func ParseStatus(s string) (Status, bool) {
	switch s {
	case "", "live":
		return StatusLive, true
	case "expired":
		return StatusExpired, true
	case "revoked":
		return StatusRevoked, true
	}
	return 0, false
}

// Filter narrows ListAll. Zero ProjectID / CreatedBy = any.
type Filter struct {
	Status    Status // 0 = StatusLive
	ProjectID int64
	CreatedBy int64
}

// ListAll returns one page of the links matching f (admin view), newest
// first, and the next cursor ("" = last page).
func (s *Service) ListAll(ctx context.Context, f Filter, cursor string, limit int) ([]gen.ListAdminSharesRow, string, error) {
	if limit <= 0 || limit > MaxPageSize {
		limit = MaxPageSize
	}
	if f.Status == 0 {
		f.Status = StatusLive
	}
	p := gen.ListAdminSharesParams{
		Status: int64(f.Status), Now: s.now().UnixMilli(), ProjectID: f.ProjectID, CreatedBy: f.CreatedBy,
		Lim: int64(limit) + 1,
	}
	if cursor != "" {
		at, id, err := decodeCursor(cursor)
		if err != nil {
			return nil, "", err
		}
		p.BeforeAt, p.BeforeID = at, id
	}
	rows, err := s.db.Read.ListAdminShares(ctx, p)
	if err != nil {
		return nil, "", fmt.Errorf("shares: list all: %w", err)
	}
	next := ""
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[limit-1]
		next = encodeCursor(last.CreatedAt, last.ID)
	}
	return rows, next, nil
}

// SetExpiry changes when live link id expires (nil = never). The new time
// must lie in the future. ErrNotFound when the link is not live; returns
// the link as it was before. The event's actor is the context's user (auth),
// if any.
func (s *Service) SetExpiry(ctx context.Context, id int64, expiresAt *int64) (gen.DocumentShare, error) {
	now := s.now().UnixMilli()
	if expiresAt != nil && *expiresAt <= now {
		return gen.DocumentShare{}, fmt.Errorf("%w: expires_at must be in the future", ErrInvalid)
	}
	sh, err := s.Get(ctx, id)
	if err != nil {
		return sh, err
	}
	n, err := s.db.Write.UpdateDocumentShareExpiry(ctx, gen.UpdateDocumentShareExpiryParams{
		ExpiresAt: expiresAt, ID: id, Now: now,
	})
	if err != nil {
		return sh, fmt.Errorf("shares: set expiry: %w", err)
	}
	if n == 0 {
		return sh, ErrNotFound
	}
	s.publish(ctx, events.ShareUpdated, actor(ctx), id, sh.DocumentID, 0, []string{"expires_at"})
	return sh, nil
}

// PublicDocument is what a public link shows.
type PublicDocument struct {
	ShareID    int64
	DocumentID int64
	ProjectID  int64
	Dir        string // relative to the project ([<collection>/][<folder>])
	Title      string
	Type       notes.DocType
	Content    string
	UpdatedAt  int64
	ExpiresAt  *int64
}

// Resolve returns the document behind a live link. ErrNotFound for unknown,
// revoked or expired tokens and for archived or missing documents.
func (s *Service) Resolve(ctx context.Context, token string) (PublicDocument, error) {
	if !validToken(token) {
		return PublicDocument{}, ErrNotFound
	}
	row, err := s.db.Read.GetLiveShareByToken(ctx, gen.GetLiveShareByTokenParams{Token: token, Now: s.now().UnixMilli()})
	if errors.Is(err, sql.ErrNoRows) {
		return PublicDocument{}, ErrNotFound
	}
	if err != nil {
		return PublicDocument{}, fmt.Errorf("shares: resolve: %w", err)
	}
	doc, err := s.notes.GetDocument(ctx, row.DocumentID)
	if errors.Is(err, notes.ErrNotFound) || (err == nil && doc.Missing) {
		return PublicDocument{}, ErrNotFound
	}
	if err != nil {
		return PublicDocument{}, fmt.Errorf("shares: resolve: %w", err)
	}
	return PublicDocument{
		ShareID: row.ID, DocumentID: doc.ID, ProjectID: doc.ProjectID, Dir: doc.Dir,
		Title: doc.Title, Type: notes.DocType(doc.Type), Content: doc.Content, UpdatedAt: doc.UpdatedAt, ExpiresAt: row.ExpiresAt,
	}, nil
}

// LiveDocumentID returns the document id behind a live link without reading
// the note (cheap enough for the public page's presence heartbeat).
// ErrNotFound for unknown, revoked or expired tokens.
func (s *Service) LiveDocumentID(ctx context.Context, token string) (int64, error) {
	if !validToken(token) {
		return 0, ErrNotFound
	}
	row, err := s.db.Read.GetLiveShareByToken(ctx, gen.GetLiveShareByTokenParams{Token: token, Now: s.now().UnixMilli()})
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("shares: live document: %w", err)
	}
	return row.DocumentID, nil
}

// LinkedAttachment reports whether the shared document links to attachment
// storedName (relative link into its project's _attachments/, outside
// fenced code). Only those attachments are served through the link.
func (p PublicDocument) LinkedAttachment(storedName string) bool {
	_, linked := notes.RebaseAttachmentLinks(p.Content, p.Dir, p.Dir)
	return slices.Contains(linked, storedName)
}

// Expired is a link that ExpireDue ended.
type Expired = gen.ExpireDueSharesRow

// ExpireDue marks links past their expiry as ended and returns them, each
// exactly once (for the audit log).
func (s *Service) ExpireDue(ctx context.Context) ([]Expired, error) {
	rows, err := s.db.Write.ExpireDueShares(ctx, s.now().UnixMilli())
	if err != nil {
		return nil, fmt.Errorf("shares: expire: %w", err)
	}
	for _, r := range rows {
		s.publish(ctx, events.ShareExpired, 0, r.ID, r.DocumentID, 0, nil)
	}
	return rows, nil
}

// RunExpiry calls ExpireDue every interval until ctx is done and passes the
// ended links to onExpired.
func (s *Service) RunExpiry(ctx context.Context, interval time.Duration, onExpired func(Expired)) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		rows, err := s.ExpireDue(ctx)
		if err != nil && ctx.Err() == nil {
			s.logger.ErrorContext(ctx, "share expiry sweep failed", "err", err)
		}
		for _, r := range rows {
			onExpired(r)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// actor is the id of the context's signed-in user, 0 when there is none.
func actor(ctx context.Context) int64 {
	if u := auth.UserFromContext(ctx); u != nil {
		return u.ID
	}
	return 0
}

// publish sends one share event after a committed change. projectID 0 is
// looked up from the document (one read, only while a bus is set); a lookup
// failure leaves it 0. Never carries the token.
func (s *Service) publish(ctx context.Context, typ events.Type, actorID, shareID, docID, projectID int64, fields []string) {
	if s.events == nil {
		return
	}
	if projectID == 0 {
		if doc, err := s.db.Read.GetDocument(ctx, docID); err == nil {
			projectID = doc.ProjectID
		}
	}
	s.events.Publish(events.Event{
		Type: typ, ActorID: actorID, ProjectID: projectID, DocumentID: docID,
		Fields: fields, Meta: map[string]any{"share_id": shareID},
	})
}
