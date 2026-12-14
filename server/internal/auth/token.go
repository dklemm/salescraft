package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"time"
)

// tokenBytes is the size of every secret token (sessions, invites, password links): 256 random bits.
const tokenBytes = 32

// tokenLen is a token's length as text: unpadded base64url of tokenBytes.
var tokenLen = base64.RawURLEncoding.EncodedLen(tokenBytes)

// newToken returns a fresh random token as text, and its SHA-256, which is all the database keeps.
func newToken() (token string, hash []byte, err error) {
	raw := make([]byte, tokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, fmt.Errorf("auth: token: %w", err)
	}
	token = base64.RawURLEncoding.EncodeToString(raw)
	return token, hashToken(token), nil
}

// hashToken is the SHA-256 of a token's text.
func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// ParseToken checks that s has the form of a token (unpadded base64url of 32 bytes, in its one
// canonical spelling) and returns its hash. Anything else is no token.
func ParseToken(s string) (hash []byte, ok bool) {
	if len(s) != tokenLen {
		return nil, false
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(s)
	if err != nil || len(raw) != tokenBytes {
		return nil, false
	}
	return hashToken(s), true
}

// Cookie names. Over HTTPS they carry the __Host- prefix, which browsers accept only for cookies that
// are Secure, have Path=/ and no Domain: no other host (a sibling workspace's subdomain) can set or
// replace them.
const (
	sessionCookie = "crm_session"
	csrfCookie    = "crm_csrf"
	hostPrefix    = "__Host-"
)

// HeaderCSRF is the request header that carries the CSRF token on cookie-authenticated writes.
const HeaderCSRF = "X-CSRF-Token"

// Cookies builds and reads the session cookie and the CSRF cookie. Secure is false only where the
// workspace is served over plain HTTP (local development and tests).
type Cookies struct {
	Secure bool
}

// SessionName is the session cookie's name.
func (c Cookies) SessionName() string { return c.name(sessionCookie) }

// CSRFName is the CSRF cookie's name.
func (c Cookies) CSRFName() string { return c.name(csrfCookie) }

func (c Cookies) name(base string) string {
	if c.Secure {
		return hostPrefix + base
	}
	return base
}

// Session is the session cookie: HttpOnly, Secure over HTTPS, SameSite=Lax, for the whole host the
// request came to (no Domain: it is never sent to another workspace's subdomain), living until the
// session expires.
func (c Cookies) Session(token string, expires, now time.Time) *http.Cookie {
	return c.cookie(c.SessionName(), token, expires, now, true)
}

// CSRF is the cookie that hands the CSRF token to the web app, which sends it back in the
// X-CSRF-Token header. Readable by scripts on the page (not HttpOnly); otherwise like the session cookie.
func (c Cookies) CSRF(token string, expires, now time.Time) *http.Cookie {
	return c.cookie(c.CSRFName(), token, expires, now, false)
}

// Clear returns cookies that remove both.
func (c Cookies) Clear() []*http.Cookie {
	return []*http.Cookie{
		{Name: c.SessionName(), Path: "/", MaxAge: -1, HttpOnly: true, Secure: c.Secure, SameSite: http.SameSiteLaxMode}, //nolint:gosec // G124: Secure is false only where workspaces are served over plain HTTP (Origins.Secure)
		{Name: c.CSRFName(), Path: "/", MaxAge: -1, Secure: c.Secure, SameSite: http.SameSiteLaxMode},                    //nolint:gosec // G124: readable by the page on purpose (it sends the token back); Secure as above
	}
}

func (c Cookies) cookie(name, value string, expires, now time.Time, httpOnly bool) *http.Cookie {
	maxAge := max(int(expires.Sub(now)/time.Second), 1)
	return &http.Cookie{ //nolint:gosec // G124: Secure is false only over plain HTTP (Origins.Secure); the CSRF cookie is readable by the page on purpose
		Name: name, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: httpOnly, Secure: c.Secure, SameSite: http.SameSiteLaxMode,
	}
}

// SessionToken returns the session token the request's cookies carry, if one of them is a
// well-formed session cookie.
func (c Cookies) SessionToken(r *http.Request) (string, bool) {
	for _, ck := range r.CookiesNamed(c.SessionName()) {
		if _, ok := ParseToken(ck.Value); ok {
			return ck.Value, true
		}
	}
	return "", false
}

// csrfToken is the CSRF token of a session: an HMAC of the session token's hash under the session key
// (OWASP CSRF Prevention Cheat Sheet, "Signed Double-Submit Cookie"). It is bound to the session, so a
// cookie planted by someone else never matches, and it reveals nothing about the session token.
func csrfToken(key, sessionHash []byte) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("crm csrf v1\x00"))
	mac.Write(sessionHash)
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// checkCSRF reports whether sent is the session's CSRF token, comparing in constant time.
func checkCSRF(key, sessionHash []byte, sent string) bool {
	return hmac.Equal([]byte(sent), []byte(csrfToken(key, sessionHash)))
}
