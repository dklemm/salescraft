package contact_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/customfield"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// R-3.3.1: a person is created with their fields normalised, owned by the member who created them,
// attributed to them, with one event naming the person.
func TestCreatePerson(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	out := mustRun[contact.PersonCreated](t, e, c.member, "person.create", contact.CreatePersonInput{
		Name: "  Anna Berg ", Title: " CTO ", Emails: []string{" Anna@Example.COM", "anna.berg@bücher.example", "anna@example.com"},
		Phones: []contact.Phone{{Label: " mobile ", Number: " +41 79 123 45 67 "}}, Country: "ch",
	})
	p := out.Person
	if !out.Created || p.Name != "Anna Berg" || p.Title != "CTO" || p.Country != "CH" || p.Version != 1 {
		t.Errorf("person %+v created %v", p, out.Created)
	}
	if want := []string{"anna@example.com", "anna.berg@xn--bcher-kva.example"}; !slices.Equal(p.Emails, want) {
		t.Errorf("emails %v, want %v (normalised, repeats dropped, in order)", p.Emails, want)
	}
	if len(p.Phones) != 1 || p.Phones[0] != (contact.Phone{Label: "mobile", Number: "+41 79 123 45 67"}) {
		t.Errorf("phones %+v", p.Phones)
	}
	if p.OwnerID == nil || *p.OwnerID != c.member.ID {
		t.Errorf("owner %v, want the member who created them", p.OwnerID)
	}
	if p.CreatedBy.Kind != command.ActorUser || p.CreatedBy.ID == nil || *p.CreatedBy.ID != c.member.ID {
		t.Errorf("created by %+v", p.CreatedBy)
	}
	if p.Custom == nil || p.Relationships == nil || p.Organisations == nil {
		t.Errorf("lists and objects are never null: %+v", p)
	}
	if cmd, ents := e.lastEvent(t, c.ws); cmd != "person.create" || len(ents) != 1 || ents[0].Type != "person" || ents[0].ID != p.ID {
		t.Errorf("event %s %+v", cmd, ents)
	}
	if got := e.person(t, c.owner, p.ID); got.Name != p.Name || !slices.Equal(got.Emails, p.Emails) {
		t.Errorf("read back %+v", got)
	}

	// An agent's person has no owner (agents never own records) and is attributed to the agent.
	bot := agent(c.ws)
	q := mustRun[contact.PersonCreated](t, e, bot, "person.create", contact.CreatePersonInput{Name: "Quentin"}).Person
	if q.OwnerID != nil || q.CreatedBy.Kind != command.ActorAgent || *q.CreatedBy.ID != bot.ID {
		t.Errorf("agent's person %+v", q)
	}
	if q.Emails == nil || q.Phones == nil || len(q.Emails) != 0 {
		t.Errorf("no emails: %+v", q)
	}
}

// R-3.3.1: input that is not a person's is refused, and writes nothing.
func TestCreatePersonRefusals(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	many := make([]string, contact.MaxEmails+1)
	for i := range many {
		many[i] = "p" + strings.Repeat("x", i) + "@example.com"
	}
	for name, in := range map[string]contact.CreatePersonInput{
		"blank name":     {Name: "  "},
		"long name":      {Name: strings.Repeat("a", contact.MaxName+1)},
		"bad email":      {Name: "A", Emails: []string{"anna at example.com"}},
		"display name":   {Name: "A", Emails: []string{"Anna <anna@example.com>"}},
		"unknown":        {Name: "A", Country: "UK"},
		"too many":       {Name: "A", Emails: many},
		"phone":          {Name: "A", Phones: []contact.Phone{{Number: "call me"}}},
		"blank phone":    {Name: "A", Phones: []contact.Phone{{Number: " "}}},
		"title":          {Name: "A", Title: "a\nb"},
		"unknown custom": {Name: "A", Custom: contact.Custom{"nope": json.RawMessage(`"x"`)}},
	} {
		_, err := e.run(c.owner, "person.create", in)
		if !errors.Is(err, invalid) {
			t.Errorf("%s: %v, want invalid_input", name, err)
		}
	}
	if n := e.count(t, c.ws, "people"); n != 0 {
		t.Errorf("%d people written", n)
	}
}

// R-3.3.2: an address the workspace has, whatever its case, gives that person back unchanged instead
// of a second one; a deleted person's address is 409 person_deleted naming them.
func TestCreatePersonDedupe(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	anna := e.newPerson(t, c.owner, "Anna", "anna@example.com", "anna@work.example")
	again := mustRun[contact.PersonCreated](t, e, c.member, "person.create", contact.CreatePersonInput{
		Name: "Someone else", Emails: []string{"new@example.com", "ANNA@WORK.EXAMPLE"}, Title: "ignored",
	})
	if again.Created || again.ID != anna.ID || again.Name != "Anna" || again.Version != anna.Version {
		t.Errorf("dedupe hit %+v, want Anna unchanged with created false", again)
	}
	if n := e.count(t, c.ws, "people"); n != 1 {
		t.Errorf("%d people, want 1", n)
	}
	mustRun[contact.UpdatedPerson](t, e, c.owner, "person.delete", contact.PersonInput{PersonID: anna.ID})
	_, err := e.run(c.owner, "person.create", contact.CreatePersonInput{Name: "Anna", Emails: []string{"anna@example.com"}})
	wantError(t, err, contact.ErrPersonDeleted)
	if !strings.Contains(err.Error(), anna.ID.String()) {
		t.Errorf("the refusal %v does not name the deleted person", err)
	}
}

// R-3.3.2: two people created at once with the same address make one person; the other create gets
// them back.
func TestCreatePersonDedupeConcurrently(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	const n = 6
	ids := make([]uuid.UUID, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			res, err := e.run(c.owner, "person.create", contact.CreatePersonInput{Name: "Anna", Emails: []string{"anna@example.com"}})
			errs[i] = err
			if err == nil {
				out, _ := res.Output.(contact.PersonCreated)
				ids[i] = out.ID
			}
		})
	}
	wg.Wait()
	for i := range n {
		if errs[i] != nil || ids[i] != ids[0] {
			t.Errorf("create %d: %v %s, want %s", i, errs[i], ids[i], ids[0])
		}
	}
	if got := e.count(t, c.ws, "people"); got != 1 {
		t.Errorf("%d people, want 1", got)
	}
}

// R-3.3.1: person.update changes the fields given at the version read and answers what changed; an
// address another person has is 409 person_email_taken.
func TestUpdatePerson(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	p := e.newPerson(t, c.owner, "Anna", "anna@example.com")
	e.newPerson(t, c.owner, "Bob", "bob@example.com")

	out := mustRun[contact.UpdatedPerson](t, e, c.member, "person.update", contact.UpdatePersonInput{
		PersonID: p.ID, Name: ptr(" Anna Berg "), Title: ptr("CEO"), Country: ptr("de"),
		Emails: []string{"Anna.Berg@Example.com", "anna@example.com"}, Phones: []contact.Phone{{Number: "+49 30 1234"}},
	}, 1)
	fields := map[string]bool{}
	for _, ch := range out.Changes {
		fields[ch.Field] = true
	}
	for _, f := range []string{"name", "title", "country", "emails", "phones"} {
		if !fields[f] {
			t.Errorf("no change of %s in %+v", f, out.Changes)
		}
	}
	if out.Version != 2 || out.Name != "Anna Berg" || out.Country != "DE" || !slices.Equal(out.Emails, []string{"anna.berg@example.com", "anna@example.com"}) {
		t.Errorf("updated %+v", out.Person)
	}

	// The same values again change nothing, not even the version.
	same := mustRun[contact.UpdatedPerson](t, e, c.member, "person.update", contact.UpdatePersonInput{PersonID: p.ID, Title: ptr("CEO"), Emails: out.Emails})
	if len(same.Changes) != 0 || same.Version != 2 {
		t.Errorf("no-op update %+v", same)
	}
	// Only the addresses: a new version.
	only := mustRun[contact.UpdatedPerson](t, e, c.member, "person.update", contact.UpdatePersonInput{PersonID: p.ID, Emails: []string{}})
	if len(only.Changes) != 1 || only.Version != 3 || len(only.Emails) != 0 {
		t.Errorf("emails removed %+v", only)
	}

	_, err := e.run(c.member, "person.update", contact.UpdatePersonInput{PersonID: p.ID, Title: ptr("CFO")}, 1)
	wantError(t, err, command.ErrConflict)
	_, err = e.run(c.member, "person.update", contact.UpdatePersonInput{PersonID: p.ID, Emails: []string{"BOB@example.com"}})
	wantError(t, err, contact.ErrPersonEmailTaken)
	_, err = e.run(c.member, "person.update", contact.UpdatePersonInput{PersonID: uuid.Must(uuid.NewV7()), Title: ptr("x")})
	wantError(t, err, contact.ErrPersonNotFound)
	_, err = e.run(c.member, "person.update", contact.UpdatePersonInput{PersonID: p.ID, Country: ptr("XX")})
	wantError(t, err, invalid)
	// "" clears a text field.
	cleared := mustRun[contact.UpdatedPerson](t, e, c.member, "person.update", contact.UpdatePersonInput{PersonID: p.ID, Title: ptr(""), Country: ptr("")})
	if cleared.Title != "" || cleared.Country != "" || len(cleared.Changes) != 2 {
		t.Errorf("cleared %+v", cleared)
	}
}

// R-3.3.1: a deleted person leaves the lists (unless asked for), keeps their page, is not changed and
// can be restored; deleting or restoring twice changes nothing.
func TestDeleteAndRestorePerson(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	p := e.newPerson(t, c.owner, "Anna", "anna@example.com")
	del := mustRun[contact.UpdatedPerson](t, e, c.member, "person.delete", contact.PersonInput{PersonID: p.ID}, 1)
	if del.DeletedAt == nil || len(del.Changes) != 1 || del.Changes[0].Field != "deletedAt" || del.Version != 2 {
		t.Errorf("deleted %+v", del)
	}
	if again := mustRun[contact.UpdatedPerson](t, e, c.member, "person.delete", contact.PersonInput{PersonID: p.ID}); len(again.Changes) != 0 || again.Version != 2 {
		t.Errorf("deleted again %+v", again)
	}
	if got := e.people(t, c.member, &contact.Filter{}); len(got) != 0 {
		t.Errorf("a deleted person is listed: %+v", got)
	}
	if got := e.people(t, c.member, &contact.Filter{Deleted: true}); len(got) != 1 || got[0].DeletedAt == nil {
		t.Errorf("deleted=true: %+v", got)
	}
	if got := e.person(t, c.member, p.ID); got.DeletedAt == nil {
		t.Errorf("the page of a deleted person: %+v", got)
	}
	_, err := e.run(c.member, "person.update", contact.UpdatePersonInput{PersonID: p.ID, Name: ptr("B")})
	wantError(t, err, contact.ErrPersonDeleted)

	res := mustRun[contact.UpdatedPerson](t, e, c.member, "person.restore", contact.PersonInput{PersonID: p.ID})
	if res.DeletedAt != nil || len(res.Changes) != 1 {
		t.Errorf("restored %+v", res)
	}
	if again := mustRun[contact.UpdatedPerson](t, e, c.member, "person.restore", contact.PersonInput{PersonID: p.ID}); len(again.Changes) != 0 {
		t.Errorf("restored again %+v", again)
	}
	_, err = e.run(c.member, "person.delete", contact.PersonInput{PersonID: uuid.Must(uuid.NewV7())})
	wantError(t, err, contact.ErrPersonNotFound)
}

// R-3.3.5: an owner is a member of the workspace; the nil id removes the owner; a member removed from
// the workspace leaves their records unowned.
func TestPersonOwner(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	p := mustRun[contact.PersonCreated](t, e, c.owner, "person.create", contact.CreatePersonInput{Name: "Anna", OwnerID: &c.member.ID}).Person
	if p.OwnerID == nil || *p.OwnerID != c.member.ID {
		t.Fatalf("owner %v", p.OwnerID)
	}
	stranger := uuid.Must(uuid.NewV7())
	_, err := e.run(c.owner, "person.create", contact.CreatePersonInput{Name: "Bob", OwnerID: &stranger})
	wantError(t, err, contact.ErrOwnerNotMember)
	_, err = e.run(c.owner, "person.update", contact.UpdatePersonInput{PersonID: p.ID, OwnerID: &stranger})
	wantError(t, err, contact.ErrOwnerNotMember)

	out := mustRun[contact.UpdatedPerson](t, e, c.owner, "person.update", contact.UpdatePersonInput{PersonID: p.ID, OwnerID: &uuid.Nil})
	if out.OwnerID != nil || len(out.Changes) != 1 || out.Changes[0].Field != "ownerId" || out.Changes[0].To != nil {
		t.Errorf("owner removed %+v", out)
	}
	mustRun[contact.UpdatedPerson](t, e, c.owner, "person.update", contact.UpdatePersonInput{PersonID: p.ID, OwnerID: &c.member.ID})

	err = e.store.WithTenant(context.Background(), c.ws, func(_ *db.Queries, tx pgx.Tx) error {
		_, xerr := tx.Exec(context.Background(), "DELETE FROM memberships WHERE user_id = $1", c.member.ID)
		return xerr
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := e.person(t, c.owner, p.ID); got.OwnerID != nil {
		t.Errorf("owner %v after the member left", got.OwnerID)
	}
}

// R-3.3.7: person.link_organisation links a person to the organisations they work for: the first is
// their main one, primary moves it, a job title per link; the person's version changes with them.
func TestLinkOrganisations(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	p := e.newPerson(t, c.owner, "Anna")
	acme := e.newOrganisation(t, c.owner, "Acme", "acme.example")
	globex := e.newOrganisation(t, c.owner, "Globex")

	out := mustRun[contact.UpdatedPerson](t, e, c.member, "person.link_organisation",
		contact.LinkOrganisationInput{PersonID: p.ID, OrganisationID: acme.ID, JobTitle: ptr(" CTO ")}, 1)
	if out.Version != 2 || len(out.Organisations) != 1 || out.Organisations[0] != (contact.PersonOrganisation{OrganisationID: acme.ID, Name: "Acme", JobTitle: "CTO", Primary: true}) {
		t.Errorf("linked %+v", out)
	}
	if len(out.Changes) != 1 || out.Changes[0].Field != "organisations" {
		t.Errorf("changes %+v", out.Changes)
	}
	if cmd, ents := e.lastEvent(t, c.ws); cmd != "person.link_organisation" || len(ents) != 2 || ents[1].ID != acme.ID {
		t.Errorf("event %s %+v", cmd, ents)
	}
	out = mustRun[contact.UpdatedPerson](t, e, c.member, "person.link_organisation", contact.LinkOrganisationInput{PersonID: p.ID, OrganisationID: globex.ID})
	if len(out.Organisations) != 2 || !out.Organisations[0].Primary || out.Organisations[1].Primary {
		t.Errorf("a second link is not the main one: %+v", out.Organisations)
	}
	out = mustRun[contact.UpdatedPerson](t, e, c.member, "person.link_organisation", contact.LinkOrganisationInput{PersonID: p.ID, OrganisationID: globex.ID, Primary: ptr(true)})
	if out.Organisations[0].OrganisationID != globex.ID || !out.Organisations[0].Primary || out.Organisations[1].Primary || out.Organisations[1].JobTitle != "CTO" {
		t.Errorf("main organisation moved: %+v", out.Organisations)
	}
	again := mustRun[contact.UpdatedPerson](t, e, c.member, "person.link_organisation", contact.LinkOrganisationInput{PersonID: p.ID, OrganisationID: globex.ID})
	if len(again.Changes) != 0 || again.Version != out.Version {
		t.Errorf("linking again changed %+v", again)
	}
	_, err := e.run(c.member, "person.link_organisation", contact.LinkOrganisationInput{PersonID: p.ID, OrganisationID: acme.ID}, 1)
	wantError(t, err, command.ErrConflict)
	_, err = e.run(c.member, "person.link_organisation", contact.LinkOrganisationInput{PersonID: p.ID, OrganisationID: uuid.Must(uuid.NewV7())})
	wantError(t, err, contact.ErrOrganisationNotFound)

	// An organisation's page lists its people.
	detail, err := e.reader.Organisation(context.Background(), c.member, acme.ID)
	if err != nil || detail.PeopleCount != 1 || len(detail.People) != 1 || detail.People[0].PersonID != p.ID || detail.People[0].JobTitle != "CTO" {
		t.Errorf("organisation's people %+v %v", detail, err)
	}
	// With the person's version, for If-Match from the organisation's page (R-5.1.10).
	now, readErr := e.reader.Person(context.Background(), c.member, p.ID)
	if readErr != nil || len(detail.People) != 1 || detail.People[0].Version != now.Version {
		t.Errorf("listed person's version %+v, the person's %d %v", detail.People, now.Version, readErr)
	}

	un := mustRun[contact.UpdatedPerson](t, e, c.member, "person.unlink_organisation", contact.UnlinkOrganisationInput{PersonID: p.ID, OrganisationID: acme.ID})
	if len(un.Organisations) != 1 || un.Organisations[0].OrganisationID != globex.ID || len(un.Changes) != 1 {
		t.Errorf("unlinked %+v", un)
	}
	if again := mustRun[contact.UpdatedPerson](t, e, c.member, "person.unlink_organisation", contact.UnlinkOrganisationInput{PersonID: p.ID, OrganisationID: acme.ID}); len(again.Changes) != 0 {
		t.Errorf("unlinking again changed %+v", again)
	}
	_, err = e.run(c.member, "person.unlink_organisation", contact.UnlinkOrganisationInput{PersonID: p.ID, OrganisationID: uuid.Must(uuid.NewV7())})
	wantError(t, err, contact.ErrOrganisationNotFound)

	// A deleted organisation is not linked, and leaves the person's organisations.
	mustRun[contact.UpdatedOrganisation](t, e, c.member, "organisation.delete", contact.OrganisationInput{OrganisationID: acme.ID})
	_, err = e.run(c.member, "person.link_organisation", contact.LinkOrganisationInput{PersonID: p.ID, OrganisationID: acme.ID})
	wantError(t, err, contact.ErrOrganisationDeleted)
	mustRun[contact.UpdatedOrganisation](t, e, c.member, "organisation.delete", contact.OrganisationInput{OrganisationID: globex.ID})
	if got := e.person(t, c.member, p.ID); len(got.Organisations) != 0 {
		t.Errorf("a deleted organisation is shown: %+v", got.Organisations)
	}

	// person.create links the new person to their organisation, as their main one.
	initech := e.newOrganisation(t, c.owner, "Initech")
	q := mustRun[contact.PersonCreated](t, e, c.member, "person.create", contact.CreatePersonInput{Name: "Quinn", OrganisationID: &initech.ID})
	if len(q.Organisations) != 1 || !q.Organisations[0].Primary {
		t.Errorf("created with an organisation: %+v", q.Organisations)
	}
	_, err = e.run(c.member, "person.create", contact.CreatePersonInput{Name: "Rita", OrganisationID: &acme.ID})
	wantError(t, err, contact.ErrOrganisationDeleted)
}

// R-3.3.1 and R-3.8.6: a person's custom values are validated against the person fields: required on
// create, merged on update (null clears), references to a live person only.
func TestPersonCustomValues(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	mustRun[customfield.CustomField](t, e, c.owner, "custom_field.create", customfield.CreateCustomFieldInput{
		EntityType: customfield.EntityPerson, Key: "linkedin", Label: "LinkedIn", Type: customfield.TypeURL, Required: true,
	})
	mustRun[customfield.CustomField](t, e, c.owner, "custom_field.create", customfield.CreateCustomFieldInput{
		EntityType: customfield.EntityPerson, Key: "referred_by", Label: "Referred by", Type: customfield.TypePersonRef,
	})
	_, err := e.run(c.member, "person.create", contact.CreatePersonInput{Name: "Anna"})
	wantError(t, err, invalid)
	ref := e.person(t, c.member, mustRun[contact.PersonCreated](t, e, c.member, "person.create", contact.CreatePersonInput{
		Name: "Ref", Custom: contact.Custom{"linkedin": json.RawMessage(`"https://example.com/ref"`)},
	}).ID)
	p := mustRun[contact.PersonCreated](t, e, c.member, "person.create", contact.CreatePersonInput{
		Name: "Anna", Custom: contact.Custom{"linkedin": json.RawMessage(`" https://example.com/anna "`), "referred_by": json.RawMessage(`"` + ref.ID.String() + `"`)},
	}).Person
	if string(p.Custom["linkedin"]) != `"https://example.com/anna"` || string(p.Custom["referred_by"]) != `"`+ref.ID.String()+`"` {
		t.Errorf("custom %v", p.Custom)
	}
	out := mustRun[contact.UpdatedPerson](t, e, c.member, "person.update", contact.UpdatePersonInput{PersonID: p.ID, Custom: contact.Custom{"referred_by": json.RawMessage(`null`)}})
	if _, has := out.Custom["referred_by"]; has || len(out.Changes) != 1 || out.Changes[0].Field != "custom.referred_by" {
		t.Errorf("cleared %+v", out)
	}
	_, err = e.run(c.member, "person.update", contact.UpdatePersonInput{PersonID: p.ID, Custom: contact.Custom{"linkedin": json.RawMessage(`null`)}})
	wantError(t, err, invalid)

	// A reference to a deleted person is refused.
	mustRun[contact.UpdatedPerson](t, e, c.member, "person.delete", contact.PersonInput{PersonID: ref.ID})
	_, err = e.run(c.member, "person.update", contact.UpdatePersonInput{PersonID: p.ID, Custom: contact.Custom{"referred_by": json.RawMessage(`"` + ref.ID.String() + `"`)}})
	wantError(t, err, invalid)
	if !strings.Contains(err.Error(), "custom.referred_by") {
		t.Errorf("the refusal %v does not name the field", err)
	}
}

// R-3.3.6: the people list filters by name or address, owner and country, and pages by name.
func TestListPeople(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	mustRun[contact.PersonCreated](t, e, c.owner, "person.create", contact.CreatePersonInput{Name: "Carla", Country: "it", OwnerID: &c.member.ID})
	e.newPerson(t, c.owner, "anna", "zed@example.com")
	e.newPerson(t, c.owner, "Bruno", "bruno_100%@example.com")
	e.newPerson(t, c.owner, "Dora", "dora@annapolis.example")
	names := func(ps []contact.Person) []string {
		out := make([]string, len(ps))
		for i := range ps {
			out[i] = ps[i].Name
		}
		return out
	}
	for name, tt := range map[string]struct {
		f    contact.Filter
		want []string
	}{
		"all, by name whatever the case": {contact.Filter{}, []string{"anna", "Bruno", "Carla", "Dora"}},
		"name or email":                  {contact.Filter{Q: "ANNA"}, []string{"anna", "Dora"}},
		"like characters are literal":    {contact.Filter{Q: "_100%"}, []string{"Bruno"}},
		"no match":                       {contact.Filter{Q: "%"}, []string{"Bruno"}},
		"owner":                          {contact.Filter{Owner: c.member.ID}, []string{"Carla"}},
		"country":                        {contact.Filter{Country: "it"}, []string{"Carla"}},
	} {
		if got := names(e.people(t, c.member, &tt.f)); !slices.Equal(got, tt.want) {
			t.Errorf("%s: %v, want %v", name, got, tt.want)
		}
	}
	// Pages of two: the reader answers one more, the next page starts after the last one shown.
	first, err := e.reader.People(context.Background(), c.member, &contact.Filter{}, nil, 2)
	if err != nil || len(first) != 3 {
		t.Fatalf("first page %v %v", names(first), err)
	}
	after := contact.CursorOf(first[1].Name, first[1].ID)
	second, err := e.reader.People(context.Background(), c.member, &contact.Filter{}, &after, 2)
	if err != nil || !slices.Equal(names(second), []string{"Carla", "Dora"}) {
		t.Errorf("second page %v %v", names(second), err)
	}
	_, err = e.reader.Person(context.Background(), c.member, uuid.Must(uuid.NewV7()))
	wantError(t, err, contact.ErrPersonNotFound)
}
