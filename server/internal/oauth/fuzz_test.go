package oauth_test

// Fuzz tests of what the OAuth server parses from clients (docs/proposals/agents.md §5 "OAuth"): the
// secrets a client presents (bearer tokens, codes, refresh tokens), the WWW-Authenticate challenge it
// reads back (round-tripped through the MCP SDK's parser), PKCE, redirect URIs, scopes and names.

import (
	"encoding/base64"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/oauthex"

	"github.com/chaordic-io/crm/server/internal/oauth"
)

// A secret parses only in its one form: its prefix and 43 base64url characters, which encode it back
// to itself; its hash is SHA-256 sized. A secret of one kind is never one of another.
func FuzzParseSecret(f *testing.F) {
	f.Add(oauth.AccessTokenPrefix + strings.Repeat("A", 43))
	f.Add(oauth.RefreshTokenPrefix + strings.Repeat("_", 43))
	f.Add(oauth.CodePrefix + strings.Repeat("-", 42) + "B")
	f.Add("crm_at_" + strings.Repeat("a", 43))
	f.Add(oauth.AccessTokenPrefix + strings.Repeat("A", 42) + "=")
	f.Add("")
	f.Fuzz(func(t *testing.T, s string) {
		kinds := 0
		for _, prefix := range []string{oauth.AccessTokenPrefix, oauth.RefreshTokenPrefix, oauth.CodePrefix} {
			hash, ok := oauth.ParseSecret(prefix, s)
			if !ok {
				continue
			}
			kinds++
			if len(hash) != 32 || len(s) != len(prefix)+43 || !strings.HasPrefix(s, prefix) {
				t.Fatalf("%q parsed as %s with a hash of %d bytes", s, prefix, len(hash))
			}
			// Only the canonical spelling parses: it encodes back to itself.
			raw, err := base64.RawURLEncoding.DecodeString(s[len(prefix):])
			if err != nil || base64.RawURLEncoding.EncodeToString(raw) != s[len(prefix):] {
				t.Fatalf("%q is not canonical", s)
			}
		}
		if kinds > 1 {
			t.Fatalf("%q is a secret of %d kinds", s, kinds)
		}
	})
}

// The challenge, for any metadata URL and error code, is one Bearer challenge the SDK's parser reads
// back exactly (control characters other than tab dropped, as a header cannot hold them).
func FuzzChallengeHeader(f *testing.F) {
	f.Add("https://acme.crm.example/.well-known/oauth-protected-resource/mcp", "")
	f.Add("http://127.0.0.1:8080/.well-known/oauth-protected-resource/mcp", "invalid_token")
	f.Add(`https://x/"quoted"\back`, "insufficient_scope")
	f.Add("a,b=c", "e\"f")
	f.Fuzz(func(t *testing.T, metadataURL, errorCode string) {
		if !utf8.ValidString(metadataURL) || !utf8.ValidString(errorCode) {
			t.Skip("a header value is text")
		}
		h := oauth.ChallengeHeader(metadataURL, errorCode)
		if strings.ContainsAny(h, "\r\n\x00") {
			t.Fatalf("a header that splits: %q", h)
		}
		cs, err := oauthex.ParseWWWAuthenticate([]string{h})
		if err != nil || len(cs) != 1 || cs[0].Scheme != "bearer" {
			t.Fatalf("%q: %+v %v", h, cs, err)
		}
		clean := func(s string) string {
			return strings.Map(func(r rune) rune {
				if (r < 0x20 && r != '\t') || r == 0x7f {
					return -1
				}
				return r
			}, s)
		}
		p := cs[0].Params
		if p["resource_metadata"] != clean(metadataURL) || p["scope"] != "crm:read crm:write" || p["error"] != clean(errorCode) {
			t.Fatalf("%q read back as %v", h, p)
		}
	})
}

// A verifier verifies against its own challenge exactly when it is a valid verifier, and against no
// other challenge; checking never panics on what a client sends.
func FuzzPKCE(f *testing.F) {
	f.Add(strings.Repeat("a", 43), "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM")
	f.Add("dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk", "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM")
	f.Add("short", "")
	f.Fuzz(func(t *testing.T, verifier, challenge string) {
		if got := oauth.VerifyPKCE(verifier, oauth.Challenge(verifier)); got != oauth.ValidVerifier(verifier) {
			t.Fatalf("%q against its own challenge: %v", verifier, got)
		}
		if !oauth.ValidChallenge(oauth.Challenge(verifier)) {
			t.Fatalf("the challenge of %q is not valid", verifier)
		}
		if oauth.VerifyPKCE(verifier, challenge) && challenge != oauth.Challenge(verifier) {
			t.Fatalf("%q verified against %q", verifier, challenge)
		}
	})
}

// A redirect URI a client may register matches itself, and whatever matches a valid one is valid too:
// no match ever lets a browser go to a URI no client could register.
func FuzzRedirect(f *testing.F) {
	f.Add("https://claude.ai/api/mcp/auth_callback", "https://claude.ai/api/mcp/auth_callback")
	f.Add("http://127.0.0.1/cb", "http://127.0.0.1:9000/cb")
	f.Add("http://localhost:1/cb", "http://localhost:2/cb#x")
	f.Add("cursor://a/b", "cursor://a/b")
	f.Fuzz(func(t *testing.T, registered, given string) {
		valid := oauth.CheckRedirectURI(registered) == ""
		if valid && !oauth.RedirectMatches(registered, registered) {
			t.Fatalf("%q does not match itself", registered)
		}
		if valid && oauth.RedirectMatches(registered, given) && oauth.CheckRedirectURI(given) != "" {
			t.Fatalf("%q matches %q, which is no valid redirect URI", registered, given)
		}
		_ = oauth.RedirectHost(given)
	})
}

// A scope parameter asks for crm:read alone or with crm:write, never for anything else, and is refused
// only when it names neither.
func FuzzScopes(f *testing.F) {
	f.Add("crm:read crm:write")
	f.Add("crm:write")
	f.Add("offline_access")
	f.Add("")
	f.Fuzz(func(t *testing.T, param string) {
		got, ok := oauth.NormalScopes(param)
		known := strings.Contains(" "+strings.Join(strings.Fields(param), " ")+" ", " crm:read ") ||
			strings.Contains(" "+strings.Join(strings.Fields(param), " ")+" ", " crm:write ")
		if ok != (known || len(strings.Fields(param)) == 0) {
			t.Fatalf("%q: %v %v", param, got, ok)
		}
		if ok && strings.Join(got, " ") != "crm:read" && strings.Join(got, " ") != "crm:read crm:write" {
			t.Fatalf("%q asks for %v", param, got)
		}
	})
}

// A client's name is kept as valid UTF-8 without control characters, trimmed, at most 200 characters,
// and never empty while the fallback is not.
func FuzzClientName(f *testing.F) {
	f.Add("Claude Desktop", "client.example")
	f.Add("\x00\xff\n", "client.example")
	f.Add(strings.Repeat("ß", 250), "x")
	f.Fuzz(func(t *testing.T, name, fallback string) {
		if !strings.ContainsAny(fallback, "abcdefghijklmnopqrstuvwxyz") {
			t.Skip("the fallback is a host, which has letters")
		}
		got := oauth.ClientName(name, fallback)
		if !utf8.ValidString(got) || got == "" || utf8.RuneCountInString(got) > oauth.MaxClientName || strings.TrimSpace(got) != got {
			t.Fatalf("%q: %q", name, got)
		}
		for _, r := range got {
			if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) {
				t.Fatalf("%q keeps a control character: %q", name, got)
			}
		}
	})
}
