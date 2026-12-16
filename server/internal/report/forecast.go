package report

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/report/period"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// ForecastInput is the input of the forecast.
type ForecastInput struct {
	FilterInput
	PeriodInput
	IntervalInput
	GroupBy GroupBy `query:"groupBy" enum:"pipeline,businessLine,owner,none" doc:"Splits each bucket, and the overdue and undated deals, into rows by pipeline, businessLine or owner; none (the default): no rows"`
}

// ForecastFigures are what a bucket, a row or the period holds: the deals won in it and the open deals
// expected to close in it.
type ForecastFigures struct {
	Won  ClosedFigures `json:"won" doc:"The deals won in it: status won, their close time in it"`
	Open DealFigures   `json:"open" doc:"The open deals expected to close in it, today or later (an earlier date is overdue)"`
}

// ForecastRow is the figures of one pipeline, line or owner in a bucket.
type ForecastRow struct {
	Key RowKey `json:"key"`
	ForecastFigures
}

// ForecastBucket is a week, month or quarter of the forecast.
type ForecastBucket struct {
	BucketSpan
	ForecastFigures
	Rows []ForecastRow `json:"rows" nullable:"false" doc:"With groupBy: the groups with deals in the bucket, ordered as the pipeline report orders them; they add up to the bucket"`
}

// ForecastApart is the open deals the forecast shows apart from its buckets: overdue or undated.
type ForecastApart struct {
	DealFigures
	Rows []PipelineRow `json:"rows" nullable:"false" doc:"With groupBy: the groups with such deals; they add up to the figures"`
}

// ForecastReport is the forecast over a period (docs/SPEC.md R-3.16.9).
type ForecastReport struct {
	AsOf     time.Time        `json:"asOf" doc:"The moment the report read the deals as of"`
	Filters  AppliedFilters   `json:"filters" doc:"The filters it applied"`
	Period   PeriodApplied    `json:"period" doc:"The period it covers"`
	Today    string           `json:"today" format:"date" doc:"Today in tz: open deals expected to close before it are overdue"`
	Interval period.Interval  `json:"interval" enum:"week,month,quarter" doc:"How the period is cut"`
	GroupBy  GroupBy          `json:"groupBy" enum:"pipeline,businessLine,owner,none" doc:"What the rows are"`
	Buckets  []ForecastBucket `json:"buckets" nullable:"false" doc:"The period's weeks, months or quarters, in order; the first and last cut by the period are partial"`
	Total    ForecastFigures  `json:"total" doc:"The period: the buckets add up to it"`
	Overdue  ForecastApart    `json:"overdue" doc:"The open deals expected to close before today, whatever the period: in no bucket"`
	Undated  ForecastApart    `json:"undated" doc:"The open deals without an expected close date: in no bucket"`
}

// forecastSums are the sums of one bucket, row or the period.
type forecastSums struct{ won, open *sums }

func newForecastSums() *forecastSums { return &forecastSums{won: newSums(), open: newSums()} }

func (f *forecastSums) figures() (ForecastFigures, error) {
	won, err := f.won.closed()
	if err != nil {
		return ForecastFigures{}, err
	}
	open, err := f.open.figures()
	return ForecastFigures{Won: won, Open: open}, err
}

// Forecast reports, over the period cut into buckets (default month), the deals in scope won in each
// bucket and the open ones expected to close in it, today or later, with their weighted values; and
// apart from the buckets the open deals overdue and those without an expected close date.
func (r *Reader) Forecast(ctx context.Context, actor *command.Actor, in *ForecastInput) (ForecastReport, error) {
	groupBy, err := groupingIn(in.GroupBy)
	if err != nil {
		return ForecastReport{}, err
	}
	iv := in.Or(period.Month)
	if !iv.Valid() {
		return ForecastReport{}, invalid("interval", "not an interval")
	}
	now := r.now()
	p, err := in.Resolve(now)
	if err != nil {
		return ForecastReport{}, err
	}
	pc := newPeriodic(&p, iv)
	today := period.Today(now, p.Loc)
	out := ForecastReport{
		Filters: in.applied(), Period: pc.applied(), Today: today.String(), Interval: iv, GroupBy: groupBy,
		Buckets: make([]ForecastBucket, len(pc.buckets)),
	}
	err = r.read(ctx, actor, func(q *db.Queries, asOf time.Time) error {
		out.AsOf = asOf
		if _, cerr := in.Check(ctx, q, actor); cerr != nil {
			return cerr
		}
		params := in.params(actor, statusForecast)
		pc.edges(&params, today)
		rows, rerr := q.ReportDeals(ctx, params)
		if rerr != nil {
			return fmt.Errorf("read the deals: %w", rerr)
		}
		f := newForecastAgg(len(pc.buckets))
		for i := range rows {
			if aerr := f.add(&rows[i], &pc, groupBy); aerr != nil {
				return aerr
			}
		}
		return f.answer(ctx, q, actor, groupBy, &pc, &out)
	})
	if err != nil {
		return ForecastReport{}, err
	}
	rowCount := len(out.Overdue.Rows) + len(out.Undated.Rows)
	for i := range out.Buckets {
		rowCount += len(out.Buckets[i].Rows)
	}
	trace.SpanFromContext(ctx).SetAttributes(attribute.String("report.group_by", string(groupBy)), attribute.String("report.interval", string(iv)),
		attribute.Int("report.buckets", len(out.Buckets)), attribute.Int("report.rows", rowCount))
	return out, nil
}

// forecastAgg adds up the forecast's rows of ReportDeals.
type forecastAgg struct {
	total            *forecastSums
	buckets          []*forecastSums
	bucketRows       []map[uuid.UUID]*forecastSums
	overdue, undated *sums
	overdueRows      map[uuid.UUID]*sums
	undatedRows      map[uuid.UUID]*sums
	ids              map[uuid.UUID]bool
}

func newForecastAgg(n int) *forecastAgg {
	f := &forecastAgg{
		total: newForecastSums(), buckets: make([]*forecastSums, n), bucketRows: make([]map[uuid.UUID]*forecastSums, n),
		overdue: newSums(), undated: newSums(), overdueRows: map[uuid.UUID]*sums{}, undatedRows: map[uuid.UUID]*sums{}, ids: map[uuid.UUID]bool{},
	}
	for i := range n {
		f.buckets[i], f.bucketRows[i] = newForecastSums(), map[uuid.UUID]*forecastSums{}
	}
	return f
}

// add adds a row: a won deal to its close time's bucket; an open one to overdue, undated, or its
// expected close date's bucket (none when the date is after the period).
func (f *forecastAgg) add(row *db.ReportDealsRow, pc *periodic, groupBy GroupBy) error {
	id := groupOf(row, groupBy)
	inBucket := func(n int32, pick func(*forecastSums) *sums) error {
		b, ok := pc.bucket(n)
		if !ok {
			return nil
		}
		g := f.bucketRows[b][id]
		if g == nil {
			g = newForecastSums()
			f.bucketRows[b][id] = g
		}
		f.ids[id] = true
		return addRow(row, pick(f.total), pick(f.buckets[b]), pick(g))
	}
	switch {
	case row.Status == "won":
		return inBucket(row.ClosedBucket, func(s *forecastSums) *sums { return s.won })
	case row.CloseBucket < 0:
		f.ids[id] = true
		return addRow(row, f.undated, sumsOf(f.undatedRows, id))
	case row.Overdue:
		f.ids[id] = true
		return addRow(row, f.overdue, sumsOf(f.overdueRows, id))
	}
	return inBucket(row.CloseBucket, func(s *forecastSums) *sums { return s.open })
}

// answer sets the figures on out, the rows named and in order when there is a grouping.
func (f *forecastAgg) answer(ctx context.Context, q *db.Queries, actor *command.Actor, groupBy GroupBy, pc *periodic, out *ForecastReport) error {
	keys, err := groupKeys(ctx, q, actor, groupBy, nil, mapKeys(f.ids))
	if err != nil {
		return err
	}
	if out.Total, err = f.total.figures(); err != nil {
		return err
	}
	for i, span := range pc.spans() {
		b := ForecastBucket{BucketSpan: span, Rows: []ForecastRow{}}
		if b.ForecastFigures, err = f.buckets[i].figures(); err != nil {
			return err
		}
		for _, k := range keys {
			if g := f.bucketRows[i][k.id]; g != nil {
				ff, ferr := g.figures()
				if ferr != nil {
					return ferr
				}
				b.Rows = append(b.Rows, ForecastRow{Key: k.key, ForecastFigures: ff})
			}
		}
		out.Buckets[i] = b
	}
	if out.Overdue, err = apart(f.overdue, f.overdueRows, keys); err != nil {
		return err
	}
	out.Undated, err = apart(f.undated, f.undatedRows, keys)
	return err
}

// apart is the figures of overdue or undated deals, with the rows of the groups that have some.
func apart(total *sums, groups map[uuid.UUID]*sums, keys []groupKey) (ForecastApart, error) {
	f, err := total.figures()
	if err != nil {
		return ForecastApart{}, err
	}
	out := ForecastApart{DealFigures: f, Rows: []PipelineRow{}}
	for _, k := range keys {
		if g := groups[k.id]; g != nil {
			gf, gerr := g.figures()
			if gerr != nil {
				return ForecastApart{}, gerr
			}
			out.Rows = append(out.Rows, PipelineRow{Key: k.key, DealFigures: gf})
		}
	}
	return out, nil
}
