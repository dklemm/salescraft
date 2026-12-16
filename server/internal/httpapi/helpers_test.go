package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/httpapi"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/testutil"
)

// Test-only commands; no placeholder command ships with the server.

type counterInput struct {
	Name  string    `json:"name" minLength:"1" maxLength:"50" doc:"The counter's name"`
	Line  uuid.UUID `json:"line,omitempty" doc:"The business line it belongs to"`
	Count *int64    `json:"count,omitempty" minimum:"0"`
}

func (in counterInput) BusinessLines() []uuid.UUID {
	if in.Line == uuid.Nil {
		return nil
	}
	return []uuid.UUID{in.Line}
}

// Validate refuses the name "reserved": a rule beyond the schema, with a plain error.
func (in counterInput) Validate() error {
	if in.Name == "reserved" {
		return errors.New("the name reserved is taken")
	}
	return nil
}

type counterOutput struct {
	Name    string `json:"name"`
	Version int64  `json:"version"`
}

// bumpCounter succeeds with version 1 unless the caller expects another version, which is a
// conflict; the names "missing" and "broken" give not found and a failure of the server.
var bumpCounter = command.Define(command.Info{Name: "counter.bump", Permission: command.PermData, Summary: "Bump a counter", Description: "Adds one."},
	func(_ context.Context, tx command.Tx, _ *command.Actor, in counterInput) (counterOutput, []command.EntityRef, error) {
		switch in.Name {
		case "missing":
			return counterOutput{}, nil, command.NotFound("counter_not_found", "no counter is named missing")
		case "broken":
			return counterOutput{}, nil, errors.New("the disk is on fire")
		}
		if v, ok := tx.ExpectedVersion(); ok && v != 1 {
			return counterOutput{}, nil, command.ErrConflict
		}
		return counterOutput{Name: in.Name, Version: 2}, nil, nil
	})

type emptyInput struct{}

type emptyOutput struct{}

var resetCounters = command.Define(command.Info{Name: "counter.reset_all", Permission: command.PermSettings, Summary: "Reset every counter"},
	func(context.Context, command.Tx, *command.Actor, emptyInput) (emptyOutput, []command.EntityRef, error) {
		return emptyOutput{}, nil, nil
	})

// loadInput carries a file, as import.upload does.
type loadInput struct {
	Data []byte `json:"data" doc:"The file, base64-encoded"`
}

type loadOutput struct {
	Bytes int `json:"bytes"`
}

// loadLimit is counter.load's body limit: above the default 1 MiB.
const loadLimit = 2 << 20

// loadFile takes a body of up to 2 MiB (command.Info.MaxBody) and answers the size of its file.
var loadFile = command.Define(command.Info{Name: "counter.load", Permission: command.PermData, Summary: "Load a file", MaxBody: loadLimit},
	func(_ context.Context, _ command.Tx, _ *command.Actor, in loadInput) (loadOutput, []command.EntityRef, error) {
		return loadOutput{Bytes: len(in.Data)}, nil, nil
	})

func testRegistry() *command.Registry {
	return command.MustRegistry(bumpCounter, resetCounters, loadFile)
}

// actorHeader names the test actor a request is made as; without it the request is unauthenticated.
const actorHeader = "X-Test-Actor"

type apiEnv struct {
	srv    *httptest.Server
	store  *store.Store
	ws     uuid.UUID
	line   uuid.UUID
	actors map[string]command.Actor
	logs   *testutil.Logs
}

func newAPIEnv(t *testing.T) apiEnv {
	t.Helper()
	d := testutil.NewDB(t)
	st := store.New(d.App)
	ws := testutil.NewWorkspace(t, st)
	line := uuid.Must(uuid.NewV7())
	actor := func(role command.Role, lines command.LineAccess) command.Actor {
		return command.Actor{Kind: command.ActorUser, ID: uuid.Must(uuid.NewV7()), Workspace: ws, Role: role, Lines: lines}
	}
	e := apiEnv{store: st, ws: ws, line: line, actors: map[string]command.Actor{
		"owner":      actor(command.RoleOwner, command.AllLines()),
		"member":     actor(command.RoleMember, command.AllLines()),
		"restricted": actor(command.RoleMember, command.OnlyLines(uuid.Must(uuid.NewV7()))),
	}}
	logger, logs := testutil.CaptureLogs(t)
	e.logs = logs
	auth := func(r *http.Request) (command.Actor, error) {
		a, ok := e.actors[r.Header.Get(actorHeader)]
		if !ok {
			return command.Actor{}, command.ErrUnauthenticated
		}
		return a, nil
	}
	r := chi.NewRouter()
	httpapi.Mount(r, command.NewLayer(st, testRegistry()), auth, logger)
	e.srv = httptest.NewServer(r)
	t.Cleanup(e.srv.Close)
	return e
}

type reply struct {
	status int
	header http.Header
	body   []byte
}

// post sends a command as the named actor with the given headers (name, value pairs).
func (e apiEnv) post(t *testing.T, name, actor, body string, headers ...string) reply {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, e.srv.URL+httpapi.CommandPathPrefix+name, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if actor != "" {
		req.Header.Set(actorHeader, actor)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return reply{status: resp.StatusCode, header: resp.Header, body: data}
}

// serve runs the request through the router in process, as the named actor.
func (e apiEnv) serve(req *http.Request, actor string) reply {
	if actor != "" {
		req.Header.Set(actorHeader, actor)
	}
	rec := httptest.NewRecorder()
	e.srv.Config.Handler.ServeHTTP(rec, req)
	return reply{status: rec.Code, header: rec.Header(), body: rec.Body.Bytes()}
}

// problem decodes a problem+json reply, failing unless it has the status and code.
func (r reply) problem(t *testing.T, status int, code string) httpapi.ValidationProblem {
	t.Helper()
	if r.status != status {
		t.Fatalf("status %d, want %d: %s", r.status, status, r.body)
	}
	if ct := r.header.Get("Content-Type"); ct != httpapi.ProblemContentType {
		t.Errorf("Content-Type %q, want %s", ct, httpapi.ProblemContentType)
	}
	var p httpapi.ValidationProblem
	dec := json.NewDecoder(bytes.NewReader(r.body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		t.Fatalf("problem body %s: %v", r.body, err)
	}
	if p.Status != status || p.Code != code || p.Type != "about:blank" || p.Title != http.StatusText(status) {
		t.Errorf("problem = %+v, want status %d, code %s", p, status, code)
	}
	return p
}

// events counts the workspace's events.
func (e apiEnv) events(t *testing.T) int {
	t.Helper()
	var n int
	err := e.store.WithTenant(t.Context(), e.ws, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), "SELECT count(*) FROM events").Scan(&n)
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}
