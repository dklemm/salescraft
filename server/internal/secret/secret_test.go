package secret_test

import (
	"bytes"
	"crypto/sha256"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/secret"
)

func TestNewParsesBack(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		prefix := rapid.SampledFrom([]string{"", "crm_at_", "crmc_", "crm_oa_", "crm_or_", "crm_oc_"}).Draw(t, "prefix")
		s, hash := secret.New(prefix)
		if !strings.HasPrefix(s, prefix) || len(s) != len(prefix)+secret.BodyLen {
			t.Fatalf("New(%q) = %q", prefix, s)
		}
		got, ok := secret.Parse(prefix, s)
		if !ok || !bytes.Equal(got, hash) {
			t.Fatalf("Parse(New) = %x, %v; want %x", got, ok, hash)
		}
		want := sha256.Sum256([]byte(s))
		if !bytes.Equal(hash, want[:]) {
			t.Fatal("the hash is not the secret's SHA-256")
		}
		for _, other := range []string{"crm_at_", "crmc_", "crm_oa_", "crm_or_", "crm_oc_"} {
			if other != prefix && prefix != "" {
				if _, ok := secret.Parse(other, s); ok {
					t.Fatalf("a %q secret parsed as %q", prefix, other)
				}
			}
		}
	})
}

func TestNewIsFresh(t *testing.T) {
	a, _ := secret.New("p_")
	b, _ := secret.New("p_")
	if a == b {
		t.Fatal("two secrets are the same")
	}
}

func TestParseRefusesOtherSpellings(t *testing.T) {
	s, _ := secret.New("p_")
	body := s[len("p_"):]
	for name, in := range map[string]string{
		"no prefix":   body,
		"short":       s[:len(s)-1],
		"long":        s + "A",
		"padded":      s + "=",
		"std base64":  "p_" + strings.Repeat("+", secret.BodyLen),
		"empty":       "",
		"just prefix": "p_",
		// The last character carries 2 spare bits: a non-zero one is another spelling of the same bytes.
		"non-canonical": "p_" + strings.Repeat("A", secret.BodyLen-1) + "B",
	} {
		if _, ok := secret.Parse("p_", in); ok {
			t.Errorf("%s: Parse(%q) accepted", name, in)
		}
	}
}

func FuzzParse(f *testing.F) {
	s, _ := secret.New("p_")
	f.Add(s)
	f.Add("p_")
	f.Add("")
	f.Fuzz(func(t *testing.T, in string) {
		hash, ok := secret.Parse("p_", in)
		if !ok {
			return
		}
		if !strings.HasPrefix(in, "p_") || len(in) != len("p_")+secret.BodyLen || !bytes.Equal(hash, secret.Hash(in)) {
			t.Fatalf("Parse accepted %q", in)
		}
	})
}
