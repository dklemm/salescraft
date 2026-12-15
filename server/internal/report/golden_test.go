package report_test

import (
	"reflect"
	"testing"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/money"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/report"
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
