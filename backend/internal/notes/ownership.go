package notes

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"unicode/utf8"

	"github.com/vukilis/bedocu/internal/db/gen"
)

// ErrUserNotFound: the new owner of a project does not exist.
var ErrUserNotFound = errors.New("user not found")

// TransferProject makes newOwnerID the owner of project id (admin action).
// The directory and slug do not change. Project names are unique per owner,
// so if the new owner already has a project with the same name the transfer
// is refused with ErrNameTaken; the admin renames one of them first. Errors:
// ErrNotFound, ErrUserNotFound, ErrNameTaken.
func (s *Service) TransferProject(ctx context.Context, id, newOwnerID int64) (gen.Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out gen.Project
	err := s.db.WithTx(ctx, func(q *gen.Queries) error {
		c, err := q.GetProject(ctx, id)
		if err != nil {
			return notFound(err)
		}
		if _, err := q.GetUserByID(ctx, newOwnerID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrUserNotFound
			}
			return fmt.Errorf("get user: %w", err)
		}
		if c.OwnerID == newOwnerID {
			out = c
			return nil
		}
		taken, err := q.ProjectNameTaken(ctx, gen.ProjectNameTakenParams{OwnerID: newOwnerID, Name: c.Name, ExcludeID: id})
		if err != nil {
			return fmt.Errorf("check name: %w", err)
		}
		if taken {
			return ErrNameTaken
		}
		now := s.now().UnixMilli()
		if err := q.SetProjectOwner(ctx, gen.SetProjectOwnerParams{OwnerID: newOwnerID, Name: c.Name, Now: now, ID: id}); err != nil {
			return fmt.Errorf("set owner: %w", err)
		}
		c.OwnerID, c.UpdatedAt = newOwnerID, now
		out = c
		return nil
	})
	if err != nil {
		return gen.Project{}, fmt.Errorf("transfer project: %w", err)
	}
	return out, nil
}

// WithProjectLock runs fn while holding the project/document lock, so
// "name free → insert" checks in CreateProject and RenameProject cannot
// interleave with fn. Used by user deletion around TransferOwnedProjects.
func (s *Service) WithProjectLock(fn func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return fn()
}

// TransferOwnedProjects moves every project owned by fromID to toID inside
// the caller's transaction q (the caller holds WithProjectLock). Unlike the
// admin transfer it never fails on a name collision: a project whose name
// the new owner already uses is renamed to "<name> (<fromUsername>)", then
// "<name> (<fromUsername>) 2", ... (truncated to MaxProjectNameLen). Only the
// display name changes; the directory slug stays. Returns the number of
// projects moved.
func TransferOwnedProjects(ctx context.Context, q *gen.Queries, fromID, toID int64, fromUsername string, now int64) (int, error) {
	cats, err := q.ListOwnedProjects(ctx, fromID)
	if err != nil {
		return 0, fmt.Errorf("list owned projects: %w", err)
	}
	for _, c := range cats {
		name, err := freeProjectName(ctx, q, toID, c.ID, c.Name, fromUsername)
		if err != nil {
			return 0, err
		}
		if err := q.SetProjectOwner(ctx, gen.SetProjectOwnerParams{OwnerID: toID, Name: name, Now: now, ID: c.ID}); err != nil {
			return 0, fmt.Errorf("transfer project %d: %w", c.ID, err)
		}
	}
	return len(cats), nil
}

// freeProjectName returns name if ownerID has no other project with it,
// else the first free "<name> (<tag>)", "<name> (<tag>) 2", ...
func freeProjectName(ctx context.Context, q *gen.Queries, ownerID, catID int64, name, tag string) (string, error) {
	for n := 0; n < maxSuffix; n++ {
		cand := name
		switch n {
		case 0:
		case 1:
			cand = truncateName(name, " ("+tag+")")
		default:
			cand = truncateName(name, " ("+tag+") "+strconv.Itoa(n))
		}
		taken, err := q.ProjectNameTaken(ctx, gen.ProjectNameTakenParams{OwnerID: ownerID, Name: cand, ExcludeID: catID})
		if err != nil {
			return "", fmt.Errorf("check name: %w", err)
		}
		if !taken {
			return cand, nil
		}
	}
	return "", fmt.Errorf("no free project name for %q", name)
}

// truncateName appends suffix to name, shortening name so the result stays
// within MaxProjectNameLen runes.
func truncateName(name, suffix string) string {
	keep := MaxProjectNameLen - utf8.RuneCountInString(suffix)
	if keep < 1 {
		keep = 1
	}
	if r := []rune(name); len(r) > keep {
		name = string(r[:keep])
	}
	return name + suffix
}
