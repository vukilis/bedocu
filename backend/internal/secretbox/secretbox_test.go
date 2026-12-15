package secretbox

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

const testKey = "0123456789abcdef0123456789abcdef-test"

func mustBox(t *testing.T, key string) *Box {
	t.Helper()
	b, err := New(key)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestRoundTrip(t *testing.T) {
	b := mustBox(t, testKey)
	for _, plain := range []string{"", "s3cret", strings.Repeat("x", 5000), "ćevapi đ 🙂"} {
		sealed, err := b.Encrypt(plain)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(sealed, "v1:") || (plain != "" && strings.Contains(sealed, plain)) {
			t.Errorf("sealed = %q", sealed)
		}
		again, _ := b.Encrypt(plain)
		if again == sealed {
			t.Error("same ciphertext twice: nonce reused")
		}
		got, err := b.Decrypt(sealed)
		if err != nil || got != plain {
			t.Errorf("Decrypt = %q, %v; want %q", got, err, plain)
		}
	}
}

func TestDecryptErrors(t *testing.T) {
	b := mustBox(t, testKey)
	sealed, err := b.Encrypt("s3cret")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(sealed, "v1:"))
	raw[len(raw)-1] ^= 1
	tampered := "v1:" + base64.RawStdEncoding.EncodeToString(raw)

	for _, tc := range []struct {
		name  string
		box   *Box
		value string
		want  error
	}{
		{"wrong key", mustBox(t, testKey+"-other"), sealed, ErrDecrypt},
		{"tampered", b, tampered, ErrDecrypt},
		{"bad prefix", b, "v2:" + strings.TrimPrefix(sealed, "v1:"), ErrFormat},
		{"no prefix", b, "s3cret", ErrFormat},
		{"bad base64", b, "v1:***", ErrFormat},
		{"too short", b, "v1:AAAA", ErrFormat},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := tc.box.Decrypt(tc.value); !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestNewEmptyKey(t *testing.T) {
	if _, err := New(""); err == nil {
		t.Error("empty key accepted")
	}
}
