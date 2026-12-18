package rbac

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/vukilis/bedocu/internal/db/gen"
)

// SSO group mapping (v5.1.0): on every sign-in through an SSO provider whose
// groups claim is present, the user's memberships are synced by name with
// the claimed groups, and the admin role follows the provider's admin group.
// Rows another source made (an admin: source "") are never touched.

// Admin changes of a sync (SSOSyncResult.Admin).
const (
	SSOAdminGranted = "granted"
	SSOAdminRevoked = "revoked"
)

// SSOSyncResult is what a sync changed: group names added and removed, and
// the admin role ("" | SSOAdminGranted | SSOAdminRevoked).
type SSOSyncResult struct {
	Added   []string
	Removed []string
	Admin   string
}

// Changed reports whether the sync changed anything.
func (r SSOSyncResult) Changed() bool {
	return len(r.Added) > 0 || len(r.Removed) > 0 || r.Admin != ""
}

// SyncSSOGroups syncs userID's memberships with claimed, the groups an SSO
// provider sent (source = "sso:<provider id>"), in one transaction:
//   - existing groups whose name equals a claimed one (case-insensitive) are
//     joined with that source unless the user is already a member (any
//     source); groups are never created;
//   - memberships of that source whose group is no longer claimed are removed;
//   - adminGroup ("" = off): claimed grants the admin role with that source
//     when the user lacks it; not claimed removes it only when that source
//     granted it and another active admin remains.
func (m *Manager) SyncSSOGroups(ctx context.Context, userID int64, source string, claimed []string, adminGroup string) (SSOSyncResult, error) {
	var res SSOSyncResult
	want := make(map[string]bool, len(claimed))
	for _, g := range claimed {
		want[strings.ToLower(strings.TrimSpace(g))] = true
	}
	err := m.db.WithTx(ctx, func(q gen.Querier) error {
		res = SSOSyncResult{}
		groups, err := q.ListGroups(ctx)
		if err != nil {
			return fmt.Errorf("list groups: %w", err)
		}
		mine, err := q.ListUserGroupMemberships(ctx, userID)
		if err != nil {
			return fmt.Errorf("list memberships: %w", err)
		}
		member := make(map[int64]bool, len(mine))
		for _, gm := range mine {
			member[gm.GroupID] = true
			if gm.Source == source && !want[strings.ToLower(gm.GroupName)] {
				if _, err := q.DeleteGroupMember(ctx, gen.DeleteGroupMemberParams{GroupID: gm.GroupID, UserID: userID}); err != nil {
					return fmt.Errorf("remove membership: %w", err)
				}
				res.Removed = append(res.Removed, gm.GroupName)
			}
		}
		now := m.now()
		for _, g := range groups {
			if member[g.ID] || !want[strings.ToLower(g.Name)] {
				continue
			}
			if err := q.UpsertGroupMember(ctx, gen.UpsertGroupMemberParams{
				GroupID: g.ID, UserID: userID, Source: source, CreatedAt: now,
			}); err != nil {
				return fmt.Errorf("add membership: %w", err)
			}
			res.Added = append(res.Added, g.Name)
		}

		if adminGroup == "" {
			return nil
		}
		cur, err := q.GetUserRoleSource(ctx, gen.GetUserRoleSourceParams{UserID: userID, RoleID: AdminRoleID})
		hasAdmin := err == nil
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("admin role: %w", err)
		}
		switch {
		case want[strings.ToLower(strings.TrimSpace(adminGroup))]:
			if hasAdmin {
				return nil
			}
			if err := q.AddUserRoleFromSource(ctx, gen.AddUserRoleFromSourceParams{UserID: userID, RoleID: AdminRoleID, Source: source}); err != nil {
				return fmt.Errorf("grant admin: %w", err)
			}
			res.Admin = SSOAdminGranted
		case hasAdmin && cur == source:
			others, err := q.CountActiveAdminsExcept(ctx, userID)
			if err != nil {
				return fmt.Errorf("count admins: %w", err)
			}
			if others == 0 {
				return nil // never the last active admin
			}
			if _, err := q.DeleteUserRoleFromSource(ctx, gen.DeleteUserRoleFromSourceParams{UserID: userID, RoleID: AdminRoleID, Source: source}); err != nil {
				return fmt.Errorf("revoke admin: %w", err)
			}
			res.Admin = SSOAdminRevoked
		}
		return nil
	})
	if err != nil {
		return SSOSyncResult{}, fmt.Errorf("rbac: sso group sync: %w", err)
	}
	slices.Sort(res.Added)
	slices.Sort(res.Removed)
	return res, nil
}
