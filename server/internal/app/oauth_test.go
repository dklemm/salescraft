package app

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/oauth"
)

// crmd serves each workspace's OAuth metadata on its host, its issuer the workspace's origin, and
// /mcp's challenge points to it (docs/SPEC.md R-3.13.12, R-3.13.15). The OAuth server's own behaviour is
// tested in server/internal/oauth.
func TestOAuthIsServedPerWorkspace(t *testing.T) {
	s := newAgentServer(t)
	for _, host := range []string{s.host, s.other} {
		status, _, meta := s.send(t, http.MethodGet, oauth.AuthServerMetadata, host, "", "")
		if status != http.StatusOK || meta["issuer"] != "https://"+host || meta["token_endpoint"] != "https://"+host+"/oauth/token" {
			t.Errorf("%s: %d %v", host, status, meta)
		}
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, s.url+"/mcp", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Host = s.host
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	status, hdr := resp.StatusCode, resp.Header
	want := `Bearer resource_metadata="https://` + s.host + `/.well-known/oauth-protected-resource/mcp", scope="crm:read crm:write"`
	if status != http.StatusUnauthorized || hdr.Get("WWW-Authenticate") != want {
		t.Errorf("/mcp without a token: %d %q", status, hdr.Get("WWW-Authenticate"))
	}
	// An OAuth access token of no grant is no token, on /mcp and anywhere else.
	token := oauth.AccessTokenPrefix + strings.Repeat("A", 43)
	if status, hdr, _ := s.send(t, http.MethodPost, "/mcp", s.host, token, `{}`); status != http.StatusUnauthorized ||
		!strings.Contains(hdr.Get("WWW-Authenticate"), `error="invalid_token"`) {
		t.Errorf("/mcp with an unknown access token: %d %v", status, hdr)
	}
	if status, _, _ := s.send(t, http.MethodGet, "/v1/business-lines", s.host, token, ""); status != http.StatusUnauthorized {
		t.Errorf("REST with an access token: %d", status)
	}
}

// The consent page's query and the connected clients are for owners and admins: an agent's token is
// refused (permission agents, R-3.13.14).
func TestOAuthQueriesAreForAdmins(t *testing.T) {
	s := newAgentServer(t)
	for _, path := range []string{"/v1/oauth/requests/" + uuid.NewString(), "/v1/agents/" + s.agentID.String() + "/oauth-grants"} {
		if status, _, body := s.send(t, http.MethodGet, path, s.host, s.read, ""); status != http.StatusForbidden || body["code"] != "forbidden" {
			t.Errorf("%s as an agent: %d %v", path, status, body)
		}
	}
}

func TestWithClientFetcher(t *testing.T) {
	f := oauth.NewFetcher()
	if o := optionsOf([]Option{WithClientFetcher(f)}); o.fetcher != f {
		t.Error("the fetcher is not the server's")
	}
}
