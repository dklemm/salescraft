package capture_test

import (
	"testing"

	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/capture"
	"github.com/chaordic-io/crm/server/internal/contact"
)

// rank is the order of how much a basis allows, as docs/SPEC.md R-3.9.4 gives it: cold < inbound <
// referral, consent, existing_customer (alike).
func rank(b contact.Basis) int {
	switch b {
	case contact.BasisCold:
		return 0
	case contact.BasisInbound:
		return 1
	case contact.BasisReferral, contact.BasisConsent, contact.BasisExistingCustomer:
		return 2
	}
	panic("unknown basis " + string(b))
}

func standing(t *rapid.T) capture.Standing {
	return capture.Standing{
		Exists: rapid.Bool().Draw(t, "exists"),
		Basis:  rapid.SampledFrom(contact.Bases).Draw(t, "basis"),
		Status: rapid.SampledFrom(contact.Statuses).Draw(t, "status"),
	}
}

// A capture never weakens a contact basis, never changes a do_not_contact relationship or one an agent
// captures into, says it changed exactly when it did, and capturing again changes nothing more
// (docs/assumptions/inbound.md#a5).
func TestMergeBasisNeverWeakens(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := standing(t)
		consent := rapid.Bool().Draw(t, "consent")
		agent := rapid.Bool().Draw(t, "agent")
		got, changed := capture.MergeBasis(s, consent, agent)
		if !got.Valid() {
			t.Fatalf("basis %q is no basis", got)
		}
		if !s.Exists {
			if !changed {
				t.Fatal("a new relationship's basis is not reported as set")
			}
			return
		}
		if rank(got) < rank(s.Basis) {
			t.Fatalf("%s weakened to %s", s.Basis, got)
		}
		if changed != (got != s.Basis) {
			t.Fatalf("changed %v, but %s → %s", changed, s.Basis, got)
		}
		if (agent || s.Status == contact.StatusDoNotContact) && changed {
			t.Fatalf("changed %s → %s (agent %v, status %s)", s.Basis, got, agent, s.Status)
		}
		again, changedAgain := capture.MergeBasis(capture.Standing{Exists: true, Basis: got, Status: s.Status}, consent, agent)
		if changedAgain || again != got {
			t.Fatalf("a second capture changed %s → %s", got, again)
		}
	})
}

// What each standing becomes, by the rules of R-3.9.4.
func TestMergeBasisTable(t *testing.T) {
	prospect := contact.StatusProspect
	for _, tt := range []struct {
		name           string
		s              capture.Standing
		consent, agent bool
		want           contact.Basis
		changed        bool
	}{
		{"new, no consent", capture.Standing{}, false, false, contact.BasisInbound, true},
		{"new, consent", capture.Standing{}, true, false, contact.BasisConsent, true},
		{"new, by an agent", capture.Standing{}, true, true, contact.BasisCold, true},
		{"cold raised to inbound", capture.Standing{Exists: true, Basis: contact.BasisCold, Status: prospect}, false, false, contact.BasisInbound, true},
		{"cold raised to consent", capture.Standing{Exists: true, Basis: contact.BasisCold, Status: prospect}, true, false, contact.BasisConsent, true},
		{"inbound raised to consent", capture.Standing{Exists: true, Basis: contact.BasisInbound, Status: prospect}, true, false, contact.BasisConsent, true},
		{"inbound kept", capture.Standing{Exists: true, Basis: contact.BasisInbound, Status: prospect}, false, false, contact.BasisInbound, false},
		{"referral kept with consent", capture.Standing{Exists: true, Basis: contact.BasisReferral, Status: prospect}, true, false, contact.BasisReferral, false},
		{"existing customer kept", capture.Standing{Exists: true, Basis: contact.BasisExistingCustomer, Status: contact.StatusCustomer}, true, false, contact.BasisExistingCustomer, false},
		{"do not contact kept", capture.Standing{Exists: true, Basis: contact.BasisCold, Status: contact.StatusDoNotContact}, true, false, contact.BasisCold, false},
		{"an agent raises nothing", capture.Standing{Exists: true, Basis: contact.BasisCold, Status: prospect}, true, true, contact.BasisCold, false},
	} {
		got, changed := capture.MergeBasis(tt.s, tt.consent, tt.agent)
		if got != tt.want || changed != tt.changed {
			t.Errorf("%s: %s changed %v, want %s changed %v", tt.name, got, changed, tt.want, tt.changed)
		}
	}
}
