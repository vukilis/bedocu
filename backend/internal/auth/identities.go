package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
)

// Linked identities (v5.0.0, table user_identities): an external account
// (Google or a GUI SSO provider) that signs a user in.

var (
	// ErrIdentityTaken: the external account is linked to another user.
	ErrIdentityTaken = errors.New("identity linked to another account")
	// ErrIdentityNotFound: no such identity of the user.
	ErrIdentityNotFound = errors.New("identity not found")
	// ErrLastSignInMethod: unlinking would leave the account no way in.
	ErrLastSignInMethod = errors.New("last sign-in method")
)

// IdentityBySubject is the identity of an external account; ok=false when
// none is linked.
func (s *Service) IdentityBySubject(ctx context.Context, provider, subject string) (gen.UserIdentity, bool, error) {
	i, err := s.db.Read.GetUserIdentityBySubject(ctx, gen.GetUserIdentityBySubjectParams{Provider: provider, Subject: subject})
	if errors.Is(err, sql.ErrNoRows) {
		return gen.UserIdentity{}, false, nil
	}
	if err != nil {
		return gen.UserIdentity{}, false, fmt.Errorf("get identity: %w", err)
	}
	return i, true, nil
}

// LinkIdentity links an external account to a user. Errors:
// ErrIdentityTaken when it is linked already (to anyone).
func (s *Service) LinkIdentity(ctx context.Context, userID int64, provider, subject, email string) error {
	err := s.db.Write.CreateUserIdentity(ctx, gen.CreateUserIdentityParams{
		UserID: userID, Provider: provider, Subject: subject, Email: email, Now: s.now().UnixMilli(),
	})
	if db.IsUniqueViolation(err) {
		return ErrIdentityTaken
	}
	if err != nil {
		return fmt.Errorf("link identity: %w", err)
	}
	return nil
}

// TouchIdentity records a sign-in through an identity.
func (s *Service) TouchIdentity(ctx context.Context, id int64, email string) {
	if err := s.db.Write.TouchUserIdentity(ctx, gen.TouchUserIdentityParams{Email: email, Now: s.now().UnixMilli(), ID: id}); err != nil {
		s.logger.WarnContext(ctx, "touch identity", "identity_id", id, "err", err)
	}
}

// Identities lists a user's linked identities, oldest first.
func (s *Service) Identities(ctx context.Context, userID int64) ([]gen.UserIdentity, error) {
	items, err := s.db.Read.ListUserIdentities(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list identities: %w", err)
	}
	return items, nil
}

// UnlinkIdentity removes one of the user's identities unless canSignIn says
// the account would have no way in without it (u is the account, rest its
// other identities, passkeys the number of its passkeys). Errors:
// ErrIdentityNotFound, ErrLastSignInMethod.
func (s *Service) UnlinkIdentity(ctx context.Context, userID, id int64, canSignIn func(u gen.User, rest []gen.UserIdentity, passkeys int64) bool) (gen.UserIdentity, error) {
	var removed gen.UserIdentity
	err := s.db.WithTx(ctx, func(q gen.Querier) error {
		u, err := q.GetUserByID(ctx, userID)
		if err != nil {
			return fmt.Errorf("get user: %w", err)
		}
		all, err := q.ListUserIdentities(ctx, userID)
		if err != nil {
			return fmt.Errorf("list identities: %w", err)
		}
		rest := make([]gen.UserIdentity, 0, len(all))
		found := false
		for _, i := range all {
			if i.ID == id {
				removed, found = i, true
			} else {
				rest = append(rest, i)
			}
		}
		if !found {
			return ErrIdentityNotFound
		}
		passkeys, err := q.CountUserPasskeys(ctx, userID)
		if err != nil {
			return fmt.Errorf("count passkeys: %w", err)
		}
		if !canSignIn(u, rest, passkeys) {
			return ErrLastSignInMethod
		}
		if _, err := q.DeleteUserIdentity(ctx, gen.DeleteUserIdentityParams{ID: id, UserID: userID}); err != nil {
			return fmt.Errorf("delete identity: %w", err)
		}
		return nil
	})
	return removed, err
}
