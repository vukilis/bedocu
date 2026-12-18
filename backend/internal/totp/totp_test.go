package totp

import (
	"bytes"
	"encoding/base32"
	"net/url"
	"strings"
	"testing"
	"time"
)

// rfcSecret is the SHA-1 seed of RFC 6238 Appendix B.
var rfcSecret = base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString([]byte("12345678901234567890"))

func TestRFC6238Vectors(t *testing.T) {
	// RFC 6238 Appendix B, SHA-1, the last 6 of the 8 digits.
	tests := []struct {
		unix int64
		want string
	}{
		{59, "287082"},
		{1111111109, "081804"},
		{1111111111, "050471"},
		{1234567890, "005924"},
		{2000000000, "279037"},
		{20000000000, "353130"},
	}
	for _, tt := range tests {
		got, err := Code(rfcSecret, time.Unix(tt.unix, 0))
		if err != nil {
			t.Fatal(err)
		}
		if got != tt.want {
			t.Errorf("Code(%d) = %s, want %s", tt.unix, got, tt.want)
		}
	}
}

func TestValidate(t *testing.T) {
	now := time.Unix(1234567890, 0)
	cur := Step(now)
	code, _ := Code(rfcSecret, now)
	prev, _ := Code(rfcSecret, now.Add(-Period))
	next, _ := Code(rfcSecret, now.Add(Period))
	old, _ := Code(rfcSecret, now.Add(-2*Period))
	tests := []struct {
		name  string
		code  string
		after int64
		step  int64
		ok    bool
	}{
		{"current", code, 0, cur, true},
		{"with spaces", code[:3] + " " + code[3:], 0, cur, true},
		{"previous step", prev, 0, cur - 1, true},
		{"next step", next, 0, cur + 1, true},
		{"too old", old, 0, 0, false},
		{"replay", code, cur, 0, false},
		{"older than last", prev, cur, 0, false},
		{"wrong", "000000", 0, 0, false},
		{"short", "12345", 0, 0, false},
		{"letters", "abcdef", 0, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			step, ok := Validate(rfcSecret, tt.code, now, tt.after)
			if ok != tt.ok || step != tt.step {
				t.Errorf("Validate = (%d, %v), want (%d, %v)", step, ok, tt.step, tt.ok)
			}
		})
	}
	if _, ok := Validate("not base32!", code, now, 0); ok {
		t.Error("bad secret validated")
	}
}

func TestNewSecret(t *testing.T) {
	s, err := NewSecret()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(s, "=") || len(s) != 32 {
		t.Errorf("secret %q: want 32 base32 chars without padding", s)
	}
	if _, err := Code(s, time.Now()); err != nil {
		t.Error(err)
	}
}

func TestURI(t *testing.T) {
	u, err := url.Parse(URI("alice@docs.example.com", "ABC"))
	if err != nil {
		t.Fatal(err)
	}
	if u.Scheme != "otpauth" || u.Host != "totp" || u.Path != "/bedocu:alice@docs.example.com" {
		t.Errorf("uri %v", u)
	}
	q := u.Query()
	for k, v := range map[string]string{"secret": "ABC", "issuer": "bedocu", "algorithm": "SHA1", "digits": "6", "period": "30"} {
		if q.Get(k) != v {
			t.Errorf("%s = %q, want %q", k, q.Get(k), v)
		}
	}
}

func TestRecoveryCodes(t *testing.T) {
	codes, err := NewRecoveryCodes()
	if err != nil {
		t.Fatal(err)
	}
	if len(codes) != RecoveryCodes {
		t.Fatalf("%d codes", len(codes))
	}
	seen := map[string]bool{}
	for _, c := range codes {
		if len(c) != 11 || c[5] != '-' {
			t.Errorf("code %q not xxxxx-xxxxx", c)
		}
		for _, r := range strings.ReplaceAll(c, "-", "") {
			if !strings.ContainsRune(recoveryAlphabet, r) {
				t.Errorf("code %q has %q", c, r)
			}
		}
		if seen[c] {
			t.Errorf("duplicate %q", c)
		}
		seen[c] = true
	}
	c := codes[0]
	typed := " " + strings.ToUpper(c[:5]) + " " + c[6:] + " "
	if !bytes.Equal(HashRecoveryCode(c), HashRecoveryCode(typed)) {
		t.Error("normalized hashes differ")
	}
	if NormalizeRecoveryCode("AB-cd ef") != "abcdef" {
		t.Error("normalize")
	}
}
