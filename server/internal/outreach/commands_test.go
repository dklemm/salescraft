package outreach_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/outreach"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// eventOf is the command, actor kind and entities of the event.
func (e *env) eventOf(t *testing.T, ws, id uuid.UUID) (cmd, kind string, refs []command.EntityRef) {
	t.Helper()
	err := e.store.WithTenant(t.Context(), ws, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), "SELECT command, actor_kind, entities FROM events WHERE id = $1", id).Scan(&cmd, &kind, &refs)
	})
	if err != nil {
		t.Fatalf("read the event: %v", err)
	}
	return cmd, kind, refs
}

// R-3.14.6: verifying and unverifying countries, each with its event.
func TestVerifyAndUnverifyCountries(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)

	res, err := e.run(c.admin, "outreach.verify_country", outreach.VerifyCountryInput{Country: "fr", Note: "  Checked the CNIL guidance  "})
	if err != nil {
		t.Fatal(err)
	}
	v, _ := res.Output.(outreach.VerifiedCountry)
	if v.Country != "FR" || v.Note != "Checked the CNIL guidance" || v.VerifiedBy.Kind != command.ActorUser || *v.VerifiedBy.ID != c.admin.ID {
		t.Errorf("verified %+v", v)
	}
	if cmd, kind, refs := e.eventOf(t, c.ws, res.EventID); cmd != "outreach.verify_country" || kind != "user" ||
		len(refs) != 1 || refs[0] != (command.EntityRef{Type: "outreach_verified_country", ID: v.ID}) {
		t.Errorf("event %s by %s with %+v", cmd, kind, refs)
	}
	_, err = e.run(c.owner, "outreach.verify_country", outreach.VerifyCountryInput{Country: "FR", Note: "Again"})
	wantCode(t, err, "outreach_country_verified")
	mustRun[outreach.VerifiedCountry](t, e, c.owner, "outreach.verify_country", outreach.VerifyCountryInput{Country: "se", Note: "IMY"})

	got, err := e.reader.VerifiedCountries(t.Context(), c.member)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Country != "FR" || got[1].Country != "SE" {
		t.Errorf("verified countries %+v, want FR and SE, by code", got)
	}

	res, err = e.run(c.admin, "outreach.unverify_country", outreach.CountryInput{Country: "Fr"})
	if err != nil {
		t.Fatal(err)
	}
	if gone, _ := res.Output.(outreach.VerifiedCountry); gone.ID != v.ID {
		t.Errorf("unverified %+v, want %+v", gone, v)
	}
	if cmd, kind, refs := e.eventOf(t, c.ws, res.EventID); cmd != "outreach.unverify_country" || kind != "user" ||
		len(refs) != 1 || refs[0] != (command.EntityRef{Type: "outreach_verified_country", ID: v.ID}) {
		t.Errorf("event %s by %s with %+v", cmd, kind, refs)
	}
	_, err = e.run(c.admin, "outreach.unverify_country", outreach.CountryInput{Country: "FR"})
	wantCode(t, err, "outreach_country_not_verified")

	// Another workspace's verified countries are its own.
	other := e.newCast(t)
	if got, _ := e.reader.VerifiedCountries(t.Context(), other.owner); len(got) != 0 {
		t.Errorf("another workspace sees %+v", got)
	}
	_, err = e.run(other.owner, "outreach.unverify_country", outreach.CountryInput{Country: "SE"})
	wantCode(t, err, "outreach_country_not_verified")
}

func TestOutreachCommandsRefuse(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	agent := c.agentOf(&command.AgentPolicy{Agent: "Triage", Overrides: map[string]command.Policy{"outreach.verify_country": command.PolicyAuto}})
	verify := outreach.VerifyCountryInput{Country: "FR", Note: "Checked"}
	// Owners and admins only: never a member, and never an agent, whose policy cannot grant what its
	// permissions never hold.
	for _, a := range []*command.Actor{c.member, agent} {
		for cmd, in := range map[string]any{
			"outreach.verify_country": verify, "outreach.unverify_country": outreach.CountryInput{Country: "FR"},
			"outreach.add_rule": outreach.AddRuleInput{Key: "x"}, "outreach.remove_rule": outreach.RuleTarget{RuleID: uuid.Must(uuid.NewV7())},
		} {
			_, err := e.run(a, cmd, in)
			wantCode(t, err, "forbidden")
		}
	}
	for _, in := range []outreach.VerifyCountryInput{
		{Country: "XX", Note: "Checked"},
		{Country: "", Note: "Checked"},
		{Country: "FR", Note: "   "},
		{Country: "FR", Note: "bell\a"},
		{Country: "FR", Note: strings.Repeat("n", outreach.MaxNote+1)},
	} {
		_, err := e.run(c.owner, "outreach.verify_country", in)
		wantCode(t, err, command.CodeInvalidInput)
	}
	_, err := e.run(c.owner, "outreach.unverify_country", outreach.CountryInput{Country: "ZZ"})
	wantCode(t, err, command.CodeInvalidInput)
	for _, in := range []outreach.AddRuleInput{
		{Key: ""},
		{Key: "-x"},
		{Key: "no space"},
		{Key: strings.Repeat("k", 65)},
		{Key: "x", Countries: []string{"XX"}},
		{Key: "x", Countries: []string{"fr", "FR"}},
		{Key: "x", Channels: []command.Channel{"fax"}},
		{Key: "x", Channels: []command.Channel{command.ChannelSMS, command.ChannelSMS}},
		{Key: "x", Bases: []contact.Basis{"warm"}},
		{Key: "x", Bases: []contact.Basis{contact.BasisCold, contact.BasisCold}},
		{Key: "x", Explanation: "tab\tok but bell\a"},
		{Key: "x", Explanation: strings.Repeat("e", outreach.MaxExplanation+1)},
		// An empty list is refused: only an absent one means "every" (web#1).
		{Key: "x", Countries: []string{}},
		{Key: "x", Channels: []command.Channel{}},
		{Key: "x", Bases: []contact.Basis{}},
	} {
		_, err := e.run(c.owner, "outreach.add_rule", in)
		wantCode(t, err, command.CodeInvalidInput)
	}
}

// R-3.14.1, R-3.14.6: a workspace's own rules, beside the seeded set, which outreach.rules lists in its
// order.
func TestWorkspaceRules(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)

	res, err := e.run(c.admin, "outreach.add_rule", outreach.AddRuleInput{
		Key: "no-cold-SMS", Countries: []string{"se", "FR"}, Channels: []command.Channel{command.ChannelSMS},
		Bases: []contact.Basis{contact.BasisCold}, Explanation: "We never text strangers.",
	})
	if err != nil {
		t.Fatal(err)
	}
	r, _ := res.Output.(outreach.Rule)
	if r.Source != outreach.RuleWorkspace || r.ID == nil || r.Jurisdiction != outreach.JurisdictionCountries ||
		!slices.Equal(r.Countries, []string{"FR", "SE"}) || !r.Permanent || !r.Overridable || r.CreatedBy.Kind != command.ActorUser {
		t.Errorf("rule %+v", r)
	}
	if cmd, _, refs := e.eventOf(t, c.ws, res.EventID); cmd != "outreach.add_rule" || len(refs) != 1 || refs[0].Type != "outreach_rule" || refs[0].ID != *r.ID {
		t.Errorf("event %s with %+v", cmd, refs)
	}
	everywhere := mustRun[outreach.Rule](t, e, c.owner, "outreach.add_rule", outreach.AddRuleInput{Key: "a-no-linkedin", Channels: []command.Channel{command.ChannelLinkedIn}})
	if everywhere.Jurisdiction != outreach.JurisdictionAny || len(everywhere.Countries) != 0 || len(everywhere.Bases) != 0 {
		t.Errorf("rule of every jurisdiction %+v", everywhere)
	}

	// A key is the rule's, whatever its case: the CRM's and the workspace's.
	for _, key := range []string{"dach-COLD-email", "Do-Not-Contact", "NO-COLD-sms"} {
		_, kerr := e.run(c.owner, "outreach.add_rule", outreach.AddRuleInput{Key: key})
		wantCode(t, kerr, "outreach_rule_key_taken")
	}
	// Another workspace may use the key.
	other := e.newCast(t)
	mustRun[outreach.Rule](t, e, other.owner, "outreach.add_rule", outreach.AddRuleInput{Key: "no-cold-sms"})

	rules, err := e.reader.Rules(t.Context(), c.member)
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, x := range rules.Rules {
		keys = append(keys, x.Key)
	}
	if rules.RuleSet.Key != "default" || rules.RuleSet.Version != 1 ||
		!slices.Equal(keys, []string{"do-not-contact", "DACH-cold-email", "unverified-cold-email", "a-no-linkedin", "no-cold-SMS"}) {
		t.Errorf("rule set %+v, rules %v", rules.RuleSet, keys)
	}
	dnc, dach, unverified := rules.Rules[0], rules.Rules[1], rules.Rules[2]
	if dnc.Overridable || dnc.Jurisdiction != outreach.JurisdictionAny || !slices.Equal(dnc.Statuses, []contact.Status{contact.StatusDoNotContact}) || len(dnc.Channels) != 0 {
		t.Errorf("do-not-contact %+v", dnc)
	}
	if !dach.Permanent || !slices.Equal(dach.Countries, []string{"DE", "AT", "CH"}) ||
		!slices.Equal(dach.Channels, []command.Channel{command.ChannelEmail}) || !slices.Equal(dach.Bases, []contact.Basis{contact.BasisCold}) {
		t.Errorf("DACH-cold-email %+v", dach)
	}
	if unverified.Permanent || unverified.Jurisdiction != outreach.JurisdictionUnverified {
		t.Errorf("unverified-cold-email %+v", unverified)
	}

	// Removing: the workspace's own only, and once.
	res, err = e.run(c.owner, "outreach.remove_rule", outreach.RuleTarget{RuleID: *r.ID})
	if err != nil {
		t.Fatal(err)
	}
	if gone, _ := res.Output.(outreach.Rule); gone.Key != "no-cold-SMS" {
		t.Errorf("removed %+v", gone)
	}
	if cmd, kind, refs := e.eventOf(t, c.ws, res.EventID); cmd != "outreach.remove_rule" || kind != "user" ||
		len(refs) != 1 || refs[0] != (command.EntityRef{Type: "outreach_rule", ID: *r.ID}) {
		t.Errorf("event %s by %s with %+v", cmd, kind, refs)
	}
	_, err = e.run(c.owner, "outreach.remove_rule", outreach.RuleTarget{RuleID: *r.ID})
	wantCode(t, err, "outreach_rule_not_found")
	_, err = e.run(other.owner, "outreach.remove_rule", outreach.RuleTarget{RuleID: *everywhere.ID})
	wantCode(t, err, "outreach_rule_not_found")
	if rules, _ := e.reader.Rules(t.Context(), c.owner); len(rules.Rules) != 4 {
		t.Errorf("after removing one: %d rules, want 4", len(rules.Rules))
	}
}

// R-3.14.5: eligibility per channel, with the facts, for members and agents alike.
func TestEligibility(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	p := e.person(t, c, "DE")
	ask := func(a *command.Actor, line uuid.UUID, s outreach.Subject) (outreach.Eligibility, error) {
		return e.reader.Eligibility(context.Background(), a, outreach.EligibilityQuery{BusinessLine: line, Subject: s})
	}

	// Agents read it too, so they know before acting.
	got, err := ask(c.agentOf(nil), c.line, outreach.Subject{Person: &p})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.Countries, []string{"DE"}) || got.CountrySource != outreach.SourceRecord || len(got.Channels) != len(command.Channels) ||
		*got.PersonID != p || got.OrganisationID != nil || got.Standings[0].From != outreach.FromNone {
		t.Errorf("eligibility %+v", got)
	}
	for _, ch := range got.Channels {
		want := "allowed"
		if ch.Channel == command.ChannelEmail {
			want = "denied"
		}
		if ch.Outcome != want || !ch.Overridable || (want == "denied") != (len(ch.Denials) > 0) {
			t.Errorf("%s: %+v, want %s", ch.Channel, ch, want)
		}
	}
	if email := got.Channels[0]; email.Denials[0].Reason != "denied: cold email to DE (rule DACH-cold-email)" {
		t.Errorf("email: %+v", email)
	}

	// A do-not-contact organisation: every channel denied, not overridable.
	org := e.organisation(t, c, "")
	e.relate(t, c, c.line, org, true, contact.BasisCold, contact.StatusDoNotContact)
	got, err = ask(c.member, c.line, outreach.Subject{Organisation: &org})
	if err != nil {
		t.Fatal(err)
	}
	for _, ch := range got.Channels {
		if ch.Outcome != "denied" || ch.Overridable {
			t.Errorf("do-not-contact on %s: %+v", ch.Channel, ch)
		}
	}

	// Refusals.
	_, err = ask(c.member, c.other, outreach.Subject{Person: &p})
	wantCode(t, err, "business_line_forbidden")
	_, err = ask(c.owner, uuid.Must(uuid.NewV7()), outreach.Subject{Person: &p})
	wantCode(t, err, "business_line_not_found")
	unknown := uuid.Must(uuid.NewV7())
	_, err = ask(c.owner, c.line, outreach.Subject{Person: &unknown})
	wantCode(t, err, "person_not_found")
	_, err = ask(c.owner, c.line, outreach.Subject{Organisation: &unknown})
	wantCode(t, err, "organisation_not_found")
	_, err = ask(c.owner, c.line, outreach.Subject{})
	wantCode(t, err, command.CodeInvalidInput)
	_, err = ask(c.owner, c.line, outreach.Subject{Person: &p, Organisation: &org})
	wantCode(t, err, command.CodeInvalidInput)
	mustRun[contact.UpdatedPerson](t, e, c.owner, "person.delete", contact.PersonInput{PersonID: p})
	_, err = ask(c.owner, c.line, outreach.Subject{Person: &p})
	wantCode(t, err, "person_not_found")
	// Another workspace's person is no person here.
	other := e.newCast(t)
	theirs := e.person(t, other, "FR")
	_, err = ask(c.owner, c.line, outreach.Subject{Person: &theirs})
	wantCode(t, err, "person_not_found")
	// A query needs an actor of a workspace with data access.
	if _, rerr := e.reader.Rules(t.Context(), nil); rerr == nil {
		t.Error("rules read without an actor")
	}
	_, err = e.reader.VerifiedCountries(t.Context(), &command.Actor{Kind: command.ActorUser, ID: uuid.Must(uuid.NewV7()), Workspace: c.ws, Role: "guest"})
	wantCode(t, err, "forbidden")
}

// web#1: a list sent empty, as a client that cleared its selection sends it, is refused rather than
// read as "every"; only leaving the list out means every jurisdiction, channel or basis.
func TestAddRuleEmptyListRefused(t *testing.T) {
	for _, field := range []string{"countries", "channels", "bases"} {
		var in outreach.AddRuleInput
		if err := json.Unmarshal([]byte(`{"key":"x","`+field+`":[]}`), &in); err != nil {
			t.Fatalf("decode: %v", err)
		}
		wantCode(t, in.Validate(), command.CodeInvalidInput)
	}
	var absent outreach.AddRuleInput
	if err := json.Unmarshal([]byte(`{"key":"x"}`), &absent); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if err := absent.Validate(); err != nil {
		t.Fatalf("absent lists mean every: %v", err)
	}
}
