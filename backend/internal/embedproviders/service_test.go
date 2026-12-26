package embedproviders

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/dbtest"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/embeds"
)

func start(t *testing.T, d *db.DB, env ...string) *Service {
	t.Helper()
	s, err := New(context.Background(), d, env)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func wantOn(t *testing.T, s *Service, ids ...string) {
	t.Helper()
	set := s.Current()
	if !slices.Equal(set.Enabled, ids) || set.FrameSrc != embeds.FrameSrc(ids) {
		t.Errorf("on = %v (%s), want %v", set.Enabled, set.FrameSrc, ids)
	}
}

func newUser(t *testing.T, d *db.DB) int64 {
	t.Helper()
	u, err := d.Write.CreateUser(context.Background(), gen.CreateUserParams{Username: "root", PasswordHash: "x", Now: 1})
	if err != nil {
		t.Fatal(err)
	}
	return u.ID
}

func status(t *testing.T, s *Service, id string) Status {
	t.Helper()
	sts, err := s.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range sts {
		if st.ID == id {
			return st
		}
	}
	t.Fatalf("no %s in %v", id, sts)
	return Status{}
}

func TestEnvOnly(t *testing.T) {
	d := dbtest.Open(t)
	wantOn(t, start(t, d))
	// Registry order, duplicates and unknown ids dropped.
	s := start(t, d, "figma", "youtube", "figma", "gone")
	wantOn(t, s, "youtube", "figma")
	sts, err := s.List(context.Background())
	if err != nil || len(sts) != len(embeds.All()) {
		t.Fatalf("list: %v %v", err, sts)
	}
	if st := status(t, s, "youtube"); !st.Enabled || !st.FromEnv || st.Overridden || st.Label != "YouTube" || st.UpdatedBy != nil {
		t.Errorf("youtube = %+v", st)
	}
	var zero *Service
	wantOn(t, zero)
	wantOn(t, &Service{})
}

func TestSwitchWinsOverEnv(t *testing.T) {
	ctx := context.Background()
	d := dbtest.Open(t)
	uid := newUser(t, d)
	s := start(t, d, "youtube", "figma")
	before := s.Current()

	st, changed, err := s.SetEnabled(ctx, "youtube", false, uid)
	if err != nil || !changed || st.Enabled || !st.FromEnv || !st.Overridden || st.UpdatedBy == nil || *st.UpdatedBy != uid ||
		st.UpdatedByUsername != "root" || st.UpdatedAt == 0 {
		t.Fatalf("off: %+v %v %v", st, changed, err)
	}
	wantOn(t, s, "figma")
	if s.Current() == before || !slices.Equal(before.Enabled, []string{"youtube", "figma"}) {
		t.Error("a change must make a new set and leave the old one alone")
	}
	if _, changed, err = s.SetEnabled(ctx, "vimeo", true, uid); err != nil || !changed {
		t.Fatalf("on: %v %v", changed, err)
	}
	wantOn(t, s, "vimeo", "figma")
	// The same switch again is no change.
	set := s.Current()
	if _, changed, err = s.SetEnabled(ctx, "vimeo", true, uid); err != nil || changed || !slices.Equal(s.Current().Enabled, set.Enabled) {
		t.Fatalf("repeat: %v %v", changed, err)
	}

	// Switches survive a restart, whatever .env says by then.
	wantOn(t, start(t, d, "youtube", "loom"), "vimeo", "loom")
	wantOn(t, start(t, d), "vimeo")

	// Setting a provider to what .env says is still a switch: it stays off
	// when .env turns it on later.
	if _, changed, err = s.SetEnabled(ctx, "codepen", false, uid); err != nil || !changed {
		t.Fatalf("explicit off: %v %v", changed, err)
	}
	wantOn(t, start(t, d, "codepen"), "vimeo")

	// Reset follows .env again, now and after a restart.
	st, changed, err = s.Reset(ctx, "youtube")
	if err != nil || !changed || !st.Enabled || st.Overridden || st.UpdatedBy != nil {
		t.Fatalf("reset: %+v %v %v", st, changed, err)
	}
	wantOn(t, s, "youtube", "vimeo", "figma")
	if st, changed, err = s.Reset(ctx, "youtube"); err != nil || changed || !st.Enabled {
		t.Fatalf("second reset: %+v %v %v", st, changed, err)
	}
	wantOn(t, start(t, d, "youtube"), "youtube", "vimeo")
	wantOn(t, start(t, d), "vimeo")

	// A deleted account leaves its switches.
	if _, err := d.Writer().ExecContext(ctx, "DELETE FROM users WHERE id = ?", uid); err != nil {
		t.Fatal(err)
	}
	if st := status(t, s, "vimeo"); !st.Enabled || !st.Overridden || st.UpdatedBy != nil || st.UpdatedByUsername != "" {
		t.Errorf("after the account is gone: %+v", st)
	}
}

func TestUnknownProviders(t *testing.T) {
	ctx := context.Background()
	d := dbtest.Open(t)
	uid := newUser(t, d)
	// A row of a provider that left the registry.
	if err := d.Write.SetEmbedProvider(ctx, gen.SetEmbedProviderParams{Provider: "gone", Enabled: true, Now: 1}); err != nil {
		t.Fatal(err)
	}
	s := start(t, d, "loom")
	wantOn(t, s, "loom")
	if strings.Contains(s.Current().FrameSrc, "gone") {
		t.Error("frame-src has an unknown provider")
	}
	for _, id := range []string{"gone", "nope", "", "YouTube"} {
		if _, changed, err := s.SetEnabled(ctx, id, true, uid); !errors.Is(err, ErrNotFound) || changed {
			t.Errorf("SetEnabled(%q) = %v, %v", id, changed, err)
		}
		if _, changed, err := s.Reset(ctx, id); !errors.Is(err, ErrNotFound) || changed {
			t.Errorf("Reset(%q) = %v, %v", id, changed, err)
		}
	}
	wantOn(t, s, "loom")
}
