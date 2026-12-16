package csvimport_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/csvimport"
	"github.com/chaordic-io/crm/server/internal/customfield"
	"github.com/chaordic-io/crm/server/internal/lead"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/testutil"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// env is a migrated database and a command layer with the commands an import meets: the workspace's,
// the catalogue's, custom fields, contacts, leads and the imports'.
type env struct {
	store  *store.Store
	layer  *command.Layer
	reader *csvimport.Reader
}

func newEnv(t *testing.T) *env {
	t.Helper()
	d := testutil.NewDB(t)
	return newEnvOn(store.New(d.App))
}

func newEnvOn(st *store.Store, opts ...command.LayerOption) *env {
	noMove := func(context.Context, command.Tx, *command.Actor, uuid.UUID, uuid.UUID) error { return nil }
	cmds := append(workspace.Commands(), pipeline.Commands(noMove)...)
	cmds = append(cmds, customfield.Commands()...)
	cmds = append(cmds, contact.Commands()...)
	cmds = append(cmds, lead.Commands()...)
	cmds = append(cmds, csvimport.Commands()...)
	return &env{store: st, layer: command.NewLayer(st, command.MustRegistry(cmds...), opts...), reader: csvimport.NewReader(st)}
}

// tenant is a workspace with an owner (a member of it), two business lines, and a member who may
// work in the second line only.
type tenant struct {
	ws          uuid.UUID
	owner       *command.Actor
	restricted  *command.Actor
	line, other uuid.UUID
}

func (e *env) newTenant(t *testing.T) *tenant {
	t.Helper()
	ws := testutil.NewWorkspace(t, e.store)
	owner := person(ws, command.RoleOwner)
	line := mustRun[workspace.BusinessLine](t, e, owner, "business_line.create", workspace.CreateBusinessLineInput{Name: "Consulting"}).ID
	other := mustRun[workspace.BusinessLine](t, e, owner, "business_line.create", workspace.CreateBusinessLineInput{Name: "SaaS"}).ID
	restricted := person(ws, command.RoleMember)
	restricted.Lines = command.OnlyLines(other)
	return &tenant{ws: ws, owner: owner, restricted: restricted, line: line, other: other}
}

func person(ws uuid.UUID, role command.Role) *command.Actor {
	return &command.Actor{Kind: command.ActorUser, ID: uuid.Must(uuid.NewV7()), Workspace: ws, Role: role, Lines: command.AllLines()}
}

func (e *env) run(a *command.Actor, name string, in any) (command.Result, error) {
	return e.layer.Run(context.Background(), a, name, in, command.Options{})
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

// upload uploads the CSV text as an import of the kind (in the line, when given).
func (e *env) upload(t *testing.T, a *command.Actor, kind csvimport.Kind, line *uuid.UUID, csv string) csvimport.UploadedImport {
	t.Helper()
	return mustRun[csvimport.UploadedImport](t, e, a, csvimport.UploadCommand, csvimport.UploadImportInput{
		Kind: kind, BusinessLineID: line, FileName: "contacts.csv", Content: []byte(csv),
	})
}

// wantCode fails unless err is the expected outcome with this code.
func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	var ce *command.Error
	if !errors.As(err, &ce) || ce.Code != code {
		t.Fatalf("got %v, want %s", err, code)
	}
}

// query runs fn in the workspace's tenant transaction.
func (e *env) query(t *testing.T, ws uuid.UUID, fn func(q *db.Queries, tx pgx.Tx) error) {
	t.Helper()
	if err := e.store.WithTenant(t.Context(), ws, fn); err != nil {
		t.Fatal(err)
	}
}

// personByEmail is the person who has the address.
func (e *env) personByEmail(t *testing.T, ws uuid.UUID, email string) contact.Person {
	t.Helper()
	var id uuid.UUID
	e.query(t, ws, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), "SELECT person_id FROM person_emails WHERE email = $1", email).Scan(&id)
	})
	p, err := contact.NewReader(e.store).Person(t.Context(), &command.Actor{Kind: command.ActorSystem, Workspace: ws}, id)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// count is the number of rows the SQL (one count) finds in the workspace.
func (e *env) count(t *testing.T, ws uuid.UUID, sql string, args ...any) int {
	t.Helper()
	var n int
	e.query(t, ws, func(_ *db.Queries, tx pgx.Tx) error { return tx.QueryRow(t.Context(), sql, args...).Scan(&n) })
	return n
}
