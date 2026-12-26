package auth

import (
	"context"
	"slices"
	"strings"
)

// Kinds of Bearer credential.
const (
	CredentialAPIKey = "api_key"
	CredentialOAuth  = "oauth" // access token of an OAuth app
)

// Credential is what a Bearer request authenticated with. A request with a
// browser session has none.
type Credential struct {
	Kind string
	// ID identifies the credential within its kind (rate limiting): the API
	// key, or the user's grant for the OAuth app.
	ID int64
	// Label names it in the audit log: an API key's public prefix, an OAuth
	// app's name. Never the secret.
	Label  string
	Scopes Scopes
}

type credentialKey struct{}

// WithCredential returns a context carrying c.
func WithCredential(ctx context.Context, c *Credential) context.Context {
	return context.WithValue(ctx, credentialKey{}, c)
}

// CredentialFromContext returns the request's Bearer credential, or nil for
// a session request.
func CredentialFromContext(ctx context.Context) *Credential {
	c, _ := ctx.Value(credentialKey{}).(*Credential)
	return c
}

// Scope suffixes: "<resource>:read" and "<resource>:write".
const (
	scopeRead  = ":read"
	scopeWrite = ":write"
)

// ReadScope and WriteScope name a resource's scopes.
func ReadScope(resource string) string  { return resource + scopeRead }
func WriteScope(resource string) string { return resource + scopeWrite }

// Scopes is a normalized scope list: sorted, no duplicates, and no read
// scope next to the write scope that includes it.
type Scopes []string

// ParseScopes normalizes a list of scope names. It does not check that the
// resources exist.
func ParseScopes(names []string) Scopes {
	out := make(Scopes, 0, len(names))
	for _, n := range names {
		if r, ok := strings.CutSuffix(n, scopeRead); ok && slices.Contains(names, WriteScope(r)) {
			continue
		}
		out = append(out, n)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// ScopesFromString reads the stored form (see String).
func ScopesFromString(s string) Scopes { return ParseScopes(strings.Fields(s)) }

// String is the stored form: names separated by a space.
func (s Scopes) String() string { return strings.Join(s, " ") }

// Allows reports whether s grants scope; a write scope includes read.
func (s Scopes) Allows(scope string) bool {
	if slices.Contains(s, scope) {
		return true
	}
	r, ok := strings.CutSuffix(scope, scopeRead)
	return ok && slices.Contains(s, WriteScope(r))
}
