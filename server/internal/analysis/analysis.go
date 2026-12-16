// Package analysis is the agents' analysis tools that are queries (docs/SPEC.md §3.13, "Analysis
// tools"): history (the event log for a record or a period), stale_records (rotting deals, open deals
// without a next activity, dormant customer relationships), stage_durations (time spent per stage) and
// query (read-only SQL over the curated views of the schema analytics, as the role crm_query, R-3.13.10)
// with analysis_schema, which describes those views.
// Each reads in one read-only REPEATABLE READ tenant transaction with a statement timeout, over the
// business lines the reader may see (R-2.6), for REST and (through the query definitions) MCP alike.
package analysis

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel/metric"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	"go.opentelemetry.io/otel/trace"
	tracenoop "go.opentelemetry.io/otel/trace/noop"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/report"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// DefaultTimeout bounds each statement of an analysis query.
const DefaultTimeout = 10 * time.Second

// CodeTimeout is the code of ErrTimeout.
const CodeTimeout = "analysis_timeout"

var (
	// ErrTimeout is an analysis query that ran past its statement timeout: at the sizes the CRM is built
	// for, a performance bug, so a failure of the server. Adapters answer it as unavailable with its
	// code (HTTP 503).
	ErrTimeout error = timeoutError{}
	// errNoActor is a bug in the caller: a query needs the actor it reads for.
	errNoActor = errors.New("analysis: a query needs an actor with a workspace")
)

type timeoutError struct{}

func (timeoutError) Error() string { return "analysis: the query ran past its statement timeout" }

// Unavailable is the code an adapter answers it with (httpapi: 503).
func (timeoutError) Unavailable() string { return CodeTimeout }

// Reader runs the analysis queries in the actor's workspace.
type Reader struct {
	store   *store.Store
	timeout time.Duration
	now     func() time.Time
	// openDealCap bounds the open deals stale_records reads (maxOpenDeals unless a test sets less).
	openDealCap int32
	// query is the query tool's limits, slots how many of its queries run at once; tracer and seconds
	// trace and time its runs.
	query   queryLimits
	slots   *querySlots
	tracer  trace.Tracer
	seconds metric.Float64Histogram
}

// Option configures a Reader.
type Option func(*Reader)

// WithTimeout sets the statement timeout (tests).
func WithTimeout(d time.Duration) Option { return func(r *Reader) { r.timeout = d } }

// WithClock sets the clock today and the default period are read from (tests).
func WithClock(now func() time.Time) Option { return func(r *Reader) { r.now = now } }

// WithOpenDealCap sets how many open deals stale_records reads at most (tests; default 10,000).
func WithOpenDealCap(n int32) Option { return func(r *Reader) { r.openDealCap = n } }

// NewReader reads through the store, with DefaultTimeout and the real clock unless options set others.
func NewReader(st *store.Store, opts ...Option) *Reader {
	r := &Reader{
		store: st, timeout: DefaultTimeout, now: time.Now, openDealCap: maxOpenDeals,
		query:  queryLimits{timeout: QueryTimeout, maxRows: QueryMaxRows, maxBytes: QueryMaxBytes},
		tracer: tracenoop.NewTracerProvider().Tracer(""),
		slots:  slotsFor(st.MaxConns()),
	}
	r.seconds, _ = metricnoop.NewMeterProvider().Meter("").Float64Histogram("") // a no-op instrument never fails
	for _, o := range opts {
		o(r)
	}
	return r
}

// read runs fn in one read-only REPEATABLE READ transaction scoped to the actor's workspace, with the
// reader's statement timeout, for an actor holding the data permission (members and agents). A
// statement past the timeout is ErrTimeout; an expected outcome (*command.Error) is answered as is.
func (r *Reader) read(ctx context.Context, actor *command.Actor, fn func(q *db.Queries) error) error {
	if actor == nil || actor.Workspace == uuid.Nil {
		return errNoActor
	}
	if !command.Allowed(actor, command.PermData) {
		return command.ErrForbidden
	}
	err := r.store.ReadTenant(ctx, actor.Workspace, func(q *db.Queries, _ pgx.Tx) error {
		// ReportBegin sets the statement timeout for this transaction only; its as-of time is not needed.
		if _, err := q.ReportBegin(ctx, fmt.Sprintf("%dms", r.timeout.Milliseconds())); err != nil {
			return fmt.Errorf("begin the query: %w", err)
		}
		return fn(q)
	})
	if expected, ok := errors.AsType[*command.Error](err); ok {
		return expected
	}
	switch {
	case store.StatementTimeout(err):
		return fmt.Errorf("%w: %w", ErrTimeout, err)
	case err != nil:
		return fmt.Errorf("analysis: read: %w", err)
	}
	return nil
}

// invalid is a 422 invalid_input naming the parameter.
func invalid(param, reason string) *command.Error {
	return command.Invalid(command.CodeInvalidInput, param+": "+reason)
}

// checkScope refuses a business line or pipeline that does not exist or is hidden from the actor (both
// answer the same 404, R-2.6), or an owner who is no member: the reports' check (R-3.16.1), shared so
// the two scope alike. The nil id checks nothing.
func checkScope(ctx context.Context, q *db.Queries, actor *command.Actor, line, pipe, owner uuid.UUID) error {
	in := report.FilterInput{BusinessLine: line, Pipeline: pipe, Owner: owner}
	if _, err := in.Check(ctx, q, actor); err != nil {
		return err //nolint:wrapcheck // the report's check says what failed; an expected outcome is answered as is
	}
	return nil
}
