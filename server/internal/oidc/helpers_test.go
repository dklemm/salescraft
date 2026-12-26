package oidc_test

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/oidc"
	"github.com/chaordic-io/crm/server/internal/publicfetch"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/testutil"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// idp is a TLS test server on the loopback address that serves providers' discovery documents: an
// issuer per path, each naming itself unless told to name another.
type idp struct {
	srv *httptest.Server

	mu      sync.Mutex
	names   map[string]string // the issuer each path's document names
	sizes   map[string]int    // the size a path's document is padded to, when it is
	fetches map[string]int
	tokens  map[string]int            // the status each path's token endpoint answers, when it has one
	slow    map[string]time.Duration  // how long each path's token endpoint waits before it answers
	fields  map[string]map[string]any // the fields each path's document gives instead of its own
}

func newIDP(t *testing.T) *idp {
	t.Helper()
	p := &idp{
		names: map[string]string{}, sizes: map[string]int{}, fetches: map[string]int{}, tokens: map[string]int{},
		slow: map[string]time.Duration{}, fields: map[string]map[string]any{},
	}
	p.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if path, ok := strings.CutSuffix(r.URL.Path, "/token"); ok {
			p.mu.Lock()
			status, wait := p.tokens[path], p.slow[path]
			p.mu.Unlock()
			if status == 0 {
				http.NotFound(w, r)
				return
			}
			select {
			case <-time.After(wait):
			case <-r.Context().Done():
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
			return
		}
		path, ok := strings.CutSuffix(r.URL.Path, "/.well-known/openid-configuration")
		p.mu.Lock()
		issuer, known := p.names[path]
		size := p.sizes[path]
		replaced := p.fields[path]
		p.fetches[path]++
		p.mu.Unlock()
		if !ok || !known {
			http.NotFound(w, r)
			return
		}
		fields := map[string]any{
			"issuer": issuer, "authorization_endpoint": issuer + "/auth", "token_endpoint": issuer + "/token",
			"jwks_uri": issuer + "/keys", "id_token_signing_alg_values_supported": []string{"RS256"},
		}
		for k, v := range replaced {
			fields[k] = v
		}
		doc, err := json.Marshal(fields)
		if err == nil && size > 0 {
			// The padding field adds `,"padding":""` and its value.
			fields["padding"] = strings.Repeat("p", size-len(doc)-len(`,"padding":""`))
			doc, err = json.Marshal(fields)
		}
		if err == nil && size > 0 && len(doc) != size {
			err = fmt.Errorf("the padded document is %d bytes, not %d", len(doc), size)
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(doc)
	}))
	t.Cleanup(p.srv.Close)
	return p
}

// issuer serves a discovery document at path naming the issuer it is at, and answers that issuer.
func (p *idp) issuer(path string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.names[path] = p.srv.URL + path
	return p.srv.URL + path
}

// naming serves a document at path that names another issuer, and answers the issuer it is at.
func (p *idp) naming(path, other string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.names[path] = other
	return p.srv.URL + path
}

// padded serves a document at path naming the issuer it is at, padded to size bytes, and answers that
// issuer.
func (p *idp) padded(path string, size int) string {
	issuer := p.issuer(path)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sizes[path] = size
	return issuer
}

// answerTokens makes the token endpoint of the issuer at path answer every exchange with the status.
func (p *idp) answerTokens(path string, status int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.tokens[path] = status
}

// slowTokens makes the token endpoint of the issuer at path wait for the duration before it answers.
func (p *idp) slowTokens(path string, wait time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.slow[path] = wait
}

// give makes the document at path give the value for the field instead of its own.
func (p *idp) give(path, field string, value any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.fields[path] == nil {
		p.fields[path] = map[string]any{}
	}
	p.fields[path][field] = value
}

func (p *idp) count(path string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.fetches[path]
}

// trust lets a client reach the test server: its certificate, and the loopback address it is on.
func (p *idp) trust() []publicfetch.Option {
	pool := x509.NewCertPool()
	pool.AddCert(p.srv.Certificate())
	return []publicfetch.Option{
		publicfetch.WithTLSConfig(&tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}),
		publicfetch.WithAddressCheck(func(a netip.Addr) bool { return a.IsLoopback() }),
	}
}

// sessionKey is the CRM_SESSION_KEY of the tests' service.
var sessionKey = []byte("0123456789abcdef0123456789abcdef")

// env is a migrated database, the workspace commands and the provider's on one layer, the settings
// reader, and the discovery server.
type env struct {
	store  *store.Store
	svc    *oidc.Service
	layer  *command.Layer
	reader *oidc.Reader
	idp    *idp
}

func newEnv(t *testing.T) *env {
	t.Helper()
	d := testutil.NewDB(t)
	st := store.New(d.App)
	p := newIDP(t)
	svc := oidc.New(&oidc.Config{SessionKey: sessionKey, Client: p.trust()})
	return &env{
		store: st, svc: svc, idp: p,
		layer:  command.NewLayer(st, command.MustRegistry(append(workspace.Commands(), oidc.Commands(svc)...)...)),
		reader: oidc.NewReader(st, svc, func(slug string) string { return "https://" + slug + ".crm.test" }),
	}
}

// links issues a recognisable set-password link.
type links struct{}

func (links) SetPasswordLink(_ context.Context, _ command.Tx, w *workspace.Workspace, u *workspace.User) (string, error) {
	return "https://" + w.Slug + ".crm.test/set-password#" + u.ID.String(), nil
}

// newWorkspace creates a workspace with its owner and answers it with the owner's actor.
func (e *env) newWorkspace(t *testing.T) (workspace.CreateOutput, *command.Actor) {
	t.Helper()
	out, err := workspace.Create(t.Context(), e.store, links{}, workspace.CreateInput{
		Slug: testutil.WorkspaceSlug(), Name: "Acme", OwnerEmail: newEmail(), OwnerName: "Olive Owner",
	})
	if err != nil {
		t.Fatalf("create workspace: %v", err)
	}
	return out, e.actorFor(t, out.Workspace.ID, out.Owner.ID)
}

func newEmail() string { return "u-" + strings.ToLower(rand.Text()[:12]) + "@example.com" }

func (e *env) actorFor(t *testing.T, ws, userID uuid.UUID) *command.Actor {
	t.Helper()
	a, err := workspace.ActorFor(t.Context(), e.store, ws, userID)
	if err != nil {
		t.Fatalf("actor for %s: %v", userID, err)
	}
	return a
}

// addMember adds a new user with the role (all lines) and answers their actor.
func (e *env) addMember(t *testing.T, ws uuid.UUID, role command.Role) *command.Actor {
	t.Helper()
	user := uuid.Must(uuid.NewV7())
	err := e.store.WithTenant(t.Context(), ws, func(q *db.Queries, _ pgx.Tx) error {
		if _, err := q.InsertUserIfNew(t.Context(), db.InsertUserIfNewParams{ID: user, Email: newEmail(), Locale: "en-US"}); err != nil {
			return err
		}
		_, err := q.CreateMembership(t.Context(), db.CreateMembershipParams{WorkspaceID: ws, ID: uuid.Must(uuid.NewV7()), UserID: user, Role: string(role), AllLines: true})
		return err
	})
	if err != nil {
		t.Fatalf("add member: %v", err)
	}
	return e.actorFor(t, ws, user)
}

// asAgent is the actor as an agent with the same role and lines.
func asAgent(a *command.Actor) *command.Actor {
	c := *a
	c.Kind = command.ActorAgent
	c.ID = uuid.Must(uuid.NewV7())
	return &c
}

// setMode sets the workspace's sign-in mode directly, past workspace.set_sign_in_mode's checks (its own
// tests are in mode_test.go).
func (e *env) setMode(t *testing.T, ws uuid.UUID, mode string) {
	t.Helper()
	err := e.store.WithTenant(t.Context(), ws, func(_ *db.Queries, tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), "UPDATE workspaces SET sign_in_mode = $1 WHERE id = $2", mode, ws)
		return err
	})
	if err != nil {
		t.Fatalf("set the mode: %v", err)
	}
}

// run runs a command, at the expected version when one is given.
func (e *env) run(actor *command.Actor, name string, in any, version ...int64) (command.Result, error) {
	var opts command.Options
	if len(version) > 0 {
		opts.ExpectedVersion = &version[0]
	}
	return e.layer.Run(context.Background(), actor, name, in, opts)
}

func (e *env) set(t *testing.T, actor *command.Actor, in *oidc.SetProviderInput, version ...int64) oidc.SignInProvider {
	t.Helper()
	res, err := e.run(actor, "oidc_provider.set", *in, version...)
	if err != nil {
		t.Fatalf("oidc_provider.set: %v", err)
	}
	p, ok := res.Output.(oidc.SignInProvider)
	if !ok {
		t.Fatalf("oidc_provider.set: output %T", res.Output)
	}
	return p
}

func wantError(t *testing.T, err error, want *command.Error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("error = %v, want %s", err, want.Code)
	}
}

// storedSecret is the sealed client secret as the database holds it.
func (e *env) storedSecret(t *testing.T, ws uuid.UUID) []byte {
	t.Helper()
	var sealed []byte
	err := e.store.WithTenant(t.Context(), ws, func(q *db.Queries, _ pgx.Tx) error {
		p, err := q.GetOIDCProvider(t.Context(), ws)
		sealed = p.ClientSecretSealed
		return err
	})
	if err != nil {
		t.Fatalf("read the provider: %v", err)
	}
	return sealed
}

// events are the workspace's events, oldest first.
func (e *env) events(t *testing.T, ws uuid.UUID) []db.Event {
	t.Helper()
	var events []db.Event
	err := e.store.WithTenant(t.Context(), ws, func(_ *db.Queries, tx pgx.Tx) error {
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

func ptr[T any](v T) *T { return &v }
