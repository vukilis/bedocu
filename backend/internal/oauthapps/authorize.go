package oauthapps

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/db/gen"
)

// Error codes of RFC 6749 (and 7009). They go to the application, either on
// the redirect back or in a token endpoint answer.
const (
	ErrCodeInvalidRequest          = "invalid_request"
	ErrCodeInvalidClient           = "invalid_client"
	ErrCodeInvalidGrant            = "invalid_grant"
	ErrCodeInvalidScope            = "invalid_scope"
	ErrCodeUnsupportedResponseType = "unsupported_response_type"
	ErrCodeUnsupportedGrantType    = "unsupported_grant_type"
	ErrCodeAccessDenied            = "access_denied"
)

// ProtocolError is an error in the shape of RFC 6749: Code for the
// application, Description for its developer. Descriptions hold no quotes,
// backslashes or request data (the RFC's character set).
type ProtocolError struct {
	Code        string
	Description string
	// Reason and UserID are for the log only: why exactly, and whose grant
	// it is about (0 = unknown).
	Reason string
	UserID int64
}

func (e *ProtocolError) Error() string { return e.Code + ": " + e.Description }

func protocolError(code, description string) *ProtocolError {
	return &ProtocolError{Code: code, Description: description, Reason: code}
}

// UntrustedRequestError: an authorization request with a bad client ID or
// redirect URI. Never redirect for it: show Msg to the user.
type UntrustedRequestError struct{ Msg string }

func (e *UntrustedRequestError) Error() string { return e.Msg }

// AuthRequest is a checked authorization request.
type AuthRequest struct {
	App         App
	RedirectURI string // one of App.RedirectURIs
	Scopes      auth.Scopes
	// Ask: the app wants the consent page also when consent is remembered
	// (prompt=consent, login or select_account).
	Ask bool

	state     string
	challenge string
}

var (
	// challengePattern: the base64url SHA-256 of the verifier (RFC 7636).
	challengePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
	verifierPattern  = regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`)
)

// ParseAuthRequest checks the query string of an authorization request.
// Errors: *UntrustedRequestError (no redirect), or *ProtocolError together
// with the request, whose Redirect then tells the app.
func (s *Service) ParseAuthRequest(ctx context.Context, rawQuery string, validScope func(string) bool) (*AuthRequest, error) {
	q, err := url.ParseQuery(rawQuery)
	if err != nil {
		return nil, &UntrustedRequestError{Msg: "The link that brought you here is malformed."}
	}
	clientIDs, redirectURIs := q["client_id"], q["redirect_uri"]
	if len(clientIDs) != 1 || clientIDs[0] == "" {
		return nil, &UntrustedRequestError{Msg: "The request doesn't say which application it comes from (client_id)."}
	}
	row, err := s.db.Read.GetOAuthAppByClientID(ctx, clientIDs[0])
	if errors.Is(err, sql.ErrNoRows) {
		return nil, &UntrustedRequestError{Msg: "This application is not registered here (unknown client_id)."}
	}
	if err != nil {
		return nil, fmt.Errorf("get oauth app: %w", err)
	}
	r := &AuthRequest{App: appFromRow(row)}
	if r.App.Disabled {
		return nil, &UntrustedRequestError{Msg: "An administrator has turned this application off."}
	}
	if len(redirectURIs) != 1 || !slices.Contains(r.App.RedirectURIs, redirectURIs[0]) {
		return nil, &UntrustedRequestError{Msg: "The application asked to send you to an address that is not registered for it (redirect_uri)."}
	}
	r.RedirectURI = redirectURIs[0]

	// From here on the app hears about errors itself.
	if states := q["state"]; len(states) == 1 {
		r.state = states[0]
	}
	for name, values := range q {
		if len(values) > 1 && slices.Contains([]string{"response_type", "scope", "state", "code_challenge", "code_challenge_method", "prompt"}, name) {
			return r, protocolError(ErrCodeInvalidRequest, name+" is given more than once")
		}
	}
	switch q.Get("response_type") {
	case "code":
	case "":
		return r, protocolError(ErrCodeInvalidRequest, "response_type is missing")
	default:
		return r, protocolError(ErrCodeUnsupportedResponseType, "only response_type=code is supported")
	}
	r.challenge = q.Get("code_challenge")
	switch {
	case r.challenge == "":
		return r, protocolError(ErrCodeInvalidRequest, "PKCE is required: code_challenge is missing")
	case q.Get("code_challenge_method") != "S256":
		return r, protocolError(ErrCodeInvalidRequest, "code_challenge_method must be S256")
	case !challengePattern.MatchString(r.challenge):
		return r, protocolError(ErrCodeInvalidRequest, "code_challenge is not a base64url SHA-256 hash")
	}
	names := strings.Fields(q.Get("scope"))
	if len(names) == 0 {
		return r, protocolError(ErrCodeInvalidScope, "scope is missing")
	}
	for _, n := range names {
		if !validScope(n) {
			return r, protocolError(ErrCodeInvalidScope, "the scope list has a scope that does not exist")
		}
	}
	r.Scopes = auth.ParseScopes(names)
	for _, p := range strings.Fields(q.Get("prompt")) {
		r.Ask = r.Ask || p == "consent" || p == "login" || p == "select_account"
	}
	return r, nil
}

// redirect is the redirect URI with the answer, the app's state and our
// issuer (RFC 9207: tells the app which server answered). The registered
// URI is kept as it is, its own query included.
func (r *AuthRequest) redirect(issuer string, answer url.Values) string {
	if r.state != "" {
		answer.Set("state", r.state)
	}
	answer.Set("iss", issuer)
	sep := "?"
	if strings.Contains(r.RedirectURI, "?") {
		sep = "&"
	}
	return r.RedirectURI + sep + answer.Encode()
}

// RedirectError is where to send the user to tell the app about e.
func (r *AuthRequest) RedirectError(issuer string, e *ProtocolError) string {
	return r.redirect(issuer, url.Values{"error": {e.Code}, "error_description": {e.Description}})
}

// Deny is where to send the user who refused.
func (r *AuthRequest) Deny(issuer string) string {
	return r.RedirectError(issuer, protocolError(ErrCodeAccessDenied, "the user denied the request"))
}

// Granted returns what userID has allowed the app so far (nil = nothing).
func (s *Service) Granted(ctx context.Context, appID, userID int64) (auth.Scopes, error) {
	g, err := s.db.Read.GetOAuthGrant(ctx, gen.GetOAuthGrantParams{AppID: appID, UserID: userID})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get oauth grant: %w", err)
	}
	return auth.ScopesFromString(g.Scopes), nil
}

// Covers reports whether granted includes every scope of want.
func Covers(granted, want auth.Scopes) bool {
	for _, scope := range want {
		if !granted.Allows(scope) {
			return false
		}
	}
	return true
}

// Approve records that userID allows the request and returns where to send
// them: back to the app with an authorization code. The grant keeps the
// scopes allowed earlier. With remembered set the user did not click
// anything now, so the grant must cover the request already
// (ErrConsentRequired). changed: the grant is new or got wider.
func (s *Service) Approve(ctx context.Context, r *AuthRequest, userID int64, issuer string, remembered bool) (location string, changed bool, err error) {
	code, err := newSecret("")
	if err != nil {
		return "", false, err
	}
	now := s.now()
	err = s.db.WithTx(ctx, func(q gen.Querier) error {
		changed = false
		g, err := q.GetOAuthGrant(ctx, gen.GetOAuthGrantParams{AppID: r.App.ID, UserID: userID})
		missing := errors.Is(err, sql.ErrNoRows)
		if err != nil && !missing {
			return fmt.Errorf("get grant: %w", err)
		}
		granted := auth.ScopesFromString(g.Scopes)
		if missing || !Covers(granted, r.Scopes) {
			if remembered {
				return ErrConsentRequired
			}
			changed = true
		}
		switch {
		case missing:
			g.ID, err = q.CreateOAuthGrant(ctx, gen.CreateOAuthGrantParams{
				AppID: r.App.ID, UserID: userID, Scopes: r.Scopes.String(), Now: now.UnixMilli(),
			})
		case changed:
			all := auth.ParseScopes(slices.Concat(granted, r.Scopes))
			err = q.SetOAuthGrantScopes(ctx, gen.SetOAuthGrantScopesParams{Scopes: all.String(), ID: g.ID})
		}
		if err != nil {
			return fmt.Errorf("store grant: %w", err)
		}
		return q.CreateOAuthCode(ctx, gen.CreateOAuthCodeParams{
			CodeHash: hash(code), GrantID: g.ID, Scopes: r.Scopes.String(), RedirectUri: r.RedirectURI,
			CodeChallenge: r.challenge, Now: now.UnixMilli(), ExpiresAt: now.Add(CodeTTL).UnixMilli(),
		})
	})
	if err != nil {
		return "", false, fmt.Errorf("approve oauth request: %w", err)
	}
	return r.redirect(issuer, url.Values{"code": {code}}), changed, nil
}
