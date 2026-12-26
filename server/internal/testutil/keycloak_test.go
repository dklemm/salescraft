package testutil_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/chaordic-io/crm/server/internal/testutil"
)

// The test Keycloak serves both imported realms as their own issuers, signs a user in through its
// sign-in form and sends the browser back with a code and the state; a realm of the test's own gets a
// new signing key on RotateKeys.
func TestKeycloak(t *testing.T) {
	t.Parallel()
	k := testutil.NewKeycloak(t)
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: k.TLS()}}
	discover := func(realm string) (doc struct {
		Issuer  string `json:"issuer"`
		Auth    string `json:"authorization_endpoint"`
		JWKSURI string `json:"jwks_uri"`
	},
	) {
		t.Helper()
		get(t, client, k.Issuer(realm)+"/.well-known/openid-configuration", &doc)
		return doc
	}
	crm, other := discover(testutil.KeycloakRealm), discover(testutil.KeycloakOtherRealm)
	if crm.Issuer != k.Issuer(testutil.KeycloakRealm) || other.Issuer != k.Issuer(testutil.KeycloakOtherRealm) || crm.Issuer == other.Issuer {
		t.Fatalf("issuers %q and %q", crm.Issuer, other.Issuer)
	}

	q := url.Values{
		"client_id": {testutil.KeycloakPublicClient}, "response_type": {"code"}, "scope": {"openid email"},
		"redirect_uri": {"https://w.crm.test/v1/auth/oidc/callback"}, "state": {"the-state"},
		"code_challenge": {"E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"}, "code_challenge_method": {"S256"},
	}
	back := k.Login(t, crm.Auth+"?"+q.Encode(), &testutil.KeycloakAlice)
	if back.Host != "w.crm.test" || back.Query().Get("state") != "the-state" || back.Query().Get("code") == "" {
		t.Fatalf("sent back to %s", back)
	}

	realm := k.NewRealm(t)
	kids := func() []string {
		var set struct {
			Keys []struct {
				Kid string `json:"kid"`
				Use string `json:"use"`
			} `json:"keys"`
		}
		get(t, client, discover(realm).JWKSURI, &set)
		var out []string
		for _, key := range set.Keys {
			if key.Use == "sig" {
				out = append(out, key.Kid)
			}
		}
		return out
	}
	before := kids()
	k.RotateKeys(t, realm)
	after := kids()
	if len(after) != len(before)+1 || !slices.ContainsFunc(after, func(kid string) bool { return !slices.Contains(before, kid) }) {
		t.Fatalf("signing keys %v, then %v", before, after)
	}
}

func get(t *testing.T, client *http.Client, target string, into any) {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, target, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: %s", target, resp.Status)
	}
	if err := json.NewDecoder(resp.Body).Decode(into); err != nil {
		t.Fatal(err)
	}
}

// slowContainer is a running container that logs that it listens only from listensAt on.
type slowContainer struct {
	wait.StrategyTarget
	listensAt time.Time
}

func (c slowContainer) State(context.Context) (*container.State, error) {
	return &container.State{Running: true, Status: container.StateRunning}, nil
}

func (c slowContainer) Logs(context.Context) (io.ReadCloser, error) {
	if time.Now().Before(c.listensAt) {
		return io.NopCloser(strings.NewReader("starting")), nil
	}
	return io.NopCloser(strings.NewReader("Listening on: https://0.0.0.0:8443")), nil
}

// A Keycloak that takes three minutes to start, as on a busy CI runner, is waited for; one that never
// does fails after four. The clock is synctest's.
func TestWaitForKeycloak(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		starts time.Duration
		ok     bool
	}{
		{"slow", 3 * time.Minute, true},
		{"too slow", 5 * time.Minute, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				var req testcontainers.GenericContainerRequest
				if err := testutil.WaitForKeycloak()(&req); err != nil {
					t.Fatal(err)
				}
				err := req.WaitingFor.WaitUntilReady(t.Context(), slowContainer{listensAt: time.Now().Add(tc.starts)})
				if (err == nil) != tc.ok {
					t.Fatalf("a start of %s: %v, want ok %t", tc.starts, err, tc.ok)
				}
			})
		})
	}
}
