package notes

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/events"
)

// RenameFolder renames the last segment of folder (a path as stored in
// documents.folder) in collection collectionID to name, which is slugified like a
// folder segment. The folder's directory moves and every active document in
// it or below it follows (paths rewritten, version bumped). The depth stays
// the same, so relative attachment links need no rebasing. Archived documents
// keep their folder: a restore brings back the old one.
//
// It returns the new folder path and the number of documents moved. The
// folder must hold at least one active document (ErrNotFound otherwise); a
// target that already holds documents or exists on disk is ErrFolderTaken.
// The caller has checked write access to the collection's project.
func (s *Service) RenameFolder(ctx context.Context, collectionID int64, folder, name string) (string, int64, error) {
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

	coll, err := s.db.Read.GetCollection(ctx, collectionID)
	if err != nil {
		return "", 0, notFound(err)
	}
	proj, err := s.db.Read.GetProject(ctx, coll.ProjectID)
	if err != nil {
		return "", 0, notFound(err)
	}
	n, err := s.db.Read.CountFolderDocuments(ctx, gen.CountFolderDocumentsParams{CollectionID: &collectionID, Folder: old})
	if err != nil {
		return "", 0, fmt.Errorf("rename folder: %w", err)
	}
	if n == 0 {
		return "", 0, ErrNotFound
	}
	if newFolder == old {
		return old, 0, nil
	}
	taken, err := s.db.Read.CountFolderDocuments(ctx, gen.CountFolderDocumentsParams{CollectionID: &collectionID, Folder: newFolder})
	if err != nil {
		return "", 0, fmt.Errorf("rename folder: %w", err)
	}
	oldRel, err := DirRel(proj.Slug, JoinDir(coll.Slug, old))
	if err != nil {
		return "", 0, err
	}
	newRel, err := DirRel(proj.Slug, JoinDir(coll.Slug, newFolder))
	if err != nil {
		return "", 0, err
	}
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
	err = s.db.WithTx(ctx, func(q gen.Querier) error {
		var err error
		moved, err = q.RenameFolder(ctx, gen.RenameFolderParams{
			NewFolder: newFolder, OldFolder: old, NewPrefix: newRel + "/", OldPrefix: oldRel + "/", CollectionID: &collectionID,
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
	s.relinkSources(ctx, newRel, true, linkChange{
		Reason: LinkReasonRename, TargetType: "folder", Name: seg, From: oldRel, To: newRel,
	})
	s.publish(events.Event{
		Type: events.FolderRenamed, ActorID: actorID(ctx, 0), ProjectID: proj.ID, CollectionID: collectionID,
		Meta: map[string]any{"folder": old, "new_folder": newFolder, "documents": moved},
	})
	return newFolder, moved, nil
}

// LocationError is a refused folder move target (the folder itself or a
// folder inside it, too deep, the place it already is). It matches
// ErrInvalidLocation; Msg is safe to show to the user.
type LocationError struct{ Msg string }

func (e *LocationError) Error() string { return e.Msg }

// Is makes errors.Is(err, ErrInvalidLocation) hold.
func (e *LocationError) Is(target error) bool { return target == ErrInvalidLocation }

// FolderMove is the outcome of MoveFolder.
type FolderMove struct {
	Folder       string // the folder's path in the target collection
	CollectionID int64  // the target collection
	ProjectID    int64  // its project
	Moved        int64  // active documents moved
}

// folderNote is an active note of a folder that MoveFolder moves.
type folderNote struct {
	id               int64
	oldPath, newPath string
	fromDir, toDir   string // relative to the project (JoinDir)
	content          string // as read before the move; "" with missing
	missing          bool
	written          bool // the file was rewritten (undo writes content back)
}

// MoveFolder moves folder (a path in collection collectionID, raw input as
// in CleanFolder) with everything below it into collection
// targetCollectionID, as parent/<last segment of folder> (parent "" = the
// collection's root). The target may be in another project. The directory
// moves, every active document in it or below it follows (collection,
// folder and path rewritten, version bumped so a stale editor's save
// conflicts), relative attachment links are rebased to the new depth, and
// across projects the linked attachments are copied into the target
// project's _attachments/ (the originals stay, like MoveDocument). The
// notes' own links are rewritten for their new place and links into the
// folder follow. Archived documents keep their old folder (like
// RenameFolder). Emptied source directories are removed. All rows change in
// one transaction; on failure the files and directories are put back.
//
// Errors: *LocationError (ErrInvalidLocation) for an empty folder, a target
// in the folder itself, a resulting depth above MaxFolderDepth or the place
// it already is; ErrNotFound when the folder holds no active document;
// ErrFolderTaken when the target holds active documents or exists on disk;
// *LockedError when canChange (nil: no lock checks) refuses a note. The
// caller has checked write access to both projects.
func (s *Service) MoveFolder(ctx context.Context, uid, collectionID int64, folder string, targetCollectionID int64, parent string, canChange LockCheck) (FolderMove, error) {
	old, err := CleanFolder(folder)
	if err != nil {
		return FolderMove{}, err
	}
	if old == "" {
		return FolderMove{}, &LocationError{Msg: "folder is required"}
	}
	par, err := CleanFolder(parent)
	if err != nil {
		return FolderMove{}, err
	}
	newFolder := old[strings.LastIndexByte(old, '/')+1:]
	if par != "" {
		newFolder = par + "/" + newFolder
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	srcColl, err := s.db.Read.GetCollection(ctx, collectionID)
	if err != nil {
		return FolderMove{}, notFound(err)
	}
	src, err := s.db.Read.GetProject(ctx, srcColl.ProjectID)
	if err != nil {
		return FolderMove{}, notFound(err)
	}
	dstColl, err := s.db.Read.GetCollection(ctx, targetCollectionID)
	if err != nil {
		return FolderMove{}, notFound(err)
	}
	dst, err := s.db.Read.GetProject(ctx, dstColl.ProjectID)
	if err != nil {
		return FolderMove{}, notFound(err)
	}
	if dstColl.ID == srcColl.ID {
		if newFolder == old {
			return FolderMove{}, &LocationError{Msg: "the folder is already there"}
		}
		if par == old || strings.HasPrefix(par, old+"/") {
			return FolderMove{}, &LocationError{Msg: "a folder can't move into itself"}
		}
	}

	rows, err := s.db.Read.ListCollectionDocuments(ctx, &collectionID)
	if err != nil {
		return FolderMove{}, fmt.Errorf("move folder: %w", err)
	}
	oldRel, err := DirRel(src.Slug, JoinDir(srcColl.Slug, old))
	if err != nil {
		return FolderMove{}, err
	}
	newRel, err := DirRel(dst.Slug, JoinDir(dstColl.Slug, newFolder))
	if err != nil {
		return FolderMove{}, err
	}
	var moving []folderNote
	for _, r := range rows {
		if r.ArchivedAt != nil || (r.Folder != old && !strings.HasPrefix(r.Folder, old+"/")) {
			continue
		}
		nf := newFolder + strings.TrimPrefix(r.Folder, old)
		if strings.Count(nf, "/")+1 > MaxFolderDepth {
			return FolderMove{}, &LocationError{Msg: fmt.Sprintf("the folder would be nested deeper than %d levels", MaxFolderDepth)}
		}
		rest, ok := strings.CutPrefix(r.Path, oldRel+"/")
		if !ok {
			return FolderMove{}, fmt.Errorf("move folder: document %d is not under %s", r.ID, oldRel)
		}
		moving = append(moving, folderNote{
			id: r.ID, oldPath: r.Path, newPath: newRel + "/" + rest,
			fromDir: JoinDir(srcColl.Slug, r.Folder), toDir: JoinDir(dstColl.Slug, nf),
			missing: r.MissingAt != nil,
		})
	}
	if len(moving) == 0 {
		return FolderMove{}, ErrNotFound
	}
	if canChange != nil {
		for _, n := range moving {
			if l, ok := canChange(n.id); !ok {
				return FolderMove{}, &LockedError{DocumentID: n.id, Lock: l}
			}
		}
	}
	taken, err := s.db.Read.CountFolderDocuments(ctx, gen.CountFolderDocumentsParams{CollectionID: &dstColl.ID, Folder: newFolder})
	if err != nil {
		return FolderMove{}, fmt.Errorf("move folder: %w", err)
	}
	if taken == 0 {
		ex, err := s.store.Exists(newRel)
		if err != nil {
			return FolderMove{}, fmt.Errorf("move folder: %w", err)
		}
		if ex {
			taken = 1
		}
	}
	if taken > 0 {
		return FolderMove{}, ErrFolderTaken
	}

	// Read the notes and rebase their attachment links to the new depth;
	// across projects, collect the attachments they link to.
	crossProject := dst.ID != src.ID
	var linked []string
	linkedBy := map[string]int64{}
	for i := range moving {
		n := &moving[i]
		if n.missing {
			continue
		}
		b, err := s.store.Read(n.oldPath)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			n.missing = true
			continue
		case err != nil:
			return FolderMove{}, fmt.Errorf("move folder: %w", err)
		}
		n.content = string(b)
		if crossProject {
			_, names := RebaseAttachmentLinks(n.content, n.fromDir, n.toDir)
			for _, name := range names {
				if _, ok := linkedBy[name]; !ok {
					linkedBy[name] = n.id
					linked = append(linked, name)
				}
			}
		}
	}

	var present, created []string
	if crossProject && len(linked) > 0 {
		if present, created, err = s.copyLinkedAttachments(ctx, src, dst, linked); err != nil {
			return FolderMove{}, fmt.Errorf("move folder: %w", err)
		}
	}
	undoDirs, err := s.moveDirs(ctx, []dirMove{{oldRel, newRel}})
	if err != nil {
		s.removeFiles(ctx, created)
		return FolderMove{}, fmt.Errorf("move folder: %w", err)
	}

	var moved int64
	now := s.now().UnixMilli()
	err = s.db.WithTx(ctx, func(q gen.Querier) error {
		var err error
		moved, err = q.MoveFolderDocuments(ctx, gen.MoveFolderDocumentsParams{
			ProjectID: dst.ID, ToCollectionID: &dstColl.ID, NewFolder: newFolder, OldFolder: old,
			NewPrefix: newRel + "/", OldPrefix: oldRel + "/", CollectionID: &collectionID,
		})
		if err != nil {
			return err
		}
		for _, name := range present {
			docID := linkedBy[name]
			if err := q.CopyAttachmentToProject(ctx, gen.CopyAttachmentToProjectParams{
				ToProjectID: dst.ID, DocumentID: &docID, Now: now, FromProjectID: src.ID, StoredName: name,
			}); err != nil {
				return err
			}
		}
		if err := retargetLinks(ctx, q, oldRel, newRel, true); err != nil {
			return err
		}
		// The notes' own links: attachment links rebased to the new depth,
		// note links rewritten for the new directory.
		for i := range moving {
			n := &moving[i]
			if n.missing {
				continue
			}
			content, _ := RebaseAttachmentLinks(n.content, n.fromDir, n.toDir)
			content, err := rewriteNoteLinks(ctx, q, content, noteDir(n.oldPath), noteDir(n.newPath))
			if err != nil {
				return err
			}
			if content == n.content {
				continue
			}
			data := []byte(content)
			fi, err := s.store.WriteAtomic(n.newPath, data)
			if err != nil {
				return err
			}
			n.written = true
			if err := q.SetDocumentFileContent(ctx, gen.SetDocumentFileContentParams{
				ContentHash: hashContent(data), FileSize: fi.Size(), FileMtime: fi.ModTime().UnixNano(), ID: n.id,
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		for _, n := range moving {
			if !n.written {
				continue
			}
			if _, werr := s.store.WriteAtomic(n.newPath, []byte(n.content)); werr != nil {
				s.logger.ErrorContext(ctx, "move folder: restore file failed", "path", n.newPath, "err", werr)
			}
		}
		undoDirs()
		s.pruneEmptyFolders(ctx, newRel)
		s.removeFiles(ctx, created)
		return FolderMove{}, fmt.Errorf("move folder: %w", err)
	}
	s.pruneEmptyFolders(ctx, oldRel)
	s.relinkSources(ctx, newRel, true, linkChange{
		Actor: uid, Reason: LinkReasonMove, TargetType: "folder", Name: newFolder[strings.LastIndexByte(newFolder, '/')+1:], From: oldRel, To: newRel,
	})
	s.logger.DebugContext(ctx, "folder moved", "user_id", uid, "from", oldRel, "to", newRel, "documents", moved)
	s.publish(events.Event{
		Type: events.FolderMoved, ActorID: actorID(ctx, uid), ProjectID: dst.ID, CollectionID: dstColl.ID,
		PrevProjectID: src.ID, PrevCollectionID: srcColl.ID,
		Meta: map[string]any{
			"folder": old, "new_folder": newFolder, "documents": moved,
			"old_collection_id": srcColl.ID, "new_collection_id": dstColl.ID,
		},
	})
	return FolderMove{Folder: newFolder, CollectionID: dstColl.ID, ProjectID: dst.ID, Moved: moved}, nil
}
