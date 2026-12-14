package customfield_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/customfield"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/testutil"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// env is a migrated database, a store on it as the app role, a command layer with the workspace and
// custom field commands, and the custom fields' reader.
type env struct {
	store  *store.Store
	layer  *command.Layer
	reader *customfield.Reader
}

func newEnv(t *testing.T) env {
	t.Helper()
	d := testutil.NewDB(t)
	st := store.New(d.App)
	reg := command.MustRegistry(append(workspace.Commands(), customfield.Commands()...)...)
	return env{store: st, layer: command.NewLayer(st, reg), reader: customfield.NewReader(st)}
}

// cast is a workspace with an owner, an admin and a member with all lines.
type cast struct {
	ws                   uuid.UUID
	owner, admin, member *command.Actor
}

func (e env) newCast(t *testing.T) cast {
	t.Helper()
	ws := testutil.NewWorkspace(t, e.store)
	return cast{ws: ws, owner: actor(ws, command.RoleOwner), admin: actor(ws, command.RoleAdmin), member: actor(ws, command.RoleMember)}
}

func actor(ws uuid.UUID, role command.Role) *command.Actor {
	return &command.Actor{Kind: command.ActorUser, ID: uuid.Must(uuid.NewV7()), Workspace: ws, Role: role, Lines: command.AllLines()}
}

// run runs a command, at the expected version when one is given.
func (e env) run(a *command.Actor, name string, in any, version ...int64) (command.Result, error) {
	var opts command.Options
	if len(version) > 0 {
		opts.ExpectedVersion = &version[0]
	}
	return e.layer.Run(context.Background(), a, name, in, opts)
}

// mustRun runs a command that must succeed and returns its output.
func mustRun[Out any](t *testing.T, e env, a *command.Actor, name string, in any, version ...int64) Out {
	t.Helper()
	res, err := e.run(a, name, in, version...)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	out, ok := res.Output.(Out)
	if !ok {
		t.Fatalf("%s: output %T", name, res.Output)
	}
	return out
}

func (e env) newLine(t *testing.T, a *command.Actor, name string) uuid.UUID {
	t.Helper()
	return mustRun[workspace.BusinessLine](t, e, a, "business_line.create", workspace.CreateBusinessLineInput{Name: name}).ID
}

// create creates a field as the actor.
func (e env) create(t *testing.T, a *command.Actor, in *customfield.CreateCustomFieldInput) customfield.CustomField {
	t.Helper()
	return mustRun[customfield.CustomField](t, e, a, "custom_field.create", *in)
}

// list lists the fields as the actor sees them.
func (e env) list(t *testing.T, a *command.Actor, f customfield.Filter) []customfield.CustomField {
	t.Helper()
	out, err := e.reader.CustomFields(context.Background(), a, f)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// count is the number of rows of a table in the workspace.
func (e env) count(t *testing.T, ws uuid.UUID, table string) int {
	t.Helper()
	var n int
	err := e.store.WithTenant(context.Background(), ws, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), "SELECT count(*) FROM "+pgx.Identifier{table}.Sanitize()).Scan(&n)
	})
	if err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

func wantError(t *testing.T, err error, want *command.Error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("error = %v, want %s", err, want.Code)
	}
}

var invalid = command.Invalid(command.CodeInvalidInput, "")

func keys(fields []customfield.CustomField) []string {
	out := make([]string, len(fields))
	for i := range fields {
		out[i] = fields[i].Key
	}
	return out
}

func ids(fields []customfield.CustomField) []uuid.UUID {
	out := make([]uuid.UUID, len(fields))
	for i := range fields {
		out[i] = fields[i].ID
	}
	return out
}

var tierOptions = []customfield.Option{{Key: "gold", Label: "Gold"}, {Key: "silver", Label: "Silver"}}

// Custom fields are settings (docs/SPEC.md §2, R-2.1): members and agents, whatever their role, are
// refused, and a refused command writes nothing.
func TestCustomFieldCommandsAreForOwnersAndAdmins(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	f := e.create(t, c.owner, &customfield.CreateCustomFieldInput{EntityType: customfield.EntityPerson, Key: "nickname", Label: "Nickname", Type: customfield.TypeText})
	agent := *c.owner
	agent.Kind = command.ActorAgent
	inputs := map[string]any{
		"custom_field.create":  customfield.CreateCustomFieldInput{EntityType: customfield.EntityPerson, Key: "x", Label: "X", Type: customfield.TypeText},
		"custom_field.update":  customfield.UpdateCustomFieldInput{CustomFieldID: f.ID},
		"custom_field.archive": customfield.ArchiveCustomFieldInput{CustomFieldID: f.ID},
		"custom_field.reorder": customfield.ReorderCustomFieldsInput{EntityType: customfield.EntityPerson, CustomFieldIDs: []uuid.UUID{f.ID}},
	}
	if len(inputs) != len(customfield.Commands()) {
		t.Fatalf("%d inputs for %d commands", len(inputs), len(customfield.Commands()))
	}
	before := e.count(t, c.ws, "events")
	for name, in := range inputs {
		for _, a := range []*command.Actor{c.member, &agent} {
			_, err := e.run(a, name, in)
			wantError(t, err, command.ErrForbidden)
		}
	}
	if after := e.count(t, c.ws, "events"); after != before {
		t.Errorf("refused commands wrote %d events", after-before)
	}
}

// custom_field.create (docs/SPEC.md R-3.8.1, R-3.8.2): a field of the workspace or of one line, after the scope's others, its key
// unique within the entity type and its label within the scope; fields of one line only for line
// records (docs/assumptions/crm-core.md#a4).
func TestCreateCustomField(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	line := e.newLine(t, c.owner, "Consulting")
	events := e.count(t, c.ws, "events")

	res, err := e.run(c.admin, "custom_field.create", customfield.CreateCustomFieldInput{
		EntityType: customfield.EntityDeal, Key: "tier", Label: "  Tier  ", Type: customfield.TypeSingleSelect,
		Options: []customfield.Option{{Key: "gold", Label: " Gold "}, {Key: "silver", Label: "Silver"}}, Required: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	tier, _ := res.Output.(customfield.CustomField)
	if tier.Label != "Tier" || tier.Key != "tier" || tier.Type != customfield.TypeSingleSelect || !tier.Required ||
		tier.Position != 1 || tier.Version != 1 || tier.BusinessLineID != nil || tier.ArchivedAt != nil ||
		!slices.Equal(tier.Options, []customfield.Option{{Key: "gold", Label: "Gold"}, {Key: "silver", Label: "Silver"}}) {
		t.Errorf("created %+v", tier)
	}
	if len(res.Entities) != 1 || res.Entities[0].Type != "custom_field" || res.Entities[0].ID != tier.ID || res.Entities[0].BusinessLine != nil {
		t.Errorf("entities %+v", res.Entities)
	}
	if got := e.count(t, c.ws, "events"); got != events+1 {
		t.Errorf("%d events written, want 1", got-events)
	}

	// A field of one line is positioned within the line's fields, and its event names the line.
	lineEvents := e.count(t, c.ws, "event_lines")
	res, err = e.run(c.admin, "custom_field.create", customfield.CreateCustomFieldInput{
		EntityType: customfield.EntityDeal, BusinessLineID: &line, Key: "fee_basis", Label: "Tier", Type: customfield.TypeText,
	})
	if err != nil {
		t.Fatal(err)
	}
	basis, _ := res.Output.(customfield.CustomField)
	if basis.BusinessLineID == nil || *basis.BusinessLineID != line || basis.Position != 1 {
		t.Errorf("line field %+v", basis)
	}
	if res.Entities[0].BusinessLine == nil || *res.Entities[0].BusinessLine != line || e.count(t, c.ws, "event_lines") != lineEvents+1 {
		t.Errorf("the line field's event does not name its line: %+v", res.Entities)
	}
	second := e.create(t, c.admin, &customfield.CreateCustomFieldInput{EntityType: customfield.EntityDeal, Key: "budget", Label: "Budget", Type: customfield.TypeMoney})
	if second.Position != 2 {
		t.Errorf("second workspace-wide deal field at %d", second.Position)
	}

	for _, refused := range []struct {
		what string
		in   customfield.CreateCustomFieldInput
		want *command.Error
	}{
		{"a key taken within the entity type, by a field of a line", customfield.CreateCustomFieldInput{EntityType: customfield.EntityDeal, Key: "fee_basis", Label: "Other", Type: customfield.TypeText}, customfield.ErrCustomFieldKeyTaken},
		{"a label taken in the scope, whatever its case", customfield.CreateCustomFieldInput{EntityType: customfield.EntityDeal, Key: "tier2", Label: "TIER", Type: customfield.TypeText}, customfield.ErrCustomFieldLabelTaken},
		{"a person field of one line", customfield.CreateCustomFieldInput{EntityType: customfield.EntityPerson, BusinessLineID: &line, Key: "x", Label: "X", Type: customfield.TypeText}, invalid},
		{"an organisation field of one line", customfield.CreateCustomFieldInput{EntityType: customfield.EntityOrganisation, BusinessLineID: &line, Key: "x", Label: "X", Type: customfield.TypeText}, invalid},
		{"a malformed key", customfield.CreateCustomFieldInput{EntityType: customfield.EntityDeal, Key: "Fee Basis", Label: "X", Type: customfield.TypeText}, invalid},
		{"a blank label", customfield.CreateCustomFieldInput{EntityType: customfield.EntityDeal, Key: "x", Label: "  ", Type: customfield.TypeText}, invalid},
		{"an unknown entity type", customfield.CreateCustomFieldInput{EntityType: "invoice", Key: "x", Label: "X", Type: customfield.TypeText}, invalid},
		{"an unknown type", customfield.CreateCustomFieldInput{EntityType: customfield.EntityDeal, Key: "x", Label: "X", Type: "percent"}, invalid},
		{"options on a text field", customfield.CreateCustomFieldInput{EntityType: customfield.EntityDeal, Key: "x", Label: "X", Type: customfield.TypeText, Options: tierOptions}, invalid},
		{"a select field without options", customfield.CreateCustomFieldInput{EntityType: customfield.EntityDeal, Key: "x", Label: "X", Type: customfield.TypeMultiSelect}, invalid},
		{"an archived option on a new field", customfield.CreateCustomFieldInput{EntityType: customfield.EntityDeal, Key: "x", Label: "X", Type: customfield.TypeSingleSelect, Options: []customfield.Option{{Key: "a", Label: "A"}, {Key: "b", Label: "B", Archived: true}}}, invalid},
		{"options repeating a key", customfield.CreateCustomFieldInput{EntityType: customfield.EntityDeal, Key: "x", Label: "X", Type: customfield.TypeSingleSelect, Options: []customfield.Option{{Key: "a", Label: "A"}, {Key: "a", Label: "B"}}}, invalid},
		{"options repeating a label", customfield.CreateCustomFieldInput{EntityType: customfield.EntityDeal, Key: "x", Label: "X", Type: customfield.TypeSingleSelect, Options: []customfield.Option{{Key: "a", Label: "A"}, {Key: "b", Label: " a"}}}, invalid},
		{"an option with a malformed key", customfield.CreateCustomFieldInput{EntityType: customfield.EntityDeal, Key: "x", Label: "X", Type: customfield.TypeSingleSelect, Options: []customfield.Option{{Key: "A", Label: "A"}}}, invalid},
		{"a line that does not exist", customfield.CreateCustomFieldInput{EntityType: customfield.EntityDeal, BusinessLineID: new(uuid.Must(uuid.NewV7())), Key: "x", Label: "X", Type: customfield.TypeText}, pipeline.ErrBusinessLineNotFound},
	} {
		before := e.count(t, c.ws, "custom_field_defs")
		_, rerr := e.run(c.admin, "custom_field.create", refused.in)
		if !errors.Is(rerr, refused.want) {
			t.Errorf("%s: error %v, want %s", refused.what, rerr, refused.want.Code)
		}
		if e.count(t, c.ws, "custom_field_defs") != before {
			t.Errorf("%s: a field was created", refused.what)
		}
	}

	// The same key for another entity type, and the same label in another scope, are fine.
	e.create(t, c.admin, &customfield.CreateCustomFieldInput{EntityType: customfield.EntityPerson, Key: "tier", Label: "Tier", Type: customfield.TypeText})

	// No field is added to an archived line (docs/SPEC.md R-3.2.1).
	mustRun[workspace.UpdatedBusinessLine](t, e, c.owner, "business_line.archive", workspace.BusinessLineInput{BusinessLineID: line})
	_, err = e.run(c.admin, "custom_field.create", customfield.CreateCustomFieldInput{EntityType: customfield.EntityDeal, BusinessLineID: &line, Key: "late", Label: "Late", Type: customfield.TypeText})
	wantError(t, err, pipeline.ErrBusinessLineArchived)
}

// custom_field.update (docs/SPEC.md R-3.8.3) changes the label, the options and whether the field is
// required, at the version read; never the key or the type. Options keep their keys: one is archived, not dropped.
func TestUpdateCustomField(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	f := e.create(t, c.owner, &customfield.CreateCustomFieldInput{EntityType: customfield.EntityRelationship, Key: "tier", Label: "Tier", Type: customfield.TypeMultiSelect, Options: tierOptions})
	e.create(t, c.owner, &customfield.CreateCustomFieldInput{EntityType: customfield.EntityRelationship, Key: "segment", Label: "Segment", Type: customfield.TypeText})

	label, required := " Customer tier ", true
	newOptions := []customfield.Option{{Key: "platinum", Label: "Platinum"}, {Key: "gold", Label: "Gold"}, {Key: "silver", Label: "Silver", Archived: true}}
	res, err := e.run(c.admin, "custom_field.update", customfield.UpdateCustomFieldInput{
		CustomFieldID: f.ID, Label: &label, Required: &required, Options: newOptions,
	}, f.Version)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := res.Output.(customfield.UpdatedCustomField)
	if u.Label != "Customer tier" || !u.Required || u.Version != 2 || u.Key != "tier" || u.Type != customfield.TypeMultiSelect || !slices.Equal(u.Options, newOptions) {
		t.Errorf("updated %+v", u)
	}
	var fields []string
	for _, ch := range u.Changes {
		fields = append(fields, ch.Field)
	}
	if !slices.Equal(fields, []string{"label", "required", "options"}) {
		t.Errorf("changes %+v", u.Changes)
	}

	// Nothing to change: no new version, no changes.
	same := mustRun[customfield.UpdatedCustomField](t, e, c.admin, "custom_field.update", customfield.UpdateCustomFieldInput{CustomFieldID: f.ID, Label: &u.Label, Options: newOptions})
	if same.Version != 2 || len(same.Changes) != 0 {
		t.Errorf("an update that changes nothing: %+v", same)
	}

	segmentLabel := "segment"
	for _, refused := range []struct {
		what    string
		in      customfield.UpdateCustomFieldInput
		version []int64
		want    *command.Error
	}{
		{"a stale version", customfield.UpdateCustomFieldInput{CustomFieldID: f.ID, Label: &label}, []int64{1}, command.ErrConflict},
		{"a dropped option", customfield.UpdateCustomFieldInput{CustomFieldID: f.ID, Options: newOptions[:2]}, nil, invalid},
		{"every option archived", customfield.UpdateCustomFieldInput{CustomFieldID: f.ID, Options: []customfield.Option{{Key: "platinum", Label: "P", Archived: true}, {Key: "gold", Label: "G", Archived: true}, {Key: "silver", Label: "S", Archived: true}}}, nil, invalid},
		{"a label another field has", customfield.UpdateCustomFieldInput{CustomFieldID: f.ID, Label: &segmentLabel}, nil, customfield.ErrCustomFieldLabelTaken},
		{"a field that does not exist", customfield.UpdateCustomFieldInput{CustomFieldID: uuid.Must(uuid.NewV7())}, nil, customfield.ErrCustomFieldNotFound},
	} {
		_, rerr := e.run(c.admin, "custom_field.update", refused.in, refused.version...)
		if !errors.Is(rerr, refused.want) {
			t.Errorf("%s: error %v, want %s", refused.what, rerr, refused.want.Code)
		}
	}
	segment := e.list(t, c.admin, customfield.Filter{EntityType: customfield.EntityRelationship})[1]
	_, err = e.run(c.admin, "custom_field.update", customfield.UpdateCustomFieldInput{CustomFieldID: segment.ID, Options: tierOptions})
	wantError(t, err, invalid) // options on a text field

	// A field of a workspace in another workspace is not found.
	other := e.newCast(t)
	_, err = e.run(other.owner, "custom_field.update", customfield.UpdateCustomFieldInput{CustomFieldID: f.ID, Label: &label})
	wantError(t, err, customfield.ErrCustomFieldNotFound)
}

// custom_field.archive (docs/SPEC.md R-3.8.4) takes a field out of use: it can no longer be changed, its key stays taken,
// its label is free again, and archiving it again changes nothing.
func TestArchiveCustomField(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	f := e.create(t, c.owner, &customfield.CreateCustomFieldInput{EntityType: customfield.EntityOrganisation, Key: "industry_code", Label: "Industry code", Type: customfield.TypeText})

	a := mustRun[customfield.UpdatedCustomField](t, e, c.admin, "custom_field.archive", customfield.ArchiveCustomFieldInput{CustomFieldID: f.ID}, f.Version)
	if a.ArchivedAt == nil || a.Version != 2 || len(a.Changes) != 1 || a.Changes[0].Field != "archivedAt" {
		t.Errorf("archived %+v", a)
	}
	again := mustRun[customfield.UpdatedCustomField](t, e, c.admin, "custom_field.archive", customfield.ArchiveCustomFieldInput{CustomFieldID: f.ID})
	if again.Version != 2 || len(again.Changes) != 0 {
		t.Errorf("archived again %+v", again)
	}
	label := "Code"
	_, err := e.run(c.admin, "custom_field.update", customfield.UpdateCustomFieldInput{CustomFieldID: f.ID, Label: &label})
	wantError(t, err, customfield.ErrCustomFieldArchived)
	_, err = e.run(c.admin, "custom_field.create", customfield.CreateCustomFieldInput{EntityType: customfield.EntityOrganisation, Key: "industry_code", Label: "Other", Type: customfield.TypeText})
	wantError(t, err, customfield.ErrCustomFieldKeyTaken)
	e.create(t, c.admin, &customfield.CreateCustomFieldInput{EntityType: customfield.EntityOrganisation, Key: "industry_code2", Label: "Industry code", Type: customfield.TypeText})

	if got := e.list(t, c.member, customfield.Filter{EntityType: customfield.EntityOrganisation}); !slices.Equal(keys(got), []string{"industry_code2"}) {
		t.Errorf("fields in use %v", keys(got))
	}
	if got := e.list(t, c.member, customfield.Filter{EntityType: customfield.EntityOrganisation, Archived: true}); len(got) != 2 {
		t.Errorf("fields with the archived ones %v", keys(got))
	}
}

// The fields of an archived line are not changed until it is restored, as the rest of its catalogue
// (docs/SPEC.md R-3.2.1, docs/assumptions/crm-core.md#a36).
func TestFieldsOfAnArchivedLineAreFrozen(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	line := e.newLine(t, c.owner, "Product X")
	f := e.create(t, c.owner, &customfield.CreateCustomFieldInput{EntityType: customfield.EntityDeal, BusinessLineID: &line, Key: "seats", Label: "Seats", Type: customfield.TypeNumber})
	mustRun[workspace.UpdatedBusinessLine](t, e, c.owner, "business_line.archive", workspace.BusinessLineInput{BusinessLineID: line})
	label := "Licences"
	for name, in := range map[string]any{
		"custom_field.update":  customfield.UpdateCustomFieldInput{CustomFieldID: f.ID, Label: &label},
		"custom_field.archive": customfield.ArchiveCustomFieldInput{CustomFieldID: f.ID},
		"custom_field.reorder": customfield.ReorderCustomFieldsInput{EntityType: customfield.EntityDeal, BusinessLineID: &line, CustomFieldIDs: []uuid.UUID{f.ID}},
	} {
		_, err := e.run(c.owner, name, in)
		if !errors.Is(err, pipeline.ErrBusinessLineArchived) {
			t.Errorf("%s: error %v, want business_line_archived", name, err)
		}
	}
	mustRun[workspace.UpdatedBusinessLine](t, e, c.owner, "business_line.restore", workspace.BusinessLineInput{BusinessLineID: line})
	mustRun[customfield.UpdatedCustomField](t, e, c.owner, "custom_field.update", customfield.UpdateCustomFieldInput{CustomFieldID: f.ID, Label: &label})
}

// custom_field.reorder (docs/SPEC.md R-3.8.5) orders the fields in use of one entity type and scope, naming every one of
// them; archived ones follow them, and other scopes keep their order.
func TestReorderCustomFields(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	line := e.newLine(t, c.owner, "Consulting")
	mk := func(key string, lineID *uuid.UUID) customfield.CustomField {
		return e.create(t, c.owner, &customfield.CreateCustomFieldInput{EntityType: customfield.EntityDeal, BusinessLineID: lineID, Key: key, Label: key, Type: customfield.TypeText})
	}
	a, b, gone, d := mk("a", nil), mk("b", nil), mk("gone", nil), mk("d", nil)
	l1, l2 := mk("l1", &line), mk("l2", &line)
	mustRun[customfield.UpdatedCustomField](t, e, c.owner, "custom_field.archive", customfield.ArchiveCustomFieldInput{CustomFieldID: gone.ID})

	out := mustRun[customfield.CustomFieldsOutput](t, e, c.admin, "custom_field.reorder", customfield.ReorderCustomFieldsInput{
		EntityType: customfield.EntityDeal, CustomFieldIDs: []uuid.UUID{d.ID, a.ID, b.ID},
	})
	if !slices.Equal(keys(out.CustomFields), []string{"d", "a", "b"}) {
		t.Errorf("reordered %v", keys(out.CustomFields))
	}
	all := e.list(t, c.admin, customfield.Filter{EntityType: customfield.EntityDeal, Archived: true})
	if !slices.Equal(keys(all), []string{"d", "a", "b", "gone", "l1", "l2"}) {
		t.Errorf("every deal field %v", keys(all))
	}
	for i, f := range all[:4] {
		if f.Position != i+1 {
			t.Errorf("%s at %d, want %d", f.Key, f.Position, i+1)
		}
	}
	mustRun[customfield.CustomFieldsOutput](t, e, c.admin, "custom_field.reorder", customfield.ReorderCustomFieldsInput{
		EntityType: customfield.EntityDeal, BusinessLineID: &line, CustomFieldIDs: []uuid.UUID{l2.ID, l1.ID},
	})
	if got := e.list(t, c.admin, customfield.Filter{EntityType: customfield.EntityDeal, BusinessLine: line}); !slices.Equal(keys(got), []string{"d", "a", "b", "l2", "l1"}) {
		t.Errorf("a deal of the line has %v", keys(got))
	}

	for _, refused := range []struct {
		what string
		in   customfield.ReorderCustomFieldsInput
	}{
		{"one missing", customfield.ReorderCustomFieldsInput{EntityType: customfield.EntityDeal, CustomFieldIDs: []uuid.UUID{a.ID, b.ID}}},
		{"an archived one", customfield.ReorderCustomFieldsInput{EntityType: customfield.EntityDeal, CustomFieldIDs: []uuid.UUID{a.ID, b.ID, d.ID, gone.ID}}},
		{"one of another scope", customfield.ReorderCustomFieldsInput{EntityType: customfield.EntityDeal, CustomFieldIDs: []uuid.UUID{a.ID, b.ID, l1.ID}}},
		{"one twice", customfield.ReorderCustomFieldsInput{EntityType: customfield.EntityDeal, CustomFieldIDs: []uuid.UUID{a.ID, b.ID, d.ID, a.ID}}},
		{"a line for person fields", customfield.ReorderCustomFieldsInput{EntityType: customfield.EntityPerson, BusinessLineID: &line, CustomFieldIDs: []uuid.UUID{a.ID}}},
		{"none", customfield.ReorderCustomFieldsInput{EntityType: customfield.EntityDeal}},
	} {
		_, err := e.run(c.admin, "custom_field.reorder", refused.in)
		if !errors.Is(err, invalid) {
			t.Errorf("%s: error %v, want invalid_input", refused.what, err)
		}
	}
}

// GET /v1/custom-fields shows the workspace-wide fields to everyone and a line's fields only to those
// who may see the line (docs/SPEC.md R-2.6); entityType and businessLine narrow it.
func TestReaderScopesByLine(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	mine, hidden := e.newLine(t, c.owner, "Mine"), e.newLine(t, c.owner, "Hidden")
	mk := func(entity customfield.EntityType, key string, lineID *uuid.UUID) {
		e.create(t, c.owner, &customfield.CreateCustomFieldInput{EntityType: entity, BusinessLineID: lineID, Key: key, Label: key, Type: customfield.TypeBoolean})
	}
	mk(customfield.EntityPerson, "vip", nil)
	mk(customfield.EntityDeal, "strategic", nil)
	mk(customfield.EntityDeal, "mine_only", &mine)
	mk(customfield.EntityDeal, "hidden_only", &hidden)
	mk(customfield.EntityRelationship, "hidden_rel", &hidden)

	restricted := actor(c.ws, command.RoleMember)
	restricted.Lines = command.OnlyLines(mine)
	if got := keys(e.list(t, restricted, customfield.Filter{})); !slices.Equal(got, []string{"strategic", "mine_only", "vip"}) {
		t.Errorf("a member of one line sees %v", got)
	}
	if got := keys(e.list(t, c.member, customfield.Filter{})); len(got) != 5 {
		t.Errorf("a member of every line sees %v", got)
	}
	if got := keys(e.list(t, c.member, customfield.Filter{EntityType: customfield.EntityDeal, BusinessLine: hidden})); !slices.Equal(got, []string{"strategic", "hidden_only"}) {
		t.Errorf("the fields of a deal of the line: %v", got)
	}
	if got := keys(e.list(t, restricted, customfield.Filter{EntityType: customfield.EntityDeal, BusinessLine: hidden})); !slices.Equal(got, []string{"strategic"}) {
		t.Errorf("a hidden line's fields shown to a member without it: %v", got)
	}
	if _, err := e.reader.CustomFields(context.Background(), nil, customfield.Filter{}); err == nil {
		t.Error("a read without an actor succeeded")
	}
}

// Defs loads every field of an entity type (docs/SPEC.md R-3.8.6), archived ones included, for the validator: a record's
// values are checked against what the workspace defined.
func TestDefsFeedTheValidator(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	line := e.newLine(t, c.owner, "Consulting")
	e.create(t, c.owner, &customfield.CreateCustomFieldInput{EntityType: customfield.EntityDeal, Key: "tier", Label: "Tier", Type: customfield.TypeSingleSelect, Options: tierOptions, Required: true})
	old := e.create(t, c.owner, &customfield.CreateCustomFieldInput{EntityType: customfield.EntityDeal, BusinessLineID: &line, Key: "old", Label: "Old", Type: customfield.TypeText})
	mustRun[customfield.UpdatedCustomField](t, e, c.owner, "custom_field.archive", customfield.ArchiveCustomFieldInput{CustomFieldID: old.ID})
	e.create(t, c.owner, &customfield.CreateCustomFieldInput{EntityType: customfield.EntityPerson, Key: "tier", Label: "Tier", Type: customfield.TypeText, Required: true})

	var defs []customfield.Def
	err := e.store.WithTenant(context.Background(), c.ws, func(q *db.Queries, _ pgx.Tx) error {
		var err error
		defs, err = customfield.Defs(context.Background(), q, c.owner, customfield.EntityDeal)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(defs) != 2 || !defs[1].Archived || defs[1].BusinessLine == nil || len(defs[0].Options) != 2 {
		t.Fatalf("defs %+v", defs)
	}
	rec := customfield.Record{EntityType: customfield.EntityDeal, BusinessLine: &line}
	got, err := customfield.Validate(context.Background(), defs, rec, map[string]json.RawMessage{"tier": json.RawMessage(`"gold"`)}, customfield.ModeCreate, nil)
	if err != nil || got["tier"] != "gold" {
		t.Errorf("valid values: %v %v", got, err)
	}
	_, err = customfield.Validate(context.Background(), defs, rec, map[string]json.RawMessage{"old": json.RawMessage(`"x"`)}, customfield.ModeCreate, nil)
	if r := reasons(t, err); r["old"] == "" || r["tier"] == "" {
		t.Errorf("reasons %v", r)
	}
}

// Fields keep their ids and order when read back: what a client edits is what it reads.
func TestIDsReadBack(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	a := e.create(t, c.owner, &customfield.CreateCustomFieldInput{EntityType: customfield.EntityLead, Key: "source_detail", Label: "Source detail", Type: customfield.TypeURL})
	b := e.create(t, c.owner, &customfield.CreateCustomFieldInput{EntityType: customfield.EntityLead, Key: "referrer", Label: "Referrer", Type: customfield.TypePersonRef})
	if got := ids(e.list(t, c.member, customfield.Filter{EntityType: customfield.EntityLead})); !slices.Equal(got, []uuid.UUID{a.ID, b.ID}) {
		t.Errorf("ids %v", got)
	}
}

// Archive and update lock in custom_field.reorder's order (the line, the entity type's lock, the
// fields), so neither deadlocks against a reorder running at the same moment (Postgres would abort one
// with 40P01). The reorder is held open between its locks and its update while the other command
// starts, which is when the old order (the field first) closed the cycle.
func TestFieldCommandsDoNotDeadlockWithReorder(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	line := e.newLine(t, c.owner, "Consulting")
	text := func(key string, line *uuid.UUID) customfield.CustomField {
		return e.create(t, c.owner, &customfield.CreateCustomFieldInput{EntityType: customfield.EntityDeal, BusinessLineID: line, Key: key, Label: key, Type: customfield.TypeText})
	}
	ws1, ws2 := text("ws_one", nil), text("ws_two", nil)
	l1, l2, l3 := text("line_one", &line), text("line_two", &line), text("line_three", &line)
	label := "Renamed"

	for _, tc := range []struct {
		name  string
		line  *uuid.UUID
		order []uuid.UUID // the reorder's ids: the scope's fields in use
		cmd   string
		in    any
	}{
		{"archive a workspace field", nil, []uuid.UUID{ws2.ID, ws1.ID}, "custom_field.archive", customfield.ArchiveCustomFieldInput{CustomFieldID: ws1.ID}},
		{"update a line field", &line, []uuid.UUID{l3.ID, l2.ID, l1.ID}, "custom_field.update", customfield.UpdateCustomFieldInput{CustomFieldID: l1.ID, Label: &label}},
		{"archive a line field", &line, []uuid.UUID{l1.ID, l3.ID, l2.ID}, "custom_field.archive", customfield.ArchiveCustomFieldInput{CustomFieldID: l2.ID}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			done := make(chan error, 1)
			err := e.store.WithTenant(ctx, c.ws, func(q *db.Queries, _ pgx.Tx) error {
				// The reorder's locks, in its order.
				if tc.line != nil {
					if _, err := q.LockBusinessLine(ctx, db.LockBusinessLineParams{WorkspaceID: c.ws, ID: *tc.line}); err != nil {
						return err
					}
				}
				if err := q.LockCustomFields(ctx, db.LockCustomFieldsParams{WorkspaceID: c.ws, EntityType: string(customfield.EntityDeal)}); err != nil {
					return err
				}
				go func() {
					_, err := e.layer.Run(ctx, c.admin, tc.cmd, tc.in, command.Options{})
					done <- err
				}()
				e.waitForLockWait(ctx, t, c.ws, done)
				// The reorder's update, while the other command waits.
				return q.ReorderCustomFields(ctx, db.ReorderCustomFieldsParams{
					WorkspaceID: c.ws, EntityType: string(customfield.EntityDeal), BusinessLineID: tc.line, Ids: tc.order,
				})
			})
			if err != nil {
				t.Fatalf("reorder: %v", err)
			}
			if err := <-done; err != nil {
				t.Fatalf("%s: %v", tc.cmd, err)
			}
		})
	}
}

// waitForLockWait returns once a session of the test's database waits for a lock, or fails the test
// when the command running in the background ends (or 10 seconds pass) first.
func (e env) waitForLockWait(ctx context.Context, t *testing.T, ws uuid.UUID, done chan error) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-done:
			done <- err
			t.Fatalf("the command did not wait for the reorder's locks: %v", err)
		default:
		}
		var waiting int
		err := e.store.WithTenant(ctx, ws, func(_ *db.Queries, tx pgx.Tx) error {
			return tx.QueryRow(ctx,
				"SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'").Scan(&waiting)
		})
		if err != nil {
			t.Fatal(err)
		}
		if waiting > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the command never waited for the reorder's locks")
}

// A member writes only the fields of the lines they may see: a key of a hidden line's field is refused
// exactly as a key no field has, so the refusal tells nothing of the hidden line (docs/SPEC.md R-2.6).
func TestDefsHideTheFieldsOfHiddenLines(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	seen, hidden := e.newLine(t, c.owner, "Consulting"), e.newLine(t, c.owner, "Product")
	e.create(t, c.owner, &customfield.CreateCustomFieldInput{EntityType: customfield.EntityDeal, BusinessLineID: &hidden, Key: "secret", Label: "Secret", Type: customfield.TypeText})
	e.create(t, c.owner, &customfield.CreateCustomFieldInput{EntityType: customfield.EntityDeal, BusinessLineID: &seen, Key: "scope", Label: "Scope", Type: customfield.TypeText})
	member := actor(c.ws, command.RoleMember)
	member.Lines = command.OnlyLines(seen)

	defsOf := func(a *command.Actor) []customfield.Def {
		var defs []customfield.Def
		err := e.store.WithTenant(context.Background(), c.ws, func(q *db.Queries, _ pgx.Tx) error {
			var err error
			defs, err = customfield.Defs(context.Background(), q, a, customfield.EntityDeal)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return defs
	}
	if n := len(defsOf(c.owner)); n != 2 {
		t.Fatalf("the owner's defs: %d, want both lines' fields", n)
	}
	defs := defsOf(member)
	if len(defs) != 1 || defs[0].Key != "scope" {
		t.Fatalf("the member's defs %+v, want only the seen line's field", defs)
	}
	rec := customfield.Record{EntityType: customfield.EntityDeal, BusinessLine: &seen}
	_, err := customfield.Validate(context.Background(), defs, rec, map[string]json.RawMessage{"secret": json.RawMessage(`"x"`), "nothing": json.RawMessage(`"x"`)}, customfield.ModeUpdate, nil)
	r := reasons(t, err)
	if r["secret"] == "" || r["secret"] != r["nothing"] {
		t.Errorf("a hidden line's key is refused as %q, an unknown key as %q: want the same refusal", r["secret"], r["nothing"])
	}
	if _, err := customfield.Defs(context.Background(), nil, nil, customfield.EntityDeal); err == nil {
		t.Error("Defs without an actor: no error")
	}
}
