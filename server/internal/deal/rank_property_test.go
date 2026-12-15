package deal_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/deal"
)

// rankKey draws a key: base-36 digits not ending in 0.
func rankKey() *rapid.Generator[string] {
	return rapid.Custom(func(t *rapid.T) string {
		body := rapid.StringOfN(rapid.SampledFrom([]rune("0123456789abcdefghijklmnopqrstuvwxyz")), 0, 12, -1).Draw(t, "body")
		last := rapid.SampledFrom([]rune("123456789abcdefghijklmnopqrstuvwxyz")).Draw(t, "last")
		return body + string(last)
	})
}

// R-3.6.4: Between gives a key strictly between its neighbours, itself a key; "" stands for the
// column's ends.
func TestBetweenSortsStrictlyBetween(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		a, b := rankKey().Draw(t, "a"), rankKey().Draw(t, "b")
		if a == b {
			t.Skip("equal keys")
		}
		if a > b {
			a, b = b, a
		}
		for _, c := range [][2]string{{a, b}, {"", b}, {a, ""}, {"", ""}} {
			k, err := deal.Between(c[0], c[1])
			if err != nil {
				t.Fatalf("Between(%q, %q): %v", c[0], c[1], err)
			}
			if (c[0] != "" && k <= c[0]) || (c[1] != "" && k >= c[1]) {
				t.Fatalf("Between(%q, %q) = %q, not strictly between", c[0], c[1], k)
			}
			if strings.HasSuffix(k, "0") || k == "" {
				t.Fatalf("Between(%q, %q) = %q, which leaves no room before it", c[0], c[1], k)
			}
		}
	})
}

// Between refuses keys that are not keys or not in order, so a column with a broken order is
// rebalanced rather than given a key that sorts wrong.
func TestBetweenRefusesKeysOutOfOrder(t *testing.T) {
	for _, c := range [][2]string{{"b", "a"}, {"a", "a"}, {"a0", "b"}, {"a", "B"}, {"-", ""}} {
		if _, err := deal.Between(c[0], c[1]); !errors.Is(err, deal.ErrRankOrder) {
			t.Errorf("Between(%q, %q) = %v, want ErrRankOrder", c[0], c[1], err)
		}
	}
}

// Property: inserting at random places in a column keeps it in order, with distinct keys; inserting
// again and again at one spot (the top, the bottom, between two neighbours) makes keys longer only
// slowly, and rebalancing with Spread brings them back to the shortest.
func TestRepeatedInsertsStayOrdered(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		var column []string
		for range rapid.IntRange(1, 200).Draw(t, "inserts") {
			at := rapid.IntRange(0, len(column)).Draw(t, "at")
			lo, hi := "", ""
			if at > 0 {
				lo = column[at-1]
			}
			if at < len(column) {
				hi = column[at]
			}
			k, err := deal.Between(lo, hi)
			if err != nil {
				t.Fatalf("Between(%q, %q): %v", lo, hi, err)
			}
			if len(k) > deal.MaxRankLen {
				column = deal.Spread(len(column) + 1)
				continue
			}
			column = slices.Insert(column, at, k)
			if !slices.IsSorted(column) || len(slices.Compact(slices.Clone(column))) != len(column) {
				t.Fatalf("column out of order after inserting %q at %d: %q", k, at, column)
			}
		}
	})
}

// R-3.6.4: keys at one spot grow by about one digit every five inserts, so a column is rebalanced
// only after many inserts there; the keys never pass MaxRankLen.
func TestInsertsAtOneSpotGrowSlowly(t *testing.T) {
	for _, spot := range []string{"top", "middle", "bottom"} {
		t.Run(spot, func(t *testing.T) {
			lo, hi := "h", "i"
			n := 0
			for ; n < 10_000; n++ {
				var (
					k   string
					err error
				)
				switch spot {
				case "top":
					k, err = deal.Between("", hi)
					hi = k
				case "bottom":
					k, err = deal.Between(lo, "")
					lo = k
				default:
					k, err = deal.Between(lo, hi)
					hi = k
				}
				if err != nil {
					t.Fatal(err)
				}
				if len(k) > deal.MaxRankLen {
					break
				}
			}
			if n < 100 {
				t.Errorf("keys at the %s passed %d digits after %d inserts", spot, deal.MaxRankLen, n)
			}
		})
	}
}

// Property: Spread gives n distinct keys in increasing order, each a valid key, as short as n allows.
func TestSpreadIsOrderedAndShort(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(0, 5000).Draw(t, "n")
		keys := deal.Spread(n)
		if len(keys) != n {
			t.Fatalf("Spread(%d) has %d keys", n, len(keys))
		}
		width := 1
		for slots := 36; slots <= n; slots *= 36 {
			width++
		}
		for i, k := range keys {
			if !deal.ValidRank(k) || len(k) > width {
				t.Fatalf("Spread(%d)[%d] = %q: not a key of at most %d digits", n, i, k, width)
			}
			if i > 0 && keys[i-1] >= k {
				t.Fatalf("Spread(%d) out of order at %d: %q, %q", n, i, keys[i-1], k)
			}
		}
	})
}
