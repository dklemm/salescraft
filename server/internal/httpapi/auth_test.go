package httpapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/auth"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/httpapi"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/testutil"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// The client address is the last X-Forwarded-For entry (the one the reverse proxy appended), else the
// connection's peer.
func TestClientIP(t *testing.T) {
	for _, tt := range []struct {
		xff  []string
		peer string
		want string
	}{
		{nil, "192.0.2.1:5555", "192.0.2.1"},
		{[]string{"198.51.100.7"}, "10.0.0.2:443", "198.51.100.7"},
		{[]string{"203.0.113.9, 198.51.100.7"}, "10.0.0.2:443", "198.51.100.7"},
		{[]string{"spoofed", "203.0.113.9,  2001:db8::1 "}, "10.0.0.2:443", "2001:db8::1"},
		{[]string{"not an address"}, "10.0.0.2:443", "10.0.0.2"},
		{nil, "pipe", "pipe"},
	} {
		r := &http.Request{Header: http.Header{}, RemoteAddr: tt.peer}
		for _, v := range tt.xff {
			r.Header.Add("X-Forwarded-For", v)
		}
		if got := httpapi.ClientIP(r); got != tt.want {
			t.Errorf("ClientIP(%v, %s) = %s, want %s", tt.xff, tt.peer, got, tt.want)
		}
	}
}

// The workspace middleware puts the host's workspace in the context; an expected refusal is its
// problem, quietly, and a failure is 500, logged once.
func TestResolveWorkspace(t *testing.T) {
	logger, logs := testutil.CaptureLogs(t)
	id := uuid.Must(uuid.NewV7())
	resolve := func(ctx context.Context, host string) (uuid.UUID, error) {
		if err := ctx.Err(); err != nil {
			return uuid.Nil, fmt.Errorf("resolve: %w", err)
		}
		switch host {
		case "acme.crm.test":
			return id, nil
		case "broken.crm.test":
			return uuid.Nil, errors.New("the database is down")
		case "cancelled.crm.test":
			return uuid.Nil, fmt.Errorf("resolve: %w", context.Canceled)
		}
		return uuid.Nil, command.NotFound("workspace_not_found", "")
	}
	var seen uuid.UUID
	h := httpapi.ResolveWorkspace(resolve, logger)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen, _ = httpapi.WorkspaceFrom(r.Context())
		w.WriteHeader(http.StatusNoContent)
	}))
	serve := func(host string) (int, string) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v1/auth/me", http.NoBody)
		req.Host = host
		h.ServeHTTP(rec, req)
		var p httpapi.Problem
		_ = json.Unmarshal(rec.Body.Bytes(), &p) // an empty body leaves the code empty
		return rec.Code, p.Code
	}
	if status, _ := serve("acme.crm.test"); status != http.StatusNoContent || seen != id {
		t.Errorf("acme: %d, workspace %v", status, seen)
	}
	if status, code := serve("other.crm.test"); status != http.StatusNotFound || code != "workspace_not_found" {
		t.Errorf("unknown: %d %s", status, code)
	}
	logs.ExpectError("workspace resolution failed")
	if status, code := serve("broken.crm.test"); status != http.StatusInternalServerError || code != "internal" {
		t.Errorf("broken: %d %s", status, code)
	}
	// A client that abandons its request while the workspace is looked up: 499, no error log. A
	// cancellation the request did not ask for (its context still live) remains a failure.
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(gone, http.MethodGet, "/v1/auth/me", http.NoBody))
	if rec.Code != httpapi.StatusClientClosedRequest || rec.Body.Len() != 0 {
		t.Errorf("abandoned: %d %s", rec.Code, rec.Body)
	}
	if r, ok := logs.Find("request abandoned by the client"); !ok || r.Level != slog.LevelDebug {
		t.Errorf("abandoned: log %+v", r)
	}
	logs.ExpectError("workspace resolution failed")
	if status, code := serve("cancelled.crm.test"); status != http.StatusInternalServerError || code != "internal" {
		t.Errorf("cancelled while wanted: %d %s", status, code)
	}
	if _, ok := httpapi.WorkspaceFrom(context.Background()); ok {
		t.Error("a workspace without the middleware")
	}
}

// mailbox keeps the emails the service sends.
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

// tokenIn is the token of the last link sent to addr.
func (m *mailbox) tokenIn(t *testing.T, addr string) string {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := len(m.sent) - 1; i >= 0; i-- {
		if m.sent[i].To == addr {
			_, after, ok := strings.Cut(m.sent[i].Body, "#token=")
			if ok && len(after) >= 43 {
				return after[:43]
			}
		}
	}
	t.Fatalf("no link sent to %s", addr)
	return ""
}

// browser sends requests to one workspace host and keeps its session cookie and CSRF token.
type browser struct {
	srv     *httptest.Server
	host    string
	session *http.Cookie
	csrf    string
}

type authReply struct {
	status  int
	header  http.Header
	cookies []*http.Cookie
	body    map[string]any
}

func (b *browser) send(t *testing.T, method, path, body string, csrf bool) authReply {
	t.Helper()
	var rd io.Reader = http.NoBody
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, b.srv.URL+path, rd)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = b.host
	req.Header.Set("Content-Type", "application/json")
	if b.session != nil {
		req.AddCookie(&http.Cookie{Name: b.session.Name, Value: b.session.Value}) //nolint:gosec // G124: a request's cookie carries only name and value
	}
	if csrf {
		req.Header.Set(auth.HeaderCSRF, b.csrf)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	r := authReply{status: resp.StatusCode, header: resp.Header, cookies: resp.Cookies()}
	_ = json.NewDecoder(resp.Body).Decode(&r.body) // an empty body leaves it nil
	return r
}

// signedIn checks a sign-in answer (200, no-store, the session and CSRF cookies, Me with the CSRF
// token) and keeps the session.
func (b *browser) signedIn(t *testing.T, what string, r authReply) {
	t.Helper()
	if r.status != http.StatusOK || r.header.Get("Cache-Control") != "no-store" || len(r.cookies) != 2 {
		t.Fatalf("%s: %d %v %v", what, r.status, r.body, r.cookies)
	}
	b.session = r.cookies[0]
	b.csrf, _ = r.body["csrfToken"].(string)
	if b.session.Name != "crm_session" || r.cookies[1].Name != "crm_csrf" || r.cookies[1].Value != b.csrf || b.csrf == "" {
		t.Fatalf("%s: cookies %v, body %v", what, r.cookies, r.body)
	}
}

func code(r authReply) string { s, _ := r.body["code"].(string); return s }

// The adapter over the auth service: each endpoint's status, cookies and problem codes; writes need
// the CSRF token; sign-out clears the cookies.
func TestAuthEndpoints(t *testing.T) {
	d := testutil.NewDB(t)
	st := store.New(d.App)
	logger, _ := testutil.CaptureLogs(t)
	mail := &mailbox{}
	svc := auth.New(&auth.Config{
		Store: st, Origins: auth.Origins{SingleWorkspace: "acme", PublicURL: "http://localhost:8080"},
		Mailer: mail, SessionKey: make([]byte, 32), Logger: logger,
	})
	t.Cleanup(svc.Wait)
	out, err := workspace.Create(t.Context(), st, svc, workspace.CreateInput{Slug: "acme", Name: "Acme", OwnerEmail: "olive@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	r := chi.NewRouter()
	r.Group(func(r chi.Router) {
		r.Use(httpapi.ResolveWorkspace(svc.ResolveWorkspace, logger))
		layer := command.NewLayer(st, command.MustRegistry(append(workspace.Commands(), auth.Commands(svc)...)...))
		httpapi.Mount(r, layer, httpapi.SessionAuthenticator(svc), logger)
		httpapi.MountAuth(r, svc, nil, logger)
	})
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	owner := &browser{srv: srv, host: "localhost:8080"}
	const pw = "a long enough password"

	_, token, _ := strings.Cut(out.SetPasswordLink, "#token=")
	owner.signedIn(t, "set password", owner.send(t, http.MethodPost, "/v1/auth/password-reset/confirm", `{"token":"`+token+`","password":"`+pw+`"}`, false))
	if res := owner.send(t, http.MethodPost, "/v1/auth/password-reset/confirm", `{"token":"`+token+`","password":"`+pw+`"}`, false); res.status != http.StatusNotFound || code(res) != "password_link_invalid" {
		t.Errorf("the link twice: %d %v", res.status, res.body)
	}
	owner.signedIn(t, "me", owner.send(t, http.MethodGet, "/v1/auth/me", "", false))

	rename := httpapi.CommandPathPrefix + "workspace.rename"
	if res := owner.send(t, http.MethodPost, rename, `{"name":"Acme AG"}`, false); res.status != http.StatusForbidden || code(res) != "csrf_token_invalid" {
		t.Errorf("a write without the CSRF token: %d %v", res.status, res.body)
	}
	if res := owner.send(t, http.MethodPost, rename, `{"name":"Acme AG"}`, true); res.status != http.StatusOK {
		t.Errorf("a write with the CSRF token: %d %v", res.status, res.body)
	}

	anon := &browser{srv: srv, host: "localhost:8080"}
	if res := anon.send(t, http.MethodPost, "/v1/auth/login", `{"email":"olive@example.com","password":"wrong password!"}`, false); res.status != http.StatusUnauthorized || code(res) != "invalid_credentials" {
		t.Errorf("a wrong password: %d %v", res.status, res.body)
	}
	if res := anon.send(t, http.MethodPost, "/v1/auth/login", `{"email":5}`, false); res.status/100 != 4 || res.header.Get("Content-Type") != httpapi.ProblemContentType {
		t.Errorf("a malformed body: %d %v", res.status, res.header)
	}
	anon.signedIn(t, "login", anon.send(t, http.MethodPost, "/v1/auth/login", `{"email":"olive@example.com","password":"`+pw+`"}`, false))

	if res := owner.send(t, http.MethodPost, httpapi.CommandPathPrefix+"invite.create", `{"email":"ivy@example.com","role":"member","allLines":true}`, true); res.status != http.StatusOK {
		t.Fatalf("invite: %d %v", res.status, res.body)
	}
	ivy := &browser{srv: srv, host: "localhost:8080"}
	ivy.signedIn(t, "accept", ivy.send(t, http.MethodPost, "/v1/auth/invites/accept", `{"token":"`+mail.tokenIn(t, "ivy@example.com")+`","password":"`+pw+`","name":"Ivy"}`, false))
	if res := ivy.send(t, http.MethodPost, "/v1/auth/invites/accept", `{"token":"`+mail.tokenIn(t, "ivy@example.com")+`","password":"`+pw+`"}`, false); res.status != http.StatusConflict || code(res) != "invite_accepted" {
		t.Errorf("accept twice: %d %v", res.status, res.body)
	}

	for _, email := range []string{"ivy@example.com", "nobody@example.com"} {
		if res := anon.send(t, http.MethodPost, "/v1/auth/password-reset/request", `{"email":"`+email+`"}`, false); res.status != http.StatusAccepted || res.body != nil {
			t.Errorf("reset for %s: %d %v", email, res.status, res.body)
		}
	}

	if res := ivy.send(t, http.MethodPost, "/v1/auth/logout", "", false); res.status != http.StatusForbidden {
		t.Errorf("sign out without the CSRF token: %d", res.status)
	}
	res := ivy.send(t, http.MethodPost, "/v1/auth/logout", "", true)
	if res.status != http.StatusNoContent || len(res.cookies) != 2 || res.cookies[0].MaxAge >= 0 {
		t.Errorf("sign out: %d %v", res.status, res.cookies)
	}
	if res := ivy.send(t, http.MethodGet, "/v1/auth/me", "", false); res.status != http.StatusUnauthorized || code(res) != "unauthenticated" {
		t.Errorf("after sign-out: %d %v", res.status, res.body)
	}
	if res := (&browser{srv: srv, host: "localhost:8080"}).send(t, http.MethodPost, "/v1/auth/logout", "", false); res.status != http.StatusUnauthorized {
		t.Errorf("sign out without a session: %d", res.status)
	}
}
