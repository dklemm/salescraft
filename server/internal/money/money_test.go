package money_test

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/chaordic-io/crm/server/internal/money"
)

// The table is ISO 4217 List One (2026-09-17) without funds and codes without a minor unit: the
// exponents of well-known currencies, and what it leaves out.
func TestCurrencyTable(t *testing.T) {
	want := map[money.Code]int{
		"EUR": 2, "USD": 2, "GBP": 2, "CHF": 2, "SEK": 2, "NOK": 2, "DKK": 2, "JPY": 0, "KRW": 0,
		"ISK": 0, "CLP": 0, "BHD": 3, "KWD": 3, "TND": 3, "XCG": 2, "ZWG": 2, "SLE": 2,
	}
	for code, exp := range want {
		if got, ok := code.Exponent(); !ok || got != exp {
			t.Errorf("%s: exponent %d, %v; want %d", code, got, ok, exp)
		}
	}
	// Funds, metals, units of account, testing codes and withdrawn currencies are not prices.
	for _, code := range []money.Code{"CLF", "UYW", "USN", "CHE", "BOV", "XAU", "XDR", "XTS", "XXX", "HRK", "ANG", "ZWL", "SLL", "eur", ""} {
		if _, ok := code.Exponent(); ok {
			t.Errorf("%q is in the table", code)
		}
	}
	all := money.Currencies()
	if len(all) != 155 {
		t.Errorf("%d currencies, want 155", len(all))
	}
	for i, c := range all {
		if len(c.Code) != 3 || strings.ToUpper(string(c.Code)) != string(c.Code) {
			t.Errorf("code %q", c.Code)
		}
		if c.Exponent != 0 && c.Exponent != 2 && c.Exponent != 3 {
			t.Errorf("%s: exponent %d", c.Code, c.Exponent)
		}
		if i > 0 && all[i-1].Code >= c.Code {
			t.Errorf("not by code at %d: %s after %s", i, c.Code, all[i-1].Code)
		}
	}
}

func TestParseCodeAndLookup(t *testing.T) {
	if c, err := money.ParseCode("EUR"); err != nil || c != "EUR" {
		t.Errorf("EUR: %q %v", c, err)
	}
	if _, err := money.ParseCode("EURO"); !errors.Is(err, money.ErrUnknownCurrency) {
		t.Errorf("EURO: %v", err)
	}
	if c, ok := money.Lookup("JPY"); !ok || c.Exponent != 0 {
		t.Errorf("JPY: %+v %v", c, ok)
	}
	if _, ok := money.Lookup("ABC"); ok {
		t.Error("ABC found")
	}
}

func TestAmount(t *testing.T) {
	a, err := money.NewAmount(1230, "EUR")
	if err != nil {
		t.Fatal(err)
	}
	if _, errXXX := money.NewAmount(1, "XXX"); !errors.Is(errXXX, money.ErrUnknownCurrency) {
		t.Errorf("XXX: %v", errXXX)
	}
	sum, err := a.Add(money.Amount{Minor: 70, Currency: "EUR"})
	if err != nil || sum != (money.Amount{Minor: 1300, Currency: "EUR"}) {
		t.Errorf("sum %+v %v", sum, err)
	}
	if _, errUSD := a.Add(money.Amount{Minor: 1, Currency: "USD"}); !errors.Is(errUSD, money.ErrCurrencyMismatch) {
		t.Errorf("EUR + USD: %v", errUSD)
	}
	if _, errMax := (money.Amount{Minor: math.MaxInt64, Currency: "EUR"}).Add(money.Amount{Minor: 1, Currency: "EUR"}); !errors.Is(errMax, money.ErrOutOfRange) {
		t.Errorf("overflow: %v", errMax)
	}
	if data, _ := json.Marshal(a); string(data) != `{"amountMinor":1230,"currency":"EUR"}` {
		t.Errorf("JSON %s", data)
	}
}

func TestAddAndMulInt(t *testing.T) {
	if _, err := money.AddMinor(math.MinInt64, -1); !errors.Is(err, money.ErrOutOfRange) {
		t.Errorf("underflow: %v", err)
	}
	if n, err := money.AddMinor(math.MinInt64, math.MaxInt64); err != nil || n != -1 {
		t.Errorf("min + max: %d %v", n, err)
	}
	// A retainer: 4 500.00 a month for 6 months; ARR from an MRR of 99.00.
	if n, err := money.MulInt(450000, 6); err != nil || n != 2700000 {
		t.Errorf("retainer %d %v", n, err)
	}
	if n, err := money.MulInt(9900, 12); err != nil || n != 118800 {
		t.Errorf("ARR %d %v", n, err)
	}
	if _, err := money.MulInt(math.MaxInt64/2+1, 2); !errors.Is(err, money.ErrOutOfRange) {
		t.Errorf("overflow: %v", err)
	}
}

// Golden cases of half-to-even rounding, the deal-value shapes of docs/proposals/crm-core.md §3.2.
func TestMulRound(t *testing.T) {
	cases := []struct {
		minor  int64
		factor string
		want   int64
	}{
		{120000, "8.5", 1020000}, // a day rate of 1 200.00 × 8.5 days
		{120000, "1", 120000},
		{100000, "0.40", 40000}, // weighted at 40 %
		{5, "0.5", 2},           // 2.5 → 2 (even)
		{15, "0.5", 8},          // 7.5 → 8 (even)
		{25, "0.1", 2},          // 2.5 → 2
		{35, "0.1", 4},          // 3.5 → 4
		{-5, "0.5", -2},         // -2.5 → -2
		{-15, "0.5", -8},        // -7.5 → -8
		{-26, "0.1", -3},        // -2.6 → -3
		{-24, "0.1", -2},        // -2.4 → -2
		{1, "0.49", 0},
		{1, "0.51", 1},
		{999, "0", 0},
		{12345, "-1", -12345},
		{1, "0.000000000000000001", 0},
		{math.MaxInt64, "1", math.MaxInt64},
		{math.MinInt64, "1.000", math.MinInt64},
		{math.MaxInt64, "0.5", 4611686018427387904}, // 4611686018427387903.5 → even
	}
	for _, c := range cases {
		got, err := money.MulRound(c.minor, money.MustDecimal(c.factor))
		if err != nil || got != c.want {
			t.Errorf("MulRound(%d, %s) = %d, %v; want %d", c.minor, c.factor, got, err, c.want)
		}
	}
	for _, c := range []struct {
		minor  int64
		factor string
	}{{math.MaxInt64, "1.01"}, {math.MinInt64, "-1"}, {math.MaxInt64, "2"}, {math.MaxInt64 / 2, "2.000000000000000001"}} {
		if got, err := money.MulRound(c.minor, money.MustDecimal(c.factor)); !errors.Is(err, money.ErrOutOfRange) {
			t.Errorf("MulRound(%d, %s) = %d, %v; want out of range", c.minor, c.factor, got, err)
		}
	}
}

func TestFormatAndParseMajor(t *testing.T) {
	eur, _ := money.Lookup("EUR")
	jpy, _ := money.Lookup("JPY")
	bhd, _ := money.Lookup("BHD")
	formats := []struct {
		c     money.Currency
		minor int64
		want  string
	}{
		{eur, 1230, "12.30"},
		{eur, 5, "0.05"},
		{eur, -5, "-0.05"},
		{eur, 0, "0.00"},
		{jpy, 5, "5"},
		{jpy, -1200, "-1200"},
		{bhd, 1, "0.001"},
		{bhd, 12345, "12.345"},
		{eur, math.MinInt64, "-92233720368547758.08"},
		{eur, math.MaxInt64, "92233720368547758.07"},
	}
	for _, f := range formats {
		if got := f.c.Format(f.minor); got != f.want {
			t.Errorf("%s Format(%d) = %q, want %q", f.c.Code, f.minor, got, f.want)
		}
	}
	parses := []struct {
		c    money.Currency
		text string
		want int64
	}{
		{eur, "12.30", 1230},
		{eur, "12.3", 1230},
		{eur, "12", 1200},
		{eur, "-0.05", -5},
		{eur, "007", 700},
		{jpy, "1200", 1200},
		{bhd, "0.5", 500},
		{eur, "-92233720368547758.08", math.MinInt64},
	}
	for _, p := range parses {
		if got, err := p.c.ParseMajor(p.text); err != nil || got != p.want {
			t.Errorf("%s ParseMajor(%q) = %d, %v; want %d", p.c.Code, p.text, got, err, p.want)
		}
	}
	for _, bad := range []struct {
		c    money.Currency
		text string
	}{{eur, "12.345"}, {jpy, "1.5"}, {eur, ""}, {eur, "1,000"}, {eur, "+1"}, {eur, "1e3"}, {eur, ".5"}, {eur, "5."}, {eur, " 5"}} {
		if _, err := bad.c.ParseMajor(bad.text); !errors.Is(err, money.ErrInvalidAmount) {
			t.Errorf("%s ParseMajor(%q): %v", bad.c.Code, bad.text, err)
		}
	}
	if _, err := eur.ParseMajor("92233720368547758.08"); !errors.Is(err, money.ErrOutOfRange) {
		t.Errorf("past MaxInt64: %v", err)
	}
}

func TestDecimal(t *testing.T) {
	for text, want := range map[string]string{
		"8.50": "8.50", "-0.5": "-0.5", "0": "0", "-0": "0", "007.10": "7.10", "0.000000000000000001": "0.000000000000000001",
		// Regression: the most negative coefficient parses, though its magnitude exceeds int64.
		"-9223372036854775808": "-9223372036854775808", "-922337203.6854775808": "-922337203.6854775808",
	} {
		d, err := money.ParseDecimal(text)
		if err != nil || d.String() != want {
			t.Errorf("ParseDecimal(%q) = %s, %v; want %s", text, d, err, want)
		}
	}
	for _, bad := range []string{"", "-", ".5", "5.", "1e3", "+1", "1,5", " 1", "0x10", "1.0000000000000000000", "9223372036854775808", strings.Repeat("0", 41)} {
		if _, err := money.ParseDecimal(bad); !errors.Is(err, money.ErrInvalidDecimal) {
			t.Errorf("ParseDecimal(%q): %v", bad, err)
		}
	}
	if money.MustDecimal("1.50").Cmp(money.MustDecimal("1.5")) != 0 || money.MustDecimal("2").Cmp(money.MustDecimal("1.99")) != 1 {
		t.Error("Cmp")
	}
	if money.MustDecimal("-3").Sign() != -1 || money.MustDecimal("0.00").Sign() != 0 || money.Percent(40).Sign() != 1 {
		t.Error("Sign")
	}
	if money.Percent(40).String() != "0.40" || money.DecimalFromInt(12).String() != "12" || money.MustDecimal("1.250").Scale() != 3 {
		t.Error("constructors")
	}
	if d, err := money.NewDecimal(-125, 2); err != nil || d.String() != "-1.25" {
		t.Errorf("NewDecimal %s %v", d, err)
	}
	for _, scale := range []int{-1, money.MaxScale + 1} {
		if _, err := money.NewDecimal(1, scale); !errors.Is(err, money.ErrInvalidDecimal) {
			t.Errorf("scale %d: %v", scale, err)
		}
	}
	defer func() {
		if recover() == nil {
			t.Error("MustDecimal of junk did not panic")
		}
	}()
	money.MustDecimal("junk")
}

// A decimal travels as a JSON string and only as one: a JSON number would invite floats.
func TestDecimalJSON(t *testing.T) {
	var v struct {
		Units money.Decimal `json:"units"`
	}
	if err := json.Unmarshal([]byte(`{"units":"8.50"}`), &v); err != nil || v.Units.String() != "8.50" {
		t.Errorf("decode %s %v", v.Units, err)
	}
	data, err := json.Marshal(v)
	if err != nil || string(data) != `{"units":"8.50"}` {
		t.Errorf("encode %s %v", data, err)
	}
	for _, bad := range []string{`{"units":8.5}`, `{"units":"8,5"}`, `{"units":true}`} {
		if err := json.Unmarshal([]byte(bad), &v); err == nil {
			t.Errorf("%s decoded", bad)
		}
	}
}

// Regression: oversized text is refused by its length alone, and the error never quotes it (errors
// reach problem answers, so a long query value would be reflected back whole).
func TestOversizedTextIsRefusedWithoutBeingQuoted(t *testing.T) {
	long := strings.Repeat("1", 10_000)
	if _, err := money.ParseDecimal(long); !errors.Is(err, money.ErrInvalidDecimal) || strings.Contains(err.Error(), long[:41]) {
		t.Errorf("ParseDecimal(10 000 digits): %v", err)
	}
	eur, _ := money.Lookup("EUR")
	if _, err := eur.ParseMajor(long); !errors.Is(err, money.ErrInvalidAmount) || strings.Contains(err.Error(), long[:27]) {
		t.Errorf("ParseMajor(10 000 digits): %v", err)
	}
	// The longest text each accepts still parses.
	if got, err := money.ParseDecimal("-" + strings.Repeat("0", 20) + "." + strings.Repeat("0", 17) + "1"); err != nil || got.String() != "-0.000000000000000001" {
		t.Errorf("40-byte decimal: %s, %v", got, err)
	}
	bhd, _ := money.Lookup("BHD")
	if got, err := bhd.ParseMajor("-" + strings.Repeat("0", 20) + ".001"); err != nil || got != -1 {
		t.Errorf("25-byte amount: %d, %v", got, err)
	}
}
