package app

import (
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/config"
	"github.com/chaordic-io/crm/server/internal/oidc"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/testutil"
)

// countingListener is a TCP listener on the loopback address that closes every connection it accepts,
// and counts them.
func countingListener(t *testing.T) (addr string, accepted *atomic.Int64) {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	accepted = &atomic.Int64{}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			accepted.Add(1)
			_ = c.Close()
		}
	}()
	return ln.Addr().String(), accepted
}

// R-4.5.22, R-4.5.23, §4.6: crmd builds the provider's service from its configuration (MountCRM).
// Without CRM_OIDC_PRIVATE_ISSUERS a provider on the loopback address is refused before anything is
// connected to; with it on, the address is reached (here it answers no TLS, so the document cannot be
// read). The sign-in settings open a secret sealed under CRM_SESSION_KEY, and the sign-in flow is
// served.
func TestSignInProviderThroughMountCRM(t *testing.T) {
	for _, tc := range []struct {
		private string
		reached bool
		why     string
	}{
		{"", false, "is not on a public address"},
		{"on", true, "could not read the discovery document"},
	} {
		t.Run(config.EnvOIDCPrivate+"="+tc.private, func(t *testing.T) {
			cfg := testutil.Config(t, map[string]string{config.EnvOIDCPrivate: tc.private})
			sc := newSessionClient(t, func(f *fixture) { f.crm, f.app.cfg = true, &cfg })
			addr, accepted := countingListener(t)
			status, body := sc.post("oidc_provider.set", map[string]any{"displayName": "Office SSO", "issuer": "https://" + addr + "/realm", "clientId": "crm"})
			if status != http.StatusUnprocessableEntity || body["code"] != "oidc_issuer_unreachable" || !strings.Contains(fmt.Sprint(body["detail"]), tc.why) {
				t.Fatalf("oidc_provider.set: %d %v", status, body)
			}
			if reached := accepted.Load() > 0; reached != tc.reached {
				t.Fatalf("the loopback address reached: %v, want %v", reached, tc.reached)
			}

			ws := sc.out.Workspace.ID
			sealed := oidc.NewSealer(cfg.SessionKey.Bytes(), oidc.ClientSecretInfo).Seal(ws, []byte("s3cr3t"))
			err := sc.st.WithTenant(t.Context(), ws, func(_ *db.Queries, tx pgx.Tx) error {
				_, err := tx.Exec(t.Context(), `INSERT INTO oidc_providers (workspace_id, display_name, issuer, client_id, client_secret_sealed)
					VALUES ($1, 'Office SSO', 'https://idp.example', 'crm', $2)`, ws, sealed)
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			status, body = sc.query("/v1/settings/sign-in")
			provider, _ := body["provider"].(map[string]any)
			if status != http.StatusOK || provider["hasClientSecret"] != true || provider["secretReadable"] != true {
				t.Fatalf("sign-in settings: %d %v", status, body)
			}

			// crmd serves the sign-in flow (MountCRM gives it the store): a start reaches the provider,
			// which cannot be read here, rather than finding no flow (404 oidc_not_configured).
			sc.f.logs.ExpectError("sign-in request failed")
			status, body = sc.postTo("/v1/auth/oidc/start", map[string]string{"purpose": "link"})
			if status != http.StatusServiceUnavailable || body["code"] != "oidc_unavailable" {
				t.Errorf("start: %d %v, want 503 oidc_unavailable", status, body)
			}
		})
	}
}
