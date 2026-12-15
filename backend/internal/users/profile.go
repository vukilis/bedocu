package users

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/vukilis/bedocu/internal/db/gen"
)

// Self-service account management (Settings → Profile / Account).

// ErrNoAvatarStore: avatars are not configured (tests, minimal setups).
var ErrNoAvatarStore = errors.New("avatar storage not configured")

// ProfileInput is the input of UpdateProfile; nil fields are kept.
type ProfileInput struct {
	Username    *string
	Email       *string
	DisplayName *string
}

// ProfileChange reports what UpdateProfile changed.
type ProfileChange struct {
	User        gen.User
	OldUsername string   // differs from User.Username when the username changed
	Fields      []string // names of the changed fields (username, email, display_name)
}

func validateDisplayName(name string) error {
	if utf8.RuneCountInString(name) > MaxDisplayNameLen || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return invalid("display name is too long or contains control characters")
	}
	return nil
}

// MaxAvatarBytes is the avatar upload limit.
func (s *Service) MaxAvatarBytes() int64 { return s.maxAvatar }

// Profile returns the user's row. Errors: ErrNotFound.
func (s *Service) Profile(ctx context.Context, id int64) (gen.User, error) {
	return requireUser(ctx, s.db.Read, id)
}

// UpdateProfile changes the user's username, email and/or display name. An
// empty display name falls back to the username. Errors: *InvalidError,
// ErrUsernameTaken, ErrEmailTaken, ErrNotFound. A changed address (other
// than in letter case) is no longer verified.
func (s *Service) UpdateProfile(ctx context.Context, id int64, in ProfileInput) (ProfileChange, error) {
	var res ProfileChange
	err := s.db.WithTx(ctx, func(q gen.Querier) error {
		u, err := requireUser(ctx, q, id)
		if err != nil {
			return err
		}
		res.OldUsername = u.Username
		username, email, display := u.Username, u.Email, u.DisplayName
		if in.Username != nil {
			username = strings.TrimSpace(*in.Username)
			if err := ValidateUsername(username); err != nil {
				return err
			}
		}
		if in.Email != nil {
			email = strings.TrimSpace(*in.Email)
			if err := validateEmail(email); err != nil {
				return err
			}
		}
		if in.DisplayName != nil {
			display = strings.TrimSpace(*in.DisplayName)
			if err := validateDisplayName(display); err != nil {
				return err
			}
			if display == "" {
				display = username
			}
		}
		// Usernames compare case-insensitively (COLLATE NOCASE), so "Ana" →
		// "ana" is a change for the user but no collision.
		if username != u.Username {
			taken, err := q.UsernameTakenByOther(ctx, gen.UsernameTakenByOtherParams{Username: username, ID: id})
			if err != nil {
				return fmt.Errorf("check username: %w", err)
			}
			if taken {
				return ErrUsernameTaken
			}
			res.Fields = append(res.Fields, "username")
		}
		if email != u.Email {
			if !strings.EqualFold(email, u.Email) {
				if err := checkEmailFree(ctx, q, email, id); err != nil {
					return err
				}
			}
			res.Fields = append(res.Fields, "email")
		}
		if display != u.DisplayName {
			res.Fields = append(res.Fields, "display_name")
		}
		if len(res.Fields) == 0 {
			res.User = u
			return nil
		}
		now := s.now().UnixMilli()
		if err := q.UpdateUserProfile(ctx, gen.UpdateUserProfileParams{
			Username: username, Email: email, DisplayName: display, Now: now, ID: id,
		}); err != nil {
			return fmt.Errorf("update profile: %w", err)
		}
		u.Username, u.Email, u.DisplayName, u.UpdatedAt = username, email, display, now
		res.User = u
		return nil
	})
	if err != nil {
		return ProfileChange{}, fmt.Errorf("users: update profile: %w", err)
	}
	return res, nil
}

// SetAvatar processes an uploaded image (see ProcessAvatar), stores it and
// makes it the user's avatar; the previous file is removed. Errors:
// ErrAvatarTooLarge, ErrAvatarType, ErrAvatarInvalid, ErrNotFound.
func (s *Service) SetAvatar(ctx context.Context, id int64, r io.Reader) (gen.User, error) {
	if s.avatars == nil {
		return gen.User{}, ErrNoAvatarStore
	}
	data, ext, err := ProcessAvatar(r, s.maxAvatar)
	if err != nil {
		return gen.User{}, err
	}
	p, err := s.avatars.save(id, data, ext)
	if err != nil {
		return gen.User{}, fmt.Errorf("users: set avatar: %w", err)
	}
	return s.replaceAvatar(ctx, id, p)
}

// RemoveAvatar goes back to the generated initials avatar. Errors: ErrNotFound.
func (s *Service) RemoveAvatar(ctx context.Context, id int64) (gen.User, error) {
	return s.replaceAvatar(ctx, id, "")
}

// replaceAvatar points the user at newPath and deletes the old file. On
// failure the new file (if any) is deleted instead.
func (s *Service) replaceAvatar(ctx context.Context, id int64, newPath string) (gen.User, error) {
	var u gen.User
	err := s.db.WithTx(ctx, func(q gen.Querier) error {
		var err error
		u, err = requireUser(ctx, q, id)
		if err != nil {
			return err
		}
		now := s.now().UnixMilli()
		if err := q.SetUserAvatar(ctx, gen.SetUserAvatarParams{AvatarPath: newPath, Now: now, ID: id}); err != nil {
			return fmt.Errorf("set avatar: %w", err)
		}
		return nil
	})
	if err != nil {
		if newPath != "" {
			_ = s.avatars.remove(newPath)
		}
		return gen.User{}, fmt.Errorf("users: avatar: %w", err)
	}
	old := u.AvatarPath
	u.AvatarPath = newPath
	s.removeAvatarFile(ctx, old)
	return u, nil
}

func (s *Service) removeAvatarFile(ctx context.Context, avatarPath string) {
	if avatarPath == "" || s.avatars == nil {
		return
	}
	if err := s.avatars.remove(avatarPath); err != nil {
		s.logger.WarnContext(ctx, "remove avatar file", "path", avatarPath, "err", err)
	}
}

// OpenAvatar opens the avatar file of user id. Errors: ErrNotFound (no such
// user or no uploaded avatar).
func (s *Service) OpenAvatar(ctx context.Context, id int64) (gen.User, io.ReadSeekCloser, error) {
	u, err := requireUser(ctx, s.db.Read, id)
	if err != nil {
		return gen.User{}, nil, err
	}
	if u.AvatarPath == "" || s.avatars == nil {
		return gen.User{}, nil, ErrNotFound
	}
	f, err := s.avatars.Open(u.AvatarPath)
	if err != nil {
		return gen.User{}, nil, ErrNotFound
	}
	return u, f, nil
}

// DeleteSelf deletes the user's own account (Settings → Delete account; the
// caller has checked the password). Same effects as Delete, including the
// last-admin guard. Errors: ErrNotFound, ErrLastAdmin.
func (s *Service) DeleteSelf(ctx context.Context, id int64) (DeleteResult, error) {
	return s.deleteUser(ctx, id)
}
