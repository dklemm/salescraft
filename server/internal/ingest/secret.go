package ingest

import (
	"bytes"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/base64"
	"fmt"

	"github.com/google/uuid"
)

// SecretPrefix starts every signing secret, so one is recognised where it should not be (a log, a
// repository): "crmi_" and 43 base64url characters (32 bytes).
const SecretPrefix = "crmi_"

// SaltBytes is the length of a key's random salt.
const SaltBytes = 32

// secretBytes is the length of a derived secret before encoding.
const secretBytes = 32

// derivationInfo starts the HKDF info of every secret: the scheme's version, then the workspace's and
// the key's ids, so a secret is bound to its key and no other.
const derivationInfo = "crm ingest v1"

// Secrets derives the ingest keys' signing secrets from the server's ingest key (CRM_INGEST_KEY). A nil
// *Secrets is a server without one: ingest is off and Secret answers ErrNotConfigured.
type Secrets struct {
	master []byte
}

// NewSecrets derives from master, the configured CRM_INGEST_KEY; nil when it is empty (ingest is off).
func NewSecrets(master []byte) *Secrets {
	if len(master) == 0 {
		return nil
	}
	return &Secrets{master: bytes.Clone(master)}
}

// Secret is the signing secret of the workspace's key with this id and salt:
// SecretPrefix + base64url(HKDF-SHA256(CRM_INGEST_KEY, salt, "crm ingest v1" ‖ workspace ‖ key, 32)).
// The same inputs always give the same secret, so it is derived again for every request and never
// stored.
func (s *Secrets) Secret(workspace, key uuid.UUID, salt []byte) (string, error) {
	if s == nil {
		return "", ErrNotConfigured
	}
	if len(salt) != SaltBytes {
		return "", fmt.Errorf("ingest: a salt of %d bytes, want %d", len(salt), SaltBytes)
	}
	info := make([]byte, 0, len(derivationInfo)+2*len(uuid.UUID{}))
	info = append(info, derivationInfo...)
	info = append(info, workspace[:]...)
	info = append(info, key[:]...)
	b, err := hkdf.Key(sha256.New, s.master, salt, string(info), secretBytes)
	if err != nil {
		return "", fmt.Errorf("ingest: derive the secret: %w", err)
	}
	return SecretPrefix + base64.RawURLEncoding.EncodeToString(b), nil
}

// hint is the part of a secret shown to recognise it: its last 4 characters.
func hint(secret string) string { return secret[len(secret)-4:] }
