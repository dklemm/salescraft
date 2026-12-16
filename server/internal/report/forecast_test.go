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

// drawnRead is a random read of a report over a period: the reader and the scope the model reads for
// it, a filter and the refusal it must get, the period input and the period it names, an interval and
// a grouping.
type drawnRead struct {
	reader   *command.Actor
	scope    model.Scope
	filter   report.FilterInput
	wantErr  *command.Error
	period   report.PeriodInput
	p        period.Period
	interval period.Interval
	groupBy  report.GroupBy
}

func (w *timedWorld) drawRead(t *rapid.T, e env) drawnRead {
	var d drawnRead
	d.reader, d.scope = w.drawReader(t, e)
	d.filter, d.wantErr = w.drawFilter(t, d.reader)
	d.period, d.p = w.drawPeriod(t)
	d.interval = rapid.SampledFrom([]period.Interval{"", period.Week, period.Month, period.Quarter}).Draw(t, "interval")
	d.groupBy = rapid.SampledFrom([]report.GroupBy{"", report.GroupNone, report.GroupPipeline, report.GroupBusinessLine, report.GroupOwner}).Draw(t, "groupBy")
	return d
}

// drawReader is the owner (every line) or a member with chosen lines, and the scope the model reads.
func (w *timedWorld) drawReader(t *rapid.T, e env) (*command.Actor, model.Scope) {
	if rapid.Bool().Draw(t, "asMember") {
		chosen := rapid.SliceOfNDistinct(rapid.SampledFrom(w.lines), 1, len(w.lines), rapid.ID).Draw(t, "chosen")
		return e.member(t, w.c.ws, "Max", command.RoleMember, chosen...), model.Scope{Lines: chosen}
	}
	return w.c.owner, model.Scope{All: true}
}

// Property (docs/SPEC.md R-3.16.1-R-3.16.5, R-3.16.9, R-2.6; docs/assumptions/reports.md#a3, #a4):
// on random workspaces with a history in time (wins, losses, reopens, deletions, expected close dates,
// moments at the zone's month edges and across DST changes), the forecast equals the reference model
// field by field, for the owner and for a member with chosen lines, with every filter, grouping,
// interval and zone; its buckets are the period's (package period); a filter naming a line or pipeline
// hidden from the reader, or none, is the same 404 as a missing one. Invariants checked directly:
// buckets add up to the total, rows to their bucket and to overdue and undated; weighted ≤ total.
func TestForecastMatchesTheModel(t *testing.T) {
	e := newEnv(t)
	reports := report.NewReader(e.store, report.WithClock(func() time.Time { return readAt }))
	rapid.Check(t, func(t *rapid.T) {
		w := e.newTimedWorld(t)
		for range 3 {
			d := w.drawRead(t, e)
			reader, scope, f, wantErr, p := d.reader, d.scope, d.filter, d.wantErr, d.p
			in := report.ForecastInput{FilterInput: f, PeriodInput: d.period, IntervalInput: report.IntervalInput{Interval: d.interval}, GroupBy: d.groupBy}
			r, err := reports.Forecast(context.Background(), reader, &in)
			if wantErr != nil {
				wantError(t, err, wantErr)
				continue
			}
			if err != nil {
				t.Fatalf("forecast %+v: %v", in, err)
			}
			iv := in.Or(period.Month)
			today := period.Today(readAt, p.Loc).String()
			if r.Interval != iv || r.Today != today || !r.Period.Start.Equal(p.Start) || !r.Period.End.Equal(p.End) || r.Period.TZ != p.Loc.String() ||
				!reflect.DeepEqual(forecastSpans(&r), spans(&p, iv)) {
				t.Fatalf("forecast %+v: interval %s, today %s, period %+v, buckets %+v", in, r.Interval, r.Today, r.Period, forecastSpans(&r))
			}
			want := model.ForecastReport(&w.model, scope, model.Filter{BusinessLine: f.BusinessLine, Pipeline: f.Pipeline, Owner: f.Owner}, string(r.GroupBy), spans(&p, iv), today)
			if got := forecastAsModel(&r); !reflect.DeepEqual(got, want) {
				t.Fatalf("forecast %+v by %s:\n got  %+v\n want %+v", in, r.GroupBy, got, want)
			}
			checkForecast(t, &r)
		}
	})
}

// add adds f to sum.
func add(sum *model.Figures, f model.Figures) {
	sum.Count += f.Count
	sum.Unpriced += f.Unpriced
	for k, a := range f.Money {
		if sum.Money == nil {
			sum.Money = map[model.Key]model.Amounts{}
		}
		s := sum.Money[k]
		sum.Money[k] = model.Amounts{Total: s.Total + a.Total, Weighted: s.Weighted + a.Weighted}
	}
}

// checkForecast checks what holds of every forecast whatever the deals.
func checkForecast(t fataler, r *report.ForecastReport) {
	t.Helper()
	var won, open model.Figures
	for i := range r.Buckets {
		b := &r.Buckets[i]
		add(&won, closedOf(&b.Won))
		add(&open, figuresOf(&b.Open))
		if r.GroupBy == report.GroupNone && len(b.Rows) > 0 {
			t.Fatalf("rows without a grouping: %+v", b.Rows)
		}
		if len(b.Rows) > 0 {
			var rw, ro model.Figures
			for j := range b.Rows {
				add(&rw, closedOf(&b.Rows[j].Won))
				add(&ro, figuresOf(&b.Rows[j].Open))
			}
			if !reflect.DeepEqual(rw, closedOf(&b.Won)) || !reflect.DeepEqual(ro, figuresOf(&b.Open)) {
				t.Fatalf("bucket %s: rows %+v %+v, bucket %+v", b.From, rw, ro, b.ForecastFigures)
			}
		}
		for _, v := range b.Open.Values {
			if v.WeightedMinor > v.TotalMinor || v.WeightedMinor < 0 {
				t.Fatalf("weighted %d of %d", v.WeightedMinor, v.TotalMinor)
			}
		}
		if i > 0 && !r.Buckets[i-1].End.Equal(b.Start) {
			t.Fatalf("buckets not contiguous: %+v", r.Buckets)
		}
	}
	if !reflect.DeepEqual(won, closedOf(&r.Total.Won)) || !reflect.DeepEqual(open, figuresOf(&r.Total.Open)) {
		t.Fatalf("the buckets add up to %+v %+v, the total is %+v", won, open, r.Total)
	}
	for _, apart := range []*report.ForecastApart{&r.Overdue, &r.Undated} {
		if r.GroupBy == report.GroupNone {
			continue
		}
		var sum model.Figures
		for i := range apart.Rows {
			add(&sum, figuresOf(&apart.Rows[i].DealFigures))
		}
		if !reflect.DeepEqual(sum, figuresOf(&apart.DealFigures)) {
			t.Fatalf("rows %+v, figures %+v", sum, apart.DealFigures)
		}
	}
}

// The forecast's answer: the default period (this quarter in tz) and interval (month), today in tz,
// the buckets of the period with the partial ones marked; its refusals: a grouping by stage or that is
// none, an interval that is none, a period the rules refuse (docs/SPEC.md R-3.16.5), 422 invalid_input;
// a reader without an actor, a failure. The request's span gets the grouping, interval, bucket and row
// counts, nothing else.
func TestForecastAnswer(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	_, p := e.newLine(t, c.owner, "Partners", "EUR", pipeline.TemplateGeneric)
	mustRun[deal.Deal](t, e, c.owner, "deal.create", deal.CreateDealInput{PipelineID: p.ID, Title: "A", Motion: deal.Motion{AmountMinor: i64(100)}, ExpectedCloseDate: "2027-02-14"})
	now := time.Date(2027, time.January, 31, 23, 30, 0, 0, time.UTC) // 1 February in Zurich
	reports := report.NewReader(e.store, report.WithClock(func() time.Time { return now }))

	rec := tracetest.NewSpanRecorder()
	ctx, span := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)).Tracer("test").Start(t.Context(), "request")
	r, err := reports.Forecast(ctx, c.owner, &report.ForecastInput{PeriodInput: report.PeriodInput{TZ: "Europe/Zurich"}, GroupBy: report.GroupOwner})
	span.End()
	if err != nil {
		t.Fatal(err)
	}
	if r.Today != "2027-02-01" || r.Period.From != "2027-01-01" || r.Period.To != "2027-03-31" || r.Interval != period.Month || len(r.Buckets) != 3 ||
		r.Buckets[1].From != "2027-02-01" || r.Buckets[1].Open.Count != 1 || len(r.Buckets[1].Rows) != 1 || r.Buckets[1].Rows[0].Key.Name != "Olive" {
		t.Errorf("this quarter in Zurich: %+v", r)
	}
	attrs := rec.Ended()[0].Attributes()
	for _, a := range []attribute.KeyValue{
		attribute.String("report.group_by", "owner"), attribute.String("report.interval", "month"), attribute.Int("report.buckets", 3), attribute.Int("report.rows", 1),
	} {
		if !slices.Contains(attrs, a) {
			t.Errorf("span attributes %v, want %v", attrs, a)
		}
	}
	if len(attrs) != 4 {
		t.Errorf("span attributes %v", attrs)
	}

	r, err = reports.Forecast(t.Context(), c.owner, &report.ForecastInput{PeriodInput: report.PeriodInput{From: "2027-01-15", To: "2027-02-20"}, IntervalInput: report.IntervalInput{Interval: period.Week}})
	if err != nil || r.Period.TZ != "UTC" || len(r.Buckets) != 6 || !r.Buckets[0].Partial || r.Buckets[0].From != "2027-01-15" || r.Buckets[1].Partial ||
		r.Buckets[1].From != "2027-01-18" || !r.Buckets[5].Partial || r.Buckets[5].To != "2027-02-20" || r.Buckets[4].Open.Count != 1 {
		t.Errorf("weeks: %+v %v", r, err)
	}
	for _, in := range []report.ForecastInput{
		{GroupBy: report.GroupStage},
		{GroupBy: "week"},
		{IntervalInput: report.IntervalInput{Interval: "day"}},
		{PeriodInput: report.PeriodInput{From: "2027-01-01"}},
		{PeriodInput: report.PeriodInput{From: "2027-02-01", To: "2027-01-01"}},
		{PeriodInput: report.PeriodInput{From: "2027-01-01", To: "2032-01-01"}},
		{PeriodInput: report.PeriodInput{TZ: "Mars/Olympus"}},
	} {
		_, err = reports.Forecast(t.Context(), c.owner, &in)
		wantError(t, err, command.Invalid(command.CodeInvalidInput, ""))
	}
	if _, err = reports.Forecast(t.Context(), nil, &report.ForecastInput{}); err == nil {
		t.Error("a forecast without an actor")
	}
}

// Another workspace's deals never count in the forecast, and its line, pipeline or member named in a
// filter is not found.
func TestForecastIsolation(t *testing.T) {
	e := newEnv(t)
	iso := e.newIsolation(t)
	r, err := e.reports.Forecast(t.Context(), iso.a.owner, &report.ForecastInput{})
	if err != nil || r.Undated.Count != 1 || r.Undated.Values[0].TotalMinor != 10 {
		t.Errorf("a's forecast: %+v %v", r.Undated, err)
	}
	iso.refusesForeign(t, func(f report.FilterInput) error {
		_, err := e.reports.Forecast(t.Context(), iso.a.owner, &report.ForecastInput{FilterInput: f})
		return err
	})
}

// A forecast past its statement timeout fails with ErrTimeout (docs/SPEC.md R-3.16.6).
func TestForecastTimeout(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	unlock := e.lockDeals(t)
	defer unlock()
	_, err := report.NewReader(e.store, report.WithTimeout(200*time.Millisecond)).Forecast(t.Context(), c.owner, &report.ForecastInput{})
	if !errors.Is(err, report.ErrTimeout) {
		t.Errorf("a forecast waiting past its timeout: %v", err)
	}
}

// forecastSpans are the forecast's buckets as the model takes them.
func forecastSpans(r *report.ForecastReport) []model.Span {
	bs := make([]report.BucketSpan, len(r.Buckets))
	for i := range r.Buckets {
		bs[i] = r.Buckets[i].BucketSpan
	}
	return spansOf(bs)
}

// A forecast figure beyond 2^53-1 minor units is 422 amount_out_of_range (docs/SPEC.md R-3.16.6),
// whether it is the won value of a bucket or the open value of a bucket, of the overdue deals or of
// the undated ones: nine deals at the largest amount are answered exactly, a tenth is refused.
func TestForecastFigureOutOfRange(t *testing.T) {
	e := newEnv(t)
	now := time.Now().UTC()
	reports := report.NewReader(e.store, report.WithClock(func() time.Time { return now }))
	in := report.ForecastInput{
		PeriodInput:   report.PeriodInput{From: now.AddDate(-1, 0, 0).Format(time.DateOnly), To: now.AddDate(1, 0, 0).Format(time.DateOnly)},
		IntervalInput: report.IntervalInput{Interval: period.Quarter},
	}
	today := now.Format(time.DateOnly)
	for _, tc := range []struct {
		name     string
		expected string
		win      bool
		figure   func(r *report.ForecastReport) int64
	}{
		{name: "won", win: true, figure: func(r *report.ForecastReport) int64 { return r.Total.Won.Values[0].AmountMinor }},
		{name: "open", expected: today, figure: func(r *report.ForecastReport) int64 { return r.Total.Open.Values[0].TotalMinor }},
		{name: "overdue", expected: now.AddDate(0, 0, -10).Format(time.DateOnly), figure: func(r *report.ForecastReport) int64 { return r.Overdue.Values[0].TotalMinor }},
		{name: "undated", figure: func(r *report.ForecastReport) int64 { return r.Undated.Values[0].TotalMinor }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := e.newCast(t)
			_, p := e.newLine(t, c.owner, "Big", "EUR", pipeline.TemplateGeneric)
			add := func() {
				d := mustRun[deal.Deal](t, e, c.owner, "deal.create", deal.CreateDealInput{PipelineID: p.ID, Title: "Big", Motion: deal.Motion{AmountMinor: i64(deal.MaxAmountMinor)}, ExpectedCloseDate: tc.expected})
				if tc.win {
					e.must(t, c.owner, "deal.win", deal.Target{DealID: d.ID})
				}
			}
			for range 9 {
				add()
			}
			r, err := reports.Forecast(t.Context(), c.owner, &in)
			if err != nil || tc.figure(&r) != 9*deal.MaxAmountMinor {
				t.Fatalf("nine deals at the largest amount: %v", err)
			}
			add()
			_, err = reports.Forecast(t.Context(), c.owner, &in)
			wantError(t, err, command.Invalid(money.CodeOutOfRange, ""))
		})
	}
}
