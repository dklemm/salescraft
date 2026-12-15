package contact_test

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/activity"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/customfield"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/testutil"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// newMergeEnv is newEnv with the commands of everything a merge moves: pipelines, deals, activities
// and notes.
func newMergeEnv(tb testing.TB) env {
	tb.Helper()
	d := testutil.NewDB(tb)
	st := store.New(d.App)
	cmds := workspace.Commands()
	cmds = append(cmds, pipeline.Commands(deal.MoveStageDeals)...)
	cmds = append(cmds, customfield.Commands()...)
	cmds = append(cmds, contact.Commands()...)
	cmds = append(cmds, deal.Commands()...)
	cmds = append(cmds, activity.Commands()...)
	return env{store: st, layer: command.NewLayer(st, command.MustRegistry(cmds...)), reader: contact.NewReader(st)}
}

// lineWithPipeline creates a business line with a generic pipeline, answering both.
func (e env) lineWithPipeline(t fataler, a *command.Actor, name string) (line, pipe uuid.UUID) {
	t.Helper()
	l := mustRun[workspace.BusinessLine](t, e, a, "business_line.create", workspace.CreateBusinessLineInput{Name: name, PipelineTemplate: pipeline.TemplateGeneric})
	ps, err := pipeline.NewReader(e.store).Pipelines(context.Background(), a, pipeline.Filter{BusinessLine: l.ID})
	if err != nil || len(ps) != 1 {
		t.Fatalf("the line's pipeline: %v %v", ps, err)
	}
	return l.ID, ps[0].ID
}

// refField creates a workspace-wide (line: nil) or line custom field of the type for the entity type.
func (e env) refField(t fataler, a *command.Actor, entity customfield.EntityType, line *uuid.UUID, key string, typ customfield.Type) {
	t.Helper()
	mustRun[customfield.CustomField](t, e, a, "custom_field.create", customfield.CreateCustomFieldInput{
		EntityType: entity, BusinessLineID: line, Key: key, Label: key, Type: typ,
	})
}

// refValue is a reference custom value naming id.
func refValue(id uuid.UUID) json.RawMessage {
	b, _ := json.Marshal(id.String())
	return b
}

// scalar reads one value of a query run in the workspace.
func scalar[T any](t fataler, e env, ws uuid.UUID, sql string, args ...any) T {
	t.Helper()
	var v T
	err := e.store.WithTenant(context.Background(), ws, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), sql, args...).Scan(&v)
	})
	if err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return v
}

func (e env) deal(t fataler, a *command.Actor, id uuid.UUID) deal.Deal {
	t.Helper()
	d, err := deal.NewReader(e.store).In(time.UTC).Deal(context.Background(), a, id)
	if err != nil {
		t.Fatalf("read deal %s: %v", id, err)
	}
	return d
}

// R-3.3.8: person.merge moves every reference to the merged person to the survivor, combines their
// relationships with a line both had (the survivor's stays, tags of both, do_not_contact wins), takes
// the named fields and fills the survivor's blanks, rewrites person_ref values, and deletes the merged
// person with mergedInto.
func TestPersonMergeMovesEverything(t *testing.T) {
	e := newMergeEnv(t)
	c := e.newCast(t)
	l1, p1 := e.lineWithPipeline(t, c.owner, "Consulting")
	l2, _ := e.lineWithPipeline(t, c.owner, "Product")
	e.refField(t, c.owner, customfield.EntityPerson, nil, "referrer", customfield.TypePersonRef)
	e.refField(t, c.owner, customfield.EntityDeal, nil, "sponsor", customfield.TypePersonRef)
	orgA := e.newOrganisation(t, c.owner, "Acme", "acme.example")
	orgB := e.newOrganisation(t, c.owner, "Beta", "beta.example")

	sv := mustRun[contact.PersonCreated](t, e, c.owner, "person.create", contact.CreatePersonInput{
		Name: "Anna Example", Emails: []string{"anna@acme.example"}, Phones: []contact.Phone{{Number: "+41 44 000 00 01"}},
		OrganisationID: &orgA.ID,
	}).Person
	m := mustRun[contact.PersonCreated](t, e, c.owner, "person.create", contact.CreatePersonInput{
		Name: "Anna Exampel", Title: "CTO", Country: "ch", Emails: []string{"anna.e@beta.example", "a@beta.example"},
		Phones:         []contact.Phone{{Number: "+41 44 000 00 01"}, {Label: "mobile", Number: "+41 79 000 00 02"}},
		OrganisationID: &orgB.ID,
	}).Person
	mustRun[contact.UpdatedPerson](t, e, c.owner, "person.link_organisation", contact.LinkOrganisationInput{PersonID: m.ID, OrganisationID: orgA.ID})
	// A third person refers to the merged one; the survivor refers to them too (it becomes a self-reference).
	third := mustRun[contact.PersonCreated](t, e, c.owner, "person.create", contact.CreatePersonInput{
		Name: "Third", Custom: contact.Custom{"referrer": refValue(m.ID)},
	}).Person
	mustRun[contact.UpdatedPerson](t, e, c.owner, "person.update", contact.UpdatePersonInput{PersonID: sv.ID, Custom: contact.Custom{"referrer": refValue(m.ID)}})

	svRel := mustRun[contact.Relationship](t, e, c.owner, "relationship.create", contact.CreateRelationshipInput{
		BusinessLineID: l1, PersonID: &sv.ID, Status: contact.StatusCustomer, ContactBasis: contact.BasisConsent, Tags: []string{"vip"},
	})
	mRel1 := mustRun[contact.Relationship](t, e, c.owner, "relationship.create", contact.CreateRelationshipInput{
		BusinessLineID: l1, PersonID: &m.ID, Status: contact.StatusDoNotContact, Tags: []string{"VIP", "event"},
	})
	mRel2 := mustRun[contact.Relationship](t, e, c.owner, "relationship.create", contact.CreateRelationshipInput{
		BusinessLineID: l2, PersonID: &m.ID, Status: contact.StatusProspect,
	})

	both := mustRun[deal.Deal](t, e, c.owner, "deal.create", deal.CreateDealInput{
		PipelineID: p1, Title: "Both", People: []deal.PersonRole{{PersonID: sv.ID, Role: deal.RoleChampion}, {PersonID: m.ID, Role: deal.RoleDecisionMaker}},
	})
	only := mustRun[deal.Deal](t, e, c.owner, "deal.create", deal.CreateDealInput{
		PipelineID: p1, Title: "Only merged", People: []deal.PersonRole{{PersonID: m.ID, Role: deal.RoleBlocker}},
		Custom: contact.Custom{"sponsor": refValue(m.ID)},
	})
	act := mustRun[activity.Activity](t, e, c.owner, "activity.create", activity.CreateActivityInput{
		ActivityFields: activity.ActivityFields{Type: "call", Subject: "Call", DueDate: "2026-12-20"},
		Links:          activity.Links{PersonID: &m.ID, DealID: &only.ID},
	})
	note := mustRun[activity.Note](t, e, c.owner, "note.create", activity.CreateNoteInput{Body: "Met at the fair", Links: activity.Links{PersonID: &m.ID}})

	svNow := e.person(t, c.owner, sv.ID)
	out := mustRun[contact.MergedPeople](t, e, c.owner, "person.merge", contact.MergePeopleInput{
		SurvivorID: sv.ID, MergedID: m.ID, MergedVersion: ptr(e.person(t, c.owner, m.ID).Version), Fields: []string{"name"},
	}, svNow.Version)

	// The survivor: the merged person's name (named), title and country (blank on the survivor), every
	// address and the phone they lacked, both organisations, their main one kept.
	p := out.Person
	if p.Name != "Anna Exampel" || p.Title != "CTO" || p.Country != "CH" {
		t.Errorf("fields = %q %q %q", p.Name, p.Title, p.Country)
	}
	if want := []string{"anna@acme.example", "anna.e@beta.example", "a@beta.example"}; !slices.Equal(p.Emails, want) {
		t.Errorf("emails = %v, want %v", p.Emails, want)
	}
	if len(p.Phones) != 2 || p.Phones[1].Number != "+41 79 000 00 02" || p.Phones[1].Label != "mobile" {
		t.Errorf("phones = %v", p.Phones)
	}
	if len(p.Organisations) != 2 || p.Organisations[0].OrganisationID != orgA.ID || !p.Organisations[0].Primary || p.Organisations[1].Primary {
		t.Errorf("organisations = %+v", p.Organisations)
	}
	if string(p.Custom["referrer"]) != string(refValue(sv.ID)) {
		t.Errorf("survivor's own reference = %s, want themselves", p.Custom["referrer"])
	}
	if p.Version <= svNow.Version {
		t.Errorf("version %d not above %d", p.Version, svNow.Version)
	}
	// Relationships: the survivor's with line 1 stays, do_not_contact from the merged one wins, tags of
	// both (case-insensitive); the merged one's with line 2 is now the survivor's.
	if len(p.Relationships) != 2 {
		t.Fatalf("relationships = %+v", p.Relationships)
	}
	for _, r := range p.Relationships {
		switch r.BusinessLineID {
		case l1:
			if r.ID != svRel.ID || r.Status != contact.StatusDoNotContact || r.ContactBasis != contact.BasisConsent || !slices.Equal(r.Tags, []string{"vip", "event"}) {
				t.Errorf("line 1 relationship = %+v", r)
			}
		case l2:
			if r.ID != mRel2.ID || r.PersonID == nil || *r.PersonID != sv.ID {
				t.Errorf("line 2 relationship = %+v", r)
			}
		}
	}
	if !slices.Equal(out.Moved.Relationships, []uuid.UUID{mRel2.ID}) || !slices.Equal(out.Moved.CombinedRelationships, []uuid.UUID{mRel1.ID}) {
		t.Errorf("moved relationships = %v, combined %v", out.Moved.Relationships, out.Moved.CombinedRelationships)
	}
	if !slices.Equal(out.Moved.Emails, []string{"anna.e@beta.example", "a@beta.example"}) || len(out.Moved.Phones) != 1 ||
		!slices.Equal(out.Moved.Organisations, []uuid.UUID{orgB.ID}) {
		t.Errorf("moved = %+v", out.Moved)
	}
	if !slices.Equal(out.Moved.Activities, []uuid.UUID{act.ID}) || !slices.Equal(out.Moved.Notes, []uuid.UUID{note.ID}) {
		t.Errorf("moved activities %v, notes %v", out.Moved.Activities, out.Moved.Notes)
	}
	wantRefs := []contact.RecordRef{{Type: "deal", ID: only.ID}, {Type: "person", ID: third.ID}}
	slices.SortFunc(out.Moved.References, compareRefs)
	slices.SortFunc(wantRefs, compareRefs)
	if !slices.Equal(out.Moved.References, wantRefs) {
		t.Errorf("references = %v, want %v", out.Moved.References, wantRefs)
	}
	dealIDs := slices.Clone(out.Moved.Deals)
	slices.SortFunc(dealIDs, compareIDs)
	wantDeals := []uuid.UUID{both.ID, only.ID}
	slices.SortFunc(wantDeals, compareIDs)
	if !slices.Equal(dealIDs, wantDeals) {
		t.Errorf("moved deals = %v", out.Moved.Deals)
	}

	// The deals: on "Both" the survivor keeps their role and the merged person's place is gone; on
	// "Only merged" the survivor took the place, with its role; the sponsor names the survivor.
	if d := e.deal(t, c.owner, both.ID); len(d.People) != 1 || d.People[0].PersonID != sv.ID || d.People[0].Role != deal.RoleChampion || d.Version <= both.Version {
		t.Errorf("deal Both = %+v", d.People)
	}
	if d := e.deal(t, c.owner, only.ID); len(d.People) != 1 || d.People[0].PersonID != sv.ID || d.People[0].Role != deal.RoleBlocker ||
		string(d.Custom["sponsor"]) != string(refValue(sv.ID)) {
		t.Errorf("deal Only merged = %+v %s", d.People, d.Custom["sponsor"])
	}
	if got := e.person(t, c.owner, third.ID).Custom["referrer"]; string(got) != string(refValue(sv.ID)) {
		t.Errorf("third's referrer = %s", got)
	}
	if got := scalar[uuid.UUID](t, e, c.ws, "SELECT person_id FROM activities WHERE id = $1", act.ID); got != sv.ID {
		t.Errorf("activity's person = %s", got)
	}
	if got := scalar[uuid.UUID](t, e, c.ws, "SELECT person_id FROM notes WHERE id = $1", note.ID); got != sv.ID {
		t.Errorf("note's person = %s", got)
	}

	// The merged person: deleted, merged into the survivor, without addresses, phones or links.
	gone := e.person(t, c.owner, m.ID)
	if gone.DeletedAt == nil || gone.MergedInto == nil || *gone.MergedInto != sv.ID || len(gone.Emails) != 0 || len(gone.Phones) != 0 || len(gone.Organisations) != 0 {
		t.Errorf("merged person = %+v", gone)
	}
	// Their address finds the survivor now; they cannot be restored.
	again := mustRun[contact.PersonCreated](t, e, c.owner, "person.create", contact.CreatePersonInput{Name: "Anna", Emails: []string{"a@beta.example"}})
	if again.Created || again.ID != sv.ID {
		t.Errorf("create with a moved address = %v %s, want the survivor", again.Created, again.ID)
	}
	_, err := e.run(c.owner, "person.restore", contact.PersonInput{PersonID: m.ID})
	wantError(t, err, contact.ErrPersonMerged)
	// The event names both people, and keeps the survivor without their relationships.
	cmd, entities := e.eventOf(t, c.ws, "person.merge")
	if cmd != "person.merge" || len(entities) != 2 || entities[0].ID != sv.ID || entities[1].ID != m.ID || entities[0].BusinessLine != nil {
		t.Errorf("event %s %+v", cmd, entities)
	}
	if n := scalar[int](t, e, c.ws, "SELECT jsonb_array_length(result->'relationships') FROM events WHERE command = 'person.merge'"); n != 0 {
		t.Errorf("the event keeps %d relationships", n)
	}
	// The changes name what the merge changed on the survivor.
	fields := []string{}
	for _, ch := range out.Changes {
		fields = append(fields, ch.Field)
	}
	if want := []string{"name", "title", "country", "custom.referrer", "emails", "phones", "organisations"}; !slices.Equal(fields, want) {
		t.Errorf("changes = %v, want %v", fields, want)
	}
}

// eventOf is the newest event of the command: its command and entities.
func (e env) eventOf(t fataler, ws uuid.UUID, name string) (cmd string, entities []command.EntityRef) {
	t.Helper()
	raw := scalar[[]byte](t, e, ws, "SELECT entities FROM events WHERE command = $1 ORDER BY id DESC LIMIT 1", name)
	if err := json.Unmarshal(raw, &entities); err != nil {
		t.Fatalf("decode the entities: %v", err)
	}
	return name, entities
}

func compareIDs(a, b uuid.UUID) int {
	switch {
	case a.String() < b.String():
		return -1
	case a.String() > b.String():
		return 1
	}
	return 0
}

func compareRefs(a, b contact.RecordRef) int {
	if a.Type != b.Type {
		if a.Type < b.Type {
			return -1
		}
		return 1
	}
	return compareIDs(a.ID, b.ID)
}

// R-3.3.8: the merge's refusals change nothing.
func TestPersonMergeRefusals(t *testing.T) {
	e := newMergeEnv(t)
	c := e.newCast(t)
	a := e.newPerson(t, c.owner, "A", "a@example.com")
	b := e.newPerson(t, c.owner, "B", "b@example.com")
	gone := e.newPerson(t, c.owner, "Gone", "gone@example.com")
	mustRun[contact.UpdatedPerson](t, e, c.owner, "person.delete", contact.PersonInput{PersonID: gone.ID})

	_, err := e.run(c.owner, "person.merge", contact.MergePeopleInput{SurvivorID: a.ID, MergedID: a.ID})
	wantError(t, err, invalid)
	_, err = e.run(c.owner, "person.merge", contact.MergePeopleInput{SurvivorID: a.ID, MergedID: b.ID, Fields: []string{"emails"}})
	wantError(t, err, invalid)
	_, err = e.run(c.owner, "person.merge", contact.MergePeopleInput{SurvivorID: a.ID, MergedID: uuid.Must(uuid.NewV7())})
	wantError(t, err, contact.ErrPersonNotFound)
	_, err = e.run(c.owner, "person.merge", contact.MergePeopleInput{SurvivorID: a.ID, MergedID: gone.ID})
	wantError(t, err, contact.ErrPersonDeleted)
	_, err = e.run(c.owner, "person.merge", contact.MergePeopleInput{SurvivorID: gone.ID, MergedID: a.ID})
	wantError(t, err, contact.ErrPersonDeleted)
	_, err = e.run(c.owner, "person.merge", contact.MergePeopleInput{SurvivorID: a.ID, MergedID: b.ID}, a.Version+1)
	wantError(t, err, command.ErrConflict)
	_, err = e.run(c.owner, "person.merge", contact.MergePeopleInput{SurvivorID: a.ID, MergedID: b.ID, MergedVersion: ptr(b.Version + 1)})
	wantError(t, err, command.ErrConflict)
	if got := e.person(t, c.owner, b.ID); got.DeletedAt != nil || !slices.Equal(got.Emails, []string{"b@example.com"}) {
		t.Errorf("a refused merge changed B: %+v", got)
	}
	// Another workspace's person is not found.
	other := e.newCast(t)
	stranger := e.newPerson(t, other.owner, "Stranger")
	_, err = e.run(c.owner, "person.merge", contact.MergePeopleInput{SurvivorID: a.ID, MergedID: stranger.ID})
	wantError(t, err, contact.ErrPersonNotFound)
}

// R-3.3.8, R-2.6: a member restricted to some lines cannot merge a person with a record of another
// line (a relationship, a deal, an activity of a deal, a reference from a deal); one whose records are
// all in their lines can.
func TestMergeRefusesHiddenLines(t *testing.T) {
	e := newMergeEnv(t)
	c := e.newCast(t)
	mine, pMine := e.lineWithPipeline(t, c.owner, "Mine")
	hidden, pHidden := e.lineWithPipeline(t, c.owner, "Hidden")
	member := e.member(t, c.ws, command.RoleMember, mine)

	cases := map[string]func(m uuid.UUID){
		"relationship": func(m uuid.UUID) {
			mustRun[contact.Relationship](t, e, c.owner, "relationship.create", contact.CreateRelationshipInput{BusinessLineID: hidden, PersonID: &m})
		},
		"deal": func(m uuid.UUID) {
			mustRun[deal.Deal](t, e, c.owner, "deal.create", deal.CreateDealInput{PipelineID: pHidden, Title: "Hidden", People: []deal.PersonRole{{PersonID: m}}})
		},
		"reference": func(m uuid.UUID) {
			key := "ref_" + uuid.NewString()[:8]
			e.refField(t, c.owner, customfield.EntityDeal, &hidden, key, customfield.TypePersonRef)
			mustRun[deal.Deal](t, e, c.owner, "deal.create", deal.CreateDealInput{PipelineID: pHidden, Title: "Ref", Custom: contact.Custom{key: refValue(m)}})
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			sv := e.newPerson(t, c.owner, "Survivor "+name)
			m := e.newPerson(t, c.owner, "Merged "+name)
			setup(m.ID)
			_, err := e.run(member, "person.merge", contact.MergePeopleInput{SurvivorID: sv.ID, MergedID: m.ID})
			wantError(t, err, command.ErrLineForbidden)
			if got := e.person(t, c.owner, m.ID); got.DeletedAt != nil {
				t.Errorf("a refused merge deleted the merged person")
			}
			// Someone with every line merges them.
			mustRun[contact.MergedPeople](t, e, c.owner, "person.merge", contact.MergePeopleInput{SurvivorID: sv.ID, MergedID: m.ID})
		})
	}
	// Records of the member's own line do not stop them.
	sv := e.newPerson(t, c.owner, "Survivor mine")
	m := e.newPerson(t, c.owner, "Merged mine")
	mustRun[contact.Relationship](t, e, c.owner, "relationship.create", contact.CreateRelationshipInput{BusinessLineID: mine, PersonID: &m.ID})
	mustRun[deal.Deal](t, e, c.owner, "deal.create", deal.CreateDealInput{PipelineID: pMine, Title: "Mine", People: []deal.PersonRole{{PersonID: m.ID}}})
	out := mustRun[contact.MergedPeople](t, e, member, "person.merge", contact.MergePeopleInput{SurvivorID: sv.ID, MergedID: m.ID})
	if len(out.Moved.Relationships) != 1 || len(out.Moved.Deals) != 1 {
		t.Errorf("moved = %+v", out.Moved)
	}
}

// R-3.3.8: organisation.merge moves the domains, the people's links (a person who worked for both
// keeps the survivor as their main one when the merged one was), deals, activities, notes,
// relationships and org_ref values; address moves as one.
func TestOrganisationMerge(t *testing.T) {
	e := newMergeEnv(t)
	c := e.newCast(t)
	line, pipe := e.lineWithPipeline(t, c.owner, "Consulting")
	e.refField(t, c.owner, customfield.EntityPerson, nil, "employer", customfield.TypeOrgRef)

	sv := mustRun[contact.OrganisationCreated](t, e, c.owner, "organisation.create", contact.CreateOrganisationInput{
		Name: "Acme", Domains: []string{"acme.example"}, City: "Zurich",
	}).Organisation
	m := mustRun[contact.OrganisationCreated](t, e, c.owner, "organisation.create", contact.CreateOrganisationInput{
		Name: "ACME AG", Domains: []string{"acme-ag.example"}, Street: "Main St 1", PostalCode: "8000", City: "Zürich", Country: "CH", Industry: "Software",
	}).Organisation
	both := mustRun[contact.PersonCreated](t, e, c.owner, "person.create", contact.CreatePersonInput{Name: "Both", OrganisationID: &m.ID}).Person
	mustRun[contact.UpdatedPerson](t, e, c.owner, "person.link_organisation", contact.LinkOrganisationInput{PersonID: both.ID, OrganisationID: sv.ID})
	onlyM := mustRun[contact.PersonCreated](t, e, c.owner, "person.create", contact.CreatePersonInput{
		Name: "Only merged", OrganisationID: &m.ID, Custom: contact.Custom{"employer": refValue(m.ID)},
	}).Person
	rel := mustRun[contact.Relationship](t, e, c.owner, "relationship.create", contact.CreateRelationshipInput{BusinessLineID: line, OrganisationID: &m.ID})
	d := mustRun[deal.Deal](t, e, c.owner, "deal.create", deal.CreateDealInput{PipelineID: pipe, Title: "Deal", OrganisationID: &m.ID})
	note := mustRun[activity.Note](t, e, c.owner, "note.create", activity.CreateNoteInput{Body: "Note", Links: activity.Links{OrganisationID: &m.ID}})

	out := mustRun[contact.MergedOrganisations](t, e, c.owner, "organisation.merge", contact.MergeOrganisationsInput{
		SurvivorID: sv.ID, MergedID: m.ID, Fields: []string{"address"},
	})
	o := out.Organisation
	if o.Name != "Acme" || o.Street != "Main St 1" || o.PostalCode != "8000" || o.City != "Zürich" || o.Country != "CH" || o.Industry != "Software" {
		t.Errorf("survivor = %+v", o)
	}
	if !slices.Equal(o.Domains, []string{"acme.example", "acme-ag.example"}) || !slices.Equal(out.Moved.Domains, []string{"acme-ag.example"}) {
		t.Errorf("domains = %v, moved %v", o.Domains, out.Moved.Domains)
	}
	if !slices.Equal(out.Moved.People, []uuid.UUID{onlyM.ID}) || !slices.Equal(out.Moved.Deals, []uuid.UUID{d.ID}) ||
		!slices.Equal(out.Moved.Relationships, []uuid.UUID{rel.ID}) || !slices.Equal(out.Moved.Notes, []uuid.UUID{note.ID}) {
		t.Errorf("moved = %+v", out.Moved)
	}
	if got := e.person(t, c.owner, both.ID).Organisations; len(got) != 1 || got[0].OrganisationID != sv.ID || !got[0].Primary {
		t.Errorf("Both's organisations = %+v", got)
	}
	gotM := e.person(t, c.owner, onlyM.ID)
	if len(gotM.Organisations) != 1 || gotM.Organisations[0].OrganisationID != sv.ID || !gotM.Organisations[0].Primary ||
		string(gotM.Custom["employer"]) != string(refValue(sv.ID)) {
		t.Errorf("Only merged = %+v", gotM)
	}
	if got := e.deal(t, c.owner, d.ID); got.OrganisationID == nil || *got.OrganisationID != sv.ID || got.Version <= d.Version {
		t.Errorf("deal's organisation = %v", got.OrganisationID)
	}
	if len(o.Relationships) != 1 || o.Relationships[0].ID != rel.ID {
		t.Errorf("relationships = %+v", o.Relationships)
	}
	again := mustRun[contact.OrganisationCreated](t, e, c.owner, "organisation.create", contact.CreateOrganisationInput{Name: "x", Domains: []string{"acme-ag.example"}})
	if again.Created || again.ID != sv.ID {
		t.Errorf("create with a moved domain = %v %s", again.Created, again.ID)
	}
	_, err := e.run(c.owner, "organisation.restore", contact.OrganisationInput{OrganisationID: m.ID})
	wantError(t, err, contact.ErrOrganisationMerged)
	_, err = e.run(c.owner, "organisation.merge", contact.MergeOrganisationsInput{SurvivorID: sv.ID, MergedID: m.ID})
	wantError(t, err, contact.ErrOrganisationDeleted)
	_, err = e.run(c.owner, "organisation.merge", contact.MergeOrganisationsInput{SurvivorID: sv.ID, MergedID: sv.ID})
	wantError(t, err, invalid)
	_, err = e.run(c.owner, "organisation.merge", contact.MergeOrganisationsInput{SurvivorID: sv.ID, MergedID: onlyM.ID})
	wantError(t, err, contact.ErrOrganisationNotFound)
}

// R-3.3.8: the union of tags keeps the first's, then the second's not among them whatever their case,
// at most MaxTags.
func TestUniteTags(t *testing.T) {
	if got := contact.UniteTags([]string{"a", "B"}, []string{"b", "c"}); !slices.Equal(got, []string{"a", "B", "c"}) {
		t.Errorf("UniteTags = %v", got)
	}
	many := make([]string, contact.MaxTags)
	for i := range many {
		many[i] = uuid.NewString()
	}
	if got := contact.UniteTags(many, []string{"extra"}); len(got) != contact.MaxTags || slices.Contains(got, "extra") {
		t.Errorf("UniteTags over the limit = %d tags", len(got))
	}
}
