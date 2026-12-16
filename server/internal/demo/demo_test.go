package demo_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/activity"
	"github.com/chaordic-io/crm/server/internal/app"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/demo"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/testutil"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// The demo's content (docs/SPEC.md §4.6, "Demo data").
var wantCounts = demo.Counts{Lines: 3, Products: 2, CustomFields: 6, Organisations: 40, People: 90, Deals: 50, Won: 9, Lost: 7}

func drawNow(t *rapid.T) time.Time {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	return base.Add(time.Duration(rapid.Int64Range(0, 5*365*24*3600).Draw(t, "seconds")) * time.Second)
}

// The plan is deterministic: the same seed and now give the same plan; another seed another one.
func TestPlanIsDeterministic(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		seed, now := rapid.Int64().Draw(t, "seed"), drawNow(t)
		a, b := demo.New(seed, now), demo.New(seed, now)
		if !reflect.DeepEqual(a, b) {
			t.Fatalf("seed %d gave two plans", seed)
		}
		if other := demo.New(seed+1, now); reflect.DeepEqual(a.Steps, other.Steps) {
			t.Fatalf("seeds %d and %d gave the same plan", seed, seed+1)
		}
	})
}

// Property: for any seed and time, the plan has the demo's content, all fictional and dated in the
// last 120 days in order, and names only records created by an earlier step.
func TestPlanProperty(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		now := drawNow(t)
		p := demo.New(rapid.Int64().Draw(t, "seed"), now)
		c := p.Counts()
		if c.Lines != wantCounts.Lines || c.Products != wantCounts.Products || c.CustomFields != wantCounts.CustomFields ||
			c.Organisations != wantCounts.Organisations || c.People != wantCounts.People || c.Deals != wantCounts.Deals ||
			c.Won != wantCounts.Won || c.Lost != wantCounts.Lost {
			t.Fatalf("counts %+v", c)
		}
		if c.Relationships < c.Organisations || c.Activities < 2*c.Deals || c.Notes < 20 || c.Completed == 0 {
			t.Fatalf("too little history: %+v", c)
		}
		checkOrder(t, &p, now)
		checkFictional(t, &p)
		checkReferences(t, &p)
		checkDue(t, &p, now)
	})
}

// checkOrder: every step is in the last 120 days, before now, in time order.
func checkOrder(t *rapid.T, p *demo.Plan, now time.Time) {
	for i, s := range p.Steps {
		if !s.At.Before(now) || s.At.Before(now.Add(-demo.Span)) {
			t.Fatalf("step %d (%s) at %v, outside the 120 days before %v", i, s.Op.Command(), s.At, now)
		}
		if i > 0 && s.At.Before(p.Steps[i-1].At) {
			t.Fatalf("step %d at %v comes before step %d at %v", i, s.At, i-1, p.Steps[i-1].At)
		}
	}
}

// checkFictional: every address and domain is under .example, each once; phone numbers are from the
// fictional ranges; the countries include DE, AT and CH, a dozen in all.
func checkFictional(t *rapid.T, p *demo.Plan) {
	seen := map[string]bool{}
	countries := map[string]bool{}
	for _, s := range p.Steps {
		var addr string
		switch o := s.Op.(type) {
		case demo.OrganisationOp:
			addr, countries[o.Country] = o.Domain, true
		case demo.PersonOp:
			addr, countries[o.Country] = o.Email, true
			if o.Phone != "" && !strings.HasPrefix(o.Phone, "+44 20 7946 0") && !strings.HasPrefix(o.Phone, "+1 202 555 01") {
				t.Fatalf("phone %q is not from a fictional range", o.Phone)
			}
		default:
			continue
		}
		if !strings.HasSuffix(addr, ".example") || strings.ContainsAny(addr, " ÄÖÜäöüéß") {
			t.Fatalf("%q is not under .example", addr)
		}
		if seen[addr] {
			t.Fatalf("%q is used twice", addr)
		}
		seen[addr] = true
	}
	for _, c := range []string{"DE", "AT", "CH"} {
		if !countries[c] {
			t.Fatalf("no contact in %s", c)
		}
	}
	if len(countries) < 12 {
		t.Fatalf("contacts in %d countries, want a dozen", len(countries))
	}
}

// refs tracks the records the steps so far created.
type refs map[string]map[int]bool

func (r refs) add(kind string, n int) {
	if r[kind] == nil {
		r[kind] = map[int]bool{}
	}
	r[kind][n] = true
}

func (r refs) need(t *rapid.T, step int, kind string, ns ...int) {
	for _, n := range ns {
		if n != -1 && !r[kind][n] {
			t.Fatalf("step %d names %s %d before it is created", step, kind, n)
		}
	}
}

// checkReferences: a step names only records earlier steps created; a closed deal is not moved or
// closed again.
func checkReferences(t *rapid.T, p *demo.Plan) {
	r := refs{}
	closed := map[int]bool{}
	for i, s := range p.Steps {
		switch o := s.Op.(type) {
		case demo.LineOp:
			r.add("line", o.Line)
		case demo.ProductOp:
			r.need(t, i, "line", o.Line)
			r.add("product", o.Product)
		case demo.FieldOp:
			r.need(t, i, "line", o.Line)
		case demo.OrganisationOp:
			r.add("org", o.Org)
		case demo.PersonOp:
			r.need(t, i, "org", o.Org)
			r.add("person", o.Person)
		case demo.RelationshipOp:
			r.need(t, i, "line", o.Line)
			r.need(t, i, "person", o.Person)
			r.need(t, i, "org", o.Org)
		case demo.DealOp:
			r.need(t, i, "line", o.Line)
			r.need(t, i, "org", o.Org)
			r.need(t, i, "person", o.People...)
			r.need(t, i, "product", o.Product)
			r.add("deal", o.Deal)
		case demo.MoveOp:
			r.need(t, i, "deal", o.Deal)
			if closed[o.Deal] {
				t.Fatalf("step %d moves closed deal %d", i, o.Deal)
			}
		case demo.WinOp:
			r.need(t, i, "deal", o.Deal)
			closed[o.Deal] = true
		case demo.LoseOp:
			r.need(t, i, "deal", o.Deal)
			closed[o.Deal] = true
		case demo.ActivityOp:
			r.need(t, i, "deal", o.Deal)
			r.need(t, i, "person", o.Person)
			r.add("activity", o.Activity)
		case demo.CompleteOp:
			r.need(t, i, "activity", o.Activity)
		case demo.NoteOp:
			r.need(t, i, "deal", o.Deal)
			r.need(t, i, "person", o.Person)
			r.need(t, i, "org", o.Org)
		}
	}
}

// checkDue: the planned activities left open include overdue ones, ones due today and upcoming ones.
func checkDue(t *rapid.T, p *demo.Plan, now time.Time) {
	completed := map[int]bool{}
	for _, s := range p.Steps {
		if o, ok := s.Op.(demo.CompleteOp); ok {
			completed[o.Activity] = true
		}
	}
	today := now.UTC().Format(time.DateOnly)
	var overdue, dueToday, upcoming int
	for _, s := range p.Steps {
		o, ok := s.Op.(demo.ActivityOp)
		if !ok || o.Done || completed[o.Activity] {
			continue
		}
		switch {
		case o.DueDate < today:
			overdue++
		case o.DueDate == today:
			dueToday++
		default:
			upcoming++
		}
	}
	if overdue == 0 || dueToday == 0 || upcoming == 0 {
		t.Fatalf("open activities: %d overdue, %d today, %d upcoming", overdue, dueToday, upcoming)
	}
}

// seedEnv is a migrated database, a store on it as the app role, and a workspace with its owner.
type seedEnv struct {
	db    *testutil.DB
	store *store.Store
	ws    uuid.UUID
	owner uuid.UUID
}

func newSeedEnv(t *testing.T) seedEnv {
	t.Helper()
	d := testutil.NewDB(t)
	st := store.New(d.App)
	out, err := workspace.Create(t.Context(), st, workspace.NoSetPasswordLinks{},
		workspace.CreateInput{Slug: "demo", Name: "Demo", OwnerEmail: "owner@crm.example", OwnerName: "Olive Owner"})
	if err != nil {
		t.Fatalf("create the workspace: %v", err)
	}
	return seedEnv{db: d, store: st, ws: out.Workspace.ID, owner: out.Owner.ID}
}

// count runs a count in the workspace, as the app role.
func (e seedEnv) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	err := e.store.WithTenant(t.Context(), e.ws, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), query, args...).Scan(&n)
	})
	if err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

func config(t *testing.T, st *store.Store) (*demo.Config, *testutil.Logs) {
	t.Helper()
	logger, logs := testutil.CaptureLogs(t)
	return &demo.Config{Store: st, Registry: app.Commands(nil), Logger: logger}, logs
}

// Seed fills a workspace without CRM data with the plan through the command layer, every record,
// event and audit trail entry dated at its step's time, owned by the owner; Today and the board look
// lived in; it logs one info line with the counts; a second run is refused and writes nothing.
func TestSeed(t *testing.T) {
	e := newSeedEnv(t)
	cfg, logs := config(t, e.store)
	now := time.Now()
	plan := demo.New(7, now)

	counts, err := demo.Seed(t.Context(), cfg, e.ws, &plan)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	if counts != plan.Counts() {
		t.Errorf("counts %+v, want the plan's %+v", counts, plan.Counts())
	}
	for _, c := range []struct {
		query string
		want  int
	}{
		{"SELECT count(*) FROM business_lines", wantCounts.Lines},
		{"SELECT count(*) FROM pipelines", wantCounts.Lines},
		{"SELECT count(*) FROM products", wantCounts.Products},
		{"SELECT count(*) FROM custom_field_defs WHERE business_line_id IS NOT NULL", wantCounts.CustomFields},
		{"SELECT count(*) FROM organisations", wantCounts.Organisations},
		{"SELECT count(*) FROM people", wantCounts.People},
		{"SELECT count(*) FROM relationships", counts.Relationships},
		{"SELECT count(*) FROM deals", wantCounts.Deals},
		{"SELECT count(*) FROM deals WHERE status = 'won'", wantCounts.Won},
		{"SELECT count(*) FROM deals WHERE status = 'lost'", wantCounts.Lost},
		{"SELECT count(*) FROM activities", counts.Activities},
		{"SELECT count(*) FROM notes", counts.Notes},
		// Every step is one command, one event, by crmd itself.
		{"SELECT count(*) FROM events WHERE actor_kind = 'system' AND command <> 'workspace.create'", len(plan.Steps)},
		// Fictional: every address and domain is under .example.
		{"SELECT count(*) FROM person_emails WHERE email NOT LIKE '%.example'", 0},
		{"SELECT count(*) FROM organisation_domains WHERE domain NOT LIKE '%.example'", 0},
		// Owned by the workspace's owner, the one member with every line.
		{"SELECT count(*) FROM deals WHERE owner_id IS DISTINCT FROM $1", 0},
		{"SELECT count(*) FROM activities WHERE assignee_id IS DISTINCT FROM $1", 0},
	} {
		var args []any
		if strings.Contains(c.query, "$1") {
			args = append(args, e.owner)
		}
		if got := e.count(t, c.query, args...); got != c.want {
			t.Errorf("%s = %d, want %d", c.query, got, c.want)
		}
	}
	checkDated(t, e, &plan)
	checkLivedIn(t, e)

	rec, ok := logs.Find("demo data seeded")
	if !ok || rec.Attrs["deals"] != int64(wantCounts.Deals) || rec.Attrs["organisations"] != int64(wantCounts.Organisations) {
		t.Errorf("the info line: %+v (found %v)", rec, ok)
	}
	if n := len(logs.Records()); n != 1 {
		t.Errorf("%d log lines, want the one info line", n)
	}

	// A second run is refused: the workspace has CRM data now.
	events := e.count(t, "SELECT count(*) FROM events")
	if _, err := demo.Seed(t.Context(), cfg, e.ws, &plan); !errors.Is(err, demo.ErrNotEmpty) {
		t.Errorf("second seed: %v, want ErrNotEmpty", err)
	}
	if got := e.count(t, "SELECT count(*) FROM events"); got != events {
		t.Errorf("the refused run wrote %d events", got-events)
	}
}

// checkDated: the events occurred at their steps' times, in the plan's order; the records were created
// then, not now.
func checkDated(t *testing.T, e seedEnv, plan *demo.Plan) {
	t.Helper()
	var got []struct {
		Command string
		At      time.Time
	}
	err := e.store.WithTenant(t.Context(), e.ws, func(_ *db.Queries, tx pgx.Tx) error {
		rows, err := tx.Query(t.Context(), "SELECT command, occurred_at FROM events WHERE command <> 'workspace.create' ORDER BY occurred_at, id")
		if err != nil {
			return err
		}
		got, err = pgx.CollectRows(rows, pgx.RowToStructByPos[struct {
			Command string
			At      time.Time
		}])
		return err
	})
	if err != nil {
		t.Fatalf("read the events: %v", err)
	}
	if len(got) != len(plan.Steps) {
		t.Fatalf("%d events, %d steps", len(got), len(plan.Steps))
	}
	for i, s := range plan.Steps {
		if got[i].Command != s.Op.Command() || !got[i].At.Equal(s.At) {
			t.Fatalf("event %d: %s at %v, want %s at %v", i, got[i].Command, got[i].At, s.Op.Command(), s.At)
		}
	}
	for _, table := range []string{"business_lines", "organisations", "people", "relationships", "deals", "activities", "notes"} {
		var oldest, newest time.Time
		err := e.store.WithTenant(t.Context(), e.ws, func(_ *db.Queries, tx pgx.Tx) error {
			return tx.QueryRow(t.Context(), "SELECT min(created_at), max(created_at) FROM "+pgx.Identifier{table}.Sanitize()).Scan(&oldest, &newest)
		})
		if err != nil {
			t.Fatalf("%s: %v", table, err)
		}
		if oldest.Before(plan.Now.Add(-demo.Span)) || newest.After(plan.Steps[len(plan.Steps)-1].At) {
			t.Errorf("%s created from %v to %v; want within the 120 days before %v", table, oldest, newest, plan.Now)
		}
	}
	checkStageHistory(t, e, plan)
	// The same for wins: none after the plan's last step ("not in the last day" fails on a seed whose
	// last win falls on the afternoon before).
	if n := e.count(t, "SELECT count(*) FROM deals WHERE won_at > $1", plan.Steps[len(plan.Steps)-1].At); n != 0 {
		t.Errorf("%d deals won today, want every win dated in the past", n)
	}
	// Dated at its step, not at the seed's run: no activity is done after the plan's last step. (A fixed
	// "not in the last 12 hours" failed between 00:00 and about 03:30 UTC, when the plan's last steps,
	// on the afternoon before, are less than 12 hours old.)
	if n := e.count(t, "SELECT count(*) FROM activities WHERE done_at > $1", plan.Steps[len(plan.Steps)-1].At); n != 0 {
		t.Errorf("%d activities done in the last hours, want every one dated at its step", n)
	}
}

// checkStageHistory (crm-core/14): the deals' stage changes are dated at the steps that made them,
// within the seeded period and spread over it, not at the seeding time; each deal's history is in
// the order it moved, its first change its creation and its last the stage it is in, entered then.
func checkStageHistory(t *testing.T, e seedEnv, plan *demo.Plan) {
	t.Helper()
	steps := map[int64]bool{} // the steps' times, in microseconds (what a timestamptz keeps)
	for _, s := range plan.Steps {
		steps[s.At.UnixMicro()] = true
	}
	type change struct {
		Deal      uuid.UUID
		From      *uuid.UUID
		To        uuid.UUID
		At        time.Time
		Stage     uuid.UUID
		EnteredAt time.Time
	}
	var changes []change
	err := e.store.WithTenant(t.Context(), e.ws, func(_ *db.Queries, tx pgx.Tx) error {
		rows, err := tx.Query(t.Context(), `SELECT c.deal_id, c.from_stage_id, c.to_stage_id, c.changed_at, d.stage_id, d.stage_entered_at
			FROM deal_stage_changes c JOIN deals d ON d.id = c.deal_id ORDER BY c.deal_id, c.id`)
		if err != nil {
			return err
		}
		changes, err = pgx.CollectRows(rows, pgx.RowToStructByPos[change])
		return err
	})
	if err != nil {
		t.Fatalf("read the stage changes: %v", err)
	}
	if len(changes) <= wantCounts.Deals {
		t.Fatalf("%d stage changes for %d deals: want moves besides the creations", len(changes), wantCounts.Deals)
	}
	days := map[string]bool{}
	for i, c := range changes {
		if !steps[c.At.UnixMicro()] {
			t.Errorf("deal %s: a stage change at %v, which is no step's time", c.Deal, c.At)
		}
		days[c.At.UTC().Format(time.DateOnly)] = true
		first := i == 0 || changes[i-1].Deal != c.Deal
		last := i == len(changes)-1 || changes[i+1].Deal != c.Deal
		if first != (c.From == nil) {
			t.Errorf("deal %s: change %d from %v; want only the first from no stage", c.Deal, i, c.From)
		}
		if !first {
			prev := changes[i-1]
			if c.At.Before(prev.At) || *c.From != prev.To {
				t.Errorf("deal %s: %v→%v at %v after %v→%v at %v; want the history in order", c.Deal, c.From, c.To, c.At, prev.From, prev.To, prev.At)
			}
		}
		if last && (c.To != c.Stage || !c.At.Equal(c.EnteredAt)) {
			t.Errorf("deal %s: last entered %s at %v, but is in %s since %v", c.Deal, c.To, c.At, c.Stage, c.EnteredAt)
		}
	}
	// Spread over the period: at least a day in each of its four months' worth of 30 days.
	months := map[int]bool{}
	for d := range days {
		day, _ := time.Parse(time.DateOnly, d)
		months[int(plan.Now.Sub(day).Hours()/24/30)] = true
	}
	if len(days) < 10 || len(months) < 4 {
		t.Errorf("stage changes on %d days in %d of the period's 30-day spans; want them spread over the 120 days", len(days), len(months))
	}
}

// checkLivedIn: the owner's Today has overdue items, items due today, deals without a next activity
// and rotting deals; every board has cards.
func checkLivedIn(t *testing.T, e seedEnv) {
	t.Helper()
	owner, err := workspace.ActorFor(t.Context(), e.store, e.ws, e.owner)
	if err != nil {
		t.Fatalf("the owner: %v", err)
	}
	deals := deal.NewReader(e.store)
	today, err := activity.NewReader(e.store).Today(t.Context(), owner, time.UTC, deals, uuid.Nil)
	if err != nil {
		t.Fatalf("today: %v", err)
	}
	if len(today.Overdue) == 0 || len(today.Today) == 0 || len(today.DealsWithoutNextActivity) == 0 || len(today.RottingDeals) == 0 {
		t.Errorf("Today: %d overdue, %d today, %d without a next activity, %d rotting", len(today.Overdue), len(today.Today),
			len(today.DealsWithoutNextActivity), len(today.RottingDeals))
	}
	pipes, err := pipeline.NewReader(e.store).Pipelines(t.Context(), owner, pipeline.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	for i := range pipes {
		p := &pipes[i]
		b, err := deals.Board(t.Context(), owner, p.ID, &deal.BoardFilter{}, nil, 50)
		if err != nil {
			t.Fatalf("board: %v", err)
		}
		cards := 0
		for j := range b.Stages {
			cards += len(b.Stages[j].Deals)
		}
		if cards == 0 {
			t.Errorf("the board of %s has no cards", p.Name)
		}
	}
}

// Seed refuses a workspace that has CRM data and writes nothing.
func TestSeedRefusesAWorkspaceWithData(t *testing.T) {
	e := newSeedEnv(t)
	cfg, _ := config(t, e.store)
	owner, err := workspace.ActorFor(t.Context(), e.store, e.ws, e.owner)
	if err != nil {
		t.Fatal(err)
	}
	layer := command.NewLayer(e.store, cfg.Registry)
	if _, err := layer.Run(t.Context(), owner, "business_line.create", workspace.CreateBusinessLineInput{Name: "Ours"}, command.Options{}); err != nil {
		t.Fatal(err)
	}
	events := e.count(t, "SELECT count(*) FROM events")
	plan := demo.New(1, time.Now())
	if _, err := demo.Seed(t.Context(), cfg, e.ws, &plan); !errors.Is(err, demo.ErrNotEmpty) {
		t.Fatalf("seed: %v, want ErrNotEmpty", err)
	}
	if got := e.count(t, "SELECT count(*) FROM events"); got != events {
		t.Errorf("the refused seed wrote %d events", got-events)
	}
}

// In a workspace without a member who may work in every line, the records are unowned and the
// activities unassigned; a failed step stops the seed and names it.
func TestSeedWithoutOwnersAndAFailedStep(t *testing.T) {
	d := testutil.NewDB(t)
	st := store.New(d.App)
	ws := testutil.NewWorkspace(t, st)
	cfg, _ := config(t, st)
	now := time.Now()
	at := func(h int) time.Time { return now.Add(-time.Duration(48-h) * time.Hour) }
	plan := demo.Plan{Seed: 0, Now: now, Steps: []demo.Step{
		{At: at(0), Op: demo.LineOp{Line: 0, Name: "Advisory", Colour: "blue", Currency: "EUR", Template: pipeline.TemplateConsulting}},
		{At: at(1), Op: demo.OrganisationOp{Org: 0, Name: "Pebble Labs Ltd", Domain: "pebble-labs.example", Country: "GB", Owner: 0}},
		{At: at(2), Op: demo.DealOp{Deal: 0, Line: 0, Org: 0, Title: "Pebble Labs: audit", Owner: 0, Product: -1}},
		{At: at(3), Op: demo.ActivityOp{Activity: 0, Deal: 0, Person: -1, Type: "call", Subject: "Call", DueDate: now.Format(time.DateOnly), Assignee: 0}},
		{At: at(4), Op: demo.MoveOp{Deal: 0, Stage: 1}},
		{At: at(5), Op: demo.LoseOp{Deal: 0, Reason: 0}},
		// Moving a lost deal is refused: the seed stops here.
		{At: at(6), Op: demo.MoveOp{Deal: 0, Stage: 2}},
		{At: at(7), Op: demo.NoteOp{Deal: 0, Person: -1, Org: -1, Body: "never written"}},
	}}
	_, err := demo.Seed(t.Context(), cfg, ws, &plan)
	if err == nil || !strings.Contains(err.Error(), "step 7 of 8 (deal.move)") {
		t.Fatalf("seed: %v, want step 7 named", err)
	}
	var unowned, unassigned, notes int
	err = st.WithTenant(t.Context(), ws, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM deals WHERE owner_id IS NULL AND status = 'lost'),
			(SELECT count(*) FROM activities WHERE assignee_id IS NULL), (SELECT count(*) FROM notes)`).Scan(&unowned, &unassigned, &notes)
	})
	if err != nil {
		t.Fatal(err)
	}
	if unowned != 1 || unassigned != 1 || notes != 0 {
		t.Errorf("%d unowned lost deals, %d unassigned activities, %d notes; want 1, 1, 0", unowned, unassigned, notes)
	}
}
