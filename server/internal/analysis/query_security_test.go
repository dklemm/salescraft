package analysis_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/analysis"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// wantInvalid fails the test unless the SQL, run as the actor, is refused as query_invalid with a
// message holding say.
func wantInvalid(t *testing.T, r *analysis.Reader, a *command.Actor, sql, say string) {
	t.Helper()
	_, err := r.Query(t.Context(), a, &analysis.QueryInput{SQL: sql})
	ce, ok := errors.AsType[*command.Error](err)
	if !ok || !errors.Is(err, errQueryInvalid) || !strings.Contains(ce.Detail, say) {
		t.Errorf("%s: %v, want query_invalid saying %q", sql, err, say)
	}
}

// The query role cannot write: not through a data-modifying WITH, not by locking rows, not by
// advancing a sequence or creating a large object; the transaction is read-only and the role may
// change nothing anyway (docs/proposals/agents.md §5).
func TestQueryCannotWrite(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace(t)
	_, p := e.newLine(t, w, "Advisory")
	e.newDeal(t, w, utc(3, 2, 9), &p, 1, w.owner.ID)
	r := analysis.NewReader(e.store)
	for sql, say := range map[string]string{
		"WITH gone AS (DELETE FROM deals RETURNING id) SELECT * FROM gone":      "WITH clause containing a data-modifying statement must be at the top level",
		"WITH x AS (UPDATE deals SET title = 'x' RETURNING id) SELECT * FROM x": "WITH clause containing a data-modifying statement must be at the top level",
		"SELECT id FROM deals FOR UPDATE":                                       "permission denied for view deals",
		"SELECT lo_create(0)":                                                   "read-only transaction",
		"SELECT nextval('public.business_lines_id_seq')":                        "public",
		"SELECT pg_catalog.pg_read_file('/etc/passwd')":                         "permission denied",
		"SELECT * FROM pg_catalog.pg_ls_dir('.')":                               "permission denied",
		"SELECT query_to_xml('DELETE FROM deals', true, false, '')":             "permission denied for view deals",
		"SELECT query_to_xml('SET ROLE crm_app', true, false, '')":              "not allowed in a non-volatile function",
	} {
		wantInvalid(t, r, w.owner, sql, say)
	}
	if got := strs(t, query(t, r, w.owner, "SELECT count(*) FROM deals")); !slices.Equal(got, []string{"1"}) {
		t.Errorf("deals after the attempts: %v", got)
	}
}

// The query role reads no table of public: not the users, sessions or token hashes, not a tenant table
// past its view, not by its qualified name; the search path is analytics.
func TestQueryCannotReadPublicTables(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace(t)
	r := analysis.NewReader(e.store)
	for _, table := range []string{"users", "sessions", "agent_tokens", "capture_tokens", "password_tokens", "events", "deals", "memberships", "idempotency_keys"} {
		wantInvalid(t, r, w.owner, "SELECT * FROM public."+table, "permission denied for schema public")
	}
	wantInvalid(t, r, w.owner, "SELECT * FROM users", `relation "users" does not exist`)
	wantInvalid(t, r, w.owner, "SELECT arguments FROM events", `column "arguments" does not exist`)
	wantInvalid(t, r, w.owner, "SELECT public.app_outreach_rules(NULL, NULL, 'email', '{}')", "permission denied for schema public")
}

// Every view shows only the workspace of the transaction: a second workspace's deals, people, events
// and lines never appear, whatever the query asks for.
func TestQueryCannotReadAnotherWorkspace(t *testing.T) {
	e := newEnv(t)
	mine, theirs := e.newWorkspace(t), e.newWorkspace(t)
	_, pm := e.newLine(t, mine, "Mine")
	_, pt := e.newLine(t, theirs, "Theirs")
	dm := e.newDeal(t, mine, utc(3, 2, 9), &pm, 1, mine.owner.ID)
	dt := e.newDeal(t, theirs, utc(3, 2, 9), &pt, 1, theirs.owner.ID)
	r := analysis.NewReader(e.store)
	if got := strs(t, query(t, r, mine.owner, "SELECT id::text FROM deals")); !slices.Equal(got, []string{dm.ID.String()}) {
		t.Errorf("deals %v, want only %s", got, dm.ID)
	}
	if got := strs(t, query(t, r, mine.owner, "SELECT count(*) FROM deals WHERE id = $1", dt.ID.String())); !slices.Equal(got, []string{"0"}) {
		t.Errorf("their deal by id: %v", got)
	}
	if got := strs(t, query(t, r, mine.owner, "SELECT name FROM business_lines")); !slices.Equal(got, []string{"Mine"}) {
		t.Errorf("lines %v", got)
	}
	if got := strs(t, query(t, r, mine.owner, fmt.Sprintf("SELECT count(*) FROM events WHERE entities::text LIKE '%%%s%%'", dt.ID))); !slices.Equal(got, []string{"0"}) {
		t.Errorf("their events: %v", got)
	}
}

// A member restricted to one line reads no deal of another, also through a condition that would
// fail (division by zero) on a hidden row: the views are security barriers, so the caller's
// conditions never see the rows the view leaves out.
func TestQueryCannotReadAnotherLinesDeals(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace(t)
	lineA, pa := e.newLine(t, w, "Advisory")
	_, pb := e.newLine(t, w, "Build")
	e.newDeal(t, w, utc(3, 2, 9), &pa, 1, w.owner.ID, func(in *deal.CreateDealInput) { in.Title = "Visible" })
	hidden := e.newDeal(t, w, utc(3, 2, 9), &pb, 1, w.owner.ID, func(in *deal.CreateDealInput) { in.Title = "Hidden" })
	rita := e.member(t, w.id, "Rita", command.RoleMember, lineA)
	r := analysis.NewReader(e.store)
	for _, sql := range []string{
		"SELECT title FROM deals",
		"SELECT title FROM deals WHERE 1 / (CASE WHEN title = 'Hidden' THEN 0 ELSE 1 END) = 1",
		"SELECT d.title FROM deals d JOIN stages s ON s.id = d.stage_id",
	} {
		if got := strs(t, query(t, r, rita, sql)); !slices.Equal(got, []string{"Visible"}) {
			t.Errorf("%s: %v, want only Visible", sql, got)
		}
	}
	if got := strs(t, query(t, r, rita, "SELECT count(*) FROM deal_people WHERE deal_id = $1", hidden.ID.String())); !slices.Equal(got, []string{"0"}) {
		t.Errorf("the hidden deal's people: %v", got)
	}
}

// The query role cannot change its session from inside a SELECT: not the workspace or the lines
// (set_config), not its role (set_config('role'), SET ROLE through a function), not a session advisory
// lock, not a notification, not the random seed.
func TestQueryCannotChangeTheSession(t *testing.T) {
	e := newEnv(t)
	mine, theirs := e.newWorkspace(t), e.newWorkspace(t)
	r := analysis.NewReader(e.store)
	for _, sql := range []string{
		fmt.Sprintf("SELECT set_config('app.workspace_id', '%s', true)", theirs.id),
		"SELECT set_config('app.line_scope', 'all', true)",
		"SELECT set_config('role', 'crm_app', true)",
		"SELECT set_config('role', 'none', false)",
		"SELECT set_config('session_authorization', 'crm_app', false)",
		"SELECT set_config('statement_timeout', '0', true)",
		"SELECT query_to_xml('SELECT set_config(''role'', ''none'', true)', true, false, '')",
	} {
		wantInvalid(t, r, mine.owner, sql, "permission denied for function set_config")
	}
	for fn, sql := range map[string]string{
		"pg_advisory_lock":          "SELECT pg_advisory_lock(1)",
		"pg_try_advisory_lock":      "SELECT pg_try_advisory_lock(1, 2)",
		"pg_advisory_lock_shared":   "SELECT pg_advisory_lock_shared(1)",
		"pg_advisory_xact_lock":     "SELECT pg_advisory_xact_lock(1)",
		"pg_try_advisory_xact_lock": "SELECT pg_try_advisory_xact_lock(1)",
		"pg_notify":                 "SELECT pg_notify('channel', 'payload')",
		"setseed":                   "SELECT setseed(0.5)",
		"pg_advisory_unlock_all":    "SELECT pg_advisory_unlock_all()",
	} {
		wantInvalid(t, r, mine.owner, sql, "permission denied for function "+fn)
	}
	// SET, RESET and the like are statements of their own, which the tool never runs.
	for _, sql := range []string{"SET ROLE crm_app", "RESET ROLE", "SET app.workspace_id = 'x'", "DISCARD ALL"} {
		wantInvalid(t, r, mine.owner, sql, "syntax error")
	}
}

// The query role cannot see what other sessions run: pg_stat_activity hides their query text (they run
// as crm_app, whose privileges crm_query does not have), and it cannot cancel them.
func TestQueryCannotSeeOtherSessions(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace(t)
	const marker = "secret-marker-of-another-session"
	running, release := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- e.store.WithTenant(context.Background(), w.id, func(_ *db.Queries, tx pgx.Tx) error {
			if _, err := tx.Exec(context.Background(), "SELECT '"+marker+"'"); err != nil {
				return err
			}
			close(running)
			<-release
			return nil
		})
	}()
	<-running
	r := analysis.NewReader(e.store)
	res := query(t, r, w.owner, "SELECT coalesce(query, '') FROM pg_stat_activity WHERE pid <> pg_backend_pid()")
	for _, q := range strs(t, res) {
		if strings.Contains(q, marker) {
			t.Errorf("another session's query is visible: %q", q)
		}
	}
	got := strs(t, query(t, r, w.owner, "SELECT count(*) FILTER (WHERE pg_cancel_backend(pid)) FROM pg_stat_activity WHERE pid <> pg_backend_pid() AND backend_type = 'client backend'"))
	if !slices.Equal(got, []string{"0"}) {
		t.Errorf("the query role cancelled %v sessions", got)
	}
	close(release)
	if err := <-done; err != nil {
		t.Errorf("the other session: %v", err)
	}
}

// The tool runs one statement: a second one, even one smuggled past the wrapper's parenthesis, is
// refused, and so is closing the wrapper to escape its limit.
func TestQueryRunsOneStatement(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace(t)
	r := analysis.NewReader(e.store)
	for _, sql := range []string{
		"SELECT 1; SELECT 2",
		"SELECT 1) AS q; SELECT * FROM (SELECT 1",
		"SELECT 1) AS q; SET ROLE crm_app; SELECT * FROM (SELECT 1",
	} {
		_, err := r.Query(t.Context(), w.owner, &analysis.QueryInput{SQL: sql})
		if !errors.Is(err, errQueryInvalid) {
			t.Errorf("%s: %v, want query_invalid", sql, err)
		}
	}
}

// A query past the time limit is query_timeout, answered within about the limit; one of more rows
// than the limit answers the first 1,000, truncated. The connection it used serves the next query.
func TestQueryLimitsTimeAndRows(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace(t)
	r := analysis.NewReader(e.store, analysis.WithQueryLimits(300*time.Millisecond, analysis.QueryMaxRows, analysis.QueryMaxBytes))
	start := time.Now()
	_, err := r.Query(t.Context(), w.owner, &analysis.QueryInput{SQL: "SELECT pg_sleep(10)"})
	if !errors.Is(err, errQueryTimeout) {
		t.Errorf("pg_sleep(10): %v, want query_timeout", err)
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("the timeout answered after %s", took)
	}
	res := query(t, analysis.NewReader(e.store), w.owner, "SELECT g FROM generate_series(1, 5000) g")
	if len(res.Rows) != 1000 || !res.Truncated || string(res.Rows[999][0]) != "1000" {
		t.Errorf("%d rows, truncated %v; want the first 1000, truncated", len(res.Rows), res.Truncated)
	}
	if analysis.QueryTimeout != 5*time.Second || analysis.QueryMaxRows != 1000 || analysis.QueryMaxBytes != 1<<20 {
		t.Errorf("the limits are %s, %d rows, %d bytes; docs/SPEC.md R-3.13.10 says 5 s, 1,000 rows, 1 MiB",
			analysis.QueryTimeout, analysis.QueryMaxRows, analysis.QueryMaxBytes)
	}
}
