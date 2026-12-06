package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// Argon2Params are the argon2id cost parameters.
type Argon2Params struct {
	Memory  uint32 // KiB
	Time    uint32 // iterations
	Threads uint8
	SaltLen uint32
	KeyLen  uint32
}

// DefaultArgon2Params: m=64 MiB, t=2, p=2.
//
// RFC 9106 recommends m=64 MiB, t=3, p=4 for memory-constrained setups and
// OWASP's floor is m=19 MiB, t=2, p=1. bedocu targets small servers (often
// 1-2 vCPU), so we keep the RFC memory size (the main cost driver for GPU
// attackers), use 2 lanes to match a small CPU, and 2 passes to stay well
// above OWASP while keeping a login at roughly 50-100 ms. Concurrent hashes
// are capped by Hasher (see maxConcurrentHashes) so a login flood cannot
// exhaust memory.
var DefaultArgon2Params = Argon2Params{
	Memory:  64 * 1024,
	Time:    2,
	Threads: 2,
	SaltLen: 16,
	KeyLen:  32,
}

// maxConcurrentHashes bounds peak hashing memory to about 2 x Memory.
const maxConcurrentHashes = 2

var (
	// ErrInvalidHash is returned when an encoded hash cannot be parsed.
	ErrInvalidHash = errors.New("invalid password hash")
	// ErrPasswordTooShort is returned by ValidatePassword.
	ErrPasswordTooShort = errors.New("password too short")
	// ErrPasswordTooLong is returned by ValidatePassword.
	ErrPasswordTooLong = errors.New("password too long")
)

// MaxPasswordBytes bounds the hashing input to avoid wasting CPU on huge bodies.
const MaxPasswordBytes = 1024

// ValidatePassword checks the password length (in characters) against min.
func ValidatePassword(password string, minLen int) error {
	if len(password) > MaxPasswordBytes {
		return ErrPasswordTooLong
	}
	if utf8.RuneCountInString(password) < minLen {
		return fmt.Errorf("%w: at least %d characters required", ErrPasswordTooShort, minLen)
	}
	return nil
}

// Hasher hashes and verifies passwords with argon2id.
type Hasher struct {
	params Argon2Params
	sem    chan struct{}
	dummy  string // hash of a random password, used for timing equalization
}

// NewHasher returns a Hasher with the given parameters.
func NewHasher(p Argon2Params) *Hasher {
	h := &Hasher{params: p, sem: make(chan struct{}, maxConcurrentHashes)}
	pw := make([]byte, 16)
	_, _ = rand.Read(pw)
	dummy, err := h.Hash(base64.RawStdEncoding.EncodeToString(pw))
	if err != nil {
		panic(fmt.Sprintf("auth: dummy hash: %v", err)) // only fails if crypto/rand fails
	}
	h.dummy = dummy
	return h
}

// Hash returns a PHC-format encoded argon2id hash:
// $argon2id$v=19$m=65536,t=2,p=2$<salt>$<hash> (unpadded standard base64).
func (h *Hasher) Hash(password string) (string, error) {
	salt := make([]byte, h.params.SaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("read salt: %w", err)
	}
	key := h.derive([]byte(password), salt, h.params)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, h.params.Memory, h.params.Time, h.params.Threads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key)), nil
}

// Verify reports whether password matches encoded, in constant time.
func (h *Hasher) Verify(password, encoded string) (bool, error) {
	p, salt, key, err := decodeHash(encoded)
	if err != nil {
		return false, err
	}
	other := h.derive([]byte(password), salt, p)
	return subtle.ConstantTimeCompare(key, other) == 1, nil
}

// VerifyDummy burns the same time as a real Verify. Call it when the user does
// not exist so response timing does not reveal valid usernames.
func (h *Hasher) VerifyDummy(password string) {
	_, _ = h.Verify(password, h.dummy)
}

// NeedsRehash reports whether encoded was produced with parameters other than
// the Hasher's current ones (or cannot be parsed).
func (h *Hasher) NeedsRehash(encoded string) bool {
	p, salt, key, err := decodeHash(encoded)
	if err != nil {
		return true
	}
	return p.Memory != h.params.Memory || p.Time != h.params.Time || p.Threads != h.params.Threads ||
		len(salt) != int(h.params.SaltLen) || len(key) != int(h.params.KeyLen)
}

func (h *Hasher) derive(password, salt []byte, p Argon2Params) []byte {
	h.sem <- struct{}{}
	defer func() { <-h.sem }()
	return argon2.IDKey(password, salt, p.Time, p.Memory, p.Threads, p.KeyLen)
}

// decodeHash parses a PHC argon2id string. Parameters are bounded so a
// tampered DB row cannot make us allocate unbounded memory.
func decodeHash(encoded string) (Argon2Params, []byte, []byte, error) {
	var p Argon2Params
	parts := strings.Split(encoded, "$")
	// "", "argon2id", "v=19", "m=..,t=..,p=..", salt, hash
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return p, nil, nil, ErrInvalidHash
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return p, nil, nil, ErrInvalidHash
	}
	var threads uint32
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &p.Memory, &p.Time, &threads); err != nil {
		return p, nil, nil, ErrInvalidHash
	}
	if p.Memory < 8 || p.Memory > 1<<20 || p.Time < 1 || p.Time > 64 || threads < 1 || threads > 64 {
		return p, nil, nil, ErrInvalidHash
	}
	p.Threads = uint8(threads)
	salt, err := base64.RawStdEncoding.Strict().DecodeString(parts[4])
	if err != nil || len(salt) < 8 || len(salt) > 64 {
		return p, nil, nil, ErrInvalidHash
	}
	key, err := base64.RawStdEncoding.Strict().DecodeString(parts[5])
	if err != nil || len(key) < 16 || len(key) > 128 {
		return p, nil, nil, ErrInvalidHash
	}
	p.SaltLen = uint32(len(salt)) //nolint:gosec // bounded to 8..64 above
	p.KeyLen = uint32(len(key))   //nolint:gosec // bounded to 16..128 above
	return p, salt, key, nil
}
