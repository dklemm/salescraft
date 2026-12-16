package httpapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/httpapi"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/testutil"
)

// ParseBearer reads `Bearer <token>`, the scheme in any case (RFC 7235 §2.1), the token of RFC 6750's
// b64token characters with "=" padding only at its end; anything else is no token.
func TestParseBearer(t *testing.T) {
	for _, tt := range []struct {
		header, token string
		ok            bool
	}{
		{"Bearer crmc_abc", "crmc_abc", true},
		{"bearer crmc_abc", "crmc_abc", true},
		{"BEARER   crmc_a-b.c~d+e/f==", "crmc_a-b.c~d+e/f==", true},
		{"Bearer", "", false},
		{"Bearer ", "", false},
		{"Basic dXNlcjpwYXNz", "", false},
		{"Bearer crmc abc", "", false},
		{"Bearer crmc_a=b", "", false},
		{"Bearer ==", "", false},
		{"Bearer crmc_abc\t", "", false},
		{"Bearer crmc_ä", "", false},
		{"Bearer " + strings.Repeat("a", 600), "", false},
		{"Bearercrmc_abc", "", false},
	} {
		token, ok := httpapi.ParseBearer(tt.header)
		if token != tt.token || ok != tt.ok {
			t.Errorf("ParseBearer(%q) = %q %v, want %q %v", tt.header, token, ok, tt.token, tt.ok)
		}
	}
}

// ParseBearer never panics, and a token it reads is non-empty, of b64token characters only, and part of
// the header as sent.
func FuzzParseBearer(f *testing.F) {
	for _, s := range []string{"Bearer crmc_abc", "bearer x==", "Basic x", "Bearer  =", "Bearer \x00", ""} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, header string) {
		token, ok := httpapi.ParseBearer(header)
		if !ok {
			if token != "" {
				t.Fatalf("no token, but %q", token)
			}
			return
		}
		if token == "" || !strings.HasSuffix(header, token) || strings.TrimRight(token, "=") == "" {
			t.Fatalf("ParseBearer(%q) = %q", header, token)
		}
		for _, c := range strings.TrimRight(token, "=") {
			if !strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-._~+/", c) {
				t.Fatalf("ParseBearer(%q) = %q holds %q", header, token, c)
			}
		}
	})
}

// bearerFixture is a command route behind WithBearers: the session authenticator lets the "owner"
// actor header through; bearer tokens test_ok_<n> verify as integration actor n of the workspace.
type bearerFixture struct {
	srv   *httptest.Server
	ws    uuid.UUID
	line  uuid.UUID
	mu    sync.Mutex
	clock time.Time
	logs  *testutil.Logs
}

func newBearerFixture(t *testing.T, rate httpapi.Rate) *bearerFixture {
	t.Helper()
	d := testutil.NewDB(t)
	st := store.New(d.App)
	f := &bearerFixture{ws: testutil.NewWorkspace(t, st), line: uuid.Must(uuid.NewV7()), clock: time.Now()}
	logger, logs := testutil.CaptureLogs(t)
	f.logs = logs
	session := func(r *http.Request) (command.Actor, error) {
		if r.Header.Get(actorHeader) == "owner" {
			return command.Actor{Kind: command.ActorUser, ID: uuid.Must(uuid.NewV7()), Workspace: f.ws, Role: command.RoleOwner, Lines: command.AllLines()}, nil
		}
		return command.Actor{}, command.ErrUnauthenticated
	}
	ids := map[string]uuid.UUID{}
	verify := func(_ context.Context, ws uuid.UUID, token string) (command.Actor, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if ws != f.ws || !strings.HasPrefix(token, "test_ok_") {
			return command.Actor{}, command.ErrUnauthenticated
		}
		id, ok := ids[token]
		if !ok {
			id = uuid.Must(uuid.NewV7())
			ids[token] = id
		}
		return command.Actor{Kind: command.ActorIntegration, ID: id, Workspace: ws, Lines: command.OnlyLines(f.line), Scope: []string{"counter.bump"}}, nil
	}
	now := func() time.Time {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.clock
	}
	authn := httpapi.WithBearers(session, now, httpapi.Bearer{Prefix: "test_", Verify: verify, Rate: rate})
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(httpapi.WithWorkspace(r.Context(), f.ws)))
		})
	})
	httpapi.Mount(r, command.NewLayer(st, testRegistry()), authn, logger)
	f.srv = httptest.NewServer(r)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *bearerFixture) advance(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.clock = f.clock.Add(d)
}

// bump sends counter.bump into the fixture's line with the headers (name, value pairs).
func (f *bearerFixture) bump(t *testing.T, headers ...string) reply {
	t.Helper()
	e := apiEnv{srv: f.srv}
	return e.post(t, "counter.bump", "", `{"name":"a","line":"`+f.line.String()+`"}`, headers...)
}

// A request with an Authorization header is authenticated by its bearer token alone: one that
// verifies runs the command as its actor (no CSRF token, no cookie needed), within the actor's scope;
// a malformed header, an unknown prefix or a token its verifier refuses is 401 unauthenticated, even
// with a valid session beside it. A request without one is the session's (docs/SPEC.md R-3.9.2).
func TestBearerChain(t *testing.T) {
	f := newBearerFixture(t, httpapi.Rate{})
	if r := f.bump(t, "Authorization", "Bearer test_ok_1"); r.status != http.StatusOK {
		t.Fatalf("a verified token: %d %s", r.status, r.body)
	}
	apiEnv{srv: f.srv}.post(t, "counter.reset_all", "", "{}", "Authorization", "Bearer test_ok_1").problem(t, http.StatusForbidden, "forbidden")
	for _, header := range []string{"Bearer test_wrong", "Bearer other_ok_1", "Basic dGVzdA==", "Bearer", "test_ok_1"} {
		f.bump(t, "Authorization", header, actorHeader, "owner").problem(t, http.StatusUnauthorized, "unauthenticated")
	}
	if r := f.bump(t, actorHeader, "owner"); r.status != http.StatusOK {
		t.Errorf("the session without a bearer: %d %s", r.status, r.body)
	}
	f.bump(t).problem(t, http.StatusUnauthorized, "unauthenticated")
}

// Two Authorization headers are no credential.
func TestBearerChainRefusesTwoHeaders(t *testing.T) {
	f := newBearerFixture(t, httpapi.Rate{})
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, f.srv.URL+httpapi.CommandPathPrefix+"counter.bump", strings.NewReader(`{"name":"a"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Add("Authorization", "Bearer test_ok_1")
	req.Header.Add("Authorization", "Bearer test_ok_2")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("status %d", resp.StatusCode)
	}
}

// A credential gets Burst requests at once, then PerMinute a minute: over it, 429 too_many_attempts with
// Retry-After in whole seconds, quietly. Another credential has its own bucket, and a refused token
// uses none (docs/SPEC.md R-3.9.2: 60 a minute, 20 at once for capture tokens).
func TestBearerRate(t *testing.T) {
	f := newBearerFixture(t, httpapi.Rate{PerMinute: 60, Burst: 3})
	for i := range 3 {
		if r := f.bump(t, "Authorization", "Bearer test_ok_1"); r.status != http.StatusOK {
			t.Fatalf("request %d: %d", i, r.status)
		}
	}
	r := f.bump(t, "Authorization", "Bearer test_ok_1")
	r.problem(t, http.StatusTooManyRequests, "too_many_attempts")
	if got := r.header.Get("Retry-After"); got != "1" {
		t.Errorf("Retry-After %q, want 1", got)
	}
	if r := f.bump(t, "Authorization", "Bearer test_ok_2"); r.status != http.StatusOK {
		t.Errorf("another token: %d", r.status)
	}
	for range 5 {
		f.bump(t, "Authorization", "Bearer test_bad").problem(t, http.StatusUnauthorized, "unauthenticated")
	}
	f.advance(time.Second)
	if r := f.bump(t, "Authorization", "Bearer test_ok_1"); r.status != http.StatusOK {
		t.Errorf("a second later: %d", r.status)
	}
	if len(f.logs.Records()) != 0 {
		t.Errorf("logged %v", f.logs.Records())
	}
}

// Over any sequence of requests and pauses, a credential's requests follow a token bucket of Burst,
// refilled at PerMinute a minute: allowed exactly while the bucket holds a request, refused otherwise
// with Retry-After the time until it holds one again (docs/SPEC.md R-3.9.2).
func TestBearerRateProperty(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		rate := httpapi.Rate{PerMinute: rapid.IntRange(1, 600).Draw(t, "perMinute"), Burst: rapid.IntRange(1, 30).Draw(t, "burst")}
		perSecond := float64(rate.PerMinute) / 60
		clock := time.Unix(1_800_000_000, 0)
		now := func() time.Time { return clock }
		verify := func(_ context.Context, ws uuid.UUID, _ string) (command.Actor, error) {
			return command.Actor{Kind: command.ActorIntegration, ID: ws, Workspace: ws}, nil
		}
		authn := httpapi.WithBearers(httpapi.Unauthenticated, now, httpapi.Bearer{Prefix: "t", Verify: verify, Rate: rate})
		ws := uuid.Must(uuid.NewV7())
		req := httptest.NewRequestWithContext(httpapi.WithWorkspace(context.Background(), ws), http.MethodPost, "/", http.NoBody)
		req.Header.Set("Authorization", "Bearer t1")
		tokens := float64(rate.Burst)
		for i := range rapid.IntRange(1, 200).Draw(t, "requests") {
			if i > 0 {
				pause := time.Duration(rapid.IntRange(0, 5000).Draw(t, "pauseMs")) * time.Millisecond
				clock = clock.Add(pause)
				tokens = math.Min(float64(rate.Burst), tokens+pause.Seconds()*perSecond)
			}
			_, err := authn(req)
			if math.Abs(tokens-1) < 1e-6 {
				// On the edge, rounding decides; follow the server.
				if err == nil {
					tokens = 0
				}
				continue
			}
			ra, refused := errors.AsType[*httpapi.RetryAfterError](err)
			switch {
			case tokens >= 1 && err != nil:
				t.Fatalf("request %d refused with %.3f in the bucket: %v", i, tokens, err)
			case tokens < 1 && !refused:
				t.Fatalf("request %d allowed with %.3f in the bucket (%v)", i, tokens, err)
			case tokens >= 1:
				tokens--
			default:
				want := (1 - tokens) / perSecond
				if math.Abs(ra.After.Seconds()-want) > 0.01 {
					t.Fatalf("Retry-After %v, want %.3fs", ra.After, want)
				}
			}
		}
	})
}

// queryBearerServer serves testQueries behind WithBearers: bearer tokens agent_<policy> verify as an
// agent whose policy for names.list is <policy> (none: the defaults); agent_bad as an actor no adapter
// may build (a policy on a person); every other request is unauthenticated.
func queryBearerServer(t *testing.T) (*httptest.Server, *testutil.Logs) {
	t.Helper()
	logger, logs := testutil.CaptureLogs(t)
	ws := uuid.Must(uuid.NewV7())
	verify := func(_ context.Context, _ uuid.UUID, token string) (command.Actor, error) {
		actor := command.Actor{Kind: command.ActorAgent, ID: uuid.Must(uuid.NewV7()), Workspace: ws, Role: command.RoleMember, Lines: command.AllLines()}
		switch policy, _ := strings.CutPrefix(token, "agent_"); policy {
		case "none":
		case "bad":
			actor.Kind = command.ActorUser
			actor.Policy = &command.AgentPolicy{Agent: "Nobody"}
		case "auto", "deny":
			actor.Policy = &command.AgentPolicy{Agent: "Triage", Overrides: map[string]command.Policy{"names.list": command.Policy(policy)}}
		default:
			return command.Actor{}, command.ErrUnauthenticated
		}
		return actor, nil
	}
	authn := httpapi.WithBearers(httpapi.Unauthenticated, nil, httpapi.Bearer{Prefix: "agent_", Verify: verify})
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(httpapi.WithWorkspace(r.Context(), ws)))
		})
	})
	httpapi.MountQueries(r, testQueries(), authn, logger)
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return srv, logs
}

func getWithToken(t *testing.T, srv *httptest.Server, path, token string) (status int, answer map[string]any) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+path, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var body map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&body)
	return resp.StatusCode, body
}

// Queries take bearer tokens too, and apply an agent's policy: a query its policy denies is 403
// agent_policy_denied naming the query and the agent, quietly; auto and the defaults read (docs/SPEC.md
// R-3.13.2, R-3.13.5). An unknown token is 401.
func TestQueriesApplyTheAgentsPolicy(t *testing.T) {
	srv, logs := queryBearerServer(t)
	for _, token := range []string{"agent_none", "agent_auto"} {
		if status, body := getWithToken(t, srv, "/v1/names", token); status != http.StatusOK {
			t.Errorf("%s: %d %v", token, status, body)
		}
	}
	status, body := getWithToken(t, srv, "/v1/names", "agent_deny")
	if status != http.StatusForbidden || body["code"] != "agent_policy_denied" || body["detail"] != "names.list is denied for agent Triage (policy)" {
		t.Errorf("denied: %d %v", status, body)
	}
	if status, body = getWithToken(t, srv, "/v1/secrets", "agent_deny"); status != http.StatusForbidden || body["code"] != "forbidden" {
		t.Errorf("a query the agent's role does not allow: %d %v", status, body)
	}
	if status, body = getWithToken(t, srv, "/v1/names", "other_token"); status != http.StatusUnauthorized {
		t.Errorf("an unknown token: %d %v", status, body)
	}
	if len(logs.Records()) != 0 {
		t.Errorf("logged %v", logs.Records())
	}
}

// An actor carrying a policy that is no agent is an authenticator's bug: 500, logged once, never let
// through.
func TestQueriesRefuseAPolicyOnAPerson(t *testing.T) {
	srv, logs := queryBearerServer(t)
	logs.ExpectError("query failed")
	if status, body := getWithToken(t, srv, "/v1/names", "agent_bad"); status != http.StatusInternalServerError {
		t.Errorf("%d %v", status, body)
	}
}
