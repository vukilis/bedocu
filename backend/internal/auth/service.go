package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
)

// touchInterval throttles last_seen_at updates.
const touchInterval = time.Minute

// Role names of the built-in roles.
const (
	RoleAdmin = "admin"
	RoleUser  = "user"
)

var (
	// ErrInvalidCredentials is returned for an unknown user or wrong password.
	ErrInvalidCredentials = errors.New("invalid credentials")
	// ErrUserDisabled is returned when the password is correct but the account is disabled.
	ErrUserDisabled = errors.New("account disabled")
	// ErrNoSession is returned when a token does not map to a live session.
	ErrNoSession = errors.New("no valid session")
)

// RateLimitedError is returned by Login when the client is rate limited.
type RateLimitedError struct {
	RetryAfter time.Duration
}

func (e *RateLimitedError) Error() string {
	return fmt.Sprintf("too many login attempts, retry after %s", e.RetryAfter)
}

// User is the authenticated user attached to a request context.
type User struct {
	ID       int64
	Username string
	Email    string
	// EmailVerified: the address was proven (admin-set or a code).
	EmailVerified bool
	// HasPassword: the account has a password (accounts created by email
	// code or an external provider start without one).
	HasPassword bool
	DisplayName string
	// AvatarPath is the uploaded avatar relative to paths.data; "" = none.
	AvatarPath string
	Roles      []string
	SessionID  int64
	// MustChangePassword: an admin asked for a new password and the
	// account has one; the session may only change it (v6.0.0).
	MustChangePassword bool
}

// IsAdmin reports whether the user has the built-in admin role.
func (u *User) IsAdmin() bool {
	if u == nil {
		return false
	}
	for _, r := range u.Roles {
		if r == RoleAdmin {
			return true
		}
	}
	return false
}

// ServiceConfig holds the dependencies of a Service.
type ServiceConfig struct {
	DB      *db.DB
	Options Options
	Hasher  *Hasher          // nil: NewHasher(DefaultArgon2Params)
	Geo     GeoLocator       // nil: NoGeo
	Logger  *slog.Logger     // nil: slog.Default()
	Now     func() time.Time // nil: time.Now (tests inject a clock)
}

// Service implements login, logout and session authentication.
type Service struct {
	db      *db.DB
	opts    Options
	hasher  *Hasher
	limiter *LoginLimiter
	ips     *IPResolver
	geo     GeoLocator
	logger  *slog.Logger
	now     func() time.Time
}

// NewService builds a Service.
func NewService(c ServiceConfig) *Service {
	s := &Service{db: c.DB, opts: c.Options, hasher: c.Hasher, geo: c.Geo, logger: c.Logger, now: c.Now}
	if s.hasher == nil {
		s.hasher = NewHasher(DefaultArgon2Params)
	}
	if s.geo == nil {
		s.geo = NoGeo{}
	}
	if s.logger == nil {
		s.logger = slog.Default()
	}
	if s.now == nil {
		s.now = time.Now
	}
	if s.opts.LoginWindow <= 0 {
		s.opts.LoginWindow = LoginWindow
	}
	s.limiter = NewLoginLimiter(s.opts.LoginMaxAttempts, s.opts.LoginWindow, s.now)
	s.ips = NewIPResolver(s.opts.TrustedProxies)
	return s
}

// Options returns the service options.
func (s *Service) Options() Options { return s.opts }

// Now returns the current time from the service clock.
func (s *Service) Now() time.Time { return s.now() }

// Hasher returns the password hasher.
func (s *Service) Hasher() *Hasher { return s.hasher }

// ClientIP returns the real client IP of r (see IPResolver).
func (s *Service) ClientIP(r *http.Request) netip.Addr { return s.ips.ClientIP(r) }

// Locate is the GeoIP location of ip, as sessions record it
// (UnknownLocation without a GeoIP database).
func (s *Service) Locate(ip netip.Addr) string { return s.geo.Locate(ip) }

// LoginRequest is the input of Login.
type LoginRequest struct {
	Username  string
	Password  string
	IP        netip.Addr
	UserAgent string
}

// LoginResult is a successful login.
type LoginResult struct {
	User      *User
	Token     string // cookie value
	IssuedAt  time.Time
	ExpiresAt time.Time
}

// Login checks the credentials and creates a session. Errors:
// *RateLimitedError, ErrInvalidCredentials, ErrUserDisabled, or an internal error.
func (s *Service) Login(ctx context.Context, req LoginRequest) (*LoginResult, error) {
	u, err := s.checkLogin(ctx, req)
	if err != nil {
		return nil, err
	}
	return s.startSession(ctx, u, MethodPassword, req.IP, req.UserAgent)
}

// CheckLogin checks the credentials like Login (rate limit, rehash) but
// creates no session: the caller signs the user in with SignIn, possibly
// after a second factor (v5.1.0). Returns the user id; errors as Login.
func (s *Service) CheckLogin(ctx context.Context, req LoginRequest) (int64, error) {
	u, err := s.checkLogin(ctx, req)
	if err != nil {
		return 0, err
	}
	return u.ID, nil
}

func (s *Service) checkLogin(ctx context.Context, req LoginRequest) (gen.User, error) {
	var none gen.User
	ipKey := req.IP.String()
	if ok, retry := s.limiter.Reserve(ipKey, req.Username); !ok {
		return none, &RateLimitedError{RetryAfter: retry}
	}

	username := strings.TrimSpace(req.Username)
	if username == "" || len(req.Password) > MaxPasswordBytes {
		s.hasher.VerifyDummy(req.Password[:min(len(req.Password), MaxPasswordBytes)])
		return none, ErrInvalidCredentials
	}
	u, err := s.db.Read.GetUserByUsername(ctx, username)
	if errors.Is(err, sql.ErrNoRows) {
		s.hasher.VerifyDummy(req.Password) // equalize timing with a real check
		return none, ErrInvalidCredentials
	}
	if err != nil {
		return none, fmt.Errorf("get user: %w", err)
	}
	if u.PasswordHash == "" { // no password set: never matches
		s.hasher.VerifyDummy(req.Password)
		return none, ErrInvalidCredentials
	}
	ok, err := s.hasher.Verify(req.Password, u.PasswordHash)
	if err != nil {
		return none, fmt.Errorf("verify password for user %d: %w", u.ID, err)
	}
	if !ok {
		return none, ErrInvalidCredentials
	}
	if u.DisabledAt != nil {
		return none, ErrUserDisabled
	}
	s.limiter.Success(ipKey, req.Username)

	if s.hasher.NeedsRehash(u.PasswordHash) {
		if h, err := s.hasher.Hash(req.Password); err == nil {
			if err := s.db.Write.RehashUserPassword(ctx, gen.RehashUserPasswordParams{PasswordHash: h, ID: u.ID}); err != nil {
				s.logger.WarnContext(ctx, "rehash password", "user_id", u.ID, "err", err)
			}
		}
	}

	return u, nil
}

// Sign-in methods stored on sessions (sessions.method); the same names as
// config.AuthMethods.
const (
	MethodPassword  = "password"
	MethodEmailCode = "email_code"
	MethodMagicLink = "magic_link"
	MethodPasskey   = "passkey"
	// MethodSSO is an SSO provider (auth_providers); the provider is in
	// the auth/login audit meta.
	MethodSSO = "sso"
)

// SignIn creates a session for a user whose identity another method has
// already proven (email code, magic link, passkey, external provider).
// Errors: ErrUserDisabled, ErrInvalidCredentials (no such user) or an
// internal error.
func (s *Service) SignIn(ctx context.Context, userID int64, method string, ip netip.Addr, userAgent string) (*LoginResult, error) {
	u, err := s.db.Read.GetUserByID(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrInvalidCredentials
	}
	if err != nil {
		return nil, fmt.Errorf("get user: %w", err)
	}
	if u.DisabledAt != nil {
		return nil, ErrUserDisabled
	}
	return s.startSession(ctx, u, method, ip, userAgent)
}

// startSession creates the session of a verified, active user.
func (s *Service) startSession(ctx context.Context, u gen.User, method string, ip netip.Addr, userAgent string) (*LoginResult, error) {
	token, expires, sessionID, err := s.createSession(ctx, u.ID, method, ip, userAgent)
	if err != nil {
		return nil, err
	}
	roles, err := s.db.Read.ListUserRoleNames(ctx, u.ID)
	if err != nil {
		return nil, fmt.Errorf("list roles: %w", err)
	}
	return &LoginResult{
		User: &User{
			ID: u.ID, Username: u.Username, Email: u.Email, EmailVerified: u.EmailVerifiedAt != nil, HasPassword: u.PasswordHash != "",
			DisplayName: u.DisplayName, AvatarPath: u.AvatarPath, Roles: roles, SessionID: sessionID,
			MustChangePassword: u.MustChangePassword && u.PasswordHash != "",
		},
		Token:     token,
		IssuedAt:  expires.Add(-s.opts.SessionTTL),
		ExpiresAt: expires,
	}, nil
}

// createSession inserts a session and evicts the user's oldest sessions
// beyond MaxSessionsPerUser, in one write transaction.
func (s *Service) createSession(ctx context.Context, userID int64, method string, ip netip.Addr, userAgent string) (string, time.Time, int64, error) {
	token, hash, err := NewToken()
	if err != nil {
		return "", time.Time{}, 0, err
	}
	if len(userAgent) > 512 {
		userAgent = userAgent[:512]
	}
	ua := ParseUserAgent(userAgent)
	ipStr, location := "", UnknownLocation
	if ip.IsValid() {
		ipStr = ip.String()
		location = s.geo.Locate(ip)
	}
	now := s.now()
	expires := now.Add(s.opts.SessionTTL)
	var id int64
	err = s.db.WithTx(ctx, func(q gen.Querier) error {
		var err error
		id, err = q.CreateSession(ctx, gen.CreateSessionParams{
			TokenHash: hash, UserID: userID, UserAgent: userAgent, Os: ua.OS, Browser: ua.Browser,
			Ip: ipStr, Location: location, Method: method, Now: now.UnixMilli(), ExpiresAt: expires.UnixMilli(),
		})
		if err != nil {
			return fmt.Errorf("create session: %w", err)
		}
		loginAt := now.UnixMilli()
		if err := q.SetUserLastLogin(ctx, gen.SetUserLastLoginParams{Now: &loginAt, ID: userID}); err != nil {
			return fmt.Errorf("set last login: %w", err)
		}
		if s.opts.MaxSessionsPerUser > 0 {
			if _, err := q.EvictOldSessions(ctx, gen.EvictOldSessionsParams{
				UserID: userID, MaxSessions: int64(s.opts.MaxSessionsPerUser),
			}); err != nil {
				return fmt.Errorf("evict sessions: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return "", time.Time{}, 0, err
	}
	return token, expires, id, nil
}

// Authenticate resolves a cookie token to its user. It enforces the absolute
// TTL, the idle timeout and disabled accounts (deleting dead sessions), and
// bumps last_seen_at at most once per touchInterval. Returns ErrNoSession if
// the token is not a live session.
func (s *Service) Authenticate(ctx context.Context, token string) (*User, error) {
	hash, err := HashToken(token)
	if err != nil {
		return nil, ErrNoSession
	}
	row, err := s.db.Read.GetSessionWithUser(ctx, hash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoSession
	}
	if err != nil {
		return nil, fmt.Errorf("get session: %w", err)
	}
	now := s.now().UnixMilli()
	expired := now >= row.ExpiresAt ||
		(s.opts.IdleTimeout > 0 && now-row.LastSeenAt >= s.opts.IdleTimeout.Milliseconds())
	if expired || row.DisabledAt != nil {
		if err := s.db.Write.DeleteSession(ctx, row.SessionID); err != nil {
			return nil, fmt.Errorf("delete dead session: %w", err)
		}
		return nil, ErrNoSession
	}
	if now-row.LastSeenAt >= touchInterval.Milliseconds() {
		if err := s.db.Write.TouchSession(ctx, gen.TouchSessionParams{Now: now, ID: row.SessionID}); err != nil {
			// Not fatal: the request can proceed, the next one will retry.
			s.logger.WarnContext(ctx, "touch session", "session_id", row.SessionID, "err", err)
		}
	}
	var roles []string
	if row.RoleNames != "" {
		roles = strings.Split(row.RoleNames, "\x1f")
	} else {
		roles = []string{}
	}
	return &User{
		ID: row.UserID, Username: row.Username, Email: row.Email, EmailVerified: row.EmailVerifiedAt != nil, HasPassword: row.HasPassword,
		DisplayName: row.DisplayName,
		AvatarPath:  row.AvatarPath, Roles: roles, SessionID: row.SessionID,
		MustChangePassword: row.MustChangePassword && row.HasPassword,
	}, nil
}

// UserIDByName returns the id of the user with that (case-insensitive)
// username, for attributing failed logins.
func (s *Service) UserIDByName(ctx context.Context, username string) (int64, bool) {
	username = strings.TrimSpace(username)
	if username == "" {
		return 0, false
	}
	u, err := s.db.Read.GetUserByUsername(ctx, username)
	if err != nil {
		return 0, false
	}
	return u.ID, true
}

// CheckPassword verifies the password of an authenticated user before a
// sensitive change (password change, account deletion). Attempts count
// against the same per-IP and per-username limits as logins, so a stolen
// session can't be used to brute-force the password. Errors:
// *RateLimitedError, ErrInvalidCredentials, or an internal error.
func (s *Service) CheckPassword(ctx context.Context, userID int64, ip netip.Addr, password string) error {
	u, err := s.db.Read.GetUserByID(ctx, userID)
	if err != nil {
		return fmt.Errorf("get user: %w", err)
	}
	ipKey := ip.String()
	if ok, retry := s.limiter.Reserve(ipKey, u.Username); !ok {
		return &RateLimitedError{RetryAfter: retry}
	}
	if password == "" || len(password) > MaxPasswordBytes || u.PasswordHash == "" {
		return ErrInvalidCredentials
	}
	ok, err := s.hasher.Verify(password, u.PasswordHash)
	if err != nil {
		return fmt.Errorf("verify password for user %d: %w", u.ID, err)
	}
	if !ok {
		return ErrInvalidCredentials
	}
	s.limiter.Success(ipKey, u.Username)
	return nil
}

// Logout deletes the session.
func (s *Service) Logout(ctx context.Context, sessionID int64) error {
	if err := s.db.Write.DeleteSession(ctx, sessionID); err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}

// DeleteExpiredSessions removes sessions past their TTL or idle timeout.
func (s *Service) DeleteExpiredSessions(ctx context.Context) (int64, error) {
	now := s.now()
	idleBefore := int64(-1) // never matches when the idle timeout is disabled
	if s.opts.IdleTimeout > 0 {
		idleBefore = now.Add(-s.opts.IdleTimeout).UnixMilli()
	}
	n, err := s.db.Write.DeleteExpiredSessions(ctx, gen.DeleteExpiredSessionsParams{
		Now: now.UnixMilli(), IdleBefore: idleBefore,
	})
	if err != nil {
		return 0, fmt.Errorf("delete expired sessions: %w", err)
	}
	return n, nil
}

// RunMaintenance deletes expired sessions and sweeps the login limiter right
// away and then every interval, until ctx is done.
func (s *Service) RunMaintenance(ctx context.Context, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		s.limiter.Sweep()
		if n, err := s.DeleteExpiredSessions(ctx); err != nil {
			if ctx.Err() == nil {
				s.logger.ErrorContext(ctx, "session cleanup", "err", err)
			}
		} else if n > 0 {
			s.logger.InfoContext(ctx, "expired sessions removed", "count", n)
		}
		if _, err := s.PurgeAuthTokens(ctx); err != nil && ctx.Err() == nil {
			s.logger.ErrorContext(ctx, "auth token cleanup", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
