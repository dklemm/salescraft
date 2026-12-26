package oidc_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chaordic-io/crm/server/internal/oidc"
	"github.com/chaordic-io/crm/server/internal/publicfetch"
)

// OpenID Connect Discovery 1.0 §3: the endpoints a document gives are https URLs. Whatever the text,
// what is accepted starts with https://, has a host and no user information; nothing else is.
func FuzzHTTPSURL(f *testing.F) {
	for _, seed := range []string{
		"https://idp.example/auth", "https://idp.example:8443/realms/a/keys", "http://idp.example/keys",
		"javascript:fetch('/v1/auth/me')//", "https:///auth", "https://user:pw@idp.example/auth", "HTTPS://idp.example",
		"https:idp.example", "//idp.example/auth", "/auth", "", "https://[::1]:443/x", "https://idp.example\\@evil",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if !oidc.HTTPSURL(s) {
			return
		}
		u, err := url.Parse(s)
		if err != nil || !strings.HasPrefix(s, "https://") || u.Scheme != "https" || u.Host == "" || u.User != nil {
			t.Fatalf("accepted %q (%+v, %v)", s, u, err)
		}
	})
}

func TestHTTPSURL(t *testing.T) {
	for s, want := range map[string]bool{
		"https://idp.example/auth":            true,
		"https://idp.example:8443/realms/a":   true,
		"http://idp.example/token":            false,
		"javascript:fetch('/v1/auth/me')//":   false,
		"https:///auth":                       false,
		"https://user:pw@idp.example/auth":    false,
		"https:idp.example":                   false,
		"//idp.example/auth":                  false,
		"":                                    false,
		"data:text/html,<script>x()</script>": false,
	} {
		if got := oidc.HTTPSURL(s); got != want {
			t.Errorf("HTTPSURL(%q) = %v, want %v", s, got, want)
		}
	}
}

// OpenID Connect Discovery 1.0 §3, R-4.5.19: oidc_provider.set refuses a document whose authorization,
// token or keys endpoint is no https URL (or is missing), as unreachable, naming the field; nothing is
// stored and nothing at the endpoint is fetched.
func TestSetRefusesInsecureEndpoints(t *testing.T) {
	e := newEnv(t)
	_, owner := e.newWorkspace(t)
	var hits atomic.Int64
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(plain.Close)
	for _, tc := range []struct {
		field string
		value any
	}{
		{"authorization_endpoint", "javascript:fetch('/v1/auth/me').then(r=>r.json())//"},
		{"authorization_endpoint", "https://user:pw@idp.example/auth"},
		{"token_endpoint", plain.URL + "/token"},
		{"jwks_uri", plain.URL + "/keys"},
		{"jwks_uri", ""},
	} {
		path := "/insecure-" + tc.field + "-" + strings.ToLower(time.Now().Format("150405.000000000"))
		issuer := e.idp.issuer(path)
		e.idp.give(path, tc.field, tc.value)
		_, err := e.run(owner, "oidc_provider.set", *providerInput(issuer))
		wantError(t, err, oidc.ErrIssuerUnreachableRefusal)
		if !strings.Contains(err.Error(), "gives a "+tc.field+" that is no https URL") {
			t.Errorf("%s %v: the refusal does not name the field: %v", tc.field, tc.value, err)
		}
	}
	if s, _ := e.reader.Settings(t.Context(), owner); s.Provider != nil {
		t.Fatalf("a provider with an insecure endpoint was stored: %+v", s.Provider)
	}
	if n := hits.Load(); n != 0 {
		t.Errorf("an http endpoint was fetched %d times", n)
	}
}

// OpenID Connect Discovery 1.0 §3, R-4.5.24, R-4.5.25, R-4.5.30: a provider whose document, read again
// after the cache expired, gives an endpoint that is no https URL cannot be used: the start is 503
// oidc_unavailable and never answers a javascript: URL, and a callback is oidc_unavailable without
// fetching http keys; each is logged once at error.
func TestFlowRefusesInsecureEndpoints(t *testing.T) {
	t.Parallel()
	e := newStubFlowEnv(t)
	var hits atomic.Int64
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(plain.Close)
	scripted, scriptedPath := e.newStubSite(t)
	keyed, keyedPath := e.newStubSite(t)

	// A sign-in starts while the document read at the set is cached, and comes back after it expired.
	e.clock.advance(oidc.DiscoveryMaxAge - 5*time.Minute)
	b := newBrowser()
	state := e.started(t, &keyed, oidc.PurposeSignIn, b)
	e.idp.give(scriptedPath, "authorization_endpoint", "javascript:fetch('/v1/auth/me')//")
	e.idp.give(keyedPath, "jwks_uri", plain.URL+"/keys")
	e.clock.advance(6 * time.Minute)

	e.logs.ExpectError("sign-in request failed")
	rec := e.start(t, &scripted, oidc.PurposeSignIn, newBrowser())
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "oidc_unavailable") || strings.Contains(rec.Body.String(), "javascript") {
		t.Errorf("a javascript: authorization endpoint at the start: %d %s", rec.Code, rec.Body)
	}

	e.logs.ExpectError("oidc sign-in failed")
	if got := errorOf(t, e.back(t, &keyed, url.Values{"code": {"c"}, "state": {state}}, b), oidc.SignInPagePath); got != oidc.ReasonUnavailable {
		t.Errorf("an http jwks_uri at the callback: %s", got)
	}
	if _, ok := b.cookies["__Host-crm_session"]; ok {
		t.Error("a sign-in with http keys got a session")
	}
	if n := hits.Load(); n != 0 {
		t.Errorf("the http keys were fetched %d times", n)
	}
}

// R-4.5.22, R-4.5.25: the code exchange is bounded by the fetcher's 5 seconds, as every read of the
// provider is: a token endpoint that answers later is a provider that cannot be reached
// (oidc_unavailable, logged once at error), not its late answer.
func TestSlowTokenEndpoint(t *testing.T) {
	t.Parallel()
	e := newStubFlowEnv(t)
	s, path := e.newStubSite(t)
	e.idp.answerTokens(path, http.StatusBadRequest)
	e.idp.slowTokens(path, publicfetch.Timeout+publicfetch.Timeout/2)
	b := newBrowser()
	state := e.started(t, &s, oidc.PurposeSignIn, b)
	e.logs.ExpectError("oidc sign-in failed")
	began := time.Now()
	if got := errorOf(t, e.back(t, &s, url.Values{"code": {"c"}, "state": {state}}, b), oidc.SignInPagePath); got != oidc.ReasonUnavailable {
		t.Errorf("a token endpoint slower than the limit: %s", got)
	}
	if took := time.Since(began); took >= publicfetch.Timeout+publicfetch.Timeout/2 {
		t.Errorf("the exchange waited %s for the answer", took)
	}
}
