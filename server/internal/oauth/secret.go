package oauth

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"

	"github.com/chaordic-io/crm/server/internal/secret"
)

// The prefixes of the secrets crmd issues, so secret scanners (and people) recognise one and the
// bearer authenticator knows which verifier reads it.
const (
	// AccessTokenPrefix starts an access token: what an MCP client sends as `Authorization: Bearer`.
	AccessTokenPrefix = "crm_oa_"
	// RefreshTokenPrefix starts a refresh token, which only the token endpoint takes.
	RefreshTokenPrefix = "crm_or_"
	// CodePrefix starts an authorisation code, which only the token endpoint takes, once.
	CodePrefix = "crm_oc_"
)

// newSecret is a fresh secret with the prefix and its SHA-256 (package secret).
func newSecret(prefix string) (s string, hash []byte) { return secret.New(prefix) }

// ParseSecret checks that s has the form of a secret with the prefix (the prefix, then unpadded
// base64url of 32 bytes in its one canonical spelling) and answers the hash it is looked up by.
// Anything else is no secret of that kind.
func ParseSecret(prefix, s string) (hash []byte, ok bool) { return secret.Parse(prefix, s) }

// encoding is unpadded base64url, read strictly: one spelling per challenge.
var encoding = base64.RawURLEncoding.Strict()

// The bounds of a PKCE code verifier (RFC 7636 §4.1).
const (
	minVerifier = 43
	maxVerifier = 128
)

// ValidVerifier reports whether v is a PKCE code verifier: 43 to 128 of the unreserved characters
// A–Z, a–z, 0–9, "-", ".", "_", "~".
func ValidVerifier(v string) bool {
	if len(v) < minVerifier || len(v) > maxVerifier {
		return false
	}
	for i := range len(v) {
		c := v[i]
		ok := 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || c == '-' || c == '.' || c == '_' || c == '~'
		if !ok {
			return false
		}
	}
	return true
}

// Challenge is the S256 code challenge of a verifier: base64url, unpadded, of its SHA-256.
func Challenge(verifier string) string {
	h := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(h[:])
}

// ValidChallenge reports whether c has the form of an S256 challenge: 43 base64url characters.
func ValidChallenge(c string) bool {
	if len(c) != encoding.EncodedLen(sha256.Size) {
		return false
	}
	_, err := encoding.DecodeString(c)
	return err == nil
}

// VerifyPKCE reports whether the verifier is a valid one whose S256 challenge is the challenge,
// compared in constant time.
func VerifyPKCE(verifier, challenge string) bool {
	if !ValidVerifier(verifier) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(Challenge(verifier)), []byte(challenge)) == 1
}
