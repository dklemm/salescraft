package lead

import (
	"fmt"
	"slices"
	"strings"
)

// Action is a triage command that moves a lead's status.
type Action string

// The actions (docs/SPEC.md R-3.5.3).
const (
	ActionQualify    Action = "qualify"
	ActionDisqualify Action = "disqualify"
	ActionReopen     Action = "reopen"
	ActionConvert    Action = "convert"
)

// Actions are every action.
var Actions = []Action{ActionQualify, ActionDisqualify, ActionReopen, ActionConvert}

// transitions is the transition table: the statuses each action applies to, and the status it gives.
// A converted lead is final: no action applies to it.
var transitions = map[Action]struct {
	from []Status
	to   Status
}{
	ActionQualify:    {from: []Status{StatusNew}, to: StatusQualified},
	ActionDisqualify: {from: []Status{StatusNew, StatusQualified}, to: StatusDisqualified},
	ActionReopen:     {from: []Status{StatusDisqualified}, to: StatusNew},
	ActionConvert:    {from: []Status{StatusNew, StatusQualified}, to: StatusConverted},
}

// Transition is the status a lead of status from has after the action, or ErrStatusConflict (409
// lead_status_conflict, naming the current status) when the action does not apply to it. It is pure.
func Transition(from Status, a Action) (Status, error) {
	t, ok := transitions[a]
	if !ok {
		return "", fmt.Errorf("lead: no action %q", a) // a programming error: every command names a known action
	}
	if !slices.Contains(t.from, from) {
		names := make([]string, len(t.from))
		for i, s := range t.from {
			names[i] = string(s)
		}
		return "", ErrStatusConflict.WithDetail(fmt.Sprintf("the lead is %s; %s applies only to a lead that is %s",
			from, a, strings.Join(names, " or ")))
	}
	return t.to, nil
}
