package totp

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/secretbox"
)

var (
	// ErrSecretKeyMissing: BEDOCU_SECRET_KEY is not set, so no secret can
	// be stored.
	ErrSecretKeyMissing = errors.New("secret key missing")
	// ErrEnabled: TOTP is already on (setup refused).
	ErrEnabled = errors.New("totp already enabled")
	// ErrNotSetUp: no setup to confirm, or TOTP is off.
	ErrNotSetUp = errors.New("totp not set up")
	// ErrInvalidCode: the code or recovery code is wrong or used.
	ErrInvalidCode = errors.New("invalid totp code")
)

// Kinds of second-factor proof (audit meta "mfa").
const (
	KindTOTP     = "totp"
	KindRecovery = "recovery_code"
)

// Config holds the dependencies of a Service.
type Config struct {
	DB *db.DB
	// SecretKey is BEDOCU_SECRET_KEY; "" = TOTP can't be set up.
	SecretKey string
	// BaseURL gives the host shown in authenticator apps.
	BaseURL string
	Now     func() time.Time // nil: time.Now
}

// Service stores users' TOTP secrets and recovery codes, verifies codes
// and holds the pending sign-in challenges.
type Service struct {
	db         *db.DB
	box        *secretbox.Box
	host       string
	now        func() time.Time
	Challenges *Challenges
}

// New builds a Service.
func New(c Config) (*Service, error) {
	s := &Service{db: c.DB, now: c.Now}
	if s.now == nil {
		s.now = time.Now
	}
	if c.SecretKey != "" {
		b, err := secretbox.New(c.SecretKey)
		if err != nil {
			return nil, fmt.Errorf("totp secret key: %w", err)
		}
		s.box = b
	}
	if u, err := url.Parse(c.BaseURL); err == nil {
		s.host = u.Hostname()
	}
	s.Challenges = NewChallenges(s.now)
	return s, nil
}

// Available reports whether users can turn TOTP on (a secret key is set).
func (s *Service) Available() bool { return s != nil && s.box != nil }

// Status is a user's TOTP state.
type Status struct {
	Enabled           bool
	EnabledAt         *int64
	RecoveryCodesLeft int64
}

// Status returns the user's TOTP state.
func (s *Service) Status(ctx context.Context, userID int64) (Status, error) {
	row, err := s.db.Read.GetUserTOTP(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && row.EnabledAt == nil) {
		return Status{}, nil
	}
	if err != nil {
		return Status{}, fmt.Errorf("get totp: %w", err)
	}
	n, err := s.db.Read.CountTOTPRecoveryCodesLeft(ctx, userID)
	if err != nil {
		return Status{}, fmt.Errorf("count recovery codes: %w", err)
	}
	return Status{Enabled: true, EnabledAt: row.EnabledAt, RecoveryCodesLeft: n}, nil
}

// Enabled reports whether the user must give a second factor.
func (s *Service) Enabled(ctx context.Context, userID int64) (bool, error) {
	if s == nil {
		return false, nil
	}
	row, err := s.db.Read.GetUserTOTP(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("get totp: %w", err)
	}
	return row.EnabledAt != nil, nil
}

// EnabledUserIDs is the set of users with TOTP on (admin user list).
func (s *Service) EnabledUserIDs(ctx context.Context) (map[int64]bool, error) {
	ids, err := s.db.Read.ListTOTPEnabledUserIDs(ctx)
	if err != nil {
		return nil, fmt.Errorf("list totp users: %w", err)
	}
	out := make(map[int64]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

// Setup starts (or restarts) a setup: a new secret, stored sealed and not
// yet enabled. Returns the secret and its otpauth URI. Errors:
// ErrSecretKeyMissing, ErrEnabled.
func (s *Service) Setup(ctx context.Context, userID int64, username string) (secret, uri string, err error) {
	if !s.Available() {
		return "", "", ErrSecretKeyMissing
	}
	secret, err = NewSecret()
	if err != nil {
		return "", "", err
	}
	sealed, err := s.box.Encrypt(secret)
	if err != nil {
		return "", "", fmt.Errorf("seal totp secret: %w", err)
	}
	err = s.db.WithTx(ctx, func(q gen.Querier) error {
		row, err := q.GetUserTOTP(ctx, userID)
		switch {
		case err == nil && row.EnabledAt != nil:
			return ErrEnabled
		case err != nil && !errors.Is(err, sql.ErrNoRows):
			return fmt.Errorf("get totp: %w", err)
		}
		if _, err := q.DeleteUserTOTP(ctx, userID); err != nil {
			return fmt.Errorf("drop totp setup: %w", err)
		}
		if err := q.CreateUserTOTP(ctx, gen.CreateUserTOTPParams{UserID: userID, Secret: sealed, Now: s.now().UnixMilli()}); err != nil {
			return fmt.Errorf("create totp: %w", err)
		}
		return nil
	})
	if err != nil {
		return "", "", err
	}
	account := username
	if s.host != "" {
		account += "@" + s.host
	}
	return secret, URI(account, secret), nil
}

// open decrypts a stored secret ("" with an error when it can't).
func (s *Service) open(sealed string) (string, error) {
	if s.box == nil {
		return "", ErrSecretKeyMissing
	}
	plain, err := s.box.Decrypt(sealed)
	if err != nil {
		return "", fmt.Errorf("open totp secret: %w", err)
	}
	return plain, nil
}

// Enable confirms a setup with a code from the app and returns fresh
// recovery codes. Errors: ErrNotSetUp (none, or already on),
// ErrInvalidCode, ErrSecretKeyMissing.
func (s *Service) Enable(ctx context.Context, userID int64, code string) ([]string, error) {
	row, err := s.db.Read.GetUserTOTP(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && row.EnabledAt != nil) {
		return nil, ErrNotSetUp
	}
	if err != nil {
		return nil, fmt.Errorf("get totp: %w", err)
	}
	secret, err := s.open(row.Secret)
	if err != nil {
		return nil, ErrNotSetUp // key changed since the setup: start over
	}
	step, ok := Validate(secret, code, s.now(), row.LastStep)
	if !ok {
		return nil, ErrInvalidCode
	}
	codes, err := NewRecoveryCodes()
	if err != nil {
		return nil, err
	}
	err = s.db.WithTx(ctx, func(q gen.Querier) error {
		now := s.now().UnixMilli()
		n, err := q.EnableUserTOTP(ctx, gen.EnableUserTOTPParams{UserID: userID, Now: &now, Step: step})
		if err != nil {
			return fmt.Errorf("enable totp: %w", err)
		}
		if n == 0 {
			return ErrNotSetUp
		}
		return s.replaceCodes(ctx, q, userID, codes)
	})
	if err != nil {
		return nil, err
	}
	return codes, nil
}

func (s *Service) replaceCodes(ctx context.Context, q gen.Querier, userID int64, codes []string) error {
	if err := q.DeleteTOTPRecoveryCodes(ctx, userID); err != nil {
		return fmt.Errorf("delete recovery codes: %w", err)
	}
	now := s.now().UnixMilli()
	for _, c := range codes {
		if err := q.CreateTOTPRecoveryCode(ctx, gen.CreateTOTPRecoveryCodeParams{UserID: userID, CodeHash: HashRecoveryCode(c), Now: now}); err != nil {
			return fmt.Errorf("create recovery code: %w", err)
		}
	}
	return nil
}

// Verify checks a second factor of a user with TOTP on: a code from the
// app (each time step once) or an unused recovery code (used up here).
// Returns KindTOTP or KindRecovery. Errors: ErrNotSetUp, ErrInvalidCode.
func (s *Service) Verify(ctx context.Context, userID int64, code, recovery string) (string, error) {
	row, err := s.db.Read.GetUserTOTP(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && row.EnabledAt == nil) {
		return "", ErrNotSetUp
	}
	if err != nil {
		return "", fmt.Errorf("get totp: %w", err)
	}
	if recovery != "" {
		if NormalizeRecoveryCode(recovery) == "" {
			return "", ErrInvalidCode
		}
		now := s.now().UnixMilli()
		n, err := s.db.Write.UseTOTPRecoveryCode(ctx, gen.UseTOTPRecoveryCodeParams{
			UserID: userID, CodeHash: HashRecoveryCode(recovery), Now: &now,
		})
		if err != nil {
			return "", fmt.Errorf("use recovery code: %w", err)
		}
		if n == 0 {
			return "", ErrInvalidCode
		}
		return KindRecovery, nil
	}
	secret, err := s.open(row.Secret)
	if err != nil {
		return "", ErrInvalidCode // only recovery codes work without the key
	}
	step, ok := Validate(secret, code, s.now(), row.LastStep)
	if !ok {
		return "", ErrInvalidCode
	}
	n, err := s.db.Write.SetUserTOTPStep(ctx, gen.SetUserTOTPStepParams{UserID: userID, Step: step})
	if err != nil {
		return "", fmt.Errorf("record totp step: %w", err)
	}
	if n == 0 { // another request used this step meanwhile
		return "", ErrInvalidCode
	}
	return KindTOTP, nil
}

// RegenerateRecoveryCodes replaces every recovery code. Errors: ErrNotSetUp.
func (s *Service) RegenerateRecoveryCodes(ctx context.Context, userID int64) ([]string, error) {
	codes, err := NewRecoveryCodes()
	if err != nil {
		return nil, err
	}
	err = s.db.WithTx(ctx, func(q gen.Querier) error {
		row, err := q.GetUserTOTP(ctx, userID)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && row.EnabledAt == nil) {
			return ErrNotSetUp
		}
		if err != nil {
			return fmt.Errorf("get totp: %w", err)
		}
		return s.replaceCodes(ctx, q, userID, codes)
	})
	if err != nil {
		return nil, err
	}
	return codes, nil
}

// Disable turns TOTP off (also an unconfirmed setup) and deletes the
// recovery codes. Reports whether TOTP was on.
func (s *Service) Disable(ctx context.Context, userID int64) (bool, error) {
	var was bool
	err := s.db.WithTx(ctx, func(q gen.Querier) error {
		was = false
		row, err := q.GetUserTOTP(ctx, userID)
		if err == nil {
			was = row.EnabledAt != nil
		} else if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("get totp: %w", err)
		}
		return Delete(ctx, q, userID)
	})
	return was, err
}

// Delete removes a user's TOTP secret and recovery codes in q's
// transaction (Disable, bedocu reset-admin).
func Delete(ctx context.Context, q gen.Querier, userID int64) error {
	if _, err := q.DeleteUserTOTP(ctx, userID); err != nil {
		return fmt.Errorf("delete totp: %w", err)
	}
	if err := q.DeleteTOTPRecoveryCodes(ctx, userID); err != nil {
		return fmt.Errorf("delete recovery codes: %w", err)
	}
	return nil
}
