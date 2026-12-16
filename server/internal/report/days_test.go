package report_test

import (
	"math/big"
	"testing"

	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/report"
)

// DaysOf is micros / divisor microseconds in days of 24 hours, rounded half to even to 1 place, the
// one rule for a duration in days (docs/SPEC.md §3.16): checked against exact rational arithmetic.
func TestDaysOfIsExactRounding(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		// Lengths on twentieths of a day too, so ties to even happen.
		micros := rapid.OneOf(rapid.Int64Range(0, 1<<53), rapid.Map(rapid.Int64Range(0, 1<<20), func(n int64) int64 { return n * 4_320_000_000 })).Draw(t, "micros")
		divisor := rapid.Int64Range(1, 1000).Draw(t, "divisor")
		got := report.DaysOf(big.NewInt(micros), divisor)

		tenths := new(big.Rat).SetFrac(new(big.Int).Mul(big.NewInt(micros), big.NewInt(10)), new(big.Int).Mul(big.NewInt(divisor), big.NewInt(86_400_000_000)))
		floor := new(big.Int).Quo(tenths.Num(), tenths.Denom())
		rem := new(big.Rat).Sub(tenths, new(big.Rat).SetInt(floor))
		switch c := rem.Cmp(big.NewRat(1, 2)); {
		case c > 0, c == 0 && floor.Bit(0) == 1:
			floor.Add(floor, big.NewInt(1))
		}
		want := new(big.Rat).SetFrac(floor, big.NewInt(10)).FloatString(1)
		if got != want {
			t.Fatalf("DaysOf(%d, %d) = %s, want %s", micros, divisor, got, want)
		}
	})
	for _, c := range []struct {
		micros, divisor int64
		want            string
	}{
		{0, 1, "0.0"},
		{86_400_000_000, 1, "1.0"},
		{4_320_000_000 * 3, 1, "0.2"}, // 0.15 days: a tie, to even
		{4_320_000_000 * 5, 1, "0.2"}, // 0.25 days: a tie, to even
		{4_320_000_000 * 7, 2, "0.2"}, // 0.175 days
	} {
		if got := report.DaysOf(big.NewInt(c.micros), c.divisor); got != c.want {
			t.Errorf("DaysOf(%d, %d) = %s, want %s", c.micros, c.divisor, got, c.want)
		}
	}
}
