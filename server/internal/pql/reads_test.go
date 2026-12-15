package pql_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/ingest"
	"github.com/chaordic-io/crm/server/internal/pql"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// stored is a signal to insert for a person.
type stored struct {
	typ   string
	at    time.Time
	props string
}

// insertSignals stores the signals for the person of the lead, as ingest.record would (the test needs
// many of them, quickly).
func (e *env) insertSignals(t *testing.T, tn *tenant, rec ingest.RecordOutput, signals []stored) {
	t.Helper()
	err := e.store.WithTenant(t.Context(), tn.ws, func(_ *db.Queries, tx pgx.Tx) error {
		for _, s := range signals {
			_, err := tx.Exec(t.Context(), `INSERT INTO signals (workspace_id, id, product_id, person_id, lead_id, type, external_event_id, properties, occurred_at, ingest_key_id)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8::jsonb, $9, $10)`,
				tn.ws, uuid.Must(uuid.NewV7()), tn.product, rec.PersonID, rec.LeadID, s.typ, uuid.NewString(), s.props, s.at, tn.key)
			if err != nil {
				return fmt.Errorf("insert a signal: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// allSignals is every signal of the person for the product, as Evaluate would read them unreduced.
func (e *env) allSignals(t *testing.T, tn *tenant, person uuid.UUID) []pql.Signal {
	t.Helper()
	var out []pql.Signal
	err := e.store.WithTenant(t.Context(), tn.ws, func(_ *db.Queries, tx pgx.Tx) error {
		rows, err := tx.Query(t.Context(), "SELECT type, occurred_at, properties FROM signals WHERE workspace_id = $1 AND product_id = $2 AND person_id = $3", tn.ws, tn.product, person)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var s pql.Signal
			if err := rows.Scan(&s.Type, &s.OccurredAt, &s.Properties); err != nil {
				return err
			}
			out = append(out, s)
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// read is what signalsOf reads for the person at now.
func (e *env) read(t *testing.T, tn *tenant, rules []pql.PQLRule, person uuid.UUID, at time.Time) []pql.Signal {
	t.Helper()
	var out map[uuid.UUID][]pql.Signal
	err := e.store.WithTenant(t.Context(), tn.ws, func(q *db.Queries, _ pgx.Tx) error {
		var err error
		out, err = pql.SignalsOf(t.Context(), q, tn.ws, tn.product, rules, []uuid.UUID{person}, at)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out[person]
}

var genProps = rapid.SampledFrom([]string{
	`{}`, `{"seats":3}`, `{"seats":-1}`, `{"seats":2.9999999999999999}`, `{"seats":1e1}`, `{"seats":"5"}`, `{"seats":null}`,
	`{"seats":true}`, `{"seats":{"n":9}}`, `{"projects":4,"seats":0}`, `{"projects":0.5}`, `{"projects":6,"seats":7}`, `{"other":8}`,
})

// The signals signalsOf reads are enough: Evaluate over them says what it says over all of the
// person's signals, for any rules, at a time with more precision than the database keeps, with signals
// on the edges of the windows and dated ahead of now (docs/SPEC.md R-3.10.9).
func TestSignalsReadAreEnough(t *testing.T) {
	e := newEnv(t)
	tn := e.newTenant(t)
	at := time.Now().UTC().Truncate(time.Microsecond).Add(789 * time.Nanosecond) // the database keeps microseconds
	n := 0
	rapid.Check(t, func(rt *rapid.T) {
		n++
		rules := genRules(true).Draw(rt, "rules")
		var signals []stored
		for range rapid.IntRange(0, 25).Draw(rt, "signals") {
			var when time.Time
			switch rapid.IntRange(0, 2).Draw(rt, "when") {
			case 0: // on a window's edge, a microsecond either side
				edge := at.Add(-time.Duration(rapid.IntRange(1, 30).Draw(rt, "days")) * 24 * time.Hour).Truncate(time.Microsecond)
				when = edge.Add(time.Duration(rapid.IntRange(-1, 1).Draw(rt, "µs")) * time.Microsecond)
			case 1: // ahead of now
				when = at.Add(time.Duration(rapid.IntRange(1, 48*60).Draw(rt, "minutes ahead")) * time.Minute)
			default:
				when = at.Add(-time.Duration(rapid.IntRange(0, 40*24*60).Draw(rt, "minutes ago")) * time.Minute)
			}
			signals = append(signals, stored{typ: genType.Draw(rt, "type"), at: when, props: genProps.Draw(rt, "props")})
		}
		rec := e.record(t, tn, fmt.Sprint("e", n), "signup", fmt.Sprint("user", n), "", at.Add(-time.Duration(n)*time.Hour))
		e.insertSignals(t, tn, rec, signals)
		all := e.allSignals(t, tn, rec.PersonID)
		read := e.read(t, tn, rules, rec.PersonID, at)
		if want, got := pql.Evaluate(rules, all, at), pql.Evaluate(rules, read, at); !got.Equal(want) {
			rt.Fatalf("over the signals read %v %v, over all %v %v (read %d of %d)", got.RuleIDs, got.Score, want.RuleIDs, want.Score, len(read), len(all))
		}
	})
}

// However long a person's history, an evaluation reads only what its conditions need: one signal for
// an event condition, the count of the newest in a count condition's window, the highest value for a
// property condition (and of that signal only the property).
func TestSignalsReadAreBounded(t *testing.T) {
	e := newEnv(t)
	tn := e.newTenant(t)
	at := time.Now()
	rec := e.record(t, tn, "e0", ingest.TypeSignup, "ada", "", at.Add(-400*24*time.Hour))
	history := make([]stored, 0, 300)
	for i := range 300 {
		history = append(history, stored{typ: ingest.TypeUsage, at: at.Add(-time.Duration(i) * time.Hour), props: fmt.Sprintf(`{"seats":%d,"note":"session %d"}`, i%17, i)})
	}
	e.insertSignals(t, tn, rec, history)
	rules := []pql.PQLRule{
		rule(10, event(ingest.TypeUsage), event(ingest.TypeSignup)),
		rule(20, countAtLeast(ingest.TypeUsage, 5, 7)),
		rule(30, atLeast(ingest.TypeUsage, "seats", "16")),
	}
	read := e.read(t, tn, rules, rec.PersonID, at)
	// signup 1; usage: the newest (also the event's), 4 more of the count's, and the highest seats.
	if len(read) > 1+5+1 {
		t.Errorf("read %d signals of %d", len(read), len(history)+1)
	}
	for _, s := range read {
		if string(s.Properties) != "" && string(s.Properties) != `{"seats": 16}` {
			t.Errorf("read the properties %s", s.Properties)
		}
	}
	if res := pql.Evaluate(rules, read, at); len(res.RuleIDs) != 3 {
		t.Errorf("matched %v", res.RuleIDs)
	}
}

// A signal the database dates on the microsecond its window starts at, while now has more precision,
// is outside the window (Evaluate's), and never takes the place of one inside it.
func TestSignalsReadAtTheWindowsEdge(t *testing.T) {
	e := newEnv(t)
	tn := e.newTenant(t)
	at := time.Now().UTC().Truncate(time.Microsecond).Add(500 * time.Nanosecond)
	edge := at.Add(-24 * time.Hour).Truncate(time.Microsecond)
	rec := e.record(t, tn, "e0", ingest.TypeSignup, "ada", "", at.Add(-48*time.Hour))
	e.insertSignals(t, tn, rec, []stored{
		{typ: ingest.TypeUsage, at: edge, props: `{}`},
		{typ: ingest.TypeUsage, at: edge.Add(time.Hour), props: `{}`},
		{typ: ingest.TypeUsage, at: at.Add(-time.Hour), props: `{}`},
	})
	rules := []pql.PQLRule{rule(10, countAtLeast(ingest.TypeUsage, 2, 1))}
	if !pql.Evaluate(rules, e.read(t, tn, rules, rec.PersonID, at), at).Matched() {
		t.Error("the two signals inside the window did not match")
	}
	rules = []pql.PQLRule{rule(10, countAtLeast(ingest.TypeUsage, 3, 1))}
	if pql.Evaluate(rules, e.read(t, tn, rules, rec.PersonID, at), at).Matched() {
		t.Error("the signal on the edge was counted")
	}
}
