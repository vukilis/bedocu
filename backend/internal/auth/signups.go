package auth

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/vukilis/bedocu/internal/db/gen"
)

// Email sign-up codes (v5.0.0, table email_signups): a 6-digit code mailed
// to an address no account uses; verifying it creates the account. Same
// rules as login codes: hashes only, a new code revokes the earlier ones,
// MaxTokensPerWindow per TokenWindow per address, MaxCodeAttempts wrong
// tries burn a code. Addresses are stored lowercased.

// NormalizeEmail is the stored (lowercased, trimmed) form of an address.
func NormalizeEmail(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

// signupHash binds a sign-up code to its address.
func signupHash(email, code string) []byte {
	h := sha256.Sum256([]byte("signup\x00" + email + "\x00" + code))
	return h[:]
}

// IssueSignupCode creates a sign-up code for email. Errors: ErrTooManyTokens.
func (s *Service) IssueSignupCode(ctx context.Context, email string, ttl time.Duration) (string, error) {
	email = NormalizeEmail(email)
	code, err := newCode()
	if err != nil {
		return "", err
	}
	now := s.now()
	err = s.db.WithTx(ctx, func(q gen.Querier) error {
		n, err := q.CountEmailSignupsSince(ctx, gen.CountEmailSignupsSinceParams{Email: email, Since: now.Add(-TokenWindow).UnixMilli()})
		if err != nil {
			return fmt.Errorf("count signups: %w", err)
		}
		if n >= MaxTokensPerWindow {
			return ErrTooManyTokens
		}
		if err := q.RevokeEmailSignups(ctx, gen.RevokeEmailSignupsParams{Now: new(now.UnixMilli()), Email: email}); err != nil {
			return fmt.Errorf("revoke signups: %w", err)
		}
		if err := q.CreateEmailSignup(ctx, gen.CreateEmailSignupParams{
			Email: email, TokenHash: signupHash(email, code), Now: now.UnixMilli(), ExpiresAt: now.Add(ttl).UnixMilli(),
		}); err != nil {
			return fmt.Errorf("create signup: %w", err)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return code, nil
}

// CheckSignupCode consumes the live sign-up code of email. A wrong code
// counts an attempt. Errors: ErrInvalidCode.
func (s *Service) CheckSignupCode(ctx context.Context, email, code string) error {
	email = NormalizeEmail(email)
	now := s.now().UnixMilli()
	err := s.db.WithTx(ctx, func(q gen.Querier) error {
		t, err := q.GetLiveEmailSignup(ctx, gen.GetLiveEmailSignupParams{Email: email, Now: now})
		if errors.Is(err, sql.ErrNoRows) {
			return ErrInvalidCode
		}
		if err != nil {
			return fmt.Errorf("get signup: %w", err)
		}
		if t.Attempts >= MaxCodeAttempts {
			return ErrInvalidCode
		}
		if subtle.ConstantTimeCompare(t.TokenHash, signupHash(email, code)) != 1 {
			return errWrongCode
		}
		n, err := q.UseEmailSignup(ctx, gen.UseEmailSignupParams{Now: &now, ID: t.ID})
		if err != nil {
			return fmt.Errorf("use signup: %w", err)
		}
		if n == 0 {
			return ErrInvalidCode
		}
		return nil
	})
	if errors.Is(err, errWrongCode) {
		err := s.db.WithTx(ctx, func(q gen.Querier) error {
			t, err := q.GetLiveEmailSignup(ctx, gen.GetLiveEmailSignupParams{Email: email, Now: now})
			if err != nil {
				return err
			}
			return q.AddEmailSignupAttempt(ctx, t.ID)
		})
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			s.logger.WarnContext(ctx, "count sign-up code attempt", "err", err)
		}
		return ErrInvalidCode
	}
	return err
}

// EmailInUse reports whether any account (verified or not, active or not)
// has the address.
func (s *Service) EmailInUse(ctx context.Context, email string) (bool, error) {
	taken, err := s.db.Read.EmailTakenByOther(ctx, gen.EmailTakenByOtherParams{Email: strings.TrimSpace(email), ID: 0})
	if err != nil {
		return false, fmt.Errorf("check email: %w", err)
	}
	return taken, nil
}
