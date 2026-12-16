package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.yaml.in/yaml/v3"

	"github.com/chaordic-io/crm/server/internal/auth"
	"github.com/chaordic-io/crm/server/internal/capture"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/httpapi"
	"github.com/chaordic-io/crm/server/internal/ingest"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/testutil"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// captureServer is crmd's API with two workspaces, a line in the first and a capture token of it.
type captureServer struct {
	f      fixture
	url    string
	host   string
	other  string // the second workspace's host
	line   uuid.UUID
	token  string
	reader *sdkmetric.ManualReader
}

func newCaptureServer(t *testing.T, opts ...func(st *store.Store) []Option) *captureServer {
	t.Helper()
	d := testutil.NewDB(t)
	st := store.New(d.App)
	svc := auth.New(&auth.Config{Store: st, Origins: auth.Origins{BaseDomain: "crm.test"}, SessionKey: make([]byte, 32)})
	create := func(name string) workspace.CreateOutput {
		out, err := workspace.Create(t.Context(), st, svc, workspace.CreateInput{Slug: testutil.WorkspaceSlug(), Name: name, OwnerEmail: "olive@example.com", OwnerName: "Olive"})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	a, b := create("Acme"), create("Beta")
	layer := command.NewLayer(st, Commands(svc))
	system := &command.Actor{Kind: command.ActorSystem, Workspace: a.Workspace.ID}
	res, err := layer.Run(t.Context(), system, "business_line.create", workspace.CreateBusinessLineInput{Name: "Inbound"}, command.Options{})
	if err != nil {
		t.Fatal(err)
	}
	line, _ := res.Output.(workspace.BusinessLine)
	res, err = layer.Run(t.Context(), system, "capture_token.create", capture.CreateCaptureTokenInput{Name: "Form", BusinessLineID: line.ID}, command.Options{})
	if err != nil {
		t.Fatal(err)
	}
	tok, _ := res.Output.(capture.CreatedCaptureToken)

	f := newFixture(t)
	reader := sdkmetric.NewManualReader()
	f.app.tel.MeterProvider = sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	options := []Option{WithStore(st)}
	if len(opts) > 0 {
		options = opts[0](st)
	}
	f.app.MountAPI(layer, svc, Queries(st, svc), options...)
	srv := f.server(t)
	return &captureServer{
		f: f, url: srv.URL, host: a.Workspace.Slug + ".crm.test", other: b.Workspace.Slug + ".crm.test",
		line: line.ID, token: tok.Secret, reader: reader,
	}
}

// send makes the request on the host with the bearer token, answering the status and the decoded body.
func (s *captureServer) send(t *testing.T, method, path, host, token, body string) (status int, answer map[string]any) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, s.url+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Host = host
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out) // an empty body leaves it nil
	return resp.StatusCode, out
}

func (s *captureServer) submit(t *testing.T, host, token, email string) (status int, answer map[string]any) {
	t.Helper()
	return s.send(t, http.MethodPost, "/v1/commands/capture.submit", host, token,
		`{"businessLineId":"`+s.line.String()+`","person":{"email":"`+email+`"},"attribution":{"utmSource":"ads"}}`)
}

// A capture token runs capture.submit over REST on its workspace's host with no session and no CSRF
// token; on another workspace's host it is 401, and it reads no query (queries take the session only).
// The token reaches no log line or span, and crm_capture_total counts the captures by result
// (docs/SPEC.md R-3.9.2, R-3.9.6).
func TestCaptureOverREST(t *testing.T) {
	s := newCaptureServer(t)
	status, body := s.submit(t, s.host, s.token, "ann@example.com")
	if status != http.StatusOK || body["created"] != true || body["leadId"] == nil {
		t.Fatalf("capture: %d %v", status, body)
	}
	if status, body = s.submit(t, s.host, s.token, "ann@example.com"); status != http.StatusOK || body["created"] != false {
		t.Errorf("the second capture: %d %v", status, body)
	}
	if status, body = s.submit(t, s.other, s.token, "bo@example.com"); status != http.StatusUnauthorized || body["code"] != "unauthenticated" {
		t.Errorf("on another workspace's host: %d %v", status, body)
	}
	unknown, _, _ := capture.NewToken()
	if status, body = s.submit(t, s.host, unknown, "bo@example.com"); status != http.StatusUnauthorized || body["code"] != "unauthenticated" {
		t.Errorf("an unknown token: %d %v", status, body)
	}
	if status, body = s.send(t, http.MethodGet, "/v1/leads", s.host, s.token, ""); status != http.StatusUnauthorized {
		t.Errorf("a query with the token: %d %v", status, body)
	}
	if status, body = s.send(t, http.MethodPost, "/v1/commands/business_line.create", s.host, s.token, `{"name":"Mine"}`); status != http.StatusForbidden || body["code"] != "forbidden" {
		t.Errorf("another command with the token: %d %v", status, body)
	}
	if status, _ = s.submit(t, s.host, s.token, "not an address"); status != http.StatusUnprocessableEntity {
		t.Errorf("an invalid capture: %d", status)
	}

	secret := s.token[len(capture.TokenPrefix):]
	for _, r := range s.f.logs.Records() {
		if strings.Contains(fmt.Sprint(r.Message, r.Attrs), secret) {
			t.Errorf("log %q holds the token", r.Message)
		}
	}
	for _, span := range s.f.spans.Ended() {
		for _, a := range span.Attributes() {
			if strings.Contains(a.Value.String(), secret) {
				t.Errorf("span %s: attribute %s holds the token", span.Name(), a.Key)
			}
		}
	}
	counts := captureCounts(t, s.reader)
	if counts[captureCreated] != 1 || counts[captureExisting] != 1 || counts[captureRefused] != 1 {
		t.Errorf("crm_capture_total %v", counts)
	}
}

// Without the store (no WithStore or WithIngest) the server reads no bearer token: 401.
func TestCaptureNeedsTheStore(t *testing.T) {
	s := newCaptureServer(t, func(*store.Store) []Option { return nil })
	if status, body := s.submit(t, s.host, s.token, "ann@example.com"); status != http.StatusUnauthorized || body["code"] != "unauthenticated" {
		t.Errorf("capture without the store: %d %v", status, body)
	}
}

// crmd turns capture tokens on with WithIngest alone (cmd/crmd passes no WithStore), with or without
// the ingest server key: a capture token runs capture.submit either way (docs/SPEC.md R-3.9.2).
func TestCaptureWithIngestOnly(t *testing.T) {
	for name, secrets := range map[string]*ingest.Secrets{"no ingest key": nil, "an ingest key": ingest.NewSecrets(bytes.Repeat([]byte{1}, 32))} {
		t.Run(name, func(t *testing.T) {
			s := newCaptureServer(t, func(st *store.Store) []Option { return []Option{WithIngest(st, secrets)} })
			if status, body := s.submit(t, s.host, s.token, "ann@example.com"); status != http.StatusOK || body["created"] != true {
				t.Errorf("capture with WithIngest only: %d %v", status, body)
			}
		})
	}
}

// A capture token over its rate is 429 too_many_attempts with Retry-After (docs/SPEC.md R-3.9.2). The
// clock is frozen, so no token refills while the burst is sent, however long the requests take.
func TestCaptureRateLimited(t *testing.T) {
	frozen := time.Now()
	s := newCaptureServer(t, func(st *store.Store) []Option {
		return []Option{WithStore(st), WithClock(func() time.Time { return frozen })}
	})
	for i := range capture.RequestBurst {
		if status, body := s.send(t, http.MethodPost, "/v1/commands/capture.submit", s.host, s.token, `{}`); status != http.StatusUnprocessableEntity {
			t.Fatalf("request %d: %d %v", i, status, body)
		}
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, s.url+"/v1/commands/capture.submit", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Host = s.host
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+s.token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests || resp.Header.Get("Retry-After") == "" {
		t.Errorf("over the burst: %d, Retry-After %q", resp.StatusCode, resp.Header.Get("Retry-After"))
	}
}

// captureResult labels a run of capture.submit: created, existing (the open lead answered), refused
// (an expected outcome), failed, or replayed (an idempotent replay, which opened nothing; assumed
// 2026-12-15, not confirmed; docs/assumptions/inbound.md).
func TestCaptureResult(t *testing.T) {
	for _, tt := range []struct {
		res  command.Result
		err  error
		want string
	}{
		{command.Result{Output: capture.Captured{Created: true}}, nil, captureCreated},
		{command.Result{Output: capture.Captured{}}, nil, captureExisting},
		{command.Result{Output: capture.Captured{Created: true}, Replayed: true}, nil, captureReplayed},
		{command.Result{Output: json.RawMessage(`{"created":true}`), Replayed: true}, nil, captureReplayed},
		{command.Result{Output: json.RawMessage(`{}`)}, nil, captureCreated},
		{command.Result{}, command.ErrForbidden, captureRefused},
		{command.Result{}, errors.New("the disk is on fire"), captureFailed},
		{command.Result{}, context.DeadlineExceeded, captureFailed},
	} {
		if got := captureResult(tt.res, tt.err); got != tt.want {
			t.Errorf("captureResult(%+v, %v) = %s, want %s", tt.res, tt.err, got, tt.want)
		}
	}
}

// captureCounts are the counts of crm_capture_total by result.
func captureCounts(t *testing.T, reader *sdkmetric.ManualReader) map[string]int64 {
	t.Helper()
	var rm metricdata.ResourceMetrics
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := reader.Collect(ctx, &rm); err != nil {
		t.Fatal(err)
	}
	out := map[string]int64{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			sum, ok := m.Data.(metricdata.Sum[int64])
			if m.Name != "crm_capture_total" || !ok {
				continue
			}
			for _, p := range sum.DataPoints {
				v, _ := p.Attributes.Value("result")
				out[v.AsString()] += p.Value
			}
		}
	}
	return out
}

// tokensClient is a workspace with an owner and a member signed in, a line and a capture token of it,
// on crmd's API.
type tokensClient struct {
	line, other uuid.UUID
	token       capture.CreatedCaptureToken
	// get reads the path as the owner (owner true) or the member.
	get func(path string, owner bool) (int, map[string]any)
}

func newTokensClient(t *testing.T) tokensClient {
	t.Helper()
	w := newMemberREST(t, func(_, _ uuid.UUID) auth.InviteCreateInput {
		return auth.InviteCreateInput{Email: "mo@example.com", Role: command.RoleMember, AllLines: true}
	}, WithStore)
	tok, _ := w.run("capture_token.create", capture.CreateCaptureTokenInput{Name: "Form", BusinessLineID: w.inbound}).(capture.CreatedCaptureToken)
	revoked, _ := w.run("capture_token.create", capture.CreateCaptureTokenInput{Name: "Old form", BusinessLineID: w.outbound}).(capture.CreatedCaptureToken)
	w.run("capture_token.revoke", capture.RevokeCaptureTokenInput{TokenID: revoked.ID})
	return tokensClient{line: w.inbound, other: w.outbound, token: tok, get: w.get}
}

// memberREST is a workspace on crmd's API with the owner and one invited member, Mo, signed in, and
// two business lines, Inbound and Outbound.
type memberREST struct {
	inbound, outbound uuid.UUID
	// run runs a command as the owner and returns its output, failing the test on an error.
	run func(name string, in any) any
	// get reads the path as the owner (asOwner true) or the member.
	get func(path string, asOwner bool) (int, map[string]any)
}

// newMemberREST builds a memberREST; invite gives Mo's invite from the two lines' ids (its line
// scope), and withStore, when set, mounts the API with the store (WithStore).
func newMemberREST(t *testing.T, invite func(inbound, outbound uuid.UUID) auth.InviteCreateInput, withStore func(*store.Store) Option) memberREST {
	t.Helper()
	d := testutil.NewDB(t)
	st := store.New(d.App)
	mail := &mailbox{}
	svc := auth.New(&auth.Config{Store: st, Origins: auth.Origins{BaseDomain: "crm.test"}, SessionKey: make([]byte, 32), Mailer: mail})
	out, err := workspace.Create(t.Context(), st, svc, workspace.CreateInput{Slug: testutil.WorkspaceSlug(), Name: "Acme", OwnerEmail: "olive@example.com", OwnerName: "Olive"})
	if err != nil {
		t.Fatal(err)
	}
	ws := out.Workspace.ID
	_, setToken, _ := strings.Cut(out.SetPasswordLink, "#token=")
	ownerSession, err := svc.SetPassword(t.Context(), ws, setToken, "a long enough password")
	if err != nil {
		t.Fatal(err)
	}
	owner, err := workspace.ActorFor(t.Context(), st, ws, out.Owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	layer := command.NewLayer(st, Commands(svc))
	run := func(name string, in any) any {
		t.Helper()
		res, rerr := layer.Run(t.Context(), owner, name, in, command.Options{})
		if rerr != nil {
			t.Fatalf("%s: %v", name, rerr)
		}
		return res.Output
	}
	inbound, _ := run("business_line.create", workspace.CreateBusinessLineInput{Name: "Inbound"}).(workspace.BusinessLine)
	outbound, _ := run("business_line.create", workspace.CreateBusinessLineInput{Name: "Outbound"}).(workspace.BusinessLine)

	in := invite(inbound.ID, outbound.ID)
	run("invite.create", in)
	svc.Wait()
	memberSession, err := svc.AcceptInvite(t.Context(), ws, mail.token(t, in.Email), "another long password", "Mo", "192.0.2.1")
	if err != nil {
		t.Fatal(err)
	}

	var opts []Option
	if withStore != nil {
		opts = append(opts, withStore(st))
	}
	f := newFixture(t)
	f.app.MountAPI(layer, svc, Queries(st, svc), opts...)
	srv := f.server(t)
	host := out.Workspace.Slug + ".crm.test"
	get := func(path string, asOwner bool) (int, map[string]any) {
		t.Helper()
		signed := memberSession
		if asOwner {
			signed = ownerSession
		}
		req, rerr := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+path, http.NoBody)
		if rerr != nil {
			t.Fatal(rerr)
		}
		req.Host = host
		req.AddCookie(svc.Cookies().Session(signed.Token, signed.Session.ExpiresAt, time.Now()))
		resp, rerr := http.DefaultClient.Do(req)
		if rerr != nil {
			t.Fatal(rerr)
		}
		defer func() { _ = resp.Body.Close() }()
		var body map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&body) // an empty body leaves it nil
		return resp.StatusCode, body
	}
	return memberREST{inbound: inbound.ID, outbound: outbound.ID, run: run, get: get}
}

// mailbox is a mailer that keeps the messages it is given, so a test can follow an invite's link.
type mailbox struct {
	mu   sync.Mutex
	sent []auth.Message
}

func (m *mailbox) Send(_ context.Context, msg auth.Message) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent = append(m.sent, msg)
	return nil
}

// token is the token of the last link sent to the address.
func (m *mailbox) token(t *testing.T, to string) string {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := len(m.sent) - 1; i >= 0; i-- {
		if m.sent[i].To != to {
			continue
		}
		if _, rest, ok := strings.Cut(m.sent[i].Body, "#token="); ok {
			return strings.Fields(rest)[0]
		}
	}
	t.Fatalf("no link sent to %s", to)
	return ""
}

// GET /v1/capture-tokens answers {captureTokens}, newest first, revoked ones too with revokedAt and
// never the token; businessLine narrows it to one line, a malformed one is 422 invalid_input, and a
// member is 403 forbidden: owners and admins only (docs/SPEC.md R-3.9.1).
func TestCaptureTokensOverREST(t *testing.T) {
	c := newTokensClient(t)
	status, body := c.get("/v1/capture-tokens", true)
	all := asList(body, "captureTokens")
	if status != http.StatusOK || len(all) != 2 {
		t.Fatalf("all tokens: %d %v", status, body)
	}
	newest, _ := all[0].(map[string]any)
	if newest["name"] != "Old form" || newest["revokedAt"] == nil || newest["businessLineId"] != c.other.String() {
		t.Errorf("the revoked token first: %v", newest)
	}
	for _, raw := range all {
		tok, _ := raw.(map[string]any)
		if _, ok := tok["token"]; ok || tok["tokenHint"] == nil {
			t.Errorf("listed %v: the token shown, or no hint", tok)
		}
	}
	status, body = c.get("/v1/capture-tokens?businessLine="+c.line.String(), true)
	mine := asList(body, "captureTokens")
	if status != http.StatusOK || len(mine) != 1 {
		t.Fatalf("the line's tokens: %d %v", status, body)
	}
	if tok, _ := mine[0].(map[string]any); tok["id"] != c.token.ID.String() || tok["tokenHint"] != c.token.TokenHint || tok["revokedAt"] != nil {
		t.Errorf("the line's token %v", tok)
	}
	if status, body = c.get("/v1/capture-tokens?businessLine="+uuid.NewString(), true); status != http.StatusOK || body["captureTokens"] == nil || len(asList(body, "captureTokens")) != 0 {
		t.Errorf("a line without tokens: %d %v (want [], never null)", status, body)
	}
	if status, body = c.get("/v1/capture-tokens?businessLine=abc", true); status != http.StatusUnprocessableEntity || body["code"] != "invalid_input" {
		t.Errorf("a malformed line: %d %v", status, body)
	}
	if status, body = c.get("/v1/capture-tokens", false); status != http.StatusForbidden || body["code"] != "forbidden" {
		t.Errorf("a member: %d %v", status, body)
	}
}

// The published contract declares how commands and queries authenticate: every command takes the
// session cookie or a bearer token, and so does every query (agents' tokens, R-3.13.5), and the bearer
// scheme gives capture tokens' prefix and rate from the constants MountAPI limits them with
// (docs/SPEC.md R-3.9.2).
func TestOpenAPIDeclaresTheSecuritySchemes(t *testing.T) {
	raw, err := OpenAPI()
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Components struct {
			SecuritySchemes map[string]struct {
				Type         string `yaml:"type"`
				Scheme       string `yaml:"scheme"`
				In           string `yaml:"in"`
				Name         string `yaml:"name"`
				BearerFormat string `yaml:"bearerFormat"`
				Description  string `yaml:"description"`
			} `yaml:"securitySchemes"`
		} `yaml:"components"`
		Paths map[string]map[string]struct {
			OperationID string                `yaml:"operationId"`
			Security    []map[string][]string `yaml:"security"`
		} `yaml:"paths"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	bearer := doc.Components.SecuritySchemes[httpapi.SecurityBearer]
	want := fmt.Sprintf("%d requests a minute, up to %d at once", capture.RequestsPerMinute, capture.RequestBurst)
	if bearer.Type != "http" || bearer.Scheme != "bearer" || !strings.HasPrefix(bearer.BearerFormat, capture.TokenPrefix) || !strings.Contains(bearer.Description, want) {
		t.Errorf("bearer scheme %+v, want %q in its description", bearer, want)
	}
	if session := doc.Components.SecuritySchemes[httpapi.SecuritySession]; session.Type != "apiKey" || session.In != "cookie" || session.Name == "" {
		t.Errorf("session scheme %+v", session)
	}
	schemes := func(sec []map[string][]string) []string {
		var out []string
		for _, s := range sec {
			for k := range s {
				out = append(out, k)
			}
		}
		return out
	}
	submit := doc.Paths[httpapi.CommandPathPrefix+capture.SubmitCommand]["post"]
	if got := schemes(submit.Security); !slices.Equal(got, []string{httpapi.SecuritySession, httpapi.SecurityBearer}) {
		t.Errorf("capture.submit's security %v", got)
	}
	// Queries take agents' API tokens too since agents/02 (docs/SPEC.md R-3.9.2, R-3.13.5); capture
	// tokens still read none (TestCaptureOverREST).
	tokens := doc.Paths[httpapi.QueryPathPrefix+"capture-tokens"]["get"]
	if got := schemes(tokens.Security); !slices.Equal(got, []string{httpapi.SecuritySession, httpapi.SecurityBearer}) {
		t.Errorf("capture_tokens.list's security %v", got)
	}
}
