package ingest_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/httpapi"
	"github.com/chaordic-io/crm/server/internal/ingest"
	"github.com/chaordic-io/crm/server/internal/lead"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/testutil"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// masterKey is the test server's CRM_INGEST_KEY.
var masterKey = bytes.Repeat([]byte{0x5a}, 32)

// recorder is a stand-in for ingest.record, so the endpoint's tests choose each event's outcome: it
// answers for each event what its id asks for, and keeps the calls. An id seen before is a duplicate; "refuse" is refused with a
// code of its own; "boom" fails as the server would.
type recorder struct {
	mu     sync.Mutex
	calls  []recordCall
	seen   map[string]bool
	person uuid.UUID
	lead   uuid.UUID
}

type recordCall struct {
	actor command.Actor
	in    ingest.RecordInput
}

var errBoom = errors.New("the database went away")

func (rec *recorder) command() command.Command {
	return command.Define(command.Info{Name: ingest.RecordCommand, Permission: command.PermIngest, Summary: "Record a product's event (test)"},
		func(_ context.Context, _ command.Tx, actor *command.Actor, in ingest.RecordInput) (ingest.RecordOutput, []command.EntityRef, error) {
			rec.mu.Lock()
			defer rec.mu.Unlock()
			rec.calls = append(rec.calls, recordCall{actor: *actor, in: in})
			switch in.Event.ID {
			case "refuse":
				return ingest.RecordOutput{}, nil, command.Invalid("lead_refused", "the test refuses this event")
			case "boom":
				return ingest.RecordOutput{}, nil, errBoom
			}
			k := in.ProductID.String() + "/" + in.Event.ID
			if rec.seen[k] {
				return ingest.RecordOutput{}, nil, ingest.ErrDuplicateEvent
			}
			rec.seen[k] = true
			return ingest.RecordOutput{PersonID: rec.person, LeadID: rec.lead}, []command.EntityRef{command.InLine("product", in.ProductID, in.BusinessLineID)}, nil
		})
}

func (rec *recorder) recorded() []recordCall {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	return append([]recordCall(nil), rec.calls...)
}

// env is a migrated database, a command layer with the workspace, catalogue and ingest key commands
// and the stand-in ingest.record (newRecordEnv: the real one, with the contact and lead commands), and
// the ingest endpoint on a test server whose hosts are <workspace id>.ingest.test.
type env struct {
	store   *store.Store
	layer   *command.Layer
	rec     *recorder
	secrets *ingest.Secrets
	server  *httptest.Server
	logs    *testutil.Logs
	now     *time.Time
}

func newEnv(t *testing.T, opts ...func(*ingest.EndpointConfig)) *env {
	t.Helper()
	rec := &recorder{seen: map[string]bool{}, person: uuid.Must(uuid.NewV7()), lead: uuid.Must(uuid.NewV7())}
	e := newEnvWith(t, []command.Command{rec.command()}, opts...)
	e.rec = rec
	return e
}

// newRecordEnv is an env whose ingest.record is the real one.
func newRecordEnv(t *testing.T) *env {
	t.Helper()
	cmds := append(contact.Commands(), lead.Commands()...)
	return newEnvWith(t, append(cmds, ingest.Record))
}

func newEnvWith(t *testing.T, extra []command.Command, opts ...func(*ingest.EndpointConfig)) *env {
	t.Helper()
	d := testutil.NewDB(t)
	st := store.New(d.App)
	secrets := ingest.NewSecrets(masterKey)
	noMove := func(context.Context, command.Tx, *command.Actor, uuid.UUID, uuid.UUID) error { return nil }
	cmds := append(workspace.Commands(), pipeline.Commands(noMove)...)
	cmds = append(cmds, ingest.Commands(secrets)...)
	cmds = append(cmds, extra...)
	layer := command.NewLayer(st, command.MustRegistry(cmds...))
	logger, logs := testutil.CaptureLogs(t)
	now := time.Now().Truncate(time.Second) // timestamps are whole seconds
	e := &env{store: st, layer: layer, secrets: secrets, logs: logs, now: &now}
	cfg := &ingest.EndpointConfig{Store: st, Runner: layer, Secrets: secrets, Logger: logger, Now: func() time.Time { return *e.now }}
	for _, o := range opts {
		o(cfg)
	}
	r := chi.NewRouter()
	r.Group(func(r chi.Router) {
		r.Use(httpapi.ResolveWorkspace(func(_ context.Context, host string) (uuid.UUID, error) {
			id, err := uuid.Parse(strings.TrimSuffix(host, ".ingest.test"))
			if err != nil {
				return uuid.Nil, command.NotFound("workspace_not_found", "no workspace here")
			}
			return id, nil
		}, logger))
		ingest.NewEndpoint(cfg).Mount(r)
	})
	e.server = httptest.NewServer(r)
	t.Cleanup(e.server.Close)
	return e
}

// tenant is a workspace with an owner, a line and a product of it.
type tenant struct {
	ws      uuid.UUID
	owner   *command.Actor
	line    uuid.UUID
	product uuid.UUID
}

func (e *env) newTenant(t *testing.T) tenant {
	t.Helper()
	ws := testutil.NewWorkspace(t, e.store)
	owner := person(ws, command.RoleOwner)
	line := mustRun[workspace.BusinessLine](t, e, owner, "business_line.create", workspace.CreateBusinessLineInput{Name: "Product-led"}).ID
	product := mustRun[pipeline.Product](t, e, owner, "product.create", pipeline.CreateProductInput{BusinessLineID: line, Name: "App"}).ID
	return tenant{ws: ws, owner: owner, line: line, product: product}
}

func person(ws uuid.UUID, role command.Role) *command.Actor {
	return &command.Actor{Kind: command.ActorUser, ID: uuid.Must(uuid.NewV7()), Workspace: ws, Role: role, Lines: command.AllLines()}
}

func (e *env) run(a *command.Actor, name string, in any, opts ...command.Options) (command.Result, error) {
	var o command.Options
	if len(opts) > 0 {
		o = opts[0]
	}
	return e.layer.Run(context.Background(), a, name, in, o)
}

func mustRun[Out any](t *testing.T, e *env, a *command.Actor, name string, in any) Out {
	t.Helper()
	res, err := e.run(a, name, in)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	out, ok := res.Output.(Out)
	if !ok {
		t.Fatalf("%s: output %T", name, res.Output)
	}
	return out
}

// newKey creates an ingest key of the tenant's product.
func (e *env) newKey(t *testing.T, tn tenant) ingest.CreatedSigningKey {
	t.Helper()
	return mustRun[ingest.CreatedSigningKey](t, e, tn.owner, "ingest_key.create", ingest.CreateKeyInput{ProductID: tn.product, Name: "Production"})
}

// request is a signed request to the endpoint.
type request struct {
	host, keyID, timestamp, signature, contentType string
	body                                           []byte
}

// signed is a request to the tenant's host with the key, signed now with secret.
func (e *env) signed(tn tenant, keyID uuid.UUID, secret string, body []byte) request {
	ts := strconv.FormatInt(e.now.Unix(), 10)
	return request{
		host: tn.ws.String() + ".ingest.test", keyID: keyID.String(), timestamp: ts,
		signature: ingest.SignatureHeader(secret, ts, body), contentType: "application/json", body: body,
	}
}

// response is the status and the body of an answer, the body decoded as JSON.
type response struct {
	status int
	header http.Header
	body   map[string]any
	raw    string
}

func (r response) code() string { c, _ := r.body["code"].(string); return c }

func (e *env) send(t *testing.T, req request) response { //nolint:gocritic // hugeParam: tests build requests inline as values
	t.Helper()
	hr, err := http.NewRequestWithContext(t.Context(), http.MethodPost, e.server.URL+ingest.Path, bytes.NewReader(req.body))
	if err != nil {
		t.Fatal(err)
	}
	hr.Host = req.host
	for k, v := range map[string]string{
		"Content-Type": req.contentType, ingest.HeaderKeyID: req.keyID, ingest.HeaderTimestamp: req.timestamp, ingest.HeaderSignature: req.signature,
	} {
		if v != "" {
			hr.Header.Set(k, v)
		}
	}
	resp, err := http.DefaultClient.Do(hr)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	_ = json.Unmarshal(raw, &body) // an empty body leaves it nil
	return response{status: resp.StatusCode, header: resp.Header, body: body, raw: string(raw)}
}

// batch is a body of events with these ids, each otherwise valid.
func batch(ids ...string) []byte {
	events := make([]string, len(ids))
	for i, id := range ids {
		events[i] = strings.Replace(validEvent, `"id":"evt_1"`, `"id":`+strconv.Quote(id), 1)
	}
	return []byte(`{"events":[` + strings.Join(events, ",") + `]}`)
}

// keyRow reads the stored key.
func (e *env) keyRow(t *testing.T, ws, id uuid.UUID) db.IngestKey {
	t.Helper()
	var k db.IngestKey
	err := e.store.WithTenant(t.Context(), ws, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), `SELECT workspace_id, id, product_id, name, salt, secret_hint, created_by_kind, created_by_id,
			created_at, revoked_at, last_used_at FROM ingest_keys WHERE id = $1`, id).Scan(
			&k.WorkspaceID, &k.ID, &k.ProductID, &k.Name, &k.Salt, &k.SecretHint, &k.CreatedByKind, &k.CreatedByID,
			&k.CreatedAt, &k.RevokedAt, &k.LastUsedAt)
	})
	if err != nil {
		t.Fatalf("read the key: %v", err)
	}
	return k
}

// wantCode fails unless err is the expected outcome with this code.
func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	var e *command.Error
	if !errors.As(err, &e) || e.Code != code {
		t.Fatalf("got %v, want %s", err, code)
	}
}
