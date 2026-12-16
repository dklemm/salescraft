package report_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/report"
	"github.com/chaordic-io/crm/server/internal/report/model"
)

// dealFigures are the figures of the deals listed, as the model holds them: their count, the unpriced
// ones, and per currency and kind their values and, when weigh is set (open deals), weighted values.
func dealFigures(ds []deal.Deal, weigh bool) model.Figures {
	var out model.Figures
	for i := range ds {
		d := &ds[i]
		out.Count++
		if len(d.ValueIncomplete) > 0 {
			out.Unpriced++
		}
		if out.Money == nil {
			out.Money = map[model.Key]model.Amounts{}
		}
		kind := string(report.KindContract)
		if d.MotionType == pipeline.MotionSaaSSales {
			kind = string(report.KindARR)
		}
		k := model.Key{Currency: string(d.Currency), Kind: kind}
		a := out.Money[k]
		a.Total += d.ValueMinor
		if weigh {
			a.Weighted += d.WeightedValueMinor
		}
		out.Money[k] = a
	}
	return out
}

// behind reads the deals behind a figure for the drawn read, which must succeed, all of them (the
// worlds are far under MaxDeals), the largest value first; it answers the deals.
type behind func(label string, in report.DealsInput) []deal.Deal

func (e env) behind(t *rapid.T, reports *report.Reader, d *drawnRead) behind {
	return func(label string, in report.DealsInput) []deal.Deal {
		owner := in.Owner
		in.FilterInput = d.filter
		if owner != uuid.Nil {
			in.Owner = owner
		}
		r, err := reports.Deals(context.Background(), d.reader, &in)
		if err != nil {
			t.Fatalf("%s %+v: %v", label, in, err)
		}
		if r.Truncated || len(r.Deals) > report.MaxDeals {
			t.Fatalf("%s: truncated at %d deals", label, len(r.Deals))
		}
		for i := range r.Deals {
			if i > 0 && r.Deals[i].ValueMinor > r.Deals[i-1].ValueMinor {
				t.Fatalf("%s: not the largest value first: %d after %d", label, r.Deals[i].ValueMinor, r.Deals[i-1].ValueMinor)
			}
			if r.Deals[i].DeletedAt != nil || !d.reader.CanAccessLine(r.Deals[i].BusinessLineID) {
				t.Fatalf("%s: a deal deleted or of a line hidden from the reader: %+v", label, r.Deals[i])
			}
		}
		return r.Deals
	}
}

// same fails the test unless a figure equals the figures of the deals behind it.
func same(t *rapid.T, label string, figure, deals model.Figures) {
	t.Helper()
	if !reflect.DeepEqual(figure, deals) {
		t.Fatalf("%s:\n figure %+v\n deals  %+v", label, figure, deals)
	}
}

// Property (docs/SPEC.md R-3.16.12): on random workspaces with a history in time, for the owner and
// for a member with chosen lines, with every filter, period, interval and zone, the deals behind each
// figure are exactly the deals it counts: their count, unpriced count and per currency and kind their
// values (and weighted values, for open deals) are the figure's. Figures: the pipeline report's total,
// its rows by owner (the deals without an owner too) and each currency and kind alone; the forecast's
// won and open per bucket, overdue and undated; the won/lost report's won and lost and each lost
// reason; the funnel's cohort, its won deals and the deals that reached each stage. A filter naming a
// line or pipeline hidden from the reader, or none, is the same 404 as for the reports.
func TestDealsBehindEveryFigure(t *testing.T) {
	e := newEnv(t)
	reports := report.NewReader(e.store, report.WithClock(func() time.Time { return readAt }))
	rapid.Check(t, func(t *rapid.T) {
		w := e.newTimedWorld(t)
		d := w.drawRead(t, e)
		if d.wantErr != nil {
			_, err := reports.Deals(context.Background(), d.reader, &report.DealsInput{FilterInput: d.filter})
			wantError(t, err, d.wantErr)
			return
		}
		read := e.behind(t, reports, &d)
		tz := d.period.TZ

		groupBy := report.GroupNone
		if d.filter.Owner == uuid.Nil {
			groupBy = report.GroupOwner
		}
		pr, err := reports.Pipeline(context.Background(), d.reader, &report.PipelineInput{FilterInput: d.filter, GroupBy: groupBy})
		if err != nil {
			t.Fatal(err)
		}
		same(t, "pipeline total", figuresOf(&pr.Total), dealFigures(read("open", report.DealsInput{Status: deal.StatusOpen}), true))
		for i := range pr.Rows {
			row := &pr.Rows[i]
			in := report.DealsInput{Status: deal.StatusOpen, Unowned: row.Key.ID == nil}
			in.Owner = rowID(&row.Key)
			same(t, "pipeline row "+row.Key.Name, figuresOf(&row.DealFigures), dealFigures(read("owner", in), true))
		}
		for _, v := range pr.Total.Values {
			got := dealFigures(read("key", report.DealsInput{Status: deal.StatusOpen, Currency: string(v.Currency), Kind: v.Kind}), true)
			want := model.Amounts{Total: v.TotalMinor, Weighted: v.WeightedMinor}
			if len(got.Money) != 1 || got.Money[model.Key{Currency: string(v.Currency), Kind: string(v.Kind)}] != want {
				t.Fatalf("the open deals in %s %s: %+v, want %+v", v.Currency, v.Kind, got, want)
			}
		}

		fr, err := reports.Forecast(context.Background(), d.reader, &report.ForecastInput{FilterInput: d.filter, PeriodInput: d.period, IntervalInput: report.IntervalInput{Interval: d.interval}})
		if err != nil {
			t.Fatal(err)
		}
		for i := range fr.Buckets {
			b := &fr.Buckets[i]
			span := report.PeriodInput{From: b.From, To: b.To, TZ: tz}
			same(t, "won in "+b.From, closedOf(&b.Won), dealFigures(read("won", report.DealsInput{PeriodInput: span, When: report.WhenClosed, Status: deal.StatusWon}), false))
			same(t, "expected in "+b.From, figuresOf(&b.Open), dealFigures(read("expected", report.DealsInput{PeriodInput: span, When: report.WhenExpected}), true))
		}
		zone := report.PeriodInput{TZ: tz}
		same(t, "overdue", figuresOf(&fr.Overdue.DealFigures), dealFigures(read("overdue", report.DealsInput{PeriodInput: zone, When: report.WhenOverdue}), true))
		same(t, "undated", figuresOf(&fr.Undated.DealFigures), dealFigures(read("undated", report.DealsInput{PeriodInput: zone, When: report.WhenUndated}), true))

		wl, err := reports.WinLoss(context.Background(), d.reader, &report.WinLossInput{FilterInput: d.filter, PeriodInput: d.period})
		if err != nil {
			t.Fatal(err)
		}
		won := read("won", report.DealsInput{PeriodInput: d.period, When: report.WhenClosed, Status: deal.StatusWon})
		lost := read("lost", report.DealsInput{PeriodInput: d.period, When: report.WhenClosed, Status: deal.StatusLost})
		closed := read("closed", report.DealsInput{PeriodInput: d.period, When: report.WhenClosed})
		if len(won) != wl.Total.Won || len(lost) != wl.Total.Lost || len(closed) != len(won)+len(lost) {
			t.Fatalf("won/lost %d/%d, deals behind %d/%d of %d", wl.Total.Won, wl.Total.Lost, len(won), len(lost), len(closed))
		}
		wonMoney, lostMoney := dealFigures(won, false).Money, dealFigures(lost, false).Money
		for _, v := range wl.Total.Values {
			k := model.Key{Currency: string(v.Currency), Kind: string(v.Kind)}
			if wonMoney[k].Total != v.WonMinor || lostMoney[k].Total != v.LostMinor {
				t.Fatalf("won/lost in %v: %d/%d, deals behind %d/%d", k, v.WonMinor, v.LostMinor, wonMoney[k].Total, lostMoney[k].Total)
			}
		}
		for i := range wl.LostReasons {
			row := &wl.LostReasons[i]
			in := report.DealsInput{PeriodInput: d.period, When: report.WhenClosed, LostReason: rowID(&row.Key)}
			same(t, "lost for "+row.Key.Name, closedOf(&row.ClosedFigures), dealFigures(read("reason", in), false))
		}

		w.checkFunnelDeals(t, reports, &d, read)
	})
}

// checkFunnelDeals checks the deals behind the funnel of the filter's pipeline, or of a drawn pipeline
// the reader may see.
func (w *timedWorld) checkFunnelDeals(t *rapid.T, reports *report.Reader, d *drawnRead, read behind) {
	if d.filter.Pipeline == uuid.Nil {
		var seen []pipeline.Pipeline
		for i := range w.pipelines {
			if d.reader.CanAccessLine(w.pipelines[i].BusinessLineID) {
				seen = append(seen, w.pipelines[i])
			}
		}
		d.filter.Pipeline = rapid.SampledFrom(seen).Draw(t, "funnelPipeline").ID
	}
	cr, err := reports.Conversion(context.Background(), d.reader, &report.ConversionInput{FilterInput: d.filter, PeriodInput: d.period})
	if err != nil || cr.Funnel == nil {
		t.Fatalf("conversion: %v %+v", err, cr)
	}
	entered := report.DealsInput{PeriodInput: d.period, When: report.WhenEntered}
	cohort := read("cohort", entered)
	wonIn := entered
	wonIn.Status = deal.StatusWon
	if len(cohort) != cr.Funnel.Cohort || len(read("cohort won", wonIn)) != cr.Funnel.Won {
		t.Fatalf("cohort %d (won %d), deals behind %d", cr.Funnel.Cohort, cr.Funnel.Won, len(cohort))
	}
	for _, s := range cr.Funnel.Stages {
		in := entered
		in.ReachedStage = *s.Key.ID
		if got := read("reached", in); len(got) != s.Reached {
			t.Fatalf("reached %s: %d, deals behind %d", s.Key.Name, s.Reached, len(got))
		}
	}
}

// The deals behind a figure answer at most MaxDeals deals, the largest value first and the newest of
// equal values first, with truncated when there are more, and only then: exactly MaxDeals deals are
// not truncated (docs/SPEC.md R-3.16.12); each as GET /v1/deals lists it, its flags in the zone given.
func TestDealsBehindAFigureAreCapped(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	_, p := e.newLine(t, c.owner, "Many", "EUR", pipeline.TemplateGeneric)
	var first deal.Deal
	create := func(i int) {
		d := mustRun[deal.Deal](t, e, c.owner, "deal.create", deal.CreateDealInput{PipelineID: p.ID, Title: "Deal", Motion: deal.Motion{AmountMinor: i64(int64(i % 10))}})
		if i == 0 {
			first = d
		}
	}
	for i := range report.MaxDeals {
		create(i)
	}
	// Exactly MaxDeals deals: every one is listed, and nothing is left out.
	r, err := e.reports.Deals(t.Context(), c.owner, &report.DealsInput{})
	if err != nil || r.Truncated || len(r.Deals) != report.MaxDeals {
		t.Fatalf("exactly %d deals: truncated %v, %d deals, %v", report.MaxDeals, r.Truncated, len(r.Deals), err)
	}
	create(report.MaxDeals)
	r, err = e.reports.Deals(t.Context(), c.owner, &report.DealsInput{PeriodInput: report.PeriodInput{TZ: "Pacific/Chatham"}})
	if err != nil {
		t.Fatal(err)
	}
	if !r.Truncated || len(r.Deals) != report.MaxDeals || r.Deals[0].ValueMinor != 9 || r.Deals[report.MaxDeals-1].ValueMinor != 0 {
		t.Fatalf("truncated %v, %d deals, first %d, last %d", r.Truncated, len(r.Deals), r.Deals[0].ValueMinor, r.Deals[len(r.Deals)-1].ValueMinor)
	}
	// 21 deals are worth 0, the least; of them the oldest, the first created, is the one left out.
	for i := range r.Deals {
		if r.Deals[i].ID == first.ID {
			t.Fatalf("the oldest of the least valuable deals is listed")
		}
	}
	nine := 0
	for i := range r.Deals {
		if r.Deals[i].ValueMinor == 9 {
			nine++
			if i > 0 && r.Deals[i-1].ValueMinor == 9 && r.Deals[i-1].ID.String() < r.Deals[i].ID.String() {
				t.Fatalf("equal values not newest first: %s before %s", r.Deals[i-1].ID, r.Deals[i].ID)
			}
		}
	}
	if nine != 20 || r.Today == "" || r.Deals[0].Tags == nil {
		t.Fatalf("deals worth 9: %d; today %q; the first as listed: %+v", nine, r.Today, r.Deals[0])
	}
	r, err = e.reports.Deals(t.Context(), c.owner, &report.DealsInput{Status: deal.StatusWon})
	if err != nil || r.Truncated || len(r.Deals) != 0 {
		t.Fatalf("no won deal: %v %+v", err, r)
	}
}

// Deals in different currencies are listed by their amount in minor units, with no conversion: a JPY
// 3,000,000 deal (about EUR 18,000) before a EUR 25,000.00 one (2,500,000 minor units) (assumed
// 2026-12-16, not confirmed; docs/assumptions/reports.md, the question on ordering deals in different
// currencies; docs/SPEC.md R-3.16.12).
func TestDealsBehindAFigureAcrossCurrencies(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	_, p := e.newLine(t, c.owner, "Mixed", "EUR", pipeline.TemplateGeneric)
	eur := mustRun[deal.Deal](t, e, c.owner, "deal.create", deal.CreateDealInput{PipelineID: p.ID, Title: "Euros", Currency: "EUR", Motion: deal.Motion{AmountMinor: i64(2_500_000)}})
	jpy := mustRun[deal.Deal](t, e, c.owner, "deal.create", deal.CreateDealInput{PipelineID: p.ID, Title: "Yen", Currency: "JPY", Motion: deal.Motion{AmountMinor: i64(3_000_000)}})
	r, err := e.reports.Deals(t.Context(), c.owner, &report.DealsInput{})
	if err != nil || len(r.Deals) != 2 || r.Deals[0].ID != jpy.ID || r.Deals[1].ID != eur.ID {
		t.Fatalf("not by minor units across currencies: %v %+v", err, r.Deals)
	}
}

// The deals behind a figure refuse an input that contradicts itself (422 invalid_input) and a filter
// naming what does not exist, or what the reader may not see, alike (404): a line, pipeline, owner,
// stage, reached stage or lost reason (docs/SPEC.md R-3.16.12, R-2.6). Another workspace's deals never
// count.
func TestDealsBehindAFigureRefusals(t *testing.T) {
	e := newEnv(t)
	iso := e.newIsolation(t)
	iso.refusesForeign(t, func(f report.FilterInput) error {
		_, err := e.reports.Deals(t.Context(), iso.a.owner, &report.DealsInput{FilterInput: f})
		return err
	})
	r, err := e.reports.Deals(t.Context(), iso.a.owner, &report.DealsInput{})
	if err != nil || len(r.Deals) != 1 || r.Deals[0].ID != iso.mine {
		t.Fatalf("workspace a's deals: %v %+v", err, r.Deals)
	}

	c := iso.a
	line, p := e.newLine(t, c.owner, "Seen", "EUR", pipeline.TemplateGeneric)
	hiddenLine, hidden := e.newLine(t, c.owner, "Hidden", "EUR", pipeline.TemplateGeneric)
	other := e.newPipeline(t, c.owner, line, "Other", pipeline.TemplateGeneric)
	member := e.member(t, c.ws, "Max", command.RoleMember, line)
	_, theirs := e.newLine(t, iso.b.owner, "Theirs too", "EUR", pipeline.TemplateGeneric)

	invalid := command.Invalid(command.CodeInvalidInput, "")
	for name, c := range map[string]struct {
		in   report.DealsInput
		want *command.Error
	}{
		"a zone that is none":          {report.DealsInput{PeriodInput: report.PeriodInput{TZ: "Mars/Olympus"}}, invalid},
		"owner and unowned":            {report.DealsInput{FilterInput: report.FilterInput{Owner: member.ID}, Unowned: true}, invalid},
		"reachedStage without entered": {report.DealsInput{FilterInput: report.FilterInput{Pipeline: p.ID}, ReachedStage: p.Stages[0].ID}, invalid},
		"entered without pipeline":     {report.DealsInput{When: report.WhenEntered}, invalid},
		"closed and open":              {report.DealsInput{When: report.WhenClosed, Status: deal.StatusOpen}, invalid},
		"expected and won":             {report.DealsInput{When: report.WhenExpected, Status: deal.StatusWon}, invalid},
		"overdue and lost":             {report.DealsInput{When: report.WhenOverdue, Status: deal.StatusLost}, invalid},
		"a status that is none":        {report.DealsInput{Status: "pending"}, invalid},
		"a figure that is none":        {report.DealsInput{When: "someday"}, invalid},
		"a kind that is none":          {report.DealsInput{Kind: "mrr"}, invalid},
		"a currency that is none":      {report.DealsInput{Currency: "XYZ"}, invalid},
		"dates without when":           {report.DealsInput{PeriodInput: report.PeriodInput{From: "2026-01-01", To: "2026-01-31"}}, invalid},
		"dates with undated":           {report.DealsInput{When: report.WhenUndated, PeriodInput: report.PeriodInput{From: "2026-01-01", To: "2026-01-31"}}, invalid},
		"one date":                     {report.DealsInput{When: report.WhenClosed, PeriodInput: report.PeriodInput{From: "2026-01-01"}}, invalid},
		"a stage that is none":         {report.DealsInput{Stage: uuid.New()}, pipeline.ErrStageNotFound},
		"a stage of a hidden line":     {report.DealsInput{Stage: hidden.Stages[0].ID}, pipeline.ErrStageNotFound},
		"a stage of another workspace": {report.DealsInput{Stage: theirs.Stages[0].ID}, pipeline.ErrStageNotFound},
		"a reached stage of another":   {report.DealsInput{FilterInput: report.FilterInput{Pipeline: p.ID}, When: report.WhenEntered, ReachedStage: other.Stages[0].ID}, pipeline.ErrStageNotFound},
		"a lost reason that is none":   {report.DealsInput{LostReason: uuid.New()}, pipeline.ErrLostReasonNotFound},
		"a pipeline of a hidden line":  {report.DealsInput{FilterInput: report.FilterInput{Pipeline: hidden.ID}}, pipeline.ErrPipelineNotFound},
		"a hidden line with when":      {report.DealsInput{FilterInput: report.FilterInput{BusinessLine: hiddenLine}, When: report.WhenUndated}, pipeline.ErrBusinessLineNotFound},
	} {
		_, err := e.reports.Deals(t.Context(), member, &c.in)
		var ce *command.Error
		if !errors.As(err, &ce) || ce.Code != c.want.Code {
			t.Errorf("%s: %v, want %s", name, err, c.want.Code)
		}
	}

	// What the member may see: the stage and lost-reason filters choose by them.
	open := mustRun[deal.Deal](t, e, c.owner, "deal.create", deal.CreateDealInput{PipelineID: p.ID, StageID: &p.Stages[1].ID, Title: "Open", Motion: deal.Motion{AmountMinor: i64(5)}})
	lost := mustRun[deal.Deal](t, e, c.owner, "deal.create", deal.CreateDealInput{PipelineID: p.ID, Title: "Lost", Motion: deal.Motion{AmountMinor: i64(7)}})
	reason := e.lostReason(t, c.owner)
	e.must(t, c.owner, "deal.lose", deal.LoseDealInput{DealID: lost.ID, LostReasonID: reason})
	mustRun[deal.Deal](t, e, c.owner, "deal.create", deal.CreateDealInput{PipelineID: hidden.ID, Title: "Hidden", Motion: deal.Motion{AmountMinor: i64(9)}})
	for name, c := range map[string]struct {
		in   report.DealsInput
		want []uuid.UUID
	}{
		"every deal it may see": {report.DealsInput{}, []uuid.UUID{lost.ID, open.ID}},
		"by stage":              {report.DealsInput{Stage: p.Stages[1].ID}, []uuid.UUID{open.ID}},
		"by lost reason":        {report.DealsInput{LostReason: reason}, []uuid.UUID{lost.ID}},
		"unowned":               {report.DealsInput{Unowned: true}, nil},
	} {
		r, err := e.reports.Deals(t.Context(), member, &c.in)
		var got []uuid.UUID
		for i := range r.Deals {
			got = append(got, r.Deals[i].ID)
		}
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v %v, want %v", name, err, got, c.want)
		}
	}
}

// The deals behind a figure past its statement timeout fail with ErrTimeout (docs/SPEC.md R-3.16.6).
func TestDealsBehindAFigureTimeout(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	unlock := e.lockDeals(t)
	defer unlock()
	_, err := report.NewReader(e.store, report.WithTimeout(200*time.Millisecond)).Deals(t.Context(), c.owner, &report.DealsInput{})
	if !errors.Is(err, report.ErrTimeout) {
		t.Fatalf("error = %v, want ErrTimeout", err)
	}
}
