package proposal_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/proposal"
)

// jsonValue draws a JSON value of strings (some long, some not UTF-8 safe), numbers, booleans, null,
// arrays (some long) and objects, a few levels deep.
func jsonValue(depth int) *rapid.Generator[any] {
	leaves := []*rapid.Generator[any]{
		rapid.Just[any](nil),
		rapid.Map(rapid.Bool(), func(b bool) any { return b }),
		rapid.Map(rapid.Int(), func(i int) any { return i }),
		rapid.Map(rapid.StringN(0, 400, -1), func(s string) any { return s }),
		rapid.Map(rapid.IntRange(0, 600), func(n int) any { return strings.Repeat("é", n) }),
	}
	if depth == 0 {
		return rapid.OneOf(leaves...)
	}
	inner := jsonValue(depth - 1)
	return rapid.OneOf(append(leaves,
		rapid.Map(rapid.SliceOfN(inner, 0, 40), func(xs []any) any { return xs }),
		rapid.Map(rapid.MapOfN(rapid.StringN(1, 10, -1), inner, 0, 5), func(m map[string]any) any { return m }),
	)...)
}

// within reports whether every string of the decoded value has at most SummaryMaxString characters and
// every array at most SummaryMaxItems items.
func within(v any) bool {
	switch x := v.(type) {
	case string:
		return utf8.RuneCountInString(x) <= proposal.SummaryMaxString
	case []any:
		if len(x) > proposal.SummaryMaxItems {
			return false
		}
		for _, item := range x {
			if !within(item) {
				return false
			}
		}
	case map[string]any:
		for _, item := range x {
			if !within(item) {
				return false
			}
		}
	}
	return true
}

func decode(t *rapid.T, raw []byte) any {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("the summary %q is no JSON: %v", raw, err)
	}
	return v
}

// A summary is JSON within the limits; summarising it again changes nothing; an input within the
// limits is its own summary.
func TestSummaryProperties(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		in, err := json.Marshal(jsonValue(3).Draw(t, "input"))
		if err != nil {
			t.Fatal(err)
		}
		summary := proposal.Summarize(in)
		got := decode(t, summary)
		if !within(got) {
			t.Fatalf("the summary %s breaks the limits", summary)
		}
		if again := proposal.Summarize(summary); !reflect.DeepEqual(decode(t, again), got) {
			t.Fatalf("summarising %s again gave %s", summary, again)
		}
		if original := decode(t, in); within(original) && !reflect.DeepEqual(got, original) {
			t.Fatalf("an input within the limits %s became %s", in, summary)
		}
	})
}

// Whatever the bytes (a corrupt input), the summary is JSON and nothing panics.
func FuzzSummarize(f *testing.F) {
	for _, seed := range []string{`{"text":"hi"}`, `[1,2,3]`, `"x"`, ``, `{`, `null`, "\xff", `{"fileName":"a.csv","content":"AAAA"}`} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, in []byte) {
		if out := proposal.Summarize(in); !json.Valid(out) {
			t.Fatalf("the summary of %q is %q, no JSON", in, out)
		}
	})
}
