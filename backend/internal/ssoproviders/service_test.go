package ssoproviders

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/vukilis/bedocu/internal/db/dbtest"
)

func TestProviderGroupFields(t *testing.T) {
	ctx := context.Background()
	d := dbtest.Open(t)
	s := newEnvService(t, d, strings.Repeat("k", 40), nil, nil)
	str := func(v string) *string { return &v }
	base := Patch{
		Name: str("Corp"), Template: str("custom"), ClientID: str("id"), ClientSecret: str("secret"),
		AuthURL: str("https://id.example.com/auth"), TokenURL: str("https://id.example.com/token"),
		UserinfoURL: str("https://id.example.com/userinfo"), FieldSubject: str("sub"),
	}

	// admin_group needs field_groups.
	bad := base
	bad.AdminGroup = str("admins")
	var ie *InvalidError
	if _, err := s.Create(ctx, bad, 0); !errors.As(err, &ie) {
		t.Fatalf("admin group without field = %v", err)
	}
	bad.FieldGroups = str("my groups")
	if _, err := s.Create(ctx, bad, 0); !errors.As(err, &ie) {
		t.Fatalf("field with space = %v", err)
	}

	p := base
	p.FieldGroups, p.AdminGroup = str(" groups "), str(" Bedocu Admins ")
	got, err := s.Create(ctx, p, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got.FieldGroups != "groups" || got.AdminGroup != "Bedocu Admins" {
		t.Fatalf("created = %+v", got)
	}
	// Absent = keep; "" turns it off.
	got, changed, err := s.Update(ctx, got.ID, Patch{Name: str("Corp 2")})
	if err != nil || got.FieldGroups != "groups" || got.AdminGroup != "Bedocu Admins" || !slices.Equal(changed, []string{"name"}) {
		t.Fatalf("keep = %+v %v %v", got, changed, err)
	}
	got, changed, err = s.Update(ctx, got.ID, Patch{AdminGroup: str("")})
	if err != nil || got.AdminGroup != "" || got.FieldGroups != "groups" || !slices.Equal(changed, []string{"admin_group"}) {
		t.Fatalf("clear = %+v %v %v", got, changed, err)
	}
}
