package capture

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"strings"
)

// TokenPrefix starts every capture token, so secret scanners (and people) recognise one, and the
// bearer authenticator knows which verifier reads it.
const TokenPrefix = "crmc_"

// tokenBytes is the randomness of a token: 256 bits.
const tokenBytes = 32

// tokenBody is the length of a token after its prefix: unpadded base64url of tokenBytes (43).
var tokenBody = base64.RawURLEncoding.EncodedLen(tokenBytes)

// hintLen is how many of a token's last characters are kept to recognise it by.
const hintLen = 4

// NewToken is a fresh token (crmc_ and 43 base64url characters), its SHA-256, which is all the database
// keeps, and its hint, the last 4 characters.
func NewToken() (token string, hash []byte, hint string) {
	raw := make([]byte, tokenBytes)
	_, _ = rand.Read(raw) // crypto/rand.Read never fails
	token = TokenPrefix + base64.RawURLEncoding.EncodeToString(raw)
	return token, hashOf(token), token[len(token)-hintLen:]
}

// ParseToken checks that s has the form of a capture token (the prefix, then unpadded base64url of 32
// bytes in its one canonical spelling) and returns the hash it is looked up by. Anything else is no
// token.
func ParseToken(s string) (hash []byte, ok bool) {
	body, found := strings.CutPrefix(s, TokenPrefix)
	if !found || len(body) != tokenBody {
		return nil, false
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(body)
	if err != nil || len(raw) != tokenBytes {
		return nil, false
	}
	return hashOf(s), true
}

func hashOf(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}
