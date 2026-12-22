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

	"github.com/chaordic-io/crm/server/internal/oidc"
)

// R-4.5.25 (docs/assumptions/auth.md#a10): what checkToken checks after go-oidc, at its boundaries:
// the issue time at most 5 minutes ahead and at most 15 minutes old, and present; an authorised party
// when there are several audiences, and never another client; a subject of 1 to 255 bytes; the nonce.
func TestCheckToken(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, (&jose.SignerOptions{}).WithType("JWT"))
	if err != nil {
		t.Fatal(err)
	}
	const issuer, client, nonce = "https://idp.example/realms/acme", "crm", "the-nonce"
	now := time.Now().Truncate(time.Second)
	verifier := gooidc.NewVerifier(issuer, &gooidc.StaticKeySet{PublicKeys: []crypto.PublicKey{&key.PublicKey}},
		&gooidc.Config{ClientID: client, Now: func() time.Time { return now }})
	token := func(change func(map[string]any)) *gooidc.IDToken {
		t.Helper()
		claims := map[string]any{
			"iss": issuer, "aud": client, "sub": "sub-1", "nonce": nonce, "exp": now.Add(time.Hour).Unix(), "iat": now.Unix(),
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
		tok, err := verifier.Verify(t.Context(), raw)
		if err != nil {
			t.Fatalf("go-oidc refused the token: %v", err)
		}
		return tok
	}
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
