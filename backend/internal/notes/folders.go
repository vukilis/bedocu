package notes

import (
	"context"
	"fmt"
	"strings"

	"github.com/vukilis/bedocu/internal/db/gen"
)

// RenameFolder renames the last segment of folder (a path as stored in
// documents.folder) in category catID to name, which is slugified like a
// folder segment. The folder's directory moves and every active document in
// it or below it follows (paths rewritten, version bumped). The depth stays
// the same, so relative attachment links need no rebasing. Archived documents
// keep their folder: a restore brings back the old one.
//
// It returns the new folder path and the number of documents moved. The
// folder must hold at least one active document (ErrNotFound otherwise); a
// target that already holds documents or exists on disk is ErrFolderTaken.
// The caller has checked write access to the category.
func (s *Service) RenameFolder(ctx context.Context, catID int64, folder, name string) (string, int64, error) {
	old, err := CleanFolder(folder)
	if err != nil {
		return "", 0, err
	}
	if old == "" {
		return "", 0, invalid("folder is required")
	}
	if strings.ContainsAny(name, `/\`) {
		return "", 0, invalid("folder name must not contain slashes")
	}
	seg, err := CleanFolder(name)
	if err != nil {
		return "", 0, err
	}
	if seg == "" {
		return "", 0, invalid("folder name is required")
	}
	parent := ""
	if i := strings.LastIndexByte(old, '/'); i >= 0 {
		parent = old[:i+1]
	}
	newFolder := parent + seg

	s.mu.Lock()
	defer s.mu.Unlock()

	cat, err := s.db.Read.GetCategory(ctx, catID)
	if err != nil {
		return "", 0, notFound(err)
	}
	n, err := s.db.Read.CountFolderDocuments(ctx, gen.CountFolderDocumentsParams{CategoryID: catID, Folder: old})
	if err != nil {
		return "", 0, fmt.Errorf("rename folder: %w", err)
	}
	if n == 0 {
		return "", 0, ErrNotFound
	}
	if newFolder == old {
		return old, 0, nil
	}
	taken, err := s.db.Read.CountFolderDocuments(ctx, gen.CountFolderDocumentsParams{CategoryID: catID, Folder: newFolder})
	if err != nil {
		return "", 0, fmt.Errorf("rename folder: %w", err)
	}
	oldRel, newRel := cat.Slug+"/"+old, cat.Slug+"/"+newFolder
	if taken == 0 {
		ex, err := s.store.Exists(newRel)
		if err != nil {
			return "", 0, fmt.Errorf("rename folder: %w", err)
		}
		if ex {
			taken = 1
		}
	}
	if taken > 0 {
		return "", 0, ErrFolderTaken
	}

	// The directory may be gone if every file in it is missing.
	ex, err := s.store.Exists(oldRel)
	if err != nil {
		return "", 0, fmt.Errorf("rename folder: %w", err)
	}
	if ex {
		if err := s.store.Rename(oldRel, newRel); err != nil {
			return "", 0, fmt.Errorf("rename folder dir: %w", err)
		}
	}
	var moved int64
	err = s.db.WithTx(ctx, func(q *gen.Queries) error {
		var err error
		moved, err = q.RenameFolder(ctx, gen.RenameFolderParams{
			NewFolder: newFolder, OldFolder: old, NewPrefix: newRel + "/", OldPrefix: oldRel + "/", CategoryID: catID,
		})
		if err != nil {
			return err
		}
		return retargetLinks(ctx, q, oldRel, newRel, true)
	})
	if err != nil {
		if ex {
			if uerr := s.store.Rename(newRel, oldRel); uerr != nil {
				s.logger.ErrorContext(ctx, "rename folder: undo move failed", "from", newRel, "to", oldRel, "err", uerr)
			}
		}
		return "", 0, fmt.Errorf("rename folder: %w", err)
	}
	s.relinkSources(ctx, newRel, true)
	return newFolder, moved, nil
}
