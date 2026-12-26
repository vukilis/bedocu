// Package apikeys manages users' API keys (v9.0.0): personal keys that
// authenticate requests with "Authorization: Bearer bdk_<prefix>_<secret>",
// limited to the scopes picked when the key was made. Only the SHA-256 of a
// key is stored; the key itself is shown once.
package apikeys

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
)

// Limits (decided 2026-12-25).
const (
	MaxPerUser    = 20
	MaxNameLen    = 64
	MaxExpiryDays = 365
	// expirySlack lets a client that computes "365 days from now" with a
	// clock slightly ahead of the server's through.
	expirySlack = time.Hour
)

// TokenPrefix starts every API key.
const TokenPrefix = "bdk_"

const (
	prefixLen      = 8
	prefixAlphabet = "abcdefghijklmnopqrstuvwxyz0123456789"
	secretBytes    = 32
	touchInterval  = time.Minute
)

var (
	// ErrNotFound: no such (unrevoked) key of that user.
	ErrNotFound = errors.New("api key not found")
	// ErrLimit: the user has MaxPerUser keys already.
	ErrLimit = errors.New("too many api keys")
)

// InvalidError is a validation failure; Msg is safe to show to the user.
type InvalidError struct{ Msg string }

func (e *InvalidError) Error() string { return e.Msg }

// Reasons a key is rejected (audit meta "reason").
const (
	ReasonMalformed = "malformed"
	ReasonUnknown   = "unknown"
	ReasonRevoked   = "revoked"
	ReasonExpired   = "expired"
	ReasonDisabled  = "account_disabled"
)

// RejectedError: the key does not authenticate anyone.
type RejectedError struct {
	Reason string
	Prefix string // the key's public part, "" when malformed
	// UserID is the owner when the whole key was right but is no longer
	// valid (revoked, expired, account disabled), else 0.
	UserID int64
}

func (e *RejectedError) Error() string { return "api key rejected: " + e.Reason }

// Key is an API key as its owner sees it.
type Key struct {
	ID         int64
	Name       string
	Prefix     string
	Scopes     auth.Scopes
	ExpiresAt  *int64
	CreatedAt  int64
	LastUsedAt *int64
	LastUsedIP string
}

// Service stores and checks API keys.
type Service struct {
	db     *db.DB
	logger *slog.Logger
	now    func() time.Time
}

// New builds a Service (nil logger: slog.Default, nil now: time.Now).
func New(d *db.DB, logger *slog.Logger, now func() time.Time) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	if now == nil {
		now = time.Now
	}
	return &Service{db: d, logger: logger, now: now}
}

// generate returns a new key and its public prefix.
func generate() (token, prefix string, err error) {
	raw := make([]byte, secretBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", "", fmt.Errorf("read random: %w", err)
	}
	p := make([]byte, 0, prefixLen)
	buf := make([]byte, 2*prefixLen)
	const limit = 256 - 256%len(prefixAlphabet) // reject the rest: no modulo bias
	for len(p) < prefixLen {
		if _, err := rand.Read(buf); err != nil {
			return "", "", fmt.Errorf("read random: %w", err)
		}
		for _, b := range buf {
			if int(b) < limit && len(p) < prefixLen {
				p = append(p, prefixAlphabet[int(b)%len(prefixAlphabet)])
			}
		}
	}
	prefix = string(p)
	return TokenPrefix + prefix + "_" + base64.RawURLEncoding.EncodeToString(raw), prefix, nil
}

// parse returns the prefix of a well-formed key.
func parse(token string) (prefix string, ok bool) {
	rest, ok := strings.CutPrefix(token, TokenPrefix)
	if !ok {
		return "", false
	}
	// The secret is base64url and may hold "_" itself: cut at the first.
	prefix, secret, ok := strings.Cut(rest, "_")
	if !ok || len(prefix) != prefixLen || strings.Trim(prefix, prefixAlphabet) != "" {
		return "", false
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(secret)
	return prefix, err == nil && len(raw) == secretBytes
}

func hash(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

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

// Create makes a key for userID and returns it with its secret token, which
// can't be read again. The caller has checked that the scopes exist.
// expiresAt is unix ms, nil = never. Errors: *InvalidError, ErrLimit.
func (s *Service) Create(ctx context.Context, userID int64, name string, scopes auth.Scopes, expiresAt *int64) (Key, string, error) {
	name, err := cleanName(name)
	if err != nil {
		return Key{}, "", err
	}
	if len(scopes) == 0 {
		return Key{}, "", &InvalidError{Msg: "pick at least one scope"}
	}
	now := s.now()
	if expiresAt != nil {
		if *expiresAt <= now.UnixMilli() {
			return Key{}, "", &InvalidError{Msg: "the expiry date must be in the future"}
		}
		if *expiresAt > now.Add(MaxExpiryDays*24*time.Hour+expirySlack).UnixMilli() {
			return Key{}, "", &InvalidError{Msg: fmt.Sprintf("a key can be valid for at most %d days", MaxExpiryDays)}
		}
	}
	k := Key{Name: name, Scopes: scopes, ExpiresAt: expiresAt, CreatedAt: now.UnixMilli()}
	var token string
	// A prefix clash (1 in 36^8) only needs another try.
	for try := 0; ; try++ {
		if token, k.Prefix, err = generate(); err != nil {
			return Key{}, "", err
		}
		err = s.db.WithTx(ctx, func(q gen.Querier) error {
			n, err := q.CountUserAPIKeys(ctx, userID)
			if err != nil {
				return fmt.Errorf("count: %w", err)
			}
			if n >= MaxPerUser {
				return ErrLimit
			}
			k.ID, err = q.CreateAPIKey(ctx, gen.CreateAPIKeyParams{
				UserID: userID, Name: name, Prefix: k.Prefix, KeyHash: hash(token),
				Scopes: scopes.String(), ExpiresAt: expiresAt, Now: k.CreatedAt,
			})
			return err
		})
		if err == nil {
			return k, token, nil
		}
		if !db.IsUniqueViolation(err) || try == 2 {
			return Key{}, "", fmt.Errorf("create api key: %w", err)
		}
	}
}

func fromRow(r gen.ApiKey) Key {
	return Key{
		ID: r.ID, Name: r.Name, Prefix: r.Prefix, Scopes: auth.ScopesFromString(r.Scopes),
		ExpiresAt: r.ExpiresAt, CreatedAt: r.CreatedAt, LastUsedAt: r.LastUsedAt, LastUsedIP: r.LastUsedIp,
	}
}

// List returns userID's unrevoked keys, newest first (expired ones too).
func (s *Service) List(ctx context.Context, userID int64) ([]Key, error) {
	rows, err := s.db.Read.ListUserAPIKeys(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list api keys: %w", err)
	}
	out := make([]Key, len(rows))
	for i, r := range rows {
		out[i] = fromRow(r)
	}
	return out, nil
}

// change runs fn on one of userID's keys and returns the key as it was.
func (s *Service) change(ctx context.Context, userID, id int64, fn func(gen.Querier) (int64, error)) (Key, error) {
	var k Key
	err := s.db.WithTx(ctx, func(q gen.Querier) error {
		row, err := q.GetUserAPIKey(ctx, gen.GetUserAPIKeyParams{ID: id, UserID: userID})
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("get: %w", err)
		}
		k = fromRow(row)
		_, err = fn(q)
		return err
	})
	if err != nil {
		return Key{}, fmt.Errorf("change api key: %w", err)
	}
	return k, nil
}

// Rename renames one of userID's keys and returns it with the old name.
// Errors: *InvalidError, ErrNotFound.
func (s *Service) Rename(ctx context.Context, userID, id int64, name string) (old Key, updated Key, err error) {
	name, err = cleanName(name)
	if err != nil {
		return Key{}, Key{}, err
	}
	old, err = s.change(ctx, userID, id, func(q gen.Querier) (int64, error) {
		return q.RenameAPIKey(ctx, gen.RenameAPIKeyParams{Name: name, ID: id, UserID: userID})
	})
	updated = old
	updated.Name = name
	return old, updated, err
}

// Revoke ends one of userID's keys and returns it. Errors: ErrNotFound.
func (s *Service) Revoke(ctx context.Context, userID, id int64) (Key, error) {
	now := s.now().UnixMilli()
	return s.change(ctx, userID, id, func(q gen.Querier) (int64, error) {
		return q.RevokeAPIKey(ctx, gen.RevokeAPIKeyParams{Now: &now, ID: id, UserID: userID})
	})
}

// Authenticate resolves a key to its user and credential, and records its
// use (from ip) at most once a minute. Nothing is cached, so a revoked key
// or a disabled account stops working on the next request. Errors:
// *RejectedError or an internal error.
func (s *Service) Authenticate(ctx context.Context, token, ip string) (*auth.User, *auth.Credential, error) {
	prefix, ok := parse(token)
	if !ok {
		return nil, nil, &RejectedError{Reason: ReasonMalformed}
	}
	row, err := s.db.Read.GetAPIKeyWithUser(ctx, prefix)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, &RejectedError{Reason: ReasonUnknown, Prefix: prefix}
	}
	if err != nil {
		return nil, nil, fmt.Errorf("get api key: %w", err)
	}
	if subtle.ConstantTimeCompare(row.KeyHash, hash(token)) != 1 {
		return nil, nil, &RejectedError{Reason: ReasonUnknown, Prefix: prefix}
	}
	now := s.now().UnixMilli()
	reason := ""
	switch {
	case row.DisabledAt != nil:
		reason = ReasonDisabled
	case row.RevokedAt != nil:
		reason = ReasonRevoked
	case row.ExpiresAt != nil && now >= *row.ExpiresAt:
		reason = ReasonExpired
	}
	if reason != "" {
		return nil, nil, &RejectedError{Reason: reason, Prefix: prefix, UserID: row.UserID}
	}
	if row.LastUsedAt == nil || now-*row.LastUsedAt >= touchInterval.Milliseconds() {
		if err := s.db.Write.TouchAPIKey(ctx, gen.TouchAPIKeyParams{Now: &now, Ip: ip, ID: row.KeyID}); err != nil {
			// Not fatal: the request can proceed, the next one will retry.
			s.logger.WarnContext(ctx, "touch api key", "key_id", row.KeyID, "err", err)
		}
	}
	roles := []string{}
	if row.RoleNames != "" {
		roles = strings.Split(row.RoleNames, "\x1f")
	}
	u := &auth.User{
		ID: row.UserID, Username: row.Username, Email: row.Email, EmailVerified: row.EmailVerifiedAt != nil,
		HasPassword: row.HasPassword, DisplayName: row.DisplayName, AvatarPath: row.AvatarPath, Roles: roles,
		MustChangePassword: row.MustChangePassword && row.HasPassword,
	}
	c := &auth.Credential{
		Kind: auth.CredentialAPIKey, ID: row.KeyID, Label: prefix, Scopes: auth.ScopesFromString(row.Scopes),
	}
	return u, c, nil
}
