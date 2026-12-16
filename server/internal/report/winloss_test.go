package report_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/money"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/report"
	"github.com/chaordic-io/crm/server/internal/report/model"
	"github.com/chaordic-io/crm/server/internal/report/period"
)

// Property (docs/SPEC.md R-3.16.1-R-3.16.5, R-3.16.8, R-3.16.10, R-2.6; docs/assumptions/reports.md#a4):
// on random workspaces with a history in time, the won/lost report equals the reference model field by
// field (counts, values, win rates by count and by value, average won deals, sales cycles, lost
// reasons, rows and series), for the owner and for a member with chosen lines, with every filter,
// grouping, interval and zone. Invariants checked directly: rows and the series add up to the total
// (counts and amounts), the lost reasons to the lost deals; every rate is in [0, 1] or null with its
// numerator and denominator; and the report of [a, c) adds up from those of [a, b) and [b, c).
func TestWinLossMatchesTheModel(t *testing.T) {
	e := newEnv(t)
	reports := report.NewReader(e.store, report.WithClock(func() time.Time { return readAt }))
	rapid.Check(t, func(t *rapid.T) {
		w := e.newTimedWorld(t)
		for range 3 {
			d := w.drawRead(t, e)
			reader, scope, f, wantErr, p := d.reader, d.scope, d.filter, d.wantErr, d.p
			in := report.WinLossInput{FilterInput: f, PeriodInput: d.period, IntervalInput: report.IntervalInput{Interval: d.interval}, GroupBy: d.groupBy}
			r, err := reports.WinLoss(context.Background(), reader, &in)
			if wantErr != nil {
				wantError(t, err, wantErr)
				continue
			}
			if err != nil {
				t.Fatalf("won/lost %+v: %v", in, err)
			}
			want := model.WinLossReport(&w.model, scope, model.Filter{BusinessLine: f.BusinessLine, Pipeline: f.Pipeline, Owner: f.Owner}, string(r.GroupBy),
				spans(&p, in.Interval), in.Interval != "")
			if got := winLossAsModel(&r); !reflect.DeepEqual(got, want) {
				t.Fatalf("won/lost %+v by %s:\n got  %+v\n want %+v", in, r.GroupBy, got, want)
			}
			if in.Interval != "" && !reflect.DeepEqual(seriesSpans(&r), spans(&p, in.Interval)) {
				t.Fatalf("series %+v, want the buckets of %+v", seriesSpans(&r), p)
			}
			checkWinLoss(t, &r)
			if p.From.Before(p.To) {
				checkSplit(t, reports, reader, &in, &p)
			}
		}
	})
}

// seriesSpans are the series' buckets as the model takes them.
func seriesSpans(r *report.WinLossReport) []model.Span {
	bs := make([]report.BucketSpan, len(r.Series))
	for i := range r.Series {
		bs[i] = r.Series[i].BucketSpan
	}
	return spansOf(bs)
}

// closedSums are the additive parts of won/lost figures: counts and amounts.
type closedSums struct {
	won, lost, unpriced int
	money               map[model.Key][2]int64
}

func (s *closedSums) add(f *report.WinLossFigures) {
	s.won += f.Won
	s.lost += f.Lost
	s.unpriced += f.Unpriced
	for _, v := range f.Values {
		if s.money == nil {
			s.money = map[model.Key][2]int64{}
		}
		k := model.Key{Currency: string(v.Currency), Kind: string(v.Kind)}
		m := s.money[k]
		s.money[k] = [2]int64{m[0] + v.WonMinor, m[1] + v.LostMinor}
	}
}

func sumsOfFigures(fs ...*report.WinLossFigures) closedSums {
	var s closedSums
	for _, f := range fs {
		s.add(f)
	}
	return s
}

// checkRate checks a rate: in [0, 1] with 4 places, or null exactly when its denominator is 0.
func checkRate(t fataler, what string, r report.Rate) {
	t.Helper()
	if r.Numerator < 0 || r.Numerator > r.Denominator || (r.Value == nil) != (r.Denominator == 0) {
		t.Fatalf("%s: %+v", what, r)
	}
	if r.Value != nil {
		d, err := money.ParseDecimal(*r.Value)
		if err != nil || d.Scale() != report.RatePlaces || d.Sign() < 0 || d.Cmp(money.DecimalFromInt(1)) > 0 {
			t.Fatalf("%s: %q", what, *r.Value)
		}
	}
}

// checkWinLoss checks what holds of every won/lost report whatever the deals.
func checkWinLoss(t fataler, r *report.WinLossReport) {
	t.Helper()
	total := sumsOfFigures(&r.Total)
	all := []*report.WinLossFigures{&r.Total}
	if len(r.Rows) > 0 {
		var rows closedSums
		for i := range r.Rows {
			rows.add(&r.Rows[i].WinLossFigures)
			all = append(all, &r.Rows[i].WinLossFigures)
		}
		if !reflect.DeepEqual(rows, total) {
			t.Fatalf("the rows add up to %+v, the total is %+v", rows, total)
		}
	}
	if len(r.Series) > 0 {
		var series closedSums
		for i := range r.Series {
			series.add(&r.Series[i].WinLossFigures)
			all = append(all, &r.Series[i].WinLossFigures)
		}
		if !reflect.DeepEqual(series, total) {
			t.Fatalf("the series adds up to %+v, the total is %+v", series, total)
		}
	}
	lost := 0
	for i := range r.LostReasons {
		lost += r.LostReasons[i].Count
		if i > 0 && r.LostReasons[i-1].Count < r.LostReasons[i].Count {
			t.Fatalf("lost reasons out of order: %+v", r.LostReasons)
		}
	}
	if lost != r.Total.Lost {
		t.Fatalf("lost reasons hold %d deals, %d were lost", lost, r.Total.Lost)
	}
	for _, f := range all {
		checkRate(t, "win rate", f.WinRate)
		if f.WinRate.Numerator != int64(f.Won) || f.WinRate.Denominator != int64(f.Won+f.Lost) {
			t.Fatalf("win rate %+v of %d won and %d lost", f.WinRate, f.Won, f.Lost)
		}
		for _, v := range f.Values {
			checkRate(t, "win rate by value", v.WinRateByValue)
		}
		if (f.SalesCycleDays.Median == nil) != (f.Won == 0) || f.SalesCycleDays.Deals != f.Won {
			t.Fatalf("sales cycle %+v of %d won deals", f.SalesCycleDays, f.Won)
		}
	}
}

// checkSplit checks that the period's report adds up from those of its two parts, split at a drawn
// day.
func checkSplit(t *rapid.T, reports *report.Reader, reader *command.Actor, in *report.WinLossInput, p *period.Period) {
	days := 0
	for d := p.From; d.Before(p.To); d = d.AddDays(1) {
		days++
	}
	b := p.From.AddDays(rapid.IntRange(1, days).Draw(t, "split"))
	whole, first, second := *in, *in, *in
	whole.Interval, first.Interval, second.Interval, whole.GroupBy, first.GroupBy, second.GroupBy = "", "", "", report.GroupNone, report.GroupNone, report.GroupNone
	first.To, second.From = b.AddDays(-1).String(), b.String()
	var got [3]report.WinLossReport
	for i, part := range []*report.WinLossInput{&whole, &first, &second} {
		r, err := reports.WinLoss(context.Background(), reader, part)
		if err != nil {
			t.Fatalf("won/lost %+v: %v", part, err)
		}
		got[i] = r
	}
	if w, parts := sumsOfFigures(&got[0].Total), sumsOfFigures(&got[1].Total, &got[2].Total); !reflect.DeepEqual(w, parts) {
		t.Fatalf("split at %s: the period %+v, its parts %+v", b, w, parts)
	}
}

// The won/lost answer: the default period, no series without an interval, rates as decimal strings
// with their numerator and denominator (null when nothing closed), lost reasons with their labels; its
// refusals: a grouping by stage or that is none, an interval that is none, a period the rules refuse,
// 422 invalid_input. The span gets the grouping, interval, bucket and row counts, nothing else.
func TestWinLossAnswer(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	_, p := e.newLine(t, c.owner, "Partners", "EUR", pipeline.TemplateGeneric)
	now := time.Date(2027, time.May, 10, 12, 0, 0, 0, time.UTC)
	reports := report.NewReader(e.store, report.WithClock(func() time.Time { return now }))

	empty, err := reports.WinLoss(t.Context(), c.owner, &report.WinLossInput{})
	if err != nil || empty.Period.From != "2027-04-01" || empty.Period.To != "2027-06-30" || empty.Interval != "" || empty.GroupBy != report.GroupNone ||
		empty.Total.WinRate.Value != nil || empty.Total.WinRate.Denominator != 0 || empty.Total.SalesCycleDays.Median != nil ||
		len(empty.Series) != 0 || len(empty.Rows) != 0 || len(empty.LostReasons) != 0 || len(empty.Total.Values) != 0 {
		t.Errorf("nothing closed this quarter: %+v %v", empty, err)
	}

	won := mustRun[deal.Deal](t, e, c.owner, "deal.create", deal.CreateDealInput{PipelineID: p.ID, Title: "Won", Motion: deal.Motion{AmountMinor: i64(300)}})
	e.must(t, c.owner, "deal.win", deal.Target{DealID: won.ID})
	reason := e.lostReason(t, c.owner)
	for range 2 {
		lost := mustRun[deal.Deal](t, e, c.owner, "deal.create", deal.CreateDealInput{PipelineID: p.ID, Title: "Lost", Motion: deal.Motion{AmountMinor: i64(100)}})
		e.must(t, c.owner, "deal.lose", deal.LoseDealInput{DealID: lost.ID, LostReasonID: reason})
	}
	today := period.Today(time.Now(), time.UTC)
	in := report.WinLossInput{PeriodInput: report.PeriodInput{From: today.AddDays(-1).String(), To: today.AddDays(1).String()}, GroupBy: report.GroupOwner}
	in.Interval = period.Week

	rec := tracetest.NewSpanRecorder()
	ctx, span := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)).Tracer("test").Start(t.Context(), "request")
	r, err := reports.WinLoss(ctx, c.owner, &in)
	span.End()
	if err != nil {
		t.Fatal(err)
	}
	v := r.Total.Values
	if r.Total.Won != 1 || r.Total.Lost != 2 || text(r.Total.WinRate.Value) != "0.3333" || r.Total.WinRate.Numerator != 1 || r.Total.WinRate.Denominator != 3 ||
		len(v) != 1 || v[0].WonMinor != 300 || v[0].LostMinor != 200 || text(v[0].WinRateByValue.Value) != "0.6000" || *v[0].AverageWonMinor != 300 ||
		r.Total.SalesCycleDays.Deals != 1 || text(r.Total.SalesCycleDays.Median) != "0.0" || len(r.Rows) != 1 || r.Rows[0].Key.Name != "Olive" ||
		len(r.LostReasons) != 1 || *r.LostReasons[0].Key.ID != reason || r.LostReasons[0].Key.Name == "" || r.LostReasons[0].Count != 2 || r.LostReasons[0].Archived {
		t.Errorf("one won, two lost: %+v", r)
	}
	attrs := rec.Ended()[0].Attributes()
	if !slices.Contains(attrs, attribute.String("report.group_by", "owner")) || !slices.Contains(attrs, attribute.String("report.interval", "week")) ||
		!slices.Contains(attrs, attribute.Int("report.buckets", len(r.Series))) || len(attrs) != 4 {
		t.Errorf("span attributes %v", attrs)
	}
	for _, bad := range []report.WinLossInput{
		{GroupBy: report.GroupStage},
		{GroupBy: "week"},
		{IntervalInput: report.IntervalInput{Interval: "day"}},
		{PeriodInput: report.PeriodInput{To: "2027-01-01"}},
		{PeriodInput: report.PeriodInput{From: "2027-01-01", To: "2027-02-30"}},
		{PeriodInput: report.PeriodInput{From: "2027-02-01", To: "2027-01-31"}},
	} {
		_, err = reports.WinLoss(t.Context(), c.owner, &bad)
		wantError(t, err, command.Invalid(command.CodeInvalidInput, ""))
	}
	if _, err = reports.WinLoss(t.Context(), nil, &report.WinLossInput{}); err == nil {
		t.Error("a report without an actor")
	}
}

// A won/lost figure beyond 2^53-1 minor units is refused with 422 amount_out_of_range (docs/SPEC.md
// R-3.16.6): four deals won and one lost at deal.MaxAmountMinor (10^15) are answered exactly; six more
// won make the won sum 10^16, beyond.
func TestWinLossFigureOutOfRange(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	_, p := e.newLine(t, c.owner, "Big", "EUR", pipeline.TemplateGeneric)
	reason := e.lostReason(t, c.owner)
	closeDeal := func(win bool) {
		d := mustRun[deal.Deal](t, e, c.owner, "deal.create", deal.CreateDealInput{PipelineID: p.ID, Title: "Big", Motion: deal.Motion{AmountMinor: i64(deal.MaxAmountMinor)}})
		if win {
			e.must(t, c.owner, "deal.win", deal.Target{DealID: d.ID})
			return
		}
		e.must(t, c.owner, "deal.lose", deal.LoseDealInput{DealID: d.ID, LostReasonID: reason})
	}
	for range 4 {
		closeDeal(true)
	}
	closeDeal(false)
	r, err := e.reports.WinLoss(t.Context(), c.owner, &report.WinLossInput{})
	if err != nil || r.Total.Values[0].WonMinor != 4*deal.MaxAmountMinor || text(r.Total.Values[0].WinRateByValue.Value) != "0.8000" {
		t.Fatalf("four won, one lost at the largest value: %+v %v", r.Total, err)
	}
	for range 6 {
		closeDeal(true)
	}
	_, err = e.reports.WinLoss(t.Context(), c.owner, &report.WinLossInput{})
	wantError(t, err, command.Invalid(money.CodeOutOfRange, ""))
}

// Another workspace's deals never count in the won/lost report, and its line, pipeline or member
// named in a filter is not found.
func TestWinLossIsolation(t *testing.T) {
	e := newEnv(t)
	iso := e.newIsolation(t)
	e.must(t, iso.a.owner, "deal.win", deal.Target{DealID: iso.mine})
	e.must(t, iso.b.owner, "deal.win", deal.Target{DealID: iso.theirs})
	r, err := e.reports.WinLoss(t.Context(), iso.a.owner, &report.WinLossInput{})
	if err != nil || r.Total.Won != 1 || r.Total.Values[0].WonMinor != 10 {
		t.Errorf("a's report: %+v %v", r.Total, err)
	}
	iso.refusesForeign(t, func(f report.FilterInput) error {
		_, err := e.reports.WinLoss(t.Context(), iso.a.owner, &report.WinLossInput{FilterInput: f})
		return err
	})
}

// A won/lost report past its statement timeout fails with ErrTimeout (docs/SPEC.md R-3.16.6).
func TestWinLossTimeout(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	unlock := e.lockDeals(t)
	defer unlock()
	_, err := report.NewReader(e.store, report.WithTimeout(200*time.Millisecond)).WinLoss(t.Context(), c.owner, &report.WinLossInput{})
	if !errors.Is(err, report.ErrTimeout) {
		t.Errorf("a report waiting past its timeout: %v", err)
	}
}
