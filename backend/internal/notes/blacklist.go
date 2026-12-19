package notes

import (
	"context"
	"fmt"

	"github.com/vukilis/bedocu/internal/blacklist"
	"github.com/vukilis/bedocu/internal/db/gen"
)

// Content blacklist (v5.1.0, decided 2026-12-18): document create, save and
// backup import check the title and content against the admins' content
// rules (Options.Content). Reconcile doesn't.

// ContentChecker matches a note's title and content against the content
// rules (*blacklist.Service).
type ContentChecker interface {
	CheckContent(title, content string) (reject *blacklist.Match, flags []blacklist.Match)
}

// ContentBlockedError: a reject rule matched; the save was refused.
type ContentBlockedError struct {
	Title string // the title the save had
	Match blacklist.Match
}

func (e *ContentBlockedError) Error() string {
	return fmt.Sprintf("content blocked: matched %q", e.Match.Text)
}

// checkBlacklist runs the content rules: a reject is a *ContentBlockedError,
// else the flag rules that matched (saved with the note by recordFlags).
func (s *Service) checkBlacklist(title, content string) ([]blacklist.Match, error) {
	if s.opts.Content == nil {
		return nil, nil
	}
	reject, flags := s.opts.Content.CheckContent(title, content)
	if reject != nil {
		s.recordHits(*reject)
		return nil, &ContentBlockedError{Title: title, Match: *reject}
	}
	return flags, nil
}

// hitRecorder counts rule hits (*blacklist.Service; v6.0.0).
type hitRecorder interface{ RecordHit(ruleID int64) }

// recordHits counts a rejection or the new flags of a committed save as hits
// of their rules (queued, never waits on the database).
func (s *Service) recordHits(ms ...blacklist.Match) {
	h, ok := s.opts.Content.(hitRecorder)
	if !ok {
		return
	}
	for _, m := range ms {
		h.RecordHit(m.RuleID)
	}
}

// recordFlags stores the flags of a save in its transaction (see
// blacklist.RecordFlags) and answers the new ones.
func recordFlags(ctx context.Context, q gen.Querier, docID, userID int64, flags []blacklist.Match, now int64) ([]blacklist.Match, error) {
	if len(flags) == 0 {
		return nil, nil
	}
	return blacklist.RecordFlags(ctx, q, docID, userID, flags, now)
}
