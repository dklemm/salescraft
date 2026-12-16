package analysis_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/analysis"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/outreach"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// standing is a drawn relationship with the line: none, or a status and a contact basis.
type standing struct {
	set    bool
	status contact.Status
	basis  contact.Basis
}

func drawStanding(t *rapid.T, label string) standing {
	if !rapid.Bool().Draw(t, label+" has a relationship") {
		return standing{}
	}
	return standing{
		set: true,
		status: rapid.SampledFrom([]contact.Status{
			contact.StatusProspect, contact.StatusActive, contact.StatusCustomer,
			contact.StatusFormer, contact.StatusPartner, contact.StatusDoNotContact,
		}).Draw(t, label+" status"),
		basis: rapid.SampledFrom([]contact.Basis{
			contact.BasisCold, contact.BasisInbound, contact.BasisConsent,
			contact.BasisExistingCustomer, contact.BasisReferral,
		}).Draw(t, label+" basis"),
	}
}

// The view outreach_eligibility decides as the outreach rules do (outreach.Check, which the commands
// enforce): for any people (their country, email addresses, organisations with their countries, own
// and organisations' relationships with the line), any verified countries and a workspace rule, on
// every channel, it answers the same allowance, the same denying rules in the same order, and the same
// jurisdiction candidates and their source (docs/SPEC.md R-3.13.10, R-3.14.2).
func TestEligibilityViewAgreesWithTheRules(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace(t)
	line, _ := e.newLine(t, w, "Advisory")
	e.run(t, w.owner, time.Now(), "outreach.add_rule", outreach.AddRuleInput{
		Key: "no-cold-calls-FR", Countries: []string{"FR"}, Channels: []command.Channel{command.ChannelPhone}, Bases: []contact.Basis{contact.BasisCold},
	})
	r := analysis.NewReader(e.store)
	verified := map[string]bool{}
	n := 0
	rapid.Check(t, func(rt *rapid.T) {
		for _, c := range []string{"FR", "US", "DE"} {
			want := rapid.Bool().Draw(rt, "verify "+c)
			switch {
			case want && !verified[c]:
				e.run(rt, w.owner, time.Now(), "outreach.verify_country", outreach.VerifyCountryInput{Country: c, Note: "checked"})
			case !want && verified[c]:
				e.run(rt, w.owner, time.Now(), "outreach.unverify_country", outreach.CountryInput{Country: c})
			}
			verified[c] = want
		}
		countries := []string{"", "DE", "FR", "US", "AT"}
		tlds := []string{"de", "ch", "com", "io", "fr", "uk"}
		var people []uuid.UUID
		for p := range rapid.IntRange(1, 3).Draw(rt, "people") {
			n++
			var emails []string
			for i := range rapid.IntRange(0, 2).Draw(rt, "emails") {
				emails = append(emails, fmt.Sprintf("p%d-%d@example.%s", n, i, rapid.SampledFrom(tlds).Draw(rt, "tld")))
			}
			person := out[contact.PersonCreated](rt, e.run(rt, w.owner, time.Now(), "person.create", contact.CreatePersonInput{
				Name: fmt.Sprintf("Person %d", n), Emails: emails, Country: rapid.SampledFrom(countries).Draw(rt, "country"),
			}))
			if s := drawStanding(rt, fmt.Sprintf("person %d", p)); s.set {
				e.run(rt, w.owner, time.Now(), "relationship.create", contact.CreateRelationshipInput{
					BusinessLineID: line, PersonID: &person.ID, Status: s.status, ContactBasis: s.basis,
				})
			}
			for o := range rapid.IntRange(0, 2).Draw(rt, "organisations") {
				org := out[contact.OrganisationCreated](rt, e.run(rt, w.owner, time.Now(), "organisation.create", contact.CreateOrganisationInput{
					Name: fmt.Sprintf("Org %d-%d", n, o), Country: rapid.SampledFrom(countries).Draw(rt, "organisation country"),
				}))
				e.run(rt, w.owner, time.Now(), "person.link_organisation", contact.LinkOrganisationInput{PersonID: person.ID, OrganisationID: org.ID})
				if s := drawStanding(rt, fmt.Sprintf("organisation %d", o)); s.set {
					e.run(rt, w.owner, time.Now(), "relationship.create", contact.CreateRelationshipInput{
						BusinessLineID: line, OrganisationID: &org.ID, Status: s.status, ContactBasis: s.basis,
					})
				}
			}
			people = append(people, person.ID)
		}

		for _, person := range people {
			res := query(rt, r, w.owner, "SELECT channel, allowed, rules, countries, country_source FROM outreach_eligibility WHERE person_id = $1 AND business_line_id = $2",
				person.String(), line.String())
			rows := map[string][]json.RawMessage{}
			for _, row := range res.Rows {
				var ch string
				if err := json.Unmarshal(row[0], &ch); err != nil {
					rt.Fatalf("channel: %v", err)
				}
				rows[ch] = row
			}
			for _, ch := range []command.Channel{command.ChannelEmail, command.ChannelPhone, command.ChannelLinkedIn, command.ChannelSMS} {
				var d outreach.Decision
				err := e.store.WithTenant(context.Background(), w.id, func(q *db.Queries, _ pgx.Tx) error {
					var cerr error
					d, cerr = outreach.Check(context.Background(), q, w.id, &command.OutreachTarget{BusinessLine: line, Person: &person, Channel: ch})
					return cerr
				})
				if err != nil {
					rt.Fatalf("outreach.Check: %v", err)
				}
				var wantRules []string
				for _, x := range d.Denials {
					if !slices.Contains(wantRules, x.Rule) {
						wantRules = append(wantRules, x.Rule)
					}
				}
				row, ok := rows[string(ch)]
				if !ok {
					rt.Fatalf("person %s: no row for %s", person, ch)
				}
				var allowed bool
				var rules, cands []string
				var source string
				for i, v := range []any{&allowed, &rules, &cands, &source} {
					if err := json.Unmarshal(row[i+1], v); err != nil {
						rt.Fatalf("column %d: %v", i+1, err)
					}
				}
				if allowed != d.Allowed() || !slices.Equal(rules, wantRules) || !slices.Equal(cands, d.Facts.Countries) ||
					source != string(d.Facts.Source) {
					rt.Fatalf("person %s on %s: view allowed %v rules %v countries %v (%s); the rules: %v %v %v (%s)",
						person, ch, allowed, rules, cands, source, d.Allowed(), wantRules, d.Facts.Countries, d.Facts.Source)
				}
			}
		}
	})
}
