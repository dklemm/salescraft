package money_test

import (
	"errors"
	"math/big"
	"regexp"
	"strings"
	"testing"

	"github.com/chaordic-io/crm/server/internal/money"
)

// decimalSchema is the schema the API gives a decimal (httpapi's decimalString: this pattern, with \d
// for [0-9] as RE2 reads it, and a maxLength of 40); ParseDecimal must accept what it admits, short of
// a value too large for int64.
var decimalSchema = regexp.MustCompile(`^-?\d+(\.\d{1,18})?$`)

const decimalSchemaMaxLength = 40

// ParseDecimal never panics; it accepts exactly the schema's text whose value fits; what it accepts
// keeps its value through String and back, and what it refuses is ErrInvalidDecimal.
func FuzzParseDecimal(f *testing.F) {
	for _, s := range []string{
		"8", "-0.5", "1200.00", "", "-", "1.", ".5", "+1", "1e3", "08.50", "-0",
		"9223372036854775807", "-9223372036854775808", "9223372036854775808", "0.000000000000000001",
		"0.0000000000000000001", strings.Repeat("1", 41), "1,5", " 1", "١",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		d, err := money.ParseDecimal(s)
		admitted := len(s) <= decimalSchemaMaxLength && decimalSchema.MatchString(s)
		if err != nil {
			if !errors.Is(err, money.ErrInvalidDecimal) {
				t.Fatalf("ParseDecimal(%q): %v", s, err)
			}
			if strings.Contains(err.Error(), s) && len(s) > decimalSchemaMaxLength {
				t.Fatalf("ParseDecimal(%q): the error quotes the oversized input", s)
			}
			if admitted && fitsInt64(strings.Replace(s, ".", "", 1)) {
				t.Fatalf("ParseDecimal(%q) refused what the schema admits: %v", s, err)
			}
			return
		}
		if !admitted {
			t.Fatalf("ParseDecimal(%q) = %s, but the schema refuses it", s, d)
		}
		back, err := money.ParseDecimal(d.String())
		if err != nil || back != d {
			t.Fatalf("%q → %s → %s, %v", s, d, back, err)
		}
		in, _ := new(big.Rat).SetString(s)
		out, _ := new(big.Rat).SetString(d.String())
		if in == nil || out == nil || in.Cmp(out) != 0 {
			t.Fatalf("%q read as %s", s, d)
		}
	})
}

// fitsInt64 is whether the digits (with an optional leading minus) are an int64.
func fitsInt64(digits string) bool {
	n, ok := new(big.Int).SetString(digits, 10)
	return ok && n.IsInt64()
}

// ParseMajor never panics, in any currency; what it accepts is the exact value in minor units and
// survives Format and back; what it refuses is ErrInvalidAmount or ErrOutOfRange.
func FuzzParseMajor(f *testing.F) {
	for _, s := range []string{
		"12.30", "-5", "0.5", "0.005", "1.2345", "1.23456", "", "-", "1.", ".5", "+1",
		"92233720368547758.07", "92233720368547758.08", "-92233720368547758.08", strings.Repeat("9", 21),
		strings.Repeat("1", 100),
	} {
		f.Add(s)
	}
	currencies := money.Currencies()
	f.Fuzz(func(t *testing.T, s string) {
		for _, c := range currencies {
			minor, err := c.ParseMajor(s)
			if err != nil {
				if !errors.Is(err, money.ErrInvalidAmount) && !errors.Is(err, money.ErrOutOfRange) {
					t.Fatalf("%s ParseMajor(%q): %v", c.Code, s, err)
				}
				if len(s) > 26 && strings.Contains(err.Error(), s) {
					t.Fatalf("%s ParseMajor(%q): the error quotes the oversized input", c.Code, s)
				}
				continue
			}
			want, ok := new(big.Rat).SetString(s)
			if !ok {
				t.Fatalf("%s ParseMajor(%q) = %d, but it is no number", c.Code, s, minor)
			}
			scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(c.Exponent)), nil)
			want.Mul(want, new(big.Rat).SetInt(scale))
			if !want.IsInt() || want.Num().Cmp(big.NewInt(minor)) != 0 {
				t.Fatalf("%s ParseMajor(%q) = %d, want %s", c.Code, s, minor, want)
			}
			if back, err := c.ParseMajor(c.Format(minor)); err != nil || back != minor {
				t.Fatalf("%s %q → %d → %q → %d, %v", c.Code, s, minor, c.Format(minor), back, err)
			}
		}
	})
}
