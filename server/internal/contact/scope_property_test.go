package contact_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
)

// Property (docs/SPEC.md R-2.6, R-3.3.6): a member restricted to some lines sees every person and
// organisation, but of their relationships exactly those of the member's lines, through every query
// (lists, filters, pages); a command naming a relationship of another line answers as if it did not
// exist (404), and creating one there is 403 business_line_forbidden.
func TestLineScopeProperty(t *testing.T) {
	e := newEnv(t)
	rapid.Check(t, func(rt *rapid.T) {
		c := e.newCast(rt)
		lines := make([]uuid.UUID, rapid.IntRange(2, 4).Draw(rt, "lines"))
		for i := range lines {
			lines[i] = e.newLine(rt, c.owner, "Line "+uuid.NewString())
		}
		visible := rapid.SliceOfNDistinct(rapid.SampledFrom(lines), 1, len(lines)-1, rapid.ID).Draw(rt, "visible")
		people := make([]contact.Person, rapid.IntRange(1, 4).Draw(rt, "people"))
		for i := range people {
			people[i] = e.newPerson(rt, c.owner, "Person "+uuid.NewString())
		}
		orgs := make([]contact.Organisation, rapid.IntRange(1, 3).Draw(rt, "organisations"))
		for i := range orgs {
			orgs[i] = e.newOrganisation(rt, c.owner, "Org "+uuid.NewString())
		}
		// Each subject has a relationship with a random set of lines.
		var rels []contact.Relationship
		for i := range people {
			for _, l := range rapid.SliceOfDistinct(rapid.SampledFrom(lines), rapid.ID).Draw(rt, "person lines") {
				rels = append(rels, mustRun[contact.Relationship](rt, e, c.owner, "relationship.create",
					contact.CreateRelationshipInput{BusinessLineID: l, PersonID: &people[i].ID}))
			}
		}
		for i := range orgs {
			for _, l := range rapid.SliceOfDistinct(rapid.SampledFrom(lines), rapid.ID).Draw(rt, "organisation lines") {
				rels = append(rels, mustRun[contact.Relationship](rt, e, c.owner, "relationship.create",
					contact.CreateRelationshipInput{BusinessLineID: l, OrganisationID: &orgs[i].ID}))
			}
		}
		m := e.member(rt, c.ws, command.RoleMember, visible...)
		want := map[uuid.UUID]bool{} // the relationships the member must see, every one of them
		for _, r := range rels {
			if slices.Contains(visible, r.BusinessLineID) {
				want[r.ID] = true
			}
		}

		seen := map[uuid.UUID]bool{}
		check := func(where string, rs []contact.Relationship) {
			for _, r := range rs {
				if !slices.Contains(visible, r.BusinessLineID) {
					rt.Fatalf("%s shows a relationship of a hidden line: %+v", where, r)
				}
				seen[r.ID] = true
			}
		}
		listed := e.people(rt, m, &contact.Filter{})
		if len(listed) != len(people) {
			rt.Fatalf("the member sees %d of %d people", len(listed), len(people))
		}
		for _, p := range listed {
			check("the people list", p.Relationships)
			check("a person's page", e.person(rt, m, p.ID).Relationships)
		}
		for _, o := range e.organisations(rt, m, &contact.Filter{}) {
			check("the organisations list", o.Relationships)
			d, err := e.reader.Organisation(context.Background(), m, o.ID)
			if err != nil {
				rt.Fatalf("organisation page: %v", err)
			}
			check("an organisation's page", d.Relationships)
		}
		// One page at a time, too.
		var after *contact.Cursor
		for {
			page, err := e.reader.People(context.Background(), m, &contact.Filter{}, after, 1)
			if err != nil {
				rt.Fatalf("page: %v", err)
			}
			check("a page of people", page[0].Relationships)
			if len(page) < 2 {
				break
			}
			cur := contact.CursorOf(page[0].Name, page[0].ID)
			after = &cur
		}
		for id := range want {
			if !seen[id] {
				rt.Fatalf("the member never sees the relationship %s of a line of theirs", id)
			}
		}

		for _, l := range lines {
			if slices.Contains(visible, l) {
				continue
			}
			if got := e.people(rt, m, &contact.Filter{BusinessLine: l}); len(got) != 0 {
				rt.Fatalf("filtering by a hidden line shows %d people", len(got))
			}
			if got := e.organisations(rt, m, &contact.Filter{BusinessLine: l}); len(got) != 0 {
				rt.Fatalf("filtering by a hidden line shows %d organisations", len(got))
			}
			_, err := e.run(m, "relationship.create", contact.CreateRelationshipInput{BusinessLineID: l, PersonID: &people[0].ID})
			if !errors.Is(err, command.ErrLineForbidden) {
				rt.Fatalf("creating in a hidden line: %v", err)
			}
		}
		for _, r := range rels {
			if slices.Contains(visible, r.BusinessLineID) {
				continue
			}
			_, err := e.run(m, "relationship.update", contact.UpdateRelationshipInput{RelationshipID: r.ID, Status: contact.StatusActive})
			if !errors.Is(err, contact.ErrRelationshipNotFound) {
				rt.Fatalf("updating a hidden relationship: %v", err)
			}
			_, err = e.run(m, "relationship.delete", contact.DeleteRelationshipInput{RelationshipID: r.ID})
			if !errors.Is(err, contact.ErrRelationshipNotFound) {
				rt.Fatalf("deleting a hidden relationship: %v", err)
			}
		}
	})
}
