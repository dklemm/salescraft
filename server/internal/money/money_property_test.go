package money_test

import (
	"errors"
	"math"
	"math/big"
	"testing"

	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/money"
)

// decimal draws a Decimal of any sign and scale, its coefficient biased to small values and the
// edges of int64.
func decimal() *rapid.Generator[money.Decimal] {
	return rapid.Custom(func(t *rapid.T) money.Decimal {
		coef := rapid.OneOf(rapid.Int64Range(-1000, 1000), rapid.Int64(), rapid.SampledFrom([]int64{math.MinInt64, math.MaxInt64, 0, 1, -1})).Draw(t, "coef")
		d, err := money.NewDecimal(coef, rapid.IntRange(0, money.MaxScale).Draw(t, "scale"))
		if err != nil {
			t.Fatal(err)
		}
		return d
	})
}

func minorUnits() *rapid.Generator[int64] {
	return rapid.OneOf(rapid.Int64Range(-1_000_000, 1_000_000), rapid.Int64(), rapid.SampledFrom([]int64{math.MinInt64, math.MaxInt64, 0}))
}

// exact is minor × factor as an exact rational.
func exact(minor int64, f money.Decimal) *big.Rat {
	r, ok := new(big.Rat).SetString(f.String())
	if !ok {
		panic("decimal text " + f.String())
	}
	return r.Mul(r, new(big.Rat).SetInt64(minor))
}

// MulRound is within half a minor unit of the exact product, an exact half goes to the even
// neighbour, and a result that would not fit int64 is refused instead of wrapping round.
func TestMulRoundIsTheExactProductRoundedHalfEven(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		minor, f := minorUnits().Draw(t, "minor"), decimal().Draw(t, "factor")
		want := exact(minor, f)
		got, err := money.MulRound(minor, f)
		expected := roundHalfEven(want)
		if !expected.IsInt64() {
			if !errors.Is(err, money.ErrOutOfRange) {
				t.Fatalf("%d × %s = %d, %v; want ErrOutOfRange for %s", minor, f, got, err, expected)
			}
			return
		}
		if err != nil || got != expected.Int64() {
			t.Fatalf("%d × %s = %d, %v; want %s (exact %s)", minor, f, got, err, expected, want.FloatString(3))
		}
	})
}

// roundHalfEven is r rounded to the nearest integer, an exact half to the even neighbour, computed
// independently of MulRound: the floor, then up when the remainder is over a half, or a half and the
// floor is odd.
func roundHalfEven(r *big.Rat) *big.Int {
	floor := new(big.Int).Div(r.Num(), r.Denom()) // Euclidean: floor for a positive denominator
	rem := new(big.Rat).Sub(r, new(big.Rat).SetInt(floor))
	if c := rem.Cmp(big.NewRat(1, 2)); c > 0 || (c == 0 && floor.Bit(0) == 1) {
		floor.Add(floor, big.NewInt(1))
	}
	return floor
}

// The rounding the property checks against is itself right at the edges a sampled run rarely hits.
func TestRoundHalfEven(t *testing.T) {
	maxPlus := func(num, den int64) *big.Rat {
		return new(big.Rat).Add(new(big.Rat).SetInt64(math.MaxInt64), big.NewRat(num, den))
	}
	cases := []struct {
		r    *big.Rat
		want *big.Int
	}{
		{big.NewRat(5, 2), big.NewInt(2)},
		{big.NewRat(7, 2), big.NewInt(4)},
		{big.NewRat(-5, 2), big.NewInt(-2)},
		{big.NewRat(-7, 2), big.NewInt(-4)},
		{big.NewRat(-13, 10), big.NewInt(-1)},
		{big.NewRat(-17, 10), big.NewInt(-2)},
		{maxPlus(2, 5), big.NewInt(math.MaxInt64)},                                  // fits: a refusal would be wrong
		{maxPlus(1, 2), new(big.Int).Add(big.NewInt(math.MaxInt64), big.NewInt(1))}, // MaxInt64 is odd: up, out of range
	}
	for _, c := range cases {
		if got := roundHalfEven(c.r); got.Cmp(c.want) != 0 {
			t.Errorf("roundHalfEven(%s) = %s, want %s", c.r, got, c.want)
		}
	}
}

// Cmp orders decimals as their exact values do, whatever their scales.
func TestDecimalCmpIsTheExactOrder(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		a, b := decimal().Draw(t, "a"), decimal().Draw(t, "b")
		ra, okA := new(big.Rat).SetString(a.String())
		rb, okB := new(big.Rat).SetString(b.String())
		if !okA || !okB {
			t.Fatalf("decimal text %s, %s", a, b)
		}
		if got, want := a.Cmp(b), ra.Cmp(rb); got != want {
			t.Fatalf("%s Cmp %s = %d, want %d", a, b, got, want)
		}
	})
}

// Multiplying by one, at any scale, changes nothing.
func TestMulRoundByOneIsIdentity(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		minor := minorUnits().Draw(t, "minor")
		scale := rapid.IntRange(0, money.MaxScale).Draw(t, "scale")
		coef := int64(1)
		for range scale {
			coef *= 10
		}
		one, err := money.NewDecimal(coef, scale)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := money.MulRound(minor, one); err != nil || got != minor {
			t.Fatalf("%d × %s = %d, %v", minor, one, got, err)
		}
	})
}

// A larger factor never gives a smaller result for a non-negative amount (and never a larger one for
// a negative amount): rounding keeps the order.
func TestMulRoundIsMonotonicInTheFactor(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		minor := minorUnits().Draw(t, "minor")
		a, b := decimal().Draw(t, "a"), decimal().Draw(t, "b")
		if a.Cmp(b) > 0 {
			a, b = b, a
		}
		ra, errA := money.MulRound(minor, a)
		rb, errB := money.MulRound(minor, b)
		if errA != nil || errB != nil {
			return // out of range: TestMulRoundIsTheExactProductRoundedHalfEven covers refusals
		}
		if (minor >= 0 && ra > rb) || (minor < 0 && ra < rb) {
			t.Fatalf("%d × %s = %d but %d × %s = %d", minor, a, ra, minor, b, rb)
		}
	})
}

// Every amount of every currency survives formatting in the major unit and parsing back.
func TestFormatParseRoundTrip(t *testing.T) {
	currencies := money.Currencies()
	rapid.Check(t, func(t *rapid.T) {
		c := rapid.SampledFrom(currencies).Draw(t, "currency")
		minor := minorUnits().Draw(t, "minor")
		text := c.Format(minor)
		back, err := c.ParseMajor(text)
		if err != nil || back != minor {
			t.Fatalf("%s %d → %q → %d, %v", c.Code, minor, text, back, err)
		}
	})
}

// A decimal survives its text form with its scale, and its text is what ParseDecimal reads.
func TestDecimalTextRoundTrip(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		d := decimal().Draw(t, "d")
		text, err := d.MarshalText()
		if err != nil {
			t.Fatal(err)
		}
		var back money.Decimal
		if err := back.UnmarshalText(text); err != nil {
			t.Fatalf("%s: %v", text, err)
		}
		if back != d {
			t.Fatalf("%s → %s", d, back)
		}
	})
}

// Sums either are exact or are refused: never a wrapped result.
func TestAddAndMulIntNeverOverflowSilently(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		a, b := minorUnits().Draw(t, "a"), minorUnits().Draw(t, "b")
		check := func(op string, got int64, err error, want *big.Int) {
			if want.IsInt64() != (err == nil) || (err == nil && got != want.Int64()) {
				t.Fatalf("%d %s %d = %d, %v; want %s", a, op, b, got, err, want)
			}
			if err != nil && !errors.Is(err, money.ErrOutOfRange) {
				t.Fatalf("%d %s %d: %v", a, op, b, err)
			}
		}
		sum, err := money.AddMinor(a, b)
		check("+", sum, err, new(big.Int).Add(big.NewInt(a), big.NewInt(b)))
		prod, err := money.MulInt(a, b)
		check("×", prod, err, new(big.Int).Mul(big.NewInt(a), big.NewInt(b)))
	})
}
