package oidc

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"

	"github.com/google/uuid"
)

// ClientSecretInfo is the HKDF info the key that seals providers' client secrets is derived from
// CRM_SESSION_KEY with (docs/SPEC.md §4.5): a key of its own, so nothing sealed under it opens with
// the session key's other uses, nor the other way round.
const ClientSecretInfo = "salescraft/oidc-client-secret/v1" //nolint:gosec // G101: a key derivation label, no credential

// ErrUnsealable is a sealed value that does not open: changed, sealed for another workspace, or under
// another key (CRM_SESSION_KEY was changed since).
var ErrUnsealable = errors.New("oidc: the sealed value does not open")

// Sealer seals and opens values with AES-256-GCM under a key derived from the session key by
// HKDF-SHA256 with its own info. The workspace id is the additional data, so a value sealed for one
// workspace never opens for another. A sealed value is the 12-byte nonce, then the ciphertext and its
// 16-byte tag.
type Sealer struct {
	aead cipher.AEAD
}

// NewSealer is the sealer of the key HKDF-SHA256 derives from sessionKey with info.
func NewSealer(sessionKey []byte, info string) *Sealer {
	// None of these fail: HKDF-SHA256 gives up to 8160 bytes, and AES-256-GCM takes any 32-byte key.
	key, err := hkdf.Key(sha256.New, sessionKey, nil, info, 32)
	if err != nil {
		panic(fmt.Sprintf("oidc: derive the sealing key: %v", err))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		panic(fmt.Sprintf("oidc: sealing key: %v", err))
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		panic(fmt.Sprintf("oidc: sealing cipher: %v", err))
	}
	return &Sealer{aead: aead}
}

// Seal is plaintext sealed for the workspace, under a fresh random nonce.
func (s *Sealer) Seal(workspace uuid.UUID, plaintext []byte) []byte {
	nonce := make([]byte, s.aead.NonceSize())
	_, _ = rand.Read(nonce) // crypto/rand.Read never fails
	return s.aead.Seal(nonce, nonce, plaintext, workspace[:])
}

// Open is the plaintext of a value sealed for the workspace under this sealer's key; anything else is
// ErrUnsealable.
func (s *Sealer) Open(workspace uuid.UUID, sealed []byte) ([]byte, error) {
	n := s.aead.NonceSize()
	if len(sealed) < n+s.aead.Overhead() {
		return nil, ErrUnsealable
	}
	plain, err := s.aead.Open(nil, sealed[:n], sealed[n:], workspace[:])
	if err != nil {
		return nil, ErrUnsealable
	}
	return plain, nil
}
