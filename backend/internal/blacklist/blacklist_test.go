package blacklist_test

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"testing"

	"github.com/vukilis/bedocu/internal/blacklist"
	"github.com/vukilis/bedocu/internal/db/dbtest"
)

func newService(t *testing.T, rules ...blacklist.Input) *blacklist.Service {
	t.Helper()
	s, err := blacklist.New(context.Background(), dbtest.Open(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range rules {
		if _, err := s.Create(context.Background(), in, 0); err != nil {
			t.Fatalf("create %+v: %v", in, err)
		}
	}
	return s
}

func TestValidation(t *testing.T) {
	s := newService(t)
	for _, tc := range []struct {
		name    string
		in      blacklist.Input
		pattern bool // want an invalid_pattern error
		ok      bool
		action  string
	}{
		{"email address", blacklist.Input{Kind: "email", Pattern: "a@b.com"}, false, true, "block"},
		{"email domain", blacklist.Input{Kind: "email", Pattern: "@spam.io", Action: "block"}, false, true, "block"},
		{"email bad", blacklist.Input{Kind: "email", Pattern: "a@b@c"}, true, false, ""},
		{"email action", blacklist.Input{Kind: "email", Pattern: "x.io", Action: "flag"}, false, false, ""},
		{"ip", blacklist.Input{Kind: "ip", Pattern: "10.0.0.1"}, false, true, "block"},
		{"cidr", blacklist.Input{Kind: "ip", Pattern: "2001:db8::/32"}, false, true, "block"},
		{"ip bad", blacklist.Input{Kind: "ip", Pattern: "10.0.0.300"}, true, false, ""},
		{"ip regex", blacklist.Input{Kind: "ip", Pattern: "10\\..*", IsRegex: true}, true, false, ""},
		{"regex bad", blacklist.Input{Kind: "username", Pattern: "(a", IsRegex: true}, true, false, ""},
		{"empty", blacklist.Input{Kind: "content", Pattern: "  "}, true, false, ""},
		{"too long", blacklist.Input{Kind: "content", Pattern: strings.Repeat("x", 513)}, true, false, ""},
		{"note too long", blacklist.Input{Kind: "content", Pattern: "x", Note: strings.Repeat("n", 281)}, false, false, ""},
		{"content default", blacklist.Input{Kind: "content", Pattern: "casino"}, false, true, "reject"},
		{"content flag", blacklist.Input{Kind: "content", Pattern: "casino", Action: "flag"}, false, true, "flag"},
		{"content block", blacklist.Input{Kind: "content", Pattern: "casino", Action: "block"}, false, false, ""},
		{"kind", blacklist.Input{Kind: "domain", Pattern: "x"}, false, false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := s.Create(context.Background(), tc.in, 0)
			if tc.ok {
				if err != nil {
					t.Fatal(err)
				}
				if r.Action != tc.action {
					t.Errorf("action = %q, want %q", r.Action, tc.action)
				}
				return
			}
			var inv *blacklist.InvalidError
			if !errors.As(err, &inv) {
				t.Fatalf("err = %v, want InvalidError", err)
			}
			if inv.Pattern != tc.pattern {
				t.Errorf("Pattern = %v, want %v (%s)", inv.Pattern, tc.pattern, inv.Msg)
			}
		})
	}
}

func TestCheckSignup(t *testing.T) {
	s := newService(t,
		blacklist.Input{Kind: "email", Pattern: "spam.io"},
		blacklist.Input{Kind: "email", Pattern: "@junk.org"},
		blacklist.Input{Kind: "email", Pattern: "bad@ok.com"},
		blacklist.Input{Kind: "email", Pattern: `^temp\d+@`, IsRegex: true},
		blacklist.Input{Kind: "username", Pattern: "Root"},
		blacklist.Input{Kind: "username", Pattern: "^admin", IsRegex: true},
		blacklist.Input{Kind: "ip", Pattern: "192.0.2.0/24"},
		blacklist.Input{Kind: "ip", Pattern: "2001:db8::1"},
	)
	var none netip.Addr
	for _, tc := range []struct {
		email, username, ip string
		want                string // kind, "" = allowed
	}{
		{"a@spam.io", "", "", "email"},
		{"a@mail.SPAM.io", "", "", "email"},
		{"a@notspam.io", "", "", ""},
		{"a@junk.org", "", "", "email"},
		{"BAD@ok.com", "", "", "email"},
		{"good@ok.com", "", "", ""},
		{"temp42@x.com", "", "", "email"},
		{"", "root", "", "username"},
		{"", "rooted", "", ""},
		{"", "Administrator", "", "username"},
		{"", "myadmin", "", ""},
		{"", "", "192.0.2.77", "ip"},
		{"", "", "::ffff:192.0.2.5", "ip"},
		{"", "", "198.51.100.1", ""},
		{"", "", "2001:db8::1", "ip"},
		{"", "", "2001:db8::2", ""},
		{"", "", "", ""},
	} {
		ip := none
		if tc.ip != "" {
			ip = netip.MustParseAddr(tc.ip)
		}
		m := s.CheckSignup(tc.email, tc.username, ip)
		got := ""
		if m != nil {
			got = m.Kind
			if m.Action != "block" {
				t.Errorf("%+v: action %q", tc, m.Action)
			}
		}
		if got != tc.want {
			t.Errorf("CheckSignup(%q, %q, %q) = %q, want %q", tc.email, tc.username, tc.ip, got, tc.want)
		}
	}
}

func TestCheckContent(t *testing.T) {
	s := newService(t,
		blacklist.Input{Kind: "content", Pattern: "Casino"},
		blacklist.Input{Kind: "content", Pattern: `pass(word)?\s*[:=]\s*\S+`, IsRegex: true, Action: "flag"},
		blacklist.Input{Kind: "content", Pattern: "internal only", Action: "flag"},
	)
	for _, tc := range []struct {
		title, content string
		reject         string
		flags          []string
	}{
		{"Plan", "nothing here", "", nil},
		{"Best CASINO", "x", "CASINO", nil},
		{"Plan", "visit the casino", "casino", nil},
		{"Plan", "casino and password: hunter2", "casino", nil},
		{"Plan", "Password = hunter2", "", []string{"Password = hunter2"}},
		{"INTERNAL ONLY", "pass: x", "", []string{"pass: x", "INTERNAL ONLY"}},
	} {
		rej, flags := s.CheckContent(tc.title, tc.content)
		got := ""
		if rej != nil {
			got = rej.Text
		}
		if got != tc.reject {
			t.Errorf("%q/%q: reject = %q, want %q", tc.title, tc.content, got, tc.reject)
		}
		var texts []string
		for _, f := range flags {
			texts = append(texts, f.Text)
		}
		if strings.Join(texts, "|") != strings.Join(tc.flags, "|") {
			t.Errorf("%q/%q: flags = %q, want %q", tc.title, tc.content, texts, tc.flags)
		}
	}
	// Matched text is cut to 64 runes.
	long := strings.Repeat("ž", 100)
	s2 := newService(t, blacklist.Input{Kind: "content", Pattern: "ž+", IsRegex: true})
	if rej, _ := s2.CheckContent("t", long); rej == nil || len([]rune(rej.Text)) != blacklist.MaxMatchLen {
		t.Errorf("long match = %+v", rej)
	}
}

func TestUpdateDeleteReload(t *testing.T) {
	ctx := context.Background()
	s := newService(t)
	r, err := s.Create(ctx, blacklist.Input{Kind: "content", Pattern: "foo"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if rej, _ := s.CheckContent("", "a foo"); rej == nil {
		t.Fatal("rule not active after create")
	}
	flag, pat := "flag", "bar"
	if _, after, err := s.Update(ctx, r.ID, blacklist.Patch{Action: &flag, Pattern: &pat}); err != nil || after.Action != "flag" || after.Pattern != "bar" {
		t.Fatalf("update = %+v, %v", after, err)
	}
	if rej, flags := s.CheckContent("", "a foo bar"); rej != nil || len(flags) != 1 {
		t.Fatalf("after update: %v %v", rej, flags)
	}
	if _, _, err := s.Update(ctx, r.ID, blacklist.Patch{Kind: "email"}); err == nil {
		t.Error("kind change accepted")
	}
	bad := "(x"
	yes := true
	if _, _, err := s.Update(ctx, r.ID, blacklist.Patch{Pattern: &bad, IsRegex: &yes}); err == nil {
		t.Error("bad regex accepted")
	}
	if _, err := s.Delete(ctx, r.ID); err != nil {
		t.Fatal(err)
	}
	if _, flags := s.CheckContent("", "bar"); len(flags) != 0 {
		t.Error("rule still active after delete")
	}
	if _, err := s.Delete(ctx, r.ID); !errors.Is(err, blacklist.ErrNotFound) {
		t.Errorf("second delete = %v", err)
	}
	if _, _, err := s.Update(ctx, 999, blacklist.Patch{}); !errors.Is(err, blacklist.ErrNotFound) {
		t.Errorf("update unknown = %v", err)
	}
}
