// Package blacklist holds the admins' sign-up and content rules (v5.1.0,
// decided 2026-12-18, migration SQLite 00034, Postgres/MariaDB 00014).
//
// Sign-up rules (kinds email, username, ip; action block) stop a
// self-service sign-up; content rules (kind content; action reject or flag)
// are checked on document create and save. Rules live in blacklist_rules and
// are cached in memory, compiled, and reloaded after every change (one
// process). Plain patterns: email = an exact address, or a domain when it has
// no "@" or starts with "@" (subdomains included); username = exact; ip = an
// address or CIDR; content = a substring. Every text comparison ignores case;
// regexes are Go RE2 compiled with (?i).
package blacklist

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
)

// Rule kinds.
const (
	KindEmail    = "email"
	KindUsername = "username"
	KindIP       = "ip"
	KindContent  = "content"
)

// Rule actions.
const (
	ActionBlock  = "block"  // sign-up kinds
	ActionReject = "reject" // content: the save is refused
	ActionFlag   = "flag"   // content: the save goes through and admins are told
)

// Limits.
const (
	MaxPatternLen = 512 // runes
	MaxNoteLen    = 280 // runes
	MaxMatchLen   = 64  // runes of matched text kept in a flag, an error or the log
)

// Errors.
var (
	ErrNotFound = errors.New("blacklist: not found")
)

// InvalidError is a rule the admin must fix. Pattern marks a pattern that
// doesn't parse (an invalid regex, IP or address): 400 invalid_pattern.
type InvalidError struct {
	Msg     string
	Pattern bool
}

func (e *InvalidError) Error() string { return e.Msg }

func invalid(format string, a ...any) error { return &InvalidError{Msg: fmt.Sprintf(format, a...)} }

func invalidPattern(format string, a ...any) error {
	return &InvalidError{Msg: fmt.Sprintf(format, a...), Pattern: true}
}

// Rule is one blacklist rule.
type Rule struct {
	ID                int64
	Kind              string
	Pattern           string
	IsRegex           bool
	Action            string
	Note              string
	CreatedBy         *int64
	CreatedByUsername string
	CreatedAt         int64
	UpdatedAt         int64
	// HitCount: how often the rule blocked, rejected or flagged;
	// LastHitAt the last time (nil = never). Written in batches (hits.go).
	HitCount  int64
	LastHitAt *int64
}

// Match is a rule that matched: its id, kind and action, and the matched
// text (content rules: at most MaxMatchLen runes of the title or content).
type Match struct {
	RuleID int64
	Kind   string
	Action string
	Text   string
}

// compiled is a cached rule ready to match.
type compiled struct {
	Rule
	re     *regexp.Regexp // regex rules and plain content rules
	prefix netip.Prefix   // ip rules
	domain string         // plain email domain rules (lowercase, no "@")
}

// Service manages the rules and matches against them.
type Service struct {
	db  *db.DB
	now func() time.Time

	mu    sync.RWMutex
	rules []compiled // ordered like ListBlacklistRules

	hits *hitWriter
}

// New loads the rules. now nil means time.Now.
func New(ctx context.Context, d *db.DB, now func() time.Time) (*Service, error) {
	if now == nil {
		now = time.Now
	}
	s := &Service{db: d, now: now, hits: newHitWriter()}
	if err := s.Reload(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

// Reload reads every rule from the database into the cache. A stored rule
// that no longer compiles (it was validated on save) is skipped.
func (s *Service) Reload(ctx context.Context) error {
	rows, err := s.db.Read.ListBlacklistRules(ctx)
	if err != nil {
		return fmt.Errorf("blacklist: load rules: %w", err)
	}
	rules := make([]compiled, 0, len(rows))
	for _, r := range rows {
		c, err := compile(ruleFromRow(r))
		if err != nil {
			continue
		}
		rules = append(rules, c)
	}
	s.mu.Lock()
	s.rules = rules
	s.mu.Unlock()
	return nil
}

func ruleFromRow(r gen.ListBlacklistRulesRow) Rule {
	return Rule{
		ID: r.ID, Kind: r.Kind, Pattern: r.Pattern, IsRegex: r.IsRegex, Action: r.Action, Note: r.Note,
		CreatedBy: r.CreatedBy, CreatedByUsername: r.CreatedByUsername, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		HitCount: r.HitCount, LastHitAt: r.LastHitAt,
	}
}

// List returns every rule, by kind, then oldest first.
func (s *Service) List(ctx context.Context) ([]Rule, error) {
	rows, err := s.db.Read.ListBlacklistRules(ctx)
	if err != nil {
		return nil, fmt.Errorf("blacklist: list rules: %w", err)
	}
	out := make([]Rule, len(rows))
	for i, r := range rows {
		out[i] = ruleFromRow(r)
	}
	return out, nil
}

// Cached returns rule id from the cache (false when unknown).
func (s *Service) Cached(id int64) (Rule, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, c := range s.rules {
		if c.ID == id {
			return c.Rule, true
		}
	}
	return Rule{}, false
}

// get reads rule id with its creator's username.
func (s *Service) get(ctx context.Context, id int64) (Rule, error) {
	rules, err := s.List(ctx)
	if err != nil {
		return Rule{}, err
	}
	for _, r := range rules {
		if r.ID == id {
			return r, nil
		}
	}
	return Rule{}, ErrNotFound
}

// Input is a new rule (Action "" = block for sign-up kinds, reject for content).
type Input struct {
	Kind    string
	Pattern string
	IsRegex bool
	Action  string
	Note    string
}

// Create validates and stores a rule; by is the admin (0 = none).
func (s *Service) Create(ctx context.Context, in Input, by int64) (Rule, error) {
	r, err := normalize(Rule{Kind: in.Kind, Pattern: in.Pattern, IsRegex: in.IsRegex, Action: in.Action, Note: in.Note})
	if err != nil {
		return Rule{}, err
	}
	var createdBy *int64
	if by > 0 {
		createdBy = &by
	}
	id, err := s.db.Write.CreateBlacklistRule(ctx, gen.CreateBlacklistRuleParams{
		Kind: r.Kind, Pattern: r.Pattern, IsRegex: r.IsRegex, Action: r.Action, Note: r.Note,
		CreatedBy: createdBy, Now: s.now().UnixMilli(),
	})
	if err != nil {
		return Rule{}, fmt.Errorf("blacklist: create rule: %w", err)
	}
	return s.afterChange(ctx, id)
}

// Patch changes a rule; nil fields keep their value. The kind can't change.
type Patch struct {
	Kind    string // "" or the rule's own kind
	Pattern *string
	IsRegex *bool
	Action  *string
	Note    *string
}

// Update applies p to rule id and answers the rule before and after.
func (s *Service) Update(ctx context.Context, id int64, p Patch) (before, after Rule, err error) {
	row, err := s.db.Read.GetBlacklistRule(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Rule{}, Rule{}, ErrNotFound
	}
	if err != nil {
		return Rule{}, Rule{}, fmt.Errorf("blacklist: update rule: %w", err)
	}
	before = Rule{ID: row.ID, Kind: row.Kind, Pattern: row.Pattern, IsRegex: row.IsRegex, Action: row.Action, Note: row.Note}
	if p.Kind != "" && p.Kind != before.Kind {
		return Rule{}, Rule{}, invalid("the kind of a rule can't be changed")
	}
	r := before
	if p.Pattern != nil {
		r.Pattern = *p.Pattern
	}
	if p.IsRegex != nil {
		r.IsRegex = *p.IsRegex
	}
	if p.Action != nil {
		r.Action = *p.Action
	}
	if p.Note != nil {
		r.Note = *p.Note
	}
	if r, err = normalize(r); err != nil {
		return Rule{}, Rule{}, err
	}
	n, err := s.db.Write.UpdateBlacklistRule(ctx, gen.UpdateBlacklistRuleParams{
		Pattern: r.Pattern, IsRegex: r.IsRegex, Action: r.Action, Note: r.Note, Now: s.now().UnixMilli(), ID: id,
	})
	if err != nil {
		return Rule{}, Rule{}, fmt.Errorf("blacklist: update rule: %w", err)
	}
	if n == 0 {
		return Rule{}, Rule{}, ErrNotFound
	}
	after, err = s.afterChange(ctx, id)
	return before, after, err
}

// Delete removes rule id (its flags keep their match, rule_id becomes NULL)
// and answers the deleted rule.
func (s *Service) Delete(ctx context.Context, id int64) (Rule, error) {
	row, err := s.db.Read.GetBlacklistRule(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Rule{}, ErrNotFound
	}
	if err != nil {
		return Rule{}, fmt.Errorf("blacklist: delete rule: %w", err)
	}
	n, err := s.db.Write.DeleteBlacklistRule(ctx, id)
	if err != nil {
		return Rule{}, fmt.Errorf("blacklist: delete rule: %w", err)
	}
	if n == 0 {
		return Rule{}, ErrNotFound
	}
	if err := s.Reload(ctx); err != nil {
		return Rule{}, err
	}
	return Rule{ID: row.ID, Kind: row.Kind, Pattern: row.Pattern, IsRegex: row.IsRegex, Action: row.Action, Note: row.Note}, nil
}

func (s *Service) afterChange(ctx context.Context, id int64) (Rule, error) {
	if err := s.Reload(ctx); err != nil {
		return Rule{}, err
	}
	return s.get(ctx, id)
}

// ---------------------------------------------------------------- validation

func validKind(k string) bool {
	return k == KindEmail || k == KindUsername || k == KindIP || k == KindContent
}

// normalize validates r (trimmed pattern and note, default action) and
// checks that it compiles.
func normalize(r Rule) (Rule, error) {
	if !validKind(r.Kind) {
		return r, invalid("kind must be email, username, ip or content")
	}
	r.Pattern = strings.TrimSpace(r.Pattern)
	r.Note = strings.TrimSpace(r.Note)
	switch {
	case r.Pattern == "":
		return r, invalidPattern("the pattern is empty")
	case !utf8.ValidString(r.Pattern) || strings.IndexFunc(r.Pattern, unicode.IsControl) >= 0:
		return r, invalidPattern("the pattern must be valid text without control characters")
	case utf8.RuneCountInString(r.Pattern) > MaxPatternLen:
		return r, invalidPattern("the pattern is longer than %d characters", MaxPatternLen)
	case !utf8.ValidString(r.Note) || strings.IndexFunc(r.Note, unicode.IsControl) >= 0:
		return r, invalid("the note must be valid text without control characters")
	case utf8.RuneCountInString(r.Note) > MaxNoteLen:
		return r, invalid("the note is longer than %d characters", MaxNoteLen)
	}
	if r.Kind == KindContent {
		switch r.Action {
		case "":
			r.Action = ActionReject
		case ActionReject, ActionFlag:
		default:
			return r, invalid("the action of a content rule must be reject or flag")
		}
	} else {
		switch r.Action {
		case "", ActionBlock:
			r.Action = ActionBlock
		default:
			return r, invalid("the action of a sign-up rule must be block")
		}
	}
	if _, err := compile(r); err != nil {
		return r, err
	}
	return r, nil
}

// compile prepares r for matching; the error is an *InvalidError.
func compile(r Rule) (compiled, error) {
	c := compiled{Rule: r}
	if r.Kind == KindIP {
		if r.IsRegex {
			return c, invalidPattern("an IP rule takes an address or a CIDR range, not a regex")
		}
		if strings.Contains(r.Pattern, "/") {
			p, err := netip.ParsePrefix(r.Pattern)
			if err != nil {
				return c, invalidPattern("%q is not an IP address or CIDR range", r.Pattern)
			}
			c.prefix = p.Masked()
		} else {
			a, err := netip.ParseAddr(r.Pattern)
			if err != nil {
				return c, invalidPattern("%q is not an IP address or CIDR range", r.Pattern)
			}
			a = a.Unmap().WithZone("")
			c.prefix = netip.PrefixFrom(a, a.BitLen())
		}
		if c.prefix.Addr().Is4In6() {
			c.prefix = netip.PrefixFrom(c.prefix.Addr().Unmap(), c.prefix.Bits()-96)
		}
		return c, nil
	}
	if r.IsRegex {
		re, err := regexp.Compile("(?i)" + r.Pattern)
		if err != nil {
			return c, invalidPattern("invalid regular expression: %v", err)
		}
		c.re = re
		return c, nil
	}
	switch r.Kind {
	case KindEmail:
		p := strings.ToLower(r.Pattern)
		if strings.ContainsFunc(p, unicode.IsSpace) {
			return c, invalidPattern("an email rule must not contain spaces")
		}
		if d, ok := strings.CutPrefix(p, "@"); ok || !strings.Contains(p, "@") {
			if !ok {
				d = p
			}
			if d == "" || strings.Contains(d, "@") {
				return c, invalidPattern("%q is not an email address or domain", r.Pattern)
			}
			c.domain = strings.TrimSuffix(d, ".")
		} else if i := strings.LastIndex(p, "@"); i == 0 || i == len(p)-1 || strings.Count(p, "@") != 1 {
			return c, invalidPattern("%q is not an email address or domain", r.Pattern)
		}
	case KindUsername:
		if strings.ContainsFunc(r.Pattern, unicode.IsSpace) {
			return c, invalidPattern("a username rule must not contain spaces")
		}
	case KindContent:
		c.re = regexp.MustCompile("(?i)" + regexp.QuoteMeta(r.Pattern))
	}
	return c, nil
}

// ---------------------------------------------------------------- matching

// CheckSignup reports the first sign-up rule that blocks an account with
// email, username or from ip ("" / an invalid addr skip that check), or nil.
func (s *Service) CheckSignup(email, username string, ip netip.Addr) *Match {
	if s == nil {
		return nil
	}
	email, username = strings.TrimSpace(email), strings.TrimSpace(username)
	ip = ip.Unmap().WithZone("")
	s.mu.RLock()
	defer s.mu.RUnlock()
	for i := range s.rules {
		c := &s.rules[i]
		var hit bool
		switch c.Kind {
		case KindEmail:
			hit = email != "" && c.matchEmail(email)
		case KindUsername:
			hit = username != "" && c.matchText(username)
		case KindIP:
			hit = ip.IsValid() && c.prefix.Contains(ip)
		}
		if hit {
			return &Match{RuleID: c.ID, Kind: c.Kind, Action: c.Action}
		}
	}
	return nil
}

func (c *compiled) matchEmail(email string) bool {
	if c.re != nil {
		return c.re.MatchString(email)
	}
	e := strings.ToLower(email)
	if c.domain == "" {
		return e == strings.ToLower(c.Pattern)
	}
	at := strings.LastIndex(e, "@")
	if at < 0 {
		return false
	}
	d := strings.TrimSuffix(e[at+1:], ".")
	return d == c.domain || strings.HasSuffix(d, "."+c.domain)
}

// matchText: a regex anywhere in s, else s equals the pattern (ignoring case).
func (c *compiled) matchText(s string) bool {
	if c.re != nil {
		return c.re.MatchString(s)
	}
	return strings.EqualFold(s, c.Pattern)
}

// CheckContent checks a note's title and content against the content
// rules: reject is the first reject rule that matches (nil = none; flags is
// then nil too), else flags are the flag rules that match.
func (s *Service) CheckContent(title, content string) (reject *Match, flags []Match) {
	if s == nil {
		return nil, nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for i := range s.rules {
		c := &s.rules[i]
		if c.Kind != KindContent || c.re == nil {
			continue
		}
		text, ok := find(c.re, title)
		if !ok {
			text, ok = find(c.re, content)
		}
		if !ok {
			continue
		}
		m := Match{RuleID: c.ID, Kind: c.Kind, Action: c.Action, Text: text}
		if c.Action == ActionReject {
			return &m, nil
		}
		flags = append(flags, m)
	}
	return nil, flags
}

func find(re *regexp.Regexp, s string) (string, bool) {
	loc := re.FindStringIndex(s)
	if loc == nil {
		return "", false
	}
	return Truncate(s[loc[0]:loc[1]]), true
}

// Truncate cuts s to MaxMatchLen runes.
func Truncate(s string) string {
	if utf8.RuneCountInString(s) <= MaxMatchLen {
		return s
	}
	r := []rune(s)
	return string(r[:MaxMatchLen])
}
