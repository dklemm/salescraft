package contact_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/activity"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/customfield"
	"github.com/chaordic-io/crm/server/internal/deal"
)

// The tables that name a person or an organisation, with the column (docs/SPEC.md R-3.3.8: a merge
// moves every one of them).
var (
	personColumns = []string{
		"person_emails.person_id", "person_phones.person_id", "person_organisations.person_id", "deal_people.person_id",
		"relationships.person_id", "activities.person_id", "notes.person_id",
	}
	organisationColumns = []string{
		"organisation_domains.organisation_id", "person_organisations.organisation_id", "deals.organisation_id",
		"relationships.organisation_id", "activities.organisation_id", "notes.organisation_id",
	}
	// The tables whose custom values may hold a person_ref or org_ref.
	customTables = []string{"people", "organisations", "relationships", "deals"}
	// The rows a merge moves but never adds or removes.
	conserved = []string{"person_emails", "organisation_domains", "relationships", "activities", "notes", "deals"}
)

// Property (R-3.3.8): for random graphs of people, organisations, relationships, deals, activities,
// notes and reference values, a merge of two people or two organisations leaves no reference to the
// merged record (every reference resolves to a live record), loses no address, domain, relationship,
// deal, activity or note, keeps do_not_contact of either side, and marks the merged record merged
// into the survivor.
func TestMergeProperty(t *testing.T) {
	e := newMergeEnv(t)
	rapid.Check(t, func(rt *rapid.T) {
		c := e.newCast(rt)
		var lines, pipes []uuid.UUID
		for i := range 2 {
			l, p := e.lineWithPipeline(rt, c.owner, fmt.Sprintf("Line %d %s", i, uuid.NewString()))
			lines, pipes = append(lines, l), append(pipes, p)
		}
		for _, f := range []struct {
			entity customfield.EntityType
			typ    customfield.Type
		}{
			{customfield.EntityPerson, customfield.TypePersonRef},
			{customfield.EntityPerson, customfield.TypeOrgRef},
			{customfield.EntityOrganisation, customfield.TypeOrgRef},
			{customfield.EntityRelationship, customfield.TypePersonRef},
			{customfield.EntityDeal, customfield.TypePersonRef},
			{customfield.EntityDeal, customfield.TypeOrgRef},
		} {
			e.refField(rt, c.owner, f.entity, nil, string(f.typ)+"_of_"+string(f.entity), f.typ)
		}

		orgs := make([]uuid.UUID, rapid.IntRange(2, 3).Draw(rt, "organisations"))
		for i := range orgs {
			var domains []string
			if rapid.Bool().Draw(rt, "domain") {
				domains = []string{uuid.NewString()[:8] + ".example"}
			}
			orgs[i] = e.newOrganisation(rt, c.owner, "Org "+uuid.NewString(), domains...).ID
		}
		people := make([]uuid.UUID, rapid.IntRange(2, 4).Draw(rt, "people"))
		for i := range people {
			emails := make([]string, rapid.IntRange(0, 2).Draw(rt, "emails"))
			for j := range emails {
				emails[j] = uuid.NewString()[:8] + "@example.com"
			}
			in := contact.CreatePersonInput{Name: "Person " + uuid.NewString(), Emails: emails, Phones: []contact.Phone{{Number: rapid.SampledFrom([]string{"+1 555 0100", "+1 555 0101"}).Draw(rt, "phone")}}}
			if rapid.Bool().Draw(rt, "works") {
				org := rapid.SampledFrom(orgs).Draw(rt, "organisation")
				in.OrganisationID = &org
			}
			people[i] = mustRun[contact.PersonCreated](rt, e, c.owner, "person.create", in).ID
		}
		// Links, relationships and reference values among them.
		for _, p := range people {
			for _, o := range rapid.SliceOfDistinct(rapid.SampledFrom(orgs), rapid.ID).Draw(rt, "links") {
				mustRun[contact.UpdatedPerson](rt, e, c.owner, "person.link_organisation", contact.LinkOrganisationInput{PersonID: p, OrganisationID: o})
			}
			custom := contact.Custom{}
			if rapid.Bool().Draw(rt, "person ref") {
				custom["person_ref_of_person"] = refValue(rapid.SampledFrom(people).Draw(rt, "referred"))
			}
			if rapid.Bool().Draw(rt, "org ref") {
				custom["org_ref_of_person"] = refValue(rapid.SampledFrom(orgs).Draw(rt, "referred org"))
			}
			if len(custom) > 0 {
				mustRun[contact.UpdatedPerson](rt, e, c.owner, "person.update", contact.UpdatePersonInput{PersonID: p, Custom: custom})
			}
		}
		statuses := rapid.SampledFrom(contact.Statuses)
		for _, l := range lines {
			for _, p := range rapid.SliceOfDistinct(rapid.SampledFrom(people), rapid.ID).Draw(rt, "related people") {
				in := contact.CreateRelationshipInput{BusinessLineID: l, PersonID: &p, Status: statuses.Draw(rt, "status"), Tags: []string{uuid.NewString()[:6]}}
				if rapid.Bool().Draw(rt, "relationship ref") {
					in.Custom = contact.Custom{"person_ref_of_relationship": refValue(rapid.SampledFrom(people).Draw(rt, "referred"))}
				}
				mustRun[contact.Relationship](rt, e, c.owner, "relationship.create", in)
			}
			for _, o := range rapid.SliceOfDistinct(rapid.SampledFrom(orgs), rapid.ID).Draw(rt, "related organisations") {
				mustRun[contact.Relationship](rt, e, c.owner, "relationship.create", contact.CreateRelationshipInput{BusinessLineID: l, OrganisationID: &o, Status: statuses.Draw(rt, "status")})
			}
		}
		for range rapid.IntRange(0, 3).Draw(rt, "deals") {
			in := deal.CreateDealInput{PipelineID: rapid.SampledFrom(pipes).Draw(rt, "pipeline"), Title: "Deal " + uuid.NewString(), Custom: contact.Custom{}}
			if rapid.Bool().Draw(rt, "deal organisation") {
				o := rapid.SampledFrom(orgs).Draw(rt, "deal org")
				in.OrganisationID = &o
				in.Custom["org_ref_of_deal"] = refValue(o)
			}
			for _, p := range rapid.SliceOfDistinct(rapid.SampledFrom(people), rapid.ID).Draw(rt, "deal people") {
				in.People = append(in.People, deal.PersonRole{PersonID: p, Role: rapid.SampledFrom([]deal.Role{deal.RoleChampion, deal.RoleUser}).Draw(rt, "role")})
				in.Custom["person_ref_of_deal"] = refValue(p)
			}
			id := mustRun[deal.Deal](rt, e, c.owner, "deal.create", in).ID
			if rapid.Bool().Draw(rt, "deal note") {
				mustRun[activity.Note](rt, e, c.owner, "note.create", activity.CreateNoteInput{Body: "On the deal", Links: activity.Links{DealID: &id, PersonID: &people[0]}})
			}
		}
		for range rapid.IntRange(0, 3).Draw(rt, "activities") {
			p, o := rapid.SampledFrom(people).Draw(rt, "activity person"), rapid.SampledFrom(orgs).Draw(rt, "activity org")
			mustRun[activity.Activity](rt, e, c.owner, "activity.create", activity.CreateActivityInput{
				ActivityFields: activity.ActivityFields{Type: "task", Subject: "Task", DueDate: "2026-12-20"},
				Links:          activity.Links{PersonID: &p, OrganisationID: &o},
			})
			mustRun[activity.Note](rt, e, c.owner, "note.create", activity.CreateNoteInput{Body: "Note", Links: activity.Links{PersonID: &p}})
		}

		// Merge two people or two organisations.
		mergePeople := rapid.Bool().Draw(rt, "merge people")
		pool, kind, columns, table := people, "person", personColumns, "people"
		if !mergePeople {
			pool, kind, columns, table = orgs, "organisation", organisationColumns, "organisations"
		}
		pair := rapid.SliceOfNDistinct(rapid.SampledFrom(pool), 2, 2, rapid.ID).Draw(rt, "pair")
		sv, m := pair[0], pair[1]
		before := map[string]int{}
		for _, tbl := range conserved {
			before[tbl] = e.count(rt, c.ws, tbl)
		}
		dnc := e.doNotContactLines(rt, c.ws, kind, sv, m)
		if mergePeople {
			mustRun[contact.MergedPeople](rt, e, c.owner, "person.merge", contact.MergePeopleInput{SurvivorID: sv, MergedID: m})
		} else {
			mustRun[contact.MergedOrganisations](rt, e, c.owner, "organisation.merge", contact.MergeOrganisationsInput{SurvivorID: sv, MergedID: m})
		}

		// Every reference resolves to a live record: none names the merged one (or any deleted one).
		for _, col := range columns {
			tbl, column, _ := strings.Cut(col, ".")
			n := scalar[int](rt, e, c.ws, fmt.Sprintf(
				"SELECT count(*) FROM %s x JOIN %s r ON r.workspace_id = x.workspace_id AND r.id = x.%s WHERE r.deleted_at IS NOT NULL", tbl, table, column))
			if n != 0 {
				rt.Fatalf("%d rows of %s name a deleted %s", n, col, kind)
			}
		}
		for _, tbl := range customTables {
			if n := scalar[int](rt, e, c.ws, fmt.Sprintf("SELECT count(*) FROM %s WHERE custom::text LIKE '%%' || $1 || '%%'", tbl), m.String()); n != 0 {
				rt.Fatalf("%d custom values of %s still name the merged %s", n, tbl, kind)
			}
		}
		for _, tbl := range conserved {
			if n := e.count(rt, c.ws, tbl); n != before[tbl] {
				rt.Fatalf("%s: %d rows, %d before the merge", tbl, n, before[tbl])
			}
		}
		for _, l := range dnc {
			status := scalar[string](rt, e, c.ws, fmt.Sprintf(
				"SELECT status FROM relationships WHERE %s_id = $1 AND business_line_id = $2 AND deleted_at IS NULL", kind), sv, l)
			if status != string(contact.StatusDoNotContact) {
				rt.Fatalf("line %s: the survivor's relationship is %s; one side was do_not_contact", l, status)
			}
		}
		into := scalar[*uuid.UUID](rt, e, c.ws, fmt.Sprintf("SELECT merged_into FROM %s WHERE id = $1 AND deleted_at IS NOT NULL", table), m)
		if into == nil || *into != sv {
			rt.Fatalf("merged_into = %v, want %s", into, sv)
		}
	})
}

// doNotContactLines are the lines where the person or organisation a or b has a relationship in use
// that is do_not_contact.
func (e env) doNotContactLines(t fataler, ws uuid.UUID, kind string, a, b uuid.UUID) []uuid.UUID {
	t.Helper()
	return scalar[[]uuid.UUID](t, e, ws, fmt.Sprintf(
		"SELECT coalesce(array_agg(DISTINCT business_line_id), '{}') FROM relationships WHERE %s_id IN ($1, $2) AND deleted_at IS NULL AND status = 'do_not_contact'", kind), a, b)
}
