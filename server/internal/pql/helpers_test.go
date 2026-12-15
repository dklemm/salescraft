package pql_test

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/ingest"
	"github.com/chaordic-io/crm/server/internal/lead"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/pql"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/testutil"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// env is a migrated database and a command layer with the commands PQL rules meet: the workspace's,
// the catalogue's, contacts, leads, ingest keys and the real ingest.record, and the rules'.
type env struct {
	store  *store.Store
	layer  *command.Layer
	reader *pql.Reader
}

func newEnv(t *testing.T, extra ...command.Command) *env {
	t.Helper()
	d := testutil.NewDB(t)
	st := store.New(d.App)
	noMove := func(context.Context, command.Tx, *command.Actor, uuid.UUID, uuid.UUID) error { return nil }
	cmds := append(workspace.Commands(), pipeline.Commands(noMove)...)
	cmds = append(cmds, contact.Commands()...)
	cmds = append(cmds, lead.Commands()...)
	cmds = append(cmds, ingest.Commands(ingest.NewSecrets(bytes.Repeat([]byte{0x5a}, 32)))...)
	cmds = append(cmds, ingest.Record)
	cmds = append(cmds, pql.Commands()...)
	cmds = append(cmds, extra...)
	return &env{store: st, layer: command.NewLayer(st, command.MustRegistry(cmds...)), reader: pql.NewReader(st)}
}

// tenant is a workspace with an owner, a product-led line with a product and an ingest key of it, a
// second line, and a member with all lines.
type tenant struct {
	ws      uuid.UUID
	owner   *command.Actor
	member  *command.Actor
	line    uuid.UUID
	other   uuid.UUID
	product uuid.UUID
	key     uuid.UUID
}

func (e *env) newTenant(t *testing.T) *tenant {
	t.Helper()
	ws := testutil.NewWorkspace(t, e.store)
	owner := person(ws, command.RoleOwner)
	line := mustRun[workspace.BusinessLine](t, e, owner, "business_line.create", workspace.CreateBusinessLineInput{Name: "Product-led"}).ID
	other := mustRun[workspace.BusinessLine](t, e, owner, "business_line.create", workspace.CreateBusinessLineInput{Name: "Consulting"}).ID
	product := mustRun[pipeline.Product](t, e, owner, "product.create", pipeline.CreateProductInput{BusinessLineID: line, Name: "App"}).ID
	key := mustRun[ingest.CreatedSigningKey](t, e, owner, "ingest_key.create", ingest.CreateKeyInput{ProductID: product, Name: "Production"}).ID
	return &tenant{ws: ws, owner: owner, member: person(ws, command.RoleMember), line: line, other: other, product: product, key: key}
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

func mustRun[Out any](t *testing.T, e *env, a *command.Actor, name string, in any, opts ...command.Options) Out {
	t.Helper()
	res, err := e.run(a, name, in, opts...)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	out, ok := res.Output.(Out)
	if !ok {
		t.Fatalf("%s: output %T", name, res.Output)
	}
	return out
}

// record runs ingest.record as the tenant's key: an event of the type for the product's user, with
// the properties, happened at at.
func (e *env) record(t *testing.T, tn *tenant, id, typ, user, props string, at time.Time) ingest.RecordOutput {
	t.Helper()
	keyActor := &command.Actor{Kind: command.ActorIntegration, ID: tn.key, Workspace: tn.ws, Lines: command.OnlyLines(tn.line), Scope: []string{ingest.RecordCommand}}
	ev := ingest.ProductEvent{ID: id, Type: typ, OccurredAt: at, User: ingest.ProductUser{ExternalID: user, Email: user + "@example.com"}}
	if props != "" {
		ev.Properties = ingest.EventProperties(props)
	}
	return mustRun[ingest.RecordOutput](t, e, keyActor, ingest.RecordCommand, ingest.RecordInput{ProductID: tn.product, BusinessLineID: tn.line, Event: ev})
}

// pqlOf is what the lead's last evaluation stored, and its version.
func (e *env) pqlOf(t *testing.T, ws, leadID uuid.UUID) (res pql.Result, leadVersion int64) {
	t.Helper()
	var l db.Lead
	err := e.store.WithTenant(t.Context(), ws, func(q *db.Queries, _ pgx.Tx) error {
		var err error
		l, err = q.GetLead(t.Context(), db.GetLeadParams{WorkspaceID: ws, ID: leadID})
		return err
	})
	if err != nil {
		t.Fatalf("read the lead: %v", err)
	}
	return pql.ResultOf(l.PqlRuleIds, l.PqlScore), l.Version
}

// wantPQL fails unless the lead's stored result is these rules and that score (0: no match).
func (e *env) wantPQL(t *testing.T, ws, leadID uuid.UUID, score int, rules ...uuid.UUID) {
	t.Helper()
	got, _ := e.pqlOf(t, ws, leadID)
	want := pql.Result{RuleIDs: rules}
	if score > 0 {
		want.Score = &score
	}
	if !got.Equal(want) {
		t.Fatalf("lead %s: PQL %v score %v, want %v score %d", leadID, got.RuleIDs, got.Score, rules, score)
	}
}

// wantCode fails unless err is the expected outcome with this code.
func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	var ce *command.Error
	if !errors.As(err, &ce) || ce.Code != code {
		t.Fatalf("got %v, want %s", err, code)
	}
}

// eventEntities are the entities of the command's event.
func (e *env) eventEntities(t *testing.T, ws, eventID uuid.UUID) []command.EntityRef {
	t.Helper()
	var refs []command.EntityRef
	err := e.store.WithTenant(t.Context(), ws, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), "SELECT entities FROM events WHERE id = $1", eventID).Scan(&refs)
	})
	if err != nil {
		t.Fatalf("read the event: %v", err)
	}
	return refs
}
