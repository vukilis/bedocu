package notes

import (
	"context"
	"fmt"

	"github.com/vukilis/bedocu/internal/db/gen"
)

// MaxRecent caps the recent changes list.
const MaxRecent = 50

// RecentDocuments lists the active notes of the projects userID can view
// (admin: all), newest updated_at first (v4.0.0 recent changes). projectID
// 0 means every visible project; the caller checks that a given project is
// visible.
func (s *Service) RecentDocuments(ctx context.Context, userID int64, admin bool, projectID int64, limit int) ([]gen.ListRecentDocumentsRow, error) {
	limit = max(1, min(limit, MaxRecent))
	var isAdmin int64
	if admin {
		isAdmin = 1
	}
	rows, err := s.db.Read.ListRecentDocuments(ctx, gen.ListRecentDocumentsParams{
		ProjectID: projectID, UserID: userID, IsAdmin: isAdmin, Lim: int64(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("list recent documents: %w", err)
	}
	return rows, nil
}

// DateField picks the timestamp the calendar and the ranged recent list
// work on (v7.0.0).
type DateField string

// Date fields.
const (
	FieldCreated DateField = "created" // documents.created_at
	FieldUpdated DateField = "updated" // documents.updated_at
	// FieldAny: created or last modified in the range; the list sorts by
	// updated_at when it is inside the range, else created_at (ActivityKey).
	FieldAny DateField = "any"
	// FieldModified: updated_at in the range and after created_at (changed
	// after it was created; the calendar's Modified filter).
	FieldModified DateField = "modified"
)

// RecentRange narrows the recent list to notes whose Field lies in
// [From, To), newest first. BeforeTS/BeforeID is the keyset cursor: the
// (timestamp, id) of the last row of the previous page; BeforeTS 0 = first
// page.
type RecentRange struct {
	Field    DateField
	From, To int64
	BeforeTS int64
	BeforeID int64
}

// RecentDocumentsInRange lists one page of the active notes of the projects
// userID can view (admin: all) whose r.Field is in r's range, newest first,
// at most limit rows (capped at MaxRecent). more reports whether another
// page follows (its cursor is the last row's timestamp and id).
func (s *Service) RecentDocumentsInRange(ctx context.Context, userID int64, admin bool, projectID int64, r RecentRange, limit int) (rows []gen.ListRecentDocumentsRow, more bool, err error) {
	limit = max(1, min(limit, MaxRecent))
	beforeTS, beforeID := r.To, int64(0)
	if r.BeforeTS != 0 {
		beforeTS, beforeID = r.BeforeTS, r.BeforeID
	}
	isAdmin := boolInt(admin)
	lim := int64(limit) + 1 // one extra row tells whether a next page exists
	switch r.Field {
	case FieldAny:
		got, qerr := s.db.Read.ListRecentDocumentsByActivity(ctx, gen.ListRecentDocumentsByActivityParams{
			ProjectID: projectID, UserID: userID, IsAdmin: isAdmin, FromTs: r.From, ToTs: r.To,
			BeforeTs: beforeTS, BeforeID: beforeID, Lim: lim,
		})
		err = qerr
		for _, g := range got {
			rows = append(rows, gen.ListRecentDocumentsRow{
				ID: g.ID, Type: g.Type, ProjectID: g.ProjectID, ProjectName: g.ProjectName,
				CollectionID: g.CollectionID, CollectionName: g.CollectionName, Folder: g.Folder, Dir: g.Dir,
				Slug: g.Slug, Title: g.Title, UpdatedAt: g.UpdatedAt, UpdatedBy: g.UpdatedBy,
				UpdatedByUsername: g.UpdatedByUsername, CreatedAt: g.CreatedAt, CreatedBy: g.CreatedBy,
				CreatedByUsername: g.CreatedByUsername,
			})
		}
	case FieldUpdated, FieldModified:
		got, qerr := s.db.Read.ListRecentDocumentsByUpdated(ctx, gen.ListRecentDocumentsByUpdatedParams{
			ProjectID: projectID, UserID: userID, IsAdmin: isAdmin, FromTs: r.From, ToTs: r.To,
			BeforeTs: beforeTS, BeforeID: beforeID, Lim: lim, EditedOnly: boolInt(r.Field == FieldModified),
		})
		err = qerr
		for _, g := range got {
			rows = append(rows, gen.ListRecentDocumentsRow(g))
		}
	default:
		got, qerr := s.db.Read.ListRecentDocumentsByCreated(ctx, gen.ListRecentDocumentsByCreatedParams{
			ProjectID: projectID, UserID: userID, IsAdmin: isAdmin, FromTs: r.From, ToTs: r.To,
			BeforeTs: beforeTS, BeforeID: beforeID, Lim: lim,
		})
		err = qerr
		for _, g := range got {
			rows = append(rows, gen.ListRecentDocumentsRow(g))
		}
	}
	if err != nil {
		return nil, false, fmt.Errorf("list recent documents in range: %w", err)
	}
	if len(rows) > limit {
		return rows[:limit], true, nil
	}
	return rows, false, nil
}

// DocumentTimes returns field's timestamps of the active notes of the
// projects userID can view (admin: all) in [from, to), in no particular
// order (v7.0.0 calendar counts; the caller buckets them into days).
func (s *Service) DocumentTimes(ctx context.Context, userID int64, admin bool, projectID int64, field DateField, from, to int64) ([]int64, error) {
	var ts []int64
	var err error
	if field == FieldUpdated {
		ts, err = s.db.Read.ListDocumentUpdatedTimes(ctx, gen.ListDocumentUpdatedTimesParams{
			ProjectID: projectID, UserID: userID, IsAdmin: boolInt(admin), FromTs: from, ToTs: to,
		})
	} else {
		ts, err = s.db.Read.ListDocumentCreatedTimes(ctx, gen.ListDocumentCreatedTimesParams{
			ProjectID: projectID, UserID: userID, IsAdmin: boolInt(admin), FromTs: from, ToTs: to,
		})
	}
	if err != nil {
		return nil, fmt.Errorf("list document times: %w", err)
	}
	return ts, nil
}

// ActivityKey is the sort key of a FieldAny row in a range ending at to:
// updated_at when it lies before to, else created_at.
func ActivityKey(createdAt, updatedAt, to int64) int64 {
	if updatedAt < to {
		return updatedAt
	}
	return createdAt
}

// DocumentActivity returns created_at and updated_at of the active notes of
// the projects userID can view (admin: all) created or last modified in
// [from, to) (v7.0.0 calendar counts for FieldAny; the caller buckets them).
func (s *Service) DocumentActivity(ctx context.Context, userID int64, admin bool, projectID int64, from, to int64) ([]gen.ListDocumentActivityTimesRow, error) {
	rows, err := s.db.Read.ListDocumentActivityTimes(ctx, gen.ListDocumentActivityTimesParams{
		ProjectID: projectID, UserID: userID, IsAdmin: boolInt(admin), FromTs: from, ToTs: to,
	})
	if err != nil {
		return nil, fmt.Errorf("list document activity: %w", err)
	}
	return rows, nil
}

// DocumentActivitySummary returns, for the active notes of the projects
// userID can view (admin: all) created or last modified in [from, to), the
// project and who created and last modified them (v7.0.0 calendar overview).
func (s *Service) DocumentActivitySummary(ctx context.Context, userID int64, admin bool, projectID int64, from, to int64) ([]gen.ListDocumentActivitySummaryRow, error) {
	rows, err := s.db.Read.ListDocumentActivitySummary(ctx, gen.ListDocumentActivitySummaryParams{
		ProjectID: projectID, UserID: userID, IsAdmin: boolInt(admin), FromTs: from, ToTs: to,
	})
	if err != nil {
		return nil, fmt.Errorf("list document activity summary: %w", err)
	}
	return rows, nil
}
