package agent

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"strings"
)

// TokenPrefix starts every agent API token, so secret scanners (and people) recognise one, and the
// bearer authenticator knows which verifier reads it.
const TokenPrefix = "crm_at_"

// secretBytes is the randomness of a token: 256 bits.
const secretBytes = 32

// hintLen is how many of a token's last characters are kept to recognise it by.
const hintLen = 4

// encoding is unpadded base64url, read strictly: one spelling per token.
var encoding = base64.RawURLEncoding.Strict()

// NewToken is a fresh token (crm_at_ and 43 base64url characters), its SHA-256, which is all the
// database keeps, and its hint, its last 4 characters.
func NewToken() (token string, hash []byte, hint string) {
	raw := make([]byte, secretBytes)
	_, _ = rand.Read(raw) // crypto/rand.Read never fails
	token = TokenPrefix + encoding.EncodeToString(raw)
	return token, sum(token), token[len(token)-hintLen:]
}

// ParseToken checks that s has the form of an agent token (the prefix, then unpadded base64url of 32
// bytes in its one canonical spelling) and answers the hash it is looked up by. Anything else is no
// token.
func ParseToken(s string) (hash []byte, ok bool) {
	body, found := strings.CutPrefix(s, TokenPrefix)
	if !found || len(body) != encoding.EncodedLen(secretBytes) {
		return nil, false
	}
	if raw, err := encoding.DecodeString(body); err != nil || len(raw) != secretBytes {
		return nil, false
	}
	return sum(s), true
}

func sum(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}
