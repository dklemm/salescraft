package report_test

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/app"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/lead"
	"github.com/chaordic-io/crm/server/internal/money"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/report"
	"github.com/chaordic-io/crm/server/internal/report/model"
	"github.com/chaordic-io/crm/server/internal/report/period"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// clocked runs commands as crmd itself on a layer that dates each run at the time given (docs/SPEC.md
// §3.12, as crmd admin seed-demo dates its history): deals created, won, lost and reopened in the past.
type clocked struct {
	layer *command.Layer
	sys   *command.Actor
	at    time.Time
}

func (e env) clocked(ws uuid.UUID) *clocked {
	c := &clocked{sys: &command.Actor{Kind: command.ActorSystem, Workspace: ws}}
	c.layer = command.NewLayer(e.store, app.Commands(nil), command.WithDatedClock(func() time.Time { return c.at }))
	return c
}

// run runs the command dated at, which must succeed, and answers its output.
func (c *clocked) run(t fataler, at time.Time, name string, in any) any {
	t.Helper()
	c.at = at
	res, err := c.layer.Run(context.Background(), c.sys, name, in, command.Options{})
	if err != nil {
		t.Fatalf("%s at %s: %v", name, at, err)
	}
	return res.Output
}

// create creates a deal dated at and answers it.
func (c *clocked) create(t fataler, at time.Time, in *deal.CreateDealInput) deal.Deal {
	t.Helper()
	d, ok := c.run(t, at, "deal.create", *in).(deal.Deal)
	if !ok {
		t.Fatalf("deal.create answered no deal")
	}
	return d
}

// The window the timed worlds' history falls in, and the moment their reports are read at.
var (
	historyStart = time.Date(2025, time.September, 1, 0, 0, 0, 0, time.UTC)
	readAt       = time.Date(2026, time.April, 15, 10, 0, 0, 0, time.UTC)
	zones        = []string{"UTC", "Europe/Zurich", "America/New_York", "Pacific/Chatham", "Asia/Kolkata"}
)

// timedWorld is a random workspace (newShape) whose deals have a history in time: created, moved, won,
// lost, reopened, deleted and restored at drawn moments, some exactly at or a second either side of a
// month's first instant in the world's zone (DST changes included), with expected close dates or none.
type timedWorld struct {
	*world
	loc     *time.Location
	reasons []uuid.UUID
}

func (e env) newTimedWorld(t *rapid.T) *timedWorld {
	w := &timedWorld{world: e.newShape(t)}
	loc, err := time.LoadLocation(rapid.SampledFrom(zones).Draw(t, "zone"))
	if err != nil {
		t.Fatal(err)
	}
	w.loc = loc
	reasons, err := pipeline.NewReader(e.store).LostReasons(context.Background(), w.c.owner, false)
	if err != nil || len(reasons) < 2 {
		t.Fatalf("lost reasons: %v %v", reasons, err)
	}
	w.reasons = []uuid.UUID{reasons[0].ID, reasons[1].ID}
	var edges []time.Time
	for m := range 9 {
		first := period.Date{Year: 2025, Month: time.September, Day: 1}.AddMonths(m).Start(loc)
		edges = append(edges, first.Add(-time.Second), first, first.Add(time.Second))
	}
	c := e.clocked(w.c.ws)
	for range rapid.IntRange(2, 12).Draw(t, "deals") {
		w.timedDeal(t, c, edges)
	}
	for range rapid.IntRange(0, 5).Draw(t, "leads") {
		w.timedLead(t, e, c, edges)
	}
	return w
}

// timedLead adds a lead to a drawn line, created at a drawn moment with a drawn source (both set as
// fixtures: lead.create takes them from the clock and the actor), then qualified, disqualified,
// converted (a deal of the model, opened at a later moment), deleted, or left new.
func (w *timedWorld) timedLead(t *rapid.T, e env, c *clocked, edges []time.Time) {
	line := rapid.SampledFrom(w.lines).Draw(t, "leadLine")
	created, ok := c.run(t, readAt, "lead.create", lead.CreateLeadInput{BusinessLineID: line, Organisation: &contact.CreateOrganisationInput{Name: "Lead"}}).(lead.Lead)
	if !ok {
		t.Fatalf("lead.create answered no lead")
	}
	at := drawMoment(t, "leadAt", historyStart, edges)
	l := model.Lead{Line: line, Source: string(rapid.SampledFrom(lead.Sources).Draw(t, "source")), Status: "new", CreatedAt: at}
	e.setLead(t, w.c.ws, created.ID, at, l.Source)
	target := lead.LeadTarget{LeadID: created.ID}
	switch rapid.SampledFrom([]string{"new", "qualify", "disqualify", "convert", "delete"}).Draw(t, "leadOp") {
	case "qualify":
		c.run(t, at, "lead.qualify", target)
		l.Status = "qualified"
	case "disqualify":
		c.run(t, at, "lead.disqualify", lead.DisqualifyInput{LeadID: created.ID, Reason: "other"})
		l.Status = "disqualified"
	case "convert":
		convertAt := drawMoment(t, "convertAt", at, edges)
		out, cok := c.run(t, convertAt, "lead.convert", lead.ConvertInput{LeadID: created.ID}).(lead.ConvertedLead)
		if !cok {
			t.Fatalf("lead.convert answered no deal")
		}
		l.Status = "converted"
		d := tracked{Deal: model.Deal{
			ID: out.Deal.ID, Line: out.Deal.BusinessLineID, Pipeline: out.Deal.PipelineID, Stage: out.Deal.StageID, Motion: string(out.Deal.MotionType),
			Currency: string(out.Deal.Currency), Status: "open", CreatedAt: convertAt, Entries: []model.Entry{{Stage: out.Deal.StageID, At: convertAt}},
		}}
		if out.Deal.OwnerID != nil {
			d.Owner = *out.Deal.OwnerID
		}
		d.price(t)
		w.model.Deals = append(w.model.Deals, d.Deal)
	case "delete":
		c.run(t, at, "lead.delete", target)
		l.Deleted = true
	}
	w.model.Leads = append(w.model.Leads, l)
}

// setLead sets a lead's creation time and source, as a fixture.
func (e env) setLead(t fataler, ws, id uuid.UUID, at time.Time, source string) {
	t.Helper()
	err := e.store.WithTenant(context.Background(), ws, func(_ *db.Queries, tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), "UPDATE leads SET created_at = $1, source = $2 WHERE workspace_id = $3 AND id = $4", at, source, ws, id)
		return err
	})
	if err != nil {
		t.Fatalf("set the lead: %v", err)
	}
}

// drawMoment is a moment from at on, before readAt: often one of the edges.
func drawMoment(t *rapid.T, label string, from time.Time, edges []time.Time) time.Time {
	if rapid.IntRange(0, 2).Draw(t, label+"Edge") == 0 {
		if e := rapid.SampledFrom(edges).Draw(t, label); !e.Before(from) && e.Before(readAt) {
			return e
		}
	}
	span := int64(readAt.Sub(from) / time.Second)
	return from.Add(time.Duration(rapid.Int64Range(0, max(0, span-1)).Draw(t, label+"Seconds")) * time.Second)
}

// drawCloseDate is an expected close date between August 2025 and December 2026, or none.
func drawCloseDate(t *rapid.T) string {
	if rapid.IntRange(0, 3).Draw(t, "undated") == 0 {
		return ""
	}
	return period.Date{Year: 2025, Month: time.August, Day: 1}.AddDays(rapid.IntRange(0, 517).Draw(t, "closeDay")).String()
}

func (w *timedWorld) timedDeal(t *rapid.T, c *clocked, edges []time.Time) {
	p := w.pipelines[rapid.IntRange(0, len(w.pipelines)-1).Draw(t, "pipeline")]
	stage := p.Stages[rapid.IntRange(0, len(p.Stages)-1).Draw(t, "stage")]
	in := deal.CreateDealInput{PipelineID: p.ID, StageID: &stage.ID, Title: "Deal", Motion: drawMotion(t, p.MotionType), ExpectedCloseDate: drawCloseDate(t)}
	if rapid.Bool().Draw(t, "otherCurrency") {
		in.Currency = money.Code(rapid.SampledFrom([]string{"EUR", "USD"}).Draw(t, "currency"))
	}
	d := tracked{motion: in.Motion, Deal: model.Deal{
		Line: p.BusinessLineID, Pipeline: p.ID, Stage: stage.ID, Motion: string(p.MotionType), Status: "open", ExpectedClose: in.ExpectedCloseDate,
	}}
	switch rapid.IntRange(0, 2).Draw(t, "owner") {
	case 0:
		in.OwnerID, d.Owner = &w.c.owner.ID, w.c.owner.ID
	case 1:
		in.OwnerID, d.Owner = &w.mia.ID, w.mia.ID
	}
	at := drawMoment(t, "createdAt", historyStart, edges)
	created := c.create(t, at, &in)
	d.ID, d.CreatedAt, d.Currency = created.ID, at, string(created.Currency)
	d.Entries = []model.Entry{{Stage: stage.ID, At: at}}
	for range rapid.IntRange(1, 3).Draw(t, "ops") {
		at = drawMoment(t, "at", at, edges)
		w.timedStep(t, c, &d, at)
	}
	d.price(t)
	w.model.Deals = append(w.model.Deals, d.Deal)
}

// timedStep changes the deal at the moment as one command would: a move (within its pipeline or to
// another of its line and motion type), a win, a loss (for a drawn reason), a reopen, a new expected
// close date, a delete or a restore.
func (w *timedWorld) timedStep(t *rapid.T, c *clocked, d *tracked, at time.Time) {
	target := deal.Target{DealID: d.ID}
	switch {
	case d.Deleted:
		c.run(t, at, "deal.restore", target)
		d.Deleted = false
	case rapid.IntRange(0, 5).Draw(t, "delete") == 0:
		c.run(t, at, "deal.delete", target)
		d.Deleted = true
	case d.Status != "open":
		c.run(t, at, "deal.reopen", target)
		d.Status, d.ClosedAt, d.LostReason = "open", time.Time{}, uuid.Nil
	default:
		switch rapid.SampledFrom([]string{"win", "win", "lose", "date", "move", "move"}).Draw(t, "op") {
		case "move":
			w.timedMove(t, c, d, at)
		case "win":
			c.run(t, at, "deal.win", target)
			d.Status, d.ClosedAt = "won", at
		case "lose":
			reason := rapid.SampledFrom(w.reasons).Draw(t, "reason")
			c.run(t, at, "deal.lose", deal.LoseDealInput{DealID: d.ID, LostReasonID: reason})
			d.Status, d.ClosedAt, d.LostReason = "lost", at, reason
		default:
			date := drawCloseDate(t)
			c.run(t, at, "deal.update", deal.UpdateDealInput{DealID: d.ID, ExpectedCloseDate: &date})
			d.ExpectedClose = date
		}
	}
}

// timedMove moves the open deal at the moment to a drawn stage of a pipeline of its line and motion
// type: a stage change it enters, unless it is the stage it is in (a move within the column).
func (w *timedWorld) timedMove(t *rapid.T, c *clocked, d *tracked, at time.Time) {
	var to []pipeline.Pipeline
	for i := range w.pipelines {
		if p := &w.pipelines[i]; p.BusinessLineID == d.Line && string(p.MotionType) == d.Motion {
			to = append(to, *p)
		}
	}
	p := to[rapid.IntRange(0, len(to)-1).Draw(t, "toPipeline")]
	s := p.Stages[rapid.IntRange(0, len(p.Stages)-1).Draw(t, "toStage")]
	c.run(t, at, "deal.move", deal.MoveDealInput{DealID: d.ID, StageID: s.ID})
	if s.ID != d.Stage {
		d.Entries = append(d.Entries, model.Entry{Stage: s.ID, At: at})
	}
	d.Pipeline, d.Stage = p.ID, s.ID
}

// drawPeriod is a random period around the history (all of it, one of its months, or any up to 401
// days), in the world's zone or
// (sometimes) as given without a zone (UTC); the input, and the period and zone the test expects.
func (w *timedWorld) drawPeriod(t *rapid.T) (report.PeriodInput, period.Period) {
	start := period.Date{Year: 2025, Month: time.August, Day: 1}
	var from, to period.Date
	switch rapid.IntRange(0, 2).Draw(t, "periodKind") {
	case 0: // the whole history and after
		from, to = start, start.AddMonths(12).AddDays(-1)
	case 1: // a calendar month of the history
		from = start.AddMonths(rapid.IntRange(1, 9).Draw(t, "month"))
		to = from.AddMonths(1).AddDays(-1)
	default:
		from = start.AddDays(rapid.IntRange(0, 330).Draw(t, "from"))
		to = from.AddDays(rapid.IntRange(0, 400).Draw(t, "days"))
	}
	in := report.PeriodInput{From: from.String(), To: to.String(), TZ: w.loc.String()}
	loc := w.loc
	if rapid.IntRange(0, 4).Draw(t, "noZone") == 0 {
		in.TZ, loc = "", time.UTC
	}
	p, err := period.New(from, to, loc)
	if err != nil {
		t.Fatal(err)
	}
	return in, p
}

// spans are the period's buckets as the model takes them (one bucket, the period, without interval).
func spans(p *period.Period, iv period.Interval) []model.Span {
	if iv == "" {
		return []model.Span{{From: p.From.String(), To: p.To.String(), Start: p.Start.UTC(), End: p.End.UTC()}}
	}
	var out []model.Span
	for _, b := range p.Buckets(iv) {
		out = append(out, model.Span{From: b.From.String(), To: b.To.String(), Start: b.Start.UTC(), End: b.End.UTC()})
	}
	return out
}

// spansOf are the answered buckets as the model takes them.
func spansOf(bs []report.BucketSpan) []model.Span {
	out := make([]model.Span, len(bs))
	for i, b := range bs {
		out[i] = model.Span{From: b.From, To: b.To, Start: b.Start.UTC(), End: b.End.UTC()}
	}
	return out
}

// closedOf is closed figures as the model holds them (weighing nothing).
func closedOf(f *report.ClosedFigures) model.Figures {
	out := model.Figures{Count: f.Count, Unpriced: f.Unpriced}
	for _, v := range f.Values {
		if out.Money == nil {
			out.Money = map[model.Key]model.Amounts{}
		}
		out.Money[model.Key{Currency: string(v.Currency), Kind: string(v.Kind)}] = model.Amounts{Total: v.AmountMinor}
	}
	return out
}

// rowID is a row's group, uuid.Nil for the deals without an owner.
func rowID(k *report.RowKey) uuid.UUID {
	if k.ID == nil {
		return uuid.Nil
	}
	return *k.ID
}

func forecastOf(f *report.ForecastFigures) model.ForecastFigures {
	return model.ForecastFigures{Won: closedOf(&f.Won), Open: figuresOf(&f.Open)}
}

// forecastAsModel is the forecast as the model answers it.
func forecastAsModel(r *report.ForecastReport) model.Forecast {
	out := model.Forecast{
		Total: forecastOf(&r.Total), Overdue: figuresOf(&r.Overdue.DealFigures), Undated: figuresOf(&r.Undated.DealFigures),
		OverdueRows: map[uuid.UUID]model.Figures{}, UndatedRows: map[uuid.UUID]model.Figures{},
	}
	for i := range r.Buckets {
		b := model.ForecastBucket{ForecastFigures: forecastOf(&r.Buckets[i].ForecastFigures), Rows: map[uuid.UUID]model.ForecastFigures{}}
		for j := range r.Buckets[i].Rows {
			row := &r.Buckets[i].Rows[j]
			b.Rows[rowID(&row.Key)] = forecastOf(&row.ForecastFigures)
		}
		out.Buckets = append(out.Buckets, b)
	}
	for _, apart := range []struct {
		rows []report.PipelineRow
		to   map[uuid.UUID]model.Figures
	}{{r.Overdue.Rows, out.OverdueRows}, {r.Undated.Rows, out.UndatedRows}} {
		for i := range apart.rows {
			apart.to[rowID(&apart.rows[i].Key)] = figuresOf(&apart.rows[i].DealFigures)
		}
	}
	return out
}

func text(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func winLossFiguresOf(f *report.WinLossFigures) model.WinLossFigures {
	out := model.WinLossFigures{
		Won: f.Won, Lost: f.Lost, Unpriced: f.Unpriced, WinRate: text(f.WinRate.Value), Money: map[model.Key]model.WinLossMoney{},
		CycleDeals: f.SalesCycleDays.Deals, Median: text(f.SalesCycleDays.Median), Mean: text(f.SalesCycleDays.Mean),
	}
	for _, v := range f.Values {
		out.Money[model.Key{Currency: string(v.Currency), Kind: string(v.Kind)}] = model.WinLossMoney{
			Won: v.Won, Lost: v.Lost, WonMinor: v.WonMinor, LostMinor: v.LostMinor, ByValue: text(v.WinRateByValue.Value), Average: v.AverageWonMinor,
		}
	}
	return out
}

func winLossRowsOf(rows []report.WinLossRow) map[uuid.UUID]model.WinLossFigures {
	out := map[uuid.UUID]model.WinLossFigures{}
	for i := range rows {
		out[rowID(&rows[i].Key)] = winLossFiguresOf(&rows[i].WinLossFigures)
	}
	return out
}

// winLossAsModel is the won/lost report as the model answers it.
func winLossAsModel(r *report.WinLossReport) model.WinLoss {
	out := model.WinLoss{Total: winLossFiguresOf(&r.Total), Rows: winLossRowsOf(r.Rows), LostReasons: map[uuid.UUID]model.Figures{}}
	for i := range r.Series {
		b := &r.Series[i]
		out.Series = append(out.Series, model.WinLossBucket{WinLossFigures: winLossFiguresOf(&b.WinLossFigures), Rows: winLossRowsOf(b.Rows)})
	}
	for i := range r.LostReasons {
		out.LostReasons[rowID(&r.LostReasons[i].Key)] = closedOf(&r.LostReasons[i].ClosedFigures)
	}
	return out
}
