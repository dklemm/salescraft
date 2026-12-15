package ingest

import (
	"encoding/json"
	"fmt"
	"math/big"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// numberWrittenOut is never below the length of the number written out as the database's numeric
// writes it (its value with max(0, fraction digits - exponent) digits after the point), and is
// exactly that when the integer part does not start with 0 (review finding server-store#1).
func TestNumberWrittenOutProperties(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		intPart := rapid.StringMatching(`0|[1-9][0-9]{0,6}`).Draw(t, "int")
		frac := rapid.StringMatching(`[0-9]{0,6}`).Draw(t, "frac")
		exp := rapid.IntRange(-60, 60).Draw(t, "exp")
		neg := rapid.Bool().Draw(t, "neg")
		literal := intPart
		if frac != "" {
			literal += "." + frac
		}
		if rapid.Bool().Draw(t, "withExp") {
			literal += rapid.SampledFrom([]string{"e", "E"}).Draw(t, "e") + fmt.Sprintf("%+d", exp)
		} else {
			exp = 0
		}
		if neg {
			literal = "-" + literal
		}
		r, ok := new(big.Rat).SetString(literal)
		if !ok {
			t.Fatalf("big.Rat does not read %s", literal)
		}
		want := len(r.FloatString(max(0, len(frac)-exp)))
		got, ok := numberWrittenOut(literal)
		switch {
		case !ok:
			t.Fatalf("numberWrittenOut(%s) refused", literal)
		case got < want:
			t.Fatalf("numberWrittenOut(%s) = %d, below the written-out %d", literal, got, want)
		case intPart != "0" && got != want:
			t.Fatalf("numberWrittenOut(%s) = %d, want %d", literal, got, want)
		}
	})
	for _, literal := range []string{"1e1048577", "1e-1048577", "1e99999999999999999999", "1ex"} {
		if _, ok := numberWrittenOut(literal); ok {
			t.Errorf("numberWrittenOut(%s) accepted an exponent beyond the bound", literal)
		}
	}
}

// storableEscapes refuses exactly the strings with a \u0000 escape or a surrogate escape that is not
// a high one followed by a low one, wherever in the object they are, and is not misled by escaped
// backslashes and quotes.
func TestStorableEscapesProperties(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		pieces := rapid.SliceOfN(rapid.SampledFrom([]string{
			`a`, `é`, `\\`, `\"`, `\n`, `A`, `\\u0000`, `😀`, `\u0000`, `\ud800`, `\udc00`, `\ud800A`,
		}), 0, 8).Draw(t, "pieces")
		bad := false
		for i := 0; i < len(pieces); i++ {
			if pieces[i] == `\ud800` && i+1 < len(pieces) && pieces[i+1] == `\udc00` {
				i++ // a high half then a low one: a pair
				continue
			}
			p := pieces[i]
			bad = bad || p == `\u0000` || p == `\ud800` || p == `\udc00` || p == `\ud800A`
		}
		str := strings.Join(pieces, "")
		inKey := rapid.Bool().Draw(t, "inKey")
		raw := `{"k":"` + str + `"}`
		if inKey {
			raw = `{"` + str + `":1}`
		}
		if !json.Valid([]byte(raw)) {
			t.Fatalf("%s is not JSON", raw)
		}
		if got := storableEscapes([]byte(raw)); got == bad {
			t.Fatalf("storableEscapes(%s) = %v", raw, got)
		}
	})
}

// writtenOutSize is the compact size with numbers written out: exactly the compact encoding of the
// object without exponents, and the number literals counted written out. Regression (review finding
// delta1#1): a separator was counted after every '{' and '[', so the size was one byte high per
// non-empty container.
func TestWrittenOutSize(t *testing.T) {
	for raw, want := range map[string]int{
		`{"a":1}`:                       len(`{"a":1}`),
		`{"a":[1e10, true, null]}`:      len(`{"a":[10000000000,true,null]}`),
		`{"a":"x\ny","b":{"c":"\""}}`:   len(`{"a":"x\ny","b":{"c":"\""}}`),
		`{"a":"\u0001"}`:                len(`{"a":"\u0001"}`),
		`{"a":{},"b":[],"c":[[],{}]}`:   len(`{"a":{},"b":[],"c":[[],{}]}`),
		`{ "a" : [ 1 , { "b" : 2 } ] }`: len(`{"a":[1,{"b":2}]}`),
	} {
		got, ok := writtenOutSize([]byte(raw))
		if !ok || got != want {
			t.Errorf("writtenOutSize(%s) = %d, %v; want %d", raw, got, ok, want)
		}
	}
	if _, ok := writtenOutSize([]byte(`{"a":`)); ok {
		t.Error("writtenOutSize read a cut-off object")
	}
}

// Compact properties without exponents are counted at exactly their size, so properties of exactly
// MaxPropertiesBytes are accepted and one byte more is refused (review finding delta1#1).
func TestWrittenOutSizeIsCompactSize(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		value := compactValue(t, 0)
		raw := "{" + `"k":` + value + "}"
		if got, ok := writtenOutSize([]byte(raw)); !ok || got != len(raw) {
			t.Fatalf("writtenOutSize(%s) = %d, %v; want %d", raw, got, ok, len(raw))
		}
	})
	fill := func(n int) []byte {
		prefix, suffix := `{"a":"`, `"}`
		return []byte(prefix + strings.Repeat("x", n-len(prefix)-len(suffix)) + suffix)
	}
	if problem := propertiesProblem(fill(MaxPropertiesBytes)); problem != "" {
		t.Errorf("properties of exactly %d bytes refused: must be %s", MaxPropertiesBytes, problem)
	}
	if propertiesProblem(fill(MaxPropertiesBytes+1)) == "" {
		t.Errorf("properties of %d bytes accepted", MaxPropertiesBytes+1)
	}
}

// compactValue draws a compact JSON value without exponents, written as jsonb writes it.
func compactValue(t *rapid.T, depth int) string {
	kinds := []string{"string", "int", "decimal", "bool", "null"}
	if depth < 3 {
		kinds = append(kinds, "container")
	}
	switch rapid.SampledFrom(kinds).Draw(t, "kind") {
	case "string":
		return `"` + rapid.StringMatching(`([a-z ]|\\n|\\"|\\u0001){0,5}`).Draw(t, "s") + `"`
	case "int":
		return rapid.StringMatching(`-?(0|[1-9][0-9]{0,8})`).Draw(t, "int")
	case "decimal":
		return rapid.StringMatching(`-?[1-9][0-9]{0,3}\.[0-9]{1,4}`).Draw(t, "dec")
	case "bool":
		return rapid.SampledFrom([]string{"true", "false"}).Draw(t, "bool")
	case "null":
		return "null"
	}
	parts := make([]string, rapid.IntRange(0, 3).Draw(t, "n"))
	for i := range parts {
		parts[i] = compactValue(t, depth+1)
	}
	if !rapid.Bool().Draw(t, "object") {
		return "[" + strings.Join(parts, ",") + "]"
	}
	for i := range parts {
		parts[i] = fmt.Sprintf(`"k%d":%s`, i, parts[i])
	}
	return "{" + strings.Join(parts, ",") + "}"
}
