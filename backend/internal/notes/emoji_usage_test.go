package notes

import (
	"context"
	"testing"
)

func TestPlainToken(t *testing.T) {
	for name, want := range map[string]string{
		"party": "party", "thumbs_up": "thumbs_up", "+1": "+1", "x_": "x ", "_x": " x", "a__b": "a  b", "---": "---",
	} {
		if got := plainToken(name); got != want {
			t.Errorf("plainToken(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestEmojiUsage(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	p := e.project(t, "Docs")
	for _, c := range []string{
		"Party :party: and :party: again, :thumbs_up:",
		"**:x_:** next to :a:b:",
		"```\n:party:\n```",                // code counts: the text contains it
		"plain text, time 10:30:00 :nope:", // not an emoji / unknown
	} {
		if _, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: Location{ProjectID: p.ID}, Title: "N", Content: c}); err != nil {
			t.Fatal(err)
		}
	}
	gone, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: Location{ProjectID: p.ID}, Title: "Gone", Content: ":party: :b:"})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svc.ArchiveDocument(ctx, e.user, gone.ID); err != nil {
		t.Fatal(err)
	}
	got, err := e.svc.EmojiUsage(ctx, []string{"party", "thumbs_up", "x_", "a", "b", "unused", "30"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int64{"party": 2, "thumbs_up": 1, "x_": 1, "a": 1, "b": 1, "unused": 0, "30": 1}
	for n, w := range want {
		if got[n] != w {
			t.Errorf("%s = %d, want %d", n, got[n], w)
		}
	}
}
