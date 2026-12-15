package capture

import (
	"github.com/chaordic-io/crm/server/internal/contact"
)

// Standing is what a capture knows of a relationship before it runs: whether there is one in use, and
// if so its contact basis and status.
type Standing struct {
	Exists bool
	Basis  contact.Basis
	Status contact.Status
}

// rank orders the contact bases by how much they allow: cold below inbound below the three that rest
// on something given (referral, consent, existing_customer), which rank alike.
func rank(b contact.Basis) int {
	switch b {
	case contact.BasisCold:
		return 0
	case contact.BasisInbound:
		return 1
	default:
		return 2
	}
}

// MergeBasis is the contact basis a capture gives a relationship (docs/SPEC.md R-3.9.4;
// docs/assumptions/inbound.md#a5), and whether that changes it. consent is whether the capture recorded
// consent for this subject (a person's, never an organisation's); agent whether an agent runs it.
//
//   - A new relationship gets consent when consent was recorded, else inbound; an agent's gets cold, since
//     agents never set another basis (docs/assumptions/crm-core.md).
//   - An existing one is never weakened: recorded consent raises cold and inbound to consent; without it
//     only cold is raised, to inbound; referral, consent and existing_customer stay.
//   - A relationship whose status is do_not_contact is never changed, nor one an agent captures into.
func MergeBasis(s Standing, consent, agent bool) (basis contact.Basis, changed bool) {
	if !s.Exists {
		switch {
		case agent:
			return contact.BasisCold, true
		case consent:
			return contact.BasisConsent, true
		default:
			return contact.BasisInbound, true
		}
	}
	if agent || s.Status == contact.StatusDoNotContact {
		return s.Basis, false
	}
	want := contact.BasisInbound
	if consent {
		want = contact.BasisConsent
	}
	if rank(want) > rank(s.Basis) {
		return want, true
	}
	return s.Basis, false
}
