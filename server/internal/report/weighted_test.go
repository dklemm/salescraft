package report_test

import (
	"context"
	"math"
	"testing"

	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/money"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/report"
)

// mulRoundPct is money_mul_round_pct(value, pct) as Postgres computes it.
func (e env) mulRoundPct(t fataler, value int64, pct int16) int64 {
	t.Helper()
	var got int64
	if err := e.db.App.QueryRow(context.Background(), "SELECT money_mul_round_pct($1, $2)", value, pct).Scan(&got); err != nil {
		t.Fatalf("money_mul_round_pct(%d, %d): %v", value, pct, err)
	}
	return got
}

// Property (docs/SPEC.md R-3.16.4): the SQL function the reports weight values with is money.MulRound
// of the value and the percentage, half to even, for any value a bigint holds and any probability.
func TestMoneyMulRoundPctEqualsMulRound(t *testing.T) {
	e := newEnv(t)
	rapid.Check(t, func(t *rapid.T) {
		value := rapid.OneOf(rapid.Int64(), rapid.Int64Range(-1000, 1000), rapid.Int64Range(0, deal.MaxAmountMinor)).Draw(t, "value")
		pct := rapid.Int16Range(0, 100).Draw(t, "pct")
		want, err := money.MulRound(value, money.Percent(int64(pct)))
		if err != nil {
			t.Fatalf("MulRound(%d, %d%%): %v", value, pct, err)
		}
		if got := e.mulRoundPct(t, value, pct); got != want {
			t.Fatalf("money_mul_round_pct(%d, %d) = %d, want %d", value, pct, got, want)
		}
	})
}

// The halves, worked by hand: x.5 goes to the even neighbour, either sign; the extremes stay exact.
func TestMoneyMulRoundPctHalves(t *testing.T) {
	e := newEnv(t)
	for _, c := range []struct {
		value int64
		pct   int16
		want  int64
	}{
		{50, 1, 0},        // 0.5 → 0
		{150, 1, 2},       // 1.5 → 2
		{250, 1, 2},       // 2.5 → 2
		{350, 1, 4},       // 3.5 → 4
		{151, 1, 2},       // 1.51 → 2
		{149, 1, 1},       // 1.49 → 1
		{-50, 1, 0},       // -0.5 → 0
		{-150, 1, -2},     // -1.5 → -2
		{-250, 1, -2},     // -2.5 → -2
		{12345, 50, 6172}, // 6172.5 → 6172
		{12347, 50, 6174}, // 6173.5 → 6174
		{999, 0, 0},
		{999, 100, 999},
		{math.MaxInt64, 100, math.MaxInt64},
		{math.MinInt64, 100, math.MinInt64},
		{math.MaxInt64, 50, 4611686018427387904}, // 4611686018427387903.5 → …904 (even)
	} {
		if got := e.mulRoundPct(t, c.value, c.pct); got != c.want {
			t.Errorf("money_mul_round_pct(%d, %d) = %d, want %d", c.value, c.pct, got, c.want)
		}
	}
	var null *int64
	if err := e.db.App.QueryRow(t.Context(), "SELECT money_mul_round_pct(NULL::bigint, 10::smallint)").Scan(&null); err != nil || null != nil {
		t.Errorf("a NULL value: %v %v", null, err)
	}
}

// A stage's weighted figure is the sum of its deals' weighted values, each rounded on its own (as the
// deal page shows it), not the total rounded once: three deals of 0.05 EUR at 10 % weigh 0.005 EUR
// each, 0 cents each after rounding half to even, so 0 in total, where rounding the total (1.5 cents)
// would give 2.
func TestWeightedRoundsPerDeal(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	_, p := e.newLine(t, c.owner, "Partners", "EUR", pipeline.TemplateGeneric) // first stage: 10 %
	for range 3 {
		mustRun[deal.Deal](t, e, c.owner, "deal.create", deal.CreateDealInput{PipelineID: p.ID, Title: "Small", Motion: deal.Motion{AmountMinor: i64(5)}})
	}
	r := e.pipelineReport(t, c.owner, &report.PipelineInput{FilterInput: report.FilterInput{Pipeline: p.ID}})
	first := r.Rows[0]
	if first.Count != 3 || len(first.Values) != 1 || first.Values[0].TotalMinor != 15 || first.Values[0].WeightedMinor != 0 {
		t.Errorf("first stage: %+v", first)
	}
	board, err := e.deals.Board(t.Context(), c.owner, p.ID, &deal.BoardFilter{}, nil, 10)
	if err != nil || board.Stages[0].Totals[0].WeightedValueMinor != first.Values[0].WeightedMinor {
		t.Errorf("the board's first column: %+v %v", board.Stages[0].Totals, err)
	}
}
