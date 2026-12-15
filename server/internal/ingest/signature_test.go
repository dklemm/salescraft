package ingest_test

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/ingest"
)

// testSecret is a secret of the form a key's has.
const testSecret = "crmi_0123456789abcdefghijklmnopqrstuvwxyzABCDE"

// The scheme against an independent computation: hex(HMAC-SHA256(secret, timestamp "." body)).
func TestSignIsHMACOfTimestampAndBody(t *testing.T) {
	body := []byte(`{"events":[]}`)
	m := hmac.New(sha256.New, []byte(testSecret))
	m.Write([]byte("1765800000." + string(body)))
	want := hex.EncodeToString(m.Sum(nil))
	if got := ingest.Sign(testSecret, "1765800000", body); got != want {
		t.Errorf("Sign = %s, want %s", got, want)
	}
	if got := ingest.SignatureHeader(testSecret, "1765800000", body); got != "v1="+want {
		t.Errorf("SignatureHeader = %s", got)
	}
}

// A signed body verifies within the window, either way, up to its edge (docs/SPEC.md R-3.10.3).
func TestVerifyWithinWindow(t *testing.T) {
	now := time.Unix(1765800000, 0)
	body := []byte(`{"events":[{"id":"e1"}]}`)
	for _, skew := range []time.Duration{0, ingest.Window, -ingest.Window, time.Second, -time.Second} {
		ts := strconv.FormatInt(now.Add(skew).Unix(), 10)
		if err := ingest.Verify(testSecret, ts, ingest.SignatureHeader(testSecret, ts, body), body, now); err != nil {
			t.Errorf("skew %v: %v", skew, err)
		}
	}
	for _, skew := range []time.Duration{ingest.Window + time.Second, -ingest.Window - time.Second, time.Hour} {
		ts := strconv.FormatInt(now.Add(skew).Unix(), 10)
		err := ingest.Verify(testSecret, ts, ingest.SignatureHeader(testSecret, ts, body), body, now)
		if !errors.Is(err, ingest.ErrTimestampOutOfWindow) {
			t.Errorf("skew %v: %v, want ingest_timestamp_out_of_window", skew, err)
		}
	}
}

// Every refusal that is not the window is the same ingest_signature_invalid, whatever was wrong.
func TestVerifyRefusals(t *testing.T) {
	now := time.Unix(1765800000, 0)
	ts := "1765800000"
	body := []byte(`{"events":[]}`)
	good := ingest.SignatureHeader(testSecret, ts, body)
	other := ingest.SignatureHeader(testSecret+"x", ts, body)
	for name, tt := range map[string]struct{ secret, ts, sig string }{
		"wrong secret":            {testSecret + "x", ts, good},
		"signed with another":     {testSecret, ts, other},
		"no signature":            {testSecret, ts, ""},
		"no timestamp":            {testSecret, "", good},
		"timestamp not a number":  {testSecret, "17658e5", good},
		"negative timestamp":      {testSecret, "-1765800000", good},
		"timestamp too long":      {testSecret, "1765800000000", good},
		"unknown scheme only":     {testSecret, ts, "v0=" + strings.Repeat("ab", 32)},
		"short hex":               {testSecret, ts, "v1=abcd"},
		"not hex":                 {testSecret, ts, "v1=" + strings.Repeat("zz", 32)},
		"entry without a scheme":  {testSecret, ts, good + ",nonsense"},
		"too many signatures":     {testSecret, ts, strings.Repeat(good+",", ingest.MaxSignatures) + good},
		"timestamp other than ts": {testSecret, "1765800001", good},
	} {
		err := ingest.Verify(tt.secret, tt.ts, tt.sig, body, now)
		if !errors.Is(err, ingest.ErrSignatureInvalid) {
			t.Errorf("%s: %v, want ingest_signature_invalid", name, err)
		}
	}
	// Several signatures (and entries of later schemes) are allowed: one match is enough.
	sig := "v2=whatever, " + other + " ," + good
	if err := ingest.Verify(testSecret, ts, sig, body, now); err != nil {
		t.Errorf("several signatures, one matching: %v", err)
	}
}

// The property of §5: a signed body verifies; any changed byte of the body, the timestamp or the
// signature does not; a timestamp outside ±300 s does not either.
func TestVerifyProperty(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		secret := ingest.SecretPrefix + rapid.StringMatching(`[A-Za-z0-9_-]{43}`).Draw(t, "secret")
		body := rapid.SliceOfN(rapid.Byte(), 0, 512).Draw(t, "body")
		now := time.Unix(rapid.Int64Range(1_000_000_000, 4_000_000_000).Draw(t, "now"), 0)
		skew := rapid.Int64Range(-900, 900).Draw(t, "skew")
		ts := strconv.FormatInt(now.Unix()+skew, 10)
		sig := ingest.SignatureHeader(secret, ts, body)

		err := ingest.Verify(secret, ts, sig, body, now)
		inWindow := skew >= -300 && skew <= 300
		switch {
		case inWindow && err != nil:
			t.Fatalf("a signed body within the window: %v", err)
		case !inWindow && !errors.Is(err, ingest.ErrTimestampOutOfWindow):
			t.Fatalf("a signed body %d s off: %v, want out of window", skew, err)
		}

		if len(body) > 0 {
			changed := bytes.Clone(body)
			i := rapid.IntRange(0, len(body)-1).Draw(t, "i")
			changed[i] ^= rapid.ByteRange(1, 255).Draw(t, "flip")
			if err := ingest.Verify(secret, ts, sig, changed, now); !errors.Is(err, ingest.ErrSignatureInvalid) {
				t.Fatalf("a changed body byte: %v", err)
			}
		}
		extended := append(bytes.Clone(body), rapid.Byte().Draw(t, "extra"))
		if err := ingest.Verify(secret, ts, sig, extended, now); !errors.Is(err, ingest.ErrSignatureInvalid) {
			t.Fatalf("a longer body: %v", err)
		}
		hexSig := []byte(sig)
		j := rapid.IntRange(len("v1="), len(hexSig)-1).Draw(t, "j")
		hexSig[j] = "0123456789abcdef"[(strings.IndexByte("0123456789abcdef", hexSig[j])+rapid.IntRange(1, 15).Draw(t, "d"))%16]
		if err := ingest.Verify(secret, ts, string(hexSig), body, now); !errors.Is(err, ingest.ErrSignatureInvalid) {
			t.Fatalf("a changed signature digit: %v", err)
		}
		otherTS := strconv.FormatInt(now.Unix()+skew+rapid.Int64Range(1, 10).Draw(t, "dt"), 10)
		if err := ingest.Verify(secret, otherTS, sig, body, now); !errors.Is(err, ingest.ErrSignatureInvalid) {
			t.Fatalf("another timestamp than the one signed: %v", err)
		}
	})
}

// The signature header parser never panics; what it accepts is 1 to MaxSignatures entries, its v1
// values 32 bytes each.
func FuzzParseSignatures(f *testing.F) {
	f.Add("v1=" + strings.Repeat("ab", 32))
	f.Add("v1=" + strings.Repeat("ab", 32) + ", v2=x")
	f.Add("v1=,=,")
	f.Add(strings.Repeat("v1=00,", 20))
	f.Fuzz(func(t *testing.T, header string) {
		sigs, ok := ingest.ParseSignatures(header)
		if !ok {
			if sigs != nil {
				t.Fatalf("refused with signatures %v", sigs)
			}
			return
		}
		if len(sigs) == 0 || len(sigs) > ingest.MaxSignatures || strings.Count(header, ",") >= ingest.MaxSignatures {
			t.Fatalf("accepted %d signatures from %q", len(sigs), header)
		}
		for _, s := range sigs {
			if len(s) != sha256.Size {
				t.Fatalf("a signature of %d bytes", len(s))
			}
			if !strings.Contains(header, "v1="+hex.EncodeToString(s)) && !strings.Contains(strings.ToLower(header), hex.EncodeToString(s)) {
				t.Fatalf("signature %x not in %q", s, header)
			}
		}
	})
}

// The timestamp parser never panics and accepts exactly 1 to 12 decimal digits.
func FuzzParseTimestamp(f *testing.F) {
	f.Add("1765800000")
	f.Add("")
	f.Add("+1")
	f.Add("999999999999")
	f.Fuzz(func(t *testing.T, header string) {
		at, ok := ingest.ParseTimestamp(header)
		digits := header != "" && len(header) <= 12 && strings.Trim(header, "0123456789") == ""
		if ok != digits {
			t.Fatalf("ParseTimestamp(%q) ok = %v", header, ok)
		}
		if ok && strconv.FormatInt(at.Unix(), 10) != strings.TrimLeft(header, "0") && at.Unix() != 0 {
			t.Fatalf("ParseTimestamp(%q) = %d", header, at.Unix())
		}
	})
}

// A secret is derived again from the same inputs, and from no others: another server key, salt,
// workspace or key id gives another secret (docs/SPEC.md R-3.10.2; docs/assumptions/inbound.md#a6).
func TestSecretDerivation(t *testing.T) {
	if ingest.NewSecrets(nil) != nil {
		t.Error("NewSecrets(nil) is not nil: ingest would be on without a key")
	}
	var off *ingest.Secrets
	if _, err := off.Secret(uuid.New(), uuid.New(), make([]byte, ingest.SaltBytes)); !errors.Is(err, ingest.ErrNotConfigured) {
		t.Errorf("Secret without a server key: %v", err)
	}
	if _, err := ingest.NewSecrets([]byte("k")).Secret(uuid.New(), uuid.New(), []byte("short")); err == nil {
		t.Error("Secret with a short salt succeeded")
	}
	rapid.Check(t, func(t *rapid.T) {
		master := rapid.SliceOfN(rapid.Byte(), 32, 64).Draw(t, "master")
		salt := rapid.SliceOfN(rapid.Byte(), ingest.SaltBytes, ingest.SaltBytes).Draw(t, "salt")
		var ws, key uuid.UUID
		copy(ws[:], rapid.SliceOfN(rapid.Byte(), 16, 16).Draw(t, "ws"))
		copy(key[:], rapid.SliceOfN(rapid.Byte(), 16, 16).Draw(t, "key"))
		s := ingest.NewSecrets(master)
		secret, err := s.Secret(ws, key, salt)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(secret, ingest.SecretPrefix) || len(secret) != len(ingest.SecretPrefix)+43 {
			t.Fatalf("secret %q is not crmi_ and 43 characters", secret)
		}
		again, _ := ingest.NewSecrets(master).Secret(ws, key, salt)
		if again != secret {
			t.Fatal("the same inputs derived another secret")
		}
		otherMaster := bytes.Clone(master)
		otherMaster[0] ^= 1
		otherSalt := bytes.Clone(salt)
		otherSalt[rapid.IntRange(0, ingest.SaltBytes-1).Draw(t, "i")] ^= 1
		otherWS, otherKey := ws, key
		otherWS[15] ^= 1
		otherKey[0] ^= 1
		for name, got := range map[string]func() (string, error){
			"server key": func() (string, error) { return ingest.NewSecrets(otherMaster).Secret(ws, key, salt) },
			"salt":       func() (string, error) { return s.Secret(ws, key, otherSalt) },
			"workspace":  func() (string, error) { return s.Secret(otherWS, key, salt) },
			"key":        func() (string, error) { return s.Secret(ws, otherKey, salt) },
		} {
			if o, _ := got(); o == secret {
				t.Fatalf("another %s derived the same secret", name)
			}
		}
	})
}
