package outreach_test

import (
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/outreach"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// The golden cases of docs/SPEC.md §3.14 and docs/proposals/agents.md §5, run through the facts the
// records give (R-3.14.2) and the seeded rule set (R-3.14.1), against real Postgres.
func TestGoldenCases(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	email, phone := command.ChannelEmail, command.ChannelPhone

	type want struct {
		rules  []string // the denying rules' keys, in order; none: allowed
		reason string   // the first denial's reason
		source outreach.CountrySource
		over   bool // overridable
	}
	check := func(name string, target command.OutreachTarget, w want) {
		t.Helper()
		d := e.check(t, c, target)
		if got := d.Rules(); !slices.Equal(got, w.rules) {
			t.Errorf("%s: rules %v, want %v (denials %+v)", name, got, w.rules, d.Denials)
		}
		if d.Reason() != w.reason {
			t.Errorf("%s: reason %q, want %q", name, d.Reason(), w.reason)
		}
		if d.Facts.Source != w.source {
			t.Errorf("%s: country source %s, want %s", name, d.Facts.Source, w.source)
		}
		if !d.Allowed() && d.Overridable() != w.over {
			t.Errorf("%s: overridable %v, want %v", name, d.Overridable(), w.over)
		}
	}

	// A DE person at a US organisation: the stricter rule wins.
	de := e.person(t, c, "DE", "jonas@example.com")
	us := e.organisation(t, c, "US")
	e.link(t, c, de, us)
	check("cold email to a DE person at a US organisation", toPerson(c.line, de, email), want{
		rules: []string{"DACH-cold-email", "unverified-cold-email"}, reason: "denied: cold email to DE (rule DACH-cold-email)",
		source: outreach.SourceRecord, over: true,
	})

	// A .ch address and no country known: the TLD is the hint.
	ch := e.person(t, c, "", "lea@beispiel.ch")
	check(".ch email with no country", toPerson(c.line, ch, email), want{
		rules: []string{"DACH-cold-email", "unverified-cold-email"}, reason: "denied: cold email to CH (rule DACH-cold-email)",
		source: outreach.SourceDomain, over: true,
	})

	// Warm contact is allowed, DE too.
	warm := e.person(t, c, "DE")
	e.relate(t, c, c.line, warm, false, contact.BasisInbound, contact.StatusProspect)
	check("inbound basis to DE", toPerson(c.line, warm, email), want{source: outreach.SourceRecord})
	// The relationship is the line's: in another line the same person is cold.
	check("the same person, cold in another line", toPerson(c.other, warm, email), want{
		rules: []string{"DACH-cold-email", "unverified-cold-email"}, reason: "denied: cold email to DE (rule DACH-cold-email)",
		source: outreach.SourceRecord, over: true,
	})

	// FR: denied until verified; verified, allowed.
	fr := e.person(t, c, "FR")
	check("cold email to FR unverified", toPerson(c.line, fr, email), want{
		rules: []string{"unverified-cold-email"}, reason: "denied: cold email to FR (rule unverified-cold-email)",
		source: outreach.SourceRecord, over: true,
	})
	mustRun[outreach.VerifiedCountry](t, e, c.admin, "outreach.verify_country", outreach.VerifyCountryInput{Country: "fr", Note: "Checked the CNIL guidance"})
	check("cold email to FR verified", toPerson(c.line, fr, email), want{source: outreach.SourceRecord})
	// Verifying DE lifts nothing permanent.
	mustRun[outreach.VerifiedCountry](t, e, c.admin, "outreach.verify_country", outreach.VerifyCountryInput{Country: "DE", Note: "Tried"})
	check("cold email to DE verified", toPerson(c.line, de, email), want{
		rules: []string{"DACH-cold-email", "unverified-cold-email"}, reason: "denied: cold email to DE (rule DACH-cold-email)",
		source: outreach.SourceRecord, over: true,
	})
	// ... only the US organisation's country is still unverified.
	if d := e.check(t, c, toPerson(c.line, de, email)); len(d.Denials) != 2 || d.Denials[1].Country != "US" {
		t.Errorf("DE verified: denials %+v, want DACH-cold-email for DE and unverified-cold-email for US only", d.Denials)
	}

	// do_not_contact denies every channel, and no one overrides it (docs/assumptions/agents.md#a5).
	dnc := e.person(t, c, "FR")
	e.relate(t, c, c.line, dnc, false, contact.BasisConsent, contact.StatusDoNotContact)
	check("do_not_contact on phone", toPerson(c.line, dnc, phone), want{
		rules: []string{"do-not-contact"}, reason: "denied: call to a contact marked do-not-contact (rule do-not-contact)",
		source: outreach.SourceRecord, over: false,
	})

	// Unknown jurisdiction counts as unverified (docs/assumptions/agents.md#a3); a generic TLD hints at nothing.
	gmail := e.person(t, c, "", "someone@gmail.com", "someone@startup.io")
	check("gmail and .io, no country", toPerson(c.line, gmail, email), want{
		rules: []string{"unverified-cold-email"}, reason: "denied: cold email to a contact whose country is unknown (rule unverified-cold-email)",
		source: outreach.SourceUnknown, over: true,
	})
	// The default set covers email only (docs/assumptions/agents.md#a4).
	check("cold call to an unknown country", toPerson(c.line, gmail, phone), want{source: outreach.SourceUnknown})
	check("cold LinkedIn message to DE", toPerson(c.line, de, command.ChannelLinkedIn), want{source: outreach.SourceRecord})

	// A person without a relationship of their own takes their organisation's.
	customer := e.organisation(t, c, "AT")
	staff := e.person(t, c, "")
	e.link(t, c, staff, customer)
	e.relate(t, c, c.line, customer, true, contact.BasisExistingCustomer, contact.StatusCustomer)
	check("a person of an existing customer in AT", toPerson(c.line, staff, email), want{source: outreach.SourceRecord})
	check("the customer itself", toOrganisation(c.line, customer, email), want{source: outreach.SourceRecord})

	// An organisation's domain is its hint; uk is GB.
	uk := e.organisation(t, c, "", "example.co.uk")
	check("an organisation with a .uk domain", toOrganisation(c.line, uk, email), want{
		rules: []string{"unverified-cold-email"}, reason: "denied: cold email to GB (rule unverified-cold-email)",
		source: outreach.SourceDomain, over: true,
	})

	// A workspace rule denies too, with its key, and verifying lifts it nowhere.
	mustRun[outreach.Rule](t, e, c.owner, "outreach.add_rule", outreach.AddRuleInput{
		Key: "no-sms-FR", Countries: []string{"FR"}, Channels: []command.Channel{command.ChannelSMS},
	})
	check("a workspace rule", toPerson(c.line, fr, command.ChannelSMS), want{
		rules: []string{"no-sms-FR"}, reason: "denied: cold SMS to FR (rule no-sms-FR)", source: outreach.SourceRecord, over: true,
	})
}

// R-3.14.2: the candidates of a person: their own country and their organisations' countries, a deleted
// organisation left out; email TLDs only when none is known.
func TestCollectFacts(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	p := e.person(t, c, "", "a@firma.de")
	o1, o2, gone := e.organisation(t, c, "SE"), e.organisation(t, c, ""), e.organisation(t, c, "NO")
	e.link(t, c, p, o1)
	e.link(t, c, p, o2)
	e.link(t, c, p, gone)
	mustRun[contact.UpdatedOrganisation](t, e, c.owner, "organisation.delete", contact.OrganisationInput{OrganisationID: gone})
	d := e.check(t, c, toPerson(c.line, p, command.ChannelEmail))
	if !slices.Equal(d.Facts.Countries, []string{"SE"}) || d.Facts.Source != outreach.SourceRecord {
		t.Errorf("candidates %v from %s, want [SE] from the record", d.Facts.Countries, d.Facts.Source)
	}
	if len(d.Facts.Standings) != 1 || d.Facts.Standings[0].From != outreach.FromNone || d.Facts.Standings[0].Basis != contact.BasisCold {
		t.Errorf("standings %+v, want none: cold and prospect", d.Facts.Standings)
	}

	// Several organisations' relationships: each counts, the stricter wins.
	e.relate(t, c, c.line, o1, true, contact.BasisReferral, contact.StatusPartner)
	e.relate(t, c, c.line, o2, true, contact.BasisConsent, contact.StatusDoNotContact)
	d = e.check(t, c, toPerson(c.line, p, command.ChannelPhone))
	if len(d.Facts.Standings) != 2 || !slices.Equal(d.Rules(), []string{"do-not-contact"}) {
		t.Errorf("standings %+v, rules %v: want both organisations', do-not-contact", d.Facts.Standings, d.Rules())
	}
	// Organisations' standings merge in the rules' order, not the organisations': the refusal names
	// do-not-contact, which no one overrides, whichever organisation's id sorts first.
	for _, dncFirst := range []bool{false, true} {
		person := e.person(t, c, "FR")
		first, second := e.organisation(t, c, ""), e.organisation(t, c, "")
		e.link(t, c, person, first)
		e.link(t, c, person, second)
		cold, dnc := first, second
		if dncFirst {
			cold, dnc = second, first
		}
		e.relate(t, c, c.line, cold, true, contact.BasisCold, contact.StatusProspect)
		e.relate(t, c, c.line, dnc, true, contact.BasisConsent, contact.StatusDoNotContact)
		d = e.check(t, c, toPerson(c.line, person, command.ChannelEmail))
		if !slices.Equal(d.Rules(), []string{"do-not-contact", "unverified-cold-email"}) ||
			d.Reason() != "denied: email to a contact marked do-not-contact (rule do-not-contact)" || d.Overridable() {
			t.Errorf("do-not-contact's organisation first %v: rules %v, reason %q", dncFirst, d.Rules(), d.Reason())
		}
	}
	// Facts without a standing are decided as a target without a relationship: the rules still deny.
	err := e.store.WithTenant(t.Context(), c.ws, func(q *db.Queries, _ pgx.Tx) error {
		bare, derr := outreach.Decide(t.Context(), q, &outreach.Facts{Countries: []string{"DE"}}, command.ChannelEmail)
		if derr != nil {
			return derr
		}
		if !slices.Equal(bare.Rules(), []string{"DACH-cold-email", "unverified-cold-email"}) ||
			len(bare.Facts.Standings) != 1 || bare.Facts.Standings[0].From != outreach.FromNone {
			t.Errorf("no standings: rules %v, standings %+v; want cold and prospect, denied", bare.Rules(), bare.Facts.Standings)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// A subject is exactly one of a person and an organisation: anything else is the caller's bug.
	err = e.store.WithTenant(t.Context(), c.ws, func(q *db.Queries, _ pgx.Tx) error {
		_, cerr := outreach.Collect(t.Context(), q, c.ws, c.line, outreach.Subject{Person: &p, Organisation: &o1})
		return cerr
	})
	if err == nil {
		t.Error("facts collected about a person and an organisation at once")
	}
	// The person's own relationship comes first, and alone.
	e.relate(t, c, c.line, p, false, contact.BasisInbound, contact.StatusActive)
	d = e.check(t, c, toPerson(c.line, p, command.ChannelPhone))
	if len(d.Facts.Standings) != 1 || d.Facts.Standings[0].From != outreach.FromPerson || !d.Allowed() {
		t.Errorf("standings %+v, denials %+v: want the person's own, allowed", d.Facts.Standings, d.Denials)
	}
}

// R-3.14.1, R-3.14.2: the seeded country TLDs: every hint is an ISO 3166-1 country; GB is reached by uk and gb; the
// generic ones hint at nothing; every country but those without a delegated ccTLD has its own.
func TestCountryTLDs(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	tlds := e.countryTLDs(t, c)
	known := contact.Countries()
	hinted := map[string]bool{}
	for tld, country := range tlds {
		if country == "" {
			continue
		}
		if !slices.Contains(known, country) {
			t.Errorf("%s hints at %s, which is no ISO 3166-1 country", tld, country)
		}
		hinted[country] = true
	}
	for tld, want := range map[string]string{"de": "DE", "at": "AT", "ch": "CH", "uk": "GB", "gb": "GB", "fr": "FR", "io": "", "co": "", "ai": "", "tv": "", "me": ""} {
		if got, ok := tlds[tld]; !ok || got != want {
			t.Errorf("%s: %q (listed %v), want %q", tld, got, ok, want)
		}
	}
	for _, tld := range []string{"eu", "com", "su"} {
		if _, ok := tlds[tld]; ok {
			t.Errorf("%s is listed: not a country's TLD", tld)
		}
	}
	notDelegated := []string{"BL", "BQ", "EH", "MF", "UM"}
	generic := []string{"AI", "CO", "IO", "ME", "TV"}
	for _, code := range known {
		if !hinted[code] && !slices.Contains(notDelegated, code) && !slices.Contains(generic, code) {
			t.Errorf("%s has no TLD hinting at it", code)
		}
	}
}
