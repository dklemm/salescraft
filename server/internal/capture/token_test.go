package capture_test

import (
	"bytes"
	"crypto/sha256"
	"strings"
	"testing"

	"github.com/chaordic-io/crm/server/internal/capture"
)

// A new token is crmc_ and 43 base64url characters; it parses back to its own hash, and its hint is its
// last 4 characters. Two tokens differ.
func TestNewTokenParses(t *testing.T) {
	token, hash, hint := capture.NewToken()
	if !strings.HasPrefix(token, capture.TokenPrefix) || len(token) != len(capture.TokenPrefix)+43 {
		t.Fatalf("token %q is not crmc_ and 43 characters", token)
	}
	if hint != token[len(token)-4:] {
		t.Errorf("hint %q of %q", hint, token)
	}
	sum := sha256.Sum256([]byte(token))
	if !bytes.Equal(hash, sum[:]) {
		t.Error("the hash is not the SHA-256 of the token's text")
	}
	parsed, ok := capture.ParseToken(token)
	if !ok || !bytes.Equal(parsed, hash) {
		t.Errorf("ParseToken(%q) = %x, %v", token, parsed, ok)
	}
	if other, _, _ := capture.NewToken(); other == token {
		t.Error("two tokens are the same")
	}
}

// Only the canonical form is a token: the prefix, then exactly 43 characters of unpadded base64url
// whose last one carries no stray bits.
func TestParseTokenRefuses(t *testing.T) {
	token, _, _ := capture.NewToken()
	body := token[len(capture.TokenPrefix):]
	for _, s := range []string{
		"", "crmc_", body, "crmi_" + body, "CRMC_" + body, token + "A", token[:len(token)-1], token + "=",
		capture.TokenPrefix + strings.Repeat("+", 43), capture.TokenPrefix + strings.Repeat("A", 42) + "B", // B sets bits past the 256
	} {
		if _, ok := capture.ParseToken(s); ok {
			t.Errorf("ParseToken(%q) accepted it", s)
		}
	}
}

// ParseToken never panics, and what it accepts is exactly what it would issue: the prefix and 43
// characters, hashed as the text given.
func FuzzParseToken(f *testing.F) {
	token, _, _ := capture.NewToken()
	for _, s := range []string{token, "", "crmc_", "crmc_" + strings.Repeat("A", 43), "crmc_\x00"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		hash, ok := capture.ParseToken(s)
		if !ok {
			return
		}
		sum := sha256.Sum256([]byte(s))
		if len(s) != len(capture.TokenPrefix)+43 || !strings.HasPrefix(s, capture.TokenPrefix) || !bytes.Equal(hash, sum[:]) {
			t.Fatalf("ParseToken accepted %q", s)
		}
	})
}
