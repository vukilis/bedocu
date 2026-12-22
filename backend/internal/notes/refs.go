package notes

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/db/gen"
)

// Links between notes and @mentions (decided 2026-12-08, migration 00011).
//
// A note links to another note with a relative Markdown link to its file
// ("[Plan](../api/plan.md)"), so the files stay portable. The link is
// resolved against the linking note's directory to a notes/-relative path
// ("ideas/api/plan.md"), which document_links stores for backlinks.
//
// Links stay valid as notes move:
//   - a save rebases the note's own links when it moved to another folder or
//     project, and heals links to a path a note has left (document_paths),
//     so a stale editor's save repairs what it would otherwise break;
//   - a rename or move of a note, folder or project retargets the
//     document_links rows that point into it and rewrites the files of the
//     notes that link there (relinkSources). That rewrite is not an edit: no
//     version bump and no snapshot.
//
// "@username" mentions a user (outside code and link targets). A save
// compares the mentioned users with document_mentions: a newly mentioned
// user who can read the note gets a notification, and a mention removed
// before it was read takes its unread notification with it (so "@vu" typed
// on the way to "@vuk" and autosaved leaves nothing behind).

const (
	// maxMentions caps the distinct names one save resolves.
	maxMentions = 50
	// refsBatch is how many pending notes syncPendingRefs indexes per transaction.
	refsBatch = 256
)

// mentionRe finds "@name" not preceded by a character that makes it part of
// a word, an e-mail address or a path. Names follow users.ValidateUsername
// (letters, digits, '.', '_', '-'; at most 32 characters).
var mentionRe = regexp.MustCompile(`(?:^|[^\p{L}\p{N}_.@/\\-])@([\p{L}\p{N}_][\p{L}\p{N}._-]{1,31})`)

// codeSpanRe matches inline code spans (same-length backtick runs).
var codeSpanRe = regexp.MustCompile("(`+)[^`]*?(`+)")

// noteDir is the notes/-relative directory a note's links resolve from: the
// directory of its active path (an archived note resolves from where it
// lived, so its links survive a restore).
func noteDir(p string) string {
	return path.Dir(strings.TrimPrefix(p, ArchiveDir+"/"))
}

// noteTarget resolves a link target from a note in dir to the
// notes/-relative path of a note file, plus the "#fragment" or "?query" to
// keep. ok is false for anything that can't name a note: a URL, an absolute
// path, an attachment, a path outside the notes root.
func noteTarget(dir, target string) (abs, suffix string, ok bool) {
	t := target
	if i := strings.IndexAny(t, "?#"); i >= 0 {
		t, suffix = t[:i], t[i:]
	}
	if !strings.HasSuffix(t, fileExt) || strings.HasPrefix(t, "/") || strings.ContainsAny(t, `:\`) {
		return "", "", false
	}
	abs = path.Clean(path.Join(dir, t))
	segs := strings.Split(abs, "/")
	if len(segs) < 2 || len(segs) > MaxFolderDepth+3 { // project, collection, folders, file
		return "", "", false
	}
	last := len(segs) - 1
	rel, err := DocumentRel(segs[0], strings.Join(segs[1:last], "/"), strings.TrimSuffix(segs[last], fileExt))
	if err != nil || rel != abs {
		return "", "", false
	}
	return abs, suffix, true
}

// relLink is the relative link from a note in dir to the note file at p
// (both notes/-relative): "plan.md", "../api/plan.md", "../../other/x.md".
func relLink(dir, p string) string {
	from := strings.Split(dir, "/")
	to := strings.Split(p, "/")
	i := 0
	for i < len(from) && i < len(to)-1 && from[i] == to[i] {
		i++
	}
	return strings.Repeat("../", len(from)-i) + strings.Join(to[i:], "/")
}

// noteLinkTargets returns the distinct note paths content links to from dir.
func noteLinkTargets(content, dir string) []string {
	if !strings.Contains(content, fileExt) {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	mapLinkTargets(content, func(target string) (string, bool) {
		if abs, _, ok := noteTarget(dir, target); ok && !seen[abs] {
			seen[abs] = true
			out = append(out, abs)
		}
		return "", false
	})
	return out
}

// rewriteNoteLinks rebases the note links of content written for a note in
// fromDir to a note in toDir, and points links to a path some note has left
// at where that note lives now. Links to unknown paths keep pointing at the
// same path. q sees the state the links must match (the write transaction's
// or the committed one).
func rewriteNoteLinks(ctx context.Context, q gen.Querier, content, fromDir, toDir string) (string, error) {
	if !strings.Contains(content, fileExt) {
		return content, nil
	}
	var firstErr error
	current := map[string]string{}
	out := mapLinkTargets(content, func(target string) (string, bool) {
		abs, suffix, ok := noteTarget(fromDir, target)
		if !ok || firstErr != nil {
			return "", false
		}
		cur, seen := current[abs]
		if !seen {
			p, err := q.CurrentDocumentPath(ctx, abs)
			switch {
			case errors.Is(err, sql.ErrNoRows):
				p = abs
			case err != nil:
				firstErr = err
				return "", false
			}
			current[abs], cur = p, p
		}
		if cur == abs && fromDir == toDir {
			return "", false
		}
		return relLink(toDir, cur) + suffix, true
	})
	if firstErr != nil {
		return "", fmt.Errorf("rewrite note links: %w", firstErr)
	}
	return out, nil
}

// mentionNames returns the distinct "@name" candidates of content (lower
// case), skipping fenced code, inline code and link targets. A name that
// ends in '.', '-' or '_' ("@ana.") is followed by its trimmed form, since
// sentence punctuation is the likelier reading when no such user exists.
func mentionNames(content string) []string {
	if !strings.Contains(content, "@") {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	add := func(n string) {
		n = strings.ToLower(n)
		if n != "" && !seen[n] && len(out) < maxMentions {
			seen[n] = true
			out = append(out, n)
		}
	}
	var fence string
	forEachLine(content, func(line string, code bool) {
		if code || !strings.Contains(line, "@") {
			return
		}
		line = codeSpanRe.ReplaceAllLiteralString(line, " ")
		line = inlineLinkRe.ReplaceAllLiteralString(line, "](")
		if refDefRe.MatchString(line) {
			return
		}
		for _, m := range mentionRe.FindAllStringSubmatch(line, -1) {
			name := m[1]
			add(name)
			if trimmed := strings.TrimRight(name, ".-_"); trimmed != name && len([]rune(trimmed)) >= 2 {
				add(trimmed)
			}
		}
	}, &fence)
	return out
}

// mentionedUsers resolves the names of content to active users. Of a name
// and its trimmed form only the first that exists counts.
func mentionedUsers(ctx context.Context, q gen.Querier, content string) (map[int64]bool, error) {
	names := mentionNames(content)
	ids := make(map[int64]bool, len(names))
	matched := map[string]bool{}
	for _, n := range names {
		if matched[strings.TrimRight(n, ".-_")] {
			continue // the untrimmed form already matched a user
		}
		id, err := q.MentionableUserID(ctx, n)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("resolve mention %q: %w", n, err)
		}
		ids[id] = true
		matched[strings.TrimRight(n, ".-_")] = true
	}
	return ids, nil
}

// syncRefs replaces document docID's link rows, mentions and tags with those
// of content (the note lives in dir). With actor set, newly mentioned users
// other than the actor are notified; mentions that went away drop their
// unread notifications either way. notifyDefaultOn is 1 when the config
// default of notify_mention is in_app (a user's own preference wins). Call
// it in the transaction that writes the document row. It returns the users
// a mention notification was created for (sorted).
func syncRefs(ctx context.Context, q gen.Querier, docID int64, dir, content string, actor *int64, now, notifyDefaultOn int64) (notified []int64, err error) {
	if err := q.DeleteDocumentLinks(ctx, docID); err != nil {
		return nil, fmt.Errorf("sync links: %w", err)
	}
	for _, t := range noteLinkTargets(content, dir) {
		if err := q.InsertDocumentLink(ctx, gen.InsertDocumentLinkParams{SourceID: docID, TargetPath: t}); err != nil {
			return nil, fmt.Errorf("sync links: %w", err)
		}
	}
	want, err := mentionedUsers(ctx, q, content)
	if err != nil {
		return nil, err
	}
	have, err := q.ListDocumentMentions(ctx, docID)
	if err != nil {
		return nil, fmt.Errorf("sync mentions: %w", err)
	}
	for _, uid := range have {
		if want[uid] {
			delete(want, uid)
			continue
		}
		if err := q.DeleteDocumentMention(ctx, gen.DeleteDocumentMentionParams{DocumentID: docID, UserID: uid}); err != nil {
			return nil, fmt.Errorf("sync mentions: %w", err)
		}
		if err := q.DeleteUnreadMentionNotifications(ctx, gen.DeleteUnreadMentionNotificationsParams{UserID: uid, DocumentID: docID}); err != nil {
			return nil, fmt.Errorf("sync mentions: %w", err)
		}
	}
	for uid := range want {
		if err := q.InsertDocumentMention(ctx, gen.InsertDocumentMentionParams{DocumentID: docID, UserID: uid}); err != nil {
			return nil, fmt.Errorf("sync mentions: %w", err)
		}
		if actor == nil || uid == *actor {
			continue
		}
		n, err := q.CreateMentionNotification(ctx, gen.CreateMentionNotificationParams{
			ActorID: actor, Now: now, UserID: uid, DocumentID: docID, NotifyDefaultOn: notifyDefaultOn,
		})
		if err != nil {
			return nil, fmt.Errorf("notify mention: %w", err)
		}
		if n > 0 {
			notified = append(notified, uid)
		}
	}
	if err := syncTags(ctx, q, docID, content); err != nil {
		return nil, err
	}
	if err := q.DeletePendingRef(ctx, docID); err != nil {
		return nil, fmt.Errorf("sync refs: %w", err)
	}
	slices.Sort(notified)
	return notified, nil
}

// pathRange is the [lo, hi) range of document_links.target_path values that
// name the note at p (dir = false) or lie below directory p (dir = true).
func pathRange(p string, dir bool) (lo, hi string) {
	if dir {
		lo = strings.TrimSuffix(p, "/") + "/"
		return lo, lo[:len(lo)-1] + "0" // '0' follows '/'
	}
	return p, p + "\x01" // exactly p: no path holds a control character (Postgres text cannot hold NUL)
}

// retargetLinks points the link rows into from (a note path, or a directory
// with dir) at to, in the transaction that moves the notes there.
func retargetLinks(ctx context.Context, q gen.Querier, from, to string, dir bool) error {
	lo, hi := pathRange(from, dir)
	newPrefix := to
	if dir {
		newPrefix = strings.TrimSuffix(to, "/") + "/"
	}
	if err := q.RetargetLinks(ctx, gen.RetargetLinksParams{NewPrefix: newPrefix, Lo: lo, Hi: hi}); err != nil {
		return fmt.Errorf("retarget links: %w", err)
	}
	if err := q.DeleteLinksInRange(ctx, gen.DeleteLinksInRangeParams{Lo: lo, Hi: hi}); err != nil {
		return fmt.Errorf("retarget links: %w", err)
	}
	return nil
}

// relinkSources rewrites the files of the active notes that link to the note
// at p (or below directory p, with dir) so their relative links match where
// the moved notes live now. It runs after the move's transaction committed
// (retargetLinks already moved the rows) and is best effort: a note it can't
// rewrite keeps its old link, which the in-app link resolver still follows
// (document_paths) and its next save heals. Caller holds mu.
func (s *Service) relinkSources(ctx context.Context, p string, dir bool, ch linkChange) {
	lo, hi := pathRange(p, dir)
	actor := actorID(ctx, ch.Actor)
	rows, err := s.db.Read.ListLinkSources(ctx, gen.ListLinkSourcesParams{Lo: lo, Hi: hi})
	if err != nil {
		s.logger.ErrorContext(ctx, "relink: list linking notes", "path", p, "err", err)
		return
	}
	for _, r := range rows {
		changed, err := s.relinkOne(ctx, r)
		if err != nil {
			s.logger.WarnContext(ctx, "relink: rewrite links", "path", r.Path, "err", err)
		}
		if changed {
			s.logLinksRewrite(r.ID, actor, ch)
		}
	}
}

// relinkOne rewrites one linking note's file; changed reports whether the
// file on disk now holds rewritten links (also when only the stat update
// failed).
func (s *Service) relinkOne(ctx context.Context, r gen.ListLinkSourcesRow) (changed bool, err error) {
	b, err := s.store.Read(r.Path)
	if err != nil {
		return false, err
	}
	dir := noteDir(r.Path)
	content, err := rewriteNoteLinks(ctx, s.db.Read, string(b), dir, dir)
	if err != nil || content == string(b) {
		return false, err
	}
	data := []byte(content)
	fi, err := s.store.WriteAtomic(r.Path, data)
	if err != nil {
		return false, err
	}
	if err := s.db.Write.SetDocumentFileContent(ctx, gen.SetDocumentFileContentParams{
		ContentHash: hashContent(data), FileSize: fi.Size(), FileMtime: fi.ModTime().UnixNano(), ID: r.ID,
	}); err != nil {
		// Reconcile notices the new hash at the next start.
		return true, fmt.Errorf("update file stat: %w", err)
	}
	return true, nil
}

// Reasons of a links_rewrite audit entry.
const (
	LinkReasonRename = "rename"
	LinkReasonMove   = "move"
)

// ActionLinksRewrite is the audit action (area document, target the linking
// note) of a note whose links relinkSources rewrote (AGENTS.md v8.0.0).
const ActionLinksRewrite = "links_rewrite"

// linkChange describes the rename or move that made relinkSources rewrite
// links, for the audit entry of each rewritten note.
type linkChange struct {
	Actor      int64  // 0: the signed-in user of ctx, else unattributed
	Reason     string // LinkReasonRename | LinkReasonMove
	TargetType string // document | folder | collection | project
	Name       string // the renamed or moved item's name (now)
	From, To   string // its notes/-relative path before and after
}

// logLinksRewrite records that document id's links were rewritten by ch.
func (s *Service) logLinksRewrite(id, actor int64, ch linkChange) {
	if s.opts.Audit == nil {
		return
	}
	uid := actor
	if uid <= 0 {
		uid = audit.Anonymous
	}
	s.opts.Audit.Log(audit.Entry{
		UserID: uid, Category: audit.CatDocument, Action: ActionLinksRewrite,
		TargetType: "document", TargetID: audit.ID(id),
		Meta: map[string]any{
			"reason": ch.Reason, "target_type": ch.TargetType, "name": ch.Name, "from": ch.From, "to": ch.To,
		},
	})
}

// syncPendingRefs indexes the links, mentions and tags of the notes queued
// in document_refs_pending (every note on the first start after migrations
// 00011 and 00039), without notifying anyone. Returns how many it indexed. Caller holds mu.
func (s *Service) syncPendingRefs(ctx context.Context) (int, error) {
	n := 0
	for {
		rows, err := s.db.Write.ListPendingRefs(ctx, refsBatch)
		if err != nil {
			return n, fmt.Errorf("pending refs: %w", err)
		}
		if len(rows) == 0 {
			return n, nil
		}
		now := s.now().UnixMilli()
		err = s.db.WithTx(ctx, func(q gen.Querier) error {
			for _, r := range rows {
				var content string
				if r.MissingAt == nil {
					b, err := s.store.Read(r.Path)
					if err != nil {
						s.logger.WarnContext(ctx, "pending refs: read", "path", r.Path, "err", err)
					} else {
						content = string(b)
					}
				}
				if _, err := syncRefs(ctx, q, r.DocumentID, noteDir(r.Path), content, nil, now, 1); err != nil {
					return err
				}
				n++
			}
			return nil
		})
		if err != nil {
			return n, fmt.Errorf("pending refs: %w", err)
		}
	}
}

// maxBacklinks caps the backlinks list of one note.
const maxBacklinks = 200

// Backlinks lists the active notes that link to document id, in projects
// the user can read (isAdmin: all), sorted by title.
func (s *Service) Backlinks(ctx context.Context, id, userID int64, isAdmin bool) ([]gen.ListBacklinksRow, error) {
	rows, err := s.db.Read.ListBacklinks(ctx, gen.ListBacklinksParams{
		DocumentID: id, UserID: userID, IsAdmin: boolInt(isAdmin), Lim: maxBacklinks,
	})
	if err != nil {
		return nil, fmt.Errorf("backlinks: %w", err)
	}
	return rows, nil
}

// maxReaders caps the @mention autocomplete list.
const maxReaders = 500

// ProjectReaders lists the active users who can read in project id (the
// users a note there can usefully mention): at collection *at (0 = the
// project root), or at any location when at is nil.
func (s *Service) ProjectReaders(ctx context.Context, id int64, at *int64) ([]gen.ListProjectReadersRow, error) {
	arg := gen.ListProjectReadersParams{ProjectID: id, Lim: maxReaders}
	if at != nil {
		arg.AtLocation, arg.CollectionID = 1, *at
	}
	rows, err := s.db.Read.ListProjectReaders(ctx, arg)
	if err != nil {
		return nil, fmt.Errorf("project readers: %w", err)
	}
	return rows, nil
}
