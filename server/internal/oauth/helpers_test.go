package oauth_test

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chaordic-io/crm/server/internal/agent"
	"github.com/chaordic-io/crm/server/internal/app"
	"github.com/chaordic-io/crm/server/internal/auth"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/config"
	"github.com/chaordic-io/crm/server/internal/oauth"
	"github.com/chaordic-io/crm/server/internal/publicfetch"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/telemetry"
	"github.com/chaordic-io/crm/server/internal/testutil"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// clock is a clock the tests move.
type clock struct {
	mu sync.Mutex
	at time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(d)
}

// documents serves Client ID Metadata Documents over TLS on the loopback address, as a client's own
// site would, and counts the fetches.
type documents struct {
	srv     *httptest.Server
	mu      sync.Mutex
	docs    map[string]string
	fetches map[string]int
}

func newDocuments(t *testing.T) *documents {
	t.Helper()
	d := &documents{docs: map[string]string{}, fetches: map[string]int{}}
	d.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		d.mu.Lock()
		body, ok := d.docs[r.URL.Path]
		d.fetches[r.URL.Path]++
		d.mu.Unlock()
		switch {
		case r.URL.Path == "/redirect.json":
			http.Redirect(w, r, "/other.json", http.StatusFound)
		case !ok:
			http.NotFound(w, r)
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, body)
		}
	}))
	t.Cleanup(d.srv.Close)
	return d
}

// add serves a client's document at path, its client_id its own URL, and answers that URL.
func (d *documents) add(path, name string, redirects ...string) string {
	id := d.srv.URL + path
	doc, err := json.Marshal(map[string]any{
		"client_id": id, "client_name": name, "redirect_uris": redirects,
		"grant_types": []string{"authorization_code", "refresh_token"}, "token_endpoint_auth_method": "none",
	})
	if err != nil {
		panic(err)
	}
	d.put(path, string(doc))
	return id
}

func (d *documents) put(path, body string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.docs[path] = body
}

func (d *documents) count(path string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.fetches[path]
}

// fetcher reads the documents: it trusts their server and allows the loopback address it is on.
func (d *documents) fetcher(opts ...oauth.FetcherOption) *oauth.Fetcher {
	pool := x509.NewCertPool()
	pool.AddCert(d.srv.Certificate())
	return oauth.NewFetcher(append([]oauth.FetcherOption{oauth.WithClientOptions(
		publicfetch.WithTLSConfig(&tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}),
		publicfetch.WithAddressCheck(func(a netip.Addr) bool { return a.IsLoopback() }),
	)}, opts...)...)
}

// env is crmd as it serves (app.MountCRM), with the OAuth server's documents on the loopback address.
// Hosted (newEnv), two workspaces under crm.test, reached through the Host header; self-hosted
// (newSingleEnv), the one workspace at the server's own URL, as an MCP client reaches it.
type env struct {
	url        string // where the server listens
	host       string // the first workspace's host
	other      string // the second workspace's host (hosted only)
	origin     string // the first workspace's origin: the issuer
	ws         uuid.UUID
	st         *store.Store
	pool       *pgxpool.Pool // the store's, for watching who waits for a lock
	layer      *command.Layer
	owner      *command.Actor
	otherOwner *command.Actor
	agentID    uuid.UUID
	clock      *clock
	logs       *testutil.Logs
	docs       *documents
}

func newEnv(t *testing.T) *env {
	t.Helper()
	return build(t, false)
}

func newSingleEnv(t *testing.T) *env {
	t.Helper()
	return build(t, true)
}

func build(t *testing.T, single bool) *env {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	listen := "http://" + ln.Addr().String()
	d := testutil.NewDB(t)
	st := store.New(d.App)
	slugA, slugB := testutil.WorkspaceSlug(), testutil.WorkspaceSlug()
	origins := auth.Origins{BaseDomain: "crm.test"}
	overrides := map[string]string{}
	if single {
		origins = auth.Origins{SingleWorkspace: slugA, PublicURL: listen}
		overrides = map[string]string{config.EnvBaseDomain: "", config.EnvSingleWorkspace: slugA, config.EnvPublicURL: listen}
	}
	svc := auth.New(&auth.Config{Store: st, Origins: origins, SessionKey: make([]byte, 32)})
	create := func(slug, name string) workspace.CreateOutput {
		out, cerr := workspace.Create(t.Context(), st, svc, workspace.CreateInput{Slug: slug, Name: name, OwnerEmail: "olive@example.com", OwnerName: "Olive"})
		if cerr != nil {
			t.Fatal(cerr)
		}
		return out
	}
	a, b := create(slugA, "Acme"), create(slugB, "Beta")

	tel, err := telemetry.Setup(t.Context(), "", "test")
	if err != nil {
		t.Fatal(err)
	}
	_, logs := testutil.CaptureLogs(t)
	cfg := testutil.Config(t, overrides)
	server := app.New(&cfg, slog.New(telemetry.WithTraceIDs(logs.Handler())), tel)
	c := &clock{at: time.Now()}
	docs := newDocuments(t)
	layer := server.MountCRM(st, svc, app.WithStore(st), app.WithClock(c.now), app.WithClientFetcher(docs.fetcher()))
	srv := httptest.NewUnstartedServer(server.Handler())
	_ = srv.Listener.Close()
	srv.Listener = ln
	srv.Start()
	t.Cleanup(srv.Close)

	e := &env{url: listen, ws: a.Workspace.ID, st: st, pool: d.App, layer: layer, clock: c, logs: logs, docs: docs}
	if single {
		e.host, e.origin = ln.Addr().String(), listen
	} else {
		e.host, e.other, e.origin = slugA+".crm.test", slugB+".crm.test", "https://"+slugA+".crm.test"
	}
	e.owner, err = workspace.ActorFor(t.Context(), st, a.Workspace.ID, a.Owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	e.otherOwner, err = workspace.ActorFor(t.Context(), st, b.Workspace.ID, b.Owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	e.agentID = run[agent.Agent](t, e, e.owner, "agent.create", agent.CreateAgentInput{Name: "Claude Desktop", AllLines: true}).ID
	return e
}

// run runs a command, failing the test on an error.
func run[Out any](t *testing.T, e *env, actor *command.Actor, name string, in any) Out {
	t.Helper()
	res, err := e.layer.Run(t.Context(), actor, name, in, command.Options{})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	out, ok := res.Output.(Out)
	if !ok {
		t.Fatalf("%s: output %T", name, res.Output)
	}
	return out
}

// refusal is the code of a command's expected refusal, failing the test when it ran or failed.
func refusal(t *testing.T, e *env, actor *command.Actor, name string, in any) string {
	t.Helper()
	_, err := e.layer.Run(t.Context(), actor, name, in, command.Options{})
	ce, ok := errors.AsType[*command.Error](err)
	if !ok {
		t.Fatalf("%s: %v, want a refusal", name, err)
	}
	return ce.Code
}

// answer is a response, read whole.
type answer struct {
	StatusCode int
	Header     http.Header
	body       []byte
}

// do sends a request to the host, following no redirect, and reads the answer.
func (e *env) do(ctx context.Context, t *testing.T, host, method, path string, header http.Header, body io.Reader) *answer {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, method, e.url+path, body)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = host
	for k, v := range header {
		req.Header[k] = v
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return &answer{StatusCode: resp.StatusCode, Header: resp.Header, body: raw}
}

// get is a GET to the first workspace's host.
func (e *env) get(t *testing.T, path string) *answer {
	t.Helper()
	return e.do(t.Context(), t, e.host, http.MethodGet, path, nil, http.NoBody)
}

// postForm posts the form to the host and answers the status and the JSON body.
func (e *env) postForm(t *testing.T, host, path string, form url.Values) (status int, body map[string]any) {
	t.Helper()
	resp := e.do(t.Context(), t, host, http.MethodPost, path, http.Header{"Content-Type": {"application/x-www-form-urlencoded"}}, strings.NewReader(form.Encode()))
	return resp.StatusCode, jsonOf(t, resp)
}

// postRegistration posts the registration request to the first workspace's /oauth/register and answers the status and the JSON body.
func (e *env) postRegistration(t *testing.T, in any) (status int, body map[string]any) {
	t.Helper()
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	resp := e.do(t.Context(), t, e.host, http.MethodPost, oauth.RegisterPath, http.Header{"Content-Type": {"application/json"}}, strings.NewReader(string(raw)))
	return resp.StatusCode, jsonOf(t, resp)
}

func jsonOf(t *testing.T, a *answer) map[string]any {
	t.Helper()
	out := map[string]any{}
	if len(a.body) > 0 {
		if err := json.Unmarshal(a.body, &out); err != nil {
			t.Fatalf("not JSON: %q", a.body)
		}
	}
	return out
}

// pkce is a code verifier and its S256 challenge.
type pkce struct{ verifier, challenge string }

func newPKCE() pkce {
	v := strings.ReplaceAll(uuid.NewString()+uuid.NewString(), "-", "")
	return pkce{verifier: v, challenge: oauth.Challenge(v)}
}

// client is a client as the tests drive it.
type client struct{ id, redirect string }

// register registers a client dynamically with the redirect URI.
func (e *env) register(t *testing.T, redirect string) client {
	t.Helper()
	status, body := e.postRegistration(t, map[string]any{"client_name": "Old Client", "redirect_uris": []string{redirect}})
	id, _ := body["client_id"].(string)
	if status != http.StatusCreated || id == "" {
		t.Fatalf("register: %d %v", status, body)
	}
	return client{id: id, redirect: redirect}
}

// metadataClient serves a client's metadata document with its redirect URI, https://client.example/callback.
func (e *env) metadataClient() client {
	const redirect = "https://client.example/callback"
	return client{id: e.docs.add("/clients/"+uuid.NewString()+".json", "Claude Desktop", redirect), redirect: redirect}
}

// authorizeQuery is a valid authorisation request of the client: PKCE, the scopes, a state, and this
// workspace's resource.
func (e *env) authorizeQuery(c client, p pkce, scope string) url.Values {
	return url.Values{
		"response_type": {"code"}, "client_id": {c.id}, "redirect_uri": {c.redirect}, "code_challenge": {p.challenge},
		"code_challenge_method": {"S256"}, "scope": {scope}, "state": {"st-123"}, "resource": {e.origin + "/mcp"},
	}
}

// authorize sends the browser to /oauth/authorize and answers where it is sent next.
func (e *env) authorize(t *testing.T, q url.Values) *url.URL {
	t.Helper()
	resp := e.get(t, oauth.AuthorizePath+"?"+q.Encode())
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("authorize: %d", resp.StatusCode)
	}
	loc, err := url.Parse(resp.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

// consentFragment is the consent page's fragment parameters of a redirect to it.
func (e *env) consentFragment(t *testing.T, loc *url.URL) url.Values {
	t.Helper()
	if loc.Scheme+"://"+loc.Host != e.origin || loc.Path != oauth.ConsentPath {
		t.Fatalf("not the consent page: %s", loc)
	}
	f, err := url.ParseQuery(loc.Fragment)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// requestOf is the request id the consent page opens with.
func (e *env) requestOf(t *testing.T, q url.Values) uuid.UUID {
	t.Helper()
	f := e.consentFragment(t, e.authorize(t, q))
	id, err := uuid.Parse(f.Get("request"))
	if err != nil {
		t.Fatalf("no request: %v", f)
	}
	return id
}

// approve approves the request for the agent as the owner and answers the redirect's parameters.
func (e *env) approve(t *testing.T, request, agentID uuid.UUID) url.Values {
	t.Helper()
	out := run[oauth.Authorized](t, e, e.owner, "oauth.authorize", oauth.AuthorizeInput{RequestID: request, AgentID: agentID})
	u, err := url.Parse(out.RedirectURL)
	if err != nil {
		t.Fatal(err)
	}
	return u.Query()
}

// code goes through authorize and consent for the client and answers the code.
func (e *env) code(t *testing.T, c client, p pkce, scope string) string {
	t.Helper()
	return e.codeFor(t, c, p, scope, e.agentID)
}

// codeFor is code with the grant bound to the agent.
func (e *env) codeFor(t *testing.T, c client, p pkce, scope string, agentID uuid.UUID) string {
	t.Helper()
	q := e.approve(t, e.requestOf(t, e.authorizeQuery(c, p, scope)), agentID)
	if q.Get("state") != "st-123" || q.Get("iss") != e.origin || q.Get("code") == "" {
		t.Fatalf("the redirect: %v", q)
	}
	return q.Get("code")
}

// exchangeForm is the token request for the code.
func (e *env) exchangeForm(c client, code string, p pkce) url.Values {
	return url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "client_id": {c.id}, "redirect_uri": {c.redirect},
		"code_verifier": {p.verifier}, "resource": {e.origin + "/mcp"},
	}
}

// tokens goes through the whole flow for the client and answers the token answer.
func (e *env) tokens(t *testing.T, c client, scope string) map[string]any {
	t.Helper()
	p := newPKCE()
	status, body := e.postForm(t, e.host, oauth.TokenPath, e.exchangeForm(c, e.code(t, c, p, scope), p))
	if status != http.StatusOK {
		t.Fatalf("token: %d %v", status, body)
	}
	return body
}

// rpc posts a JSON-RPC request to the host's /mcp with the token and answers the body.
func (e *env) rpc(t *testing.T, token, method string, params any) string {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	if err != nil {
		t.Fatal(err)
	}
	h := http.Header{"Content-Type": {"application/json"}, "Accept": {"application/json, text/event-stream"}, "Authorization": {"Bearer " + token}}
	return string(e.do(t.Context(), t, e.host, http.MethodPost, "/mcp", h, strings.NewReader(string(raw))).body)
}

// mcp posts an MCP initialize to the host's /mcp with the token and answers the response.
func (e *env) mcp(t *testing.T, host, token string) *answer {
	t.Helper()
	body := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`
	h := http.Header{"Content-Type": {"application/json"}, "Accept": {"application/json, text/event-stream"}}
	if token != "" {
		h.Set("Authorization", "Bearer "+token)
	}
	return e.do(t.Context(), t, host, http.MethodPost, "/mcp", h, strings.NewReader(body))
}

func str(m map[string]any, k string) string {
	s, _ := m[k].(string)
	return s
}
