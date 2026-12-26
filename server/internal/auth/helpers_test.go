package auth_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/auth"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/httpapi"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/testutil"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// baseDomain is the hosted base domain of the tests.
const baseDomain = "crm.test"

// clock is a settable clock.
type clock struct {
	mu  sync.Mutex
	now time.Time
}

func newClock() *clock { return &clock{now: time.Now().Truncate(time.Microsecond)} }

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// recorder is a mailer that keeps what it is given.
type recorder struct {
	mu   sync.Mutex
	sent []auth.Message
}

func (r *recorder) Send(_ context.Context, msg auth.Message) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sent = append(r.sent, msg)
	return nil
}

// to returns the messages sent to the address.
func (r *recorder) to(addr string) []auth.Message {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []auth.Message
	for _, m := range r.sent {
		if m.To == addr {
			out = append(out, m)
		}
	}
	return out
}

// env is a migrated database, the auth service with a clock and a mailer, a command layer with every
// command, and an HTTP server composed as crmd composes it (workspace from the host, session
// authentication, sign-in routes).
type env struct {
	db     *testutil.DB
	store  *store.Store
	clock  *clock
	mailer auth.Mailer
	sent   *recorder // the mailer when no other was given
	svc    *auth.Service
	layer  *command.Layer
	srv    *httptest.Server
	logs   *testutil.Logs
}

type envOption func(*auth.Config)

func withMailer(m auth.Mailer) envOption { return func(c *auth.Config) { c.Mailer = m } }

func withHashLimit(n int, wait time.Duration) envOption {
	return func(c *auth.Config) { c.MaxConcurrentHashes, c.HashWait = n, wait }
}

func withOrigins(o auth.Origins) envOption { return func(c *auth.Config) { c.Origins = o } }

func newEnv(t *testing.T, opts ...envOption) *env {
	t.Helper()
	d := testutil.NewDB(t)
	st := store.New(d.App)
	logger, logs := testutil.CaptureLogs(t)
	e := &env{db: d, store: st, clock: newClock(), sent: &recorder{}, logs: logs}
	cfg := auth.Config{
		Store: st, Origins: auth.Origins{BaseDomain: baseDomain}, Mailer: e.sent,
		SessionKey: []byte("0123456789abcdef0123456789abcdef"), Logger: logger, Now: e.clock.Now,
	}
	for _, o := range opts {
		o(&cfg)
	}
	e.mailer = cfg.Mailer
	e.svc = auth.New(&cfg)
	t.Cleanup(e.svc.Wait)
	e.layer = command.NewLayer(st, command.MustRegistry(append(workspace.Commands(), auth.Commands(e.svc)...)...), command.WithClock(e.clock.Now))
	r := chi.NewRouter()
	r.Group(func(r chi.Router) {
		r.Use(httpapi.ResolveWorkspace(e.svc.ResolveWorkspace, logger))
		httpapi.Mount(r, e.layer, httpapi.SessionAuthenticator(e.svc), logger)
		httpapi.MountAuth(r, e.svc, nil, logger)
	})
	e.srv = httptest.NewServer(r)
	t.Cleanup(e.srv.Close)
	return e
}

// newEmail is an email address unique for the test run.
func newEmail() string { return "u-" + strings.ToLower(rand.Text()[:12]) + "@example.com" }

// password is a valid password, unique for the test run.
func password() string { return "pw-" + rand.Text() }

// ws is a workspace with an owner who has a password.
type ws struct {
	workspace.CreateOutput
	ownerPassword string
}

func (w *ws) host() string { return w.Workspace.Slug + "." + baseDomain }

// newWorkspace creates a workspace through the operator command with the service as its link issuer,
// and sets the owner's password with the link.
func (e *env) newWorkspace(t *testing.T) *ws {
	t.Helper()
	out, err := workspace.Create(t.Context(), e.store, e.svc, workspace.CreateInput{
		Slug: testutil.WorkspaceSlug(), Name: "Acme", OwnerEmail: newEmail(), OwnerName: "Olive Owner",
	})
	if err != nil {
		t.Fatalf("create workspace: %v", err)
	}
	w := &ws{CreateOutput: out, ownerPassword: password()}
	if _, err := e.svc.SetPassword(t.Context(), out.Workspace.ID, tokenOf(t, out.SetPasswordLink), w.ownerPassword); err != nil {
		t.Fatalf("set the owner's password: %v", err)
	}
	return w
}

// tokenOf is the token in a link's fragment (#token=…).
func tokenOf(t *testing.T, link string) string {
	t.Helper()
	_, token, ok := strings.Cut(link, "#token=")
	if !ok {
		t.Fatalf("no token in %q", link)
	}
	return token
}

// linkIn is the first line of an email body that starts with the prefix.
func linkIn(t *testing.T, body, prefix string) string {
	t.Helper()
	for line := range strings.Lines(body) {
		if line = strings.TrimSpace(line); strings.HasPrefix(line, prefix) {
			return line
		}
	}
	t.Fatalf("no link starting %q in %q", prefix, body)
	return ""
}

// addMember adds a user with a password to the workspace with the role and the access (all lines when
// lines is nil), as an accepted invite would, and returns their email and password.
func (e *env) addMember(t *testing.T, wsID uuid.UUID, role command.Role, lines []uuid.UUID) (email, pw string) {
	t.Helper()
	pw = password()
	return e.addMemberWithPassword(t, wsID, role, lines, pw), pw
}

// addMemberWithPassword is addMember with the password given; it returns the member's email.
func (e *env) addMemberWithPassword(t *testing.T, wsID uuid.UUID, role command.Role, lines []uuid.UUID, pw string) string {
	t.Helper()
	email := newEmail()
	hash, err := auth.HashPassword(pw)
	if err != nil {
		t.Fatal(err)
	}
	user := uuid.Must(uuid.NewV7())
	err = e.store.WithTenant(t.Context(), wsID, func(q *db.Queries, _ pgx.Tx) error {
		if _, err = q.InsertUserIfNew(t.Context(), db.InsertUserIfNewParams{ID: user, Email: email, PasswordHash: &hash, Locale: "en-US"}); err != nil {
			return err
		}
		return e.join(t, q, wsID, user, role, lines)
	})
	if err != nil {
		t.Fatalf("add member: %v", err)
	}
	return email
}

// join makes an existing user a member.
func (*env) join(t *testing.T, q *db.Queries, wsID, user uuid.UUID, role command.Role, lines []uuid.UUID) error {
	t.Helper()
	m := uuid.Must(uuid.NewV7())
	if _, err := q.CreateMembership(t.Context(), db.CreateMembershipParams{WorkspaceID: wsID, ID: m, UserID: user, Role: string(role), AllLines: lines == nil}); err != nil {
		return err
	}
	if lines == nil {
		return nil
	}
	return q.InsertMembershipLines(t.Context(), db.InsertMembershipLinesParams{WorkspaceID: wsID, MembershipID: m, Lines: lines})
}

// ownerActor is the workspace owner's actor.
func (e *env) ownerActor(t *testing.T, w *ws) *command.Actor {
	t.Helper()
	a, err := workspace.ActorFor(t.Context(), e.store, w.Workspace.ID, w.Owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// response is an HTTP response, read.
type response struct {
	status  int
	header  http.Header
	cookies []*http.Cookie
	body    map[string]any
	raw     string
}

func (r *response) code() string { s, _ := r.body["code"].(string); return s }

// client sends requests to one workspace's host, with the cookies it was given.
type client struct {
	e       *env
	host    string
	session *http.Cookie
	csrf    string
}

func (e *env) client(host string) *client { return &client{e: e, host: host} }

// do sends a request; body is encoded as JSON unless it is nil.
func (c *client) do(t *testing.T, method, path string, body any) *response {
	t.Helper()
	var rd io.Reader = http.NoBody
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rd = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, c.e.srv.URL+path, rd)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = c.host
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.session != nil {
		req.AddCookie(&http.Cookie{Name: c.session.Name, Value: c.session.Value}) //nolint:gosec // G124: a request's cookie carries only name and value
	}
	if c.csrf != "" {
		req.Header.Set(auth.HeaderCSRF, c.csrf)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	out := &response{status: resp.StatusCode, header: resp.Header, cookies: resp.Cookies(), raw: string(raw)}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &out.body) // a non-JSON body stays in raw
	}
	return out
}

// keep takes the session cookie and CSRF token from a sign-in response.
func (c *client) keep(t *testing.T, r *response) {
	t.Helper()
	if r.status != http.StatusOK {
		t.Fatalf("sign-in = %d %s", r.status, r.raw)
	}
	for _, ck := range r.cookies {
		if ck.Name == c.e.svc.Cookies().SessionName() {
			c.session = ck
		}
	}
	if c.session == nil {
		t.Fatalf("no session cookie in %v", r.cookies)
	}
	c.csrf, _ = r.body["csrfToken"].(string)
}

// login signs in over REST and keeps the session.
func (c *client) login(t *testing.T, email, pw string) *client {
	t.Helper()
	c.keep(t, c.do(t, http.MethodPost, "/v1/auth/login", map[string]string{"email": email, "password": pw}))
	return c
}

// events returns the commands of the workspace's events, oldest first.
func (e *env) events(t *testing.T, wsID uuid.UUID) []db.Event {
	t.Helper()
	var events []db.Event
	err := e.store.WithTenant(t.Context(), wsID, func(_ *db.Queries, tx pgx.Tx) error {
		rows, err := tx.Query(t.Context(), `SELECT workspace_id, id, actor_kind, actor_id, approved_by, command,
			arguments, entities, result, occurred_at FROM events ORDER BY id`)
		if err != nil {
			return err
		}
		events, err = pgx.CollectRows(rows, pgx.RowToStructByPos[db.Event])
		return err
	})
	if err != nil {
		t.Fatalf("read events: %v", err)
	}
	return events
}

// commandsOf lists the events' commands.
func commandsOf(events []db.Event) []string {
	out := make([]string, len(events))
	for i := range events {
		out[i] = events[i].Command
	}
	return out
}

// count runs a count query as the superuser.
func (e *env) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	if err := e.db.Superuser(t).QueryRow(t.Context(), query, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

// refusingSMTP is a mail server that greets, accepts the sender and refuses every recipient with the
// reply rcptReply, its {rcpt} replaced by the recipient as the client sent it ("<jane@example.com>"),
// as mail servers quote it. It returns its smtp:// URL.
func refusingSMTP(t *testing.T, rcptReply string) string {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, aerr := ln.Accept()
			if aerr != nil {
				return
			}
			go func() {
				defer func() { _ = conn.Close() }()
				rd := bufio.NewReader(conn)
				reply := func(s string) { _, _ = conn.Write([]byte(s + "\r\n")) }
				reply("220 test")
				for {
					line, rerr := rd.ReadString('\n')
					if rerr != nil {
						return
					}
					switch cmd := strings.ToUpper(strings.TrimSpace(line)); {
					case strings.HasPrefix(cmd, "EHLO"), strings.HasPrefix(cmd, "HELO"), strings.HasPrefix(cmd, "MAIL"):
						reply("250 ok")
					case strings.HasPrefix(cmd, "RCPT"):
						_, rcpt, _ := strings.Cut(strings.TrimSpace(line), ":")
						reply(strings.ReplaceAll(rcptReply, "{rcpt}", rcpt))
					case strings.HasPrefix(cmd, "QUIT"):
						reply("221 bye")
						return
					default:
						reply("503 bad sequence")
					}
				}
			}()
		}
	}()
	return "smtp://" + ln.Addr().String()
}
