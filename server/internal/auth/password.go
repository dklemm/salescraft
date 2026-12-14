// Package auth is sign-in (docs/SPEC.md §4.5): password hashing, sessions in HTTP-only cookies bound
// to one workspace, CSRF tokens, login rate limits, invites that carry a role and line access, and
// one-time links to set or reset a password, sent by email.
//
// Every change it makes is a command run by the command layer (sign in, sign out, accept an invite,
// request and confirm a reset), so each writes its event in the workspace. What it does outside
// commands is authentication itself: checking a password or a session token, and keeping a session
// alive (its last_seen).
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// Password length limits, in characters (Unicode code points). No composition rules (docs/SPEC.md
// §4.5; OWASP Authentication Cheat Sheet, "Implement Proper Password Strength Controls").
const (
	MinPasswordLength = 12
	MaxPasswordLength = 128
)

// Argon2Params are argon2id's cost parameters.
type Argon2Params struct {
	// Memory in KiB.
	Memory uint32
	// Time is the number of passes.
	Time uint32
	// Threads is the degree of parallelism.
	Threads uint8
}

// DefaultArgon2Params are the parameters new hashes use: the OWASP Password Storage Cheat Sheet's
// minimum configuration for argon2id "m=19456 (19 MiB), t=2, p=1" (checked 2026-12-14,
// https://cheatsheetseries.owasp.org/cheatsheets/Password_Storage_Cheat_Sheet.html#argon2id). Hashes
// carry their parameters, so raising these later still verifies older hashes.
var DefaultArgon2Params = Argon2Params{Memory: 19456, Time: 2, Threads: 1}

// Salt and key lengths in bytes (RFC 9106 §3.1 recommends a 128-bit salt; a 256-bit tag).
const (
	saltLen = 16
	keyLen  = 32
)

// ErrPasswordLength is a password shorter than MinPasswordLength or longer than MaxPasswordLength.
var ErrPasswordLength = fmt.Errorf("a password has %d to %d characters", MinPasswordLength, MaxPasswordLength)

// errMalformedHash is a stored hash that is not one this package wrote: a bug or a corrupted row.
var errMalformedHash = errors.New("auth: malformed password hash")

// CheckPasswordLength refuses a password outside the length limits (ErrPasswordLength).
func CheckPasswordLength(password string) error {
	if !utf8.ValidString(password) {
		return ErrPasswordLength
	}
	if n := utf8.RuneCountInString(password); n < MinPasswordLength || n > MaxPasswordLength {
		return ErrPasswordLength
	}
	return nil
}

// HashPassword hashes a password with argon2id and DefaultArgon2Params into the PHC string format
// ($argon2id$v=19$m=…,t=…,p=…$salt$hash).
func HashPassword(password string) (string, error) {
	return hashPassword(password, DefaultArgon2Params)
}

func hashPassword(password string, p Argon2Params) (string, error) {
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("auth: salt: %w", err)
	}
	key := argon2.IDKey([]byte(password), salt, p.Time, p.Memory, p.Threads, keyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, p.Memory, p.Time, p.Threads,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key)), nil
}

// VerifyPassword reports whether password matches encoded, a hash from HashPassword, comparing in
// constant time. An error means encoded is not such a hash.
func VerifyPassword(encoded, password string) (bool, error) {
	p, salt, key, err := parseHash(encoded)
	if err != nil {
		return false, err
	}
	got := argon2.IDKey([]byte(password), salt, p.Time, p.Memory, p.Threads, uint32(len(key))) //nolint:gosec // G115: len(key) is at most the length of a stored hash, far below 2^32
	return subtle.ConstantTimeCompare(got, key) == 1, nil
}

// ParamsOf returns the parameters a hash was made with.
func ParamsOf(encoded string) (Argon2Params, error) {
	p, _, _, err := parseHash(encoded)
	return p, err
}

// Bounds on the parameters a stored hash may ask for, so a corrupted row cannot make verification
// allocate without limit.
const (
	maxMemory  = 1 << 21 // 2 GiB
	maxTime    = 64
	maxKeySalt = 1024
)

func parseHash(encoded string) (p Argon2Params, salt, key []byte, err error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" || parts[2] != fmt.Sprintf("v=%d", argon2.Version) {
		return Argon2Params{}, nil, nil, errMalformedHash
	}
	if n, serr := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &p.Memory, &p.Time, &p.Threads); serr != nil || n != 3 ||
		fmt.Sprintf("m=%d,t=%d,p=%d", p.Memory, p.Time, p.Threads) != parts[3] {
		return Argon2Params{}, nil, nil, errMalformedHash
	}
	if p.Memory < 8*uint32(p.Threads) || p.Memory > maxMemory || p.Time < 1 || p.Time > maxTime || p.Threads < 1 {
		return Argon2Params{}, nil, nil, errMalformedHash
	}
	salt, err = base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) < 8 || len(salt) > maxKeySalt {
		return Argon2Params{}, nil, nil, errMalformedHash
	}
	key, err = base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(key) < 16 || len(key) > maxKeySalt {
		return Argon2Params{}, nil, nil, errMalformedHash
	}
	return p, salt, key, nil
}

// dummyPassword is what dummyHash hashes. It is public (it is in this source), so a user without a
// password must never be checked against dummyHash as if it were theirs.
const dummyPassword = "not a password anyone has"

// dummyHash is verified against when a sign-in names no user, so that an unknown email takes as long
// as a wrong password (no user enumeration by timing).
var dummyHash = sync.OnceValue(func() string {
	h, err := HashPassword(dummyPassword)
	if err != nil {
		panic(err) // crypto/rand does not fail on supported platforms
	}
	return h
})
