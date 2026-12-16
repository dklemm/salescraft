package agent

import "github.com/chaordic-io/crm/server/internal/secret"

// TokenPrefix starts every agent API token, so secret scanners (and people) recognise one, and the
// bearer authenticator knows which verifier reads it.
const TokenPrefix = "crm_at_"

// hintLen is how many of a token's last characters are kept to recognise it by.
const hintLen = 4

// NewToken is a fresh token (crm_at_ and 43 base64url characters), its SHA-256, which is all the
// database keeps, and its hint, its last 4 characters.
func NewToken() (token string, hash []byte, hint string) {
	token, hash = secret.New(TokenPrefix)
	return token, hash, token[len(token)-hintLen:]
}

// ParseToken checks that s has the form of an agent token (the prefix, then unpadded base64url of 32
// bytes in its one canonical spelling) and answers the hash it is looked up by. Anything else is no
// token.
func ParseToken(s string) (hash []byte, ok bool) {
	return secret.Parse(TokenPrefix, s)
}
