package notes

import (
	"context"
	"errors"
	"fmt"
	"io/fs"

	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/events"
	"github.com/vukilis/bedocu/internal/locks"
)

// Collections (v2.0.0 hierarchy, migration 00016): rows inside a project,
// each the directory notes/<project>/<collection>/ (and its mirror under
// notes/.archive/). Folders live inside them. Anyone with write access to
// the project may manage them; the caller checks that (rbac).

// MaxCollectionNameLen is the longest collection name, in runes.
const MaxCollectionNameLen = 100

var (
	// ErrCollectionNameTaken: the project already has a collection with this
	// name (case-insensitive).
	ErrCollectionNameTaken = errors.New("collection name taken")
	// ErrCollectionNotEmpty: the collection still holds notes (archived ones
	// included) or files bedocu does not track.
	ErrCollectionNotEmpty = errors.New("collection not empty")
)

// LockedError is returned by MoveCollection when another editor holds the
// edit lock of an active note in the collection.
type LockedError struct {
	DocumentID int64
	Lock       locks.Lock
}

func (e *LockedError) Error() string {
	return fmt.Sprintf("document %d is being edited by %s", e.DocumentID, e.Lock.Username)
}

// LockCheck reports whether the caller may change document docID, and
// otherwise the lock that blocks it: (*locks.Manager).Check with the
// caller's locks.Owner bound.
type LockCheck func(docID int64) (locks.Lock, bool)

func cleanCollectionName(s string) (string, error) {
	s, err := cleanName(s, MaxCollectionNameLen, "name")
	if err == nil && s == "" {
		err = invalid("name is required")
	}
	return s, err
}

// allocCollectionSlug returns the first free collection slug base, base-2,
// ... in project proj. keep, if non-empty, is the collection's current slug
// there and is returned when it comes up. A slug is free when no collection
// of the project uses it, no note path lies below it, and neither
// notes/<project>/<slug> nor its archive mirror exists. Caller holds mu.
func (s *Service) allocCollectionSlug(ctx context.Context, proj gen.Project, base, keep string) (string, error) {
	for n := 1; n < maxSuffix; n++ {
		cand := withSuffix(base, n)
		if cand == keep {
			return cand, nil
		}
		taken, err := s.db.Read.CollectionSlugTaken(ctx, gen.CollectionSlugTakenParams{ProjectID: proj.ID, Slug: cand})
		if err != nil {
			return "", fmt.Errorf("collection slug taken: %w", err)
		}
		if taken {
			continue
		}
		rel, err := DirRel(proj.Slug, cand)
		if err != nil {
			return "", err
		}
		free := true
		for _, dir := range []string{rel, ArchiveDir + "/" + rel} {
			lo, hi := pathRange(dir, true)
			taken, err := s.db.Read.CollectionPathPrefixTaken(ctx, gen.CollectionPathPrefixTakenParams{Prefix: lo, PrefixEnd: hi})
			if err != nil {
				return "", fmt.Errorf("collection slug taken: %w", err)
			}
			ex, err := s.store.Exists(dir)
			if err != nil {
				return "", err
			}
			if taken || ex {
				free = false
				break
			}
		}
		if free {
			return cand, nil
		}
	}
	return "", fmt.Errorf("no free collection slug for %q", base)
}

// ListCollections returns the collections of project projectID in display
// order (position, then name).
func (s *Service) ListCollections(ctx context.Context, projectID int64) ([]gen.Collection, error) {
	cs, err := s.db.Read.ListProjectCollections(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("list collections: %w", err)
	}
	return cs, nil
}

// CreateCollection creates a collection named name in project projectID,
// after the project's last one, and its directory. The slug comes from the
// name and gets a silent suffix if taken. The caller has checked write
// access to the project.
func (s *Service) CreateCollection(ctx context.Context, uid, projectID int64, name string) (gen.Collection, error) {
	name, err := cleanCollectionName(name)
	if err != nil {
		return gen.Collection{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	proj, err := s.db.Read.GetProject(ctx, projectID)
	if err != nil {
		return gen.Collection{}, notFound(err)
	}
	c, err := s.insertCollection(ctx, proj, newCollection{name: name})
	if err != nil {
		return gen.Collection{}, err
	}
	s.logger.DebugContext(ctx, "collection created", "user_id", uid, "collection_id", c.ID, "slug", c.Slug)
	s.publishCollection(events.CollectionCreated, actorID(ctx, uid), c, nil)
	return c, nil
}

// newCollection is a collection row for insertCollection to add.
type newCollection struct {
	// name is the cleaned name. A name the project already has is
	// ErrCollectionNameTaken, or with dedup gets " (2)", " (3)", ...
	name  string
	dedup bool
	// slug is the fixed directory slug of a collection whose directory
	// already exists or is about to be written (reconcile, import; the
	// caller made sure no collection of the project uses it). Empty: a free
	// slug is allocated from name and the directory is created.
	slug string
}

// insertCollection adds collection nc to project proj, after its last one.
// It is the one place collection rows are created (CreateCollection,
// reconcile's adoptCollection, the backup import). Caller holds mu.
func (s *Service) insertCollection(ctx context.Context, proj gen.Project, nc newCollection) (gen.Collection, error) {
	name := ""
	for n := 1; n < maxSuffix && name == ""; n++ {
		cand := suffixName(nc.name, n, MaxCollectionNameLen)
		taken, err := s.db.Read.CollectionNameTaken(ctx, gen.CollectionNameTakenParams{ProjectID: proj.ID, Name: cand})
		if err != nil {
			return gen.Collection{}, fmt.Errorf("create collection: %w", err)
		}
		switch {
		case !taken:
			name = cand
		case !nc.dedup:
			return gen.Collection{}, ErrCollectionNameTaken
		}
	}
	if name == "" {
		return gen.Collection{}, invalid("no free name for collection %q", nc.name)
	}
	slug, mkdir := nc.slug, nc.slug == ""
	if mkdir {
		var err error
		if slug, err = s.allocCollectionSlug(ctx, proj, Slugify(name, "collection"), ""); err != nil {
			return gen.Collection{}, fmt.Errorf("create collection: %w", err)
		}
	}
	pos, err := s.db.Read.NextCollectionPosition(ctx, proj.ID)
	if err != nil {
		return gen.Collection{}, fmt.Errorf("create collection: %w", err)
	}
	rel, err := DirRel(proj.Slug, slug)
	if err != nil {
		return gen.Collection{}, err
	}
	if mkdir {
		if err := s.store.MkdirAll(rel); err != nil {
			return gen.Collection{}, fmt.Errorf("create collection dir: %w", err)
		}
	}
	c, err := s.db.Write.CreateCollection(ctx, gen.CreateCollectionParams{
		ProjectID: proj.ID, Name: name, Slug: slug, Position: pos, Now: s.now().UnixMilli(),
	})
	if err != nil {
		if mkdir {
			_ = s.store.Remove(rel)
		}
		return gen.Collection{}, fmt.Errorf("create collection %q: %w", slug, err)
	}
	return c, nil
}

// dirMove is one directory rename of a collection operation, for undo.
type dirMove struct{ from, to string }

// moveDirs renames each existing from to its to and returns an undo func
// that moves them back. On error the done moves are already undone. Caller
// holds mu.
func (s *Service) moveDirs(ctx context.Context, moves []dirMove) (undo func(), err error) {
	var done []dirMove
	undo = func() {
		for i := len(done) - 1; i >= 0; i-- {
			if err := s.store.Rename(done[i].to, done[i].from); err != nil {
				s.logger.ErrorContext(ctx, "collection: undo move failed", "from", done[i].to, "to", done[i].from, "err", err)
			}
		}
	}
	for _, m := range moves {
		ex, err := s.store.Exists(m.from)
		if err == nil && ex {
			err = s.store.Rename(m.from, m.to)
		}
		if err != nil {
			undo()
			return nil, fmt.Errorf("move collection dir: %w", err)
		}
		if ex {
			done = append(done, m)
		}
	}
	return undo, nil
}

// RenameCollection renames collection id. If the slug changes, its
// directory (and its archive mirror) move, the paths of its notes (active
// and archived) are rewritten, and links into it follow (retargetLinks,
// relinkSources). The old paths of active notes stay resolvable
// (document_paths). Versions are not bumped: a stale editor's save writes to
// the new path anyway. The caller has checked write access to the project.
func (s *Service) RenameCollection(ctx context.Context, uid, id int64, name string) (gen.Collection, error) {
	name, err := cleanCollectionName(name)
	if err != nil {
		return gen.Collection{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	c, err := s.db.Read.GetCollection(ctx, id)
	if err != nil {
		return gen.Collection{}, notFound(err)
	}
	proj, err := s.db.Read.GetProject(ctx, c.ProjectID)
	if err != nil {
		return gen.Collection{}, notFound(err)
	}
	taken, err := s.db.Read.CollectionNameTaken(ctx, gen.CollectionNameTakenParams{ProjectID: c.ProjectID, Name: name, ExcludeID: id})
	if err != nil {
		return gen.Collection{}, fmt.Errorf("rename collection: %w", err)
	}
	if taken {
		return gen.Collection{}, ErrCollectionNameTaken
	}
	now := s.now().UnixMilli()
	base := Slugify(name, "collection")
	if slugMatches(c.Slug, base) {
		if err := s.db.Write.RenameCollection(ctx, gen.RenameCollectionParams{Name: name, Slug: c.Slug, Now: now, ID: id}); err != nil {
			return gen.Collection{}, fmt.Errorf("rename collection: %w", err)
		}
		c.Name, c.UpdatedAt = name, now
		s.publishCollection(events.CollectionUpdated, actorID(ctx, uid), c, []string{"name"})
		return c, nil
	}

	newSlug, err := s.allocCollectionSlug(ctx, proj, base, "")
	if err != nil {
		return gen.Collection{}, fmt.Errorf("rename collection: %w", err)
	}
	oldRel, err := DirRel(proj.Slug, c.Slug)
	if err != nil {
		return gen.Collection{}, err
	}
	newRel, err := DirRel(proj.Slug, newSlug)
	if err != nil {
		return gen.Collection{}, err
	}
	undo, err := s.moveDirs(ctx, []dirMove{{oldRel, newRel}, {ArchiveDir + "/" + oldRel, ArchiveDir + "/" + newRel}})
	if err != nil {
		return gen.Collection{}, fmt.Errorf("rename collection: %w", err)
	}
	err = s.db.WithTx(ctx, func(q gen.Querier) error {
		if err := q.RenameCollection(ctx, gen.RenameCollectionParams{Name: name, Slug: newSlug, Now: now, ID: id}); err != nil {
			return err
		}
		for _, pre := range [][2]string{{oldRel, newRel}, {ArchiveDir + "/" + oldRel, ArchiveDir + "/" + newRel}} {
			if err := q.ReplaceCollectionPathPrefix(ctx, gen.ReplaceCollectionPathPrefixParams{
				NewPrefix: pre[1] + "/", OldPrefix: pre[0] + "/", CollectionID: &id,
			}); err != nil {
				return err
			}
		}
		return retargetLinks(ctx, q, oldRel, newRel, true)
	})
	if err != nil {
		undo()
		return gen.Collection{}, fmt.Errorf("rename collection: %w", err)
	}
	s.relinkSources(ctx, newRel, true, linkChange{
		Actor: uid, Reason: LinkReasonRename, TargetType: "collection", Name: name, From: oldRel, To: newRel,
	})
	s.logger.DebugContext(ctx, "collection renamed", "user_id", uid, "collection_id", id, "from", c.Slug, "to", newSlug)
	c.Name, c.Slug, c.UpdatedAt = name, newSlug, now
	s.publishCollection(events.CollectionUpdated, actorID(ctx, uid), c, []string{"name"})
	return c, nil
}

// movedNote is a note of a collection that moves to another project.
type movedNote struct {
	id      int64
	folder  string
	content string // as read before the move; "" with missing
	missing bool
	newPath string // set in the transaction
	written bool   // the file was rewritten (undo writes content back)
}

// MoveCollection moves collection id, with every note in it (active and
// archived), to project targetProjectID, as the project's last collection.
// Its directories move (the slug gets a silent suffix if taken there), the
// attachments its notes link to are copied into the target project's
// _attachments/ (the originals stay, like MoveDocument), the notes' own links
// are rewritten for their new place and links into the collection follow.
// Active notes get a version bump, so an open editor's save conflicts.
//
// canChange is asked for every active note before anything changes (nil:
// no lock checks); a refusal is a *LockedError. A name the target project
// already has is ErrCollectionNameTaken. Moving to the collection's own
// project changes nothing. The caller has checked write access to both
// projects.
func (s *Service) MoveCollection(ctx context.Context, uid, id, targetProjectID int64, canChange LockCheck) (gen.Collection, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	c, err := s.db.Read.GetCollection(ctx, id)
	if err != nil {
		return gen.Collection{}, notFound(err)
	}
	src, err := s.db.Read.GetProject(ctx, c.ProjectID)
	if err != nil {
		return gen.Collection{}, notFound(err)
	}
	dst, err := s.db.Read.GetProject(ctx, targetProjectID)
	if err != nil {
		return gen.Collection{}, notFound(err)
	}
	if dst.ID == src.ID {
		return c, nil
	}
	taken, err := s.db.Read.CollectionNameTaken(ctx, gen.CollectionNameTakenParams{ProjectID: dst.ID, Name: c.Name})
	if err != nil {
		return gen.Collection{}, fmt.Errorf("move collection: %w", err)
	}
	if taken {
		return gen.Collection{}, ErrCollectionNameTaken
	}
	rows, err := s.db.Read.ListCollectionDocuments(ctx, &id)
	if err != nil {
		return gen.Collection{}, fmt.Errorf("move collection: %w", err)
	}
	if canChange != nil {
		for _, r := range rows {
			if r.ArchivedAt != nil {
				continue
			}
			if l, ok := canChange(r.ID); !ok {
				return gen.Collection{}, &LockedError{DocumentID: r.ID, Lock: l}
			}
		}
	}

	// Read the notes and find the attachments they link to (the dir inside
	// the project keeps its depth, so the links themselves stay).
	notes := make([]movedNote, 0, len(rows))
	var linked []string
	linkedBy := map[string]int64{}
	for _, r := range rows {
		n := movedNote{id: r.ID, folder: r.Folder, missing: r.MissingAt != nil}
		if !n.missing {
			b, err := s.store.Read(r.Path)
			switch {
			case errors.Is(err, fs.ErrNotExist):
				n.missing = true
			case err != nil:
				return gen.Collection{}, fmt.Errorf("move collection: %w", err)
			default:
				n.content = string(b)
			}
		}
		if !n.missing {
			dir := JoinDir(c.Slug, n.folder)
			_, names := RebaseAttachmentLinks(n.content, dir, dir)
			for _, name := range names {
				if _, ok := linkedBy[name]; !ok {
					linkedBy[name] = n.id
					linked = append(linked, name)
				}
			}
		}
		notes = append(notes, n)
	}

	newSlug, err := s.allocCollectionSlug(ctx, dst, c.Slug, "")
	if err != nil {
		return gen.Collection{}, fmt.Errorf("move collection: %w", err)
	}
	pos, err := s.db.Read.NextCollectionPosition(ctx, dst.ID)
	if err != nil {
		return gen.Collection{}, fmt.Errorf("move collection: %w", err)
	}
	oldRel, err := DirRel(src.Slug, c.Slug)
	if err != nil {
		return gen.Collection{}, err
	}
	newRel, err := DirRel(dst.Slug, newSlug)
	if err != nil {
		return gen.Collection{}, err
	}

	present, created, err := s.copyLinkedAttachments(ctx, src, dst, linked)
	if err != nil {
		return gen.Collection{}, fmt.Errorf("move collection: %w", err)
	}
	undoDirs, err := s.moveDirs(ctx, []dirMove{{oldRel, newRel}, {ArchiveDir + "/" + oldRel, ArchiveDir + "/" + newRel}})
	if err != nil {
		s.removeFiles(ctx, created)
		return gen.Collection{}, fmt.Errorf("move collection: %w", err)
	}

	now := s.now().UnixMilli()
	err = s.db.WithTx(ctx, func(q gen.Querier) error {
		// The collection first: the location trigger checks each note
		// against its collection's project.
		if err := q.MoveCollection(ctx, gen.MoveCollectionParams{
			ProjectID: dst.ID, Slug: newSlug, Position: pos, Now: now, ID: id,
		}); err != nil {
			return err
		}
		// Overrides and user/group entries only count through the old
		// project's bindings and entries.
		if err := q.DeleteCollectionPermissions(ctx, id); err != nil {
			return err
		}
		if err := q.DeleteCollectionACL(ctx, id); err != nil {
			return err
		}
		for _, pre := range [][2]string{{oldRel, newRel}, {ArchiveDir + "/" + oldRel, ArchiveDir + "/" + newRel}} {
			if err := q.MoveCollectionDocuments(ctx, gen.MoveCollectionDocumentsParams{
				ProjectID: dst.ID, NewPrefix: pre[1] + "/", OldPrefix: pre[0] + "/", CollectionID: &id,
			}); err != nil {
				return err
			}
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
		// The notes' own links: relative to the old place, they would now
		// resolve into the target project.
		for i := range notes {
			n := &notes[i]
			if n.missing {
				continue
			}
			row, err := q.GetDocument(ctx, n.id)
			if err != nil {
				return err
			}
			n.newPath = row.Path
			fromDir, err := DirRel(src.Slug, JoinDir(c.Slug, n.folder))
			if err != nil {
				return err
			}
			toDir, err := DirRel(dst.Slug, JoinDir(newSlug, n.folder))
			if err != nil {
				return err
			}
			content, err := rewriteNoteLinks(ctx, q, n.content, fromDir, toDir)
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
		for _, n := range notes {
			if !n.written {
				continue
			}
			if _, werr := s.store.WriteAtomic(n.newPath, []byte(n.content)); werr != nil {
				s.logger.ErrorContext(ctx, "move collection: restore file failed", "path", n.newPath, "err", werr)
			}
		}
		undoDirs()
		s.removeFiles(ctx, created)
		return gen.Collection{}, fmt.Errorf("move collection: %w", err)
	}
	s.relinkSources(ctx, newRel, true, linkChange{
		Actor: uid, Reason: LinkReasonMove, TargetType: "collection", Name: c.Name, From: oldRel, To: newRel,
	})
	s.logger.DebugContext(ctx, "collection moved", "user_id", uid, "collection_id", id, "from", oldRel, "to", newRel)
	c.ProjectID, c.Slug, c.Position, c.UpdatedAt = dst.ID, newSlug, pos, now
	s.publish(events.Event{
		Type: events.CollectionMoved, ActorID: actorID(ctx, uid), ProjectID: dst.ID, CollectionID: id,
		PrevProjectID: src.ID, Meta: map[string]any{"name": c.Name},
	})
	return c, nil
}

// DeleteCollection deletes collection id when no note (active or archived)
// is in it (else ErrCollectionNotEmpty), with its empty directories. Files
// bedocu does not track keep it (ErrCollectionNotEmpty). The caller has
// checked write access to the project.
func (s *Service) DeleteCollection(ctx context.Context, uid, id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	c, err := s.db.Read.GetCollection(ctx, id)
	if err != nil {
		return notFound(err)
	}
	proj, err := s.db.Read.GetProject(ctx, c.ProjectID)
	if err != nil {
		return notFound(err)
	}
	n, err := s.db.Read.CountCollectionDocuments(ctx, &id)
	if err != nil {
		return fmt.Errorf("delete collection: %w", err)
	}
	if n > 0 {
		return ErrCollectionNotEmpty
	}
	rel, err := DirRel(proj.Slug, c.Slug)
	if err != nil {
		return err
	}
	arch := ArchiveDir + "/" + rel
	s.removeEmptyDirs(rel, 1)
	if err := s.store.Remove(rel); err != nil {
		if isNotEmpty(err) {
			return ErrCollectionNotEmpty
		}
		return fmt.Errorf("delete collection dir: %w", err)
	}
	s.removeEmptyDirs(arch, 1)
	if err := s.store.Remove(arch); err != nil {
		// Untracked files under the archive mirror stay; the row can go.
		s.logger.WarnContext(ctx, "delete collection: archive dir", "dir", arch, "err", err)
	}
	if err := s.db.Write.DeleteCollection(ctx, id); err != nil {
		_ = s.store.MkdirAll(rel)
		return fmt.Errorf("delete collection: %w", err)
	}
	s.logger.DebugContext(ctx, "collection deleted", "user_id", uid, "collection_id", id, "slug", c.Slug)
	s.publishCollection(events.CollectionDeleted, actorID(ctx, uid), c, nil)
	return nil
}

// SetCollectionAppearance sets a collection's icon and color (validated by
// the caller; empty = default) and returns the updated row.
func (s *Service) SetCollectionAppearance(ctx context.Context, id int64, icon, color string) (gen.Collection, error) {
	if err := s.db.Write.SetCollectionAppearance(ctx, gen.SetCollectionAppearanceParams{
		Icon: icon, Color: color, Now: s.now().UnixMilli(), ID: id,
	}); err != nil {
		return gen.Collection{}, fmt.Errorf("set collection appearance: %w", err)
	}
	c, err := s.db.Write.GetCollection(ctx, id)
	if err != nil {
		return gen.Collection{}, notFound(err)
	}
	s.publishCollection(events.CollectionUpdated, actorID(ctx, 0), c, []string{"icon", "color"})
	return c, nil
}

// publishCollection announces a committed change of collection c.
func (s *Service) publishCollection(typ events.Type, actor int64, c gen.Collection, fields []string) {
	s.publish(events.Event{
		Type: typ, ActorID: actor, ProjectID: c.ProjectID, CollectionID: c.ID,
		Fields: fields, Meta: map[string]any{"name": c.Name},
	})
}
