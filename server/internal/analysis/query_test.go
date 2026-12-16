package analysis_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/chaordic-io/crm/server/internal/activity"
	"github.com/chaordic-io/crm/server/internal/analysis"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/deal"
)

// errQueryInvalid, errQueryTimeout and errInvalidInput are the query tool's expected refusals.
var (
	errQueryInvalid = command.Invalid(analysis.CodeQueryInvalid, "")
	errQueryTimeout = command.Invalid(analysis.CodeQueryTimeout, "")
	errInvalidInput = command.Invalid(command.CodeInvalidInput, "")
)

// query runs the SQL as the actor through r, which must succeed.
func query(t fataler, r *analysis.Reader, a *command.Actor, sql string, params ...string) analysis.QueryResult {
	t.Helper()
	in := analysis.QueryInput{SQL: sql}
	for _, p := range params {
		in.Params = append(in.Params, analysis.QueryParam(p))
	}
	res, err := r.Query(context.Background(), a, &in)
	if err != nil {
		t.Fatalf("query %q: %v", sql, err)
	}
	return res
}

// values are the result's rows as Go values decoded from their JSON.
func values(t fataler, res analysis.QueryResult) [][]any {
	t.Helper()
	out := make([][]any, len(res.Rows))
	for i, row := range res.Rows {
		for _, v := range row {
			var x any
			if err := json.Unmarshal(v, &x); err != nil {
				t.Fatalf("row %d: %v", i, err)
			}
			out[i] = append(out[i], x)
		}
	}
	return out
}

// strs are the first column's values, as strings.
func strs(t fataler, res analysis.QueryResult) []string {
	t.Helper()
	var out []string
	for _, row := range values(t, res) {
		out = append(out, fmt.Sprint(row[0]))
	}
	return out
}

// The query tool answers the columns with Postgres's names of their types, and each row's values as
// JSON in the columns' order: uuids and text as strings, integers as numbers, arrays as arrays, jsonb
// as it is, NULL as null; the parameters are text Postgres types (here a uuid and a bigint).
func TestQueryAnswersColumnsAndTypedRows(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace(t)
	_, p := e.newLine(t, w, "Advisory")
	d := e.newDeal(t, w, utc(3, 2, 9), &p, 1, w.owner.ID, func(in *deal.CreateDealInput) { in.Title = "Audit"; in.Tags = []string{"a", "b"} })
	e.newDeal(t, w, utc(3, 3, 9), &p, 2, w.owner.ID)

	res := query(t, analysis.NewReader(e.store), w.owner,
		"SELECT id, title, value_minor, tags, custom, lost_at, value_minor > $2 AS big, title, 1.50 AS rate\nFROM deals WHERE id = $1;; ",
		d.ID.String(), "-1")
	wantCols := []analysis.QueryColumn{
		{Name: "id", Type: "uuid"},
		{Name: "title", Type: "text"},
		{Name: "value_minor", Type: "bigint"},
		{Name: "tags", Type: "text[]"},
		{Name: "custom", Type: "jsonb"},
		{Name: "lost_at", Type: "timestamp with time zone"},
		{Name: "big", Type: "boolean"},
		{Name: "title", Type: "text"},
		{Name: "rate", Type: "numeric"},
	}
	if !slices.Equal(res.Columns, wantCols) {
		t.Errorf("columns %+v, want %+v", res.Columns, wantCols)
	}
	if len(res.Rows) != 1 || res.Truncated {
		t.Fatalf("%d rows, truncated %v; want 1, false", len(res.Rows), res.Truncated)
	}
	got := strings.Join(func() []string {
		var s []string
		for _, v := range res.Rows[0] {
			s = append(s, string(v))
		}
		return s
	}(), " ")
	if want := fmt.Sprintf(`%q "Audit" 0 ["a","b"] {} null true "Audit" 1.50`, d.ID.String()); got != want {
		t.Errorf("row %s, want %s", got, want)
	}

	// No rows: the columns all the same.
	res = query(t, analysis.NewReader(e.store), w.owner, "SELECT id FROM deals WHERE false")
	if len(res.Rows) != 0 || res.Rows == nil || len(res.Columns) != 1 || res.Truncated {
		t.Errorf("an empty answer: %+v", res)
	}
}

// What Postgres refuses is query_invalid with its message; a parameter of the wrong type too. A
// trailing -- comment ends with its line. Input the tool refuses before Postgres sees it is
// invalid_input: no SQL, a NUL, not as many parameters as the SQL takes.
func TestQueryRefusals(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace(t)
	r := analysis.NewReader(e.store)
	query(t, r, w.owner, "SELECT count(*) FROM deals -- every deal")
	for sql, want := range map[string]string{
		"SELEC 1":                                  "syntax error",
		"SELECT * FROM no_such_view":               `relation "no_such_view" does not exist`,
		"SELECT no_such_column FROM deals":         `column "no_such_column" does not exist`,
		"SELECT 1/0":                               "division by zero",
		"SELECT count(*) FROM deals WHERE id = $1": "invalid input syntax for type uuid",
	} {
		params := []analysis.QueryParam{}
		if strings.Contains(sql, "$1") {
			params = []analysis.QueryParam{"not-a-uuid"}
		}
		_, err := r.Query(t.Context(), w.owner, &analysis.QueryInput{SQL: sql, Params: params})
		if ce, ok := errors.AsType[*command.Error](err); !errors.Is(err, errQueryInvalid) || !ok || !strings.Contains(ce.Detail, want) {
			t.Errorf("%q: %v, want query_invalid saying %q", sql, err, want)
		}
	}
	for _, in := range []analysis.QueryInput{
		{SQL: " ;; "},
		{SQL: "SELECT 'a\x00b'"},
		{SQL: "SELECT 1", Params: []analysis.QueryParam{"x"}},
		{SQL: "SELECT $1::int + $2::int", Params: []analysis.QueryParam{"1"}},
		{SQL: "SELECT $1::text", Params: []analysis.QueryParam{"\xff"}},
		{SQL: "SELECT 1", Params: make([]analysis.QueryParam, analysis.QueryMaxParams+1)},
		{SQL: "SELECT " + strings.Repeat("1", analysis.QueryMaxSQL)},
	} {
		if _, err := r.Query(t.Context(), w.owner, &in); !errors.Is(err, errInvalidInput) {
			t.Errorf("%.40q with %d parameters: %v, want invalid_input", in.SQL, len(in.Params), err)
		}
	}
}

// The tool answers at most its row limit and at most its size limit of rows, the first ones, with
// truncated set exactly when rows were left out; a first row alone over the size limit leaves none.
func TestQueryTruncates(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace(t)
	r := analysis.NewReader(e.store, analysis.WithQueryLimits(time.Second, 3, 40))
	for _, tc := range []struct {
		sql       string
		want      []string
		truncated bool
	}{
		{"SELECT g FROM generate_series(1, 3) g", []string{"1", "2", "3"}, false},
		{"SELECT g FROM generate_series(1, 10) g", []string{"1", "2", "3"}, true},
		{"SELECT g FROM generate_series(1, 2) g ORDER BY g DESC", []string{"2", "1"}, false},
		// {"g":"aaaaaaaa"} is 16 bytes: two rows fit in 40, a third does not.
		{"SELECT repeat('a', 8) AS g FROM generate_series(1, 3)", []string{"aaaaaaaa", "aaaaaaaa"}, true},
		{"SELECT repeat('a', 100) AS g", nil, true},
	} {
		res := query(t, r, w.owner, tc.sql)
		if got := strs(t, res); !slices.Equal(got, tc.want) || res.Truncated != tc.truncated {
			t.Errorf("%s: %v truncated %v, want %v truncated %v", tc.sql, got, res.Truncated, tc.want, tc.truncated)
		}
	}
}

// A member with a chosen set of lines reads only those lines' records through the views, and no
// event naming another line; records of no line (a note on a person) every reader sees (R-2.6).
func TestQueryReadsOnlyTheLinesTheReaderMaySee(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace(t)
	lineA, pa := e.newLine(t, w, "Advisory")
	lineB, pb := e.newLine(t, w, "Build")
	da := e.newDeal(t, w, utc(3, 2, 9), &pa, 1, w.owner.ID, func(in *deal.CreateDealInput) { in.Title = "A deal" })
	db := e.newDeal(t, w, utc(3, 2, 9), &pb, 1, w.owner.ID, func(in *deal.CreateDealInput) { in.Title = "B deal" })
	person := out[contact.PersonCreated](t, e.run(t, w.owner, time.Now(), "person.create", contact.CreatePersonInput{Name: "Pat"}))
	e.run(t, w.owner, time.Now(), "note.create", activity.CreateNoteInput{Body: "on the person", Links: activity.Links{PersonID: &person.ID}})
	e.run(t, w.owner, time.Now(), "note.create", activity.CreateNoteInput{Body: "on B", Links: activity.Links{DealID: &db.ID}})
	e.run(t, w.owner, time.Now(), "relationship.create", contact.CreateRelationshipInput{BusinessLineID: lineB, PersonID: &person.ID})
	rita := e.member(t, w.id, "Rita", command.RoleMember, lineA)
	r := analysis.NewReader(e.store)

	for _, tc := range []struct {
		sql         string
		owner, rita []string
	}{
		{"SELECT title FROM deals ORDER BY title", []string{"A deal", "B deal"}, []string{"A deal"}},
		{"SELECT name FROM business_lines ORDER BY name", []string{"Advisory", "Build"}, []string{"Advisory"}},
		{"SELECT DISTINCT business_line_id::text FROM stages ORDER BY 1", sortedIDs(lineA, lineB), []string{lineA.String()}},
		{"SELECT body FROM notes ORDER BY body", []string{"on B", "on the person"}, []string{"on the person"}},
		{"SELECT count(*) FROM relationships", []string{"1"}, []string{"0"}},
		{"SELECT name FROM people", []string{"Pat"}, []string{"Pat"}},
		{fmt.Sprintf("SELECT count(*) FROM events WHERE entities @> '[{\"id\": %q}]'", db.ID.String()), []string{"2"}, []string{"0"}},
		{fmt.Sprintf("SELECT count(*) FROM events WHERE entities @> '[{\"id\": %q}]'", da.ID.String()), []string{"1"}, []string{"1"}},
		{"SELECT DISTINCT business_line_id::text FROM outreach_eligibility", []string{lineA.String(), lineB.String()}, []string{lineA.String()}},
	} {
		for _, reader := range []struct {
			a    *command.Actor
			want []string
		}{{w.owner, tc.owner}, {rita, tc.rita}} {
			got := strs(t, query(t, r, reader.a, tc.sql))
			if tc.sql == "SELECT DISTINCT business_line_id::text FROM outreach_eligibility" {
				slices.Sort(got)
				slices.Sort(reader.want)
			}
			if !slices.Equal(got, reader.want) {
				t.Errorf("%s as %s: %v, want %v", tc.sql, reader.a.Role, got, reader.want)
			}
		}
	}
}

func sortedIDs(ids ...uuid.UUID) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = id.String()
	}
	slices.Sort(out)
	return out
}

// analysis_schema lists every view the tool reads, by name, each with what it shows and its columns
// in order with their types, from the catalog; the views are those of the design
// (docs/proposals/agents.md §3.6).
func TestSchemaDescribesTheViews(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace(t)
	s, err := analysis.NewReader(e.store).Schema(t.Context(), w.owner)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, v := range s.Views {
		names = append(names, v.Name)
		if v.Description == "" || len(v.Columns) == 0 {
			t.Errorf("view %s: description %q, %d columns", v.Name, v.Description, len(v.Columns))
		}
	}
	want := []string{
		"activities", "business_lines", "deal_people", "deals", "events", "insights", "leads", "notes", "organisations",
		"outreach_eligibility", "people", "pipelines", "products", "proposals", "prospect_list_members", "prospect_lists",
		"relationships", "signals", "stages",
	}
	if !slices.Equal(names, want) {
		t.Errorf("views %v, want %v", names, want)
	}
	for _, v := range s.Views {
		if v.Name == "events" {
			for _, c := range v.Columns {
				if c.Name == "arguments" || c.Name == "result" {
					t.Errorf("events shows %s, which may hold what a person typed", c.Name)
				}
			}
		}
		if v.Name == "deals" && (v.Columns[0] != analysis.CatalogColumn{Name: "id", Type: "uuid"}) {
			t.Errorf("deals' first column %+v", v.Columns[0])
		}
	}
	// Every view of the schema answers through the tool.
	for _, n := range names {
		query(t, analysis.NewReader(e.store), w.owner, "SELECT * FROM "+n+" LIMIT 1")
	}
}

// Each run is traced (span "analysis query") and timed by outcome; neither the span nor the metric
// carries the SQL or a parameter, which may hold personal data.
func TestQueryTelemetryCarriesNoSQL(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace(t)
	spans := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans))
	metrics := sdkmetric.NewManualReader()
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(metrics))
	r := analysis.NewReader(e.store, analysis.WithTelemetry(tp, mp))
	const secret = "secret-ada@example.com"
	query(t, r, w.owner, "SELECT count(*) FROM people WHERE name = $1 OR name = '"+secret+"'", secret)
	if _, err := r.Query(t.Context(), w.owner, &analysis.QueryInput{SQL: "SELECT '" + secret + "'::int"}); !errors.Is(err, errQueryInvalid) {
		t.Fatalf("a bad cast: %v", err)
	}

	ended := spans.Ended()
	if len(ended) != 2 || ended[0].Name() != "analysis query" {
		t.Fatalf("spans %v", ended)
	}
	for _, s := range ended {
		for _, kv := range s.Attributes() {
			if strings.Contains(kv.Value.String(), "secret") {
				t.Errorf("span attribute %s carries the SQL or a parameter", kv.Key)
			}
		}
	}
	for i, want := range []string{"ok", "invalid"} {
		got := ""
		for _, kv := range ended[i].Attributes() {
			if kv.Key == "crm.analysis.outcome" {
				got = kv.Value.AsString()
			}
		}
		if got != want {
			t.Errorf("run %d: outcome %q, want %q", i, got, want)
		}
	}
	var rm metricdata.ResourceMetrics
	if err := metrics.Collect(t.Context(), &rm); err != nil {
		t.Fatal(err)
	}
	outcomes := map[string]uint64{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != "crm_analysis_query_duration_seconds" {
				continue
			}
			h, ok := m.Data.(metricdata.Histogram[float64])
			if !ok {
				t.Fatalf("%s is a %T", m.Name, m.Data)
			}
			for _, dp := range h.DataPoints {
				o, _ := dp.Attributes.Value(attribute.Key("outcome"))
				outcomes[o.AsString()] += dp.Count
			}
		}
	}
	if outcomes["ok"] != 1 || outcomes["invalid"] != 1 || len(outcomes) != 2 {
		t.Errorf("outcomes %v, want ok 1 and invalid 1", outcomes)
	}
}
