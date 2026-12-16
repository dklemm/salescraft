package report

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/money"
	"github.com/chaordic-io/crm/server/internal/report/period"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// WinLossInput is the input of the won/lost report.
type WinLossInput struct {
	FilterInput
	PeriodInput
	IntervalInput
	GroupBy GroupBy `query:"groupBy" enum:"pipeline,businessLine,owner,none" doc:"Rows by pipeline, businessLine or owner, in the period and in each bucket of the series; none (the default): no rows"`
}

// WinLossMoney is the closed deals of one currency and kind.
type WinLossMoney struct {
	Currency        money.Code `json:"currency" doc:"The ISO 4217 code"`
	Kind            Kind       `json:"kind" enum:"arr,contract" doc:"arr: the ARR of saas_sales deals; contract: the value of consulting and generic deals. Never added to each other."`
	Won             int        `json:"won" doc:"The won deals of this currency and kind"`
	Lost            int        `json:"lost" doc:"The lost deals of this currency and kind"`
	WonMinor        int64      `json:"wonMinor" doc:"The sum of the won deals' values, in minor units"`
	LostMinor       int64      `json:"lostMinor" doc:"The sum of the lost deals' values, in minor units"`
	WinRateByValue  Rate       `json:"winRateByValue" doc:"wonMinor / (wonMinor + lostMinor)"`
	AverageWonMinor *int64     `json:"averageWonMinor" doc:"wonMinor / won, rounded half to even to a minor unit; null without won deals"`
}

// SalesCycle is how long the won deals took, from creation to their close.
type SalesCycle struct {
	Deals  int     `json:"deals" doc:"The won deals measured"`
	Median *string `json:"median" doc:"The median, in days (24 hours), rounded half to even to 1 place, as a decimal string; null without won deals"`
	Mean   *string `json:"mean" doc:"The mean, in days, rounded the same way; null without won deals"`
}

// WinLossFigures are the closed deals of the period, a bucket or a row.
type WinLossFigures struct {
	Won            int            `json:"won" doc:"The deals won"`
	Lost           int            `json:"lost" doc:"The deals lost"`
	Unpriced       int            `json:"unpriced" doc:"Of them, the deals whose value still lacks a motion field (counted, adding 0)"`
	WinRate        Rate           `json:"winRate" doc:"won / (won + lost), by count"`
	Values         []WinLossMoney `json:"values" nullable:"false" doc:"Per currency and kind, by currency, then kind; never added across"`
	SalesCycleDays SalesCycle     `json:"salesCycleDays" doc:"Of the won deals: close time minus creation"`
}

// WinLossRow is the closed deals of one pipeline, line or owner.
type WinLossRow struct {
	Key RowKey `json:"key"`
	WinLossFigures
}

// WinLossBucket is a week, month or quarter of the series.
type WinLossBucket struct {
	BucketSpan
	WinLossFigures
	Rows []WinLossRow `json:"rows" nullable:"false" doc:"With groupBy: the groups with deals closed in the bucket"`
}

// LostReasonRow is the deals lost for one reason.
type LostReasonRow struct {
	Key      RowKey `json:"key" doc:"The reason: its id and label as stored, position its place in the workspace's list"`
	Archived bool   `json:"archived" doc:"The reason is archived (no longer offered)"`
	ClosedFigures
}

// WinLossReport is the deals closed in a period (docs/SPEC.md R-3.16.10).
type WinLossReport struct {
	AsOf        time.Time       `json:"asOf" doc:"The moment the report read the deals as of"`
	Filters     AppliedFilters  `json:"filters" doc:"The filters it applied"`
	Period      PeriodApplied   `json:"period" doc:"The period it covers"`
	Interval    period.Interval `json:"interval,omitempty" enum:"week,month,quarter" doc:"How the series cuts the period; absent without a series"`
	GroupBy     GroupBy         `json:"groupBy" enum:"pipeline,businessLine,owner,none" doc:"What the rows are"`
	Total       WinLossFigures  `json:"total" doc:"The deals closed in the period"`
	Rows        []WinLossRow    `json:"rows" nullable:"false" doc:"With groupBy: the groups with deals closed in the period, ordered as the pipeline report orders them; counts and amounts add up to the total"`
	LostReasons []LostReasonRow `json:"lostReasons" nullable:"false" doc:"The lost deals by reason, archived reasons included: the largest count first, then by the reasons' order"`
	Series      []WinLossBucket `json:"series" nullable:"false" doc:"With interval: the same figures per bucket, in order; they add up to the total (but for the cycles)"`
}

// cycleKey is a grouping set of ReportSalesCycles: the group (when grouped) and the bucket index (when
// bucketed, else -1).
type cycleKey struct {
	grouped bool
	id      uuid.UUID
	bucket  int
}

// winLossSums are the sums of the period, a bucket or a row.
type winLossSums struct {
	won, lost *sums
	cycle     *db.ReportSalesCyclesRow
}

func newWinLossSums() *winLossSums { return &winLossSums{won: newSums(), lost: newSums()} }

// WinLoss reports the deals in scope won or lost in the period: counts, values per currency and kind,
// win rates by count and by value, the average won deal, the sales cycle of the won deals, the lost
// deals by reason; by group and, with an interval, per bucket.
func (r *Reader) WinLoss(ctx context.Context, actor *command.Actor, in *WinLossInput) (WinLossReport, error) {
	groupBy, err := groupingIn(in.GroupBy)
	if err != nil {
		return WinLossReport{}, err
	}
	if in.Interval != "" && !in.Interval.Valid() {
		return WinLossReport{}, invalid("interval", "not an interval")
	}
	p, err := in.Resolve(r.now())
	if err != nil {
		return WinLossReport{}, err
	}
	pc := newPeriodic(&p, in.Interval)
	out := WinLossReport{Filters: in.applied(), Period: pc.applied(), Interval: in.Interval, GroupBy: groupBy}
	err = r.read(ctx, actor, func(q *db.Queries, asOf time.Time) error {
		out.AsOf = asOf
		if _, cerr := in.Check(ctx, q, actor); cerr != nil {
			return cerr
		}
		params := in.params(actor, statusClosed)
		pc.edges(&params, period.Date{})
		rows, rerr := q.ReportDeals(ctx, params)
		if rerr != nil {
			return fmt.Errorf("read the closed deals: %w", rerr)
		}
		cycles, rerr := q.ReportSalesCycles(ctx, db.ReportSalesCyclesParams{
			GroupBy: string(groupBy), ClosedEdges: params.ClosedEdges, WorkspaceID: params.WorkspaceID, ClosedStart: params.ClosedStart, ClosedEnd: params.ClosedEnd,
			AllLines: params.AllLines, Lines: params.Lines, BusinessLineID: params.BusinessLineID, PipelineID: params.PipelineID, OwnerID: params.OwnerID,
		})
		if rerr != nil {
			return fmt.Errorf("read the sales cycles: %w", rerr)
		}
		agg := newWinLossAgg()
		for i := range rows {
			if aerr := agg.add(&rows[i], &pc, groupBy); aerr != nil {
				return aerr
			}
		}
		for i := range cycles {
			c := &cycles[i]
			b := -1
			if c.Bucketed {
				b = int(c.Bucket) - 1
			}
			agg.of(cycleKey{grouped: c.Grouped, id: c.Grp, bucket: b}).cycle = c
		}
		return agg.answer(ctx, q, actor, groupBy, &pc, &out)
	})
	if err != nil {
		return WinLossReport{}, err
	}
	rowCount := len(out.Rows)
	for i := range out.Series {
		rowCount += len(out.Series[i].Rows)
	}
	trace.SpanFromContext(ctx).SetAttributes(attribute.String("report.group_by", string(groupBy)), attribute.String("report.interval", string(in.Interval)),
		attribute.Int("report.buckets", len(out.Series)), attribute.Int("report.rows", rowCount))
	return out, nil
}

// winLossAgg adds up the report's rows of ReportDeals, keyed as ReportSalesCycles keys its sets.
type winLossAgg struct {
	sets    map[cycleKey]*winLossSums
	reasons map[uuid.UUID]*sums
	ids     map[uuid.UUID]bool
}

func newWinLossAgg() *winLossAgg {
	return &winLossAgg{sets: map[cycleKey]*winLossSums{}, reasons: map[uuid.UUID]*sums{}, ids: map[uuid.UUID]bool{}}
}

func (w *winLossAgg) of(k cycleKey) *winLossSums {
	s := w.sets[k]
	if s == nil {
		s = newWinLossSums()
		w.sets[k] = s
	}
	return s
}

// add adds a row to the period, its group, its bucket and both, and a lost one to its reason.
func (w *winLossAgg) add(row *db.ReportDealsRow, pc *periodic, groupBy GroupBy) error {
	b, ok := pc.bucket(row.ClosedBucket)
	if !ok {
		return fmt.Errorf("report: a deal closed in the period is in no bucket (%d)", row.ClosedBucket)
	}
	id := groupOf(row, groupBy)
	w.ids[id] = true
	pick := func(s *winLossSums) *sums { return s.won }
	if row.Status == "lost" {
		pick = func(s *winLossSums) *sums { return s.lost }
		if row.LostReasonID == nil {
			return errors.New("report: a lost deal without a lost reason")
		}
		if err := addRow(row, sumsOf(w.reasons, *row.LostReasonID)); err != nil {
			return err
		}
	}
	return addRow(row, pick(w.of(cycleKey{bucket: -1})), pick(w.of(cycleKey{grouped: true, id: id, bucket: -1})),
		pick(w.of(cycleKey{bucket: b})), pick(w.of(cycleKey{grouped: true, id: id, bucket: b})))
}

// answer sets the figures on out.
func (w *winLossAgg) answer(ctx context.Context, q *db.Queries, actor *command.Actor, groupBy GroupBy, pc *periodic, out *WinLossReport) error {
	keys, err := groupKeys(ctx, q, actor, groupBy, nil, mapKeys(w.ids))
	if err != nil {
		return err
	}
	rowsOf := func(bucket int) ([]WinLossRow, error) {
		rows := []WinLossRow{}
		for _, k := range keys {
			if s := w.sets[cycleKey{grouped: true, id: k.id, bucket: bucket}]; s != nil {
				f, ferr := s.figures()
				if ferr != nil {
					return nil, ferr
				}
				rows = append(rows, WinLossRow{Key: k.key, WinLossFigures: f})
			}
		}
		return rows, nil
	}
	if out.Total, err = w.of(cycleKey{bucket: -1}).figures(); err != nil {
		return err
	}
	if out.Rows, err = rowsOf(-1); err != nil {
		return err
	}
	out.Series = []WinLossBucket{}
	if out.Interval != "" {
		for i, span := range pc.spans() {
			b := WinLossBucket{BucketSpan: span}
			if b.WinLossFigures, err = w.of(cycleKey{bucket: i}).figures(); err != nil {
				return err
			}
			if b.Rows, err = rowsOf(i); err != nil {
				return err
			}
			out.Series = append(out.Series, b)
		}
	}
	out.LostReasons, err = w.lostReasons(ctx, q, actor)
	return err
}

// lostReasons are the lost deals by reason, the largest count first, then by the reasons' order.
func (w *winLossAgg) lostReasons(ctx context.Context, q *db.Queries, actor *command.Actor) ([]LostReasonRow, error) {
	reasons, err := q.ReportLostReasons(ctx, db.ReportLostReasonsParams{WorkspaceID: actor.Workspace, Ids: mapKeys(w.reasons)})
	if err != nil {
		return nil, fmt.Errorf("read the lost reasons: %w", err)
	}
	if cerr := complete(len(reasons), len(w.reasons), "lost reasons"); cerr != nil {
		return nil, cerr
	}
	out := make([]LostReasonRow, len(reasons))
	for i := range reasons {
		lr := &reasons[i]
		f, ferr := w.reasons[lr.ID].closed()
		if ferr != nil {
			return nil, ferr
		}
		out[i] = LostReasonRow{Key: RowKey{ID: &lr.ID, Name: lr.Label, Position: int(lr.Position)}, Archived: lr.ArchivedAt != nil, ClosedFigures: f}
	}
	slices.SortFunc(out, func(a, b LostReasonRow) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.Key.Position, b.Key.Position))
	})
	return out, nil
}

// figures are the sums as answered.
func (s *winLossSums) figures() (WinLossFigures, error) {
	won, lost := big.NewInt(s.won.count), big.NewInt(s.lost.count)
	rate, err := newRate(won, new(big.Int).Add(won, lost))
	if err != nil {
		return WinLossFigures{}, err
	}
	cycle, err := cycleOf(s.cycle)
	if err != nil {
		return WinLossFigures{}, err
	}
	out := WinLossFigures{
		Won: int(s.won.count), Lost: int(s.lost.count), Unpriced: int(s.won.unpriced + s.lost.unpriced), WinRate: rate,
		Values: []WinLossMoney{}, SalesCycleDays: cycle,
	}
	both := newSums()
	for _, k := range append(s.won.keys(), s.lost.keys()...) {
		both.values[k] = nil
	}
	for _, k := range both.keys() {
		m, merr := moneyOf(k, s.won.values[k], s.lost.values[k])
		if merr != nil {
			return WinLossFigures{}, merr
		}
		out.Values = append(out.Values, m)
	}
	return out, nil
}

// moneyOf is the won and lost amounts of a key (either may be nil: none).
func moneyOf(k valueKey, won, lost *amounts) (WinLossMoney, error) {
	var none amounts
	if won == nil {
		won = &none
	}
	if lost == nil {
		lost = &none
	}
	if won.total.Cmp(maxExact) > 0 || lost.total.Cmp(maxExact) > 0 {
		return WinLossMoney{}, ErrFigureOutOfRange
	}
	byValue, err := newRate(&won.total, new(big.Int).Add(&won.total, &lost.total))
	if err != nil {
		return WinLossMoney{}, err
	}
	out := WinLossMoney{
		Currency: money.Code(k.currency), Kind: k.kind, Won: int(won.count), Lost: int(lost.count),
		WonMinor: won.total.Int64(), LostMinor: lost.total.Int64(), WinRateByValue: byValue,
	}
	if won.count > 0 {
		avg := roundDiv(&won.total, big.NewInt(won.count)).Int64()
		out.AverageWonMinor = &avg
	}
	return out, nil
}

// microsPerDay is a day of 24 hours in microseconds.
const microsPerDay = 86_400_000_000

// DaysOf is micros / divisor microseconds in days (24 hours), rounded half to even to 1 place, as a
// decimal string (divisor > 0): the one rule for a duration in days (docs/SPEC.md), shared by win_loss's
// sales cycle and stage_durations (package analysis). Exact: integer arithmetic only.
func DaysOf(micros *big.Int, divisor int64) string {
	num := new(big.Int).Mul(micros, big.NewInt(10))
	return decimal(roundDiv(num, new(big.Int).Mul(big.NewInt(divisor), big.NewInt(microsPerDay))), 1)
}

// cycleOf is the sales cycle of a grouping set's won deals (nil: none).
func cycleOf(c *db.ReportSalesCyclesRow) (SalesCycle, error) {
	if c == nil || c.Deals == 0 {
		return SalesCycle{}, nil
	}
	sum, ok := new(big.Int).SetString(c.SumMicros, 10)
	if !ok {
		return SalesCycle{}, fmt.Errorf("report: the sum of sales cycles %q is not an integer", c.SumMicros)
	}
	// The median is (lower + upper) / 2, the mean sum / n.
	median := DaysOf(new(big.Int).Add(big.NewInt(c.LowerMicros), big.NewInt(c.UpperMicros)), 2)
	mean := DaysOf(sum, c.Deals)
	return SalesCycle{Deals: int(c.Deals), Median: &median, Mean: &mean}, nil
}
