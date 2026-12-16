// Package secret makes and reads the bearer secrets crmd issues: sessions, invites and password links
// (no prefix), agent API tokens, capture tokens, OAuth codes and tokens (each with a prefix of its own,
// so secret scanners and people recognise one, and the bearer authenticator knows which verifier reads
// it). A secret is its prefix and 256 random bits as unpadded base64url; the database keeps only its
// SHA-256, so a copy of it authenticates nothing.
package secret

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"strings"
)

// Bytes is the randomness of every secret: 256 bits.
const Bytes = 32

// encoding is unpadded base64url, read strictly: one spelling per secret.
var encoding = base64.RawURLEncoding.Strict()

// BodyLen is a secret's length after its prefix: unpadded base64url of Bytes (43).
var BodyLen = encoding.EncodedLen(Bytes)

// New is a fresh secret with the prefix (and 43 base64url characters) and its SHA-256, which is all
// the database keeps.
func New(prefix string) (secret string, hash []byte) {
	raw := make([]byte, Bytes)
	_, _ = rand.Read(raw) // crypto/rand.Read never fails
	secret = prefix + encoding.EncodeToString(raw)
	return secret, Hash(secret)
}

// Parse checks that s has the form of a secret with the prefix (the prefix, then unpadded base64url
// of 32 bytes in its one canonical spelling) and answers the hash it is looked up by. Anything else is
// no secret of that kind.
func Parse(prefix, s string) (hash []byte, ok bool) {
	body, found := strings.CutPrefix(s, prefix)
	if !found || len(body) != BodyLen {
		return nil, false
	}
	if raw, err := encoding.DecodeString(body); err != nil || len(raw) != Bytes {
		return nil, false
	}
	return Hash(s), true
}

// Hash is the SHA-256 of a secret's text: what the database keeps and looks it up by.
func Hash(s string) []byte {
	h := sha256.Sum256([]byte(s))
	return h[:]
}
