package money

import (
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strings"
)

// MaxScale is the most digits a Decimal has after the decimal point.
const MaxScale = 18

// ErrInvalidDecimal is text that is not a Decimal.
var ErrInvalidDecimal = errors.New("invalid_decimal")

// Decimal is an exact decimal number for rates, units and factors (8.5 days, a 12.5 % discount): a
// coefficient and a scale, coef × 10^-scale. Its text form, in JSON too, is a string such as "8.50",
// never a JSON number, so no client parses it as a float. It keeps the scale it was written with
// ("8.50" stays "8.50"); Cmp compares values. The zero value is 0.
type Decimal struct {
	coef  int64
	scale int
}

// NewDecimal is coef × 10^-scale; scale is at most MaxScale.
func NewDecimal(coef int64, scale int) (Decimal, error) {
	if scale < 0 || scale > MaxScale {
		return Decimal{}, fmt.Errorf("money: scale %d: %w", scale, ErrInvalidDecimal)
	}
	return Decimal{coef: coef, scale: scale}, nil
}

// DecimalFromInt is n as a Decimal with no fraction digits.
func DecimalFromInt(n int64) Decimal { return Decimal{coef: n} }

// Percent is p / 100 (a win probability of 40 is 0.40).
func Percent(p int64) Decimal { return Decimal{coef: p, scale: 2} }

var decimalText = regexp.MustCompile(`^-?(\d+)(?:\.(\d+))?$`)

// maxDecimalText bounds the text a Decimal is parsed from, so no one makes the server parse a
// megabyte of digits.
const maxDecimalText = 40

// ParseDecimal reads a decimal in plain notation: an optional leading minus, digits, and optionally a
// point and at most MaxScale digits ("8", "-0.5", "1200.00"). No exponent, no plus sign, no grouping,
// no leading or trailing point. The value must fit an int64 coefficient (about 18 significant digits).
func ParseDecimal(s string) (Decimal, error) {
	if len(s) > maxDecimalText { // before the regex, and never quoted: errors reach problem answers
		return Decimal{}, fmt.Errorf("money: decimal text longer than %d bytes: %w", maxDecimalText, ErrInvalidDecimal)
	}
	m := decimalText.FindStringSubmatch(s)
	if len(m) != 3 || len(m[2]) > MaxScale {
		return Decimal{}, fmt.Errorf("money: %q: %w", s, ErrInvalidDecimal)
	}
	n, ok := new(big.Int).SetString(m[1]+m[2], 10)
	if ok && strings.HasPrefix(s, "-") {
		n.Neg(n) // before the range check: -9223372036854775808 fits, its magnitude does not
	}
	if !ok || !n.IsInt64() {
		return Decimal{}, fmt.Errorf("money: %q: %w", s, ErrInvalidDecimal)
	}
	return Decimal{coef: n.Int64(), scale: len(m[2])}, nil
}

// MustDecimal is ParseDecimal for constants; it panics on text that is not a decimal.
func MustDecimal(s string) Decimal {
	d, err := ParseDecimal(s)
	if err != nil {
		panic(err)
	}
	return d
}

// String is the decimal in plain notation with its scale: "8.50", "-0.05", "12". It is also the text
// of an amount in its major unit (Currency.Format).
func (d Decimal) String() string {
	neg := d.coef < 0
	// The magnitude as a big.Int, so math.MinInt64 has one too.
	mag := new(big.Int).Abs(big.NewInt(d.coef)).String()
	scale := d.scale
	if len(mag) <= scale {
		mag = strings.Repeat("0", scale-len(mag)+1) + mag
	}
	s := mag
	if scale > 0 {
		s = mag[:len(mag)-scale] + "." + mag[len(mag)-scale:]
	}
	if neg {
		s = "-" + s
	}
	return s
}

// Scale is the number of digits after the decimal point.
func (d Decimal) Scale() int { return d.scale }

// Sign is -1, 0 or 1.
func (d Decimal) Sign() int {
	switch {
	case d.coef < 0:
		return -1
	case d.coef > 0:
		return 1
	}
	return 0
}

// Cmp compares the values of d and e (-1, 0, 1), whatever their scales: "1.50" equals "1.5".
func (d Decimal) Cmp(e Decimal) int {
	a := new(big.Int).Mul(big.NewInt(d.coef), pow10(e.scale))
	b := new(big.Int).Mul(big.NewInt(e.coef), pow10(d.scale))
	return a.Cmp(b)
}

// MarshalText is the String form; JSON carries it as a string.
func (d Decimal) MarshalText() ([]byte, error) { return []byte(d.String()), nil }

// UnmarshalText reads the ParseDecimal form. JSON numbers are refused: a decimal is sent as a string.
func (d *Decimal) UnmarshalText(text []byte) error {
	v, err := ParseDecimal(string(text))
	if err != nil {
		return err
	}
	*d = v
	return nil
}
