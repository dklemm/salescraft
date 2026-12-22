package oidc_test

// Sealing the providers' client secrets (docs/SPEC.md §4.5; docs/proposals/auth.md §3.1): AES-256-GCM
// under a key HKDF-SHA256 derives from CRM_SESSION_KEY, the workspace id as additional data. What was
// sealed opens again, and only for the same workspace under the same key and info, unchanged.

import (
	"bytes"
	"errors"
	"testing"

	"github.com/google/uuid"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/oidc"
)

func drawKey(t *rapid.T, label string) []byte {
	return rapid.SliceOfN(rapid.Byte(), 32, 64).Draw(t, label)
}

func drawWorkspace(t *rapid.T, label string) uuid.UUID {
	return uuid.UUID(rapid.SliceOfN(rapid.Byte(), 16, 16).Draw(t, label))
}

// R-4.5.21: a sealed value opens to what was sealed, and never shows it in the clear.
func TestSealRoundTrip(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := oidc.NewSealer(drawKey(t, "key"), oidc.ClientSecretInfo)
		ws := drawWorkspace(t, "workspace")
		plain := rapid.SliceOfN(rapid.Byte(), 0, 600).Draw(t, "plain")
		sealed := s.Seal(ws, plain)
		got, err := s.Open(ws, sealed)
		if err != nil || !bytes.Equal(got, plain) {
			t.Fatalf("opened %x, %v; want %x", got, err, plain)
		}
		if len(plain) >= 4 && bytes.Contains(sealed, plain) {
			t.Fatalf("the sealed value holds the plaintext")
		}
		if again := s.Seal(ws, plain); bytes.Equal(again, sealed) {
			t.Fatalf("sealing twice gave the same value: the nonce is not fresh")
		}
	})
}

// R-4.5.21: any changed byte, another workspace, another key or another info: the value does not open.
func TestSealRefusesWhatIsNotItsOwn(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		key := drawKey(t, "key")
		s := oidc.NewSealer(key, oidc.ClientSecretInfo)
		ws := drawWorkspace(t, "workspace")
		sealed := s.Seal(ws, rapid.SliceOfN(rapid.Byte(), 0, 100).Draw(t, "plain"))

		changed := bytes.Clone(sealed)
		i := rapid.IntRange(0, len(changed)-1).Draw(t, "at")
		changed[i] ^= rapid.ByteRange(1, 255).Draw(t, "flip")
		wantUnsealable(t, "a changed byte", s, ws, changed)
		wantUnsealable(t, "cut short", s, ws, sealed[:rapid.IntRange(0, len(sealed)-1).Draw(t, "cut")])

		other := drawWorkspace(t, "other workspace")
		if other != ws {
			wantUnsealable(t, "another workspace", s, other, sealed)
		}
		otherKey := drawKey(t, "other key")
		if !bytes.Equal(otherKey, key) {
			wantUnsealable(t, "another key", oidc.NewSealer(otherKey, oidc.ClientSecretInfo), ws, sealed)
		}
		wantUnsealable(t, "another info", oidc.NewSealer(key, "salescraft/other/v1"), ws, sealed)
	})
}

func wantUnsealable(t *rapid.T, what string, s *oidc.Sealer, ws uuid.UUID, sealed []byte) {
	if got, err := s.Open(ws, sealed); !errors.Is(err, oidc.ErrUnsealable) || got != nil {
		t.Fatalf("%s: opened %x, %v", what, got, err)
	}
}
