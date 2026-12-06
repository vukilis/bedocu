package notes

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/vukilis/bedocu/internal/db/gen"
)

func TestTransferCategory(t *testing.T) {
	e := newEnv(t)
	s, d, alice := e.svc, e.d, e.user
	ctx := context.Background()
	b, err := d.Write.CreateUser(ctx, gen.CreateUserParams{Username: "bob", PasswordHash: "x", Now: 1})
	if err != nil {
		t.Fatal(err)
	}
	bob := b.ID

	ideas, err := s.CreateCategory(ctx, alice, "Ideas")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateCategory(ctx, bob, "IDEAS"); err != nil {
		t.Fatal(err)
	}
	plans, err := s.CreateCategory(ctx, alice, "Plans")
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name  string
		cat   int64
		owner int64
		want  error
	}{
		{"name collision (case-insensitive)", ideas.ID, bob, ErrNameTaken},
		{"missing category", 999, bob, ErrNotFound},
		{"missing user", plans.ID, 999, ErrUserNotFound},
		{"ok", plans.ID, bob, nil},
		{"same owner is a no-op", plans.ID, bob, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := s.TransferCategory(ctx, tt.cat, tt.owner)
			if !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
			if tt.want == nil && (c.OwnerID != tt.owner || c.Name != "Plans" || c.Slug != plans.Slug) {
				t.Fatalf("category = %+v", c)
			}
		})
	}
	// The refused transfer left ideas with alice.
	if c, _ := d.Read.GetCategory(ctx, ideas.ID); c.OwnerID != alice {
		t.Fatalf("ideas owner = %d", c.OwnerID)
	}
}

func TestTransferOwnedCategoriesRenames(t *testing.T) {
	e := newEnv(t)
	s, d, alice, admin := e.svc, e.d, e.user, e.admin
	ctx := context.Background()

	long := strings.Repeat("x", MaxCategoryNameLen)
	for _, n := range []string{"Ideas", "Ideas (alice)", long} {
		if _, err := s.CreateCategory(ctx, admin, n); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []string{"ideas", "Solo", long} {
		if _, err := s.CreateCategory(ctx, alice, n); err != nil {
			t.Fatal(err)
		}
	}
	err := s.WithCategoryLock(func() error {
		return d.WithTx(ctx, func(q *gen.Queries) error {
			n, err := TransferOwnedCategories(ctx, q, alice, admin, "alice", 5)
			if err == nil && n != 3 {
				t.Errorf("moved %d, want 3", n)
			}
			return err
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	cats, err := d.Read.ListOwnedCategories(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, c := range cats {
		got[c.Name] = true
		if utf8.RuneCountInString(c.Name) > MaxCategoryNameLen {
			t.Fatalf("name too long: %q", c.Name)
		}
	}
	wantLong := strings.Repeat("x", MaxCategoryNameLen-len(" (alice)")) + " (alice)"
	for _, w := range []string{"Ideas", "Ideas (alice)", "ideas (alice) 2", "Solo", long, wantLong} {
		if !got[w] {
			t.Fatalf("missing %q in %v", w, got)
		}
	}
}
