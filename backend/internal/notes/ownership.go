package notes

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/events"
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
	var (
		out     gen.Project
		changed bool
	)
	err := s.db.WithTx(ctx, func(q gen.Querier) error {
		changed = false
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
		out, changed = c, true
		return nil
	})
	if err != nil {
		return gen.Project{}, fmt.Errorf("transfer project: %w", err)
	}
	if changed {
		s.publish(events.Event{
			Type: events.ProjectUpdated, ActorID: actorID(ctx, 0), ProjectID: id,
			Fields: []string{"owner"}, Meta: map[string]any{"name": out.Name, "owner_id": newOwnerID},
		})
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
func TransferOwnedProjects(ctx context.Context, q gen.Querier, fromID, toID int64, fromUsername string, now int64) (int, error) {
	cats, err := q.ListOwnedProjects(ctx, fromID)
	if err != nil {
		return 0, fmt.Errorf("list owned projects: %w", err)
	}
	for _, c := range cats {
		name, err := freeProjectName(ctx, q, toID, c.ID, c.Name, fromUsername, nil)
		if err != nil {
			return 0, err
		}
		if err := q.SetProjectOwner(ctx, gen.SetProjectOwnerParams{OwnerID: toID, Name: name, Now: now, ID: c.ID}); err != nil {
			return 0, fmt.Errorf("transfer project %d: %w", c.ID, err)
		}
	}
	return len(cats), nil
}

// TransferPlan is one project TransferOwnedProjects would move.
type TransferPlan struct {
	ID      int64
	Name    string // its name now
	NewName string // its name after the move (Name unless the new owner has it)
}

// PlanOwnedProjectsTransfer answers what TransferOwnedProjects(fromID →
// toID) would do, without writing: the projects in the same order with the
// names they would get (v6.0.0 delete preview).
func PlanOwnedProjectsTransfer(ctx context.Context, q gen.Querier, fromID, toID int64, fromUsername string) ([]TransferPlan, error) {
	cats, err := q.ListOwnedProjects(ctx, fromID)
	if err != nil {
		return nil, fmt.Errorf("list owned projects: %w", err)
	}
	// Names the simulated moves gave the new owner so far (the real
	// transfer sees them in the table).
	given := map[string]bool{}
	out := make([]TransferPlan, len(cats))
	for i, c := range cats {
		name, err := freeProjectName(ctx, q, toID, c.ID, c.Name, fromUsername, given)
		if err != nil {
			return nil, err
		}
		given[strings.ToLower(name)] = true
		out[i] = TransferPlan{ID: c.ID, Name: c.Name, NewName: name}
	}
	return out, nil
}

// freeProjectName returns name if ownerID has no other project with it,
// else the first free "<name> (<tag>)", "<name> (<tag>) 2", ... Names in
// extra (lower case) count as taken too.
func freeProjectName(ctx context.Context, q gen.Querier, ownerID, catID int64, name, tag string, extra map[string]bool) (string, error) {
	for n := 0; n < maxSuffix; n++ {
		cand := name
		switch n {
		case 0:
		case 1:
			cand = truncateName(name, " ("+tag+")")
		default:
			cand = truncateName(name, " ("+tag+") "+strconv.Itoa(n))
		}
		if extra[strings.ToLower(cand)] {
			continue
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
