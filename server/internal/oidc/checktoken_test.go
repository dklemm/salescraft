package oidc_test

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"strings"
	"testing"
	"time"

	gooidc "github.com/coreos/go-oidc/v3/oidc"
	"github.com/go-jose/go-jose/v4"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/oidc"
)

const checkIssuer, checkClient, checkNonce = "https://idp.example/realms/acme", "crm", "the-nonce"

// fatalT is what signedTokens needs of a *testing.T or a *rapid.T.
type fatalT interface {
	Helper()
	Fatal(args ...any)
	Fatalf(format string, args ...any)
}

// signedTokens answers the time the tokens are checked at, and a function that signs the claims of a
// valid token, changed by change, and verifies it with go-oidc.
func signedTokens(t *testing.T) (now time.Time, sign func(t fatalT, change func(map[string]any)) *gooidc.IDToken) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, (&jose.SignerOptions{}).WithType("JWT"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	now = time.Now().Truncate(time.Second)
	verifier := gooidc.NewVerifier(checkIssuer, &gooidc.StaticKeySet{PublicKeys: []crypto.PublicKey{&key.PublicKey}},
		&gooidc.Config{ClientID: checkClient, Now: func() time.Time { return now }})
	return now, func(t fatalT, change func(map[string]any)) *gooidc.IDToken {
		t.Helper()
		claims := map[string]any{
			"iss": checkIssuer, "aud": checkClient, "sub": "sub-1", "nonce": checkNonce, "exp": now.Add(time.Hour).Unix(), "iat": now.Unix(),
			"email": " Alice@Example.com ", "email_verified": true, "name": "Alice Adams",
		}
		change(claims)
		payload, err := json.Marshal(claims)
		if err != nil {
			t.Fatal(err)
		}
		jws, err := signer.Sign(payload)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := jws.CompactSerialize()
		if err != nil {
			t.Fatal(err)
		}
		tok, err := verifier.Verify(ctx, raw)
		if err != nil {
			t.Fatalf("go-oidc refused the token: %v", err)
		}
		return tok
	}
}

// claimsWith sets the two claims the email's verification rests on; nil leaves a claim out.
func claimsWith(verified, edov any) func(map[string]any) {
	return func(c map[string]any) {
		delete(c, "email_verified")
		if verified != nil {
			c["email_verified"] = verified
		}
		if edov != nil {
			c["xms_edov"] = edov
		}
	}
}

// R-4.5.25 (docs/assumptions/auth.md#a10): what checkToken checks after go-oidc, at its boundaries:
// the issue time at most 5 minutes ahead and at most 15 minutes old, and present; an authorised party
// when there are several audiences, and never another client; a subject of 1 to 255 bytes; the nonce.
func TestCheckToken(t *testing.T) {
	const client, nonce = checkClient, checkNonce
	now, sign := signedTokens(t)
	token := func(change func(map[string]any)) *gooidc.IDToken { return sign(t, change) }
	at := func(d time.Duration) func(map[string]any) {
		return func(c map[string]any) { c["iat"] = now.Add(d).Unix() }
	}
	for _, tc := range []struct {
		name   string
		change func(map[string]any)
		ok     bool
	}{
		{"a token issued now", func(map[string]any) {}, true},
		{"issued 5 minutes ahead", at(5 * time.Minute), true},
		{"issued 5 minutes and a second ahead", at(5*time.Minute + time.Second), false},
		{"issued 15 minutes ago", at(-15 * time.Minute), true},
		{"issued 15 minutes and a second ago", at(-15*time.Minute - time.Second), false},
		{"no issue time", func(c map[string]any) { delete(c, "iat") }, false},
		{"several audiences, no azp", func(c map[string]any) { c["aud"] = []string{client, "other"} }, false},
		{"several audiences, azp this client", func(c map[string]any) { c["aud"], c["azp"] = []string{client, "other"}, client }, true},
		{"azp another client", func(c map[string]any) { c["azp"] = "other" }, false},
		{"azp this client", func(c map[string]any) { c["azp"] = client }, true},
		{"a subject of 255 bytes", func(c map[string]any) { c["sub"] = strings.Repeat("s", oidc.MaxSubject) }, true},
		{"a subject of 256 bytes", func(c map[string]any) { c["sub"] = strings.Repeat("s", oidc.MaxSubject+1) }, false},
		{"an empty subject", func(c map[string]any) { c["sub"] = "" }, false},
		{"another nonce", func(c map[string]any) { c["nonce"] = "another" }, false},
	} {
		claims, err := oidc.CheckToken(token(tc.change), client, nonce, now)
		if (err == nil) != tc.ok {
			t.Errorf("%s: %v, want accepted %v", tc.name, err, tc.ok)
		}
		if err == nil && (claims.Email != "alice@example.com" || !claims.EmailVerified || claims.Name != "Alice Adams") {
			t.Errorf("%s: claims %+v", tc.name, claims)
		}
	}
}

// R-4.5.25 and docs/decisions/2026-12-22-an-id-token-without-email-verified-counts-its-email-as-verif.md:
// the email is verified when email_verified is true, or when there is no email_verified and xms_edov
// (Microsoft Entra ID) is true; an email_verified that is there and not true wins.
func TestCheckTokenEmailVerified(t *testing.T) {
	now, sign := signedTokens(t)
	for _, tc := range []struct {
		name     string
		verified any // nil: no email_verified claim
		edov     any // nil: no xms_edov claim
		want     bool
	}{
		{"xms_edov true, no email_verified (Entra ID)", nil, true, true},
		{"xms_edov \"true\", no email_verified", nil, "true", true},
		{"email_verified false, xms_edov true", false, true, false},
		{"email_verified \"false\", xms_edov true", "false", true, false},
		{"xms_edov false, no email_verified", nil, false, false},
		{"neither claim", nil, nil, false},
		{"email_verified true, no xms_edov", true, nil, true},
		{"email_verified \"true\", xms_edov false", "true", false, true},
		{"email_verified null, xms_edov true", json.RawMessage("null"), true, false},
	} {
		claims, err := oidc.CheckToken(sign(t, claimsWith(tc.verified, tc.edov)), checkClient, checkNonce, now)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if claims.EmailVerified != tc.want {
			t.Errorf("%s: verified %v, want %v", tc.name, claims.EmailVerified, tc.want)
		}
	}
}

// The rule over every combination of the two claims, each absent, null, true, "true", false, "false"
// or another value.
func TestCheckTokenEmailVerifiedProperty(t *testing.T) {
	now, sign := signedTokens(t)
	values := []any{nil, json.RawMessage("null"), true, "true", false, "false", "yes", 1, "TRUE", map[string]any{}}
	isTrue := func(v any) bool { return v == true || v == "true" }
	rapid.Check(t, func(rt *rapid.T) {
		verified := rapid.SampledFrom(values).Draw(rt, "email_verified")
		edov := rapid.SampledFrom(values).Draw(rt, "xms_edov")
		claims, err := oidc.CheckToken(sign(rt, claimsWith(verified, edov)), checkClient, checkNonce, now)
		if err != nil {
			rt.Fatal(err)
		}
		want := isTrue(verified) || (verified == nil && isTrue(edov))
		if claims.EmailVerified != want {
			rt.Fatalf("email_verified %#v, xms_edov %#v: verified %v, want %v", verified, edov, claims.EmailVerified, want)
		}
	})
}
