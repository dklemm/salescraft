package deal_test

import (
	"errors"
	"slices"
	"testing"

	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/money"
	"github.com/chaordic-io/crm/server/internal/pipeline"
)

func i64(v int64) *int64 { return &v }
func ptr[T any](v T) *T  { return &v }

// R-3.4.1: the golden cases of the value per motion and fee type, in minor units.
func TestValueGoldenCases(t *testing.T) {
	units := money.MustDecimal("12.5")
	cases := []struct {
		name       string
		motion     pipeline.MotionType
		m          deal.Motion
		value      int64
		tcv        *int64
		incomplete []string
	}{
		{"fixed fee", pipeline.MotionConsulting, deal.Motion{FeeType: deal.FeeFixed, FixedFeeMinor: i64(1_200_000)}, 1_200_000, nil, nil},
		{"rate × units", pipeline.MotionConsulting, deal.Motion{FeeType: deal.FeeTimeAndMaterials, RateMinor: i64(120_000), RateUnit: deal.RateDay, EstimatedUnits: &units}, 1_500_000, nil, nil},
		{"rate × units, half to even", pipeline.MotionConsulting, deal.Motion{FeeType: deal.FeeTimeAndMaterials, RateMinor: i64(5), EstimatedUnits: ptr(money.MustDecimal("0.5"))}, 2, nil, nil},
		{"rate without units", pipeline.MotionConsulting, deal.Motion{FeeType: deal.FeeTimeAndMaterials, RateMinor: i64(5)}, 0, nil, []string{"estimatedUnits"}},
		{"retainer", pipeline.MotionConsulting, deal.Motion{FeeType: deal.FeeRetainer, MonthlyFeeMinor: i64(500_000), RetainerMonths: ptr(6)}, 3_000_000, nil, nil},
		{"retainer without anything", pipeline.MotionConsulting, deal.Motion{FeeType: deal.FeeRetainer}, 0, nil, []string{"monthlyFeeMinor", "retainerMonths"}},
		{"consulting without a fee type", pipeline.MotionConsulting, deal.Motion{}, 0, nil, []string{"feeType"}},
		{"fixed without a fee", pipeline.MotionConsulting, deal.Motion{FeeType: deal.FeeFixed}, 0, nil, []string{"fixedFeeMinor"}},
		{"ARR", pipeline.MotionSaaSSales, deal.Motion{MRRMinor: i64(99_00)}, 12 * 99_00, nil, nil},
		{"ARR and TCV", pipeline.MotionSaaSSales, deal.Motion{MRRMinor: i64(99_00), TermMonths: ptr(24)}, 12 * 99_00, i64(24 * 99_00), nil},
		{"SaaS without MRR", pipeline.MotionSaaSSales, deal.Motion{Seats: ptr(10)}, 0, nil, []string{"mrrMinor"}},
		{"by hand", pipeline.MotionGeneric, deal.Motion{AmountMinor: i64(4_200)}, 4_200, nil, nil},
		{"by hand, missing", pipeline.MotionGeneric, deal.Motion{}, 0, nil, []string{"amountMinor"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if r := c.m.Check(c.motion); r != nil {
				t.Fatalf("Check: %v", r)
			}
			v, err := deal.Value(c.motion, &c.m)
			if err != nil {
				t.Fatal(err)
			}
			if v.Value != c.value || !slices.Equal(v.Incomplete, c.incomplete) || (v.TCV == nil) != (c.tcv == nil) || (v.TCV != nil && *v.TCV != *c.tcv) {
				t.Fatalf("Value = %+v (tcv %v), want %d, tcv %v, incomplete %v", v, v.TCV, c.value, c.tcv, c.incomplete)
			}
		})
	}
}

// R-3.4.1: the weighted value is the value × the stage's win probability, rounded half to even.
func TestWeighted(t *testing.T) {
	for _, c := range []struct {
		value, want int64
		p           int
	}{{1000, 400, 40}, {1000, 0, 0}, {1000, 1000, 100}, {1, 0, 50}, {3, 2, 50}, {5, 2, 50}} {
		if got, err := deal.Weighted(c.value, c.p); err != nil || got != c.want {
			t.Errorf("Weighted(%d, %d) = %d, %v; want %d", c.value, c.p, got, err, c.want)
		}
	}
}

// amount draws an amount of minor units a deal takes.
func amount() *rapid.Generator[int64] { return rapid.Int64Range(0, deal.MaxAmountMinor) }

// Property: every value is 0 or more and at most MaxAmountMinor, or refused as amount_out_of_range;
// an ARR is 12 × the MRR; the TCV is the MRR × the term, at most MaxExactMinor (exact in a browser); the weighted value lies between 0 and the
// value.
func TestValueProperties(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		motion := rapid.SampledFrom(pipeline.MotionTypes).Draw(t, "motion")
		var m deal.Motion
		switch motion {
		case pipeline.MotionConsulting:
			m.FeeType = rapid.SampledFrom([]deal.FeeType{deal.FeeFixed, deal.FeeTimeAndMaterials, deal.FeeRetainer}).Draw(t, "fee")
			switch m.FeeType {
			case deal.FeeFixed:
				m.FixedFeeMinor = i64(amount().Draw(t, "fee"))
			case deal.FeeTimeAndMaterials:
				m.RateMinor = i64(amount().Draw(t, "rate"))
				u, err := money.NewDecimal(rapid.Int64Range(0, 999_999_999_999).Draw(t, "units"), 2)
				if err != nil {
					t.Fatal(err)
				}
				m.EstimatedUnits = &u
			default:
				m.MonthlyFeeMinor = i64(amount().Draw(t, "monthly"))
				m.RetainerMonths = ptr(rapid.IntRange(1, deal.MaxMonths).Draw(t, "months"))
			}
		case pipeline.MotionSaaSSales:
			m.MRRMinor = i64(amount().Draw(t, "mrr"))
			m.TermMonths = ptr(rapid.IntRange(1, deal.MaxMonths).Draw(t, "term"))
		default:
			m.AmountMinor = i64(amount().Draw(t, "amount"))
		}
		if r := m.Check(motion); r != nil {
			t.Fatalf("Check refuses drawn fields: %v", r)
		}
		v, err := deal.Value(motion, &m)
		if errors.Is(err, deal.ErrAmountOutOfRange) {
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		if v.Value < 0 || v.Value > deal.MaxAmountMinor || len(v.Incomplete) != 0 {
			t.Fatalf("Value = %+v", v)
		}
		if motion == pipeline.MotionSaaSSales {
			if v.Value != 12**m.MRRMinor || v.TCV == nil || *v.TCV != *m.MRRMinor*int64(*m.TermMonths) || *v.TCV > deal.MaxExactMinor {
				t.Fatalf("ARR %d, TCV %v from MRR %d over %d months", v.Value, v.TCV, *m.MRRMinor, *m.TermMonths)
			}
		}
		p := rapid.IntRange(0, 100).Draw(t, "probability")
		w, err := deal.Weighted(v.Value, p)
		if err != nil || w < 0 || w > v.Value {
			t.Fatalf("Weighted(%d, %d) = %d, %v", v.Value, p, w, err)
		}
	})
}

// Property: time and materials is monotonic in the units: more units never give a smaller value.
func TestTimeAndMaterialsIsMonotonicInUnits(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		rate := rapid.Int64Range(0, 10_000_000).Draw(t, "rate")
		a := rapid.Int64Range(0, 99_999_999).Draw(t, "a")
		b := rapid.Int64Range(a, 99_999_999).Draw(t, "b")
		value := func(units int64) int64 {
			u, err := money.NewDecimal(units, 2)
			if err != nil {
				t.Fatal(err)
			}
			v, err := deal.Value(pipeline.MotionConsulting, &deal.Motion{FeeType: deal.FeeTimeAndMaterials, RateMinor: &rate, EstimatedUnits: &u})
			if err != nil {
				t.Fatal(err)
			}
			return v.Value
		}
		if va, vb := value(a), value(b); va > vb {
			t.Fatalf("rate %d: %d units give %d, %d units give %d", rate, a, va, b, vb)
		}
	})
}

// R-3.4.1: a field of another motion type or fee type, and amounts, counts, decimals and dates out of
// range, are refused, each with its reason.
func TestCheckRefusesFieldsNotOfTheMotion(t *testing.T) {
	cases := []struct {
		name   string
		motion pipeline.MotionType
		m      deal.Motion
	}{
		{"a SaaS field on a consulting deal", pipeline.MotionConsulting, deal.Motion{MRRMinor: i64(1)}},
		{"a generic field on a SaaS deal", pipeline.MotionSaaSSales, deal.Motion{AmountMinor: i64(1)}},
		{"a consulting field on a generic deal", pipeline.MotionGeneric, deal.Motion{FeeType: deal.FeeFixed}},
		{"a rate on a fixed fee", pipeline.MotionConsulting, deal.Motion{FeeType: deal.FeeFixed, RateMinor: i64(1)}},
		{"a fee without a fee type", pipeline.MotionConsulting, deal.Motion{FixedFeeMinor: i64(1)}},
		{"an unknown fee type", pipeline.MotionConsulting, deal.Motion{FeeType: "hourly"}},
		{"an unknown rate unit", pipeline.MotionConsulting, deal.Motion{FeeType: deal.FeeTimeAndMaterials, RateUnit: "week"}},
		{"a negative amount", pipeline.MotionGeneric, deal.Motion{AmountMinor: i64(-1)}},
		{"too large an amount", pipeline.MotionGeneric, deal.Motion{AmountMinor: i64(deal.MaxAmountMinor + 1)}},
		{"units with three decimals", pipeline.MotionConsulting, deal.Motion{FeeType: deal.FeeTimeAndMaterials, EstimatedUnits: ptr(money.MustDecimal("1.125"))}},
		{"negative units", pipeline.MotionConsulting, deal.Motion{FeeType: deal.FeeTimeAndMaterials, EstimatedUnits: ptr(money.MustDecimal("-1"))}},
		{"no months", pipeline.MotionConsulting, deal.Motion{FeeType: deal.FeeRetainer, RetainerMonths: ptr(0)}},
		{"too many seats", pipeline.MotionSaaSSales, deal.Motion{Seats: ptr(deal.MaxSeats + 1)}},
		{"a blank plan", pipeline.MotionSaaSSales, deal.Motion{Plan: "  "}},
		{"not a date", pipeline.MotionSaaSSales, deal.Motion{TrialStart: "2026-02-30"}},
		{"a trial ending before it starts", pipeline.MotionSaaSSales, deal.Motion{TrialStart: "2026-03-01", TrialEnd: "2026-02-01"}},
		{"not a start date", pipeline.MotionConsulting, deal.Motion{ExpectedStart: "soon"}},
	}
	for _, c := range cases {
		if r := c.m.Check(c.motion); len(r) == 0 {
			t.Errorf("%s: accepted", c.name)
		}
	}
}

// A value beyond MaxAmountMinor is amount_out_of_range: an ARR of the largest MRR, a retainer of
// the largest fee for many months; so is a TCV beyond MaxExactMinor, though its ARR is in range.
func TestValueOutOfRange(t *testing.T) {
	for _, c := range []struct {
		motion pipeline.MotionType
		m      deal.Motion
	}{
		{pipeline.MotionSaaSSales, deal.Motion{MRRMinor: i64(deal.MaxAmountMinor)}},
		{pipeline.MotionConsulting, deal.Motion{FeeType: deal.FeeRetainer, MonthlyFeeMinor: i64(deal.MaxAmountMinor), RetainerMonths: ptr(2)}},
		{pipeline.MotionSaaSSales, deal.Motion{MRRMinor: i64(80_000_000_000_000), TermMonths: ptr(600)}},
	} {
		if _, err := deal.Value(c.motion, &c.m); !errors.Is(err, deal.ErrAmountOutOfRange) {
			t.Errorf("Value(%s, %+v) = %v, want amount_out_of_range", c.motion, c.m, err)
		}
	}
	// The largest TCV a browser reads exactly is accepted.
	mrr := deal.MaxExactMinor / deal.MaxMonths
	v, err := deal.Value(pipeline.MotionSaaSSales, &deal.Motion{MRRMinor: &mrr, TermMonths: ptr(deal.MaxMonths)})
	if err != nil || v.TCV == nil || *v.TCV > deal.MaxExactMinor {
		t.Errorf("TCV just within: %+v %v", v, err)
	}
}
