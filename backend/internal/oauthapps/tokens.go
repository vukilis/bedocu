package oauthapps

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/db/gen"
)

const (
	kindAccess  = "access"
	kindRefresh = "refresh"
)

// Reasons for the log (audit meta "reason").
const (
	ReasonUnknown      = "unknown"
	ReasonExpired      = "expired"
	ReasonRefreshToken = "refresh_token" // a refresh token sent as a Bearer token
	ReasonAppDisabled  = "app_disabled"
	ReasonUserDisabled = "account_disabled"
	ReasonCodeReused   = "code_reused"
	ReasonTokenReused  = "refresh_token_reused"
)

// Tokens is a token endpoint answer. Scopes are the access token's.
type Tokens struct {
	Access  string
	Refresh string
	Scopes  auth.Scopes
	TTL     time.Duration // of the access token
}

// Exchange trades an authorization code for tokens. A second use of a code
// deletes the tokens issued from it. Errors: *ProtocolError.
func (s *Service) Exchange(ctx context.Context, app App, code, redirectURI, verifier string) (*Tokens, error) {
	if code == "" || redirectURI == "" || verifier == "" {
		return nil, protocolError(ErrCodeInvalidRequest, "code, redirect_uri and code_verifier are required")
	}
	if !verifierPattern.MatchString(verifier) {
		return nil, protocolError(ErrCodeInvalidRequest, "code_verifier must be 43 to 128 letters, digits, dashes, dots, underscores or tildes")
	}
	codeHash := hash(code)
	return s.issue(ctx, func(q gen.Querier, now int64) (*source, *ProtocolError, error) {
		row, err := q.GetOAuthCode(ctx, codeHash)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && row.AppID != app.ID) {
			return nil, invalidGrant("the code is invalid", ReasonUnknown, 0), nil
		}
		if err != nil {
			return nil, nil, fmt.Errorf("get code: %w", err)
		}
		sum := sha256.Sum256([]byte(verifier))
		challenge := base64.RawURLEncoding.EncodeToString(sum[:])
		switch {
		case row.UsedAt != nil:
			// Somebody else may hold the code: take back what it gave.
			if _, err := q.DeleteOAuthTokensOfCode(ctx, gen.DeleteOAuthTokensOfCodeParams{GrantID: row.GrantID, CodeHash: codeHash}); err != nil {
				return nil, nil, fmt.Errorf("revoke tokens: %w", err)
			}
			return nil, invalidGrant("the code was already used, its tokens are now revoked", ReasonCodeReused, row.UserID), nil
		case now >= row.ExpiresAt:
			return nil, invalidGrant("the code has expired", ReasonExpired, row.UserID), nil
		case row.UserDisabledAt != nil:
			return nil, invalidGrant("the user account is disabled", ReasonUserDisabled, row.UserID), nil
		case redirectURI != row.RedirectUri:
			return nil, invalidGrant("redirect_uri is not the one of the authorization request", "redirect_uri_mismatch", row.UserID), nil
		case subtle.ConstantTimeCompare([]byte(challenge), []byte(row.CodeChallenge)) != 1:
			return nil, invalidGrant("code_verifier does not match the code_challenge", "wrong_verifier", row.UserID), nil
		}
		if err := q.UseOAuthCode(ctx, gen.UseOAuthCodeParams{Now: &now, CodeHash: codeHash}); err != nil {
			return nil, nil, fmt.Errorf("use code: %w", err)
		}
		scopes := auth.ScopesFromString(row.Scopes)
		return &source{grantID: row.GrantID, codeHash: codeHash, access: scopes, refresh: scopes}, nil, nil
	})
}

// Refresh trades a refresh token for a new pair. scope may narrow the new
// access token ("" = everything the refresh token has); the new refresh
// token keeps the old one's scopes (RFC 6749, section 6).
//
// A used refresh token still works for RefreshReuseWindow, so an app whose
// answer got lost, or two of its workers refreshing at once, don't lose the
// connection. A later use means the token leaked: the whole grant is
// deleted and the user has to allow the app again. Errors: *ProtocolError.
func (s *Service) Refresh(ctx context.Context, app App, token, scope string) (*Tokens, error) {
	if token == "" {
		return nil, protocolError(ErrCodeInvalidRequest, "refresh_token is required")
	}
	tokenHash := hash(token)
	return s.issue(ctx, func(q gen.Querier, now int64) (*source, *ProtocolError, error) {
		row, err := q.GetOAuthToken(ctx, tokenHash)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && (row.Kind != kindRefresh || row.AppID != app.ID)) {
			return nil, invalidGrant("the refresh token is invalid or was revoked", ReasonUnknown, 0), nil
		}
		if err != nil {
			return nil, nil, fmt.Errorf("get token: %w", err)
		}
		switch {
		case now >= row.ExpiresAt:
			return nil, invalidGrant("the refresh token has expired", ReasonExpired, row.UserID), nil
		case row.UserDisabledAt != nil:
			return nil, invalidGrant("the user account is disabled", ReasonUserDisabled, row.UserID), nil
		case row.UsedAt != nil && now-*row.UsedAt > RefreshReuseWindow.Milliseconds():
			if err := q.DeleteOAuthGrant(ctx, row.GrantID); err != nil {
				return nil, nil, fmt.Errorf("revoke grant: %w", err)
			}
			return nil, invalidGrant("the refresh token was already used, the authorization is now revoked", ReasonTokenReused, row.UserID), nil
		}
		refresh := auth.ScopesFromString(row.Scopes)
		access := refresh
		if names := strings.Fields(scope); len(names) > 0 {
			access = auth.ParseScopes(names)
			if !Covers(refresh, access) {
				return nil, protocolError(ErrCodeInvalidScope, "a refresh can't get more scopes than the user allowed"), nil
			}
		}
		if err := q.UseOAuthToken(ctx, gen.UseOAuthTokenParams{Now: &now, ID: row.ID}); err != nil {
			return nil, nil, fmt.Errorf("use refresh token: %w", err)
		}
		return &source{grantID: row.GrantID, codeHash: row.CodeHash, access: access, refresh: refresh}, nil, nil
	})
}

func invalidGrant(description, reason string, userID int64) *ProtocolError {
	return &ProtocolError{Code: ErrCodeInvalidGrant, Description: description, Reason: reason, UserID: userID}
}

// source is what new tokens are issued from.
type source struct {
	grantID         int64
	codeHash        []byte
	access, refresh auth.Scopes
}

// issue runs check and stores a new token pair for its source, in one
// transaction. A *ProtocolError of check refuses the request but keeps what
// check wrote (revocations). Writes are serialized, so of two requests with
// the same code or token the second one sees the first one's use.
func (s *Service) issue(ctx context.Context, check func(gen.Querier, int64) (*source, *ProtocolError, error)) (*Tokens, error) {
	access, err := newSecret(AccessTokenPrefix)
	if err != nil {
		return nil, err
	}
	refresh, err := newSecret(RefreshTokenPrefix)
	if err != nil {
		return nil, err
	}
	now := s.now()
	var src *source
	var refused *ProtocolError
	err = s.db.WithTx(ctx, func(q gen.Querier) (err error) {
		ms := now.UnixMilli()
		src, refused, err = check(q, ms)
		if err != nil || refused != nil {
			return err
		}
		for _, t := range []gen.CreateOAuthTokenParams{
			{Kind: kindAccess, TokenHash: hash(access), Scopes: src.access.String(), ExpiresAt: now.Add(AccessTokenTTL).UnixMilli()},
			{Kind: kindRefresh, TokenHash: hash(refresh), Scopes: src.refresh.String(), ExpiresAt: now.Add(RefreshTokenTTL).UnixMilli()},
		} {
			t.GrantID, t.CodeHash, t.Now = src.grantID, src.codeHash, ms
			if err := q.CreateOAuthToken(ctx, t); err != nil {
				return fmt.Errorf("store token: %w", err)
			}
		}
		return q.TouchOAuthGrant(ctx, gen.TouchOAuthGrantParams{Now: &ms, ID: src.grantID})
	})
	if err != nil {
		return nil, fmt.Errorf("issue oauth tokens: %w", err)
	}
	if refused != nil {
		return nil, refused
	}
	return &Tokens{Access: access, Refresh: refresh, Scopes: src.access, TTL: AccessTokenTTL}, nil
}

// Revoke ends a token of app (RFC 7009): an access token alone, a refresh
// token with every token of the same sign-in. The user's consent stays. An
// unknown token, or one of another app, is no error and changes nothing.
func (s *Service) Revoke(ctx context.Context, app App, token string) error {
	err := s.db.WithTx(ctx, func(q gen.Querier) error {
		row, err := q.GetOAuthToken(ctx, hash(token))
		if errors.Is(err, sql.ErrNoRows) || (err == nil && row.AppID != app.ID) {
			return nil
		}
		if err != nil {
			return err
		}
		if row.Kind == kindAccess {
			return q.DeleteOAuthToken(ctx, row.ID)
		}
		_, err = q.DeleteOAuthTokensOfCode(ctx, gen.DeleteOAuthTokensOfCodeParams{GrantID: row.GrantID, CodeHash: row.CodeHash})
		return err
	})
	if err != nil {
		return fmt.Errorf("revoke oauth token: %w", err)
	}
	return nil
}

// RejectedError: a Bearer token that authenticates nobody.
type RejectedError struct {
	Reason string
	App    string // name, "" when the token is unknown
	UserID int64  // 0 when the token is unknown
}

func (e *RejectedError) Error() string { return "oauth token rejected: " + e.Reason }

// IsToken reports whether a Bearer token is one of ours (a refresh token
// too: Authenticate refuses it).
func IsToken(token string) bool {
	return strings.HasPrefix(token, AccessTokenPrefix) || strings.HasPrefix(token, RefreshTokenPrefix)
}

// Authenticate resolves an access token to its user and credential, and
// records the use of the grant at most once a minute. Nothing is cached, so
// a revoked grant or a disabled app or account stops working on the next
// request. Errors: *RejectedError or an internal error.
func (s *Service) Authenticate(ctx context.Context, token string) (*auth.User, *auth.Credential, error) {
	if strings.HasPrefix(token, RefreshTokenPrefix) {
		return nil, nil, &RejectedError{Reason: ReasonRefreshToken}
	}
	row, err := s.db.Read.GetOAuthTokenWithUser(ctx, hash(token))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, &RejectedError{Reason: ReasonUnknown}
	}
	if err != nil {
		return nil, nil, fmt.Errorf("get oauth token: %w", err)
	}
	now := s.now().UnixMilli()
	reason := ""
	switch {
	case row.Kind != kindAccess:
		reason = ReasonRefreshToken
	case row.DisabledAt != nil:
		reason = ReasonUserDisabled
	case row.AppDisabledAt != nil:
		reason = ReasonAppDisabled
	case now >= row.ExpiresAt:
		reason = ReasonExpired
	}
	if reason != "" {
		return nil, nil, &RejectedError{Reason: reason, App: row.AppName, UserID: row.UserID}
	}
	if row.LastUsedAt == nil || now-*row.LastUsedAt >= touchInterval.Milliseconds() {
		if err := s.db.Write.TouchOAuthGrant(ctx, gen.TouchOAuthGrantParams{Now: &now, ID: row.GrantID}); err != nil {
			// Not fatal: the request can proceed, the next one will retry.
			s.logger.WarnContext(ctx, "touch oauth grant", "grant_id", row.GrantID, "err", err)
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
		Kind: auth.CredentialOAuth, ID: row.GrantID, Label: row.AppName, Scopes: auth.ScopesFromString(row.Scopes),
	}
	return u, c, nil
}

// Sweep deletes codes and tokens that expired more than sweepKeep ago.
func (s *Service) Sweep(ctx context.Context) error {
	before := s.now().Add(-sweepKeep).UnixMilli()
	if _, err := s.db.Write.DeleteExpiredOAuthCodes(ctx, before); err != nil {
		return fmt.Errorf("delete expired oauth codes: %w", err)
	}
	if _, err := s.db.Write.DeleteExpiredOAuthTokens(ctx, before); err != nil {
		return fmt.Errorf("delete expired oauth tokens: %w", err)
	}
	return nil
}

// RunSweep calls Sweep now and every interval until ctx is done.
func (s *Service) RunSweep(ctx context.Context, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		if err := s.Sweep(ctx); err != nil && ctx.Err() == nil {
			s.logger.ErrorContext(ctx, "oauth sweep", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
