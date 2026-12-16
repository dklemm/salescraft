package oauth_test

// The authorisation request, the consent page's commands and query, and dynamic registration (docs/
// SPEC.md R-3.13.13, R-3.13.14).

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/agent"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/oauth"
)

// A request whose client or redirect URI cannot be trusted goes to the consent page's error and never
// back to the client; every other refusal goes back to the client's redirect URI with the error, the
// state and iss.
func TestAuthorizeRefusals(t *testing.T) {
	e := newEnv(t)
	c := e.metadataClient()
	p := newPKCE()
	for name, tc := range map[string]struct {
		change func(url.Values)
		error  string
	}{
		"unknown registered client":   {func(q url.Values) { q.Set("client_id", uuid.Must(uuid.NewV7()).String()) }, "invalid_client"},
		"no client":                   {func(q url.Values) { q.Del("client_id") }, "invalid_client"},
		"an http metadata URL":        {func(q url.Values) { q.Set("client_id", "http://client.example/meta.json") }, "invalid_client"},
		"a document that is missing":  {func(q url.Values) { q.Set("client_id", e.docs.srv.URL+"/missing.json") }, "client_metadata_unavailable"},
		"a document that redirects":   {func(q url.Values) { q.Set("client_id", e.docs.srv.URL+"/redirect.json") }, "client_metadata_unavailable"},
		"an unregistered redirect":    {func(q url.Values) { q.Set("redirect_uri", "https://evil.example/callback") }, "invalid_redirect_uri"},
		"a redirect with a fragment":  {func(q url.Values) { q.Set("redirect_uri", c.redirect+"#x") }, "invalid_redirect_uri"},
		"a parameter given twice":     {func(q url.Values) { q.Add("client_id", c.id) }, "invalid_request"},
		"the redirect is not the one": {func(q url.Values) { q.Set("redirect_uri", "https://client.example/callback/") }, "invalid_redirect_uri"},
	} {
		q := e.authorizeQuery(c, p, "")
		tc.change(q)
		f := e.consentFragment(t, e.authorize(t, q))
		if f.Get("error") != tc.error || f.Get("request") != "" {
			t.Errorf("%s: %v", name, f)
		}
	}
	if _, ok := e.logs.Find("oauth: client metadata document refused"); !ok {
		t.Error("a refused document is not logged as a warning")
	}

	for name, tc := range map[string]struct {
		change func(url.Values)
		error  string
	}{
		"no PKCE":           {func(q url.Values) { q.Del("code_challenge") }, "invalid_request"},
		"plain PKCE":        {func(q url.Values) { q.Set("code_challenge_method", "plain") }, "invalid_request"},
		"no PKCE method":    {func(q url.Values) { q.Del("code_challenge_method") }, "invalid_request"},
		"a short challenge": {func(q url.Values) { q.Set("code_challenge", "abc") }, "invalid_request"},
		"implicit":          {func(q url.Values) { q.Set("response_type", "token") }, "unsupported_response_type"},
		"no response type":  {func(q url.Values) { q.Del("response_type") }, "unsupported_response_type"},
		"unknown scopes":    {func(q url.Values) { q.Set("scope", "admin everything") }, "invalid_scope"},
		"another resource":  {func(q url.Values) { q.Set("resource", "https://"+e.other+"/mcp") }, "invalid_target"},
		"a very long state": {func(q url.Values) { q.Set("state", strings.Repeat("s", 1025)) }, "invalid_request"},
		// A NUL or invalid UTF-8 is the client's error, not a failed write (regression: it was 500).
		"a NUL in the state":    {func(q url.Values) { q.Set("state", "st\x00") }, "invalid_request"},
		"a state of no UTF-8":   {func(q url.Values) { q.Set("state", "st\xff") }, "invalid_request"},
		"a line break in state": {func(q url.Values) { q.Set("state", "st\n") }, "invalid_request"},
		"another's resource":    {func(q url.Values) { q.Set("resource", "https://elsewhere.example/mcp") }, "invalid_target"},
	} {
		q := e.authorizeQuery(c, p, "")
		tc.change(q)
		loc := e.authorize(t, q)
		got := loc.Query()
		if loc.Scheme+"://"+loc.Host+loc.Path != c.redirect || got.Get("error") != tc.error || got.Get("iss") != e.origin ||
			(!strings.Contains(name, "state") && got.Get("state") != "st-123") || got.Get("code") != "" {
			t.Errorf("%s: %s", name, loc)
		}
	}

	// Without a resource and a scope it asks for both scopes of this workspace's /mcp; unknown scopes
	// beside known ones are left out.
	q := e.authorizeQuery(c, p, "")
	q.Del("resource")
	q.Del("scope")
	req, err := oauth.NewReader(e.st, nil).Request(t.Context(), e.owner, e.requestOf(t, q))
	if err != nil || strings.Join(scopes(req.Scopes), " ") != "crm:read crm:write" || req.ClientName != "Claude Desktop" ||
		req.ClientKind != oauth.ClientMetadataDocument || req.RedirectHost != "client.example" || req.RedirectURI != c.redirect {
		t.Errorf("a request without resource and scope: %+v %v", req, err)
	}
	q = e.authorizeQuery(c, p, "crm:read offline_access")
	req, err = oauth.NewReader(e.st, nil).Request(t.Context(), e.owner, e.requestOf(t, q))
	if err != nil || strings.Join(scopes(req.Scopes), " ") != "crm:read" {
		t.Errorf("crm:read with an unknown scope: %+v %v", req, err)
	}
}

func scopes(s []agent.Scope) []string {
	out := make([]string, len(s))
	for i := range s {
		out[i] = string(s[i])
	}
	return out
}

// The consent page: owners and admins read the request and decide it once, within 10 minutes; members
// may do neither. Denying sends the client access_denied. Only an active agent of the workspace takes
// a grant.
func TestConsent(t *testing.T) {
	e := newEnv(t)
	c := e.metadataClient()
	p := newPKCE()
	reader := oauth.NewReader(e.st, e.clock.now)
	member := &command.Actor{Kind: command.ActorUser, ID: uuid.Must(uuid.NewV7()), Workspace: e.ws, Role: command.RoleMember}
	anAgent := &command.Actor{Kind: command.ActorAgent, ID: e.agentID, Workspace: e.ws, Role: command.RoleMember}

	id := e.requestOf(t, e.authorizeQuery(c, p, ""))
	for _, actor := range []*command.Actor{member, anAgent} {
		if _, err := reader.Request(t.Context(), actor, id); !errors.Is(err, command.ErrForbidden) {
			t.Errorf("%s reads the request: %v", actor.Kind, err)
		}
		if code := refusal(t, e, actor, "oauth.authorize", oauth.AuthorizeInput{RequestID: id, AgentID: e.agentID}); code != "forbidden" {
			t.Errorf("%s approves: %s", actor.Kind, code)
		}
	}
	if _, err := reader.Request(t.Context(), e.otherOwner, id); err == nil {
		t.Error("another workspace's owner reads the request")
	}
	if code := refusal(t, e, e.owner, "oauth.authorize", oauth.AuthorizeInput{RequestID: id, AgentID: uuid.Must(uuid.NewV7())}); code != "agent_not_found" {
		t.Errorf("an unknown agent: %s", code)
	}
	stopped := run[agent.Agent](t, e, e.owner, "agent.create", agent.CreateAgentInput{Name: "Stopped", AllLines: true}).ID
	run[agent.UpdatedAgent](t, e, e.owner, "agent.deactivate", agent.AgentInput{AgentID: stopped})
	if code := refusal(t, e, e.owner, "oauth.authorize", oauth.AuthorizeInput{RequestID: id, AgentID: stopped}); code != "agent_deactivated" {
		t.Errorf("a deactivated agent: %s", code)
	}
	// Approved once; then it is gone.
	e.approve(t, id, e.agentID)
	if _, err := reader.Request(t.Context(), e.owner, id); !errors.Is(err, oauth.ErrRequestNotFound) {
		t.Errorf("a decided request: %v", err)
	}
	if code := refusal(t, e, e.owner, "oauth.authorize", oauth.AuthorizeInput{RequestID: id, AgentID: e.agentID}); code != "oauth_request_not_found" {
		t.Errorf("approved twice: %s", code)
	}

	// Denied: the client learns access_denied, with its state and iss.
	id = e.requestOf(t, e.authorizeQuery(c, p, ""))
	denied := run[oauth.Denied](t, e, e.owner, "oauth.deny", oauth.DenyInput{RequestID: id})
	u, _ := url.Parse(denied.RedirectURL)
	if q := u.Query(); u.Host != "client.example" || q.Get("error") != "access_denied" || q.Get("state") != "st-123" || q.Get("iss") != e.origin {
		t.Errorf("denied: %s", denied.RedirectURL)
	}
	if code := refusal(t, e, e.owner, "oauth.deny", oauth.DenyInput{RequestID: id}); code != "oauth_request_not_found" {
		t.Errorf("denied twice: %s", code)
	}
	// The event keeps the client's state out, as oauth_request.create's does (R-3.13.14), and so does
	// an idempotent replay, which answers no redirect.
	if events := eventsOf(t, e); !strings.Contains(events["oauth.deny"], `"actor_kind"`) || strings.Contains(events["oauth.deny"], "st-123") {
		t.Errorf("the deny event: %v", events["oauth.deny"])
	}
	id = e.requestOf(t, e.authorizeQuery(c, p, ""))
	denyOpts := command.Options{IdempotencyKey: "deny-1"}
	firstDeny, derr := e.layer.Run(t.Context(), e.owner, "oauth.deny", oauth.DenyInput{RequestID: id}, denyOpts)
	if derr != nil {
		t.Fatal(derr)
	}
	againDeny, derr := e.layer.Run(t.Context(), e.owner, "oauth.deny", oauth.DenyInput{RequestID: id}, denyOpts)
	fd, _ := firstDeny.Output.(oauth.Denied)
	ad, _ := againDeny.Output.(oauth.Denied)
	if derr != nil || !againDeny.Replayed || ad.RedirectURL != "" || !strings.Contains(fd.RedirectURL, "state=st-123") {
		t.Errorf("the deny replay: %+v %v", againDeny, derr)
	}

	// Expired after 10 minutes.
	id = e.requestOf(t, e.authorizeQuery(c, p, ""))
	if _, err := reader.Request(t.Context(), e.owner, id); err != nil {
		t.Fatal(err)
	}
	e.clock.advance(oauth.RequestLifetime)
	if _, err := reader.Request(t.Context(), e.owner, id); !errors.Is(err, oauth.ErrRequestNotFound) {
		t.Errorf("an expired request: %v", err)
	}
	if code := refusal(t, e, e.owner, "oauth.authorize", oauth.AuthorizeInput{RequestID: id, AgentID: e.agentID}); code != "oauth_request_not_found" {
		t.Errorf("approving an expired request: %s", code)
	}
	// The connected clients of an unknown agent.
	if _, err := reader.Grants(t.Context(), e.owner, uuid.Must(uuid.NewV7())); !errors.Is(err, agent.ErrAgentNotFound) {
		t.Errorf("an unknown agent's grants: %v", err)
	}
	// The idempotent replay of an approval answers the grant without the code.
	id = e.requestOf(t, e.authorizeQuery(c, p, ""))
	opts := command.Options{IdempotencyKey: "approve-1"}
	first, err := e.layer.Run(t.Context(), e.owner, "oauth.authorize", oauth.AuthorizeInput{RequestID: id, AgentID: e.agentID}, opts)
	if err != nil {
		t.Fatal(err)
	}
	again, err := e.layer.Run(t.Context(), e.owner, "oauth.authorize", oauth.AuthorizeInput{RequestID: id, AgentID: e.agentID}, opts)
	a, _ := again.Output.(oauth.Authorized)
	f, _ := first.Output.(oauth.Authorized)
	if err != nil || !again.Replayed || a.RedirectURL != "" || a.Grant.ID != f.Grant.ID || !strings.Contains(f.RedirectURL, "code=") {
		t.Errorf("the replay: %+v %v", again, err)
	}
}

// Dynamic registration takes public clients with valid redirect URIs, from a client address at most 20
// times an hour; a client never used is gone after a day.
func TestRegistration(t *testing.T) {
	e := newEnv(t)
	for name, tc := range map[string]struct {
		body  any
		error string
	}{
		"no redirect":          {map[string]any{"client_name": "X"}, "invalid_redirect_uri"},
		"an http redirect":     {map[string]any{"redirect_uris": []string{"http://client.example/cb"}}, "invalid_redirect_uri"},
		"a javascript one":     {map[string]any{"redirect_uris": []string{"javascript:alert(1)"}}, "invalid_redirect_uri"},
		"a confidential one":   {map[string]any{"redirect_uris": []string{"https://c.example/cb"}, "token_endpoint_auth_method": "client_secret_basic"}, "invalid_client_metadata"},
		"the implicit grant":   {map[string]any{"redirect_uris": []string{"https://c.example/cb"}, "grant_types": []string{"implicit"}}, "invalid_client_metadata"},
		"a token response":     {map[string]any{"redirect_uris": []string{"https://c.example/cb"}, "response_types": []string{"token"}}, "invalid_client_metadata"},
		"no JSON object":       {"[1,2]", "invalid_client_metadata"},
		"eleven redirect URIs": {map[string]any{"redirect_uris": strings.Split(strings.Repeat("https://c.example/cb,", 11), ",")[:11]}, "invalid_redirect_uri"},
	} {
		status, body := e.postRegistration(t, tc.body)
		if status != http.StatusBadRequest || str(body, "error") != tc.error {
			t.Errorf("%s: %d %v", name, status, body)
		}
	}
	resp := e.do(t.Context(), t, e.host, http.MethodPost, oauth.RegisterPath, http.Header{"Content-Type": {"text/plain"}}, strings.NewReader("{}"))
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("not JSON: %d", resp.StatusCode)
	}

	// A nameless client is named after its redirect host; an app's own scheme and a loopback listener
	// on any port are fine.
	status, body := e.postRegistration(t, map[string]any{"redirect_uris": []string{"cursor://anysphere.cursor/oauth", "http://127.0.0.1/cb"}})
	if status != http.StatusCreated || str(body, "client_name") != "cursor:" || str(body, "token_endpoint_auth_method") != "none" {
		t.Errorf("registered: %d %v", status, body)
	}
	unused := str(body, "client_id")
	c := client{id: unused, redirect: "http://127.0.0.1:49152/cb"}
	loc := e.authorize(t, e.authorizeQuery(c, newPKCE(), ""))
	if f := e.consentFragment(t, loc); f.Get("request") == "" {
		t.Errorf("a loopback redirect on another port: %v", f)
	}

	// A day later, the next registration clears it: it was never used.
	used := e.register(t, "https://used.example/cb")
	e.tokens(t, used, "")
	e.clock.advance(oauth.UnusedClientLifetime + time.Minute)
	e.register(t, "https://later.example/cb")
	if f := e.consentFragment(t, e.authorize(t, e.authorizeQuery(c, newPKCE(), ""))); f.Get("error") != "invalid_client" {
		t.Errorf("an unused client a day later: %v", f)
	}
	if f := e.consentFragment(t, e.authorize(t, e.authorizeQuery(used, newPKCE(), ""))); f.Get("request") == "" {
		t.Errorf("a used client a day later: %v", f)
	}
}

// Registrations are limited per client address.
func TestRegistrationLimit(t *testing.T) {
	e := newEnv(t)
	for range oauth.RegisterPerIP.Max {
		e.register(t, "https://c.example/cb")
	}
	status, body := e.postRegistration(t, map[string]any{"redirect_uris": []string{"https://c.example/cb"}})
	if status != http.StatusTooManyRequests || str(body, "error") != "too_many_attempts" {
		t.Errorf("over the limit: %d %v", status, body)
	}
}
