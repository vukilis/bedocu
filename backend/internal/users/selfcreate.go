package users

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Accounts created by sign-up through a verified email (email code, SSO provider;
// v5.0.0): role user, the email verified, no password, a username derived
// from the address.

// maxUsernameTries bounds the "-2", "-3", ... suffixes tried.
const maxUsernameTries = 100

// EmailSignupInput is the input of CreateFromEmail.
type EmailSignupInput struct {
	Email       string // verified address (required)
	DisplayName string // "" = the address's local part
	Identity    *IdentityInput
}

// UsernameFromEmail derives a username from an address's local part: only
// letters, digits, '.', '_' and '-' are kept (a "+tag" is dropped), at most
// MaxUsernameLen-4 characters so a suffix fits, "user" when too short.
func UsernameFromEmail(email string) string {
	local, _, _ := strings.Cut(strings.TrimSpace(email), "@")
	local, _, _ = strings.Cut(local, "+")
	var b strings.Builder
	n := 0
	for _, r := range local {
		if n >= MaxUsernameLen-4 {
			break
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '.' || r == '_' || r == '-' {
			b.WriteRune(r)
			n++
		}
	}
	name := strings.Trim(b.String(), ".-_")
	if utf8.RuneCountInString(name) < MinUsernameLen {
		return "user"
	}
	return name
}

// CreateFromEmail creates a passwordless account with only the user role for
// a verified address: username from the local part ("-2", "-3", ... when
// taken), display name the local part unless given. Errors: ErrEmailTaken,
// auth.ErrIdentityTaken, *InvalidError.
func (s *Service) CreateFromEmail(ctx context.Context, in EmailSignupInput) (User, error) {
	email := strings.TrimSpace(in.Email)
	if email == "" {
		return User{}, invalid("email is required")
	}
	base := UsernameFromEmail(email)
	display := strings.TrimSpace(in.DisplayName)
	if display == "" {
		display, _, _ = strings.Cut(email, "@")
	}
	if utf8.RuneCountInString(display) > MaxDisplayNameLen || strings.IndexFunc(display, unicode.IsControl) >= 0 {
		display = base
	}
	for i := 1; i <= maxUsernameTries; i++ {
		name := base
		if i > 1 {
			name += "-" + strconv.Itoa(i)
		}
		u, err := s.Create(ctx, CreateInput{
			Username: name, Email: email, DisplayName: display, NoPassword: true, Identity: in.Identity,
		})
		if errors.Is(err, ErrUsernameTaken) {
			continue
		}
		return u, err
	}
	return User{}, ErrUsernameTaken
}
