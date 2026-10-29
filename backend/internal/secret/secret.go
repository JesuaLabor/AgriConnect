// Package secret encrypts small secrets (a tenant's AI API key) for storage. AES-256-GCM with a master key from the
// environment; a ciphertext is bound to its owner through the authenticated data, so a value copied to another record
// does not decrypt. Keys form a ring: the current key encrypts, previous keys still decrypt until rotation is done.
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
)

// ErrNotConfigured is returned when no master key is set: features that store secrets stay off.
var ErrNotConfigured = errors.New("secret storage is not configured")

// ErrUnknownKey is returned when a ciphertext was made with a key that is no longer in the ring.
var ErrUnknownKey = errors.New("the key that encrypted this value is no longer available")

// Sealed is an encrypted value as stored.
type Sealed struct {
	Ciphertext []byte
	Nonce      []byte
	Version    uint32 // fingerprint of the key that sealed it
}

// Ring holds the current key and any previous keys.
type Ring struct {
	current uint32
	keys    map[uint32]cipher.AEAD
}

func parseKey(b64 string) (cipher.AEAD, uint32, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
	if err != nil || len(raw) != 32 {
		return nil, 0, errors.New("a master key must be 32 random bytes, base64 encoded")
	}
	block, err := aes.NewCipher(raw)
	if err != nil {
		return nil, 0, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, 0, err
	}
	sum := sha256.Sum256(raw)
	return gcm, binary.BigEndian.Uint32(sum[:4]), nil
}

// NewRing builds a ring from the current master key and an optional previous one (both base64). An empty current key
// returns (nil, ErrNotConfigured).
func NewRing(currentB64, previousB64 string) (*Ring, error) {
	if strings.TrimSpace(currentB64) == "" {
		return nil, ErrNotConfigured
	}
	cur, ver, err := parseKey(currentB64)
	if err != nil {
		return nil, fmt.Errorf("AI_KEY_ENCRYPTION_KEY: %w", err)
	}
	r := &Ring{current: ver, keys: map[uint32]cipher.AEAD{ver: cur}}
	if strings.TrimSpace(previousB64) != "" {
		prev, pv, err := parseKey(previousB64)
		if err != nil {
			return nil, fmt.Errorf("AI_KEY_ENCRYPTION_KEY_PREVIOUS: %w", err)
		}
		r.keys[pv] = prev
	}
	return r, nil
}

// Seal encrypts plaintext for the owner named by aad.
func (r *Ring) Seal(plaintext []byte, aad string) (Sealed, error) {
	if r == nil {
		return Sealed{}, ErrNotConfigured
	}
	gcm := r.keys[r.current]
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return Sealed{}, err
	}
	return Sealed{Ciphertext: gcm.Seal(nil, nonce, plaintext, []byte(aad)), Nonce: nonce, Version: r.current}, nil
}

// Open decrypts a value for the owner named by aad.
func (r *Ring) Open(s Sealed, aad string) ([]byte, error) {
	if r == nil {
		return nil, ErrNotConfigured
	}
	gcm, ok := r.keys[s.Version]
	if !ok {
		return nil, ErrUnknownKey
	}
	if len(s.Nonce) != gcm.NonceSize() {
		return nil, errors.New("the stored value is damaged")
	}
	out, err := gcm.Open(nil, s.Nonce, s.Ciphertext, []byte(aad))
	if err != nil {
		return nil, errors.New("the stored value could not be decrypted")
	}
	return out, nil
}

// Current reports the fingerprint of the key that encrypts new values; a stored Version that differs needs re-sealing.
func (r *Ring) Current() uint32 {
	if r == nil {
		return 0
	}
	return r.current
}
