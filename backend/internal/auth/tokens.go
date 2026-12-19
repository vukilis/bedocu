package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"math/big"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/vukilis/bedocu/internal/db/gen"
)

// One-time email codes and magic links (v5.0.0, table auth_tokens). Only
// SHA-256 hashes are stored. A new code or link of a purpose revokes the
// user's earlier unused ones.

// Token purposes (auth_tokens.purpose).
const (
	PurposeLoginCode   = "login_code"
	PurposeMagicLink   = "magic_link"
	PurposeVerifyEmail = "verify_email"
	// PurposeInvite: an admin's set-password link (v6.0.0).
	PurposeInvite = "invite"
)

// InviteTTL is how long an invite link works (decided 2026-12-18: 24 hours).
const InviteTTL = 24 * time.Hour

const (
	// CodeDigits is the length of an email code.
	CodeDigits = 6
	// MaxCodeAttempts wrong guesses burn a code.
	MaxCodeAttempts = 5
	// MaxTokensPerWindow codes or links of one purpose a user may be sent
	// per TokenWindow.
	MaxTokensPerWindow = 5
	// TokenWindow is the send-limit window.
	TokenWindow = 15 * time.Minute
)

var (
	// ErrInvalidCode: the code is wrong, expired, used or burned.
	ErrInvalidCode = errors.New("invalid or expired code")
	// ErrTooManyTokens: the user was sent MaxTokensPerWindow already.
	ErrTooManyTokens = errors.New("too many codes requested")
)

// tokenHash binds a code to its user and purpose, so equal codes of two
// users never share a hash.
func tokenHash(userID int64, purpose, secret string) []byte {
	h := sha256.New()
	var id [8]byte
	binary.BigEndian.PutUint64(id[:], uint64(userID)) //nolint:gosec // ids are positive
	h.Write(id[:])
	h.Write([]byte(purpose))
	h.Write([]byte{0})
	h.Write([]byte(secret))
	return h.Sum(nil)
}

// linkHash is the hash of a magic-link token (looked up without a user).
func linkHash(token string) []byte {
	h := sha256.Sum256([]byte("magic_link\x00" + token))
	return h[:]
}

// inviteHash is the hash of an invite token (looked up without a user).
func inviteHash(token string) []byte {
	h := sha256.Sum256([]byte("invite\x00" + token))
	return h[:]
}

// BrowserHash is the stored form of a browser-binding value.
func BrowserHash(v string) []byte {
	if v == "" {
		return nil
	}
	h := sha256.Sum256([]byte("browser\x00" + v))
	return h[:]
}

func newCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", fmt.Errorf("code: %w", err)
	}
	s := strconv.FormatInt(n.Int64(), 10)
	for len(s) < CodeDigits {
		s = "0" + s
	}
	return s, nil
}

// issue stores a token after the send limit check and revokes the user's
// earlier ones of the purpose.
func (s *Service) issue(ctx context.Context, userID int64, purpose, email string, hash, browser []byte, ttl time.Duration) error {
	now := s.now()
	return s.db.WithTx(ctx, func(q gen.Querier) error {
		n, err := q.CountAuthTokensSince(ctx, gen.CountAuthTokensSinceParams{
			UserID: userID, Purpose: purpose, Since: now.Add(-TokenWindow).UnixMilli(),
		})
		if err != nil {
			return fmt.Errorf("count tokens: %w", err)
		}
		if n >= MaxTokensPerWindow {
			return ErrTooManyTokens
		}
		if err := q.RevokeAuthTokens(ctx, gen.RevokeAuthTokensParams{Now: new(now.UnixMilli()), UserID: userID, Purpose: purpose}); err != nil {
			return fmt.Errorf("revoke tokens: %w", err)
		}
		if err := q.CreateAuthToken(ctx, gen.CreateAuthTokenParams{
			UserID: userID, Purpose: purpose, TokenHash: hash, Email: email, BrowserHash: browser,
			Now: now.UnixMilli(), ExpiresAt: now.Add(ttl).UnixMilli(),
		}); err != nil {
			return fmt.Errorf("create token: %w", err)
		}
		return nil
	})
}

// IssueCode creates a 6-digit code for a user (login_code or verify_email)
// sent to email. Errors: ErrTooManyTokens.
func (s *Service) IssueCode(ctx context.Context, userID int64, purpose, email string, ttl time.Duration) (string, error) {
	code, err := newCode()
	if err != nil {
		return "", err
	}
	if err := s.issue(ctx, userID, purpose, email, tokenHash(userID, purpose, code), nil, ttl); err != nil {
		return "", err
	}
	return code, nil
}

// CheckCode consumes the user's live code of a purpose and returns the
// address it was sent to. A wrong code counts an attempt; the
// MaxCodeAttempts-th wrong one burns it. Errors: ErrInvalidCode.
func (s *Service) CheckCode(ctx context.Context, userID int64, purpose, code string) (string, error) {
	now := s.now().UnixMilli()
	var email string
	err := s.db.WithTx(ctx, func(q gen.Querier) error {
		t, err := q.GetLiveAuthToken(ctx, gen.GetLiveAuthTokenParams{UserID: userID, Purpose: purpose, Now: now})
		if errors.Is(err, sql.ErrNoRows) {
			return ErrInvalidCode
		}
		if err != nil {
			return fmt.Errorf("get token: %w", err)
		}
		if t.Attempts >= MaxCodeAttempts {
			return ErrInvalidCode
		}
		if subtle.ConstantTimeCompare(t.TokenHash, tokenHash(userID, purpose, code)) != 1 {
			return errWrongCode // rolls back; the attempt is counted after
		}
		n, err := q.UseAuthToken(ctx, gen.UseAuthTokenParams{Now: &now, ID: t.ID})
		if err != nil {
			return fmt.Errorf("use token: %w", err)
		}
		if n == 0 {
			return ErrInvalidCode
		}
		email = t.Email
		return nil
	})
	if errors.Is(err, errWrongCode) {
		// Counted in its own transaction (the check above rolled back).
		s.countAttempt(ctx, userID, purpose)
		return "", ErrInvalidCode
	}
	if err != nil {
		return "", err
	}
	return email, nil
}

// errWrongCode aborts CheckCode's transaction; the attempt is counted after.
var errWrongCode = errors.New("wrong code")

func (s *Service) countAttempt(ctx context.Context, userID int64, purpose string) {
	now := s.now().UnixMilli()
	err := s.db.WithTx(ctx, func(q gen.Querier) error {
		t, err := q.GetLiveAuthToken(ctx, gen.GetLiveAuthTokenParams{UserID: userID, Purpose: purpose, Now: now})
		if err != nil {
			return err
		}
		return q.AddAuthTokenAttempt(ctx, t.ID)
	})
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		s.logger.WarnContext(ctx, "count code attempt", "user_id", userID, "err", err)
	}
}

// IssueLink creates a magic-link token for a user, bound to the requesting
// browser (browser = BrowserHash of its binding cookie). Errors:
// ErrTooManyTokens.
func (s *Service) IssueLink(ctx context.Context, userID int64, email string, browser []byte, ttl time.Duration) (string, error) {
	token, _, err := NewToken()
	if err != nil {
		return "", err
	}
	if err := s.issue(ctx, userID, PurposeMagicLink, email, linkHash(token), browser, ttl); err != nil {
		return "", err
	}
	return token, nil
}

// IssueInvite creates an invite token for a user, mailed to email; it
// revokes the user's earlier invites. Errors: ErrTooManyTokens.
func (s *Service) IssueInvite(ctx context.Context, userID int64, email string) (string, error) {
	token, _, err := NewToken()
	if err != nil {
		return "", err
	}
	if err := s.issue(ctx, userID, PurposeInvite, email, inviteHash(token), nil, InviteTTL); err != nil {
		return "", err
	}
	return token, nil
}

// UseInvite consumes an invite token and returns its user and the address
// it was sent to. Errors: ErrInvalidCode (unknown, used or expired).
func (s *Service) UseInvite(ctx context.Context, token string) (userID int64, email string, err error) {
	now := s.now().UnixMilli()
	err = s.db.WithTx(ctx, func(q gen.Querier) error {
		t, err := q.GetAuthTokenByHash(ctx, gen.GetAuthTokenByHashParams{TokenHash: inviteHash(token), Purpose: PurposeInvite, Now: now})
		if errors.Is(err, sql.ErrNoRows) {
			return ErrInvalidCode
		}
		if err != nil {
			return fmt.Errorf("get invite: %w", err)
		}
		n, err := q.UseAuthToken(ctx, gen.UseAuthTokenParams{Now: &now, ID: t.ID})
		if err != nil {
			return fmt.Errorf("use invite: %w", err)
		}
		if n == 0 {
			return ErrInvalidCode
		}
		userID, email = t.UserID, t.Email
		return nil
	})
	return userID, email, err
}

// LinkResult is a consumed (or checked) magic link.
type LinkResult struct {
	UserID int64
	Email  string
	// SameBrowser: the link was opened in the browser that asked for it.
	SameBrowser bool
}

// UseLink resolves a magic-link token. Opened in the browser that asked
// for it, or with confirm, it is consumed; otherwise it stays valid and
// SameBrowser is false so the caller can ask for confirmation. Errors:
// ErrInvalidCode.
func (s *Service) UseLink(ctx context.Context, token string, browser []byte, confirm bool) (LinkResult, error) {
	now := s.now().UnixMilli()
	var res LinkResult
	err := s.db.WithTx(ctx, func(q gen.Querier) error {
		t, err := q.GetAuthTokenByHash(ctx, gen.GetAuthTokenByHashParams{TokenHash: linkHash(token), Purpose: PurposeMagicLink, Now: now})
		if errors.Is(err, sql.ErrNoRows) {
			return ErrInvalidCode
		}
		if err != nil {
			return fmt.Errorf("get link: %w", err)
		}
		res = LinkResult{
			UserID: t.UserID, Email: t.Email,
			SameBrowser: len(t.BrowserHash) > 0 && subtle.ConstantTimeCompare(t.BrowserHash, browser) == 1,
		}
		if !res.SameBrowser && !confirm {
			return nil
		}
		n, err := q.UseAuthToken(ctx, gen.UseAuthTokenParams{Now: &now, ID: t.ID})
		if err != nil {
			return fmt.Errorf("use link: %w", err)
		}
		if n == 0 {
			return ErrInvalidCode
		}
		return nil
	})
	return res, err
}

// ReserveAttempt takes a sign-in attempt from the login limiter (per IP and
// per key, e.g. an email address), shared by every method. Errors:
// *RateLimitedError.
func (s *Service) ReserveAttempt(ip netip.Addr, key string) error {
	if ok, retry := s.limiter.Reserve(ip.String(), strings.ToLower(key)); !ok {
		return &RateLimitedError{RetryAfter: retry}
	}
	return nil
}

// AttemptSucceeded clears the key's failed attempts after a sign-in.
func (s *Service) AttemptSucceeded(ip netip.Addr, key string) {
	s.limiter.Success(ip.String(), strings.ToLower(key))
}

// UserByVerifiedEmail is the active-or-not user with that verified email.
// Errors: ErrInvalidCredentials when there is none.
func (s *Service) UserByVerifiedEmail(ctx context.Context, email string) (gen.User, error) {
	u, err := s.db.Read.GetUserByVerifiedEmail(ctx, strings.TrimSpace(email))
	if errors.Is(err, sql.ErrNoRows) {
		return gen.User{}, ErrInvalidCredentials
	}
	if err != nil {
		return gen.User{}, fmt.Errorf("get user by email: %w", err)
	}
	return u, nil
}

// MarkEmailVerified records that the user proved email; false when the
// account's address has changed meanwhile.
func (s *Service) MarkEmailVerified(ctx context.Context, userID int64, email string) (bool, error) {
	n, err := s.db.Write.MarkEmailVerified(ctx, gen.MarkEmailVerifiedParams{
		Now: new(s.now().UnixMilli()), ID: userID, Email: email,
	})
	if err != nil {
		return false, fmt.Errorf("mark email verified: %w", err)
	}
	return n > 0, nil
}

// PurgeAuthTokens deletes tokens and email sign-up codes that expired more
// than a day ago.
func (s *Service) PurgeAuthTokens(ctx context.Context) (int64, error) {
	before := s.now().Add(-24 * time.Hour).UnixMilli()
	n, err := s.db.Write.DeleteExpiredAuthTokens(ctx, before)
	if err != nil {
		return n, fmt.Errorf("purge auth tokens: %w", err)
	}
	m, err := s.db.Write.DeleteExpiredEmailSignups(ctx, before)
	if err != nil {
		return n, fmt.Errorf("purge email signups: %w", err)
	}
	return n + m, nil
}
