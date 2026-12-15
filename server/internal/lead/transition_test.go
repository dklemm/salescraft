package lead_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/lead"
)

// The transition table (docs/SPEC.md R-3.5.3), whole: qualify takes new to qualified; disqualify new or
// qualified to disqualified; reopen disqualified to new; convert new or qualified to converted. Every
// other pair is 409 lead_status_conflict, naming the current status.
func TestTransitionTable(t *testing.T) {
	want := map[lead.Action]map[lead.Status]lead.Status{
		lead.ActionQualify:    {lead.StatusNew: lead.StatusQualified},
		lead.ActionDisqualify: {lead.StatusNew: lead.StatusDisqualified, lead.StatusQualified: lead.StatusDisqualified},
		lead.ActionReopen:     {lead.StatusDisqualified: lead.StatusNew},
		lead.ActionConvert:    {lead.StatusNew: lead.StatusConverted, lead.StatusQualified: lead.StatusConverted},
	}
	for _, a := range lead.Actions {
		for _, from := range lead.Statuses {
			to, err := lead.Transition(from, a)
			w, ok := want[a][from]
			switch {
			case ok && (err != nil || to != w):
				t.Errorf("%s from %s = %s, %v; want %s", a, from, to, err, w)
			case !ok && !errors.Is(err, lead.ErrStatusConflict):
				t.Errorf("%s from %s = %s, %v; want lead_status_conflict", a, from, to, err)
			case !ok && !strings.Contains(err.Error(), "the lead is "+string(from)):
				t.Errorf("%s from %s: %v does not name the current status", a, from, err)
			}
		}
	}
	if _, err := lead.Transition(lead.StatusNew, "promote"); err == nil || errors.Is(err, lead.ErrStatusConflict) {
		t.Errorf("an unknown action: %v, want a programming error", err)
	}
}

// Any sequence of actions keeps a lead's status one of the four, applies exactly the actions the
// table allows (the others leave the status as it was), never leaves converted, and only reaches
// disqualified by disqualify and converted by convert.
func TestTransitionSequences(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		status := lead.StatusNew
		for _, a := range rapid.SliceOfN(rapid.SampledFrom(lead.Actions), 0, 30).Draw(t, "actions") {
			to, err := lead.Transition(status, a)
			if err != nil {
				if !errors.Is(err, lead.ErrStatusConflict) {
					t.Fatalf("%s from %s: %v", a, status, err)
				}
				continue
			}
			switch {
			case !to.Valid():
				t.Fatalf("%s from %s gives %q", a, status, to)
			case status == lead.StatusConverted:
				t.Fatalf("%s moved a converted lead to %s", a, to)
			case to == lead.StatusDisqualified && a != lead.ActionDisqualify, to == lead.StatusConverted && a != lead.ActionConvert:
				t.Fatalf("%s from %s gives %s", a, status, to)
			case to == status:
				t.Fatalf("%s from %s changes nothing but succeeds", a, status)
			}
			status = to
		}
		if !slices.Contains(lead.Statuses, status) {
			t.Fatalf("ends %q", status)
		}
	})
}
