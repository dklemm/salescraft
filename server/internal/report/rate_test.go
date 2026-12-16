package report

import (
	"math/big"
	"testing"

	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/report/model"
)

// Property (docs/SPEC.md R-3.16.8): a rate is numerator / denominator rounded half to even to 4
// places, the same as the reference model's rounding, null exactly when the denominator is 0; an
// average (roundDiv) is the quotient rounded half to even, and a duration (decimal) is written with its
// places; a numerator or denominator beyond 2^53-1 is out of range.
func TestRateMatchesTheModel(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		den := rapid.Int64Range(0, deal.MaxExactMinor).Draw(t, "den")
		num := rapid.Int64Range(0, den).Draw(t, "num")
		r, err := newRate(big.NewInt(num), big.NewInt(den))
		if err != nil || r.Numerator != num || r.Denominator != den {
			t.Fatalf("rate %d/%d: %+v %v", num, den, r, err)
		}
		if den == 0 {
			if r.Value != nil {
				t.Fatalf("rate %d/0 = %s", num, *r.Value)
			}
			return
		}
		if want := model.Round(big.NewRat(num, den), RatePlaces); r.Value == nil || *r.Value != want {
			t.Fatalf("rate %d/%d = %v, want %s", num, den, r.Value, want)
		}
		signed := rapid.Int64Range(-deal.MaxExactMinor, deal.MaxExactMinor).Draw(t, "signed")
		divisor := rapid.Int64Range(1, 1_000_000).Draw(t, "divisor")
		if got, want := roundDiv(big.NewInt(signed), big.NewInt(divisor)).String(), model.Round(big.NewRat(signed, divisor), 0); got != want {
			t.Fatalf("%d / %d = %s, want %s", signed, divisor, got, want)
		}
		if got, want := decimal(roundDiv(big.NewInt(signed), big.NewInt(divisor)), 1), model.Round(big.NewRat(roundDiv(big.NewInt(signed), big.NewInt(divisor)).Int64(), 10), 1); got != want {
			t.Fatalf("decimal %d / %d: %s, want %s", signed, divisor, got, want)
		}
	})
	if _, err := newRate(big.NewInt(1), big.NewInt(deal.MaxExactMinor+1)); err == nil {
		t.Error("a denominator beyond 2^53-1")
	}
}
