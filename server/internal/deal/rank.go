package deal

import (
	"errors"
	"fmt"
	"strings"
)

// Rank keys order the open deals of a board column (docs/SPEC.md R-3.6.4): strings of the digits
// 0-9 and a-z, compared byte by byte (the database compares them with COLLATE "C"), never ending in
// 0, so there is always a key before any key. A deal dropped between two others gets a key between
// theirs, and nothing else in the column changes, until keys grow longer than MaxRankLen: then the
// column is given evenly spaced keys again (Spread).

// rankDigits are the digits of a key, in order.
const rankDigits = "0123456789abcdefghijklmnopqrstuvwxyz"

// MaxRankLen is the longest key kept; a longer one rebalances the column.
const MaxRankLen = 32

// ErrRankOrder is two keys that are not keys, or not in order (Between's a < b).
var ErrRankOrder = errors.New("deal: rank keys out of order")

// ValidRank reports whether k is a key: 1 to MaxRankLen digits, not ending in 0.
func ValidRank(k string) bool {
	return k != "" && len(k) <= MaxRankLen && validDigits(k)
}

func validDigits(k string) bool {
	for i := range len(k) {
		if strings.IndexByte(rankDigits, k[i]) < 0 {
			return false
		}
	}
	return k == "" || k[len(k)-1] != '0'
}

// Between is a key that sorts strictly between a and b: "" for a is before every key, "" for b after
// every key. a and b must be keys (of any length) with a < b; ErrRankOrder otherwise. The key is as
// short as the two allow; it may be longer than MaxRankLen, which the caller answers by rebalancing.
func Between(a, b string) (string, error) {
	if !validDigits(a) || !validDigits(b) || (a != "" && b != "" && a >= b) {
		return "", fmt.Errorf("%w: %q, %q", ErrRankOrder, a, b)
	}
	return midpoint(a, b), nil
}

// midpoint is a key between a and b (b "" is no bound above), neither ending in 0, a < b. It is the
// fractional-indexing midpoint (after David Greenspan's "Implementing Fractional Indexing") in base 36.
func midpoint(a, b string) string {
	if b != "" {
		// The common prefix, a padded with zeros: the key starts with it.
		n := 0
		for n < len(b) && digitAt(a, n) == b[n] {
			n++
		}
		if n > 0 {
			return b[:n] + midpoint(tail(a, n), b[n:])
		}
	}
	lo := 0
	if a != "" {
		lo = strings.IndexByte(rankDigits, a[0])
	}
	hi := len(rankDigits)
	if b != "" {
		hi = strings.IndexByte(rankDigits, b[0])
	}
	if hi-lo > 1 {
		return string(rankDigits[(lo+hi)/2])
	}
	// The first digits are consecutive: b's first digit alone is between when b goes on; otherwise
	// keep a's first digit and find a key after the rest of a.
	if len(b) > 1 {
		return b[:1]
	}
	return string(rankDigits[lo]) + midpoint(tail(a, 1), "")
}

// digitAt is a's digit at i, 0 past its end.
func digitAt(a string, i int) byte {
	if i < len(a) {
		return a[i]
	}
	return rankDigits[0]
}

// tail is a from i on ("" past its end).
func tail(a string, i int) string {
	if i >= len(a) {
		return ""
	}
	return a[i:]
}

// Spread is n keys in increasing order, evenly spaced, all as short as n allows: the keys a column of
// n deals is given when it is rebalanced.
func Spread(n int) []string {
	if n <= 0 {
		return nil
	}
	width, slots := 1, int64(len(rankDigits))
	for slots <= int64(n) {
		width++
		slots *= int64(len(rankDigits))
	}
	keys := make([]string, n)
	for i := range n {
		v := (int64(i) + 1) * slots / (int64(n) + 1) // 1 <= v < slots, increasing
		keys[i] = strings.TrimRight(fixedDigits(v, width), "0")
	}
	return keys
}

// fixedDigits is v in base 36, padded with zeros to width digits.
func fixedDigits(v int64, width int) string {
	b := make([]byte, width)
	for i := width - 1; i >= 0; i-- {
		b[i] = rankDigits[v%int64(len(rankDigits))]
		v /= int64(len(rankDigits))
	}
	return string(b)
}
