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
