// Package secretbox encrypts small secrets stored in the database (the
// client secrets of SSO providers added in the GUI) with a key from
// BEDOCU_SECRET_KEY. AES-256-GCM, key = SHA-256 of the configured string;
// a sealed value is "v1:" + base64(nonce ‖ ciphertext).
package secretbox

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

// prefix marks the format version of a sealed value.
const prefix = "v1:"

var (
	// ErrFormat: the value is not a sealed secret of a known format.
	ErrFormat = errors.New("secretbox: unknown format")
	// ErrDecrypt: the value doesn't open with this key (other key, or
	// tampered).
	ErrDecrypt = errors.New("secretbox: cannot decrypt (wrong key or tampered value)")
)

// Box seals and opens secrets with one key.
type Box struct {
	aead cipher.AEAD
}

// New returns a box for key (any non-empty string; its SHA-256 is the
// AES-256 key).
func New(key string) (*Box, error) {
	if key == "" {
		return nil, errors.New("secretbox: empty key")
	}
	sum := sha256.Sum256([]byte(key))
	block, err := aes.NewCipher(sum[:])
	if err != nil {
		return nil, fmt.Errorf("secretbox: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("secretbox: %w", err)
	}
	return &Box{aead: aead}, nil
}

// Encrypt seals plain with a fresh random nonce.
func (b *Box) Encrypt(plain string) (string, error) {
	nonce := make([]byte, b.aead.NonceSize(), b.aead.NonceSize()+len(plain)+b.aead.Overhead())
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("secretbox: nonce: %w", err)
	}
	sealed := b.aead.Seal(nonce, nonce, []byte(plain), nil)
	return prefix + base64.RawStdEncoding.EncodeToString(sealed), nil
}

// Decrypt opens a value Encrypt made. Errors: ErrFormat, ErrDecrypt.
func (b *Box) Decrypt(sealed string) (string, error) {
	rest, ok := strings.CutPrefix(sealed, prefix)
	if !ok {
		return "", ErrFormat
	}
	raw, err := base64.RawStdEncoding.DecodeString(rest)
	if err != nil || len(raw) < b.aead.NonceSize()+b.aead.Overhead() {
		return "", ErrFormat
	}
	n := b.aead.NonceSize()
	plain, err := b.aead.Open(nil, raw[:n], raw[n:], nil)
	if err != nil {
		return "", ErrDecrypt
	}
	return string(plain), nil
}
