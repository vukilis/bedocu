// Package totp implements time-based one-time passwords (RFC 6238:
// HMAC-SHA1, 30 s steps, 6 digits) and the recovery codes of the TOTP
// second factor (v5.1.0, decided 2026-12-17). Stdlib only.
package totp

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // RFC 6238 / authenticator apps use HMAC-SHA1
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	// Period is the length of one time step.
	Period = 30 * time.Second
	// Digits is the length of a code.
	Digits = 6
	// Skew is how many steps before and after the current one are accepted.
	Skew = 1
	// SecretBytes is the length of a generated secret.
	SecretBytes = 20
	// Issuer names the app in authenticator apps.
	Issuer = "bedocu"
	// RecoveryCodes is how many recovery codes a user gets.
	RecoveryCodes = 10
)

// enc is base32 without padding (what authenticator apps expect).
var enc = base32.StdEncoding.WithPadding(base32.NoPadding)

// NewSecret returns a fresh random secret, base32 without padding.
func NewSecret() (string, error) {
	b := make([]byte, SecretBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("totp secret: %w", err)
	}
	return enc.EncodeToString(b), nil
}

// decodeSecret accepts base32 with or without padding, any case, spaces.
func decodeSecret(secret string) ([]byte, error) {
	s := strings.ToUpper(strings.ReplaceAll(secret, " ", ""))
	s = strings.TrimRight(s, "=")
	b, err := enc.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("decode totp secret: %w", err)
	}
	return b, nil
}

// Step is the time step of t.
func Step(t time.Time) int64 { return t.Unix() / int64(Period/time.Second) }

// codeAt is the HOTP value of key at counter (RFC 4226).
func codeAt(key []byte, counter int64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(counter)) //nolint:gosec // steps are positive
	mac := hmac.New(sha1.New, key)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	v := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%0*d", Digits, v%1_000_000)
}

// Code returns the code of secret at t.
func Code(secret string, t time.Time) (string, error) {
	key, err := decodeSecret(secret)
	if err != nil {
		return "", err
	}
	return codeAt(key, Step(t)), nil
}

// Validate checks code against secret at now (±Skew steps) and returns the
// step it matched; a step at or below after is refused (replay
// protection: pass the last accepted step, 0 for none).
func Validate(secret, code string, now time.Time, after int64) (int64, bool) {
	code = strings.ReplaceAll(strings.TrimSpace(code), " ", "")
	if len(code) != Digits {
		return 0, false
	}
	key, err := decodeSecret(secret)
	if err != nil {
		return 0, false
	}
	cur := Step(now)
	for d := -Skew; d <= Skew; d++ {
		s := cur + int64(d)
		if s <= after || s < 0 {
			continue
		}
		if subtle.ConstantTimeCompare([]byte(codeAt(key, s)), []byte(code)) == 1 {
			return s, true
		}
	}
	return 0, false
}

// URI is the otpauth:// URI an authenticator app scans:
// otpauth://totp/bedocu:<account>?secret=…&issuer=bedocu&algorithm=SHA1&digits=6&period=30.
func URI(account, secret string) string {
	label := url.PathEscape(Issuer + ":" + account)
	q := "secret=" + secret + "&issuer=" + url.QueryEscape(Issuer) +
		"&algorithm=SHA1&digits=" + fmt.Sprint(Digits) + "&period=" + fmt.Sprint(int(Period/time.Second))
	return "otpauth://totp/" + label + "?" + q
}

// recoveryAlphabet has no look-alikes (no 0/o, 1/l/i).
const recoveryAlphabet = "abcdefghjkmnpqrstuvwxyz23456789"

// NewRecoveryCodes returns RecoveryCodes fresh codes "xxxxx-xxxxx".
func NewRecoveryCodes() ([]string, error) {
	out := make([]string, RecoveryCodes)
	buf := make([]byte, 10)
	for i := range out {
		if _, err := rand.Read(buf); err != nil {
			return nil, fmt.Errorf("recovery code: %w", err)
		}
		var b strings.Builder
		for j, c := range buf {
			if j == 5 {
				b.WriteByte('-')
			}
			// 256 % 31 bias is negligible next to 50 bits of entropy.
			b.WriteByte(recoveryAlphabet[int(c)%len(recoveryAlphabet)])
		}
		out[i] = b.String()
	}
	return out, nil
}

// NormalizeRecoveryCode lowercases a typed recovery code and drops spaces
// and dashes.
func NormalizeRecoveryCode(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if r == ' ' || r == '-' || r == '\t' {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// HashRecoveryCode is the stored SHA-256 of a (normalized) recovery code.
func HashRecoveryCode(code string) []byte {
	sum := sha256.Sum256([]byte(NormalizeRecoveryCode(code)))
	return sum[:]
}
