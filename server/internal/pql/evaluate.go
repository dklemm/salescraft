// Package pql is PQL rules (docs/SPEC.md R-3.10.8, R-3.10.9; D16): per product, "all of these
// conditions" over a person's signals of the product, each rule with the score a match gives the lead.
// Evaluate is pure: the rules, the signals and the time in, the matched rules and the score out. The
// commands pql_rule.create, pql_rule.update and pql_rule.delete evaluate the product's new and
// qualified leads again in their transaction, and ingest.record evaluates the lead an event went to
// (EvaluateLead). A match flags and scores the lead; it never changes its status
// (docs/assumptions/inbound.md#a10).
package pql

import (
	"encoding/json"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/money"
)

// Kind is the kind of a condition: the closed schema of docs/SPEC.md R-3.10.8.
type Kind string

// The condition kinds.
const (
	// KindEvent holds when the person has a signal of the type, ever.
	KindEvent Kind = "event"
	// KindPropertyAtLeast holds when one of the person's signals of the type has the property, a JSON
	// number, at least the value.
	KindPropertyAtLeast Kind = "property_at_least"
	// KindCountAtLeast holds when the person has at least count signals of the type that happened in the
	// last withinDays days (24-hour periods back from the time of the evaluation).
	KindCountAtLeast Kind = "count_at_least"
)

// PQLCondition is one condition of a rule. Which fields it has depends on its kind (ValidateConditions):
// every kind has a type; property_at_least a property and a value; count_at_least a count and
// withinDays.
type PQLCondition struct { //nolint:revive // stutters on purpose: the OpenAPI schema takes the type's name, which must say what it is and not clash with another package's
	Kind       Kind           `json:"kind" enum:"event,property_at_least,count_at_least" doc:"event: a signal of the type happened; property_at_least: a signal of the type has the property, a number, at least the value; count_at_least: at least count signals of the type in the last withinDays days"`
	Type       string         `json:"type" pattern:"^[a-z][a-z0-9_.]{0,63}$" doc:"The signal type: signup, activated, usage, trial_started, trial_ending, subscribed, cancelled or a custom type"`
	Property   string         `json:"property,omitempty" minLength:"1" maxLength:"100" doc:"property_at_least only: a top-level key of the signal's properties"`
	Value      *money.Decimal `json:"value,omitempty" doc:"property_at_least only: the least value the property has, an exact decimal (a property that is no JSON number never matches)"`
	Count      int            `json:"count,omitempty" minimum:"1" maximum:"1000" doc:"count_at_least only: the least number of signals"`
	WithinDays int            `json:"withinDays,omitempty" minimum:"1" maximum:"365" doc:"count_at_least only: the days (24-hour periods back from now) the signals are counted in"`
}

// Signal is a signal as Evaluate reads it: its type, when it happened and its properties (a JSON
// object; nil where no condition reads them).
type Signal struct {
	Type       string
	OccurredAt time.Time
	Properties json.RawMessage
}

// Result is what an evaluation says of a lead: the active rules all of whose conditions hold, by id,
// and the highest of their scores (nil when none matched).
type Result struct {
	RuleIDs []uuid.UUID
	Score   *int
}

// Matched reports whether a rule matched: the lead is a PQL.
func (r Result) Matched() bool { return len(r.RuleIDs) > 0 }

// Equal reports whether two results say the same: the same rules, whatever their order, and the same
// score.
func (r Result) Equal(o Result) bool {
	if (r.Score == nil) != (o.Score == nil) || (r.Score != nil && *r.Score != *o.Score) || len(r.RuleIDs) != len(o.RuleIDs) {
		return false
	}
	a, b := slices.Clone(r.RuleIDs), slices.Clone(o.RuleIDs)
	slices.SortFunc(a, compareIDs)
	slices.SortFunc(b, compareIDs)
	return slices.Equal(a, b)
}

func compareIDs(a, b uuid.UUID) int {
	for i := range a {
		if a[i] != b[i] {
			if a[i] < b[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

// day is the period withinDays counts in.
const day = 24 * time.Hour

// Evaluate applies the active rules in use (not deleted) to a person's signals at now: a rule matches when every one of its
// conditions holds. The matched rules' ids come sorted (UUIDv7: in the order they were created), and the
// score is the highest of theirs. It is pure: the same rules, signals and time give the same result.
func Evaluate(rules []PQLRule, signals []Signal, now time.Time) Result {
	props := make([]map[string]json.RawMessage, len(signals)) // decoded once, when a condition reads them
	decoded := make([]bool, len(signals))
	propsOf := func(i int) map[string]json.RawMessage {
		if !decoded[i] {
			decoded[i] = true
			_ = json.Unmarshal(signals[i].Properties, &props[i]) // not an object: no property matches
		}
		return props[i]
	}
	var res Result
	for i := range rules {
		r := &rules[i]
		if !r.Active || r.DeletedAt != nil || len(r.Conditions) == 0 {
			continue
		}
		if !all(r.Conditions, signals, now, propsOf) {
			continue
		}
		res.RuleIDs = append(res.RuleIDs, r.ID)
		if res.Score == nil || r.Score > *res.Score {
			s := r.Score
			res.Score = &s
		}
	}
	slices.SortFunc(res.RuleIDs, compareIDs)
	return res
}

func all(conds []PQLCondition, signals []Signal, now time.Time, propsOf func(int) map[string]json.RawMessage) bool {
	for i := range conds {
		if !holds(&conds[i], signals, now, propsOf) {
			return false
		}
	}
	return true
}

func holds(c *PQLCondition, signals []Signal, now time.Time, propsOf func(int) map[string]json.RawMessage) bool {
	switch c.Kind {
	case KindEvent:
		return slices.ContainsFunc(signals, func(s Signal) bool { return s.Type == c.Type })
	case KindPropertyAtLeast:
		if c.Value == nil {
			return false
		}
		for i := range signals {
			if signals[i].Type == c.Type && AtLeast(propsOf(i)[c.Property], *c.Value) {
				return true
			}
		}
		return false
	case KindCountAtLeast:
		from := now.Add(-time.Duration(c.WithinDays) * day)
		n := 0
		for i := range signals {
			// From the start of the window on, signals the product dated a little ahead of the server's
			// clock included: they happened within the window as far as anyone can tell.
			if signals[i].Type == c.Type && !signals[i].OccurredAt.Before(from) {
				n++
			}
		}
		return c.Count > 0 && n >= c.Count
	}
	return false
}

// Types is the signal types the rules' conditions name, and of them those a property condition reads:
// what an evaluation needs to read of the signals.
func Types(rules []PQLRule) (types, propertyTypes []string) {
	for i := range rules {
		for _, c := range rules[i].Conditions {
			if !slices.Contains(types, c.Type) {
				types = append(types, c.Type)
			}
			if c.Kind == KindPropertyAtLeast && !slices.Contains(propertyTypes, c.Type) {
				propertyTypes = append(propertyTypes, c.Type)
			}
		}
	}
	return types, propertyTypes
}
