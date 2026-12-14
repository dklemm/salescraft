package auth

import (
	"errors"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// cheap are argon2id parameters small enough for property tests; the format and the verification are
// the same as with the defaults.
var cheap = Argon2Params{Memory: 64, Time: 1, Threads: 1}

// R-4.5.1: passwords are hashed with argon2id and verify only with the password they were made from;
// every hash has its own salt.
func TestHashVerifyRoundTrip(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		pw := rapid.String().Draw(t, "password")
		other := rapid.String().Filter(func(s string) bool { return s != pw }).Draw(t, "other")
		h1, err := hashPassword(pw, cheap)
		if err != nil {
			t.Fatal(err)
		}
		h2, err := hashPassword(pw, cheap)
		if err != nil {
			t.Fatal(err)
		}
		if h1 == h2 {
			t.Fatal("two hashes of one password are equal: no salt")
		}
		if ok, err := VerifyPassword(h1, pw); err != nil || !ok {
			t.Fatalf("VerifyPassword(hash(%q), %q) = %v, %v", pw, pw, ok, err)
		}
		if ok, err := VerifyPassword(h1, other); err != nil || ok {
			t.Fatalf("VerifyPassword(hash(%q), %q) = %v, %v; want false", pw, other, ok, err)
		}
	})
}

// R-4.5.1: new hashes use the OWASP Password Storage Cheat Sheet's argon2id minimum m=19456 (19 MiB),
// t=2, p=1, recorded in the hash.
func TestDefaultParameters(t *testing.T) {
	if DefaultArgon2Params != (Argon2Params{Memory: 19456, Time: 2, Threads: 1}) {
		t.Errorf("DefaultArgon2Params = %+v", DefaultArgon2Params)
	}
	h, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Errorf("hash %q", h)
	}
	if p, perr := ParamsOf(h); perr != nil || p != DefaultArgon2Params {
		t.Errorf("ParamsOf = %+v, %v", p, perr)
	}
	if ok, verr := VerifyPassword(h, "correct horse battery staple"); verr != nil || !ok {
		t.Errorf("right password: %v, %v", ok, verr)
	}
	if ok, verr := VerifyPassword(h, "correct horse battery stapl"); verr != nil || ok {
		t.Errorf("wrong password: %v, %v", ok, verr)
	}
	// A hash made with other parameters still verifies: they are read from the hash.
	old, err := hashPassword("an older password hash", cheap)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := VerifyPassword(old, "an older password hash"); err != nil || !ok {
		t.Errorf("hash with other parameters: %v, %v", ok, err)
	}
}

// R-4.5.2: a password has 12 to 128 characters (code points, not bytes), and no composition rules.
func TestCheckPasswordLength(t *testing.T) {
	for _, tt := range []struct {
		pw string
		ok bool
	}{
		{strings.Repeat("a", 11), false},
		{strings.Repeat("a", 12), true},
		{strings.Repeat("a", 128), true},
		{strings.Repeat("a", 129), false},
		{strings.Repeat("ü", 12), true},  // 24 bytes, 12 characters
		{strings.Repeat("🔑", 128), true}, // 512 bytes, 128 characters
		{strings.Repeat("ü", 11), false}, // 22 bytes, 11 characters
		{"\xff" + strings.Repeat("a", 12), false},
		{"            ", true}, // no composition rules
	} {
		if err := CheckPasswordLength(tt.pw); (err == nil) != tt.ok || (err != nil && !errors.Is(err, ErrPasswordLength)) {
			t.Errorf("CheckPasswordLength(%q) = %v, want ok %v", tt.pw, err, tt.ok)
		}
	}
}

// A stored value that is not a hash of this package is an error, never a match.
func TestVerifyRefusesMalformedHashes(t *testing.T) {
	good, err := hashPassword("x", cheap)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(good, "$")
	for _, h := range []string{
		"", "plain", "$argon2i$v=19$m=64,t=1,p=1$" + parts[4] + "$" + parts[5],
		"$argon2id$v=16$m=64,t=1,p=1$" + parts[4] + "$" + parts[5],
		"$argon2id$v=19$m=64,t=1$" + parts[4] + "$" + parts[5],
		"$argon2id$v=19$m=64,t=1,p=1,x=2$" + parts[4] + "$" + parts[5],
		"$argon2id$v=19$m=99999999,t=1,p=1$" + parts[4] + "$" + parts[5],
		"$argon2id$v=19$m=64,t=0,p=1$" + parts[4] + "$" + parts[5],
		"$argon2id$v=19$m=64,t=1,p=0$" + parts[4] + "$" + parts[5],
		"$argon2id$v=19$m=64,t=1,p=1$!!$" + parts[5],
		"$argon2id$v=19$m=64,t=1,p=1$" + parts[4] + "$abc",
		good + "$",
	} {
		if ok, err := VerifyPassword(h, "x"); err == nil || ok {
			t.Errorf("VerifyPassword(%q) = %v, %v; want an error", h, ok, err)
		}
	}
}

// Parsing a stored hash never panics and never accepts parameters beyond the bounds.
func FuzzParseHash(f *testing.F) {
	good, err := hashPassword("x", cheap)
	if err != nil {
		f.Fatal(err)
	}
	f.Add(good)
	f.Add("$argon2id$v=19$m=1,t=1,p=255$AAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAA")
	f.Fuzz(func(t *testing.T, s string) {
		p, _, _, err := parseHash(s)
		if err != nil {
			return
		}
		if p.Memory > maxMemory || p.Time > maxTime || p.Time < 1 || p.Threads < 1 || p.Memory < 8*uint32(p.Threads) {
			t.Fatalf("accepted parameters %+v", p)
		}
	})
}
