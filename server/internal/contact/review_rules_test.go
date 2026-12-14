package contact_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/customfield"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// lastEventResult is the workspace's newest event: its command, its result and how many business
// lines it records.
func (e env) lastEventResult(t *testing.T, ws uuid.UUID) (cmd string, result map[string]any, lines int) {
	t.Helper()
	var raw []byte
	err := e.store.WithTenant(context.Background(), ws, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT e.command, e.result, (SELECT count(*) FROM event_lines l WHERE l.event_id = e.id)
			FROM events e ORDER BY e.id DESC LIMIT 1`).Scan(&cmd, &raw, &lines)
	})
	if err != nil {
		t.Fatalf("read the last event: %v", err)
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatalf("decode the result: %v", err)
	}
	return cmd, result, lines
}

// R-2.6, §3.12: a person's or an organisation's event records no business line, so it keeps none of
// their relationships (a line's status, contact basis, tags, custom values), while the caller is still
// answered with them.
func TestPersonAndOrganisationEventsHoldNoLineData(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	line := e.newLine(t, c.owner, "Product")
	anna := e.newPerson(t, c.owner, "Anna", "anna@example.com")
	acme := e.newOrganisation(t, c.owner, "Acme", "acme.example")
	mustRun[contact.Relationship](t, e, c.owner, "relationship.create", contact.CreateRelationshipInput{
		BusinessLineID: line, PersonID: &anna.ID, Status: contact.StatusCustomer, Tags: []string{"secret"},
	})
	mustRun[contact.Relationship](t, e, c.owner, "relationship.create", contact.CreateRelationshipInput{
		BusinessLineID: line, OrganisationID: &acme.ID, Status: contact.StatusCustomer,
	})

	noLines := func(what string, answered int) {
		t.Helper()
		cmd, result, lines := e.lastEventResult(t, c.ws)
		rels, ok := result["relationships"].([]any)
		if !ok || len(rels) != 0 || lines != 0 {
			t.Errorf("%s (%s): the event keeps relationships %v with %d lines", what, cmd, result["relationships"], lines)
		}
		if answered != 1 {
			t.Errorf("%s: the caller got %d relationships, want 1", what, answered)
		}
	}
	up := mustRun[contact.UpdatedPerson](t, e, c.owner, "person.update", contact.UpdatePersonInput{PersonID: anna.ID, Title: ptr("CTO")})
	noLines("person.update", len(up.Relationships))
	again := mustRun[contact.PersonCreated](t, e, c.owner, "person.create", contact.CreatePersonInput{Name: "Anna", Emails: []string{"anna@example.com"}})
	noLines("person.create (dedupe)", len(again.Relationships))
	link := mustRun[contact.UpdatedPerson](t, e, c.owner, "person.link_organisation", contact.LinkOrganisationInput{PersonID: anna.ID, OrganisationID: acme.ID})
	noLines("person.link_organisation", len(link.Relationships))
	uo := mustRun[contact.UpdatedOrganisation](t, e, c.owner, "organisation.update", contact.UpdateOrganisationInput{OrganisationID: acme.ID, City: ptr("Bern")})
	noLines("organisation.update", len(uo.Relationships))
	oc := mustRun[contact.OrganisationCreated](t, e, c.owner, "organisation.create", contact.CreateOrganisationInput{Name: "Acme", Domains: []string{"acme.example"}})
	noLines("organisation.create (dedupe)", len(oc.Relationships))
}

// R-3.3.2 and R-3.3.3 (assumed 2026-12-14, not confirmed; docs/assumptions/crm-core.md): a create
// with a known address or domain answers the existing record, whatever the owner, required custom
// values and organisation it gives, since none of them is applied.
func TestCreateDedupesBeforeValidatingWhatItWouldApply(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	anna := e.newPerson(t, c.owner, "Anna", "anna@example.com")
	acme := e.newOrganisation(t, c.owner, "Acme", "acme.example")
	gone := e.newOrganisation(t, c.owner, "Gone")
	mustRun[contact.UpdatedOrganisation](t, e, c.owner, "organisation.delete", contact.OrganisationInput{OrganisationID: gone.ID})
	for _, entity := range []customfield.EntityType{customfield.EntityPerson, customfield.EntityOrganisation} {
		mustRun[customfield.CustomField](t, e, c.owner, "custom_field.create", customfield.CreateCustomFieldInput{
			EntityType: entity, Key: "linkedin", Label: "LinkedIn", Type: customfield.TypeURL, Required: true,
		})
	}
	stranger := uuid.Must(uuid.NewV7())

	p := mustRun[contact.PersonCreated](t, e, c.member, "person.create", contact.CreatePersonInput{
		Name: "Anna", Emails: []string{"anna@example.com"}, OwnerID: &stranger, OrganisationID: &gone.ID,
	})
	if p.Created || p.ID != anna.ID || p.Version != anna.Version {
		t.Errorf("person.create with a known address: %+v, want Anna unchanged", p)
	}
	o := mustRun[contact.OrganisationCreated](t, e, c.member, "organisation.create", contact.CreateOrganisationInput{
		Name: "Acme", Domains: []string{"acme.example"}, OwnerID: &stranger,
	})
	if o.Created || o.ID != acme.ID || o.Version != acme.Version {
		t.Errorf("organisation.create with a known domain: %+v, want Acme unchanged", o)
	}

	// A create that makes a record still checks them.
	_, err := e.run(c.member, "person.create", contact.CreatePersonInput{Name: "Bruno", Emails: []string{"bruno@example.com"}})
	wantError(t, err, invalid)
	_, err = e.run(c.member, "person.create", contact.CreatePersonInput{
		Name: "Bruno", Emails: []string{"bruno@example.com"}, Custom: contact.Custom{"linkedin": json.RawMessage(`"https://example.com/b"`)}, OwnerID: &stranger,
	})
	wantError(t, err, contact.ErrOwnerNotMember)
	_, err = e.run(c.member, "person.create", contact.CreatePersonInput{
		Name: "Bruno", Emails: []string{"bruno@example.com"}, Custom: contact.Custom{"linkedin": json.RawMessage(`"https://example.com/b"`)}, OrganisationID: &gone.ID,
	})
	wantError(t, err, contact.ErrOrganisationDeleted)
	_, err = e.run(c.member, "organisation.create", contact.CreateOrganisationInput{Name: "Beta", Domains: []string{"beta.example"}})
	wantError(t, err, invalid)
	if n := e.count(t, c.ws, "people"); n != 1 {
		t.Errorf("%d people, want 1", n)
	}
}

// R-3.3.4, §3.14 (assumed 2026-12-14, not confirmed; docs/assumptions/crm-core.md): an agent may not
// loosen what the outreach rules decide on: it sets no contact basis but cold (or the one the
// relationship has) and moves no relationship off do_not_contact. People may.
func TestAgentsDoNotLoosenOutreach(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	bot := agent(c.ws)
	line := e.newLine(t, c.owner, "Product")
	anna := e.newPerson(t, c.owner, "Anna")
	bruno := e.newPerson(t, c.owner, "Bruno")

	_, err := e.run(bot, "relationship.create", contact.CreateRelationshipInput{BusinessLineID: line, PersonID: &anna.ID, ContactBasis: contact.BasisConsent})
	wantError(t, err, command.ErrForbidden)
	r := mustRun[contact.Relationship](t, e, bot, "relationship.create", contact.CreateRelationshipInput{
		BusinessLineID: line, PersonID: &anna.ID, ContactBasis: contact.BasisCold, Status: contact.StatusDoNotContact,
	})
	for name, in := range map[string]contact.UpdateRelationshipInput{
		"a warmer basis":         {RelationshipID: r.ID, ContactBasis: contact.BasisReferral},
		"off do_not_contact":     {RelationshipID: r.ID, Status: contact.StatusProspect},
		"a basis and the status": {RelationshipID: r.ID, ContactBasis: contact.BasisInbound, Status: contact.StatusActive},
	} {
		_, err = e.run(bot, "relationship.update", in)
		wantError(t, err, command.ErrForbidden)
		if err == nil {
			t.Errorf("%s: allowed", name)
		}
	}
	// Deleting it would let the agent add the person to the line again without the standing.
	_, err = e.run(bot, "relationship.delete", contact.DeleteRelationshipInput{RelationshipID: r.ID})
	wantError(t, err, command.ErrForbidden)
	if err == nil {
		t.Error("an agent deleted a do_not_contact relationship")
	}
	_, err = e.run(bot, "relationship.create", contact.CreateRelationshipInput{BusinessLineID: line, PersonID: &anna.ID})
	wantError(t, err, contact.ErrRelationshipExists)
	// What keeps or tightens the rules' say is allowed.
	same := mustRun[contact.UpdatedRelationship](t, e, bot, "relationship.update", contact.UpdateRelationshipInput{
		RelationshipID: r.ID, ContactBasis: contact.BasisCold, Status: contact.StatusDoNotContact, Tags: []string{"bot"},
	})
	if same.Status != contact.StatusDoNotContact || len(same.Tags) != 1 {
		t.Errorf("agent update %+v", same)
	}

	// A person lifts it; the agent may then keep the basis the person set and change the status.
	up := mustRun[contact.UpdatedRelationship](t, e, c.member, "relationship.update", contact.UpdateRelationshipInput{
		RelationshipID: r.ID, ContactBasis: contact.BasisConsent, Status: contact.StatusProspect,
	})
	if up.ContactBasis != contact.BasisConsent || up.Status != contact.StatusProspect {
		t.Errorf("a person's update %+v", up)
	}
	kept := mustRun[contact.UpdatedRelationship](t, e, bot, "relationship.update", contact.UpdateRelationshipInput{
		RelationshipID: r.ID, ContactBasis: contact.BasisConsent, Status: contact.StatusActive,
	})
	if kept.ContactBasis != contact.BasisConsent || kept.Status != contact.StatusActive {
		t.Errorf("agent kept the basis: %+v", kept)
	}
	mustRun[contact.Relationship](t, e, c.member, "relationship.create", contact.CreateRelationshipInput{
		BusinessLineID: line, PersonID: &bruno.ID, ContactBasis: contact.BasisReferral,
	})
}

// R-3.3.7 (assumed 2026-12-14, not confirmed; docs/assumptions/crm-core.md): a link to a deleted
// organisation is hidden and does not count, so the person's next link is their main one.
func TestALinkToADeletedOrganisationDoesNotKeepTheMainOne(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	anna := e.newPerson(t, c.owner, "Anna")
	acme := e.newOrganisation(t, c.owner, "Acme")
	beta := e.newOrganisation(t, c.owner, "Beta")
	mustRun[contact.UpdatedPerson](t, e, c.member, "person.link_organisation", contact.LinkOrganisationInput{PersonID: anna.ID, OrganisationID: acme.ID})
	mustRun[contact.UpdatedOrganisation](t, e, c.member, "organisation.delete", contact.OrganisationInput{OrganisationID: acme.ID})
	out := mustRun[contact.UpdatedPerson](t, e, c.member, "person.link_organisation", contact.LinkOrganisationInput{PersonID: anna.ID, OrganisationID: beta.ID})
	if len(out.Organisations) != 1 || out.Organisations[0].OrganisationID != beta.ID || !out.Organisations[0].Primary {
		t.Errorf("Beta is not Anna's main organisation: %+v", out.Organisations)
	}
	mustRun[contact.UpdatedOrganisation](t, e, c.member, "organisation.restore", contact.OrganisationInput{OrganisationID: acme.ID})
	got := e.person(t, c.member, anna.ID)
	if len(got.Organisations) != 2 || got.Organisations[0].OrganisationID != beta.ID || got.Organisations[1].Primary {
		t.Errorf("after Acme's restore: %+v, want Beta still the main one", got.Organisations)
	}
}
