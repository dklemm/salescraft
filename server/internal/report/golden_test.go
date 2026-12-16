package report_test

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/lead"
	"github.com/chaordic-io/crm/server/internal/money"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/report"
	"github.com/chaordic-io/crm/server/internal/report/period"
	"github.com/chaordic-io/crm/server/internal/store/db"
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

// goldenConversion is the hand-built workspace of the conversion golden case (docs/SPEC.md §3.16,
// worked example), its history dated by crmd itself; read for Q1 2027 in Zurich (CET, UTC+1). Line
// Consulting (EUR): pipeline "Consulting" (stages 1-5, and a sixth, "Extra", added and deleted once D11
// left it) and pipeline "Advisory" (the same motion). Line Product X (CHF, SaaS). Times are UTC; every
// deal is Olive's but D3 (Mia's).
//
//	D1  created in stage 1 01-05; open.                                  reach 1
//	D2  created in 1 01-10, moved to 2 01-20 and 3 02-01; open.          reach 3
//	D3  created in 1 02-03, moved to 4 02-10 (skipping 2, 3); lost 02-20. reach 4
//	D4  created in 2 01-15 (not the first stage); won 03-01.            reach 5 (won: every stage)
//	D5  created in 1 01-08, moved to 3 01-09, back to 2 01-12; open.    reach 3 (the furthest, not the current)
//	D6  created in Advisory 2026-12-01, moved to Consulting's 2 02-15.   reach 2 (its first entry here is the move)
//	D7  created in 1 2026-12-31 23:00 (1 January 00:00 in Zurich), moved to 2 01-03; open. reach 2
//	D8  created in 1 2026-11-01, moved to 3 01-10: entered in Q4, not of the cohort.
//	D9  created in 1 01-20, deleted 01-25: never counted.
//	D10 created in 1 01-06, moved to Advisory's 3 01-07: now in Advisory, of its cohort, not Consulting's.
//	D11 created in 1 01-11, moved to Extra (6) 01-12 and to 2 01-13; Extra deleted: reach 2.
//	D12 inserted as a deal of a history without its creation recorded (no stage change): in 4 since
//	    01-04. reach 4 (its current stage, at its creation).
//	D13 inserted with only a move recorded, from 1 to 3 at 01-14, created 2026-12-20: its first entry is
//	    its creation in stage 1 (the first change's from stage), in Q4: not of the cohort.
//
// Leads (created_at and source set as fixtures; none converted in Consulting, so its funnel stays as
// above): Consulting L1 manual qualified, L2 manual disqualified; Product X L3, L4 ingest converted, L5
// ingest new, L6 ingest qualified, L7 manual disqualified, L8 api converted, L11 import new created
// 2026-12-31 23:00 (Q1 in Zurich); out of it L9 ingest converted created 2026-12-31 22:59 (Q4 in
// Zurich) and L10 manual new, deleted.
type goldenConversion struct {
	c                   cast
	mia                 *command.Actor
	consulting, product uuid.UUID
	consult, advisory   pipeline.Pipeline
	reports             *report.Reader
}

func (e env) newGoldenConversion(t *testing.T) goldenConversion {
	t.Helper()
	g := goldenConversion{c: e.newCast(t)}
	g.mia = e.member(t, g.c.ws, "Mia", command.RoleMember)
	g.consulting, g.consult = e.newLine(t, g.c.owner, "Consulting", "EUR", pipeline.TemplateConsulting)
	g.advisory = e.newPipeline(t, g.c.owner, g.consulting, "Advisory", pipeline.TemplateConsulting)
	var saas pipeline.Pipeline
	g.product, saas = e.newLine(t, g.c.owner, "Product X", "CHF", pipeline.TemplateSaaSSales)
	g.reports = report.NewReader(e.store, report.WithClock(func() time.Time { return time.Date(2027, time.April, 15, 9, 0, 0, 0, time.UTC) }))
	extraID := mustRun[pipeline.StageCreated](t, e, g.c.owner, "stage.create", pipeline.CreateStageInput{PipelineID: g.consult.ID, Name: "Extra", WinProbability: 95}).Stage.ID
	lost := e.lostReason(t, g.c.owner)

	c := e.clocked(g.c.ws)
	at := func(year int, month time.Month, day, hour int) time.Time {
		return time.Date(year, month, day, hour, 0, 0, 0, time.UTC)
	}
	jan := func(day int) time.Time { return at(2027, time.January, day, 9) }
	feb := func(day int) time.Time { return at(2027, time.February, day, 9) }
	create := func(when time.Time, p *pipeline.Pipeline, stage int, owner *command.Actor) uuid.UUID {
		in := deal.CreateDealInput{PipelineID: p.ID, StageID: &p.Stages[stage-1].ID, Title: "Deal", OwnerID: &owner.ID, Motion: deal.Motion{FeeType: deal.FeeFixed, FixedFeeMinor: i64(100_000)}}
		return c.create(t, when, &in).ID
	}
	move := func(id, to uuid.UUID, when time.Time) {
		c.run(t, when, "deal.move", deal.MoveDealInput{DealID: id, StageID: to})
	}
	st := func(p *pipeline.Pipeline, n int) uuid.UUID { return p.Stages[n-1].ID }
	o := g.c.owner

	create(jan(5), &g.consult, 1, o)
	d2 := create(jan(10), &g.consult, 1, o)
	move(d2, st(&g.consult, 2), jan(20))
	move(d2, st(&g.consult, 3), feb(1))
	d3 := create(feb(3), &g.consult, 1, g.mia)
	move(d3, st(&g.consult, 4), feb(10))
	c.run(t, feb(20), "deal.lose", deal.LoseDealInput{DealID: d3, LostReasonID: lost})
	d4 := create(at(2027, time.January, 15, 9), &g.consult, 2, o)
	c.run(t, at(2027, time.March, 1, 9), "deal.win", deal.Target{DealID: d4})
	d5 := create(jan(8), &g.consult, 1, o)
	move(d5, st(&g.consult, 3), jan(9))
	move(d5, st(&g.consult, 2), jan(12))
	d6 := create(at(2026, time.December, 1, 9), &g.advisory, 1, o)
	move(d6, st(&g.consult, 2), feb(15))
	d7 := create(at(2026, time.December, 31, 23), &g.consult, 1, o)
	move(d7, st(&g.consult, 2), jan(3))
	d8 := create(at(2026, time.November, 1, 9), &g.consult, 1, o)
	move(d8, st(&g.consult, 3), jan(10))
	d9 := create(jan(20), &g.consult, 1, o)
	c.run(t, jan(25), "deal.delete", deal.Target{DealID: d9})
	d10 := create(jan(6), &g.consult, 1, o)
	move(d10, st(&g.advisory, 3), jan(7))
	d11 := create(jan(11), &g.consult, 1, o)
	move(d11, extraID, jan(12))
	move(d11, st(&g.consult, 2), jan(13))
	e.must(t, o, "stage.delete", pipeline.DeleteStageInput{StageID: extraID})

	// D12 and D13: rows as a history from before crm-core recorded a deal's creation would hold them.
	err := e.store.WithTenant(t.Context(), g.c.ws, func(_ *db.Queries, tx pgx.Tx) error {
		for i, d := range []struct {
			stage   uuid.UUID
			created time.Time
			from    uuid.UUID
			movedAt time.Time
		}{
			{stage: st(&g.consult, 4), created: jan(4)},
			{stage: st(&g.consult, 3), created: at(2026, time.December, 20, 9), from: st(&g.consult, 1), movedAt: jan(14)},
		} {
			id := uuid.Must(uuid.NewV7())
			if _, err := tx.Exec(t.Context(), `INSERT INTO deals (workspace_id, id, business_line_id, pipeline_id, stage_id, motion_type, title, currency, rank, created_by_kind, created_at, owner_id)
				VALUES ($1, $2, $3, $4, $5, 'consulting', 'Old', 'EUR', $8, 'system', $6, $7)`, g.c.ws, id, g.consulting, g.consult.ID, d.stage, d.created, o.ID, fmt.Sprintf("zz%d", i+1)); err != nil {
				return err
			}
			if d.from != uuid.Nil {
				if _, err := tx.Exec(t.Context(), `INSERT INTO deal_stage_changes (workspace_id, id, deal_id, from_stage_id, to_stage_id, changed_at, actor_kind)
					VALUES ($1, uuidv7(), $2, $3, $4, $5, 'system')`, g.c.ws, id, d.from, d.stage, d.movedAt); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("the deals of an old history: %v", err)
	}

	newLead := func(line uuid.UUID, source lead.Source, created time.Time) uuid.UUID {
		l := mustRun[lead.Lead](t, e, o, "lead.create", lead.CreateLeadInput{BusinessLineID: line, Organisation: &contact.CreateOrganisationInput{Name: "Lead"}})
		e.setLead(t, g.c.ws, l.ID, created, string(source))
		return l.ID
	}
	qualify := func(id uuid.UUID) { e.must(t, o, "lead.qualify", lead.LeadTarget{LeadID: id}) }
	disqualify := func(id uuid.UUID) {
		e.must(t, o, "lead.disqualify", lead.DisqualifyInput{LeadID: id, Reason: "not_a_fit"})
	}
	convert := func(id uuid.UUID) { e.must(t, o, "lead.convert", lead.ConvertInput{LeadID: id, PipelineID: &saas.ID}) }
	qualify(newLead(g.consulting, lead.SourceManual, jan(2)))
	disqualify(newLead(g.consulting, lead.SourceManual, feb(2)))
	convert(newLead(g.product, lead.SourceIngest, jan(3)))
	convert(newLead(g.product, lead.SourceIngest, at(2027, time.March, 31, 21))) // 31 March 23:00 in Zurich (CEST)
	newLead(g.product, lead.SourceIngest, feb(4))
	qualify(newLead(g.product, lead.SourceIngest, feb(5)))
	disqualify(newLead(g.product, lead.SourceManual, feb(6)))
	convert(newLead(g.product, lead.SourceAPI, feb(7)))
	convert(newLead(g.product, lead.SourceIngest, time.Date(2026, time.December, 31, 22, 59, 0, 0, time.UTC)))
	e.must(t, o, "lead.delete", lead.LeadTarget{LeadID: newLead(g.product, lead.SourceManual, feb(8))})
	newLead(g.product, lead.SourceImport, at(2026, time.December, 31, 23))
	return g
}

// rate4 is a rate's value and its numerator and denominator, written short.
type rate4 struct {
	value    string
	num, den int64
}

func rateOf(r report.Rate) rate4 {
	return rate4{value: text(r.Value), num: r.Numerator, den: r.Denominator}
}

// The conversion report of the golden workspace for Q1 2027 in Zurich, every figure worked by hand
// (docs/SPEC.md R-3.16.11; docs/assumptions/reports.md#a2): the cohort by first entry into the
// pipeline, reach by the stages' current positions, a won deal through every stage; leads by source.
func TestGoldenConversion(t *testing.T) {
	e := newEnv(t)
	g := e.newGoldenConversion(t)
	q1 := report.PeriodInput{From: "2027-01-01", To: "2027-03-31", TZ: "Europe/Zurich"}
	r, err := g.reports.Conversion(t.Context(), g.c.owner, &report.ConversionInput{FilterInput: report.FilterInput{Pipeline: g.consult.ID}, PeriodInput: q1})
	if err != nil {
		t.Fatal(err)
	}
	// Cohort: D1 (reach 1), D2 (3), D3 (4, lost), D4 (5, won), D5 (3), D6 (2), D7 (2), D11 (2), D12 (4):
	// 9 deals, 7 open, 1 won, 1 lost; win rate 1 / 9 = 0.1111.
	// Reached: stage 1 all 9; stage 2 all but D1: 8; stage 3 D2, D3, D4, D5, D12: 5; stage 4 D3, D4,
	// D12: 3; stage 5 D4: 1. Conversions 8 / 9 = 0.8889, 5 / 8 = 0.6250, 3 / 5 = 0.6000, 1 / 3 =
	// 0.3333, and after the last stage won 1 / 1 = 1.0000.
	f := r.Funnel
	if f == nil || f.Cohort != 9 || f.Open != 7 || f.Won != 1 || f.Lost != 1 || rateOf(f.WinRate) != (rate4{"0.1111", 1, 9}) || len(f.Stages) != 5 {
		t.Fatalf("funnel %+v", f)
	}
	want := []struct {
		reached int
		rate    rate4
	}{{9, rate4{"0.8889", 8, 9}}, {8, rate4{"0.6250", 5, 8}}, {5, rate4{"0.6000", 3, 5}}, {3, rate4{"0.3333", 1, 3}}, {1, rate4{"1.0000", 1, 1}}}
	for i, w := range want {
		if s := f.Stages[i]; s.Reached != w.reached || rateOf(s.Conversion) != w.rate || *s.Key.ID != g.consult.Stages[i].ID || s.Key.Position != i+1 {
			t.Errorf("stage %d: %+v, want %+v", i+1, s, w)
		}
	}

	// Leads, every line (the pipeline filter does not apply to leads): L1, L2, L3, L4 (31 March 23:00
	// in Zurich), L5, L6, L7, L8, L11 (1 January 00:00 in Zurich); not L9 (31 December 23:59 in Zurich)
	// nor L10 (deleted). Created 9; converted L3, L4, L8: 3 / 9 = 0.3333; disqualified L2, L7; open
	// L1, L5, L6, L11. By source: api 1 of 1; import 0 of 1; ingest L3, L4, L5, L6: 2 of 4 = 0.5000;
	// manual L1, L2, L7: 0 of 3, 2 disqualified.
	l := r.Leads
	if l.Total.Created != 9 || l.Total.Converted != 3 || l.Total.Disqualified != 2 || l.Total.Open != 4 || rateOf(l.Total.ConversionRate) != (rate4{"0.3333", 3, 9}) {
		t.Errorf("leads %+v", l.Total)
	}
	sources := []struct {
		source                    string
		created, conv, disq, open int
		rate                      string
	}{{"api", 1, 1, 0, 0, "1.0000"}, {"import", 1, 0, 0, 1, "0.0000"}, {"ingest", 4, 2, 0, 2, "0.5000"}, {"manual", 3, 0, 2, 1, "0.0000"}}
	if len(l.Sources) != len(sources) {
		t.Fatalf("sources %+v", l.Sources)
	}
	for i, w := range sources {
		s := l.Sources[i]
		if s.Source != w.source || s.Created != w.created || s.Converted != w.conv || s.Disqualified != w.disq || s.Open != w.open || text(s.ConversionRate.Value) != w.rate {
			t.Errorf("source %d: %+v, want %+v", i, s, w)
		}
	}

	// In UTC, D7 (created 31 December 23:00) is Q4's, L11 too, and L4 (31 March 21:00) stays in Q1:
	// a cohort of 8, stage 2 reached by 7; leads 8.
	utc, err := g.reports.Conversion(t.Context(), g.c.owner, &report.ConversionInput{FilterInput: report.FilterInput{Pipeline: g.consult.ID}, PeriodInput: report.PeriodInput{From: q1.From, To: q1.To}})
	if err != nil || utc.Funnel.Cohort != 8 || utc.Funnel.Stages[1].Reached != 7 || utc.Leads.Total.Created != 8 {
		t.Errorf("in UTC: %+v %+v %v", utc.Funnel, utc.Leads.Total, err)
	}

	// Advisory: D10 alone (moved in 7 January to its stage 3): reached 1, 1, 1, 0, 0; conversions 1, 1,
	// 0 / 1, then null (no deal reached stage 4), null.
	adv, err := g.reports.Conversion(t.Context(), g.c.owner, &report.ConversionInput{FilterInput: report.FilterInput{Pipeline: g.advisory.ID}, PeriodInput: q1})
	if err != nil {
		t.Fatal(err)
	}
	var reached []int
	var rates []string
	for _, s := range adv.Funnel.Stages {
		reached, rates = append(reached, s.Reached), append(rates, text(s.Conversion.Value))
	}
	if adv.Funnel.Cohort != 1 || !reflect.DeepEqual(reached, []int{1, 1, 1, 0, 0}) || !reflect.DeepEqual(rates, []string{"1.0000", "1.0000", "0.0000", "", ""}) {
		t.Errorf("Advisory: %+v", adv.Funnel)
	}

	// Mia's deals of Consulting: D3 (reach 4, lost): reached 1, 1, 1, 1, 0; leads unchanged by the owner.
	mias, err := g.reports.Conversion(t.Context(), g.c.owner, &report.ConversionInput{FilterInput: report.FilterInput{Pipeline: g.consult.ID, Owner: g.mia.ID}, PeriodInput: q1})
	if err != nil || mias.Funnel.Cohort != 1 || mias.Funnel.Lost != 1 || mias.Funnel.Stages[3].Reached != 1 || mias.Funnel.Stages[4].Reached != 0 ||
		text(mias.Funnel.Stages[3].Conversion.Value) != "0.0000" || mias.Funnel.Stages[4].Conversion.Value != nil || mias.Leads.Total.Created != 9 {
		t.Errorf("Mia's: %+v %+v %v", mias.Funnel, mias.Leads.Total, err)
	}

	// A member who sees only Product X: its 7 leads in Q1 (3 converted: 0.4286), and Consulting's
	// pipeline does not exist for them; the line filter narrows the leads to Consulting's 2.
	maxs := e.member(t, g.c.ws, "Max", command.RoleMember, g.product)
	product, err := g.reports.Conversion(t.Context(), maxs, &report.ConversionInput{PeriodInput: q1})
	if err != nil || product.Funnel != nil || product.Leads.Total.Created != 7 || text(product.Leads.Total.ConversionRate.Value) != "0.4286" {
		t.Errorf("Product X only: %+v %v", product.Leads, err)
	}
	_, err = g.reports.Conversion(t.Context(), maxs, &report.ConversionInput{FilterInput: report.FilterInput{Pipeline: g.consult.ID}, PeriodInput: q1})
	wantError(t, err, pipeline.ErrPipelineNotFound)
	consulting, err := g.reports.Conversion(t.Context(), g.c.owner, &report.ConversionInput{FilterInput: report.FilterInput{BusinessLine: g.consulting}, PeriodInput: q1})
	if err != nil || consulting.Leads.Total.Created != 2 || consulting.Leads.Total.Disqualified != 1 || consulting.Leads.Total.Open != 1 || len(consulting.Leads.Sources) != 1 {
		t.Errorf("Consulting's leads: %+v %v", consulting.Leads, err)
	}
}
