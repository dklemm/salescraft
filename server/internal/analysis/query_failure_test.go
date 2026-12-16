package analysis_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/chaordic-io/crm/server/internal/analysis"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store"
)

// A failure of the server, not of the caller's SQL, is no expected outcome (so a 500, logged once by
// the adapter): a query role that is not safe to read as (docs/SPEC.md R-3.13.10: "a 500 otherwise,
// logged once"), and a statement of the tool's own setup that Postgres refuses, whatever its SQLSTATE
// (here the role check's function is missing: 42883, a class the caller's own errors share). The run's
// span has status Error and it is timed with outcome "error".
func TestQueryServerFailuresAreNotTheCallers(t *testing.T) {
	for name, tc := range map[string]struct {
		breakIt string
		want    func(error) bool
	}{
		"unsafe query role": {
			breakIt: "GRANT EXECUTE ON FUNCTION set_config(text,text,boolean) TO " + store.QueryRole,
			want:    func(err error) bool { return errors.Is(err, store.ErrQueryRoleUnsafe) },
		},
		"a setup statement refused": {
			breakIt: "DROP FUNCTION app_query_role_problem()",
			want: func(err error) bool {
				pgErr, ok := errors.AsType[*pgconn.PgError](err)
				return ok && pgErr.Code == "42883"
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			w := e.newWorkspace(t)
			spans := tracetest.NewSpanRecorder()
			metrics := sdkmetric.NewManualReader()
			r := analysis.NewReader(e.store, analysis.WithTelemetry(
				sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)), sdkmetric.NewMeterProvider(sdkmetric.WithReader(metrics))))
			if _, err := e.db.Superuser(t).Exec(t.Context(), tc.breakIt); err != nil {
				t.Fatal(err)
			}
			_, err := r.Query(t.Context(), w.owner, &analysis.QueryInput{SQL: "SELECT 1"})
			if ce, expected := errors.AsType[*command.Error](err); expected || !tc.want(err) {
				t.Errorf("Query = %v (expected outcome %v), want a failure of the server", err, ce)
			}
			ended := spans.Ended()
			if len(ended) != 1 || ended[0].Status().Code != codes.Error {
				t.Errorf("spans %v, want one with status Error", ended)
			}
			if got := outcomesOf(t, metrics); len(got) != 1 || got["error"] != 1 {
				t.Errorf("outcomes %v, want error 1", got)
			}
		})
	}
}

// At most the reader's slots of queries run at once: past its workspace's share a query is refused
// (429 too_many_attempts, outcome "busy"), while another workspace's query still runs and every other
// read of the store still gets a connection.
func TestQueryRunsAtMostItsSlots(t *testing.T) {
	e := newEnv(t)
	mine, theirs := e.newWorkspace(t), e.newWorkspace(t)
	metrics := sdkmetric.NewManualReader()
	r := analysis.NewReader(e.store, analysis.WithQuerySlots(2, 1, 10*time.Millisecond),
		analysis.WithTelemetry(sdktrace.NewTracerProvider(), sdkmetric.NewMeterProvider(sdkmetric.WithReader(metrics))))
	var wg sync.WaitGroup
	var slowErr error
	wg.Go(func() {
		_, slowErr = r.Query(context.WithoutCancel(t.Context()), mine.owner, &analysis.QueryInput{SQL: "SELECT pg_sleep(1.5)"})
	})
	admin := e.db.Superuser(t) // sees every session's query
	deadline := time.Now().Add(5 * time.Second)
	for running := 0; running == 0; {
		if time.Now().After(deadline) {
			t.Fatal("the slow query never started")
		}
		if err := admin.QueryRow(t.Context(), "SELECT count(*) FROM pg_stat_activity WHERE query LIKE '%pg_sleep(1.5)%' AND state = 'active' AND pid <> pg_backend_pid()").Scan(&running); err != nil {
			t.Fatal(err)
		}
	}
	_, err := r.Query(t.Context(), mine.owner, &analysis.QueryInput{SQL: "SELECT 1"})
	if ce, ok := errors.AsType[*command.Error](err); !ok || ce.Kind != command.KindRateLimited || ce.Code != "too_many_attempts" {
		t.Errorf("a second query of the workspace: %v, want too_many_attempts", err)
	}
	if got := strs(t, query(t, r, theirs.owner, "SELECT 1")); len(got) != 1 {
		t.Errorf("another workspace's query: %v", got)
	}
	if err := e.store.Ping(t.Context()); err != nil {
		t.Errorf("another read of the store: %v", err)
	}
	wg.Wait()
	if slowErr != nil {
		t.Errorf("the slow query: %v", slowErr)
	}
	if got := outcomesOf(t, metrics); got["busy"] != 1 || got["ok"] != 2 {
		t.Errorf("outcomes %v, want busy 1, ok 2", got)
	}
}

// outcomesOf counts the runs of crm_analysis_query_duration_seconds by outcome.
func outcomesOf(t *testing.T, metrics *sdkmetric.ManualReader) map[string]uint64 {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := metrics.Collect(t.Context(), &rm); err != nil {
		t.Fatal(err)
	}
	outcomes := map[string]uint64{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if h, ok := m.Data.(metricdata.Histogram[float64]); ok && m.Name == "crm_analysis_query_duration_seconds" {
				for _, dp := range h.DataPoints {
					o, _ := dp.Attributes.Value(attribute.Key("outcome"))
					outcomes[o.AsString()] += dp.Count
				}
			}
		}
	}
	return outcomes
}

// The SQL and the parameters together take at most QueryMaxEncoded bytes percent-encoded: a query
// within it runs, one past it is refused as invalid_input before it reaches the database, though each
// parameter is within its own limit.
func TestQueryBoundsItsEncodedSize(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace(t)
	r := analysis.NewReader(e.store)
	param := analysis.QueryParam(strings.Repeat("é", 1000)) // 6,000 bytes percent-encoded
	in := func(n int) *analysis.QueryInput {
		q := &analysis.QueryInput{SQL: "SELECT length(concat("}
		for i := range n {
			if i > 0 {
				q.SQL += ", "
			}
			q.SQL += fmt.Sprintf("$%d::text", i+1)
			q.Params = append(q.Params, param)
		}
		q.SQL += "))"
		return q
	}
	size := func(q *analysis.QueryInput) int {
		n := analysis.EncodedLen(q.SQL)
		for _, p := range q.Params {
			n += analysis.EncodedLen(string(p))
		}
		return n
	}
	within, past := in(43), in(44)
	if size(within) > analysis.QueryMaxEncoded || size(past) <= analysis.QueryMaxEncoded {
		t.Fatalf("sizes %d and %d do not straddle %d", size(within), size(past), analysis.QueryMaxEncoded)
	}
	res, err := r.Query(t.Context(), w.owner, within)
	if err != nil || len(res.Rows) != 1 || string(res.Rows[0][0]) != "43000" {
		t.Errorf("within the limit: %v %v", res.Rows, err)
	}
	if _, err := r.Query(t.Context(), w.owner, past); !errors.Is(err, errInvalidInput) {
		t.Errorf("past the limit: %v, want invalid_input", err)
	}
}
