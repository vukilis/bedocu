package blacklist

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"

	"github.com/vukilis/bedocu/internal/db/gen"
)

// Admin tools (v6.0.0): try a pattern without saving it, and move rules
// between instances as JSON.

// Test matches input against a rule of kind with pattern (validated like a
// saved rule; errors are *InvalidError). text is what matched: the matched
// part for content and regex rules, else the input itself.
func Test(kind, pattern string, isRegex bool, input string) (match bool, text string, err error) {
	r, err := normalize(Rule{Kind: kind, Pattern: pattern, IsRegex: isRegex})
	if err != nil {
		return false, "", err
	}
	c, err := compile(r)
	if err != nil {
		return false, "", err
	}
	input = strings.TrimSpace(input)
	switch r.Kind {
	case KindIP:
		a, err := netip.ParseAddr(input)
		if err != nil {
			return false, "", invalid("%q is not an IP address", input)
		}
		if c.prefix.Contains(a.Unmap().WithZone("")) {
			return true, input, nil
		}
		return false, "", nil
	case KindContent:
		text, ok := find(c.re, input)
		return ok, text, nil
	case KindEmail:
		if c.matchEmail(input) {
			return true, matched(&c, input), nil
		}
	case KindUsername:
		if c.matchText(input) {
			return true, matched(&c, input), nil
		}
	}
	return false, "", nil
}

func matched(c *compiled, input string) string {
	if c.re != nil {
		if t, ok := find(c.re, input); ok {
			return t
		}
	}
	return Truncate(input)
}

// ExportVersion is the version of the export format.
const ExportVersion = 1

// MaxImportRules caps one import.
const MaxImportRules = 1000

// ImportIssue is a rule an import skipped as invalid.
type ImportIssue struct {
	Index   int    `json:"index"` // position in rules, from 0
	Pattern string `json:"pattern"`
	Error   string `json:"error"`
}

// ImportResult is what Import did.
type ImportResult struct {
	Created int           `json:"created"`
	Skipped int           `json:"skipped"` // an identical kind + pattern + is_regex exists
	Issues  []ImportIssue `json:"issues"`
}

// Import creates the rules in (by admin by, 0 = none) in one transaction,
// skipping those whose kind, pattern (trimmed) and is_regex an existing or
// earlier rule has, and reporting the invalid ones as issues.
func (s *Service) Import(ctx context.Context, in []Input, by int64) (ImportResult, error) {
	res := ImportResult{Issues: []ImportIssue{}}
	if len(in) > MaxImportRules {
		return res, invalid("at most %d rules per import", MaxImportRules)
	}
	existing, err := s.List(ctx)
	if err != nil {
		return res, err
	}
	type key struct {
		kind, pattern string
		regex         bool
	}
	seen := make(map[key]bool, len(existing)+len(in))
	for _, r := range existing {
		seen[key{r.Kind, r.Pattern, r.IsRegex}] = true
	}
	var add []Rule
	for i, x := range in {
		r, err := normalize(Rule{Kind: x.Kind, Pattern: x.Pattern, IsRegex: x.IsRegex, Action: x.Action, Note: x.Note})
		if err != nil {
			var inv *InvalidError
			if !errors.As(err, &inv) {
				return res, err
			}
			res.Issues = append(res.Issues, ImportIssue{Index: i, Pattern: Truncate(x.Pattern), Error: inv.Msg})
			continue
		}
		k := key{r.Kind, r.Pattern, r.IsRegex}
		if seen[k] {
			res.Skipped++
			continue
		}
		seen[k] = true
		add = append(add, r)
	}
	if len(add) == 0 {
		return res, nil
	}
	var createdBy *int64
	if by > 0 {
		createdBy = &by
	}
	now := s.now().UnixMilli()
	err = s.db.WithTx(ctx, func(q gen.Querier) error {
		for _, r := range add {
			if _, err := q.CreateBlacklistRule(ctx, gen.CreateBlacklistRuleParams{
				Kind: r.Kind, Pattern: r.Pattern, IsRegex: r.IsRegex, Action: r.Action, Note: r.Note,
				CreatedBy: createdBy, Now: now,
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return res, fmt.Errorf("blacklist: import: %w", err)
	}
	res.Created = len(add)
	return res, s.Reload(ctx)
}
