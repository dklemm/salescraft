package model_test

import (
	"math/big"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/report/model"
)

// Half to even, to the places asked: ties go to the even neighbour, either side of zero.
func TestRound(t *testing.T) {
	for _, c := range []struct {
		num, den int64
		places   int
		want     string
	}{
		{1, 2, 0, "0"},
		{3, 2, 0, "2"},
		{5, 2, 0, "2"},
		{-5, 2, 0, "-2"},
		{-7, 2, 0, "-4"},
		{1, 3, 4, "0.3333"},
		{2, 3, 4, "0.6667"},
		{1, 1, 4, "1.0000"},
		{0, 1, 4, "0.0000"},
		{1, 20000, 4, "0.0000"},
		{3, 20000, 4, "0.0002"},
		{2129791667, 50000000, 1, "42.6"},
		{-1, 4, 1, "-0.2"},
	} {
		if got := model.Round(big.NewRat(c.num, c.den), c.places); got != c.want {
			t.Errorf("%d/%d to %d places = %s, want %s", c.num, c.den, c.places, got, c.want)
		}
	}
}

// Property: the rounded value is within half a unit of the last place of the exact one.
func TestRoundIsClosest(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		r := big.NewRat(rapid.Int64Range(-1e12, 1e12).Draw(t, "num"), rapid.Int64Range(1, 1e9).Draw(t, "den"))
		places := rapid.IntRange(0, 6).Draw(t, "places")
		got, ok := new(big.Rat).SetString(model.Round(r, places))
		if !ok {
			t.Fatalf("%s is no number", model.Round(r, places))
		}
		unit := new(big.Rat).SetFrac(big.NewInt(1), new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(places)), nil))
		diff := new(big.Rat).Abs(new(big.Rat).Sub(got, r))
		if diff.Cmp(new(big.Rat).Mul(unit, big.NewRat(1, 2))) > 0 {
			t.Fatalf("%s to %d places: %s", r.RatString(), places, got.RatString())
		}
	})
}

var (
	oct = model.Span{From: "2026-10-01", To: "2026-10-31", Start: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), End: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)}
	nov = model.Span{From: "2026-11-01", To: "2026-11-30", Start: oct.End, End: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}
)

func periodicWorkspace() (model.Workspace, uuid.UUID) {
	reason := uuid.New()
	day := func(d int) time.Time { return time.Date(2026, 10, d, 12, 0, 0, 0, time.UTC) }
	return model.Workspace{
		Stages: []model.Stage{{ID: s1, Pipeline: pipeA, Position: 1, WinProbability: 10}, {ID: s2, Pipeline: pipeA, Position: 2, WinProbability: 50}},
		Deals: []model.Deal{
			{ID: uuid.New(), Line: lineA, Pipeline: pipeA, Stage: s2, Owner: olive, Motion: "generic", Currency: "EUR", Value: 1000, Status: "open", ExpectedClose: "2026-11-20"},
			{ID: uuid.New(), Line: lineA, Pipeline: pipeA, Stage: s1, Motion: "generic", Currency: "EUR", Value: 300, Status: "open", ExpectedClose: "2026-10-20"},
			{ID: uuid.New(), Line: lineA, Pipeline: pipeA, Stage: s1, Motion: "generic", Currency: "EUR", Value: 85, Status: "open"},
			{ID: uuid.New(), Line: lineA, Pipeline: pipeA, Stage: s2, Owner: olive, Motion: "generic", Currency: "EUR", Value: 600, Status: "won", CreatedAt: day(1), ClosedAt: day(11)},
			{ID: uuid.New(), Line: lineA, Pipeline: pipeA, Stage: s2, Motion: "saas_sales", Currency: "CHF", Value: 1200, Status: "won", CreatedAt: day(1), ClosedAt: nov.Start.Add(time.Hour)},
			{ID: uuid.New(), Line: lineA, Pipeline: pipeA, Stage: s2, Motion: "generic", Currency: "EUR", Value: 0, Unpriced: true, Status: "lost", ClosedAt: day(20), LostReason: reason},
			{ID: uuid.New(), Line: lineA, Pipeline: pipeA, Stage: s2, Motion: "generic", Currency: "EUR", Value: 400, Status: "lost", ClosedAt: day(21), LostReason: reason, Deleted: true},
			{ID: uuid.New(), Line: lineB, Pipeline: pipeB, Stage: s3, Motion: "generic", Currency: "EUR", Value: 999, Status: "won", CreatedAt: day(1), ClosedAt: day(2)},
		},
	}, reason
}

// The model's forecast, by hand, on 5 November: October has the deal won on the 11th; November the
// CHF ARR won on its first hour and the open deal due on the 20th (1,000 × 50 % = 500); the deal due
// on 20 October is overdue (300 × 10 % = 30), the undated one apart; line B is out of scope.
func TestForecastReport(t *testing.T) {
	ws, _ := periodicWorkspace()
	got := model.ForecastReport(&ws, model.Scope{Lines: []uuid.UUID{lineA}}, model.Filter{}, "owner", []model.Span{oct, nov}, "2026-11-05")
	eur := model.Key{Currency: "EUR", Kind: "contract"}
	want := model.Forecast{
		Buckets: []model.ForecastBucket{
			{
				ForecastFigures: model.ForecastFigures{Won: model.Figures{Count: 1, Money: map[model.Key]model.Amounts{eur: {Total: 600}}}},
				Rows:            map[uuid.UUID]model.ForecastFigures{olive: {Won: model.Figures{Count: 1, Money: map[model.Key]model.Amounts{eur: {Total: 600}}}}},
			},
			{ForecastFigures: model.ForecastFigures{
				Won:  model.Figures{Count: 1, Money: map[model.Key]model.Amounts{{Currency: "CHF", Kind: "arr"}: {Total: 1200}}},
				Open: model.Figures{Count: 1, Money: map[model.Key]model.Amounts{eur: {Total: 1000, Weighted: 500}}},
			}, Rows: map[uuid.UUID]model.ForecastFigures{
				uuid.Nil: {Won: model.Figures{Count: 1, Money: map[model.Key]model.Amounts{{Currency: "CHF", Kind: "arr"}: {Total: 1200}}}},
				olive:    {Open: model.Figures{Count: 1, Money: map[model.Key]model.Amounts{eur: {Total: 1000, Weighted: 500}}}},
			}},
		},
		Total: model.ForecastFigures{
			Won:  model.Figures{Count: 2, Money: map[model.Key]model.Amounts{eur: {Total: 600}, {Currency: "CHF", Kind: "arr"}: {Total: 1200}}},
			Open: model.Figures{Count: 1, Money: map[model.Key]model.Amounts{eur: {Total: 1000, Weighted: 500}}},
		},
		Overdue:     model.Figures{Count: 1, Money: map[model.Key]model.Amounts{eur: {Total: 300, Weighted: 30}}},
		Undated:     model.Figures{Count: 1, Money: map[model.Key]model.Amounts{eur: {Total: 85, Weighted: 8}}},
		OverdueRows: map[uuid.UUID]model.Figures{uuid.Nil: {Count: 1, Money: map[model.Key]model.Amounts{eur: {Total: 300, Weighted: 30}}}},
		UndatedRows: map[uuid.UUID]model.Figures{uuid.Nil: {Count: 1, Money: map[model.Key]model.Amounts{eur: {Total: 85, Weighted: 8}}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("forecast\n got  %+v\n want %+v", got, want)
	}
}

// The model's won/lost report, by hand: in October and November two won (600 EUR in 10 days, 1,200
// CHF ARR in 30 days and 13 hours: 30.5), one lost (unpriced, 0): median and mean (10 + 30.54…) / 2 =
// 20.27… → 20.3; the deleted loss and line B do not count.
func TestWinLossReport(t *testing.T) {
	ws, reason := periodicWorkspace()
	got := model.WinLossReport(&ws, model.Scope{Lines: []uuid.UUID{lineA}}, model.Filter{}, "none", []model.Span{oct, nov}, true)
	eur, chf := model.Key{Currency: "EUR", Kind: "contract"}, model.Key{Currency: "CHF", Kind: "arr"}
	avg600, avg1200 := int64(600), int64(1200)
	if got.Total.Won != 2 || got.Total.Lost != 1 || got.Total.Unpriced != 1 || got.Total.WinRate != "0.6667" ||
		!reflect.DeepEqual(got.Total.Money[eur], model.WinLossMoney{Won: 1, Lost: 1, WonMinor: 600, ByValue: "1.0000", Average: &avg600}) ||
		!reflect.DeepEqual(got.Total.Money[chf], model.WinLossMoney{Won: 1, WonMinor: 1200, ByValue: "1.0000", Average: &avg1200}) ||
		got.Total.CycleDeals != 2 || got.Total.Median != "20.3" || got.Total.Mean != "20.3" || len(got.Rows) != 0 {
		t.Errorf("total %+v", got.Total)
	}
	if len(got.Series) != 2 || got.Series[0].Won != 1 || got.Series[0].Lost != 1 || got.Series[1].Won != 1 || got.Series[1].Median != "30.5" {
		t.Errorf("series %+v", got.Series)
	}
	if lr := got.LostReasons[reason]; lr.Count != 1 || lr.Unpriced != 1 || len(got.LostReasons) != 1 {
		t.Errorf("lost reasons %+v", got.LostReasons)
	}
	none := model.WinLossReport(&ws, model.Scope{Lines: []uuid.UUID{lineA}}, model.Filter{Owner: uuid.New()}, "owner", []model.Span{oct}, false)
	if none.Total.WinRate != "" || none.Total.Median != "" || none.Series != nil || len(none.Rows) != 0 {
		t.Errorf("nothing closed: %+v", none)
	}
}
