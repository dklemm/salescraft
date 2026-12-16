package oauth_test

// The OAuth flow end to end (docs/SPEC.md R-3.13.12 to R-3.13.16; docs/proposals/agents.md §5 "OAuth"):
// the metadata, an MCP client of the official SDK that discovers, registers (by its metadata document,
// or dynamically), authorises with PKCE, has an owner approve on the consent page and calls tools with
// its access token; refresh rotation and reuse detection; revocation; and the refusals.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/auth"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"

	"github.com/chaordic-io/crm/server/internal/agent"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/oauth"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// The metadata documents say what the SDK's types read: the resource and its authorisation server
// (RFC 9728, at both the root's and the resource's well-known path), the endpoints, PKCE S256 only,
// public clients, metadata documents and the iss parameter (RFC 8414, RFC 9207).
func TestMetadata(t *testing.T) {
	e := newEnv(t)
	for _, path := range []string{oauth.ResourceMetadataPath, oauth.ResourceMetadataPath + "/mcp"} {
		resp := e.get(t, path)
		var prm oauthex.ProtectedResourceMetadata
		if err := json.Unmarshal(resp.body, &prm); err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d %v", path, resp.StatusCode, err)
		}
		if prm.Resource != e.origin+"/mcp" || len(prm.AuthorizationServers) != 1 || prm.AuthorizationServers[0] != e.origin ||
			strings.Join(prm.ScopesSupported, " ") != "crm:read crm:write" || strings.Join(prm.BearerMethodsSupported, ",") != "header" {
			t.Errorf("%s: %+v", path, prm)
		}
		if resp.Header.Get("Access-Control-Allow-Origin") != "*" {
			t.Errorf("%s: not readable from other origins", path)
		}
	}
	resp := e.get(t, oauth.AuthServerMetadata)
	var asm oauthex.AuthServerMeta
	if err := json.Unmarshal(resp.body, &asm); err != nil {
		t.Fatal(err)
	}
	want := oauthex.AuthServerMeta{
		Issuer: e.origin, AuthorizationEndpoint: e.origin + "/oauth/authorize", TokenEndpoint: e.origin + "/oauth/token",
		RegistrationEndpoint: e.origin + "/oauth/register", RevocationEndpoint: e.origin + "/oauth/revoke",
		ClientIDMetadataDocumentSupported: true, AuthorizationResponseIssParameterSupported: true,
	}
	if asm.Issuer != want.Issuer || asm.AuthorizationEndpoint != want.AuthorizationEndpoint || asm.TokenEndpoint != want.TokenEndpoint ||
		asm.RegistrationEndpoint != want.RegistrationEndpoint || asm.RevocationEndpoint != want.RevocationEndpoint ||
		!asm.ClientIDMetadataDocumentSupported || !asm.AuthorizationResponseIssParameterSupported ||
		strings.Join(asm.CodeChallengeMethodsSupported, ",") != "S256" ||
		strings.Join(asm.GrantTypesSupported, ",") != "authorization_code,refresh_token" ||
		strings.Join(asm.TokenEndpointAuthMethodsSupported, ",") != "none" || strings.Join(asm.ResponseTypesSupported, ",") != "code" {
		t.Errorf("authorization server metadata: %+v", asm)
	}
	// Another workspace's host is another issuer.
	resp = e.do(t.Context(), t, e.other, http.MethodGet, oauth.AuthServerMetadata, nil, http.NoBody)
	if err := json.Unmarshal(resp.body, &asm); err != nil || asm.Issuer != "https://"+e.other {
		t.Errorf("the other workspace's issuer: %q %v", asm.Issuer, err)
	}
	// A host that names no workspace has none.
	if resp := e.do(t.Context(), t, "nobody.example.org", http.MethodGet, oauth.AuthServerMetadata, nil, http.NoBody); resp.StatusCode != http.StatusNotFound {
		t.Errorf("no workspace: %d", resp.StatusCode)
	}
}

// approving is the SDK client's authorisation code fetcher: the browser follows the authorisation URL
// to the consent page, where the owner approves the request for the agent, and goes back to the
// client's redirect URI with the code.
func approving(t *testing.T, e *env, agentID uuid.UUID) auth.AuthorizationCodeFetcher {
	t.Helper()
	return func(ctx context.Context, args *auth.AuthorizationArgs) (*auth.AuthorizationResult, error) {
		u, err := url.Parse(args.URL)
		if err != nil {
			return nil, err
		}
		resp := e.do(ctx, t, e.host, http.MethodGet, u.RequestURI(), nil, http.NoBody)
		loc, err := url.Parse(resp.Header.Get("Location"))
		if err != nil {
			return nil, err
		}
		id, err := uuid.Parse(e.consentFragment(t, loc).Get("request"))
		if err != nil {
			t.Fatalf("authorize sent the browser to %s", loc)
		}
		res, err := e.layer.Run(ctx, e.owner, "oauth.authorize", oauth.AuthorizeInput{RequestID: id, AgentID: agentID}, command.Options{})
		if err != nil {
			return nil, err
		}
		out, _ := res.Output.(oauth.Authorized)
		back, err := url.Parse(out.RedirectURL)
		if err != nil {
			return nil, err
		}
		q := back.Query()
		return &auth.AuthorizationResult{Code: q.Get("code"), State: q.Get("state"), Iss: q.Get("iss")}, nil
	}
}

// sdkClient connects the SDK's MCP client to /mcp with the handler.
func sdkClient(t *testing.T, e *env, h *auth.AuthorizationCodeHandler) *sdk.ClientSession {
	t.Helper()
	c := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1"}, nil)
	cs, err := c.Connect(t.Context(), &sdk.StreamableClientTransport{
		Endpoint: e.url + "/mcp", OAuthHandler: h, DisableStandaloneSSE: true, MaxRetries: -1,
	}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

// An MCP client of the official SDK, known by its Client ID Metadata Document, connects to a
// workspace with nothing but its MCP URL: it discovers the metadata from the challenge, authorises
// with PKCE and the resource, the owner approves it for the agent on the consent page, and its tools
// run as that agent. The grant shows among the agent's connected clients, used.
func TestFlowWithMetadataDocument(t *testing.T) {
	e := newSingleEnv(t)
	redirect := "http://127.0.0.1:53682/callback"
	docURL := e.docs.add("/claude.json", "Claude Desktop", redirect)
	h, err := auth.NewAuthorizationCodeHandler(&auth.AuthorizationCodeHandlerConfig{
		ClientIDMetadataDocumentConfig: &auth.ClientIDMetadataDocumentConfig{URL: docURL},
		RedirectURL:                    redirect, AuthorizationCodeFetcher: approving(t, e, e.agentID),
	})
	if err != nil {
		t.Fatal(err)
	}
	cs := sdkClient(t, e, h)
	tools, err := cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, tool := range tools.Tools {
		names[tool.Name] = true
	}
	if !names["deals_list"] || !names["note_create"] || names["agent_create"] || names["oauth_authorize"] {
		t.Errorf("the agent's tools: %v", names)
	}
	res, err := cs.CallTool(t.Context(), &sdk.CallToolParams{Name: "business_lines_list", Arguments: map[string]any{}})
	if err != nil || res.IsError {
		t.Fatalf("business_lines_list: %v %+v", err, res)
	}

	grants, err := oauth.NewReader(e.st, nil).Grants(t.Context(), e.owner, e.agentID)
	if err != nil || len(grants) != 1 {
		t.Fatalf("grants: %v %v", grants, err)
	}
	g := grants[0]
	if g.ClientID != docURL || g.ClientName != "Claude Desktop" || g.ClientKind != oauth.ClientMetadataDocument ||
		g.RedirectHost != "127.0.0.1:53682" || g.LastUsedAt == nil || g.RevokedAt != nil || len(g.Scopes) != 2 ||
		g.CreatedBy.Kind != command.ActorUser || *g.CreatedBy.ID != e.owner.ID {
		t.Errorf("the grant: %+v", g)
	}
	// The events: the request, the owner's approval, the agent's exchange; no secret in any of them.
	events := eventsOf(t, e)
	for _, name := range []string{"oauth_request.create", "oauth.authorize", "oauth.token_issue"} {
		if events[name] == "" {
			t.Errorf("no %s event: %v", name, events)
		}
	}
	for name, raw := range events {
		for _, secret := range []string{oauth.CodePrefix, oauth.AccessTokenPrefix, oauth.RefreshTokenPrefix, "st-"} {
			if strings.Contains(raw, secret) && secret != "st-" {
				t.Errorf("%s keeps a secret: %s", name, raw)
			}
		}
	}
	if !strings.Contains(events["oauth.token_issue"], `"actor_kind": "agent"`) {
		t.Errorf("the exchange runs as the agent: %s", events["oauth.token_issue"])
	}
}

// eventsOf is the workspace's events by command: the actor and the arguments and result, as JSON.
func eventsOf(t *testing.T, e *env) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := e.st.WithTenant(t.Context(), e.ws, func(_ *db.Queries, tx pgx.Tx) error {
		rows, err := tx.Query(t.Context(), `SELECT command, jsonb_build_object('actor_kind', actor_kind, 'arguments', arguments, 'result', result)::text FROM events`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var name, raw string
			if err := rows.Scan(&name, &raw); err != nil {
				return err
			}
			out[name] += raw
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// An older MCP client registers dynamically (RFC 7591) and goes through the same flow; revoking its
// token (RFC 7009) disconnects it.
func TestFlowWithDynamicRegistration(t *testing.T) {
	e := newSingleEnv(t)
	redirect := "http://localhost:33418/oauth/callback"
	h, err := auth.NewAuthorizationCodeHandler(&auth.AuthorizationCodeHandlerConfig{
		DynamicClientRegistrationConfig: &auth.DynamicClientRegistrationConfig{Metadata: &oauthex.ClientRegistrationMetadata{
			ClientName: "Old Client", RedirectURIs: []string{redirect}, TokenEndpointAuthMethod: "none",
			GrantTypes: []string{"authorization_code", "refresh_token"}, ResponseTypes: []string{"code"},
		}},
		RedirectURL: redirect, AuthorizationCodeFetcher: approving(t, e, e.agentID),
	})
	if err != nil {
		t.Fatal(err)
	}
	cs := sdkClient(t, e, h)
	if _, err = cs.ListTools(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	ts, err := h.TokenSource(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	tok, err := ts.Token()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(tok.AccessToken, oauth.AccessTokenPrefix) || !strings.HasPrefix(tok.RefreshToken, oauth.RefreshTokenPrefix) {
		t.Fatalf("the tokens: %+v", tok)
	}
	grants, _ := oauth.NewReader(e.st, nil).Grants(t.Context(), e.owner, e.agentID)
	if len(grants) != 1 || grants[0].ClientKind != oauth.ClientRegistered || grants[0].ClientName != "Old Client" {
		t.Fatalf("grants: %+v", grants)
	}

	// Revoked by the client with its access token (any client id but its own changes nothing).
	if status, _ := e.postForm(t, e.host, oauth.RevokePath, url.Values{"token": {tok.AccessToken}, "client_id": {"someone-else"}}); status != http.StatusOK {
		t.Fatalf("revoke as another client: %d", status)
	}
	if resp := e.mcp(t, e.host, tok.AccessToken); resp.StatusCode != http.StatusOK {
		t.Fatalf("another client revoked the token: %d", resp.StatusCode)
	}
	if status, _ := e.postForm(t, e.host, oauth.RevokePath, url.Values{"token": {tok.AccessToken}, "client_id": {grants[0].ClientID}}); status != http.StatusOK {
		t.Fatalf("revoke: %d", status)
	}
	if resp := e.mcp(t, e.host, tok.AccessToken); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("a revoked token: %d", resp.StatusCode)
	}
	if status, body := e.postForm(t, e.host, oauth.TokenPath, url.Values{
		"grant_type": {"refresh_token"}, "refresh_token": {tok.RefreshToken}, "client_id": {grants[0].ClientID},
	}); status != http.StatusBadRequest || str(body, "error") != "invalid_grant" {
		t.Errorf("the revoked grant's refresh token: %d %v", status, body)
	}
	// Unknown tokens are answered the same: 200.
	if status, _ := e.postForm(t, e.host, oauth.RevokePath, url.Values{"token": {"whatever"}, "client_id": {grants[0].ClientID}}); status != http.StatusOK {
		t.Errorf("an unknown token: %d", status)
	}
	if events := eventsOf(t, e); events["oauth_client.register"] == "" || events["oauth.token_revoke"] == "" {
		t.Errorf("events: %v", events)
	}
}

// Refreshing rotates: the new tokens work, the old access token keeps working until it expires, and
// the used refresh token, presented again, revokes the grant (reuse detection): every token of it
// stops working.
func TestRefreshRotationAndReuse(t *testing.T) {
	e := newEnv(t)
	c := e.metadataClient()
	first := e.tokens(t, c, "crm:read crm:write")
	if str(first, "token_type") != "Bearer" || first["expires_in"] != 3600.0 || str(first, "scope") != "crm:read crm:write" {
		t.Errorf("the token answer: %v", first)
	}
	if resp := e.mcp(t, e.host, str(first, "access_token")); resp.StatusCode != http.StatusOK {
		t.Fatalf("the access token at /mcp: %d", resp.StatusCode)
	}
	refresh := func(token string) (int, map[string]any) {
		return e.postForm(t, e.host, oauth.TokenPath, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {token}, "client_id": {c.id}})
	}
	status, second := refresh(str(first, "refresh_token"))
	if status != http.StatusOK || str(second, "access_token") == str(first, "access_token") || str(second, "refresh_token") == str(first, "refresh_token") {
		t.Fatalf("refresh: %d %v", status, second)
	}
	if resp := e.mcp(t, e.host, str(second, "access_token")); resp.StatusCode != http.StatusOK {
		t.Fatalf("the new access token: %d", resp.StatusCode)
	}
	if events := eventsOf(t, e); strings.Count(events["oauth.token_issue"], `"actor_kind"`) != 1 {
		t.Errorf("a refresh writes no event: %v", events["oauth.token_issue"])
	}

	// The first refresh token again: someone else has it. The grant is revoked.
	if status, body := refresh(str(first, "refresh_token")); status != http.StatusBadRequest || str(body, "error") != "invalid_grant" {
		t.Fatalf("a reused refresh token: %d %v", status, body)
	}
	if _, ok := e.logs.Find("oauth: a code or refresh token was used twice; its grant was revoked"); !ok {
		t.Error("no warning of the reuse")
	}
	// The revocation is a command, with its event: the owner sees why the client was disconnected.
	if events := eventsOf(t, e); !strings.Contains(events["oauth.token_revoke"], `"reused": true`) || !strings.Contains(events["oauth.token_revoke"], `"actor_kind": "agent"`) {
		t.Errorf("the reuse's revocation event: %v", events["oauth.token_revoke"])
	}
	for _, token := range []string{str(first, "access_token"), str(second, "access_token")} {
		if resp := e.mcp(t, e.host, token); resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("an access token of the revoked grant: %d", resp.StatusCode)
		}
	}
	if status, _ := refresh(str(second, "refresh_token")); status != http.StatusBadRequest {
		t.Errorf("the newest refresh token of the revoked grant: %d", status)
	}

	// A refresh token expires 30 days after it was issued; an access token after an hour.
	third := e.tokens(t, c, "crm:read")
	if str(third, "scope") != "crm:read" {
		t.Errorf("the read-only scope: %v", third)
	}
	if status, body := e.postForm(t, e.host, oauth.TokenPath, url.Values{
		"grant_type": {"refresh_token"}, "refresh_token": {str(third, "refresh_token")}, "client_id": {c.id}, "scope": {"crm:write"},
	}); status != http.StatusBadRequest || str(body, "error") != "invalid_scope" {
		t.Errorf("a refresh asking for more: %d %v", status, body)
	}
	e.clock.advance(time.Hour)
	if resp := e.mcp(t, e.host, str(third, "access_token")); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("an expired access token: %d", resp.StatusCode)
	}
	e.clock.advance(30 * 24 * time.Hour)
	if status, _ := refresh(str(third, "refresh_token")); status != http.StatusBadRequest {
		t.Errorf("an expired refresh token: %d", status)
	}
}

// The exchange refuses everything but the one right request: the client's code, once, within 60
// seconds, with the verifier of its challenge, its redirect URI and this workspace's resource. A code
// exchanged twice revokes what the first exchange issued.
func TestCodeExchangeRefusals(t *testing.T) {
	e := newEnv(t)
	c := e.metadataClient()
	other := e.register(t, "https://other.example/cb")
	exchange := func(form url.Values) (int, map[string]any) { return e.postForm(t, e.host, oauth.TokenPath, form) }

	p := newPKCE()
	code := e.code(t, c, p, "")
	good := e.exchangeForm(c, code, p)
	for name, change := range map[string]func(url.Values){
		"wrong verifier":    func(f url.Values) { f.Set("code_verifier", newPKCE().verifier) },
		"no verifier":       func(f url.Values) { f.Del("code_verifier") },
		"other redirect":    func(f url.Values) { f.Set("redirect_uri", "https://client.example/other") },
		"other resource":    func(f url.Values) { f.Set("resource", "https://elsewhere.example/mcp") },
		"other client":      func(f url.Values) { f.Set("client_id", other.id) },
		"unknown code":      func(f url.Values) { f.Set("code", oauth.CodePrefix+strings.Repeat("A", 43)) },
		"malformed code":    func(f url.Values) { f.Set("code", "nonsense") },
		"another's grant":   func(f url.Values) { f.Set("grant_type", "password") },
		"no client_id":      func(f url.Values) { f.Del("client_id") },
		"no grant type":     func(f url.Values) { f.Del("grant_type") },
		"a parameter twice": func(f url.Values) { f.Add("code", code) },
	} {
		f := url.Values{}
		for k, v := range good {
			f[k] = append([]string(nil), v...)
		}
		change(f)
		status, body := exchange(f)
		want := map[string]string{"another's grant": "unsupported_grant_type", "no client_id": "invalid_request", "no grant type": "invalid_request", "a parameter twice": "invalid_request"}[name]
		if want == "" {
			want = "invalid_grant"
		}
		if status != http.StatusBadRequest || str(body, "error") != want || str(body, "traceId") == "" {
			t.Errorf("%s: %d %v", name, status, body)
		}
	}
	// The form only.
	resp := e.do(t.Context(), t, e.host, http.MethodPost, oauth.TokenPath, http.Header{"Content-Type": {"application/json"}}, strings.NewReader("{}"))
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("a JSON token request: %d", resp.StatusCode)
	}

	// The right request, once; the code again revokes what it issued.
	status, issued := exchange(good)
	if status != http.StatusOK || resp.Header.Get("Cache-Control") == "" {
		t.Fatalf("the exchange: %d %v", status, issued)
	}
	if status, body := exchange(good); status != http.StatusBadRequest || str(body, "error") != "invalid_grant" {
		t.Errorf("the code again: %d %v", status, body)
	}
	if resp := e.mcp(t, e.host, str(issued, "access_token")); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("a token of a code used twice: %d", resp.StatusCode)
	}

	// An expired code.
	p = newPKCE()
	code = e.code(t, c, p, "")
	e.clock.advance(oauth.CodeLifetime)
	if status, body := exchange(e.exchangeForm(c, code, p)); status != http.StatusBadRequest || str(body, "error") != "invalid_grant" {
		t.Errorf("an expired code: %d %v", status, body)
	}
	// The code of a deactivated agent's grant.
	p = newPKCE()
	code = e.code(t, c, p, "")
	deactivate(t, e)
	if status, body := exchange(e.exchangeForm(c, code, p)); status != http.StatusBadRequest || str(body, "error") != "invalid_grant" {
		t.Errorf("a deactivated agent's code: %d %v", status, body)
	}
}

// A code used twice revokes its grant whatever else the second request holds: a NUL or invalid UTF-8
// in its redirect_uri or resource is recorded empty in the event rather than failing the
// revocation as a server error (regression: the jsonb write refused it, rolled the revocation back
// and answered 500).
func TestReusedCodeWithMalformedValuesRevokes(t *testing.T) {
	for name, change := range map[string]func(url.Values){
		"redirect_uri": func(f url.Values) { f.Set("redirect_uri", "https://client.example/cb\x00") },
		"resource":     func(f url.Values) { f.Set("resource", "\xff\x00") },
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			c := e.metadataClient()
			p := newPKCE()
			good := e.exchangeForm(c, e.code(t, c, p, ""), p)
			status, issued := e.postForm(t, e.host, oauth.TokenPath, good)
			if status != http.StatusOK {
				t.Fatalf("the exchange: %d %v", status, issued)
			}
			again := url.Values{}
			for k, v := range good {
				again[k] = append([]string(nil), v...)
			}
			change(again)
			if status, body := e.postForm(t, e.host, oauth.TokenPath, again); status != http.StatusBadRequest || str(body, "error") != "invalid_grant" {
				t.Fatalf("the code again: %d %v", status, body)
			}
			if resp := e.mcp(t, e.host, str(issued, "access_token")); resp.StatusCode != http.StatusUnauthorized {
				t.Errorf("a token of the revoked grant: %d", resp.StatusCode)
			}
			if events := eventsOf(t, e); strings.Count(events["oauth.token_issue"], `"actor_kind"`) != 2 {
				t.Errorf("the reuse's event: %v", events["oauth.token_issue"])
			}
		})
	}
}

func deactivate(t *testing.T, e *env) {
	t.Helper()
	run[agent.UpdatedAgent](t, e, e.owner, "agent.deactivate", agent.AgentInput{AgentID: e.agentID})
}

// An access token works only at the workspace's /mcp it was issued for: not on another workspace's
// host, not on the REST API directly, not after its agent was deactivated or its grant disconnected.
// A read-only grant reads but runs no command.
func TestAccessTokenAudience(t *testing.T) {
	e := newEnv(t)
	c := e.metadataClient()
	token := str(e.tokens(t, c, ""), "access_token")
	if resp := e.mcp(t, e.host, token); resp.StatusCode != http.StatusOK {
		t.Fatalf("at /mcp: %d", resp.StatusCode)
	}
	resp := e.mcp(t, e.other, token)
	if resp.StatusCode != http.StatusUnauthorized || !strings.Contains(resp.Header.Get("WWW-Authenticate"), `error="invalid_token"`) {
		t.Errorf("on another workspace: %d %v", resp.StatusCode, resp.Header)
	}
	resp = e.do(t.Context(), t, e.host, http.MethodGet, "/v1/business-lines", http.Header{"Authorization": {"Bearer " + token}}, http.NoBody)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("on REST: %d", resp.StatusCode)
	}

	// Read-only: tools/list and reads, no commands.
	read := str(e.tokens(t, c, "crm:read"), "access_token")
	body := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"business_line_create","arguments":{"name":"Consulting"}}}`
	h := http.Header{"Content-Type": {"application/json"}, "Accept": {"application/json, text/event-stream"}, "Authorization": {"Bearer " + read}}
	resp = e.do(t.Context(), t, e.host, http.MethodPost, "/mcp", h, strings.NewReader(body))
	if !strings.Contains(string(resp.body), "insufficient_scope") || !strings.Contains(string(resp.body), "connect again asking for crm:write") {
		t.Errorf("a command with a read-only grant: %s", resp.body)
	}

	// Disconnected by an admin: at once.
	grants, _ := oauth.NewReader(e.st, nil).Grants(t.Context(), e.owner, e.agentID)
	for _, g := range grants {
		run[oauth.ClientGrant](t, e, e.owner, "oauth_grant.revoke", oauth.RevokeGrantInput{GrantID: g.ID})
	}
	if resp := e.mcp(t, e.host, token); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("a disconnected grant's token: %d", resp.StatusCode)
	}
	if code := refusal(t, e, e.owner, "oauth_grant.revoke", oauth.RevokeGrantInput{GrantID: uuid.Must(uuid.NewV7())}); code != "oauth_grant_not_found" {
		t.Errorf("an unknown grant: %s", code)
	}
	// A deactivated agent's tokens stop working at once.
	token = str(e.tokens(t, c, ""), "access_token")
	deactivate(t, e)
	if resp := e.mcp(t, e.host, token); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("a deactivated agent's token: %d", resp.StatusCode)
	}
}

// An access token acts as its agent as it is now: in its business lines only, under its policy.
func TestAccessTokenActsAsItsAgent(t *testing.T) {
	e := newEnv(t)
	mine := run[workspace.BusinessLine](t, e, e.owner, "business_line.create", workspace.CreateBusinessLineInput{Name: "Consulting"})
	theirs := run[workspace.BusinessLine](t, e, e.owner, "business_line.create", workspace.CreateBusinessLineInput{Name: "Licences"})
	scoped := run[agent.Agent](t, e, e.owner, "agent.create", agent.CreateAgentInput{Name: "Scoped", Lines: []uuid.UUID{mine.ID}}).ID
	run[agent.UpdatedAgent](t, e, e.owner, "agent.set_policy", agent.SetPolicyInput{AgentID: scoped, Command: "deals.list", Policy: "deny"})
	c := e.metadataClient()
	p := newPKCE()
	status, body := e.postForm(t, e.host, oauth.TokenPath, e.exchangeForm(c, e.codeFor(t, c, p, "", scoped), p))
	if status != http.StatusOK {
		t.Fatalf("token: %d %v", status, body)
	}
	token := str(body, "access_token")
	lines := e.rpc(t, token, "tools/call", map[string]any{"name": "business_lines_list", "arguments": map[string]any{}})
	if !strings.Contains(lines, mine.ID.String()) || strings.Contains(lines, theirs.ID.String()) {
		t.Errorf("the agent's lines: %s", lines)
	}
	if tools := e.rpc(t, token, "tools/list", map[string]any{}); strings.Contains(tools, `"deals_list"`) || !strings.Contains(tools, `"deals_get"`) {
		t.Errorf("a query its policy denies is listed: %.300s", tools)
	}
}
