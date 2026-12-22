package oidc_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/chaordic-io/crm/server/internal/auth"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/httpapi"
	"github.com/chaordic-io/crm/server/internal/oidc"
	"github.com/chaordic-io/crm/server/internal/publicfetch"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/testutil"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// clock is the tests' clock, which they move on.
type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// mailbox keeps the emails the auth service sends (invites, reset links).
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

// to is the emails sent to the address, oldest first.
func (m *mailbox) to(addr string) []auth.Message {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []auth.Message
	for _, msg := range m.sent {
		if msg.To == addr {
			out = append(out, msg)
		}
	}
	return out
}

// flowEnv is the test Keycloak, a migrated database, the auth service and the provider's service on
// one clock, the flow, and the sign-in routes as crmd mounts them (the workspace from the host).
type flowEnv struct {
	*env
	kc      *testutil.Keycloak
	auth    *auth.Service
	mail    *mailbox
	router  http.Handler
	clock   *clock
	logs    *testutil.Logs
	metrics *sdkmetric.ManualReader
	spans   *tracetest.SpanRecorder
	pool    *pgxpool.Pool // the store's, for watching who waits for a lock
}

func newFlowEnv(t *testing.T) *flowEnv {
	t.Helper()
	kc := testutil.NewKeycloak(t)
	e := newFlowEnvReaching(t, publicfetch.WithTLSConfig(kc.TLS()),
		publicfetch.WithAddressCheck(func(a netip.Addr) bool { return a.IsLoopback() || a.IsPrivate() }))
	e.kc = kc
	return e
}

// newStubFlowEnv is a flowEnv whose providers are the stub provider (newIDP) rather than Keycloak: for
// answers Keycloak never gives.
func newStubFlowEnv(t *testing.T) *flowEnv {
	t.Helper()
	p := newIDP(t)
	e := newFlowEnvReaching(t, p.trust()...)
	e.idp = p
	return e
}

// newFlowEnvReaching is a flowEnv whose provider's service reaches providers with the options.
func newFlowEnvReaching(t *testing.T, client ...publicfetch.Option) *flowEnv {
	t.Helper()
	d := testutil.NewDB(t)
	st := store.New(d.App)
	logger, logs := testutil.CaptureLogs(t)
	c := &clock{now: time.Now()}
	spans := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans))
	metrics := sdkmetric.NewManualReader()
	mail := &mailbox{}
	svc := oidc.New(&oidc.Config{SessionKey: sessionKey, Now: c.Now, TracerProvider: tp, Client: client})
	authSvc := auth.New(&auth.Config{
		Store: st, Origins: auth.Origins{BaseDomain: "crm.test"}, Mailer: mail, SessionKey: sessionKey, Logger: logger, Now: c.Now,
	})
	t.Cleanup(authSvc.Wait)
	flow := oidc.NewFlow(&oidc.FlowConfig{
		Service: svc, Auth: authSvc, Store: st, Logger: logger, TracerProvider: tp,
		MeterProvider: sdkmetric.NewMeterProvider(sdkmetric.WithReader(metrics)),
	})
	r := chi.NewRouter()
	r.Use(httpapi.ResolveWorkspace(authSvc.ResolveWorkspace, logger))
	httpapi.MountAuth(r, authSvc, flow, logger)
	cmds := append(append(workspace.Commands(), oidc.Commands(svc)...), auth.Commands(authSvc)...)
	return &flowEnv{
		env: &env{
			store: st, svc: svc,
			layer:  command.NewLayer(st, command.MustRegistry(cmds...)),
			reader: oidc.NewReader(st, svc, authSvc.Origin),
		},
		auth: authSvc, mail: mail, router: r, clock: c, logs: logs, metrics: metrics, spans: spans, pool: d.App,
	}
}

// site is a workspace whose provider is a Keycloak realm, its owner, and its host.
type site struct {
	out   workspace.CreateOutput
	owner *command.Actor
	host  string
	realm string
}

// newSite makes a workspace whose provider is the realm through the confidential client, in the mode;
// change edits the provider's settings first.
func (e *flowEnv) newSite(t *testing.T, mode, realm string, change ...func(*oidc.SetProviderInput)) site {
	t.Helper()
	out, owner := e.newWorkspace(t)
	in := oidc.SetProviderInput{
		DisplayName: "Keycloak", Issuer: e.kc.Issuer(realm), ClientID: testutil.KeycloakConfidentialClient, ClientSecret: ptr(testutil.KeycloakClientSecret),
	}
	for _, c := range change {
		c(&in)
	}
	e.set(t, owner, &in)
	e.setMode(t, out.Workspace.ID, mode)
	return site{out: out, owner: owner, host: out.Workspace.Slug + ".crm.test", realm: realm}
}

// browser is what a browser holds for one host: its cookies.
type browser struct{ cookies map[string]*http.Cookie }

func newBrowser() *browser { return &browser{cookies: map[string]*http.Cookie{}} }

// serve sends the request to the host as the browser, keeping the cookies it is given.
func (e *flowEnv) serve(host string, req *http.Request, b *browser) *httptest.ResponseRecorder {
	req.Host = host
	for _, c := range b.cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	for _, c := range rec.Result().Cookies() {
		if c.MaxAge < 0 {
			delete(b.cookies, c.Name)
		} else {
			b.cookies[c.Name] = c
		}
	}
	return rec
}

// start is POST /v1/auth/oidc/start for the purpose, with the browser's CSRF token if it has one.
func (e *flowEnv) start(t *testing.T, s *site, purpose string, b *browser) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/auth/oidc/start", strings.NewReader(`{"purpose":"`+purpose+`"}`))
	req.Header.Set("Content-Type", "application/json")
	if c, ok := b.cookies["__Host-crm_csrf"]; ok {
		req.Header.Set(auth.HeaderCSRF, c.Value)
	}
	return e.serve(s.host, req, b)
}

// authURL starts the flow and answers the provider's URL.
func (e *flowEnv) authURL(t *testing.T, s *site, purpose string, b *browser) string {
	t.Helper()
	rec := e.start(t, s, purpose, b)
	var out struct {
		URL string `json:"url"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil || out.URL == "" {
		t.Fatalf("start %s: %d %s", purpose, rec.Code, rec.Body)
	}
	if _, ok := b.cookies["__Host-crm_oidc"]; !ok {
		t.Fatalf("start %s set no state cookie", purpose)
	}
	return out.URL
}

// callback is GET /v1/auth/oidc/callback with the query, as the browser.
func (e *flowEnv) callback(t *testing.T, s *site, query string, b *browser) *httptest.ResponseRecorder {
	t.Helper()
	return e.serve(s.host, httptest.NewRequestWithContext(t.Context(), http.MethodGet, oidc.CallbackPath+"?"+query, http.NoBody), b)
}

// signIn runs the whole flow for the user and answers where the callback sent the browser.
func (e *flowEnv) signIn(t *testing.T, s *site, purpose string, u *testutil.KeycloakUser, b *browser) string {
	t.Helper()
	back := e.kc.Login(t, e.authURL(t, s, purpose, b), u)
	if want := s.host; back.Host != want || back.Path != oidc.CallbackPath {
		t.Fatalf("Keycloak sent the browser to %s", back)
	}
	rec := e.callback(t, s, back.RawQuery, b)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("callback: %d %s", rec.Code, rec.Body)
	}
	// R-4.5.28: the answer is not kept and the provider's code is not passed on.
	if rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Errorf("callback headers %v", rec.Header())
	}
	if _, ok := b.cookies["__Host-crm_oidc"]; ok {
		t.Fatal("the callback left the state cookie")
	}
	return rec.Header().Get("Location")
}

// me is GET /v1/auth/me as the browser.
func (e *flowEnv) me(t *testing.T, s *site, b *browser) (int, auth.Me) {
	t.Helper()
	rec := e.serve(s.host, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v1/auth/me", http.NoBody), b)
	var me auth.Me
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &me); err != nil {
			t.Fatal(err)
		}
	}
	return rec.Code, me
}

// signedIn signs the user in and answers who the session is, failing unless it ends in the app.
func (e *flowEnv) signedIn(t *testing.T, s *site, u *testutil.KeycloakUser) (auth.Me, *browser) {
	t.Helper()
	b := newBrowser()
	if loc := e.signIn(t, s, oidc.PurposeSignIn, u, b); loc != oidc.SignedInPath {
		t.Fatalf("%s signed in to %s", u.Username, loc)
	}
	status, me := e.me(t, s, b)
	if status != http.StatusOK {
		t.Fatalf("me: %d", status)
	}
	return me, b
}

// refusal signs the user in and answers the error the sign-in page got, failing when someone signed in.
func (e *flowEnv) refusal(t *testing.T, s *site, u *testutil.KeycloakUser) string {
	t.Helper()
	b := newBrowser()
	loc := e.signIn(t, s, oidc.PurposeSignIn, u, b)
	if _, ok := b.cookies["__Host-crm_session"]; ok {
		t.Fatalf("a refused sign-in (%s) got a session", loc)
	}
	return errorOf(t, loc, oidc.SignInPagePath)
}

// errorOf is the error a redirect to the page carries.
func errorOf(t *testing.T, location, page string) string {
	t.Helper()
	u, err := url.Parse(location)
	if err != nil || u.Path != page {
		t.Fatalf("sent to %q, want %s", location, page)
	}
	return u.Query().Get("error")
}

// refused is the refusal logged at info for the reason, failing when there is none.
func (e *flowEnv) refused(t *testing.T, reason string) testutil.Record {
	t.Helper()
	for _, r := range e.logs.Records() {
		if r.Message == "oidc sign-in refused" && r.Attrs["reason"] == reason {
			if r.Level.String() != "INFO" {
				t.Errorf("the refusal is logged at %s", r.Level)
			}
			return r
		}
	}
	t.Fatalf("no refusal %s logged: %v", reason, e.logs.Records())
	return testutil.Record{}
}

// signIns are the counts of crm_oidc_signin_total by result.
func (e *flowEnv) signIns(t *testing.T) map[string]int64 {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := e.metrics.Collect(t.Context(), &rm); err != nil {
		t.Fatal(err)
	}
	out := map[string]int64{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if sum, ok := m.Data.(metricdata.Sum[int64]); ok && m.Name == "crm_oidc_signin_total" {
				for _, dp := range sum.DataPoints {
					result, _ := dp.Attributes.Value("result")
					out[result.AsString()] += dp.Value
				}
			}
		}
	}
	return out
}

// userExists reports whether there is a user with the email.
func (e *flowEnv) userExists(t *testing.T, email string) bool {
	t.Helper()
	var found bool
	err := e.store.WithGlobal(t.Context(), func(q *db.Queries, _ pgx.Tx) error {
		_, err := q.GetUserByEmail(t.Context(), email)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		found = err == nil
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// identities are the subjects at the issuer linked to the user.
func (e *flowEnv) identity(t *testing.T, user uuid.UUID, issuer string) (string, bool) {
	t.Helper()
	var sub string
	err := e.store.WithGlobal(t.Context(), func(q *db.Queries, _ pgx.Tx) error {
		var err error
		sub, err = q.GetUserIdentityAtIssuer(t.Context(), db.GetUserIdentityAtIssuerParams{UserID: user, Issuer: issuer})
		return err
	})
	return sub, err == nil
}

// arguments are the events' arguments of the command, oldest first.
func (e *flowEnv) arguments(t *testing.T, ws uuid.UUID, cmd string) []map[string]any {
	t.Helper()
	var out []map[string]any
	events := e.events(t, ws)
	for i := range events {
		if events[i].Command != cmd {
			continue
		}
		var args map[string]any
		if err := json.Unmarshal(events[i].Arguments, &args); err != nil {
			t.Fatal(err)
		}
		args["actorKind"] = events[i].ActorKind
		out = append(out, args)
	}
	return out
}

// R-4.5.27, R-4.5.29: someone the CRM does not know, with a verified email, joins on their first
// sign-in as a member with the newcomer access (no lines by default), named as the provider names
// them, in one membership.join event by crmd itself; session.create records the method, the issuer
// and the subject, never a token or another claim. The second sign-in finds the identity and joins
// no more.
func TestNewcomerJoins(t *testing.T) {
	t.Parallel()
	e := newFlowEnv(t)
	s := e.newSite(t, oidc.ModeOIDC, testutil.KeycloakRealm)
	me, b := e.signedIn(t, &s, &testutil.KeycloakAlice)
	if me.Role != command.RoleMember || me.Access.AllLines || len(me.Access.BusinessLines) != 0 ||
		me.User.Email != testutil.KeycloakAlice.Email || me.User.Name != "Alice Adams" || me.User.Locale != "en-US" {
		t.Fatalf("joined as %+v", me)
	}
	session := b.cookies["__Host-crm_session"]
	if !session.HttpOnly || !session.Secure || session.MaxAge > int(auth.ProviderSessionLifetime/time.Second) || session.MaxAge < int(auth.ProviderSessionLifetime/time.Second)-60 {
		t.Errorf("session cookie %+v", session)
	}
	sub, linked := e.identity(t, me.User.ID, e.kc.Issuer(s.realm))
	if !linked || sub == "" {
		t.Fatal("no identity linked")
	}
	joins := e.arguments(t, s.out.Workspace.ID, "membership.join")
	if len(joins) != 1 || joins[0]["actorKind"] != string(command.ActorSystem) || joins[0]["newUser"] != true || joins[0]["userId"] != me.User.ID.String() || len(joins[0]) != 3 {
		t.Errorf("membership.join events %v", joins)
	}
	sessions := e.arguments(t, s.out.Workspace.ID, "session.create")
	want := map[string]any{"method": "oidc", "issuer": e.kc.Issuer(s.realm), "subject": sub, "linked": true, "actorKind": "user"}
	if len(sessions) != 1 || !sameMap(sessions[0], want) {
		t.Errorf("session.create events %v, want %v", sessions, want)
	}
	for _, ev := range e.events(t, s.out.Workspace.ID) {
		for _, leak := range []string{"eyJ", testutil.KeycloakAlice.Email, "Alice"} {
			if strings.Contains(string(ev.Arguments)+string(ev.Result), leak) {
				t.Errorf("event %s holds %q: %s %s", ev.Command, leak, ev.Arguments, ev.Result)
			}
		}
	}

	again, _ := e.signedIn(t, &s, &testutil.KeycloakAlice)
	if again.User.ID != me.User.ID {
		t.Errorf("the second sign-in is %s, not %s", again.User.ID, me.User.ID)
	}
	if joins := e.arguments(t, s.out.Workspace.ID, "membership.join"); len(joins) != 1 {
		t.Errorf("joined again: %v", joins)
	}
	if sessions := e.arguments(t, s.out.Workspace.ID, "session.create"); len(sessions) != 2 || sessions[1]["linked"] != nil {
		t.Errorf("second session.create %v", sessions)
	}
	if got := e.signIns(t); got["joined"] != 1 || got["signed_in"] != 1 {
		t.Errorf("crm_oidc_signin_total %v", got)
	}
	names := map[string]bool{}
	for _, sp := range e.spans.Ended() {
		names[sp.Name()] = true
	}
	for _, want := range []string{"oidc.discovery", "oidc.exchange", "oidc.verify", "oidc.keys"} {
		if !names[want] {
			t.Errorf("no %s span: %v", want, names)
		}
	}
}

func sameMap(a, b map[string]any) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// R-4.5.27: an open invite for the email sets the newcomer's role and access in advance: they join
// with exactly those, and the invite is marked accepted. A public client (no secret, PKCE only) signs
// in too.
func TestJoinWithInvite(t *testing.T) {
	t.Parallel()
	e := newFlowEnv(t)
	s := e.newSite(t, oidc.ModeOIDC, testutil.KeycloakRealm, func(in *oidc.SetProviderInput) {
		in.ClientID, in.ClientSecret = testutil.KeycloakPublicClient, nil
	})
	line := e.newLine(t, s.owner, "Consulting")
	inv, err := e.run(s.owner, "invite.create", auth.InviteCreateInput{Email: testutil.KeycloakBruno.Email, Role: command.RoleMember, Lines: []uuid.UUID{line}})
	if err != nil {
		t.Fatal(err)
	}
	invited, ok := inv.Output.(auth.Invite)
	if !ok {
		t.Fatalf("invite.create answered %T", inv.Output)
	}
	if _, err = e.run(s.owner, "invite.create", auth.InviteCreateInput{Email: testutil.KeycloakDora.Email, Role: command.RoleAdmin, AllLines: true}); err != nil {
		t.Fatal(err)
	}
	bruno, _ := e.signedIn(t, &s, &testutil.KeycloakBruno)
	if bruno.Role != command.RoleMember || bruno.Access.AllLines || len(bruno.Access.BusinessLines) != 1 || bruno.Access.BusinessLines[0] != line {
		t.Errorf("Bruno joined as %+v", bruno)
	}
	dora, _ := e.signedIn(t, &s, &testutil.KeycloakDora)
	if dora.Role != command.RoleAdmin || !dora.Access.AllLines {
		t.Errorf("Dora joined as %+v", dora)
	}
	var accepted *uuid.UUID
	err = e.store.WithTenant(t.Context(), s.out.Workspace.ID, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), "SELECT accepted_by FROM invites WHERE id = $1", invited.ID).Scan(&accepted)
	})
	if err != nil || accepted == nil || *accepted != bruno.User.ID {
		t.Errorf("the invite's accepted_by %v, %v", accepted, err)
	}
	joins := e.arguments(t, s.out.Workspace.ID, "membership.join")
	if len(joins) != 2 {
		t.Errorf("membership.join events %v", joins)
	}
}

// newLine makes a business line as the actor.
func (e *flowEnv) newLine(t *testing.T, actor *command.Actor, name string) uuid.UUID {
	t.Helper()
	res, err := e.run(actor, "business_line.create", workspace.CreateBusinessLineInput{Name: name})
	if err != nil {
		t.Fatal(err)
	}
	line, ok := res.Output.(workspace.BusinessLine)
	if !ok {
		t.Fatalf("business_line.create answered %T", res.Output)
	}
	return line.ID
}

// R-4.5.27: an existing member with the provider's verified email is that member on their first
// sign-in (the identity is linked to them), and from then on by the identity alone: a later change of
// the CRM's email does not matter.
func TestExistingMemberMatchedByEmailThenSubject(t *testing.T) {
	t.Parallel()
	e := newFlowEnv(t)
	s := e.newSite(t, oidc.ModeOIDC, testutil.KeycloakRealm)
	member := e.addMemberWithEmail(t, s.out.Workspace.ID, testutil.KeycloakAlice.Email, command.RoleAdmin)
	me, _ := e.signedIn(t, &s, &testutil.KeycloakAlice)
	if me.User.ID != member || me.Role != command.RoleAdmin {
		t.Fatalf("signed in as %+v, want the member %s", me, member)
	}
	if _, linked := e.identity(t, member, e.kc.Issuer(s.realm)); !linked {
		t.Fatal("the identity was not linked")
	}
	if len(e.arguments(t, s.out.Workspace.ID, "membership.join")) != 0 {
		t.Error("a member joined")
	}
	err := e.store.WithGlobal(t.Context(), func(_ *db.Queries, tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), "UPDATE users SET email = $1 WHERE id = $2", newEmail(), member)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	again, _ := e.signedIn(t, &s, &testutil.KeycloakAlice)
	if again.User.ID != member {
		t.Errorf("by subject: signed in as %s, want %s", again.User.ID, member)
	}
	if e.userExists(t, testutil.KeycloakAlice.Email) {
		t.Error("a second user was made for the email")
	}
}

// addMemberWithEmail adds a member with the email and the role (all lines) and answers their id.
func (e *flowEnv) addMemberWithEmail(t *testing.T, ws uuid.UUID, email string, role command.Role) uuid.UUID {
	t.Helper()
	user := uuid.Must(uuid.NewV7())
	err := e.store.WithTenant(t.Context(), ws, func(q *db.Queries, _ pgx.Tx) error {
		if _, err := q.InsertUserIfNew(t.Context(), db.InsertUserIfNewParams{ID: user, Email: email, Locale: "en-US"}); err != nil {
			return err
		}
		_, err := q.CreateMembership(t.Context(), db.CreateMembershipParams{WorkspaceID: ws, ID: uuid.Must(uuid.NewV7()), UserID: user, Role: string(role), AllLines: true})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return user
}

// R-4.5.27, R-4.5.28: an email the provider did not verify never signs in, links or joins, even the
// email of a member; a domain not on the list is refused whatever else holds. Each refusal is logged
// at info, counted, sent to the sign-in page with its code, and makes nothing.
func TestRefusals(t *testing.T) {
	t.Parallel()
	e := newFlowEnv(t)
	s := e.newSite(t, oidc.ModeOIDC, testutil.KeycloakRealm, func(in *oidc.SetProviderInput) { in.AllowedDomains = []string{"two.test"} })
	carolMember := e.addMemberWithEmail(t, s.out.Workspace.ID, testutil.KeycloakCarol.Email, command.RoleMember)
	if got := e.refusal(t, &s, &testutil.KeycloakCarol); got != oidc.ReasonNotAllowed {
		t.Errorf("unverified: %s", got)
	}
	if why := e.refused(t, oidc.ReasonNotAllowed).Attrs["why"]; why != "the provider did not verify the email" {
		t.Errorf("why %v", why)
	}
	if _, linked := e.identity(t, carolMember, e.kc.Issuer(s.realm)); linked {
		t.Error("an unverified email was linked")
	}
	alice := e.addMemberWithEmail(t, s.out.Workspace.ID, testutil.KeycloakAlice.Email, command.RoleOwner)
	if got := e.refusal(t, &s, &testutil.KeycloakAlice); got != oidc.ReasonNotAllowed {
		t.Errorf("a domain not allowed: %s", got)
	}
	if _, linked := e.identity(t, alice, e.kc.Issuer(s.realm)); linked {
		t.Error("an email of a domain not allowed was linked")
	}
	if e.userExists(t, testutil.KeycloakDora.Email) {
		t.Fatal("Dora exists before she signs in")
	}
	if got := e.refusal(t, &s, &testutil.KeycloakDora); got != oidc.ReasonNotAllowed {
		t.Errorf("a newcomer of a domain not allowed: %s", got)
	}
	if e.userExists(t, testutil.KeycloakDora.Email) {
		t.Error("a refused newcomer got a user")
	}
	if len(e.arguments(t, s.out.Workspace.ID, "membership.join"))+len(e.arguments(t, s.out.Workspace.ID, "session.create")) != 0 {
		t.Error("a refused sign-in wrote an event")
	}
	bruno, _ := e.signedIn(t, &s, &testutil.KeycloakBruno)
	if bruno.User.Email != testutil.KeycloakBruno.Email {
		t.Errorf("an allowed domain: %+v", bruno)
	}
	if got := e.signIns(t); got[oidc.ReasonNotAllowed] != 3 || got["joined"] != 1 {
		t.Errorf("crm_oidc_signin_total %v", got)
	}
}

// R-4.5.25: the callback needs the state its cookie holds: another flow's state, no cookie, a
// replayed code, a nonce that is not the flow's and a code of another realm all fail as oidc_failed,
// logged at info, with no session.
func TestFlowFailures(t *testing.T) {
	t.Parallel()
	e := newFlowEnv(t)
	s := e.newSite(t, oidc.ModeOIDC, testutil.KeycloakRealm)
	failed := func(name string, rec *httptest.ResponseRecorder, b *browser) {
		t.Helper()
		if got := errorOf(t, rec.Header().Get("Location"), oidc.SignInPagePath); got != oidc.ReasonFailed {
			t.Errorf("%s: %s", name, got)
		}
		if _, ok := b.cookies["__Host-crm_session"]; ok {
			t.Errorf("%s: a session", name)
		}
	}

	// Another flow's state: the cookie is of a second start.
	b := newBrowser()
	first := e.kc.Login(t, e.authURL(t, &s, oidc.PurposeSignIn, b), &testutil.KeycloakAlice)
	e.authURL(t, &s, oidc.PurposeSignIn, b)
	failed("another flow's state", e.callback(t, &s, first.RawQuery, b), b)
	failed("no state cookie", e.callback(t, &s, first.RawQuery, newBrowser()), newBrowser())

	// A replayed code: the same query and cookie twice; the provider refuses the second exchange.
	b = newBrowser()
	back := e.kc.Login(t, e.authURL(t, &s, oidc.PurposeSignIn, b), &testutil.KeycloakAlice)
	state := b.cookies["__Host-crm_oidc"]
	if rec := e.callback(t, &s, back.RawQuery, b); rec.Header().Get("Location") != oidc.SignedInPath {
		t.Fatalf("the first callback: %s", rec.Header().Get("Location"))
	}
	replay := newBrowser()
	replay.cookies[state.Name] = state
	failed("a replayed code", e.callback(t, &s, back.RawQuery, replay), replay)

	// A nonce that is not the flow's: the cookie is forged with the right state and verifier.
	b = newBrowser()
	back = e.kc.Login(t, e.authURL(t, &s, oidc.PurposeSignIn, b), &testutil.KeycloakAlice)
	st, err := e.svc.OpenState(s.out.Workspace.ID, b.cookies["__Host-crm_oidc"].Value, e.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	st.Nonce = "another-nonce"
	b.cookies["__Host-crm_oidc"] = &http.Cookie{
		Name: "__Host-crm_oidc", Value: e.svc.SealState(s.out.Workspace.ID, &st), Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode,
	}
	failed("a wrong nonce", e.callback(t, &s, back.RawQuery, b), b)
	if why := e.refused(t, oidc.ReasonFailed); why.Attrs["why"] == nil {
		t.Error("the refusal says nothing")
	}

	// A code of another realm (the same client and redirect URI there): its issuer is named in the
	// answer (RFC 9207), and without it the workspace's realm does not know the code.
	b = newBrowser()
	other := strings.Replace(e.authURL(t, &s, oidc.PurposeSignIn, b), "/realms/"+testutil.KeycloakRealm+"/", "/realms/"+testutil.KeycloakOtherRealm+"/", 1)
	back = e.kc.Login(t, other, &testutil.KeycloakAlice)
	if back.Query().Get("iss") != e.kc.Issuer(testutil.KeycloakOtherRealm) {
		t.Fatalf("Keycloak sent %s", back)
	}
	failed("another realm's iss", e.callback(t, &s, back.RawQuery, b), b)
	q := back.Query()
	q.Del("iss")
	b = newBrowser()
	e.authURL(t, &s, oidc.PurposeSignIn, b)
	st, _ = e.svc.OpenState(s.out.Workspace.ID, b.cookies["__Host-crm_oidc"].Value, e.clock.Now())
	q.Set("state", st.State)
	failed("another realm's code", e.callback(t, &s, q.Encode(), b), b)

	if got := e.signIns(t); got[oidc.ReasonFailed] != 6 || got["signed_in"]+got["joined"] != 1 {
		t.Errorf("crm_oidc_signin_total %v", got)
	}
}

// R-4.5.26: an ID token of another realm (another issuer), however valid there, is refused by the
// verification, as is one for another client.
func TestAnotherRealmsToken(t *testing.T) {
	t.Parallel()
	e := newFlowEnv(t)
	issuer, other := e.kc.Issuer(testutil.KeycloakRealm), e.kc.Issuer(testutil.KeycloakOtherRealm)
	raw, nonce := e.idToken(t, other)
	if _, err := e.svc.VerifyIDToken(t.Context(), other, testutil.KeycloakConfidentialClient, nonce, raw); err != nil {
		t.Fatalf("the token is not even valid at its own issuer: %v", err)
	}
	if _, err := e.svc.VerifyIDToken(t.Context(), issuer, testutil.KeycloakConfidentialClient, nonce, raw); err == nil {
		t.Error("another issuer's token verified")
	}
	if _, err := e.svc.VerifyIDToken(t.Context(), other, testutil.KeycloakPublicClient, nonce, raw); err == nil {
		t.Error("another client's token verified")
	}
	if _, err := e.svc.VerifyIDToken(t.Context(), other, testutil.KeycloakConfidentialClient, "another-nonce", raw); err == nil {
		t.Error("a token with another nonce verified")
	}
	tampered := raw[:len(raw)-4] + "AAAA"
	if _, err := e.svc.VerifyIDToken(t.Context(), other, testutil.KeycloakConfidentialClient, nonce, tampered); err == nil {
		t.Error("a tampered signature verified")
	}
}

// idToken signs Alice in at the issuer through the confidential client, exchanges the code itself and
// answers the raw ID token and its nonce.
func (e *flowEnv) idToken(t *testing.T, issuer string) (raw, nonce string) {
	t.Helper()
	verifier, state := "v-"+strings.Repeat("x", 50), strings.Repeat("s", 43)
	nonce = "n-" + uuid.NewString()
	sum := sha256Base64(verifier)
	q := url.Values{
		"client_id": {testutil.KeycloakConfidentialClient}, "response_type": {"code"}, "scope": {"openid email profile"},
		"redirect_uri": {"https://x.crm.test/cb"}, "state": {state}, "nonce": {nonce},
		"code_challenge": {sum}, "code_challenge_method": {"S256"},
	}
	back := e.kc.Login(t, issuer+"/protocol/openid-connect/auth?"+q.Encode(), &testutil.KeycloakAlice)
	form := url.Values{
		"grant_type": {"authorization_code"}, "code": {back.Query().Get("code")}, "redirect_uri": {"https://x.crm.test/cb"},
		"client_id": {testutil.KeycloakConfidentialClient}, "client_secret": {testutil.KeycloakClientSecret}, "code_verifier": {verifier},
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, issuer+"/protocol/openid-connect/token", strings.NewReader(form.Encode()))
	req.RequestURI = ""
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := (&http.Client{Transport: &http.Transport{TLSClientConfig: e.kc.TLS()}}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var tok struct {
		IDToken string `json:"id_token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&tok); err != nil || tok.IDToken == "" {
		t.Fatalf("token: %s %v", resp.Status, err)
	}
	return tok.IDToken, nonce
}

// R-4.5.26: after the provider rotated its keys, a token signed with the new key is verified once the
// keys are read again: a key id the cache does not hold reads them at most once a minute.
func TestKeyRotation(t *testing.T) {
	t.Parallel()
	e := newFlowEnv(t)
	realm := e.kc.NewRealm(t)
	s := e.newSite(t, oidc.ModeOIDC, realm)
	e.signedIn(t, &s, &testutil.KeycloakAlice) // the keys are read
	e.kc.RotateKeys(t, realm)
	e.clock.advance(oidc.KeysRefetchInterval - 5*time.Second)
	if got := e.refusal(t, &s, &testutil.KeycloakAlice); got != oidc.ReasonFailed {
		t.Errorf("within the minute: %s", got)
	}
	e.clock.advance(10 * time.Second)
	if me, _ := e.signedIn(t, &s, &testutil.KeycloakAlice); me.User.Email != testutil.KeycloakAlice.Email {
		t.Errorf("after the minute: %+v", me)
	}
	keys := 0
	for _, sp := range e.spans.Ended() {
		if sp.Name() == "oidc.keys" {
			keys++
		}
	}
	if keys != 2 {
		t.Errorf("the keys were read %d times, want 2", keys)
	}
}

// R-4.5.29: a provider's session ends 24 hours after sign-in however it is used: it slides (being
// used) but never past that end, then GET /v1/auth/me is 401.
func TestProviderSessionEndsAfter24Hours(t *testing.T) {
	t.Parallel()
	e := newFlowEnv(t)
	s := e.newSite(t, oidc.ModeOIDC, testutil.KeycloakRealm)
	_, b := e.signedIn(t, &s, &testutil.KeycloakAlice)
	for _, step := range []time.Duration{6 * time.Hour, 6 * time.Hour, 6 * time.Hour, 5*time.Hour + 58*time.Minute} {
		e.clock.advance(step)
		if status, _ := e.me(t, &s, b); status != http.StatusOK {
			t.Fatalf("at %v: %d", e.clock.Now(), status)
		}
	}
	e.clock.advance(2 * time.Minute)
	if status, _ := e.me(t, &s, b); status != http.StatusUnauthorized {
		t.Errorf("after 24 hours: %d", status)
	}
}

// R-4.5.27, R-4.5.24, R-4.5.28: purpose link, in password mode, links the signed-in owner to their
// identity (needs their session and CSRF token); linking it again changes nothing; someone else
// linking the same identity is identity_taken, and the owner linking a second one
// identity_already_linked. A sign-in in password mode is refused at the start (403 password_mode).
func TestLink(t *testing.T) {
	t.Parallel()
	e := newFlowEnv(t)
	s := e.newSite(t, oidc.ModePassword, testutil.KeycloakRealm)
	if rec := e.start(t, &s, oidc.PurposeSignIn, newBrowser()); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "password_mode") {
		t.Errorf("signin in password mode: %d %s", rec.Code, rec.Body)
	}
	if rec := e.start(t, &s, oidc.PurposeLink, newBrowser()); rec.Code != http.StatusUnauthorized {
		t.Errorf("link without a session: %d %s", rec.Code, rec.Body)
	}
	owner := e.passwordSession(t, &s, s.owner.ID)
	noCSRF := &browser{cookies: map[string]*http.Cookie{"__Host-crm_session": owner.cookies["__Host-crm_session"]}}
	if rec := e.start(t, &s, oidc.PurposeLink, noCSRF); rec.Code != http.StatusForbidden {
		t.Errorf("link without the CSRF token: %d %s", rec.Code, rec.Body)
	}
	if loc := e.signIn(t, &s, oidc.PurposeLink, &testutil.KeycloakAlice, owner); loc != oidc.LinkPagePath+"?linked=1" {
		t.Fatalf("link: %s", loc)
	}
	if _, linked := e.identity(t, s.owner.ID, e.kc.Issuer(s.realm)); !linked {
		t.Fatal("not linked")
	}
	if _, ok := owner.cookies["__Host-crm_session"]; !ok {
		t.Error("the link ended the owner's session")
	}
	if loc := e.signIn(t, &s, oidc.PurposeLink, &testutil.KeycloakAlice, owner); loc != oidc.LinkPagePath+"?linked=1" {
		t.Errorf("link again: %s", loc)
	}
	if links := e.arguments(t, s.out.Workspace.ID, "user_identity.link"); len(links) != 1 || links[0]["issuer"] != e.kc.Issuer(s.realm) {
		t.Errorf("user_identity.link events %v", links)
	}
	if got := errorOf(t, e.signIn(t, &s, oidc.PurposeLink, &testutil.KeycloakBruno, owner), oidc.LinkPagePath); got != oidc.ReasonAlreadyLinked {
		t.Errorf("a second identity: %s", got)
	}
	admin := e.addMemberWithEmail(t, s.out.Workspace.ID, newEmail(), command.RoleAdmin)
	other := e.passwordSession(t, &s, admin)
	if got := errorOf(t, e.signIn(t, &s, oidc.PurposeLink, &testutil.KeycloakAlice, other), oidc.LinkPagePath); got != oidc.ReasonIdentityTaken {
		t.Errorf("someone else's identity: %s", got)
	}
	if got := errorOf(t, e.signIn(t, &s, oidc.PurposeLink, &testutil.KeycloakCarol, other), oidc.LinkPagePath); got != oidc.ReasonNotAllowed {
		t.Errorf("an unverified email: %s", got)
	}
	// The link's session must be the one that started it.
	b := e.passwordSession(t, &s, admin)
	back := e.kc.Login(t, e.authURL(t, &s, oidc.PurposeLink, b), &testutil.KeycloakDora)
	b.cookies["__Host-crm_session"] = owner.cookies["__Host-crm_session"]
	if got := errorOf(t, e.callback(t, &s, back.RawQuery, b).Header().Get("Location"), oidc.LinkPagePath); got != oidc.ReasonFailed {
		t.Errorf("a link finished by another session: %s", got)
	}
}

// passwordSession signs the user in with a password of their own and answers the browser.
func (e *flowEnv) passwordSession(t *testing.T, s *site, user uuid.UUID) *browser {
	t.Helper()
	pw := "pw-" + uuid.NewString()
	hash, err := auth.HashPassword(pw)
	if err != nil {
		t.Fatal(err)
	}
	var email string
	err = e.store.WithGlobal(t.Context(), func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), "UPDATE users SET password_hash = $1 WHERE id = $2 RETURNING email", hash, user).Scan(&email)
	})
	if err != nil {
		t.Fatal(err)
	}
	b := newBrowser()
	body, _ := json.Marshal(map[string]string{"email": email, "password": pw})
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/auth/login", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	if rec := e.serve(s.host, req, b); rec.Code != http.StatusOK {
		t.Fatalf("login: %d %s", rec.Code, rec.Body)
	}
	return b
}

// keptPasswordSession is a password session of the user in a workspace in oidc mode, where passwords
// are refused (R-4.5.32): made in password mode and kept through the switch, as the owner who switches
// keeps theirs (R-4.5.31).
func (e *flowEnv) keptPasswordSession(t *testing.T, s *site, user uuid.UUID) *browser {
	t.Helper()
	e.setMode(t, s.out.Workspace.ID, oidc.ModePassword)
	b := e.passwordSession(t, s, user)
	e.setMode(t, s.out.Workspace.ID, oidc.ModeOIDC)
	return b
}

// R-4.5.5: a session made through workspace A's provider is not valid on B, though the person signs
// in to B with the same provider too (a member of both, one identity).
func TestProviderSessionOfAnotherWorkspace(t *testing.T) {
	t.Parallel()
	e := newFlowEnv(t)
	a := e.newSite(t, oidc.ModeOIDC, testutil.KeycloakRealm)
	b := e.newSite(t, oidc.ModeOIDC, testutil.KeycloakRealm)
	inA, browserA := e.signedIn(t, &a, &testutil.KeycloakAlice)
	if status, _ := e.me(t, &b, browserA); status != http.StatusUnauthorized {
		t.Errorf("A's session on B: %d", status)
	}
	inB, _ := e.signedIn(t, &b, &testutil.KeycloakAlice)
	if inA.User.ID != inB.User.ID || inA.Workspace.ID == inB.Workspace.ID {
		t.Errorf("A %+v, B %+v", inA, inB)
	}
}

// R-4.5.24, R-4.5.30: a workspace without a provider is 404 oidc_not_configured; a provider that cannot
// be reached is 503 oidc_unavailable at the start, logged once at error; a client secret that no
// longer opens sends the callback to oidc_unavailable, logged once at error.
func TestProviderUnavailable(t *testing.T) {
	t.Parallel()
	e := newFlowEnv(t)
	out, _ := e.newWorkspace(t)
	bare := site{out: out, host: out.Workspace.Slug + ".crm.test"}
	if rec := e.start(t, &bare, oidc.PurposeSignIn, newBrowser()); rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "oidc_not_configured") {
		t.Errorf("no provider: %d %s", rec.Code, rec.Body)
	}

	s := e.newSite(t, oidc.ModeOIDC, testutil.KeycloakRealm)
	b := newBrowser()
	back := e.kc.Login(t, e.authURL(t, &s, oidc.PurposeSignIn, b), &testutil.KeycloakAlice)
	e.exec(t, s.out.Workspace.ID, "UPDATE oidc_providers SET client_secret_sealed = $1", []byte("no longer opens under this key, at all"))
	e.logs.ExpectError("oidc sign-in failed")
	if got := errorOf(t, e.callback(t, &s, back.RawQuery, b).Header().Get("Location"), oidc.SignInPagePath); got != oidc.ReasonUnavailable {
		t.Errorf("an unreadable secret: %s", got)
	}

	e.exec(t, s.out.Workspace.ID, "UPDATE oidc_providers SET issuer = $1", "https://127.0.0.1:1/realms/gone")
	e.logs.ExpectError("sign-in request failed")
	if rec := e.start(t, &s, oidc.PurposeSignIn, newBrowser()); rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "oidc_unavailable") {
		t.Errorf("unreachable: %d %s", rec.Code, rec.Body)
	}
}

// exec runs a statement in the workspace's tenant transaction.
func (e *flowEnv) exec(t *testing.T, ws uuid.UUID, sql string, args ...any) {
	t.Helper()
	err := e.store.WithTenant(t.Context(), ws, func(_ *db.Queries, tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), sql, args...)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// R-4.5.7: starting and coming back count against the sign-in limit per client address.
func TestFlowIsRateLimited(t *testing.T) {
	t.Parallel()
	e := newFlowEnv(t)
	s := e.newSite(t, oidc.ModeOIDC, testutil.KeycloakRealm)
	for i := range auth.LoginPerIP.Max {
		if rec := e.start(t, &s, oidc.PurposeSignIn, newBrowser()); rec.Code != http.StatusOK {
			t.Fatalf("start %d: %d %s", i, rec.Code, rec.Body)
		}
	}
	if rec := e.start(t, &s, oidc.PurposeSignIn, newBrowser()); rec.Code != http.StatusTooManyRequests {
		t.Errorf("past the limit: %d %s", rec.Code, rec.Body)
	}
	query := url.Values{"code": {"c"}, "state": {strings.Repeat("A", 43)}}.Encode()
	if got := errorOf(t, e.callback(t, &s, query, newBrowser()).Header().Get("Location"), oidc.SignInPagePath); got != auth.ErrTooManyAttempts.Code {
		t.Errorf("a callback past the limit: %s", got)
	}
}

// sha256Base64 is the PKCE S256 challenge of the verifier.
func sha256Base64(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// R-4.5.27 (docs/assumptions/auth.md#a19, #a15): a user who belongs only to another workspace is not
// enrolled here by the provider's say-so: without an open invite for their email they are refused
// (oidc_not_allowed), joined to nothing and linked to nothing. With one they join with it, and a blank
// name is filled from the ID token while a name already set is kept.
func TestOtherWorkspacesUserJoinsOnlyWithAnInvite(t *testing.T) {
	t.Parallel()
	e := newFlowEnv(t)
	other, _ := e.newWorkspace(t)
	s := e.newSite(t, oidc.ModeOIDC, testutil.KeycloakRealm)
	alice := e.addMemberWithEmail(t, other.Workspace.ID, testutil.KeycloakAlice.Email, command.RoleMember)
	bruno := e.addMemberWithEmail(t, other.Workspace.ID, testutil.KeycloakBruno.Email, command.RoleMember)
	err := e.store.WithGlobal(t.Context(), func(_ *db.Queries, tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), "UPDATE users SET name = 'Bruno Already Named' WHERE id = $1", bruno)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	if got := e.refusal(t, &s, &testutil.KeycloakAlice); got != oidc.ReasonNotAllowed {
		t.Errorf("another workspace's user without an invite: %s", got)
	}
	if _, linked := e.identity(t, alice, e.kc.Issuer(s.realm)); linked {
		t.Error("another workspace's user was linked without an invite")
	}
	if joins := e.arguments(t, s.out.Workspace.ID, "membership.join"); len(joins) != 0 {
		t.Errorf("another workspace's user joined without an invite: %v", joins)
	}

	for _, email := range []string{testutil.KeycloakAlice.Email, testutil.KeycloakBruno.Email} {
		if _, err := e.run(s.owner, "invite.create", auth.InviteCreateInput{Email: email, Role: command.RoleMember, AllLines: true}); err != nil {
			t.Fatal(err)
		}
	}
	if me, _ := e.signedIn(t, &s, &testutil.KeycloakAlice); me.User.ID != alice || me.User.Name != "Alice Adams" {
		t.Errorf("Alice joined as %+v, want %s named from the token", me.User, alice)
	}
	if me, _ := e.signedIn(t, &s, &testutil.KeycloakBruno); me.User.ID != bruno || me.User.Name != "Bruno Already Named" {
		t.Errorf("Bruno joined as %+v, want %s with his name kept", me.User, bruno)
	}
}
