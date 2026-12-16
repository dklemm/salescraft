package store_test

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/testutil"
)

// lineVisibleRows says, per view of analytics, which of the rows a reader of every line sees a reader
// of the one line $1 sees too: the condition, over the view's columns, of a row of that line or of
// none (docs/SPEC.md R-3.13.10). A view of the schema without an entry fails
// TestAnalyticsViewsIsolateWorkspacesAndLines: add one with each view.
var lineVisibleRows = map[string]string{
	"business_lines":        "id = $1::uuid",
	"products":              "business_line_id = $1::uuid",
	"pipelines":             "business_line_id = $1::uuid",
	"stages":                "business_line_id = $1::uuid",
	"deals":                 "business_line_id = $1::uuid",
	"deal_people":           "deal_id IN (SELECT d.id FROM deals d WHERE d.business_line_id = $1::uuid)",
	"people":                "$1::uuid IS NOT NULL",
	"organisations":         "$1::uuid IS NOT NULL",
	"relationships":         "business_line_id = $1::uuid",
	"leads":                 "business_line_id = $1::uuid",
	"signals":               "business_line_id = $1::uuid",
	"activities":            "business_line_id IS NULL OR business_line_id = $1::uuid",
	"notes":                 "business_line_id IS NULL OR business_line_id = $1::uuid",
	"prospect_lists":        "business_line_id = $1::uuid",
	"prospect_list_members": "business_line_id = $1::uuid",
	"events":                "business_lines <@ ARRAY[$1::uuid]",
	"proposals":             "business_lines <@ ARRAY[$1::uuid]",
	"insights":              "business_lines <@ ARRAY[$1::uuid]",
	"outreach_eligibility":  "business_line_id = $1::uuid",
}

// lineFree are the views that show every row of the workspace, whatever the reader's lines.
var lineFree = []string{"people", "organisations"}

var uuidPattern = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

// Every view of analytics, taken from the catalog, shows only the transaction's workspace and the
// lines the reader may see (CLAUDE.md "Tenancy"; docs/SPEC.md §4.4 "The query role", R-3.13.10). A
// workspace holds a row of every tenant table (isolation_test.go's fixtures, each in a line of its
// own) and rows of proposals and insights in a line. Read by another workspace, no view answers a
// value of that workspace; read by a member of one other line of the workspace, each view answers
// exactly its rows of that line or of none (lineVisibleRows), and every line-scoped view had rows
// hidden from them.
func TestAnalyticsViewsIsolateWorkspacesAndLines(t *testing.T) {
	s, d := newStore(t)
	ctx := t.Context()
	seeded := newWorkspace(t, s)
	for name, f := range fixtures {
		if name == "workspaces" {
			continue // the workspace exists
		}
		err := s.WithTenant(ctx, seeded, func(q *db.Queries, tx pgx.Tx) error {
			p, err := f.parents(ctx, q, seeded)
			if err != nil {
				return err
			}
			return f.insert(ctx, q, tx, seeded, p)
		})
		if err != nil {
			t.Fatalf("seed %s: %v", name, err)
		}
	}
	var line uuid.UUID // the one line the restricted reader sees
	err := s.WithTenant(ctx, seeded, func(q *db.Queries, _ pgx.Tx) error {
		hidden, err := insertBusinessLine(ctx, q, seeded)
		if err != nil {
			return err
		}
		agent, err := insertAgent(ctx, q, seeded)
		if err != nil {
			return err
		}
		now := time.Now()
		if perr := q.InsertProposal(ctx, db.InsertProposalParams{
			WorkspaceID: seeded, ID: uuid.Must(uuid.NewV7()), AgentID: agent, Command: "deal.move", Input: []byte("{}"),
			BusinessLines: []uuid.UUID{hidden}, Preview: []byte(`{"result":{},"entities":[]}`), CreatedAt: now, ExpiresAt: now.Add(time.Hour),
		}); perr != nil {
			return perr
		}
		if ierr := q.InsertInsight(ctx, db.InsertInsightParams{
			WorkspaceID: seeded, ID: uuid.Must(uuid.NewV7()), AgentID: agent, Title: "Line review", ScopeType: "workspace",
			BusinessLines: []uuid.UUID{hidden}, Severity: "info", Suggestions: []byte("[]"),
		}); ierr != nil {
			return ierr
		}
		line, err = insertBusinessLine(ctx, q, seeded)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	other := newWorkspace(t, s)
	err = s.WithTenant(ctx, other, func(q *db.Queries, _ pgx.Tx) error {
		if _, lerr := insertBusinessLine(ctx, q, other); lerr != nil {
			return lerr
		}
		_, perr := insertPerson(ctx, q, other)
		return perr
	})
	if err != nil {
		t.Fatal(err)
	}

	views := analyticsViews(t, d)
	for _, v := range views {
		if _, ok := lineVisibleRows[v]; !ok {
			t.Errorf("view analytics.%s has no entry in lineVisibleRows: say which rows a reader of one line sees", v)
		}
	}
	for v := range lineVisibleRows {
		if !slices.Contains(views, v) {
			t.Errorf("lineVisibleRows names %s, which is no view of analytics", v)
		}
	}

	all := &store.AnalyticsScope{Workspace: seeded, AllLines: true, Timeout: time.Minute}
	theirs := map[string]bool{}
	for _, v := range views {
		rows := viewRows(t, s, all, v, "true")
		if len(rows) == 0 {
			t.Errorf("analytics.%s: no row in the seeded workspace; seed one so its isolation is tested", v)
		}
		for _, r := range rows {
			for _, id := range uuidPattern.FindAllString(r, -1) {
				theirs[id] = true
			}
		}
	}

	// (a) Another workspace, reading every line, sees no value of the seeded one.
	fromOther := &store.AnalyticsScope{Workspace: other, AllLines: true, Timeout: time.Minute}
	for _, v := range views {
		rows := viewRows(t, s, fromOther, v, "true")
		for _, r := range rows {
			for _, id := range uuidPattern.FindAllString(r, -1) {
				if theirs[id] {
					t.Errorf("analytics.%s read from another workspace answers %s of the seeded one: %s", v, id, r)
				}
			}
		}
		if v == "outreach_eligibility" && len(rows) != 4 {
			t.Errorf("analytics.outreach_eligibility in the other workspace: %d rows, want its person in its line on 4 channels", len(rows))
		}
	}

	// (b) A reader of one line sees exactly the rows of that line or of none.
	one := &store.AnalyticsScope{Workspace: seeded, Lines: []uuid.UUID{line}, Timeout: time.Minute}
	for _, v := range views {
		cond, ok := lineVisibleRows[v]
		if !ok {
			continue
		}
		got := viewRows(t, s, one, v, "true")
		want := viewRows(t, s, all, v, cond, line.String())
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("analytics.%s read by a member of one line:\n got %q\nwant %q", v, got, want)
		}
		if hidden := viewRows(t, s, all, v, "NOT ("+cond+")", line.String()); len(hidden) == 0 && !slices.Contains(lineFree, v) {
			t.Errorf("analytics.%s: no row of another line was seeded, so its line scope is untested", v)
		}
	}
}

// analyticsViews are the views of the schema analytics, from the catalog.
func analyticsViews(t *testing.T, d *testutil.DB) []string {
	t.Helper()
	rows, err := d.Owner.Query(t.Context(), `SELECT c.relname FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = $1 AND c.relkind = 'v' ORDER BY 1`, store.AnalyticsSchema)
	if err != nil {
		t.Fatal(err)
	}
	views, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return views
}

// viewRows are the rows of the view matching cond, each as JSON text, read through ReadAnalytics in
// the scope, with the parameters.
func viewRows(t *testing.T, s *store.Store, scope *store.AnalyticsScope, view, cond string, params ...string) []string {
	t.Helper()
	values := make([][]byte, len(params))
	for i, p := range params {
		values[i] = []byte(p)
	}
	var out []string
	err := s.ReadAnalytics(t.Context(), scope, func(ctx context.Context, conn *pgconn.PgConn) error {
		res := conn.ExecParams(ctx, fmt.Sprintf("SELECT row_to_json(v)::text FROM %s v WHERE %s",
			pgx.Identifier{view}.Sanitize(), cond), values, nil, nil, nil).Read()
		if res.Err != nil {
			return res.Err
		}
		for _, r := range res.Rows {
			out = append(out, string(r[0]))
		}
		return nil
	})
	if err != nil {
		t.Fatalf("read analytics.%s where %s: %v", view, cond, err)
	}
	return out
}
