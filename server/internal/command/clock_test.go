package command_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/testutil"
)

// The layer's clock (docs/SPEC.md §3.12, "Dated runs"): a run of crmd itself (actor system) on a layer
// with a clock is dated at the clock's time: its event, the timestamps the database set in its
// transaction, the output's copies of them and Tx.Now. Runs of people and agents never are.

// datedDDL: test_dated, a tenant table the app role may update, with a timestamp set by a default and
// one set by an update; test_dated_log, an append-only one (insert and read only) with a timestamp the
// handler leaves to its default and one it writes with Tx.DatedAt.
const datedDDL = `
CREATE TABLE test_dated (
    workspace_id uuid NOT NULL REFERENCES workspaces (id),
    id           uuid PRIMARY KEY,
    created_at   timestamptz NOT NULL DEFAULT now(),
    edited_at    timestamptz,
    due_at       timestamptz
);
CALL app_enable_tenant_rls('test_dated');
GRANT SELECT, INSERT, UPDATE ON test_dated TO crm_app;
CREATE TABLE test_dated_log (
    workspace_id uuid NOT NULL REFERENCES workspaces (id),
    id           uuid PRIMARY KEY,
    logged_at    timestamptz NOT NULL DEFAULT now(),
    dated_at     timestamptz NOT NULL DEFAULT now()
);
CALL app_enable_tenant_rls('test_dated_log');
GRANT SELECT, INSERT ON test_dated_log TO crm_app;`

type datedInput struct {
	ID uuid.UUID `json:"id"`
	// DueAt is a time the caller gives, kept as it is whatever the clock.
	DueAt time.Time `json:"dueAt"`
}

type datedOutput struct {
	ID        uuid.UUID `json:"id"`
	CreatedAt time.Time `json:"createdAt"`
	EditedAt  time.Time `json:"editedAt,omitzero"`
	DueAt     time.Time `json:"dueAt"`
	// HandlerNow is the handler's Tx.Now.
	HandlerNow time.Time `json:"handlerNow"`
	// HandlerDated is the handler's Tx.DatedAt.
	HandlerDated *time.Time `json:"handlerDated,omitempty"`
	// Big checks that numbers survive the output's dating as they are.
	Big int64 `json:"big"`
}

// createDated inserts a test_dated row (created_at by its default) and a test_dated_log row, and
// answers the row as the database returned it.
var createDated = command.Define(command.Info{Name: "test.create_dated", Permission: command.PermData, Summary: "Create a dated row"},
	func(ctx context.Context, tx command.Tx, _ *command.Actor, in datedInput) (datedOutput, []command.EntityRef, error) {
		out := datedOutput{ID: in.ID, HandlerNow: tx.Now(), HandlerDated: tx.DatedAt(), Big: 1<<62 + 1}
		err := tx.SQL.QueryRow(ctx, "INSERT INTO test_dated (workspace_id, id, due_at) VALUES (app_current_workspace(), $1, $2) RETURNING created_at, due_at",
			in.ID, in.DueAt).Scan(&out.CreatedAt, &out.DueAt)
		if err != nil {
			return datedOutput{}, nil, err
		}
		if _, err := tx.SQL.Exec(ctx, "INSERT INTO test_dated_log (workspace_id, id, dated_at) VALUES (app_current_workspace(), $1, coalesce($2, now()))",
			in.ID, tx.DatedAt()); err != nil {
			return datedOutput{}, nil, err
		}
		return out, []command.EntityRef{{Type: "dated", ID: in.ID}}, nil
	})

// editDated sets the row's edited_at to now().
var editDated = command.Define(command.Info{Name: "test.edit_dated", Permission: command.PermData, Summary: "Edit a dated row"},
	func(ctx context.Context, tx command.Tx, _ *command.Actor, in datedInput) (datedOutput, []command.EntityRef, error) {
		out := datedOutput{ID: in.ID, HandlerNow: tx.Now()}
		err := tx.SQL.QueryRow(ctx, "UPDATE test_dated SET edited_at = now() WHERE id = $1 RETURNING created_at, edited_at, due_at", in.ID).
			Scan(&out.CreatedAt, &out.EditedAt, &out.DueAt)
		if err != nil {
			return datedOutput{}, nil, err
		}
		return out, []command.EntityRef{{Type: "dated", ID: in.ID}}, nil
	})

// datedEnv is a database with the dated tables, and a store on it as the app role.
type datedEnv struct {
	store *store.Store
	ws    uuid.UUID
}

func newDatedEnv(t *testing.T) datedEnv {
	t.Helper()
	d := testutil.NewDB(t)
	if _, err := d.Owner.Exec(t.Context(), datedDDL); err != nil {
		t.Fatalf("create the dated tables: %v", err)
	}
	st := store.New(d.App)
	return datedEnv{store: st, ws: testutil.NewWorkspace(t, st)}
}

func (e datedEnv) layer(opts ...command.LayerOption) *command.Layer {
	return command.NewLayer(e.store, command.MustRegistry(createDated, editDated), opts...)
}

// row is a test_dated row, its log row's time and the event of the last command on it.
type datedRow struct {
	createdAt, loggedAt, datedAt time.Time
	editedAt, dueAt              *time.Time
}

func (e datedEnv) row(t *testing.T, id uuid.UUID) datedRow {
	t.Helper()
	var r datedRow
	err := e.store.WithTenant(t.Context(), e.ws, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), `SELECT d.created_at, l.logged_at, l.dated_at, d.edited_at, d.due_at
			FROM test_dated d JOIN test_dated_log l ON l.id = d.id WHERE d.id = $1`, id).
			Scan(&r.createdAt, &r.loggedAt, &r.datedAt, &r.editedAt, &r.dueAt)
	})
	if err != nil {
		t.Fatalf("read the row: %v", err)
	}
	return r
}

func (e datedEnv) occurredAt(t *testing.T, event uuid.UUID) time.Time {
	t.Helper()
	var at time.Time
	err := e.store.WithTenant(t.Context(), e.ws, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), "SELECT occurred_at FROM events WHERE id = $1", event).Scan(&at)
	})
	if err != nil {
		t.Fatalf("read the event: %v", err)
	}
	return at
}

// recent reports whether t is the real time of a run that just happened.
func recent(t time.Time) bool { return time.Since(t).Abs() < time.Minute }

func TestSystemRunIsDatedByTheClock(t *testing.T) {
	e := newDatedEnv(t)
	at := time.Date(2026, 8, 17, 9, 30, 15, 123456789, time.UTC)
	layer := e.layer(command.WithDatedClock(func() time.Time { return at }))
	system := &command.Actor{Kind: command.ActorSystem, Workspace: e.ws}
	want := at.Truncate(time.Microsecond) // what a timestamptz keeps
	due := time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)

	id := uuid.Must(uuid.NewV7())
	res, err := layer.Run(t.Context(), system, "test.create_dated", datedInput{ID: id, DueAt: due}, command.Options{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	out, ok := res.Output.(datedOutput)
	if !ok {
		t.Fatalf("output %T", res.Output)
	}
	if !out.CreatedAt.Equal(want) || !out.HandlerNow.Equal(want) || out.HandlerDated == nil || !out.HandlerDated.Equal(want) ||
		!out.DueAt.Equal(due) || out.Big != 1<<62+1 {
		t.Errorf("output = %+v; want createdAt and handlerNow %v, dueAt %v", out, want, due)
	}
	r := e.row(t, id)
	if !r.createdAt.Equal(want) || !r.dueAt.Equal(due) {
		t.Errorf("row created %v due %v; want %v and %v", r.createdAt, *r.dueAt, want, due)
	}
	// The append-only table keeps what the handler wrote: the app role may not move it. A time the
	// handler writes with Tx.DatedAt is the run's (crm-core/14: deal_stage_changes.changed_at).
	if !recent(r.loggedAt) || !r.datedAt.Equal(want) {
		t.Errorf("the append-only row was logged at %v, dated %v; want the real time and %v", r.loggedAt, r.datedAt, want)
	}
	if got := e.occurredAt(t, res.EventID); !got.Equal(want) {
		t.Errorf("event occurred at %v, want %v", got, want)
	}
	var ev struct {
		CreatedAt time.Time `json:"createdAt"`
		Big       int64     `json:"big"`
	}
	for _, evt := range eventsOf(t, e) {
		if evt.ID == res.EventID {
			if uerr := json.Unmarshal(evt.Result, &ev); uerr != nil {
				t.Fatal(uerr)
			}
		}
	}
	if !ev.CreatedAt.Equal(want) || ev.Big != 1<<62+1 {
		t.Errorf("the event's result says created %v, big %d; want %v", ev.CreatedAt, ev.Big, want)
	}

	// A later dated run moves only what its own transaction wrote.
	later := want.Add(36 * time.Hour)
	layer = e.layer(command.WithDatedClock(func() time.Time { return later }))
	res, err = layer.Run(t.Context(), system, "test.edit_dated", datedInput{ID: id}, command.Options{})
	if err != nil {
		t.Fatalf("edit: %v", err)
	}
	out, _ = res.Output.(datedOutput)
	r = e.row(t, id)
	if !r.createdAt.Equal(want) || r.editedAt == nil || !r.editedAt.Equal(later) || !out.EditedAt.Equal(later) || !out.CreatedAt.Equal(want) {
		t.Errorf("after the edit: row created %v edited %v, output %+v; want created %v, edited %v", r.createdAt, r.editedAt, out, want, later)
	}
	if got := e.occurredAt(t, res.EventID); !got.Equal(later) {
		t.Errorf("edit event occurred at %v, want %v", got, later)
	}
}

func eventsOf(t *testing.T, e datedEnv) []db.Event {
	t.Helper()
	return (env{store: e.store}).events(t, e.ws)
}

// Only crmd's operator may set the clock: a person's or an agent's run on a layer with a clock is
// dated by the real time, and so is crmd's own run on a layer without one, or on a layer whose clock
// only expires idempotency keys (WithClock, as auth's production layer is built).
func TestOnlySystemRunsOnAClockedLayerAreDated(t *testing.T) {
	e := newDatedEnv(t)
	past := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	clocked := e.layer(command.WithDatedClock(func() time.Time { return past }))
	for _, c := range []struct {
		name  string
		layer *command.Layer
		actor *command.Actor
	}{
		{"a person on a clocked layer", clocked, user(e.ws, command.RoleOwner)},
		{"an agent on a clocked layer", clocked, agent(e.ws, command.RoleMember)},
		{"crmd itself without a clock", e.layer(), &command.Actor{Kind: command.ActorSystem, Workspace: e.ws}},
		{"crmd itself on a layer with an idempotency clock only", e.layer(command.WithClock(func() time.Time { return past })), &command.Actor{Kind: command.ActorSystem, Workspace: e.ws}},
	} {
		t.Run(c.name, func(t *testing.T) {
			id := uuid.Must(uuid.NewV7())
			res, err := c.layer.Run(t.Context(), c.actor, "test.create_dated", datedInput{ID: id, DueAt: past}, command.Options{})
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			out, _ := res.Output.(datedOutput)
			r := e.row(t, id)
			if !recent(r.createdAt) || !recent(r.datedAt) || !recent(out.CreatedAt) || !recent(out.HandlerNow) || out.HandlerDated != nil ||
				!recent(e.occurredAt(t, res.EventID)) {
				t.Errorf("row created %v (log dated %v), output %+v, event at %v: want the real time", r.createdAt, r.datedAt, out, e.occurredAt(t, res.EventID))
			}
			// Undated, the event and the database's own timestamps are the transaction's start.
			if got := e.occurredAt(t, res.EventID); !got.Equal(r.createdAt) || !r.datedAt.Equal(r.createdAt) {
				t.Errorf("event at %v, log dated %v, row created %v: want one time, the transaction's", got, r.datedAt, r.createdAt)
			}
		})
	}
}

// A dated run whose handler fails writes nothing, and a later run reads the columns afresh in its own
// transaction (the catalogue is read once per layer, inside the first dated run).
func TestDatedRunThatFailsWritesNothing(t *testing.T) {
	e := newDatedEnv(t)
	at := time.Date(2026, 9, 1, 8, 0, 0, 0, time.UTC)
	layer := e.layer(command.WithDatedClock(func() time.Time { return at }))
	system := &command.Actor{Kind: command.ActorSystem, Workspace: e.ws}
	// Editing a row that does not exist fails in the handler.
	if _, err := layer.Run(t.Context(), system, "test.edit_dated", datedInput{ID: uuid.Must(uuid.NewV7())}, command.Options{}); err == nil {
		t.Fatal("editing a missing row succeeded")
	}
	if n := len(eventsOf(t, e)); n != 0 {
		t.Errorf("%d events after a failed run", n)
	}
	id := uuid.Must(uuid.NewV7())
	if _, err := layer.Run(t.Context(), system, "test.create_dated", datedInput{ID: id, DueAt: at}, command.Options{}); err != nil {
		t.Fatalf("run: %v", err)
	}
	if r := e.row(t, id); !r.createdAt.Equal(at) {
		t.Errorf("created at %v, want %v", r.createdAt, at)
	}
}

// Property: dating a JSON document replaces exactly the strings that are the transaction's start (in
// whatever offset they are written), keeps every other value as written, and reports whether it
// replaced any.
func TestRedateJSONProperty(t *testing.T) {
	from := time.Date(2026, 12, 15, 10, 11, 12, 345678000, time.UTC)
	to := time.Date(2026, 9, 1, 8, 0, 0, 1000, time.UTC)
	zones := []*time.Location{time.UTC, time.FixedZone("CET", 3600), time.FixedZone("NST", -(3*3600 + 1800))}
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(0, 8).Draw(t, "n")
		doc := map[string]any{}
		want := map[string]any{}
		replaced := false
		for i := range n {
			key := fmt.Sprintf("k%d", i)
			switch rapid.IntRange(0, 4).Draw(t, "kind") {
			case 0: // the start, in some offset
				z := zones[rapid.IntRange(0, len(zones)-1).Draw(t, "zone")]
				doc[key] = from.In(z).Format(time.RFC3339Nano)
				want[key] = to.In(z).Format(time.RFC3339Nano)
				replaced = true
			case 1: // another time
				other := from.Add(time.Duration(rapid.Int64Range(1, 1e12).Draw(t, "delta")))
				doc[key] = other.Format(time.RFC3339Nano)
				want[key] = doc[key]
			case 2: // a big number
				v := rapid.Int64().Draw(t, "int")
				doc[key], want[key] = json.Number(strconv.FormatInt(v, 10)), json.Number(strconv.FormatInt(v, 10))
			case 3: // a list holding the start
				doc[key] = []any{from.Format(time.RFC3339Nano), "x"}
				want[key] = []any{to.Format(time.RFC3339Nano), "x"}
				replaced = true
			default:
				s := rapid.String().Draw(t, "text")
				doc[key], want[key] = s, s
			}
		}
		in, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		got, changed, err := command.RedateJSON(in, from, to)
		if err != nil {
			t.Fatalf("redate %s: %v", in, err)
		}
		if changed != replaced {
			t.Fatalf("changed = %v, want %v", changed, replaced)
		}
		wantJSON, err := json.Marshal(want)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(normalNumbers(t, got), normalNumbers(t, wantJSON)) {
			t.Fatalf("redate %s\n got %s\nwant %s", in, got, wantJSON)
		}
	})
}

// normalNumbers re-encodes a JSON document with sorted keys, numbers as written.
func normalNumbers(t *rapid.T, doc []byte) []byte {
	var v any
	dec := json.NewDecoder(bytes.NewReader(doc))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("decode %s: %v", doc, err)
	}
	out, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return out
}
