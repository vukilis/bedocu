package auth

import (
	"errors"
	"strings"
	"testing"
)

// testParams keep tests fast; production uses DefaultArgon2Params.
var testParams = Argon2Params{Memory: 64, Time: 1, Threads: 1, SaltLen: 16, KeyLen: 32}

func TestHashVerify(t *testing.T) {
	h := NewHasher(testParams)
	enc, err := h.Hash("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(enc, "$argon2id$v=19$m=64,t=1,p=1$") {
		t.Fatalf("unexpected encoding %q", enc)
	}
	enc2, _ := h.Hash("correct horse battery staple")
	if enc == enc2 {
		t.Fatal("salt not random")
	}

	tests := []struct {
		name    string
		pw      string
		enc     string
		want    bool
		wantErr bool
	}{
		{"correct", "correct horse battery staple", enc, true, false},
		{"wrong", "Correct horse battery staple", enc, false, false},
		{"empty", "", enc, false, false},
		{"garbage hash", "x", "not-a-hash", false, true},
		{"bcrypt hash", "x", "$2a$10$abcdefghijklmnopqrstuv", false, true},
		{"wrong version", "x", strings.Replace(enc, "v=19", "v=16", 1), false, true},
		{"huge memory", "x", strings.Replace(enc, "m=64", "m=99999999", 1), false, true},
		{"bad salt", "x", "$argon2id$v=19$m=64,t=1,p=1$!!!$" + strings.Split(enc, "$")[5], false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := h.Verify(tt.pw, tt.enc)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestVerifyDefaultParams(t *testing.T) {
	if testing.Short() {
		t.Skip("slow")
	}
	h := NewHasher(DefaultArgon2Params)
	enc, err := h.Hash("pw-with-default-params")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(enc, "$argon2id$v=19$m=65536,t=2,p=2$") {
		t.Fatalf("unexpected encoding %q", enc)
	}
	if ok, err := h.Verify("pw-with-default-params", enc); err != nil || !ok {
		t.Fatalf("verify: %v %v", ok, err)
	}
}

func TestNeedsRehash(t *testing.T) {
	h := NewHasher(testParams)
	cur, _ := h.Hash("pw")
	other := NewHasher(Argon2Params{Memory: 128, Time: 1, Threads: 1, SaltLen: 16, KeyLen: 32})
	old, _ := other.Hash("pw")

	tests := []struct {
		name string
		enc  string
		want bool
	}{
		{"current params", cur, false},
		{"different memory", old, true},
		{"unparsable", "garbage", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := h.NeedsRehash(tt.enc); got != tt.want {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
	// A hash with other params still verifies (params are read from the string).
	if ok, _ := h.Verify("pw", old); !ok {
		t.Fatal("old-param hash should still verify")
	}
}

func TestValidatePassword(t *testing.T) {
	tests := []struct {
		name string
		pw   string
		min  int
		want error
	}{
		{"ok", "abcdefghijkl", 12, nil},
		{"short", "abcdefghijk", 12, ErrPasswordTooShort},
		{"multibyte counts runes", "ččččććććšššš", 12, nil},
		{"too long", strings.Repeat("a", MaxPasswordBytes+1), 12, ErrPasswordTooLong},
		{"zero min", "", 0, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidatePassword(tt.pw, tt.min)
			if !errors.Is(err, tt.want) {
				t.Fatalf("got %v, want %v", err, tt.want)
			}
		})
	}
}
