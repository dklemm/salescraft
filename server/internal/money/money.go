// Package money is the CRM's arithmetic on money: amounts in integer minor units of an ISO 4217
// currency, decimals for rates and units, and rounding half to even. It never uses floats (CLAUDE.md
// "Money"). It is pure: no I/O, no clock, no dependency beyond the standard library.
package money

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"regexp"
	"slices"
	"strings"
)

// Codes of the errors this package returns, for the adapters' problem answers (422).
const (
	// CodeOutOfRange: a result does not fit a 64-bit count of minor units.
	CodeOutOfRange = "amount_out_of_range"
	// CodeUnknownCurrency: not a currency of the table (Currencies).
	CodeUnknownCurrency = "unknown_currency"
)

var (
	// ErrOutOfRange is a result outside the int64 range of minor units: refused, never wrapped round.
	ErrOutOfRange = errors.New(CodeOutOfRange)
	// ErrUnknownCurrency is a code that is not in the ISO 4217 table.
	ErrUnknownCurrency = errors.New(CodeUnknownCurrency)
	// ErrCurrencyMismatch is arithmetic on amounts of two currencies (there is no FX in v0.1, D15).
	ErrCurrencyMismatch = errors.New("currency_mismatch")
	// ErrInvalidAmount is text that is not an amount in the currency's major unit.
	ErrInvalidAmount = errors.New("invalid_amount")
)

// Code is an ISO 4217 alphabetic currency code, e.g. EUR.
type Code string

// Exponent is the code's minor-unit exponent, and whether the code is a currency of the table.
func (c Code) Exponent() (int, bool) {
	e, ok := iso4217[c]
	return e, ok
}

// ParseCode returns s as a currency of the table; it is case-sensitive (codes are upper case).
func ParseCode(s string) (Code, error) {
	c := Code(s)
	if _, ok := c.Exponent(); !ok {
		return "", fmt.Errorf("money: %q: %w", s, ErrUnknownCurrency)
	}
	return c, nil
}

// Currency is a currency a deal can be priced in, with its minor-unit exponent.
type Currency struct {
	Code     Code `json:"code" doc:"The ISO 4217 alphabetic code"`
	Exponent int  `json:"exponent" minimum:"0" maximum:"4" doc:"Digits after the decimal point: amounts are counted in 10^-exponent of the currency (JPY 0, EUR 2, BHD 3)"`
}

// Currencies is every currency of the table, by code.
func Currencies() []Currency {
	out := make([]Currency, 0, len(iso4217))
	for c, e := range iso4217 {
		out = append(out, Currency{Code: c, Exponent: e})
	}
	slices.SortFunc(out, func(a, b Currency) int { return strings.Compare(string(a.Code), string(b.Code)) })
	return out
}

// Lookup is the currency of a code, and whether the table has it.
func Lookup(code Code) (Currency, bool) {
	e, ok := code.Exponent()
	return Currency{Code: code, Exponent: e}, ok
}

// Amount is an amount of money: a count of minor units of a currency (EUR 12.30 is {1230, EUR}).
type Amount struct {
	Minor    int64 `json:"amountMinor" doc:"The amount in minor units of the currency (cents for EUR)"`
	Currency Code  `json:"currency" doc:"The ISO 4217 alphabetic code"`
}

// NewAmount is an amount of a currency of the table.
func NewAmount(minor int64, code Code) (Amount, error) {
	if _, ok := code.Exponent(); !ok {
		return Amount{}, fmt.Errorf("money: %q: %w", code, ErrUnknownCurrency)
	}
	return Amount{Minor: minor, Currency: code}, nil
}

// Add is a + b, of the same currency; a sum outside int64 is ErrOutOfRange.
func (a Amount) Add(b Amount) (Amount, error) {
	if a.Currency != b.Currency {
		return Amount{}, fmt.Errorf("money: add %s to %s: %w", b.Currency, a.Currency, ErrCurrencyMismatch)
	}
	sum, err := AddMinor(a.Minor, b.Minor)
	if err != nil {
		return Amount{}, err
	}
	return Amount{Minor: sum, Currency: a.Currency}, nil
}

// AddMinor is a + b, or ErrOutOfRange when the sum does not fit int64.
func AddMinor(a, b int64) (int64, error) {
	if (b > 0 && a > math.MaxInt64-b) || (b < 0 && a < math.MinInt64-b) {
		return 0, fmt.Errorf("money: %d + %d: %w", a, b, ErrOutOfRange)
	}
	return a + b, nil
}

// MulInt is minor × n (a monthly fee × months, MRR × 12), or ErrOutOfRange when the product does not
// fit int64.
func MulInt(minor, n int64) (int64, error) {
	p := new(big.Int).Mul(big.NewInt(minor), big.NewInt(n))
	if !p.IsInt64() {
		return 0, fmt.Errorf("money: %d × %d: %w", minor, n, ErrOutOfRange)
	}
	return p.Int64(), nil
}

// MulRound is minor × factor rounded half to even to a whole minor unit (a rate × units, a value ×
// a win probability), or ErrOutOfRange when the result does not fit int64. Half to even ("banker's
// rounding") keeps sums of many rounded values unbiased.
func MulRound(minor int64, factor Decimal) (int64, error) {
	p := new(big.Int).Mul(big.NewInt(minor), big.NewInt(factor.coef))
	d := pow10(factor.scale)
	q, r := new(big.Int).QuoRem(p, d, new(big.Int)) // truncated towards zero; r has p's sign
	twice := new(big.Int).Abs(r)
	twice.Lsh(twice, 1)
	if c := twice.Cmp(d); c > 0 || (c == 0 && q.Bit(0) == 1) {
		if p.Sign() < 0 {
			q.Sub(q, big.NewInt(1))
		} else {
			q.Add(q, big.NewInt(1))
		}
	}
	if !q.IsInt64() {
		return 0, fmt.Errorf("money: %d × %s: %w", minor, factor, ErrOutOfRange)
	}
	return q.Int64(), nil
}

// pow10 is 10^n as a big.Int.
func pow10(n int) *big.Int {
	return new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(n)), nil)
}

// Format is minor units as a plain decimal in the major unit, with the currency's exponent: 1230 EUR
// is "12.30", 5 JPY is "5", -5 EUR is "-0.05". It is the canonical text, not a localised one (the web
// formats with Intl).
func (c Currency) Format(minor int64) string {
	return Decimal{coef: minor, scale: c.Exponent}.String()
}

var majorAmount = regexp.MustCompile(`^(-?)(\d{1,20})(?:\.(\d{1,4}))?$`)

// maxMajorText is the longest text majorAmount can match: a minus, 20 digits, a point and 4 digits.
const maxMajorText = 1 + 20 + 1 + 4

// ParseMajor is the text of an amount in the major unit ("12.30", "-5", "0.5") as minor units. It
// takes at most the currency's exponent of fraction digits (never rounds) and refuses anything else
// (signs other than a leading minus, exponents, grouping) with ErrInvalidAmount, and an amount
// outside int64 with ErrOutOfRange.
func (c Currency) ParseMajor(s string) (int64, error) {
	if len(s) > maxMajorText { // before the regex, and never quoted: errors reach problem answers
		return 0, fmt.Errorf("money: amount text longer than %d bytes in %s: %w", maxMajorText, c.Code, ErrInvalidAmount)
	}
	m := majorAmount.FindStringSubmatch(s)
	if len(m) != 4 || len(m[3]) > c.Exponent {
		return 0, fmt.Errorf("money: %q in %s: %w", s, c.Code, ErrInvalidAmount)
	}
	n, ok := new(big.Int).SetString(m[2]+m[3]+strings.Repeat("0", c.Exponent-len(m[3])), 10)
	if !ok {
		return 0, fmt.Errorf("money: %q in %s: %w", s, c.Code, ErrInvalidAmount)
	}
	if m[1] == "-" {
		n.Neg(n)
	}
	if !n.IsInt64() {
		return 0, fmt.Errorf("money: %q in %s: %w", s, c.Code, ErrOutOfRange)
	}
	return n.Int64(), nil
}
