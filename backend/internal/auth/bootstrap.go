package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
)

// AdminCredentials are the admin account settings from the environment.
type AdminCredentials struct {
	Username string
	Password string
	Email    string
}

// Bootstrap creates the first admin from creds when the users table is empty.
// It never touches existing users. It returns true if an admin was created.
// With an empty table and no credentials it only logs a warning.
func Bootstrap(ctx context.Context, d *db.DB, h *Hasher, creds AdminCredentials, minPasswordLen int, logger *slog.Logger) (bool, error) {
	n, err := d.Read.CountUsers(ctx)
	if err != nil {
		return false, fmt.Errorf("bootstrap: count users: %w", err)
	}
	if n > 0 {
		return false, nil
	}
	creds.Username = strings.TrimSpace(creds.Username)
	if creds.Username == "" || creds.Password == "" {
		logger.WarnContext(ctx, "no users exist and BEDOCU_ADMIN_USERNAME / BEDOCU_ADMIN_PASSWORD are not set: "+
			"nobody can log in. Set them and restart, or run `bedocu reset-admin`")
		return false, nil
	}
	if err := ValidatePassword(creds.Password, minPasswordLen); err != nil {
		return false, fmt.Errorf("bootstrap: BEDOCU_ADMIN_PASSWORD: %w", err)
	}
	hash, err := h.Hash(creds.Password) // slow: done before taking the write lock
	if err != nil {
		return false, fmt.Errorf("bootstrap: %w", err)
	}

	created := false
	err = d.WithTx(ctx, func(q gen.Querier) error {
		// Re-check inside the write transaction: another process may have won.
		n, err := q.CountUsers(ctx)
		if err != nil {
			return fmt.Errorf("count users: %w", err)
		}
		if n > 0 {
			return nil
		}
		u, err := q.CreateUser(ctx, gen.CreateUserParams{
			Username: creds.Username, Email: strings.TrimSpace(creds.Email), DisplayName: creds.Username,
			PasswordHash: hash, Now: time.Now().UnixMilli(),
		})
		if err != nil {
			return fmt.Errorf("create admin: %w", err)
		}
		if u.Email != "" { // set by the operator: counts as verified
			now := u.CreatedAt
			if err := q.SetUserEmail(ctx, gen.SetUserEmailParams{Email: u.Email, VerifiedAt: &now, Now: now, ID: u.ID}); err != nil {
				return fmt.Errorf("verify admin email: %w", err)
			}
		}
		if err := grantRole(ctx, q, u.ID, RoleAdmin); err != nil {
			return err
		}
		created = true
		return nil
	})
	if err != nil {
		return false, fmt.Errorf("bootstrap: %w", err)
	}
	if created {
		logger.InfoContext(ctx, "bootstrap admin created", "username", creds.Username)
	}
	return created, nil
}

// ResetAdminResult reports what ResetAdmin did.
type ResetAdminResult struct {
	UserID          int64
	Created         bool  // the user did not exist and was created
	RevokedSessions int64 // sessions deleted
	TOTPReset       bool  // the account's TOTP second factor was turned off
}

// ResetAdmin is the recovery path behind `bedocu reset-admin`: it sets the
// user's password, re-enables the account, ensures the admin role and revokes
// all of the user's sessions. A missing user is created as admin.
func ResetAdmin(ctx context.Context, d *db.DB, h *Hasher, creds AdminCredentials, minPasswordLen int) (ResetAdminResult, error) {
	var res ResetAdminResult
	creds.Username = strings.TrimSpace(creds.Username)
	if creds.Username == "" {
		return res, errors.New("reset-admin: username is required")
	}
	if err := ValidatePassword(creds.Password, minPasswordLen); err != nil {
		return res, fmt.Errorf("reset-admin: %w", err)
	}
	hash, err := h.Hash(creds.Password)
	if err != nil {
		return res, fmt.Errorf("reset-admin: %w", err)
	}
	now := time.Now().UnixMilli()
	err = d.WithTx(ctx, func(q gen.Querier) error {
		u, err := q.GetUserByUsername(ctx, creds.Username)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			u, err = q.CreateUser(ctx, gen.CreateUserParams{
				Username: creds.Username, Email: strings.TrimSpace(creds.Email), DisplayName: creds.Username,
				PasswordHash: hash, Now: now,
			})
			if err != nil {
				return fmt.Errorf("create user: %w", err)
			}
			res.Created = true
		case err != nil:
			return fmt.Errorf("get user: %w", err)
		default:
			if err := q.SetUserPassword(ctx, gen.SetUserPasswordParams{PasswordHash: hash, Now: now, ID: u.ID}); err != nil {
				return fmt.Errorf("set password: %w", err)
			}
			if err := q.EnableUser(ctx, gen.EnableUserParams{Now: now, ID: u.ID}); err != nil {
				return fmt.Errorf("enable user: %w", err)
			}
			if res.RevokedSessions, err = q.DeleteUserSessions(ctx, u.ID); err != nil {
				return fmt.Errorf("revoke sessions: %w", err)
			}
			// A lost authenticator must not keep the admin out (v5.1.0).
			n, err := q.DeleteUserTOTP(ctx, u.ID)
			if err != nil {
				return fmt.Errorf("reset totp: %w", err)
			}
			res.TOTPReset = n > 0
			if err := q.DeleteTOTPRecoveryCodes(ctx, u.ID); err != nil {
				return fmt.Errorf("delete recovery codes: %w", err)
			}
		}
		res.UserID = u.ID
		return grantRole(ctx, q, u.ID, RoleAdmin)
	})
	if err != nil {
		return res, fmt.Errorf("reset-admin: %w", err)
	}
	return res, nil
}

func grantRole(ctx context.Context, q gen.Querier, userID int64, role string) error {
	r, err := q.GetRoleByName(ctx, role)
	if err != nil {
		return fmt.Errorf("get role %q: %w", role, err)
	}
	if err := q.AddUserRole(ctx, gen.AddUserRoleParams{UserID: userID, RoleID: r.ID}); err != nil {
		return fmt.Errorf("grant role %q: %w", role, err)
	}
	return nil
}
