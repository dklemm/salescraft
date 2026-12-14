package workspace_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// Records tagged with a business line stand in for deals, leads and relationships (the CRM core adds
// them): test_records is a tenant table of this test's own, read and written the way line-scoped
// records will be: listed through workspace.ScopeOf, changed through workspace.Visible, created
// through the command layer's line check.
const testRecordsDDL = `
CREATE TABLE test_records (
    workspace_id     uuid   NOT NULL REFERENCES workspaces (id),
    id               uuid   NOT NULL,
    business_line_id uuid   NOT NULL,
    text             text   NOT NULL,
    PRIMARY KEY (workspace_id, id),
    FOREIGN KEY (workspace_id, business_line_id) REFERENCES business_lines (workspace_id, id)
);
CALL app_enable_tenant_rls('test_records');
GRANT SELECT, INSERT, UPDATE ON test_records TO crm_app;`

var errRecordNotFound = command.NotFound("record_not_found", "no such record")

type recordInput struct {
	BusinessLine uuid.UUID `json:"businessLine"`
	Text         string    `json:"text"`
}

func (in recordInput) BusinessLines() []uuid.UUID { return []uuid.UUID{in.BusinessLine} }

type recordOutput struct {
	ID uuid.UUID `json:"id"`
}

var createRecord = command.Define(command.Info{Name: "test.create_record", Permission: command.PermData, Summary: "Create a record"},
	func(ctx context.Context, tx command.Tx, actor *command.Actor, in recordInput) (recordOutput, []command.EntityRef, error) {
		id := uuid.Must(uuid.NewV7())
		_, err := tx.SQL.Exec(ctx, "INSERT INTO test_records (workspace_id, id, business_line_id, text) VALUES ($1, $2, $3, $4)",
			actor.Workspace, id, in.BusinessLine, in.Text)
		return recordOutput{ID: id}, []command.EntityRef{{Type: "record", ID: id}}, err
	})

type updateInput struct {
	ID   uuid.UUID `json:"id"`
	Text string    `json:"text"`
}

var updateRecord = command.Define(command.Info{Name: "test.update_record", Permission: command.PermData, Summary: "Change a record"},
	func(ctx context.Context, tx command.Tx, actor *command.Actor, in updateInput) (recordOutput, []command.EntityRef, error) {
		var line uuid.UUID
		err := tx.SQL.QueryRow(ctx, "SELECT business_line_id FROM test_records WHERE workspace_id = $1 AND id = $2 FOR UPDATE",
			actor.Workspace, in.ID).Scan(&line)
		if errors.Is(err, pgx.ErrNoRows) {
			return recordOutput{}, nil, errRecordNotFound
		}
		if err != nil {
			return recordOutput{}, nil, err
		}
		if err = workspace.Visible(actor, line, errRecordNotFound); err != nil {
			return recordOutput{}, nil, err
		}
		_, err = tx.SQL.Exec(ctx, "UPDATE test_records SET text = $1 WHERE workspace_id = $2 AND id = $3", in.Text, actor.Workspace, in.ID)
		return recordOutput{ID: in.ID}, []command.EntityRef{{Type: "record", ID: in.ID}}, err
	})

type record struct {
	id, line uuid.UUID
	text     string
}

// visibleRecords lists the records the actor may see, filtering in SQL by its scope.
func (e env) visibleRecords(t fataler, actor *command.Actor) map[uuid.UUID]record {
	t.Helper()
	scope := workspace.ScopeOf(actor)
	got := map[uuid.UUID]record{}
	err := e.store.WithTenant(context.Background(), actor.Workspace, func(_ *db.Queries, tx pgx.Tx) error {
		rows, err := tx.Query(context.Background(),
			"SELECT id, business_line_id, text FROM test_records WHERE workspace_id = $1 AND ($2 OR business_line_id = ANY ($3))",
			actor.Workspace, scope.All, scope.Lines)
		if err != nil {
			return err
		}
		recs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (record, error) {
			var r record
			return r, row.Scan(&r.id, &r.line, &r.text)
		})
		for _, r := range recs {
			got[r.id] = r
		}
		return err
	})
	if err != nil {
		t.Fatalf("list records: %v", err)
	}
	return got
}

// allRecords lists every record of the workspace.
func (e env) allRecords(t fataler, owner *command.Actor) map[uuid.UUID]record {
	t.Helper()
	return e.visibleRecords(t, owner) // the owner sees every line
}

// R-2.6: a member restricted to some business lines never sees or changes a record of another line,
// and never creates one there; members with all lines (and owners and admins) see every line,
// including lines created after they joined.
func TestLineAccessProperty(t *testing.T) {
	e := newEnv(t, createRecord, updateRecord)
	if _, err := e.db.Owner.Exec(t.Context(), testRecordsDDL); err != nil {
		t.Fatalf("create test_records: %v", err)
	}
	rapid.Check(t, func(rt *rapid.T) {
		created, owner := e.newWorkspace(rt)
		ws := created.Workspace.ID
		lines := make([]uuid.UUID, rapid.IntRange(1, 4).Draw(rt, "lines"))
		for i := range lines {
			lines[i] = e.newLine(rt, owner, fmt.Sprintf("Line %d", i))
		}

		// Members with random roles and access, set through membership.change_access.
		type joined struct {
			m      member
			role   command.Role
			all    bool
			chosen []uuid.UUID
		}
		people := make([]joined, rapid.IntRange(1, 5).Draw(rt, "members"))
		for i := range people {
			p := &people[i]
			p.role = rapid.SampledFrom([]command.Role{command.RoleMember, command.RoleMember, command.RoleAdmin, command.RoleOwner}).Draw(rt, "role")
			p.m = e.addMember(rt, ws, p.role, nil)
			p.all = p.role != command.RoleMember || rapid.Bool().Draw(rt, "all lines")
			if !p.all {
				p.chosen = rapid.SliceOfNDistinct(rapid.SampledFrom(lines), 1, len(lines), func(l uuid.UUID) uuid.UUID { return l }).Draw(rt, "chosen")
				mustRun[workspace.Membership](rt, e, owner, "membership.change_access",
					workspace.ChangeAccessInput{MembershipID: p.m.membership, Lines: p.chosen})
			}
		}

		// A line created after everyone joined.
		later := e.newLine(rt, owner, "Later")
		lines = append(lines, later)
		for _, line := range lines {
			for range rapid.IntRange(0, 3).Draw(rt, "records per line") {
				mustRun[recordOutput](rt, e, owner, "test.create_record", recordInput{BusinessLine: line, Text: "original"})
			}
		}
		all := e.allRecords(rt, owner)

		for i := range people {
			p := &people[i]
			actor := e.actorFor(rt, ws, p.m.user) // as now stored, as each request reads it
			if rapid.Bool().Draw(rt, "as agent") && p.role == command.RoleMember {
				actor = asAgent(actor)
			}
			allowed := func(line uuid.UUID) bool { return p.all || slices.Contains(p.chosen, line) }

			seen := e.visibleRecords(rt, actor)
			for id, r := range all {
				if _, ok := seen[id]; ok != allowed(r.line) {
					rt.Fatalf("%s (all lines %v, chosen %v) sees record of line %s: %v", p.role, p.all, p.chosen, r.line, ok)
				}
			}
			visibleLines, err := e.reader.BusinessLines(context.Background(), actor, false)
			if err != nil {
				rt.Fatal(err)
			}
			for _, l := range lines {
				if slices.ContainsFunc(visibleLines, func(b workspace.BusinessLine) bool { return b.ID == l }) != allowed(l) {
					rt.Fatalf("BusinessLines for %s (chosen %v) wrong about %s", p.role, p.chosen, l)
				}
			}

			mark := "changed by " + p.m.user.String()
			before := e.allRecords(rt, owner)
			for id, r := range all {
				_, err := e.run(actor, "test.update_record", updateInput{ID: id, Text: mark})
				if allowed(r.line) != (err == nil) {
					rt.Fatalf("%s updating a record of line %s (allowed %v): %v", p.role, r.line, allowed(r.line), err)
				}
				if err != nil {
					wantError(rt, err, errRecordNotFound)
				}
			}
			after := e.allRecords(rt, owner)
			for id, r := range all {
				if want := map[bool]string{true: mark, false: before[id].text}[allowed(r.line)]; after[id].text != want {
					rt.Fatalf("record of line %s (allowed %v) reads %q after %s's updates, want %q", r.line, allowed(r.line), after[id].text, p.role, want)
				}
			}
			for _, l := range lines {
				_, err := e.run(actor, "test.create_record", recordInput{BusinessLine: l, Text: "new"})
				if allowed(l) != (err == nil) {
					rt.Fatalf("%s creating a record in line %s (allowed %v): %v", p.role, l, allowed(l), err)
				}
				if err != nil {
					wantError(rt, err, command.ErrLineForbidden)
				}
			}
		}
	})
}
