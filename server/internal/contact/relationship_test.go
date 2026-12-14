package contact_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/customfield"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// R-3.3.4: a relationship gives a person or an organisation a standing with one line: prospect and
// cold unless chosen (docs/assumptions/crm-core.md#a10), owned by its creator, one per subject and
// line; its event names it in its line, and its subject.
func TestCreateRelationship(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	line := e.newLine(t, c.owner, "Consulting")
	p := e.newPerson(t, c.owner, "Anna")
	r := mustRun[contact.Relationship](t, e, c.member, "relationship.create", contact.CreateRelationshipInput{
		BusinessLineID: line, PersonID: &p.ID, Tags: []string{" vip ", "VIP", "Zürich"},
	})
	if r.Status != contact.StatusProspect || r.ContactBasis != contact.BasisCold || r.BusinessLineID != line || *r.PersonID != p.ID || r.OrganisationID != nil {
		t.Errorf("relationship %+v", r)
	}
	if !slices.Equal(r.Tags, []string{"vip", "Zürich"}) || r.OwnerID == nil || *r.OwnerID != c.member.ID {
		t.Errorf("tags %v owner %v", r.Tags, r.OwnerID)
	}
	cmd, ents := e.lastEvent(t, c.ws)
	if cmd != "relationship.create" || len(ents) != 2 || ents[0].BusinessLine == nil || *ents[0].BusinessLine != line || ents[1].ID != p.ID {
		t.Errorf("event %s %+v", cmd, ents)
	}
	if got := e.person(t, c.member, p.ID); len(got.Relationships) != 1 || got.Relationships[0].ID != r.ID {
		t.Errorf("the person's relationships %+v", got.Relationships)
	}

	_, err := e.run(c.member, "relationship.create", contact.CreateRelationshipInput{BusinessLineID: line, PersonID: &p.ID})
	wantError(t, err, contact.ErrRelationshipExists)
	if !strings.Contains(err.Error(), r.ID.String()) {
		t.Errorf("the refusal %v does not name the relationship", err)
	}

	o := e.newOrganisation(t, c.owner, "Acme")
	or := mustRun[contact.Relationship](t, e, c.member, "relationship.create", contact.CreateRelationshipInput{
		BusinessLineID: line, OrganisationID: &o.ID, Status: contact.StatusCustomer, ContactBasis: contact.BasisExistingCustomer,
	})
	if or.Status != contact.StatusCustomer || or.ContactBasis != contact.BasisExistingCustomer || or.PersonID != nil {
		t.Errorf("organisation's relationship %+v", or)
	}

	none := uuid.Must(uuid.NewV7())
	for name, tt := range map[string]struct {
		in   contact.CreateRelationshipInput
		want *command.Error
	}{
		"both subjects":   {contact.CreateRelationshipInput{BusinessLineID: line, PersonID: &p.ID, OrganisationID: &o.ID}, invalid},
		"no subject":      {contact.CreateRelationshipInput{BusinessLineID: line}, invalid},
		"status":          {contact.CreateRelationshipInput{BusinessLineID: line, PersonID: &p.ID, Status: "friend"}, invalid},
		"basis":           {contact.CreateRelationshipInput{BusinessLineID: line, PersonID: &p.ID, ContactBasis: "warm"}, invalid},
		"blank tag":       {contact.CreateRelationshipInput{BusinessLineID: line, PersonID: &p.ID, Tags: []string{" "}}, invalid},
		"long tag":        {contact.CreateRelationshipInput{BusinessLineID: line, PersonID: &p.ID, Tags: []string{strings.Repeat("t", contact.MaxTag+1)}}, invalid},
		"no line":         {contact.CreateRelationshipInput{BusinessLineID: none, PersonID: &p.ID}, pipeline.ErrBusinessLineNotFound},
		"no person":       {contact.CreateRelationshipInput{BusinessLineID: line, PersonID: &none}, contact.ErrPersonNotFound},
		"no organisation": {contact.CreateRelationshipInput{BusinessLineID: line, OrganisationID: &none}, contact.ErrOrganisationNotFound},
		"owner not member": {
			contact.CreateRelationshipInput{BusinessLineID: line, OrganisationID: ptr(e.newOrganisation(t, c.owner, "X").ID), OwnerID: &none},
			contact.ErrOwnerNotMember,
		},
	} {
		_, rerr := e.run(c.member, "relationship.create", tt.in)
		if rerr == nil || !strings.Contains(rerr.Error(), tt.want.Code) {
			t.Errorf("%s: %v, want %s", name, rerr, tt.want.Code)
		}
	}

	// A deleted person gets no relationship.
	mustRun[contact.UpdatedPerson](t, e, c.member, "person.delete", contact.PersonInput{PersonID: p.ID})
	other := e.newLine(t, c.owner, "Product")
	_, err = e.run(c.member, "relationship.create", contact.CreateRelationshipInput{BusinessLineID: other, PersonID: &p.ID})
	wantError(t, err, contact.ErrPersonDeleted)
}

// R-3.3.5: a relationship's owner is a member with access to its line.
func TestRelationshipOwner(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	consulting := e.newLine(t, c.owner, "Consulting")
	product := e.newLine(t, c.owner, "Product")
	pia := e.member(t, c.ws, command.RoleMember, product) // only Product
	p := e.newPerson(t, c.owner, "Anna")
	_, err := e.run(c.owner, "relationship.create", contact.CreateRelationshipInput{BusinessLineID: consulting, PersonID: &p.ID, OwnerID: &pia.ID})
	wantError(t, err, contact.ErrOwnerNoLineAccess)
	r := mustRun[contact.Relationship](t, e, c.owner, "relationship.create", contact.CreateRelationshipInput{BusinessLineID: product, PersonID: &p.ID, OwnerID: &pia.ID})
	if *r.OwnerID != pia.ID {
		t.Errorf("owner %v", r.OwnerID)
	}
	// Pia creates in her line: she owns it. An agent's relationship has no owner.
	o := e.newOrganisation(t, c.owner, "Acme")
	if mine := mustRun[contact.Relationship](t, e, pia, "relationship.create", contact.CreateRelationshipInput{BusinessLineID: product, OrganisationID: &o.ID}); *mine.OwnerID != pia.ID {
		t.Errorf("creator's ownership %v", mine.OwnerID)
	}
	if bots := mustRun[contact.Relationship](t, e, agent(c.ws), "relationship.create", contact.CreateRelationshipInput{BusinessLineID: consulting, OrganisationID: &o.ID}); bots.OwnerID != nil {
		t.Errorf("an agent owns %v", bots.OwnerID)
	}
	_, err = e.run(c.owner, "relationship.update", contact.UpdateRelationshipInput{RelationshipID: r.ID, OwnerID: &c.member.ID})
	if err != nil {
		t.Fatal(err)
	}
	out := mustRun[contact.UpdatedRelationship](t, e, c.owner, "relationship.update", contact.UpdateRelationshipInput{RelationshipID: r.ID, OwnerID: &uuid.Nil})
	if out.OwnerID != nil || len(out.Changes) != 1 {
		t.Errorf("owner removed %+v", out)
	}
}

// R-3.3.4: relationship.update changes the fields given at the version read; relationship.delete takes
// the subject out of the line, after which it may be added again.
func TestUpdateAndDeleteRelationship(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	line := e.newLine(t, c.owner, "Consulting")
	p := e.newPerson(t, c.owner, "Anna")
	r := mustRun[contact.Relationship](t, e, c.member, "relationship.create", contact.CreateRelationshipInput{BusinessLineID: line, PersonID: &p.ID, Tags: []string{"a"}})

	out := mustRun[contact.UpdatedRelationship](t, e, c.member, "relationship.update", contact.UpdateRelationshipInput{
		RelationshipID: r.ID, Status: contact.StatusDoNotContact, ContactBasis: contact.BasisConsent, Tags: []string{"b", "a"},
	}, 1)
	fields := []string{}
	for _, ch := range out.Changes {
		fields = append(fields, ch.Field)
	}
	if !slices.Equal(fields, []string{"status", "contactBasis", "tags"}) || out.Version != 2 || out.Status != contact.StatusDoNotContact {
		t.Errorf("updated %+v", out)
	}
	if cmd, ents := e.lastEvent(t, c.ws); cmd != "relationship.update" || *ents[0].BusinessLine != line {
		t.Errorf("event %s %+v", cmd, ents)
	}
	same := mustRun[contact.UpdatedRelationship](t, e, c.member, "relationship.update", contact.UpdateRelationshipInput{RelationshipID: r.ID, Tags: []string{"B", "a"}})
	if len(same.Changes) != 1 || !slices.Equal(same.Tags, []string{"B", "a"}) {
		t.Errorf("a tag's case is a change: %+v", same)
	}
	_, err := e.run(c.member, "relationship.update", contact.UpdateRelationshipInput{RelationshipID: r.ID, Status: contact.StatusActive}, 1)
	wantError(t, err, command.ErrConflict)
	_, err = e.run(c.member, "relationship.update", contact.UpdateRelationshipInput{RelationshipID: uuid.Must(uuid.NewV7()), Status: contact.StatusActive})
	wantError(t, err, contact.ErrRelationshipNotFound)

	del := mustRun[contact.UpdatedRelationship](t, e, c.member, "relationship.delete", contact.DeleteRelationshipInput{RelationshipID: r.ID})
	if del.DeletedAt == nil || len(del.Changes) != 1 {
		t.Errorf("deleted %+v", del)
	}
	if got := e.person(t, c.member, p.ID); len(got.Relationships) != 0 {
		t.Errorf("a deleted relationship is shown: %+v", got.Relationships)
	}
	_, err = e.run(c.member, "relationship.update", contact.UpdateRelationshipInput{RelationshipID: r.ID, Status: contact.StatusActive})
	wantError(t, err, contact.ErrRelationshipNotFound)
	_, err = e.run(c.member, "relationship.delete", contact.DeleteRelationshipInput{RelationshipID: r.ID})
	wantError(t, err, contact.ErrRelationshipNotFound)
	again := mustRun[contact.Relationship](t, e, c.member, "relationship.create", contact.CreateRelationshipInput{BusinessLineID: line, PersonID: &p.ID})
	if again.ID == r.ID || again.Status != contact.StatusProspect {
		t.Errorf("added again %+v", again)
	}

	// A deleted person's relationships are not changed.
	mustRun[contact.UpdatedPerson](t, e, c.member, "person.delete", contact.PersonInput{PersonID: p.ID})
	_, err = e.run(c.member, "relationship.update", contact.UpdateRelationshipInput{RelationshipID: again.ID, Status: contact.StatusActive})
	wantError(t, err, contact.ErrPersonDeleted)
}

// R-3.3.4 and R-3.2.1: the relationships of an archived line are not added to or changed until it is
// restored.
func TestRelationshipsOfAnArchivedLine(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	line := e.newLine(t, c.owner, "Consulting")
	p := e.newPerson(t, c.owner, "Anna")
	o := e.newOrganisation(t, c.owner, "Acme")
	r := mustRun[contact.Relationship](t, e, c.member, "relationship.create", contact.CreateRelationshipInput{BusinessLineID: line, PersonID: &p.ID})
	mustRun[workspace.UpdatedBusinessLine](t, e, c.owner, "business_line.archive", workspace.BusinessLineInput{BusinessLineID: line})
	_, err := e.run(c.member, "relationship.create", contact.CreateRelationshipInput{BusinessLineID: line, OrganisationID: &o.ID})
	wantError(t, err, pipeline.ErrBusinessLineArchived)
	_, err = e.run(c.member, "relationship.update", contact.UpdateRelationshipInput{RelationshipID: r.ID, Status: contact.StatusActive})
	wantError(t, err, pipeline.ErrBusinessLineArchived)
	_, err = e.run(c.member, "relationship.delete", contact.DeleteRelationshipInput{RelationshipID: r.ID})
	wantError(t, err, pipeline.ErrBusinessLineArchived)
	mustRun[workspace.UpdatedBusinessLine](t, e, c.owner, "business_line.restore", workspace.BusinessLineInput{BusinessLineID: line})
	mustRun[contact.UpdatedRelationship](t, e, c.member, "relationship.update", contact.UpdateRelationshipInput{RelationshipID: r.ID, Status: contact.StatusActive})
}

// R-3.3.4 and R-3.8.6: a relationship's custom values are the relationship fields of the workspace and
// of its own line; another line's field is refused, a required one is needed on create.
func TestRelationshipCustomValues(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	consulting := e.newLine(t, c.owner, "Consulting")
	product := e.newLine(t, c.owner, "Product")
	mustRun[customfield.CustomField](t, e, c.owner, "custom_field.create", customfield.CreateCustomFieldInput{
		EntityType: customfield.EntityRelationship, BusinessLineID: &consulting, Key: "rate_band", Label: "Rate band",
		Type: customfield.TypeSingleSelect, Options: []customfield.Option{{Key: "a", Label: "A"}, {Key: "b", Label: "B"}}, Required: true,
	})
	mustRun[customfield.CustomField](t, e, c.owner, "custom_field.create", customfield.CreateCustomFieldInput{
		EntityType: customfield.EntityRelationship, Key: "source", Label: "Source", Type: customfield.TypeText,
	})
	p := e.newPerson(t, c.owner, "Anna")
	_, err := e.run(c.member, "relationship.create", contact.CreateRelationshipInput{BusinessLineID: consulting, PersonID: &p.ID})
	wantError(t, err, invalid)
	r := mustRun[contact.Relationship](t, e, c.member, "relationship.create", contact.CreateRelationshipInput{
		BusinessLineID: consulting, PersonID: &p.ID, Custom: contact.Custom{"rate_band": json.RawMessage(`"a"`), "source": json.RawMessage(`" fair "`)},
	})
	if string(r.Custom["rate_band"]) != `"a"` || string(r.Custom["source"]) != `"fair"` {
		t.Errorf("custom %v", r.Custom)
	}
	// The Consulting field is not one of Product's relationships.
	_, err = e.run(c.member, "relationship.create", contact.CreateRelationshipInput{
		BusinessLineID: product, PersonID: &p.ID, Custom: contact.Custom{"rate_band": json.RawMessage(`"a"`)},
	})
	wantError(t, err, invalid)
	out := mustRun[contact.UpdatedRelationship](t, e, c.member, "relationship.update", contact.UpdateRelationshipInput{
		RelationshipID: r.ID, Custom: contact.Custom{"rate_band": json.RawMessage(`"b"`), "source": json.RawMessage(`null`)},
	})
	if string(out.Custom["rate_band"]) != `"b"` || len(out.Changes) != 2 {
		t.Errorf("updated %+v", out)
	}
	if _, has := out.Custom["source"]; has {
		t.Errorf("source not cleared: %v", out.Custom)
	}
}

// R-3.3.6: the lists filter by a relationship's line and status, in the lines the reader may see.
func TestListByRelationship(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	consulting := e.newLine(t, c.owner, "Consulting")
	product := e.newLine(t, c.owner, "Product")
	anna, bob, carla := e.newPerson(t, c.owner, "Anna"), e.newPerson(t, c.owner, "Bob"), e.newPerson(t, c.owner, "Carla")
	rel := func(line uuid.UUID, p contact.Person, s contact.Status) {
		mustRun[contact.Relationship](t, e, c.owner, "relationship.create", contact.CreateRelationshipInput{BusinessLineID: line, PersonID: &p.ID, Status: s})
	}
	rel(consulting, anna, contact.StatusCustomer)
	rel(product, anna, contact.StatusProspect)
	rel(product, bob, contact.StatusCustomer)
	_ = carla
	names := func(f *contact.Filter, a *command.Actor) []string {
		var out []string
		for _, p := range e.people(t, a, f) {
			out = append(out, p.Name)
		}
		return out
	}
	if got := names(&contact.Filter{BusinessLine: product}, c.member); !slices.Equal(got, []string{"Anna", "Bob"}) {
		t.Errorf("product: %v", got)
	}
	if got := names(&contact.Filter{Status: contact.StatusCustomer}, c.member); !slices.Equal(got, []string{"Anna", "Bob"}) {
		t.Errorf("customers anywhere: %v", got)
	}
	if got := names(&contact.Filter{BusinessLine: product, Status: contact.StatusCustomer}, c.member); !slices.Equal(got, []string{"Bob"}) {
		t.Errorf("product customers: %v", got)
	}
	// A member of Consulting only: Anna is a customer there; Bob's Product status is hidden.
	cora := e.member(t, c.ws, command.RoleMember, consulting)
	if got := names(&contact.Filter{Status: contact.StatusCustomer}, cora); !slices.Equal(got, []string{"Anna"}) {
		t.Errorf("customers Cora sees: %v", got)
	}
	if got := names(&contact.Filter{BusinessLine: product}, cora); len(got) != 0 {
		t.Errorf("a hidden line's people: %v", got)
	}
	o := e.newOrganisation(t, c.owner, "Acme")
	mustRun[contact.Relationship](t, e, c.owner, "relationship.create", contact.CreateRelationshipInput{BusinessLineID: product, OrganisationID: &o.ID})
	if got := e.organisations(t, c.member, &contact.Filter{BusinessLine: product}); len(got) != 1 || len(got[0].Relationships) != 1 {
		t.Errorf("organisations in product: %+v", got)
	}
	if got := e.organisations(t, cora, &contact.Filter{}); len(got) != 1 || len(got[0].Relationships) != 0 {
		t.Errorf("Cora sees the organisation without its Product relationship: %+v", got)
	}
}
