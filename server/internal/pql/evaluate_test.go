package pql_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/money"
	"github.com/chaordic-io/crm/server/internal/pql"
)

var now = time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

func decimal(s string) *money.Decimal {
	d := money.MustDecimal(s)
	return &d
}

func event(typ string) pql.PQLCondition { return pql.PQLCondition{Kind: pql.KindEvent, Type: typ} }

func atLeast(typ, property, value string) pql.PQLCondition {
	return pql.PQLCondition{Kind: pql.KindPropertyAtLeast, Type: typ, Property: property, Value: decimal(value)}
}

func countAtLeast(typ string, count, days int) pql.PQLCondition {
	return pql.PQLCondition{Kind: pql.KindCountAtLeast, Type: typ, Count: count, WithinDays: days}
}

func rule(score int, conds ...pql.PQLCondition) pql.PQLRule {
	return pql.PQLRule{ID: uuid.Must(uuid.NewV7()), Score: score, Active: true, Conditions: conds}
}

func signal(typ string, at time.Time, props string) pql.Signal {
	var raw json.RawMessage
	if props != "" {
		raw = json.RawMessage(props)
	}
	return pql.Signal{Type: typ, OccurredAt: at, Properties: raw}
}

// The example of D16, "activated and at least 3 seats": the conditions of a rule all hold, or it does
// not match; a match scores the lead with the rule's score.
func TestEvaluateActivatedAndSeats(t *testing.T) {
	r := rule(70, event("activated"), atLeast("usage", "seats", "3"))
	for name, c := range map[string]struct {
		signals []pql.Signal
		match   bool
	}{
		"both":                 {[]pql.Signal{signal("activated", now, ""), signal("usage", now, `{"seats":3}`)}, true},
		"more seats":           {[]pql.Signal{signal("activated", now, ""), signal("usage", now, `{"seats":12.5}`)}, true},
		"seats on another":     {[]pql.Signal{signal("activated", now, `{"seats":5}`), signal("usage", now, `{"seats":2}`)}, false},
		"not activated":        {[]pql.Signal{signal("usage", now, `{"seats":5}`)}, false},
		"too few seats":        {[]pql.Signal{signal("activated", now, ""), signal("usage", now, `{"seats":2.9999999999999999}`)}, false},
		"seats as text":        {[]pql.Signal{signal("activated", now, ""), signal("usage", now, `{"seats":"5"}`)}, false},
		"nested seats":         {[]pql.Signal{signal("activated", now, ""), signal("usage", now, `{"plan":{"seats":5}}`)}, false},
		"one earlier usage ok": {[]pql.Signal{signal("usage", now.AddDate(-1, 0, 0), `{"seats":4}`), signal("usage", now, `{"seats":1}`), signal("activated", now, "")}, true},
		"no signals":           {nil, false},
	} {
		res := pql.Evaluate([]pql.PQLRule{r}, c.signals, now)
		if res.Matched() != c.match {
			t.Errorf("%s: matched %v, want %v", name, res.Matched(), c.match)
		}
		if c.match && (len(res.RuleIDs) != 1 || res.RuleIDs[0] != r.ID || res.Score == nil || *res.Score != 70) {
			t.Errorf("%s: %+v", name, res)
		}
		if !c.match && (res.Score != nil || len(res.RuleIDs) != 0) {
			t.Errorf("%s: no match, yet %+v", name, res)
		}
	}
}

// count_at_least counts the signals of the type from withinDays 24-hour periods before now on: one
// exactly at the start of the window counts, one a nanosecond earlier does not; one the product dated
// a little ahead of the server's clock counts.
func TestEvaluateCountWindowBoundaries(t *testing.T) {
	r := rule(50, countAtLeast("usage", 2, 7))
	start := now.Add(-7 * 24 * time.Hour)
	for name, c := range map[string]struct {
		signals []pql.Signal
		match   bool
	}{
		"at the start":     {[]pql.Signal{signal("usage", start, ""), signal("usage", now, "")}, true},
		"just before":      {[]pql.Signal{signal("usage", start.Add(-time.Nanosecond), ""), signal("usage", now, "")}, false},
		"ahead of now":     {[]pql.Signal{signal("usage", now.Add(time.Minute), ""), signal("usage", now, "")}, true},
		"one only":         {[]pql.Signal{signal("usage", now, "")}, false},
		"other type":       {[]pql.Signal{signal("usage", now, ""), signal("signup", now, "")}, false},
		"three, two in it": {[]pql.Signal{signal("usage", start.Add(-time.Hour), ""), signal("usage", start.Add(time.Hour), ""), signal("usage", now, "")}, true},
	} {
		if got := pql.Evaluate([]pql.PQLRule{r}, c.signals, now).Matched(); got != c.match {
			t.Errorf("%s: matched %v, want %v", name, got, c.match)
		}
	}
}

// Inactive and deleted rules never match; a rule with no conditions (which validation refuses) does
// not match everything.
func TestEvaluateSkipsInactiveAndDeletedRules(t *testing.T) {
	signals := []pql.Signal{signal("signup", now, "")}
	inactive := rule(10, event("signup"))
	inactive.Active = false
	deleted := rule(20, event("signup"))
	deleted.DeletedAt = &now
	empty := rule(30)
	if res := pql.Evaluate([]pql.PQLRule{inactive, deleted, empty}, signals, now); res.Matched() {
		t.Errorf("matched %+v", res)
	}
}

// Result.Equal compares the rules as a set, and the score.
func TestResultEqual(t *testing.T) {
	a, b := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	s1, s2 := 10, 20
	for _, c := range []struct {
		x, y  pql.Result
		equal bool
	}{
		{pql.Result{}, pql.Result{RuleIDs: []uuid.UUID{}}, true},
		{pql.Result{RuleIDs: []uuid.UUID{a, b}, Score: &s1}, pql.Result{RuleIDs: []uuid.UUID{b, a}, Score: &s1}, true},
		{pql.Result{RuleIDs: []uuid.UUID{a}, Score: &s1}, pql.Result{RuleIDs: []uuid.UUID{a}, Score: &s2}, false},
		{pql.Result{RuleIDs: []uuid.UUID{a}, Score: &s1}, pql.Result{RuleIDs: []uuid.UUID{b}, Score: &s1}, false},
		{pql.Result{RuleIDs: []uuid.UUID{a}, Score: &s1}, pql.Result{}, false},
	} {
		if c.x.Equal(c.y) != c.equal || c.y.Equal(c.x) != c.equal {
			t.Errorf("%+v = %+v: want %v", c.x, c.y, c.equal)
		}
	}
	stored := pql.ResultOf([]uuid.UUID{a}, ptr(int16(10)))
	if !stored.Equal(pql.Result{RuleIDs: []uuid.UUID{a}, Score: &s1}) || pql.ResultOf(nil, nil).Matched() {
		t.Errorf("ResultOf: %+v", stored)
	}
}

func ptr[T any](v T) *T { return &v }

// Generators for the properties below: a few types, properties and values, so conditions and signals
// meet often.
var (
	genType     = rapid.SampledFrom([]string{"signup", "activated", "usage", "custom.event"})
	genProperty = rapid.SampledFrom([]string{"seats", "projects"})
)

func genCondition(withCounts bool) *rapid.Generator[pql.PQLCondition] {
	kinds := []pql.Kind{pql.KindEvent, pql.KindPropertyAtLeast}
	if withCounts {
		kinds = append(kinds, pql.KindCountAtLeast)
	}
	return rapid.Custom(func(t *rapid.T) pql.PQLCondition {
		switch rapid.SampledFrom(kinds).Draw(t, "kind") {
		case pql.KindPropertyAtLeast:
			return atLeast(genType.Draw(t, "type"), genProperty.Draw(t, "property"), strconv.Itoa(rapid.IntRange(-2, 6).Draw(t, "value")))
		case pql.KindCountAtLeast:
			return countAtLeast(genType.Draw(t, "type"), rapid.IntRange(1, 4).Draw(t, "count"), rapid.IntRange(1, 30).Draw(t, "days"))
		default:
			return event(genType.Draw(t, "type"))
		}
	})
}

func genRules(withCounts bool) *rapid.Generator[[]pql.PQLRule] {
	return rapid.SliceOfN(rapid.Custom(func(t *rapid.T) pql.PQLRule {
		r := rule(rapid.IntRange(1, 100).Draw(t, "score"), rapid.SliceOfN(genCondition(withCounts), 1, 3).Draw(t, "conditions")...)
		r.Active = rapid.Float64().Draw(t, "active") < 0.85
		return r
	}), 0, 5)
}

var genSignal = rapid.Custom(func(t *rapid.T) pql.Signal {
	props := ""
	if rapid.Bool().Draw(t, "has props") {
		props = fmt.Sprintf(`{%q:%d}`, genProperty.Draw(t, "property"), rapid.IntRange(-3, 8).Draw(t, "value"))
	}
	return signal(genType.Draw(t, "type"), now.Add(-time.Duration(rapid.IntRange(0, 40*24).Draw(t, "hours ago"))*time.Hour), props)
})

// The score is the highest score of the matched rules; the matched rules are active ones, sorted, each
// once; no match is no score; and the result is the same however the signals are ordered.
func TestEvaluateProperties(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		rules := genRules(true).Draw(t, "rules")
		signals := rapid.SliceOf(genSignal).Draw(t, "signals")
		res := pql.Evaluate(rules, signals, now)
		if (res.Score == nil) != (len(res.RuleIDs) == 0) {
			t.Fatalf("score %v with rules %v", res.Score, res.RuleIDs)
		}
		if !slices.IsSortedFunc(res.RuleIDs, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) }) {
			t.Fatalf("rules not sorted: %v", res.RuleIDs)
		}
		best := 0
		for _, id := range res.RuleIDs {
			i := slices.IndexFunc(rules, func(r pql.PQLRule) bool { return r.ID == id })
			if i < 0 || !rules[i].Active {
				t.Fatalf("matched %s, not an active rule", id)
			}
			best = max(best, rules[i].Score)
		}
		if res.Score != nil && *res.Score != best {
			t.Fatalf("score %d, want the highest %d", *res.Score, best)
		}
		shuffled := slices.Clone(signals)
		slices.Reverse(shuffled)
		if !pql.Evaluate(rules, shuffled, now).Equal(res) {
			t.Fatal("the order of the signals changed the result")
		}
	})
}

// event and property_at_least conditions only gain matches as signals arrive (docs/proposals/inbound.md
// §5): a rule that matched still matches with more signals. count_at_least is monotone in the
// signals too, at the same time.
func TestEvaluateIsMonotoneInSignals(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		rules := genRules(rapid.Bool().Draw(t, "with counts")).Draw(t, "rules")
		before := rapid.SliceOf(genSignal).Draw(t, "signals")
		after := append(slices.Clone(before), rapid.SliceOf(genSignal).Draw(t, "more")...)
		was, is := pql.Evaluate(rules, before, now), pql.Evaluate(rules, after, now)
		for _, id := range was.RuleIDs {
			if !slices.Contains(is.RuleIDs, id) {
				t.Fatalf("rule %s matched %d signals but not %d", id, len(before), len(after))
			}
		}
		if was.Score != nil && (is.Score == nil || *is.Score < *was.Score) {
			t.Fatalf("score went from %v to %v", *was.Score, is.Score)
		}
	})
}

// A wider window, or a lower count, keeps a count_at_least match; time passing never adds one (every
// signal here happened by now).
func TestEvaluateCountIsMonotoneInItsBounds(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		signals := rapid.SliceOf(genSignal).Draw(t, "signals")
		typ := genType.Draw(t, "type")
		count, days := rapid.IntRange(1, 5).Draw(t, "count"), rapid.IntRange(1, 30).Draw(t, "days")
		matches := func(c, d int, at time.Time) bool {
			return pql.Evaluate([]pql.PQLRule{rule(1, countAtLeast(typ, c, d))}, signals, at).Matched()
		}
		later := now.Add(time.Duration(rapid.IntRange(1, 1000).Draw(t, "hours later")) * time.Hour)
		if matches(count, days, later) && !matches(count, days, now) {
			t.Fatal("time passing added a match")
		}
		if !matches(count, days, now) {
			return
		}
		if !matches(count, days+rapid.IntRange(1, 30).Draw(t, "wider"), now) || (count > 1 && !matches(count-1, days, now)) {
			t.Fatal("a wider window or a lower count lost the match")
		}
	})
}

// AtLeast agrees with exact rational arithmetic (math/big) on every JSON number, exponents included,
// and never takes anything but a JSON number.
func TestAtLeastIsExact(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		lit := genNumber.Draw(t, "number")
		threshold := money.MustDecimal(genDecimal.Draw(t, "threshold"))
		v, ok := new(big.Rat).SetString(lit)
		if !ok {
			t.Fatalf("big.Rat cannot read %q", lit)
		}
		th, _ := new(big.Rat).SetString(threshold.String())
		if got, want := pql.AtLeast([]byte(lit), threshold), v.Cmp(th) >= 0; got != want {
			t.Fatalf("AtLeast(%s, %s) = %v, want %v", lit, threshold, got, want)
		}
		if pql.AtLeast([]byte(strconv.Quote(lit)), threshold) {
			t.Fatalf("the string %q counted as a number", lit)
		}
	})
	if !pql.AtLeast([]byte("\t7\n"), money.MustDecimal("7")) {
		t.Error("a number with white space around it is a number")
	}
	for _, raw := range []string{"", "null", "true", "[3]", `{"n":3}`, "03", "3.", ".5", "+3", "1e", "--1", "3 4", "0x10", "Infinity", "NaN"} {
		if pql.AtLeast([]byte(raw), money.MustDecimal("-1000")) {
			t.Errorf("%q counted as a number", raw)
		}
	}
	for raw, want := range map[string]bool{"1e100000000000000000000": true, "-1e100000000000000000000": false, "1e-100000000000000000000": true, "-0": true} {
		if got := pql.AtLeast([]byte(raw), money.MustDecimal("0")); got != want {
			t.Errorf("AtLeast(%q, 0) = %v, want %v", raw, got, want)
		}
	}
}

// genNumber is a JSON number: sign, integer part, fraction and exponent, near the thresholds often.
var genNumber = rapid.Custom(func(t *rapid.T) string {
	var b strings.Builder
	if rapid.Bool().Draw(t, "neg") {
		b.WriteByte('-')
	}
	intPart := rapid.StringMatching(`0|[1-9][0-9]{0,20}`).Draw(t, "int")
	b.WriteString(intPart)
	if rapid.Bool().Draw(t, "frac") {
		b.WriteString("." + rapid.StringMatching(`[0-9]{1,20}`).Draw(t, "digits"))
	}
	if rapid.Bool().Draw(t, "exp") {
		b.WriteString(rapid.SampledFrom([]string{"e", "E", "e+", "e-", "E-"}).Draw(t, "e") + strconv.Itoa(rapid.IntRange(0, 30).Draw(t, "exponent")))
	}
	return b.String()
})

// genDecimal is a threshold as money.Decimal writes them.
var genDecimal = rapid.Custom(func(t *rapid.T) string {
	s := strconv.FormatInt(rapid.Int64Range(-1_000_000_000_000, 1_000_000_000_000).Draw(t, "coef"), 10)
	if scale := rapid.IntRange(0, 6).Draw(t, "scale"); scale > 0 {
		neg := strings.HasPrefix(s, "-")
		s = strings.TrimPrefix(s, "-")
		for len(s) <= scale {
			s = "0" + s
		}
		s = s[:len(s)-scale] + "." + s[len(s)-scale:]
		if neg {
			s = "-" + s
		}
	}
	return s
})

// AtLeast never panics, whatever the bytes, and agrees with math/big where both read a number with a
// small exponent.
func FuzzAtLeast(f *testing.F) {
	for _, s := range []string{"3", "-0.5", "1e3", "1E-2", "12345678901234567890.123", "", "x", "1e99999999999999999999"} {
		f.Add([]byte(s), int64(3), 0)
	}
	f.Fuzz(func(t *testing.T, raw []byte, coef int64, scale int) {
		th, err := money.NewDecimal(coef, ((scale%7)+7)%7)
		if err != nil {
			t.Skip()
		}
		got := pql.AtLeast(raw, th)
		s := strings.TrimSpace(string(raw))
		if len(s) > 200 || strings.ContainsAny(s, "eE") || !json.Valid([]byte(s)) {
			return
		}
		v, ok := new(big.Rat).SetString(s)
		if !ok || strings.HasPrefix(s, "+") || strings.HasPrefix(s, ".") {
			return
		}
		want, _ := new(big.Rat).SetString(th.String())
		if v.Cmp(want) >= 0 != got {
			t.Fatalf("AtLeast(%q, %s) = %v", s, th, got)
		}
	})
}

// ValidateConditions holds rules to the closed schema: 1 to 10 conditions, each of a known kind, with
// a signal type and exactly its kind's fields; the problem names the condition.
func TestValidateConditions(t *testing.T) {
	tooMany := make([]pql.PQLCondition, 11)
	for i := range tooMany {
		tooMany[i] = event("signup")
	}
	good := [][]pql.PQLCondition{
		{event("signup")},
		{event("custom.thing_1"), atLeast("usage", "seats", "3"), countAtLeast("usage", 3, 7)},
		{atLeast("usage", "mrr", "-12.5")},
		tooMany[:10],
	}
	for _, conds := range good {
		if err := pql.ValidateConditions(conds); err != nil {
			t.Errorf("%+v: %v", conds, err)
		}
	}
	withValue := event("signup")
	withValue.Value = decimal("1")
	countWithProperty := countAtLeast("usage", 3, 7)
	countWithProperty.Property = "seats"
	propertyWithCount := atLeast("usage", "seats", "3")
	propertyWithCount.Count = 2
	noValue := atLeast("usage", "seats", "3")
	noValue.Value = nil
	bad := map[string][]pql.PQLCondition{
		"none":                {},
		"eleven":              tooMany,
		"unknown kind":        {{Kind: "sometimes", Type: "signup"}},
		"bad type":            {event("Signup")},
		"long type":           {event("a" + strings.Repeat("b", 64))},
		"event with value":    {withValue},
		"no property":         {atLeast("usage", "", "3")},
		"long property":       {atLeast("usage", strings.Repeat("p", 101), "3")},
		"control in property": {atLeast("usage", "se\nats", "3")},
		"no value":            {noValue},
		"property with count": {propertyWithCount},
		"count with property": {countWithProperty},
		"count 0":             {countAtLeast("usage", 0, 7)},
		"count 1001":          {countAtLeast("usage", 1001, 7)},
		"days 0":              {countAtLeast("usage", 1, 0)},
		"days 366":            {countAtLeast("usage", 1, 366)},
	}
	for name, conds := range bad {
		err := pql.ValidateConditions(conds)
		var ce *command.Error
		if !errors.As(err, &ce) || ce.Code != command.CodeInvalidInput {
			t.Errorf("%s: %v, want invalid_input", name, err)
		}
	}
	err := pql.ValidateConditions([]pql.PQLCondition{event("signup"), event("BAD")})
	if err == nil || !strings.Contains(err.Error(), "conditions[1]") {
		t.Errorf("the problem names the condition: %v", err)
	}
}

// Types is what an evaluation reads: each type a condition names once, and those a property
// condition reads.
func TestTypes(t *testing.T) {
	types, props := pql.Types([]pql.PQLRule{
		rule(1, event("signup"), atLeast("usage", "seats", "1")),
		rule(2, countAtLeast("usage", 2, 3), event("activated")),
	})
	if !slices.Equal(types, []string{"signup", "usage", "activated"}) || !slices.Equal(props, []string{"usage"}) {
		t.Errorf("types %v, property types %v", types, props)
	}
}
