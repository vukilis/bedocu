package auth

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestEmailCodes(t *testing.T) {
	ctx := context.Background()
	e := newTestEnv(t, nil)
	uid := e.createAdmin(t, "ana")
	other := e.createAdmin(t, "bob")

	code, err := e.svc.IssueCode(ctx, uid, PurposeLoginCode, "ana@example.com", 10*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if len(code) != CodeDigits {
		t.Fatalf("code %q is not %d digits", code, CodeDigits)
	}
	// Another user's or another purpose's check never matches.
	if _, err := e.svc.CheckCode(ctx, other, PurposeLoginCode, code); !errors.Is(err, ErrInvalidCode) {
		t.Errorf("other user: %v, want ErrInvalidCode", err)
	}
	if _, err := e.svc.CheckCode(ctx, uid, PurposeVerifyEmail, code); !errors.Is(err, ErrInvalidCode) {
		t.Errorf("other purpose: %v, want ErrInvalidCode", err)
	}
	email, err := e.svc.CheckCode(ctx, uid, PurposeLoginCode, code)
	if err != nil || email != "ana@example.com" {
		t.Fatalf("CheckCode = %q, %v", email, err)
	}
	// Single use.
	if _, err := e.svc.CheckCode(ctx, uid, PurposeLoginCode, code); !errors.Is(err, ErrInvalidCode) {
		t.Errorf("reuse: %v, want ErrInvalidCode", err)
	}

	// A new code revokes the previous one.
	first, _ := e.svc.IssueCode(ctx, uid, PurposeVerifyEmail, "a@example.com", time.Minute)
	second, err := e.svc.IssueCode(ctx, uid, PurposeVerifyEmail, "a@example.com", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		if _, err := e.svc.CheckCode(ctx, uid, PurposeVerifyEmail, first); !errors.Is(err, ErrInvalidCode) {
			t.Errorf("revoked code accepted: %v", err)
		}
	}
	// Expiry.
	e.clock.Advance(2 * time.Minute)
	if _, err := e.svc.CheckCode(ctx, uid, PurposeVerifyEmail, second); !errors.Is(err, ErrInvalidCode) {
		t.Errorf("expired code: %v, want ErrInvalidCode", err)
	}

	// Wrong guesses burn the code.
	c, err := e.svc.IssueCode(ctx, other, PurposeLoginCode, "bob@example.com", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	wrong := "000000"
	if c == wrong {
		wrong = "111111"
	}
	for range MaxCodeAttempts {
		if _, err := e.svc.CheckCode(ctx, other, PurposeLoginCode, wrong); !errors.Is(err, ErrInvalidCode) {
			t.Fatalf("wrong code: %v", err)
		}
	}
	if _, err := e.svc.CheckCode(ctx, other, PurposeLoginCode, c); !errors.Is(err, ErrInvalidCode) {
		t.Errorf("burned code accepted: %v", err)
	}

	// Send limit per window.
	e.clock.Advance(TokenWindow)
	for i := range MaxTokensPerWindow {
		if _, err := e.svc.IssueCode(ctx, other, PurposeVerifyEmail, "bob@example.com", time.Minute); err != nil {
			t.Fatalf("code %d: %v", i, err)
		}
	}
	if _, err := e.svc.IssueCode(ctx, other, PurposeVerifyEmail, "bob@example.com", time.Minute); !errors.Is(err, ErrTooManyTokens) {
		t.Errorf("over the limit: %v, want ErrTooManyTokens", err)
	}
}

func TestMagicLinks(t *testing.T) {
	ctx := context.Background()
	e := newTestEnv(t, nil)
	uid := e.createAdmin(t, "ana")
	browser := BrowserHash("cookie-value")

	tok, err := e.svc.IssueLink(ctx, uid, "ana@example.com", browser, 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	// Another browser: not consumed until confirmed.
	res, err := e.svc.UseLink(ctx, tok, BrowserHash("elsewhere"), false)
	if err != nil || res.SameBrowser || res.UserID != uid {
		t.Fatalf("other browser = %+v, %v", res, err)
	}
	res, err = e.svc.UseLink(ctx, tok, browser, false)
	if err != nil || !res.SameBrowser || res.Email != "ana@example.com" {
		t.Fatalf("same browser = %+v, %v", res, err)
	}
	if _, err := e.svc.UseLink(ctx, tok, browser, false); !errors.Is(err, ErrInvalidCode) {
		t.Errorf("reuse: %v, want ErrInvalidCode", err)
	}

	// Confirmed in another browser.
	tok, _ = e.svc.IssueLink(ctx, uid, "ana@example.com", browser, 15*time.Minute)
	if res, err := e.svc.UseLink(ctx, tok, nil, true); err != nil || res.UserID != uid {
		t.Fatalf("confirm = %+v, %v", res, err)
	}
	if _, err := e.svc.UseLink(ctx, tok, browser, false); !errors.Is(err, ErrInvalidCode) {
		t.Errorf("used after confirm: %v", err)
	}
	if _, err := e.svc.UseLink(ctx, "nope", browser, true); !errors.Is(err, ErrInvalidCode) {
		t.Errorf("unknown token: %v", err)
	}
}

func TestSignInRecordsMethod(t *testing.T) {
	ctx := context.Background()
	e := newTestEnv(t, nil)
	uid := e.createAdmin(t, "ana")
	res, err := e.svc.SignIn(ctx, uid, MethodPasskey, testIP, "test")
	if err != nil {
		t.Fatal(err)
	}
	var method string
	if err := e.db.Reader().QueryRowContext(ctx, "SELECT method FROM sessions WHERE id = ?", res.User.SessionID).Scan(&method); err != nil {
		t.Fatal(err)
	}
	if method != MethodPasskey {
		t.Errorf("session method = %q, want passkey", method)
	}
	if _, err := e.svc.SignIn(ctx, 9999, MethodPasskey, testIP, "test"); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("unknown user: %v", err)
	}
}
