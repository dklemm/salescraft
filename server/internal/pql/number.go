package pql

import (
	"bytes"
	"strconv"
	"strings"

	"github.com/chaordic-io/crm/server/internal/money"
)

// AtLeast reports whether raw, a JSON value from a signal's properties, is a number at least
// threshold. The comparison is exact on the decimal digits, never through a float: 3 seats is at
// least "3", 2.9999999999999999 is not, whatever a float would round it to. Anything that is no JSON
// number (a string "5", true, null, an object, nothing) is never at least anything.
func AtLeast(raw []byte, threshold money.Decimal) bool {
	v, ok := parseNumber(bytes.TrimSpace(raw))
	if !ok {
		return false
	}
	t, _ := parseNumber([]byte(threshold.String())) // a Decimal's text is always a number
	return compare(v, t) >= 0
}

// number is a decimal as sign × 0.digits × 10^point, digits without leading or trailing zeros; zero is
// the number without digits.
type number struct {
	neg    bool
	digits string
	point  int64
}

// maxExponent clamps an exponent: a number beyond it is so far from any threshold (at most 18
// digits) that clamping keeps its order, and the arithmetic below cannot overflow.
const maxExponent = 1 << 40

// parseNumber reads a JSON number (RFC 8259 §6): an optional minus, an integer part without leading
// zeros, an optional fraction and an optional exponent. Anything else is not one.
func parseNumber(s []byte) (number, bool) {
	var n number
	i := 0
	if i < len(s) && s[i] == '-' {
		n.neg = true
		i++
	}
	start := i
	for i < len(s) && isDigit(s[i]) {
		i++
	}
	intPart := string(s[start:i])
	if intPart == "" || (len(intPart) > 1 && intPart[0] == '0') {
		return number{}, false
	}
	frac := ""
	if i < len(s) && s[i] == '.' {
		i++
		fs := i
		for i < len(s) && isDigit(s[i]) {
			i++
		}
		if i == fs {
			return number{}, false
		}
		frac = string(s[fs:i])
	}
	var exp int64
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		neg := false
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			neg = s[i] == '-'
			i++
		}
		es := i
		for i < len(s) && isDigit(s[i]) {
			i++
		}
		if i == es {
			return number{}, false
		}
		exp = clampedExponent(string(s[es:i]))
		if neg {
			exp = -exp
		}
	}
	if i != len(s) {
		return number{}, false
	}
	all := intPart + frac
	lead := len(all) - len(strings.TrimLeft(all, "0"))
	digits := strings.TrimRight(all[lead:], "0")
	if digits == "" {
		return number{}, true // zero, whatever its sign
	}
	n.digits = digits
	n.point = int64(len(intPart)-lead) + exp
	return n, true
}

func clampedExponent(digits string) int64 {
	digits = strings.TrimLeft(digits, "0")
	if len(digits) > 13 {
		return maxExponent
	}
	e, err := strconv.ParseInt("0"+digits, 10, 64)
	if err != nil || e > maxExponent {
		return maxExponent
	}
	return e
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// compare is -1, 0 or 1 as a is less than, equal to or greater than b.
func compare(a, b number) int {
	sa, sb := sign(a), sign(b)
	if sa != sb {
		if sa < sb {
			return -1
		}
		return 1
	}
	if sa == 0 {
		return 0
	}
	m := compareMagnitude(a, b)
	if sa < 0 {
		return -m
	}
	return m
}

func sign(n number) int {
	switch {
	case n.digits == "":
		return 0
	case n.neg:
		return -1
	}
	return 1
}

// compareMagnitude compares two non-zero numbers by size: the one with the higher point is larger;
// at the same point, their digits decide (a prefix is smaller: no trailing zeros).
func compareMagnitude(a, b number) int {
	switch {
	case a.point != b.point:
		if a.point < b.point {
			return -1
		}
		return 1
	case a.digits == b.digits:
		return 0
	case a.digits < b.digits:
		return -1
	}
	return 1
}
