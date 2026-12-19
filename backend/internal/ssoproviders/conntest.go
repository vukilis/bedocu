package ssoproviders

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Connection test of a provider (v6.0.0, Admin → Authentication → Test):
// every endpoint must answer, OIDC discovery must work when an issuer is
// known (env providers with _ISSUER), and a made-up authorization code
// posted to the token endpoint tells whether the client credentials are
// accepted: the provider refuses the code itself (invalid_grant) only after
// it accepted the client. The secret is sent only to the token endpoint and
// never appears in a check's detail.

// TestTimeout bounds each request of a test; the checks run in parallel.
const TestTimeout = 10 * time.Second

// maxTestBody caps what a test reads from an answer.
const maxTestBody = 64 << 10

// testCode is the made-up authorization code.
const testCode = "bedocu-connection-test"

// Check is one result line.
type Check struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// Test runs the connection checks of provider id, enabled or not. Errors:
// ErrNotFound; a failing check is a result, not an error.
func (s *Service) Test(ctx context.Context, id int64) ([]Check, error) {
	p, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	row, err := s.cfg.DB.Read.GetAuthProvider(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get auth provider: %w", err)
	}
	secret, secretErr := "", ""
	issuer := ""
	switch {
	case row.EnvKey != nil:
		e, ok := s.env[*row.EnvKey]
		if !ok {
			secretErr = removedFromEnv
			break
		}
		secret, issuer = e.ClientSecret, e.Issuer
		if secret == "" {
			secretErr = "no client secret"
		}
	case s.box == nil:
		secretErr = "BEDOCU_SECRET_KEY is not set" //nolint:gosec // a message, not a credential
	case row.ClientSecret == "":
		secretErr = "no client secret"
	default:
		if secret, err = s.box.Decrypt(row.ClientSecret); err != nil {
			secret, secretErr = "", "the client secret can't be decrypted (BEDOCU_SECRET_KEY changed?): enter it again"
		}
	}

	type job struct {
		name string
		run  func(context.Context) (bool, string)
	}
	jobs := []job{}
	if issuer != "" {
		jobs = append(jobs, job{"discovery", func(ctx context.Context) (bool, string) {
			ep, err := s.Discover(ctx, issuer)
			if err != nil {
				return false, discoveryMessage(err)
			}
			if ep.AuthURL != p.AuthURL || ep.TokenURL != p.TokenURL || ep.UserinfoURL != p.UserinfoURL {
				return false, "the issuer publishes other endpoints than the stored ones (they are updated at the next start)"
			}
			return true, "the issuer's endpoints match"
		}})
	}
	jobs = append(jobs,
		job{"authorization_endpoint", func(ctx context.Context) (bool, string) {
			return s.probe(ctx, p.AuthURL, url.Values{"client_id": {p.ClientID}, "response_type": {"code"}, "redirect_uri": {p.RedirectURL}})
		}},
		job{"userinfo_endpoint", func(ctx context.Context) (bool, string) {
			return s.probe(ctx, p.UserinfoURL, nil)
		}},
		job{"client_credentials", func(ctx context.Context) (bool, string) {
			if secretErr != "" {
				return false, secretErr
			}
			return s.tryToken(ctx, p, secret)
		}},
	)
	out := make([]Check, len(jobs))
	var wg sync.WaitGroup
	for i, j := range jobs {
		wg.Go(func() {
			cctx, cancel := context.WithTimeout(ctx, TestTimeout)
			defer cancel()
			ok, detail := j.run(cctx)
			if secret != "" {
				detail = strings.ReplaceAll(detail, secret, "••••")
			}
			out[i] = Check{Name: j.name, OK: ok, Detail: detail}
		})
	}
	wg.Wait()
	return out, nil
}

// noRedirect is the service client without following redirects (an
// authorization endpoint answers with one to its login page).
func (s *Service) noRedirect() *http.Client {
	c := *s.cfg.HTTPClient
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &c
}

// probe GETs u: any answer below 500 means the endpoint is there (an
// authorization endpoint redirects or refuses the bare request, a userinfo
// endpoint answers 401 without a token).
func (s *Service) probe(ctx context.Context, u string, q url.Values) (bool, string) {
	if u == "" {
		return false, "no URL"
	}
	if q != nil {
		sep := "?"
		if strings.Contains(u, "?") {
			sep = "&"
		}
		u += sep + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return false, err.Error()
	}
	res, err := s.noRedirect().Do(req)
	if err != nil {
		return false, requestError(err)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, maxTestBody))
	_ = res.Body.Close()
	if res.StatusCode >= 500 {
		return false, "the endpoint answered " + res.Status
	}
	return true, "reachable (" + res.Status + ")"
}

// tryToken posts the made-up code with the client credentials.
func (s *Service) tryToken(ctx context.Context, p Provider, secret string) (bool, string) {
	if p.TokenURL == "" {
		return false, "no token URL"
	}
	form := url.Values{
		"grant_type": {"authorization_code"}, "code": {testCode}, "redirect_uri": {p.RedirectURL},
		"client_id": {p.ClientID}, "client_secret": {secret},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return false, err.Error()
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	res, err := s.noRedirect().Do(req)
	if err != nil {
		return false, requestError(err)
	}
	defer func() { _ = res.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(res.Body, maxTestBody))
	var ans struct {
		Error       string `json:"error"`
		Description string `json:"error_description"`
	}
	if json.Unmarshal(body, &ans) != nil {
		// GitHub answers form-encoded without a JSON Accept; be lenient.
		if v, err := url.ParseQuery(string(body)); err == nil {
			ans.Error, ans.Description = v.Get("error"), v.Get("error_description")
		}
	}
	desc := ans.Description
	if len(desc) > 200 {
		desc = desc[:200] + "…"
	}
	what := strings.TrimSpace(res.Status + " " + ans.Error)
	if desc != "" {
		what += ": " + desc
	}
	switch {
	case ans.Error == "invalid_grant" || ans.Error == "bad_verification_code":
		return true, "the client ID and secret were accepted (the test code was refused as expected)"
	case ans.Error == "invalid_client" || ans.Error == "unauthorized_client" ||
		ans.Error == "incorrect_client_credentials" || res.StatusCode == http.StatusUnauthorized:
		return false, "the client ID or secret was rejected (" + what + ")"
	case res.StatusCode >= 500:
		return false, "the token endpoint answered " + what
	}
	return false, "unexpected answer from the token endpoint (" + what + ")"
}

// requestError shortens a transport error for the result list.
func requestError(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Sprintf("no answer within %s", TestTimeout)
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err.Error()
	}
	return err.Error()
}
