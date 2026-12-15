package auth

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/dbtest"
)

const testPassword = "correct horse battery"

var testIP = netip.MustParseAddr("203.0.113.10")

func openTestDB(t *testing.T) *db.DB {
	t.Helper()
	d := dbtest.Open(t)
	return d
}

func discardLogger() *slog.Logger { return slog.New(slog.DiscardHandler) }

type testEnv struct {
	db    *db.DB
	svc   *Service
	clock *fakeClock
}

func newTestEnv(t *testing.T, mutate func(*Options)) *testEnv {
	t.Helper()
	d := openTestDB(t)
	opts := DefaultOptions()
	opts.MaxSessionsPerUser = 3
	opts.LoginMaxAttempts = 3
	if mutate != nil {
		mutate(&opts)
	}
	clk := newFakeClock()
	svc := NewService(ServiceConfig{
		DB: d, Options: opts, Hasher: NewHasher(testParams), Logger: discardLogger(), Now: clk.Now,
	})
	return &testEnv{db: d, svc: svc, clock: clk}
}

// createUser creates a user via ResetAdmin (admin) or Bootstrap-free SQL.
func (e *testEnv) createAdmin(t *testing.T, username string) int64 {
	t.Helper()
	res, err := ResetAdmin(context.Background(), e.db, e.svc.Hasher(),
		AdminCredentials{Username: username, Password: testPassword}, 12)
	if err != nil {
		t.Fatal(err)
	}
	return res.UserID
}

func (e *testEnv) login(t *testing.T, username, password string) (*LoginResult, error) {
	t.Helper()
	return e.svc.Login(context.Background(), LoginRequest{
		Username: username, Password: password, IP: testIP,
		UserAgent: "Mozilla/5.0 (X11; Linux x86_64; rv:126.0) Gecko/20100101 Firefox/126.0",
	})
}

func TestLogin(t *testing.T) {
	ctx := context.Background()
	e := newTestEnv(t, nil)
	id := e.createAdmin(t, "Admin")

	tests := []struct {
		name     string
		username string
		password string
		wantErr  error
	}{
		{"ok", "Admin", testPassword, nil},
		{"username case-insensitive", "admin", testPassword, nil},
		{"wrong password", "admin", "nope nope nope", ErrInvalidCredentials},
		{"unknown user", "ghost", testPassword, ErrInvalidCredentials},
		{"empty username", "", testPassword, ErrInvalidCredentials},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, err := e.login(t, tt.username, tt.password)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if err != nil {
				return
			}
			if res.User.ID != id || res.User.Username != "Admin" || !res.User.IsAdmin() {
				t.Fatalf("bad user %+v", res.User)
			}
			if got := res.ExpiresAt.Sub(e.clock.Now()); got != e.svc.Options().SessionTTL {
				t.Fatalf("expires in %v", got)
			}
			u, err := e.svc.Authenticate(ctx, res.Token)
			if err != nil || u.ID != id || u.SessionID != res.User.SessionID {
				t.Fatalf("authenticate: %+v %v", u, err)
			}
		})
	}

	var os, browser, ip, loc string
	if err := e.db.Reader().QueryRowContext(context.Background(), `SELECT os, browser, ip, location FROM sessions LIMIT 1`).Scan(&os, &browser, &ip, &loc); err != nil {
		t.Fatal(err)
	}
	if os != "Linux" || browser != "Firefox 126" || ip != testIP.String() || loc != UnknownLocation {
		t.Fatalf("session metadata: %q %q %q %q", os, browser, ip, loc)
	}
}

func TestLoginDisabled(t *testing.T) {
	e := newTestEnv(t, nil)
	id := e.createAdmin(t, "admin")
	res, err := e.login(t, "admin", testPassword)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Writer().ExecContext(context.Background(), `UPDATE users SET disabled_at = 1 WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := e.login(t, "admin", testPassword); !errors.Is(err, ErrUserDisabled) {
		t.Fatalf("err = %v, want ErrUserDisabled", err)
	}
	if _, err := e.login(t, "admin", "wrong wrong wrong"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong password on disabled account must not reveal the state: %v", err)
	}
	// Existing sessions of a disabled user stop working.
	if _, err := e.svc.Authenticate(context.Background(), res.Token); !errors.Is(err, ErrNoSession) {
		t.Fatalf("err = %v, want ErrNoSession", err)
	}
}

func TestLoginRateLimited(t *testing.T) {
	e := newTestEnv(t, nil)
	e.createAdmin(t, "admin")
	for range 3 {
		if _, err := e.login(t, "admin", "wrong wrong wrong"); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatal(err)
		}
	}
	_, err := e.login(t, "admin", testPassword)
	var rl *RateLimitedError
	if !errors.As(err, &rl) || rl.RetryAfter != LoginWindow {
		t.Fatalf("err = %v, want RateLimitedError(15m)", err)
	}
	e.clock.Advance(LoginWindow)
	if _, err := e.login(t, "admin", testPassword); err != nil {
		t.Fatalf("after window: %v", err)
	}
}

func TestLoginRehash(t *testing.T) {
	e := newTestEnv(t, nil)
	old := NewHasher(Argon2Params{Memory: 32, Time: 1, Threads: 1, SaltLen: 16, KeyLen: 32})
	if _, err := ResetAdmin(context.Background(), e.db, old, AdminCredentials{Username: "admin", Password: testPassword}, 12); err != nil {
		t.Fatal(err)
	}
	if _, err := e.login(t, "admin", testPassword); err != nil {
		t.Fatal(err)
	}
	u, _ := e.db.Read.GetUserByUsername(context.Background(), "admin")
	if e.svc.Hasher().NeedsRehash(u.PasswordHash) {
		t.Fatal("hash not upgraded on login")
	}
}

func TestSessionExpiry(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name    string
		steps   []time.Duration // advance, then authenticate (must succeed)
		final   time.Duration   // advance, then authenticate (must fail)
		wantErr bool
	}{
		{"fresh", nil, 0, false},
		{"idle timeout", nil, 168 * time.Hour, true},
		{"just under idle timeout", nil, 168*time.Hour - time.Second, false},
		{"activity extends idle window", []time.Duration{100 * time.Hour, 100 * time.Hour}, 100 * time.Hour, false},
		{"absolute TTL despite activity", []time.Duration{150 * time.Hour, 150 * time.Hour, 150 * time.Hour, 150 * time.Hour}, 120 * time.Hour, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newTestEnv(t, nil)
			e.createAdmin(t, "admin")
			res, err := e.login(t, "admin", testPassword)
			if err != nil {
				t.Fatal(err)
			}
			for i, d := range tt.steps {
				e.clock.Advance(d)
				if _, err := e.svc.Authenticate(ctx, res.Token); err != nil {
					t.Fatalf("step %d: %v", i, err)
				}
			}
			e.clock.Advance(tt.final)
			_, err = e.svc.Authenticate(ctx, res.Token)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr {
				var n int
				_ = e.db.Reader().QueryRowContext(context.Background(), `SELECT COUNT(*) FROM sessions`).Scan(&n)
				if n != 0 {
					t.Fatalf("dead session not deleted (%d rows)", n)
				}
			}
		})
	}
}

func TestTouchThrottled(t *testing.T) {
	ctx := context.Background()
	e := newTestEnv(t, nil)
	e.createAdmin(t, "admin")
	res, _ := e.login(t, "admin", testPassword)
	lastSeen := func() int64 {
		var v int64
		_ = e.db.Reader().QueryRowContext(context.Background(), `SELECT last_seen_at FROM sessions`).Scan(&v)
		return v
	}
	start := lastSeen()
	e.clock.Advance(30 * time.Second)
	_, _ = e.svc.Authenticate(ctx, res.Token)
	if lastSeen() != start {
		t.Fatal("last_seen_at updated within a minute")
	}
	e.clock.Advance(31 * time.Second)
	_, _ = e.svc.Authenticate(ctx, res.Token)
	if got := lastSeen(); got != e.clock.Now().UnixMilli() {
		t.Fatalf("last_seen_at = %d, want %d", got, e.clock.Now().UnixMilli())
	}
}

func TestMaxSessionsEviction(t *testing.T) {
	ctx := context.Background()
	e := newTestEnv(t, nil) // MaxSessionsPerUser = 3
	e.createAdmin(t, "admin")
	var tokens []string
	for range 5 {
		e.clock.Advance(time.Second)
		res, err := e.login(t, "admin", testPassword)
		if err != nil {
			t.Fatal(err)
		}
		tokens = append(tokens, res.Token)
	}
	for i, tok := range tokens {
		_, err := e.svc.Authenticate(ctx, tok)
		if wantLive := i >= 2; (err == nil) != wantLive {
			t.Errorf("session %d: err = %v, want live=%v", i, err, wantLive)
		}
	}
}

func TestLogoutAndCleanup(t *testing.T) {
	ctx := context.Background()
	e := newTestEnv(t, nil)
	e.createAdmin(t, "admin")
	a, _ := e.login(t, "admin", testPassword)
	b, _ := e.login(t, "admin", testPassword)
	if err := e.svc.Logout(ctx, a.User.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Authenticate(ctx, a.Token); !errors.Is(err, ErrNoSession) {
		t.Fatalf("logged-out session still valid: %v", err)
	}
	if _, err := e.svc.Authenticate(ctx, b.Token); err != nil {
		t.Fatalf("other session affected: %v", err)
	}
	if n, err := e.svc.DeleteExpiredSessions(ctx); err != nil || n != 0 {
		t.Fatalf("cleanup removed %d live sessions (%v)", n, err)
	}
	e.clock.Advance(200 * time.Hour)
	if n, err := e.svc.DeleteExpiredSessions(ctx); err != nil || n != 1 {
		t.Fatalf("cleanup removed %d, want 1 (%v)", n, err)
	}
}

// The last sign-in time is kept on the user after every session is gone
// and moves on with the next sign-in.
func TestLastLoginSurvivesLogout(t *testing.T) {
	ctx := context.Background()
	e := newTestEnv(t, nil)
	id := e.createAdmin(t, "admin")
	lastLogin := func() int64 {
		t.Helper()
		u, err := e.db.Read.GetUserByID(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if u.LastLoginAt == nil {
			return 0
		}
		return *u.LastLoginAt
	}
	if got := lastLogin(); got != 0 {
		t.Fatalf("last_login_at before sign-in = %d, want 0", got)
	}
	first := e.clock.Now().UnixMilli()
	a, err := e.login(t, "admin", testPassword)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Logout(ctx, a.User.SessionID); err != nil {
		t.Fatal(err)
	}
	if got := lastLogin(); got != first {
		t.Fatalf("last_login_at after logout = %d, want %d", got, first)
	}
	e.clock.Advance(time.Hour)
	if _, err := e.login(t, "admin", testPassword); err != nil {
		t.Fatal(err)
	}
	if got, want := lastLogin(), e.clock.Now().UnixMilli(); got != want {
		t.Fatalf("last_login_at after second sign-in = %d, want %d", got, want)
	}
}

func TestAuthenticateBadTokens(t *testing.T) {
	e := newTestEnv(t, nil)
	tok, _, _ := NewToken()
	for _, s := range []string{"", "garbage", tok} {
		if _, err := e.svc.Authenticate(context.Background(), s); !errors.Is(err, ErrNoSession) {
			t.Errorf("Authenticate(%q) = %v, want ErrNoSession", s, err)
		}
	}
}

func TestBootstrap(t *testing.T) {
	ctx := context.Background()
	h := NewHasher(testParams)
	tests := []struct {
		name        string
		creds       AdminCredentials
		wantCreated bool
		wantErr     bool
	}{
		{"no env: warning only", AdminCredentials{}, false, false},
		{"password too short", AdminCredentials{Username: "admin", Password: "short"}, false, true},
		{"creates admin", AdminCredentials{Username: "admin", Password: testPassword, Email: "a@example.com"}, true, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := openTestDB(t)
			created, err := Bootstrap(ctx, d, h, tt.creds, 12, discardLogger())
			if (err != nil) != tt.wantErr || created != tt.wantCreated {
				t.Fatalf("created=%v err=%v", created, err)
			}
			if !created {
				return
			}
			u, err := d.Read.GetUserByUsername(ctx, "admin")
			if err != nil || u.Email != "a@example.com" {
				t.Fatalf("user %+v %v", u, err)
			}
			roles, _ := d.Read.ListUserRoleNames(ctx, u.ID)
			if len(roles) != 1 || roles[0] != RoleAdmin {
				t.Fatalf("roles %v", roles)
			}
			// Runs once only: a second bootstrap with other credentials is a no-op.
			created, err = Bootstrap(ctx, d, h, AdminCredentials{Username: "other", Password: "another long password"}, 12, discardLogger())
			if err != nil || created {
				t.Fatalf("second bootstrap: created=%v err=%v", created, err)
			}
			again, _ := d.Read.GetUserByUsername(ctx, "admin")
			if again.PasswordHash != u.PasswordHash {
				t.Fatal("bootstrap overwrote the admin password")
			}
			if n, _ := d.Read.CountUsers(ctx); n != 1 {
				t.Fatalf("users = %d", n)
			}
		})
	}
}

func TestResetAdmin(t *testing.T) {
	ctx := context.Background()
	e := newTestEnv(t, nil)

	// Missing user is created as admin.
	res, err := ResetAdmin(ctx, e.db, e.svc.Hasher(), AdminCredentials{Username: "root", Password: testPassword}, 12)
	if err != nil || !res.Created {
		t.Fatalf("create: %+v %v", res, err)
	}

	// Existing, disabled, non-admin user with sessions.
	if _, err := e.db.Writer().ExecContext(context.Background(), `DELETE FROM user_roles WHERE user_id = ?`, res.UserID); err != nil {
		t.Fatal(err)
	}
	s1, _ := e.login(t, "root", testPassword)
	s2, _ := e.login(t, "root", testPassword)
	if _, err := e.db.Writer().ExecContext(context.Background(), `UPDATE users SET disabled_at = 1 WHERE id = ?`, res.UserID); err != nil {
		t.Fatal(err)
	}

	newPW := "a brand new password"
	res2, err := ResetAdmin(ctx, e.db, e.svc.Hasher(), AdminCredentials{Username: "ROOT", Password: newPW}, 12)
	if err != nil || res2.Created || res2.UserID != res.UserID || res2.RevokedSessions != 2 {
		t.Fatalf("reset: %+v %v", res2, err)
	}
	for _, s := range []*LoginResult{s1, s2} {
		if _, err := e.svc.Authenticate(ctx, s.Token); !errors.Is(err, ErrNoSession) {
			t.Fatalf("session survived reset: %v", err)
		}
	}
	if _, err := e.login(t, "root", testPassword); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("old password: %v", err)
	}
	got, err := e.login(t, "root", newPW)
	if err != nil || !got.User.IsAdmin() {
		t.Fatalf("new password login: %+v %v", got, err)
	}

	if _, err := ResetAdmin(ctx, e.db, e.svc.Hasher(), AdminCredentials{Username: "root", Password: "short"}, 12); !errors.Is(err, ErrPasswordTooShort) {
		t.Fatalf("short password: %v", err)
	}
	if _, err := ResetAdmin(ctx, e.db, e.svc.Hasher(), AdminCredentials{Username: " ", Password: newPW}, 12); err == nil {
		t.Fatal("empty username accepted")
	}
}
