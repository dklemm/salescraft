package command_test

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// touchInput names the records test.touch says it affected: one per line given (nil: a record of no
// line), plus one more record of each line in twice.
type touchInput struct {
	Lines []*uuid.UUID `json:"lines"`
	Twice []uuid.UUID  `json:"twice"`
}

// touch affects nothing but says it affected records of the lines in its input.
var touch = command.Define(command.Info{Name: "test.touch", Permission: command.PermData, Summary: "Touch records"},
	func(_ context.Context, _ command.Tx, _ *command.Actor, in touchInput) (emptyOutput, []command.EntityRef, error) {
		var refs []command.EntityRef
		for _, line := range in.Lines {
			if line == nil {
				refs = append(refs, command.EntityRef{Type: "thing", ID: uuid.Must(uuid.NewV7())})
				continue
			}
			refs = append(refs, command.InLine("thing", uuid.Must(uuid.NewV7()), *line))
		}
		for _, line := range in.Twice {
			refs = append(refs, command.InLine("thing", uuid.Must(uuid.NewV7()), line))
		}
		return emptyOutput{}, refs, nil
	})

// newLines creates n business lines in the workspace.
func (e env) newLines(t *testing.T, ws uuid.UUID, n int) []uuid.UUID {
	t.Helper()
	lines := make([]uuid.UUID, n)
	err := e.store.WithTenant(t.Context(), ws, func(q *db.Queries, _ pgx.Tx) error {
		for i := range lines {
			lines[i] = uuid.Must(uuid.NewV7())
			_, err := q.CreateBusinessLine(t.Context(), db.CreateBusinessLineParams{
				WorkspaceID: ws, ID: lines[i], Name: "Line " + lines[i].String(), Colour: "indigo", DefaultCurrency: "EUR",
			})
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("create lines: %v", err)
	}
	return lines
}

// eventLines returns the business lines recorded for each of the workspace's events, by event.
func (e env) eventLines(t *testing.T, ws uuid.UUID) map[uuid.UUID][]uuid.UUID {
	t.Helper()
	out := map[uuid.UUID][]uuid.UUID{}
	err := e.store.WithTenant(t.Context(), ws, func(_ *db.Queries, tx pgx.Tx) error {
		rows, err := tx.Query(t.Context(), "SELECT event_id, business_line_id FROM event_lines ORDER BY event_id, business_line_id")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var event, line uuid.UUID
			if err := rows.Scan(&event, &line); err != nil {
				return err
			}
			out[event] = append(out[event], line)
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatalf("read event lines: %v", err)
	}
	return out
}

func sortedIDs(ids ...uuid.UUID) []uuid.UUID {
	s := slices.Clone(ids)
	slices.SortFunc(s, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	return s
}

// The layer records the business lines of an event's entities, each once, in the command's
// transaction (docs/SPEC.md §3.12): what a timeline filters by, so a reader never sees an event of a
// line hidden from them. Entities of no line add none.
func TestEventRecordsTheLinesOfItsEntities(t *testing.T) {
	e := newEnv(t)
	layer := command.NewLayer(e.store, command.MustRegistry(touch))
	ws := e.newWorkspace(t)
	lines := e.newLines(t, ws, 3)
	a := user(ws, command.RoleMember)

	res, err := layer.Run(t.Context(), a, "test.touch", touchInput{Lines: []*uuid.UUID{&lines[0], nil, &lines[2]}, Twice: []uuid.UUID{lines[2]}}, command.Options{})
	if err != nil {
		t.Fatal(err)
	}
	none, err := layer.Run(t.Context(), a, "test.touch", touchInput{Lines: []*uuid.UUID{nil}}, command.Options{})
	if err != nil {
		t.Fatal(err)
	}
	got := e.eventLines(t, ws)
	if want := sortedIDs(lines[0], lines[2]); !slices.Equal(got[res.EventID], want) {
		t.Errorf("event lines %v, want %v (each line once)", got[res.EventID], want)
	}
	if len(got[none.EventID]) != 0 || len(got) != 1 {
		t.Errorf("event lines %v: an event of no line recorded lines", got)
	}

	// The event's entities keep their line, as the result does.
	ev := e.events(t, ws)[0]
	var refs []command.EntityRef
	if err := json.Unmarshal(ev.Entities, &refs); err != nil {
		t.Fatal(err)
	}
	if len(refs) != 4 || refs[0].BusinessLine == nil || *refs[0].BusinessLine != lines[0] || refs[1].BusinessLine != nil {
		t.Errorf("event entities %s", ev.Entities)
	}
	if !jsonEqual(t, ev.Entities, res.Entities) {
		t.Errorf("event entities %s, result entities %+v", ev.Entities, res.Entities)
	}
}

// A command that names a line of another workspace (or none at all) fails as a whole: the database
// refuses the event's line, and neither the event nor anything else is written.
func TestEventWithAnotherWorkspacesLineWritesNothing(t *testing.T) {
	e := newEnv(t)
	layer := command.NewLayer(e.store, command.MustRegistry(touch))
	ws, other := e.newWorkspace(t), e.newWorkspace(t)
	theirs := e.newLines(t, other, 1)[0]
	missing := uuid.Must(uuid.NewV7())
	for _, line := range []uuid.UUID{theirs, missing} {
		_, err := layer.Run(t.Context(), user(ws, command.RoleMember), "test.touch", touchInput{Twice: []uuid.UUID{line}}, command.Options{})
		if err == nil {
			t.Fatalf("an event of line %s was written", line)
		}
	}
	if n := e.count(t, ws, "events"); n != 0 {
		t.Errorf("%d events written", n)
	}
	if n := e.count(t, ws, "event_lines"); n != 0 {
		t.Errorf("%d event lines written", n)
	}
}

// A replay under the idempotency key answers the first run's entities, lines included, and records
// no second set of lines.
func TestReplayKeepsTheEntitiesLines(t *testing.T) {
	e := newEnv(t)
	layer := command.NewLayer(e.store, command.MustRegistry(touch))
	ws := e.newWorkspace(t)
	line := e.newLines(t, ws, 1)[0]
	a := user(ws, command.RoleMember)
	in := touchInput{Twice: []uuid.UUID{line}}
	opts := command.Options{IdempotencyKey: "touch-1"}
	first, err := layer.Run(t.Context(), a, "test.touch", in, opts)
	if err != nil {
		t.Fatal(err)
	}
	again, err := layer.Run(t.Context(), a, "test.touch", in, opts)
	if err != nil || !again.Replayed {
		t.Fatalf("replay = %+v, %v", again, err)
	}
	if len(again.Entities) != 1 || again.Entities[0].BusinessLine == nil || *again.Entities[0].BusinessLine != line || again.Entities[0].ID != first.Entities[0].ID {
		t.Errorf("replayed entities %+v, want %+v", again.Entities, first.Entities)
	}
	if n := e.count(t, ws, "event_lines"); n != 1 {
		t.Errorf("%d event lines, want 1", n)
	}
}

func TestInLineAndAddChange(t *testing.T) {
	id, line := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	ref := command.InLine("deal", id, line)
	if ref.Type != "deal" || ref.ID != id || ref.BusinessLine == nil || *ref.BusinessLine != line {
		t.Errorf("InLine = %+v", ref)
	}
	out, err := json.Marshal(command.EntityRef{Type: "lost_reason", ID: id})
	if err != nil || string(out) != `{"type":"lost_reason","id":"`+id.String()+`"}` {
		t.Errorf("a reference of no line encodes as %s, %v", out, err)
	}

	var changes []command.Change
	changes = command.AddChange(changes, "name", "A", "A")
	changes = command.AddChange(changes, "name", "A", "B")
	changes = command.AddChange(changes, "winProbability", 10, 20)
	want := []command.Change{{Field: "name", From: "A", To: "B"}, {Field: "winProbability", From: 10, To: 20}}
	if !slices.Equal(changes, want) {
		t.Errorf("changes %+v, want %+v", changes, want)
	}
}
