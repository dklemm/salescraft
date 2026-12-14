package contact_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
)

// R-3.3.3: an organisation is created with its fields normalised: domains as what a web address names,
// country in capitals; owned by its creator; one event naming it.
func TestCreateOrganisation(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	out := mustRun[contact.OrganisationCreated](t, e, c.member, "organisation.create", contact.CreateOrganisationInput{
		Name: " Acme AG ", Domains: []string{"https://www.Acme.example/about", "acme.example", "bücher.example"},
		Street: " Bahnhofstrasse 1 ", PostalCode: "8001", City: "Zürich", Region: "ZH", Country: "ch", Size: "51-200", Industry: "Software",
	})
	o := out.Organisation
	if !out.Created || o.Name != "Acme AG" || o.Street != "Bahnhofstrasse 1" || o.City != "Zürich" || o.Country != "CH" || o.Size != "51-200" || o.Industry != "Software" {
		t.Errorf("organisation %+v", o)
	}
	if want := []string{"acme.example", "xn--bcher-kva.example"}; !slices.Equal(o.Domains, want) {
		t.Errorf("domains %v, want %v", o.Domains, want)
	}
	if o.OwnerID == nil || *o.OwnerID != c.member.ID || o.CreatedBy.Kind != command.ActorUser {
		t.Errorf("owner %v, created by %+v", o.OwnerID, o.CreatedBy)
	}
	if cmd, ents := e.lastEvent(t, c.ws); cmd != "organisation.create" || len(ents) != 1 || ents[0].Type != "organisation" || ents[0].ID != o.ID {
		t.Errorf("event %s %+v", cmd, ents)
	}
	for name, in := range map[string]contact.CreateOrganisationInput{
		"blank name": {Name: " "},
		"domain":     {Name: "A", Domains: []string{"localhost"}},
		"port":       {Name: "A", Domains: []string{"acme.example:8080"}},
		"size":       {Name: "A", Size: "huge"},
		"country":    {Name: "A", Country: "Switzerland"},
		"postcode":   {Name: "A", PostalCode: strings.Repeat("9", contact.MaxPostalCode+1)},
	} {
		if _, err := e.run(c.member, "organisation.create", in); !errors.Is(err, invalid) {
			t.Errorf("%s: %v, want invalid_input", name, err)
		}
	}
}

// R-3.3.3: a domain the workspace has gives that organisation back unchanged; a deleted one's domain
// is 409 organisation_deleted naming it; concurrent creates with one domain make one organisation.
func TestCreateOrganisationDedupe(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	acme := e.newOrganisation(t, c.owner, "Acme", "acme.example")
	again := mustRun[contact.OrganisationCreated](t, e, c.member, "organisation.create", contact.CreateOrganisationInput{
		Name: "ACME Inc", Domains: []string{"http://WWW.ACME.EXAMPLE/contact"},
	})
	if again.Created || again.ID != acme.ID || again.Name != "Acme" {
		t.Errorf("dedupe hit %+v", again)
	}
	// Organisations without domains are never deduplicated.
	e.newOrganisation(t, c.owner, "Acme")
	e.newOrganisation(t, c.owner, "Acme")
	if n := e.count(t, c.ws, "organisations"); n != 3 {
		t.Errorf("%d organisations, want 3", n)
	}

	const n = 6
	var wg sync.WaitGroup
	ids := make([]uuid.UUID, n)
	for i := range n {
		wg.Go(func() {
			res, err := e.run(c.owner, "organisation.create", contact.CreateOrganisationInput{Name: "Globex", Domains: []string{"globex.example"}})
			if err != nil {
				t.Errorf("create %d: %v", i, err)
				return
			}
			out, _ := res.Output.(contact.OrganisationCreated)
			ids[i] = out.ID
		})
	}
	wg.Wait()
	for i := range n {
		if ids[i] != ids[0] {
			t.Errorf("create %d gave %s, want %s", i, ids[i], ids[0])
		}
	}

	mustRun[contact.UpdatedOrganisation](t, e, c.owner, "organisation.delete", contact.OrganisationInput{OrganisationID: acme.ID})
	_, err := e.run(c.owner, "organisation.create", contact.CreateOrganisationInput{Name: "Acme", Domains: []string{"acme.example"}})
	wantError(t, err, contact.ErrOrganisationDeleted)
	if !strings.Contains(err.Error(), acme.ID.String()) {
		t.Errorf("the refusal %v does not name the deleted organisation", err)
	}
}

// R-3.3.3: organisation.update changes the fields given at the version read; a domain another
// organisation has is 409 organisation_domain_taken; a deleted one is not changed until restored.
func TestUpdateOrganisation(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	o := e.newOrganisation(t, c.owner, "Acme", "acme.example")
	e.newOrganisation(t, c.owner, "Globex", "globex.example")
	out := mustRun[contact.UpdatedOrganisation](t, e, c.member, "organisation.update", contact.UpdateOrganisationInput{
		OrganisationID: o.ID, Name: ptr("Acme AG"), City: ptr(" Basel "), Size: ptr("11-50"), Country: ptr("ch"),
		Domains: []string{"acme.example", "acme-group.example"},
	}, 1)
	fields := []string{}
	for _, ch := range out.Changes {
		fields = append(fields, ch.Field)
	}
	if want := []string{"name", "city", "country", "size", "domains"}; !slices.Equal(fields, want) {
		t.Errorf("changes %v, want %v", fields, want)
	}
	if out.Version != 2 || out.City != "Basel" || len(out.Domains) != 2 {
		t.Errorf("updated %+v", out.Organisation)
	}
	cleared := mustRun[contact.UpdatedOrganisation](t, e, c.member, "organisation.update", contact.UpdateOrganisationInput{OrganisationID: o.ID, Size: ptr(""), City: ptr("")})
	if cleared.Size != "" || cleared.City != "" || len(cleared.Changes) != 2 {
		t.Errorf("cleared %+v", cleared)
	}
	_, err := e.run(c.member, "organisation.update", contact.UpdateOrganisationInput{OrganisationID: o.ID, Name: ptr("X")}, 1)
	wantError(t, err, command.ErrConflict)
	_, err = e.run(c.member, "organisation.update", contact.UpdateOrganisationInput{OrganisationID: o.ID, Domains: []string{"www.globex.example"}})
	wantError(t, err, contact.ErrOrganisationDomainTaken)
	_, err = e.run(c.member, "organisation.update", contact.UpdateOrganisationInput{OrganisationID: uuid.Must(uuid.NewV7()), Name: ptr("X")})
	wantError(t, err, contact.ErrOrganisationNotFound)
	_, err = e.run(c.member, "organisation.update", contact.UpdateOrganisationInput{OrganisationID: o.ID, Size: ptr("lots")})
	wantError(t, err, invalid)

	del := mustRun[contact.UpdatedOrganisation](t, e, c.member, "organisation.delete", contact.OrganisationInput{OrganisationID: o.ID})
	if del.DeletedAt == nil || len(del.Changes) != 1 {
		t.Errorf("deleted %+v", del)
	}
	_, err = e.run(c.member, "organisation.update", contact.UpdateOrganisationInput{OrganisationID: o.ID, Name: ptr("X")})
	wantError(t, err, contact.ErrOrganisationDeleted)
	if got := e.organisations(t, c.member, &contact.Filter{}); len(got) != 1 || got[0].Name != "Globex" {
		t.Errorf("list without the deleted one: %+v", got)
	}
	res := mustRun[contact.UpdatedOrganisation](t, e, c.member, "organisation.restore", contact.OrganisationInput{OrganisationID: o.ID})
	if res.DeletedAt != nil || len(res.Changes) != 1 {
		t.Errorf("restored %+v", res)
	}
	if again := mustRun[contact.UpdatedOrganisation](t, e, c.member, "organisation.restore", contact.OrganisationInput{OrganisationID: o.ID}); len(again.Changes) != 0 {
		t.Errorf("restored again %+v", again)
	}
}

// R-3.3.6: the organisations list filters by name or domain and country; an organisation's page shows
// it, deleted or not, with the people who work for it.
func TestListOrganisations(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	acme := e.newOrganisation(t, c.owner, "Acme", "acme.example")
	mustRun[contact.OrganisationCreated](t, e, c.owner, "organisation.create", contact.CreateOrganisationInput{Name: "Brick & Co", Country: "GB", Domains: []string{"acmebricks.example"}})
	e.newOrganisation(t, c.owner, "Cogs")
	names := func(os []contact.Organisation) []string {
		out := make([]string, len(os))
		for i := range os {
			out[i] = os[i].Name
		}
		return out
	}
	if got := names(e.organisations(t, c.member, &contact.Filter{Q: "acme"})); !slices.Equal(got, []string{"Acme", "Brick & Co"}) {
		t.Errorf("q: %v", got)
	}
	if got := names(e.organisations(t, c.member, &contact.Filter{Country: "gb"})); !slices.Equal(got, []string{"Brick & Co"}) {
		t.Errorf("country: %v", got)
	}
	anna := e.newPerson(t, c.owner, "Anna")
	bob := e.newPerson(t, c.owner, "Bob")
	for _, p := range []contact.Person{anna, bob} {
		mustRun[contact.UpdatedPerson](t, e, c.owner, "person.link_organisation", contact.LinkOrganisationInput{PersonID: p.ID, OrganisationID: acme.ID})
	}
	mustRun[contact.UpdatedPerson](t, e, c.owner, "person.delete", contact.PersonInput{PersonID: bob.ID})
	detail, err := e.reader.Organisation(context.Background(), c.member, acme.ID)
	if err != nil || detail.PeopleCount != 1 || len(detail.People) != 1 || detail.People[0].Name != "Anna" || !detail.People[0].Primary {
		t.Errorf("detail %+v %v", detail, err)
	}
	if !slices.Equal(detail.Domains, []string{"acme.example"}) {
		t.Errorf("domains %v", detail.Domains)
	}
	_, err = e.reader.Organisation(context.Background(), c.member, uuid.Must(uuid.NewV7()))
	wantError(t, err, contact.ErrOrganisationNotFound)
}
