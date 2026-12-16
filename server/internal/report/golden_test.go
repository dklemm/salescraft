package report_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/money"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/report"
	"github.com/chaordic-io/crm/server/internal/report/period"
)

// golden is the hand-built workspace of the golden cases (docs/SPEC.md §3.16, worked examples):
//
//   - Consulting (EUR), consulting pipeline "Consulting", stages at 10, 20, 50, 70 and 90 %:
//     C1 fixed fee 12,000.00 in stage 3; C2 1,250.00 a day × 12.5 days in stage 2; C3 a retainer of
//     3,333.33 × 6 months in stage 4, owned by Mia; C4 a day rate without its days (unpriced) in stage
//     1; C5 a fixed fee of 5,000.00 in stage 1, deleted; C6 a fixed fee of 2,500.00 in stage 5, won
//     and reopened; C7 won and C8 lost (closed, not in the pipeline).
//   - Consulting's generic pipeline "Workshops", stages at 10, 20, 40, 60 and 80 %: G1 750.50 in stage
//     3 and G2 0.85 in stage 1, both without an owner.
//   - Product X (CHF), SaaS pipeline "Product X", stages at 10, 25, 40, 60 and 80 %: S1 an MRR of
//     1,234.55 CHF in stage 2; S2 an MRR of 999.99 EUR in stage 3; S3 an MRR of 50.00 CHF created in
//     stage 1 and moved to stage 4 of a second SaaS pipeline, "Expansion".
//
// Everything else is owned by Olive, who created it.
type golden struct {
	c                            cast
	mia                          *command.Actor
	consulting, product          uuid.UUID
	consultingP, workshops, saas pipeline.Pipeline
	expansion                    pipeline.Pipeline
}

func (e env) newGolden(t *testing.T) golden {
	t.Helper()
	g := golden{c: e.newCast(t)}
	g.mia = e.member(t, g.c.ws, "Mia", command.RoleMember)
	g.consulting, g.consultingP = e.newLine(t, g.c.owner, "Consulting", "EUR", pipeline.TemplateConsulting)
	g.workshops = e.newPipeline(t, g.c.owner, g.consulting, "Workshops", pipeline.TemplateGeneric)
	g.product, g.saas = e.newLine(t, g.c.owner, "Product X", "CHF", pipeline.TemplateSaaSSales)
	g.expansion = e.newPipeline(t, g.c.owner, g.product, "Expansion", pipeline.TemplateSaaSSales)
	lost := e.lostReason(t, g.c.owner)

	create := func(p *pipeline.Pipeline, stage int, m deal.Motion, opts ...func(*deal.CreateDealInput)) uuid.UUID {
		in := deal.CreateDealInput{PipelineID: p.ID, StageID: &p.Stages[stage-1].ID, Title: "Deal", Motion: m}
		for _, o := range opts {
			o(&in)
		}
		return mustRun[deal.Deal](t, e, g.c.owner, "deal.create", in).ID
	}
	byMia := func(in *deal.CreateDealInput) { in.OwnerID = &g.mia.ID }
	inEUR := func(in *deal.CreateDealInput) { in.Currency = "EUR" }
	unowned := func(id uuid.UUID) {
		e.must(t, g.c.owner, "deal.update", deal.UpdateDealInput{DealID: id, OwnerID: &uuid.Nil})
	}
	units := money.MustDecimal("12.5")
	months := 6

	create(&g.consultingP, 3, deal.Motion{FeeType: deal.FeeFixed, FixedFeeMinor: i64(1_200_000)})
	create(&g.consultingP, 2, deal.Motion{FeeType: deal.FeeTimeAndMaterials, RateMinor: i64(125_000), RateUnit: deal.RateDay, EstimatedUnits: &units})
	create(&g.consultingP, 4, deal.Motion{FeeType: deal.FeeRetainer, MonthlyFeeMinor: i64(333_333), RetainerMonths: &months}, byMia)
	create(&g.consultingP, 1, deal.Motion{FeeType: deal.FeeTimeAndMaterials, RateMinor: i64(100_000), RateUnit: deal.RateDay})
	c5 := create(&g.consultingP, 1, deal.Motion{FeeType: deal.FeeFixed, FixedFeeMinor: i64(500_000)})
	e.must(t, g.c.owner, "deal.delete", deal.Target{DealID: c5})
	c6 := create(&g.consultingP, 5, deal.Motion{FeeType: deal.FeeFixed, FixedFeeMinor: i64(250_000)})
	e.must(t, g.c.owner, "deal.win", deal.Target{DealID: c6})
	e.must(t, g.c.owner, "deal.reopen", deal.Target{DealID: c6})
	c7 := create(&g.consultingP, 5, deal.Motion{FeeType: deal.FeeFixed, FixedFeeMinor: i64(900_000)})
	e.must(t, g.c.owner, "deal.win", deal.Target{DealID: c7})
	c8 := create(&g.consultingP, 3, deal.Motion{FeeType: deal.FeeFixed, FixedFeeMinor: i64(400_000)})
	e.must(t, g.c.owner, "deal.lose", deal.LoseDealInput{DealID: c8, LostReasonID: lost})

	unowned(create(&g.workshops, 3, deal.Motion{AmountMinor: i64(75_050)}))
	unowned(create(&g.workshops, 1, deal.Motion{AmountMinor: i64(85)}))

	create(&g.saas, 2, deal.Motion{MRRMinor: i64(123_455)})
	create(&g.saas, 3, deal.Motion{MRRMinor: i64(99_999)}, inEUR)
	s3 := create(&g.saas, 1, deal.Motion{MRRMinor: i64(5_000)})
	e.must(t, g.c.owner, "deal.move", deal.MoveDealInput{DealID: s3, StageID: g.expansion.Stages[3].ID})
	return g
}

// fig is DealFigures written short: count, unpriced, values.
func fig(count, unpriced int, values ...report.MoneyFigure) report.DealFigures {
	if values == nil {
		values = []report.MoneyFigure{}
	}
	return report.DealFigures{Count: count, Unpriced: unpriced, Values: values}
}

func val(currency string, kind report.Kind, total, weighted int64) report.MoneyFigure {
	return report.MoneyFigure{Currency: money.Code(currency), Kind: kind, TotalMinor: total, WeightedMinor: weighted}
}

// The pipeline report of the golden workspace, every figure worked by hand: unpriced deals counted and
// adding 0 (docs/SPEC.md R-3.16.2), ARR apart from contract values (R-3.16.3), weighted per deal
// (R-3.16.4), rows by R-3.16.7; the worked example of docs/SPEC.md §3.16.
func TestGoldenPipeline(t *testing.T) {
	e := newEnv(t)
	g := e.newGolden(t)
	const arr, contract = report.KindARR, report.KindContract

	// Every deal's value and weighted value (value × probability, rounded half to even):
	//   C1  1,200,000 × 50 %  =   600,000
	//   C2  125,000 × 12.5 = 1,562,500 × 20 % = 312,500
	//   C3  333,333 × 6 = 1,999,998 × 70 % = 1,399,998.6 → 1,399,999
	//   C4  unpriced: 0 × 10 % = 0
	//   C6  250,000 × 90 % = 225,000 (reopened: open again, counted)
	//   G1  75,050 × 40 % = 30,020
	//   G2  85 × 10 % = 8.5 → 8 (half to even)
	//   S1  123,455 × 12 = 1,481,460 CHF ARR × 25 % = 370,365
	//   S2  99,999 × 12 = 1,199,988 EUR ARR × 40 % = 479,995.2 → 479,995
	//   S3  5,000 × 12 = 60,000 CHF ARR × 60 % (Expansion's stage 4) = 36,000
	// C5 (deleted), C7 (won) and C8 (lost) are not open deals.
	//
	// EUR contract: 1,200,000 + 1,562,500 + 1,999,998 + 0 + 250,000 + 75,050 + 85 = 5,087,633;
	//               600,000 + 312,500 + 1,399,999 + 0 + 225,000 + 30,020 + 8 = 2,567,527.
	// CHF ARR: 1,481,460 + 60,000 = 1,541,460; 370,365 + 36,000 = 406,365. EUR ARR: S2 alone.
	total := fig(10, 1, val("CHF", arr, 1_541_460, 406_365), val("EUR", arr, 1_199_988, 479_995), val("EUR", contract, 5_087_633, 2_567_527))

	byLine := e.pipelineReport(t, g.c.owner, &report.PipelineInput{GroupBy: report.GroupBusinessLine})
	wantRows(t, "by line", &byLine, total, []row{
		{"Consulting", fig(7, 1, val("EUR", contract, 5_087_633, 2_567_527))},
		{"Product X", fig(3, 0, val("CHF", arr, 1_541_460, 406_365), val("EUR", arr, 1_199_988, 479_995))},
	})

	// By pipeline: Consulting's "Consulting" (C1-C4, C6) and "Workshops" (G1, G2), then Product X's
	// "Product X" (S1, S2) and "Expansion" (S3).
	byPipeline := e.pipelineReport(t, g.c.owner, &report.PipelineInput{})
	wantRows(t, "by pipeline", &byPipeline, total, []row{
		// Consulting: C1, C2, C3, C4 and C6, as above without G1 and G2.
		{"Consulting", fig(5, 1, val("EUR", contract, 5_012_498, 2_537_499))},
		{"Workshops", fig(2, 0, val("EUR", contract, 75_135, 30_028))},
		{"Product X", fig(2, 0, val("CHF", arr, 1_481_460, 370_365), val("EUR", arr, 1_199_988, 479_995))},
		{"Expansion", fig(1, 0, val("CHF", arr, 60_000, 36_000))},
	})

	// By owner: Mia has C3; Olive C1, C2, C4, C6, S1-S3; nobody G1 and G2 (last).
	// Olive's EUR contract: 1,200,000 + 1,562,500 + 0 + 250,000 = 3,012,500; 600,000 + 312,500 + 225,000 = 1,137,500.
	byOwner := e.pipelineReport(t, g.c.owner, &report.PipelineInput{GroupBy: report.GroupOwner})
	wantRows(t, "by owner", &byOwner, total, []row{
		{"Mia", fig(1, 0, val("EUR", contract, 1_999_998, 1_399_999))},
		{"Olive", fig(7, 1, val("CHF", arr, 1_541_460, 406_365), val("EUR", arr, 1_199_988, 479_995), val("EUR", contract, 3_012_500, 1_137_500))},
		{"", fig(2, 0, val("EUR", contract, 75_135, 30_028))},
	})

	// By stage, every stage of the pipeline in order, the empty ones too.
	stages := e.pipelineReport(t, g.c.owner, &report.PipelineInput{FilterInput: report.FilterInput{Pipeline: g.consultingP.ID}})
	wantRows(t, "Consulting by stage", &stages, fig(5, 1, val("EUR", contract, 5_012_498, 2_537_499)), []row{
		{g.consultingP.Stages[0].Name, fig(1, 1, val("EUR", contract, 0, 0))},
		{g.consultingP.Stages[1].Name, fig(1, 0, val("EUR", contract, 1_562_500, 312_500))},
		{g.consultingP.Stages[2].Name, fig(1, 0, val("EUR", contract, 1_200_000, 600_000))},
		{g.consultingP.Stages[3].Name, fig(1, 0, val("EUR", contract, 1_999_998, 1_399_999))},
		{g.consultingP.Stages[4].Name, fig(1, 0, val("EUR", contract, 250_000, 225_000))},
	})
	expansion := e.pipelineReport(t, g.c.owner, &report.PipelineInput{FilterInput: report.FilterInput{Pipeline: g.expansion.ID}})
	wantRows(t, "Expansion by stage", &expansion, fig(1, 0, val("CHF", arr, 60_000, 36_000)), []row{
		{g.expansion.Stages[0].Name, fig(0, 0)},
		{g.expansion.Stages[1].Name, fig(0, 0)},
		{g.expansion.Stages[2].Name, fig(0, 0)},
		{g.expansion.Stages[3].Name, fig(1, 0, val("CHF", arr, 60_000, 36_000))},
		{g.expansion.Stages[4].Name, fig(0, 0)},
	})

	// Filters narrow: Mia's deals of Consulting; a member who may see only Product X sees its 3 deals
	// and nothing of Consulting, which does not exist for them.
	mias := e.pipelineReport(t, g.c.owner, &report.PipelineInput{GroupBy: report.GroupNone, FilterInput: report.FilterInput{BusinessLine: g.consulting, Owner: g.mia.ID}})
	wantRows(t, "Mia in Consulting", &mias, fig(1, 0, val("EUR", contract, 1_999_998, 1_399_999)), nil)
	productOnly := e.member(t, g.c.ws, "Max", command.RoleMember, g.product)
	maxs := e.pipelineReport(t, productOnly, &report.PipelineInput{GroupBy: report.GroupNone})
	wantRows(t, "Max", &maxs, fig(3, 0, val("CHF", arr, 1_541_460, 406_365), val("EUR", arr, 1_199_988, 479_995)), nil)
	_, err := e.reports.Pipeline(t.Context(), productOnly, &report.PipelineInput{FilterInput: report.FilterInput{BusinessLine: g.consulting}})
	wantError(t, err, pipeline.ErrBusinessLineNotFound)
	_, err = e.reports.Pipeline(t.Context(), productOnly, &report.PipelineInput{FilterInput: report.FilterInput{Pipeline: g.workshops.ID}})
	wantError(t, err, pipeline.ErrPipelineNotFound)
}

// row is a row's name and figures.
type row struct {
	name string
	f    report.DealFigures
}

func wantRows(t *testing.T, what string, r *report.PipelineReport, total report.DealFigures, rows []row) {
	t.Helper()
	if !reflect.DeepEqual(r.Total, total) {
		t.Errorf("%s: total %+v, want %+v", what, r.Total, total)
	}
	if len(r.Rows) != len(rows) {
		t.Fatalf("%s: %d rows %+v, want %d", what, len(r.Rows), r.Rows, len(rows))
	}
	for i, w := range rows {
		if got := r.Rows[i]; got.Key.Name != w.name || !reflect.DeepEqual(got.DealFigures, w.f) {
			t.Errorf("%s: row %d %q %+v, want %q %+v", what, i, got.Key.Name, got.DealFigures, w.name, w.f)
		}
	}
}

// goldenPeriods is the hand-built workspace of the forecast's and won/lost golden cases (docs/SPEC.md
// §3.16, worked examples), its history dated by crmd itself; read on 16 November 2026 in Zurich
// (CET, UTC+1 since 25 October). Line Consulting (EUR, consulting pipeline at 10, 20, 50, 70, 90 %),
// line Product X (CHF, SaaS pipeline at 10, 25, 40, 60, 80 %); everything owned by Olive but W2 (Mia).
// Times are UTC.
//
// Open:   F1 fixed 12,000.00, stage 3, expected 2026-11-20;  F2 fixed 8,000.00, stage 4, 2026-12-05;
//
//	F3 fixed 3,000.00, stage 2, 2026-11-10 (overdue);  F4 1,000.00 a day × 2.5 days, stage 1,
//	no date;  F5 fixed 5,000.00, stage 3, 2027-01-15 (after the period);  F6 fixed 4,000.00,
//	2026-11-25, deleted;  S1 MRR 1,000.00 CHF (ARR 12,000.00), stage 2, 2026-12-24.
//
// Won:    W0 fixed 1,500.00 created 09-01 22:00, won 09-30 22:00 (1 October 00:00 in Zurich: Q4);
//
//	OLD fixed 900.00 created 09-01 22:00, won 09-30 21:59:59 (Q3);  W1 fixed 10,000.00 created
//	08-03 07:00, won 10-13 07:00;  W2 fixed 6,000.00 created 09-01 10:00, won 11-02 22:00;
//	W3 fixed 2,000.00 created 10-01 00:00, won 10-31 23:30 (1 November 00:30 in Zurich, October in
//	UTC);  S2 MRR 500.00 CHF (ARR 6,000.00) created 11-01 00:00, won 11-20 12:00.
//
// Lost:   L1 fixed 7,000.00 lost 10-20 (reason R1);  L2 fixed 1,000.00 lost 12-01 (R2, archived
//
//	afterwards);  L3 a day rate without its days (unpriced) lost 11-03 (R1);  RW fixed 3,000.00
//	won 10-05, reopened 10-06, lost 11-10 (R1);  S3 MRR 250.00 EUR (ARR 3,000.00 EUR) lost 12-10 (R1).
type goldenPeriods struct {
	c        cast
	mia      *command.Actor
	r1, r2   uuid.UUID
	reports  *report.Reader
	consult  pipeline.Pipeline
	product  pipeline.Pipeline
	products uuid.UUID
}

func (e env) newGoldenPeriods(t *testing.T) goldenPeriods {
	t.Helper()
	g := goldenPeriods{c: e.newCast(t)}
	g.mia = e.member(t, g.c.ws, "Mia", command.RoleMember)
	_, g.consult = e.newLine(t, g.c.owner, "Consulting", "EUR", pipeline.TemplateConsulting)
	g.products, g.product = e.newLine(t, g.c.owner, "Product X", "CHF", pipeline.TemplateSaaSSales)
	reasons, err := pipeline.NewReader(e.store).LostReasons(t.Context(), g.c.owner, false)
	if err != nil || len(reasons) < 2 {
		t.Fatalf("lost reasons %v %v", reasons, err)
	}
	g.r1, g.r2 = reasons[0].ID, reasons[1].ID
	g.reports = report.NewReader(e.store, report.WithClock(func() time.Time { return time.Date(2026, time.November, 16, 9, 0, 0, 0, time.UTC) }))

	c := e.clocked(g.c.ws)
	utc := func(month time.Month, day, hour, minute, second int) time.Time {
		return time.Date(2026, month, day, hour, minute, second, 0, time.UTC)
	}
	created := utc(time.July, 1, 8, 0, 0)
	create := func(at time.Time, p *pipeline.Pipeline, stage int, closeDate string, m deal.Motion, opts ...func(*deal.CreateDealInput)) uuid.UUID {
		in := deal.CreateDealInput{PipelineID: p.ID, StageID: &p.Stages[stage-1].ID, Title: "Deal", Motion: m, ExpectedCloseDate: closeDate, OwnerID: &g.c.owner.ID}
		for _, o := range opts {
			o(&in)
		}
		return c.create(t, at, &in).ID
	}
	fixed := func(minor int64) deal.Motion { return deal.Motion{FeeType: deal.FeeFixed, FixedFeeMinor: i64(minor)} }
	won := func(id uuid.UUID, at time.Time) { c.run(t, at, "deal.win", deal.Target{DealID: id}) }
	lost := func(id, reason uuid.UUID, at time.Time) {
		c.run(t, at, "deal.lose", deal.LoseDealInput{DealID: id, LostReasonID: reason})
	}
	units := money.MustDecimal("2.5")

	create(created, &g.consult, 3, "2026-11-20", fixed(1_200_000))
	create(created, &g.consult, 4, "2026-12-05", fixed(800_000))
	create(created, &g.consult, 2, "2026-11-10", fixed(300_000))
	create(created, &g.consult, 1, "", deal.Motion{FeeType: deal.FeeTimeAndMaterials, RateMinor: i64(100_000), RateUnit: deal.RateDay, EstimatedUnits: &units})
	create(created, &g.consult, 3, "2027-01-15", fixed(500_000))
	f6 := create(created, &g.consult, 1, "2026-11-25", fixed(400_000))
	c.run(t, utc(time.July, 2, 8, 0, 0), "deal.delete", deal.Target{DealID: f6})
	create(created, &g.product, 2, "2026-12-24", deal.Motion{MRRMinor: i64(100_000)})

	won(create(utc(time.September, 1, 22, 0, 0), &g.consult, 5, "", fixed(150_000)), utc(time.September, 30, 22, 0, 0))
	won(create(utc(time.September, 1, 22, 0, 0), &g.consult, 5, "", fixed(90_000)), utc(time.September, 30, 21, 59, 59))
	won(create(utc(time.August, 3, 7, 0, 0), &g.consult, 5, "", fixed(1_000_000)), utc(time.October, 13, 7, 0, 0))
	won(create(utc(time.September, 1, 10, 0, 0), &g.consult, 5, "", fixed(600_000), func(in *deal.CreateDealInput) { in.OwnerID = &g.mia.ID }), utc(time.November, 2, 22, 0, 0))
	won(create(utc(time.October, 1, 0, 0, 0), &g.consult, 5, "", fixed(200_000)), utc(time.October, 31, 23, 30, 0))
	won(create(utc(time.November, 1, 0, 0, 0), &g.product, 5, "", deal.Motion{MRRMinor: i64(50_000)}), utc(time.November, 20, 12, 0, 0))

	lost(create(created, &g.consult, 3, "", fixed(700_000)), g.r1, utc(time.October, 20, 9, 0, 0))
	l2 := create(created, &g.consult, 3, "", fixed(100_000))
	lost(l2, g.r2, utc(time.December, 1, 9, 0, 0))
	lost(create(created, &g.consult, 2, "", deal.Motion{FeeType: deal.FeeTimeAndMaterials, RateMinor: i64(100_000), RateUnit: deal.RateDay}), g.r1, utc(time.November, 3, 9, 0, 0))
	rw := create(utc(time.September, 20, 9, 0, 0), &g.consult, 4, "", fixed(300_000))
	won(rw, utc(time.October, 5, 9, 0, 0))
	c.run(t, utc(time.October, 6, 9, 0, 0), "deal.reopen", deal.Target{DealID: rw})
	lost(rw, g.r1, utc(time.November, 10, 9, 0, 0))
	lost(create(utc(time.October, 10, 9, 0, 0), &g.product, 3, "", deal.Motion{MRRMinor: i64(25_000)}, func(in *deal.CreateDealInput) { in.Currency = "EUR" }), g.r1, utc(time.December, 10, 9, 0, 0))

	reasons, err = pipeline.NewReader(e.store).LostReasons(t.Context(), g.c.owner, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range reasons {
		if r.ID == g.r2 {
			e.must(t, g.c.owner, "lost_reason.archive", pipeline.ArchiveLostReasonInput{LostReasonID: g.r2}, r.Version)
		}
	}
	return g
}

func won(count, unpriced int, values ...report.AmountFigure) report.ClosedFigures {
	if values == nil {
		values = []report.AmountFigure{}
	}
	return report.ClosedFigures{Count: count, Unpriced: unpriced, Values: values}
}

func amt(currency string, kind report.Kind, minor int64) report.AmountFigure {
	return report.AmountFigure{Currency: money.Code(currency), Kind: kind, AmountMinor: minor}
}

// The forecast of the golden workspace for Q4 2026 by month in Zurich, every figure worked by hand
// (docs/SPEC.md R-3.16.9; docs/assumptions/reports.md#a3): won deals by their close time in the zone,
// open deals by their expected close date from today on, weighted per deal; overdue and undated apart.
func TestGoldenForecast(t *testing.T) {
	e := newEnv(t)
	g := e.newGoldenPeriods(t)
	const arr, contract = report.KindARR, report.KindContract
	q4 := report.PeriodInput{From: "2026-10-01", To: "2026-12-31", TZ: "Europe/Zurich"}
	r, err := g.reports.Forecast(t.Context(), g.c.owner, &report.ForecastInput{PeriodInput: q4})
	if err != nil {
		t.Fatal(err)
	}
	// October: W0 (1 October 00:00 in Zurich: the period's first instant) 150,000 + W1 1,000,000;
	//   OLD (30 September 23:59:59 in Zurich) is Q3, RW was won and reopened: neither. No open deal
	//   is expected in October from today (16 November) on.
	// November: W2 600,000 + W3 200,000 (1 November 00:30 in Zurich) EUR contract, S2 ARR 500.00 × 12
	//   = 600,000 CHF; open F1 1,200,000 × 50 % = 600,000.
	// December: open F2 800,000 × 70 % = 560,000; S1 ARR 1,200,000 CHF × 25 % = 300,000.
	// Overdue: F3 300,000 × 20 % = 60,000. Undated: F4 100,000 × 2.5 = 250,000 × 10 % = 25,000.
	// F5 (January 2027) and F6 (deleted) are nowhere.
	want := []report.ForecastFigures{
		{Won: won(2, 0, amt("EUR", contract, 1_150_000)), Open: fig(0, 0)},
		{Won: won(3, 0, amt("CHF", arr, 600_000), amt("EUR", contract, 800_000)), Open: fig(1, 0, val("EUR", contract, 1_200_000, 600_000))},
		{Won: won(0, 0), Open: fig(2, 0, val("CHF", arr, 1_200_000, 300_000), val("EUR", contract, 800_000, 560_000))},
	}
	if r.Today != "2026-11-16" || len(r.Buckets) != 3 {
		t.Fatalf("today %s, %d buckets", r.Today, len(r.Buckets))
	}
	for i, w := range want {
		if !reflect.DeepEqual(r.Buckets[i].ForecastFigures, w) || r.Buckets[i].Partial {
			t.Errorf("bucket %s: %+v, want %+v", r.Buckets[i].From, r.Buckets[i].ForecastFigures, w)
		}
	}
	// The period: won 5, EUR contract 1,950,000, CHF ARR 600,000; open 3.
	total := report.ForecastFigures{
		Won:  won(5, 0, amt("CHF", arr, 600_000), amt("EUR", contract, 1_950_000)),
		Open: fig(3, 0, val("CHF", arr, 1_200_000, 300_000), val("EUR", contract, 2_000_000, 1_160_000)),
	}
	if !reflect.DeepEqual(r.Total, total) || !reflect.DeepEqual(r.Overdue.DealFigures, fig(1, 0, val("EUR", contract, 300_000, 60_000))) ||
		!reflect.DeepEqual(r.Undated.DealFigures, fig(1, 0, val("EUR", contract, 250_000, 25_000))) {
		t.Errorf("total %+v, overdue %+v, undated %+v", r.Total, r.Overdue, r.Undated)
	}

	// In UTC, W0 (30 September 22:00) is Q3's and W3 (31 October 23:30) October's: October W1 and W3,
	// 1,200,000; November W2 and S2.
	utc, err := g.reports.Forecast(t.Context(), g.c.owner, &report.ForecastInput{PeriodInput: report.PeriodInput{From: q4.From, To: q4.To}})
	if err != nil || !reflect.DeepEqual(utc.Buckets[0].Won, won(2, 0, amt("EUR", contract, 1_200_000))) || utc.Buckets[1].Won.Count != 2 {
		t.Errorf("in UTC: %+v %v", utc.Buckets, err)
	}

	// By owner, November: Mia has W2; Olive W3, S2 and F1.
	byOwner, err := g.reports.Forecast(t.Context(), g.c.owner, &report.ForecastInput{PeriodInput: q4, GroupBy: report.GroupOwner})
	if err != nil {
		t.Fatal(err)
	}
	nov := byOwner.Buckets[1].Rows
	if len(nov) != 2 || nov[0].Key.Name != "Mia" || !reflect.DeepEqual(nov[0].Won, won(1, 0, amt("EUR", contract, 600_000))) ||
		nov[1].Key.Name != "Olive" || nov[1].Won.Count != 2 || nov[1].Open.Count != 1 || len(byOwner.Overdue.Rows) != 1 || byOwner.Overdue.Rows[0].Key.Name != "Olive" {
		t.Errorf("November by owner: %+v, overdue %+v", nov, byOwner.Overdue.Rows)
	}
}

// The won/lost report of the golden workspace for Q4 2026 in Zurich, every figure worked by hand
// (docs/SPEC.md R-3.16.8, R-3.16.10; docs/assumptions/reports.md#a4).
func TestGoldenWinLoss(t *testing.T) {
	e := newEnv(t)
	g := e.newGoldenPeriods(t)
	const arr, contract = report.KindARR, report.KindContract
	q4 := report.PeriodInput{From: "2026-10-01", To: "2026-12-31", TZ: "Europe/Zurich"}
	r, err := g.reports.WinLoss(t.Context(), g.c.owner, &report.WinLossInput{PeriodInput: q4, IntervalInput: report.IntervalInput{Interval: period.Month}})
	if err != nil {
		t.Fatal(err)
	}
	str := func(s string) *string { return &s }
	minor := func(n int64) *int64 { return &n }
	rate := func(value string, num, den int64) report.Rate {
		r := report.Rate{Numerator: num, Denominator: den}
		if value != "" {
			r.Value = &value
		}
		return r
	}
	// Won: W0 150,000, W1 1,000,000, W2 600,000, W3 200,000 (EUR contract), S2 600,000 CHF ARR.
	// Lost: L1 700,000, L2 100,000, L3 0 (unpriced), RW 300,000 (won, reopened, lost: once, lost)
	// (EUR contract), S3 ARR 250.00 × 12 = 300,000 EUR. OLD is Q3's.
	// Win rate 5 / 10 = 0.5000. EUR contract: 1,950,000 / (1,950,000 + 1,100,000) = 0.639344… → 0.6393;
	// average won 1,950,000 / 4 = 487,500. CHF ARR 600,000 / 600,000 = 1.0000. EUR ARR 0 / 300,000.
	// Cycles in days: S2 19.5; W0 29.0; W3 30 d 23.5 h = 30.979…; W2 62.5; W1 71.0. Median 30.979… →
	// 31.0; mean 212.979… / 5 = 42.595… → 42.6.
	total := report.WinLossFigures{
		Won: 5, Lost: 5, Unpriced: 1, WinRate: rate("0.5000", 5, 10),
		Values: []report.WinLossMoney{
			{Currency: "CHF", Kind: arr, Won: 1, WonMinor: 600_000, WinRateByValue: rate("1.0000", 600_000, 600_000), AverageWonMinor: minor(600_000)},
			{Currency: "EUR", Kind: arr, Lost: 1, LostMinor: 300_000, WinRateByValue: rate("0.0000", 0, 300_000)},
			{Currency: "EUR", Kind: contract, Won: 4, Lost: 4, WonMinor: 1_950_000, LostMinor: 1_100_000, WinRateByValue: rate("0.6393", 1_950_000, 3_050_000), AverageWonMinor: minor(487_500)},
		},
		SalesCycleDays: report.SalesCycle{Deals: 5, Median: str("31.0"), Mean: str("42.6")},
	}
	if !reflect.DeepEqual(r.Total, total) {
		t.Errorf("total\n got  %+v\n want %+v", r.Total, total)
	}
	// Lost reasons: R1 L1, L3, RW, S3: 4 deals, 1 unpriced, EUR ARR 300,000, EUR contract 1,000,000;
	// R2 (archived) L2: 100,000.
	if lr := r.LostReasons; len(lr) != 2 || *lr[0].Key.ID != g.r1 || lr[0].Archived ||
		!reflect.DeepEqual(lr[0].ClosedFigures, won(4, 1, amt("EUR", arr, 300_000), amt("EUR", contract, 1_000_000))) ||
		*lr[1].Key.ID != g.r2 || !lr[1].Archived || !reflect.DeepEqual(lr[1].ClosedFigures, won(1, 0, amt("EUR", contract, 100_000))) {
		t.Errorf("lost reasons %+v", lr)
	}
	// By month. October: won W0, W1; lost L1: 2 / 3 = 0.6667; 1,150,000 / 1,850,000 = 0.6216; average
	// 575,000; cycles 29.0 and 71.0: median and mean 50.0. November: won W2, W3, S2; lost L3, RW:
	// 3 / 5 = 0.6000. December: lost L2, S3: 0 / 2 = 0.0000, no cycle.
	if len(r.Series) != 3 {
		t.Fatalf("series %+v", r.Series)
	}
	oct, nov, dec := r.Series[0], r.Series[1], r.Series[2]
	if text(oct.WinRate.Value) != "0.6667" || len(oct.Values) != 1 || text(oct.Values[0].WinRateByValue.Value) != "0.6216" || *oct.Values[0].AverageWonMinor != 575_000 ||
		text(oct.SalesCycleDays.Median) != "50.0" || text(oct.SalesCycleDays.Mean) != "50.0" {
		t.Errorf("October %+v", oct.WinLossFigures)
	}
	if nov.Won != 3 || nov.Lost != 2 || text(nov.WinRate.Value) != "0.6000" || dec.Won != 0 || dec.Lost != 2 || text(dec.WinRate.Value) != "0.0000" || dec.SalesCycleDays.Median != nil {
		t.Errorf("November %+v, December %+v", nov.WinLossFigures, dec.WinLossFigures)
	}

	// By owner: Mia W2 (1 / 1); Olive the rest (4 / 9 = 0.4444). A member who sees only Product X: S2
	// won, S3 lost.
	byOwner, err := g.reports.WinLoss(t.Context(), g.c.owner, &report.WinLossInput{PeriodInput: q4, GroupBy: report.GroupOwner})
	if err != nil || len(byOwner.Rows) != 2 || byOwner.Rows[0].Key.Name != "Mia" || text(byOwner.Rows[0].WinRate.Value) != "1.0000" ||
		text(byOwner.Rows[1].WinRate.Value) != "0.4444" || len(byOwner.Series) != 0 {
		t.Errorf("by owner: %+v %v", byOwner.Rows, err)
	}
	maxs := e.member(t, g.c.ws, "Max", command.RoleMember, g.products)
	product, err := g.reports.WinLoss(t.Context(), maxs, &report.WinLossInput{PeriodInput: q4})
	if err != nil || product.Total.Won != 1 || product.Total.Lost != 1 || text(product.Total.SalesCycleDays.Median) != "19.5" {
		t.Errorf("Product X only: %+v %v", product.Total, err)
	}
}
