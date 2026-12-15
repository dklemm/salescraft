package lead_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/customfield"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/lead"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// Creating a lead (docs/SPEC.md R-3.5.1): of an existing person, or of a person and an organisation
// matched or created as person.create and organisation.create do (a new person linked to the new
// organisation, the title their name); one event naming the lead (in its line), the person and the
// organisation; the source manual for a person, agent for an agent; the creator owns it.
func TestCreateLead(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	anna := e.newPerson(t, c.owner, "Anna Berg", "anna@acme.example")

	res, err := e.run(c.member, "lead.create", lead.CreateLeadInput{
		BusinessLineID:   c.line,
		Person:           &contact.CreatePersonInput{Name: "Anna B.", Emails: []string{"ANNA@acme.example"}},
		Organisation:     &contact.CreateOrganisationInput{Name: "Acme AG", Domains: []string{"https://www.acme.example/about"}},
		TargetPipelineID: &c.pipeline.ID, Tags: []string{" fair ", "Fair", "2026"},
	})
	if err != nil {
		t.Fatal(err)
	}
	l, _ := res.Output.(lead.Lead)
	if l.Person == nil || l.Person.ID != anna || l.Person.Name != "Anna Berg" || l.Person.Email != "anna@acme.example" {
		t.Errorf("the person was not matched by email: %+v", l.Person)
	}
	if l.Organisation == nil || l.Organisation.Name != "Acme AG" || l.Organisation.Domain != "acme.example" {
		t.Errorf("organisation %+v", l.Organisation)
	}
	if l.Title != "Anna Berg" || l.Status != lead.StatusNew || l.Source != lead.SourceManual || l.BusinessLineID != c.line ||
		l.OwnerID == nil || *l.OwnerID != c.member.ID || l.Version != 1 || *l.TargetPipelineID != c.pipeline.ID ||
		!slices.Equal(l.Tags, []string{"fair", "2026"}) || l.PQL || len(l.PQLRuleIDs) != 0 || l.Score != nil ||
		l.CreatedBy.Kind != command.ActorUser || *l.CreatedBy.ID != c.member.ID {
		t.Errorf("created %+v", l)
	}
	wantRefs := []command.EntityRef{command.InLine("lead", l.ID, c.line), {Type: "person", ID: anna}, {Type: "organisation", ID: l.Organisation.ID}}
	if !slices.EqualFunc(res.Entities, wantRefs, refEqual) {
		t.Errorf("entities %+v, want %+v", res.Entities, wantRefs)
	}
	if n := e.eventCount(t, c.ws, "lead.create"); n != 1 || e.eventCount(t, c.ws, "person.create") != 1 || e.eventCount(t, c.ws, "organisation.create") != 0 {
		t.Errorf("events: %d lead.create, and only one event each", n)
	}

	// A new person is linked to the new organisation; a lead of an organisation alone takes its name.
	both := mustRun[lead.Lead](t, e, c.owner, "lead.create", lead.CreateLeadInput{
		BusinessLineID: c.line, Person: &contact.CreatePersonInput{Name: "Bert Ott"}, Organisation: &contact.CreateOrganisationInput{Name: "Globex"},
	})
	p, err := contact.NewReader(e.store).Person(context.Background(), c.owner, both.Person.ID)
	if err != nil || len(p.Organisations) != 1 || p.Organisations[0].OrganisationID != both.Organisation.ID || !p.Organisations[0].Primary {
		t.Errorf("the new person's organisation: %+v %v", p.Organisations, err)
	}
	org := mustRun[lead.Lead](t, e, c.agent, "lead.create", lead.CreateLeadInput{BusinessLineID: c.other, OrganisationID: &both.Organisation.ID})
	if org.Title != "Globex" || org.Person != nil || org.Source != lead.SourceAgent || org.OwnerID != nil || org.CreatedBy.Kind != command.ActorAgent {
		t.Errorf("an agent's lead of an organisation %+v", org)
	}
	titled := mustRun[lead.Lead](t, e, c.owner, "lead.create", lead.CreateLeadInput{BusinessLineID: c.line, PersonID: &anna, Title: "  Webinar signup "})
	if titled.Title != "Webinar signup" {
		t.Errorf("title %q", titled.Title)
	}
}

// What lead.create refuses (R-3.5.1): no person and no organisation, one named twice, a title or tags
// out of their rules, a line the member may not work in or one archived, a target pipeline of another
// line or archived, an unknown or deleted person, an owner without the line, a required custom field
// left out.
func TestCreateLeadRefusals(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	anna := e.newPerson(t, c.owner, "Anna")
	for name, in := range map[string]lead.CreateLeadInput{
		"no subject":                      {BusinessLineID: c.line},
		"the nil person":                  {BusinessLineID: c.line, PersonID: &uuid.Nil},
		"a person twice":                  {BusinessLineID: c.line, PersonID: &anna, Person: &contact.CreatePersonInput{Name: "Anna"}},
		"an organisation twice":           {BusinessLineID: c.line, OrganisationID: &anna, Organisation: &contact.CreateOrganisationInput{Name: "A"}},
		"a blank title":                   {BusinessLineID: c.line, PersonID: &anna, Title: "  "},
		"a title of two lines":            {BusinessLineID: c.line, PersonID: &anna, Title: "a\nb"},
		"a long title":                    {BusinessLineID: c.line, PersonID: &anna, Title: strings.Repeat("t", 201)},
		"a bad tag":                       {BusinessLineID: c.line, PersonID: &anna, Tags: []string{strings.Repeat("t", 51)}},
		"a new person unnamed":            {BusinessLineID: c.line, Person: &contact.CreatePersonInput{Name: " "}},
		"a new organisation's bad domain": {BusinessLineID: c.line, Organisation: &contact.CreateOrganisationInput{Name: "A", Domains: []string{"not a domain"}}},
	} {
		if _, err := e.run(c.owner, "lead.create", in); !errors.Is(err, invalid) {
			t.Errorf("%s: %v, want invalid_input", name, err)
		}
	}
	_, err := e.run(c.member, "lead.create", lead.CreateLeadInput{BusinessLineID: c.other, PersonID: &anna})
	wantError(t, err, command.ErrLineForbidden)
	_, err = e.run(c.owner, "lead.create", lead.CreateLeadInput{BusinessLineID: c.line, PersonID: &anna, TargetPipelineID: &c.otherPipes.ID})
	wantError(t, err, lead.ErrPipelineOtherLine)
	_, err = e.run(c.member, "lead.create", lead.CreateLeadInput{BusinessLineID: c.line, PersonID: &anna, TargetPipelineID: &c.otherPipes.ID})
	wantError(t, err, pipeline.ErrPipelineNotFound)
	_, err = e.run(c.owner, "lead.create", lead.CreateLeadInput{BusinessLineID: c.line, PersonID: ref(uuid.Must(uuid.NewV7()))})
	wantError(t, err, contact.ErrPersonNotFound)
	_, err = e.run(c.owner, "lead.create", lead.CreateLeadInput{BusinessLineID: c.line, OrganisationID: ref(uuid.Must(uuid.NewV7()))})
	wantError(t, err, contact.ErrOrganisationNotFound)
	_, err = e.run(c.owner, "lead.create", lead.CreateLeadInput{BusinessLineID: c.line, PersonID: &anna, OwnerID: &c.member.ID})
	if err != nil {
		t.Errorf("an owner with the line: %v", err)
	}
	_, err = e.run(c.owner, "lead.create", lead.CreateLeadInput{BusinessLineID: c.other, PersonID: &anna, OwnerID: &c.member.ID})
	wantError(t, err, contact.ErrOwnerNoLineAccess)

	mustRun[customfield.CustomField](t, e, c.owner, "custom_field.create", customfield.CreateCustomFieldInput{
		EntityType: customfield.EntityLead, BusinessLineID: &c.line, Key: "budget", Label: "Budget", Type: customfield.TypeNumber, Required: true,
	})
	_, err = e.run(c.owner, "lead.create", lead.CreateLeadInput{BusinessLineID: c.line, PersonID: &anna})
	wantError(t, err, invalid)
	withBudget := mustRun[lead.Lead](t, e, c.owner, "lead.create", lead.CreateLeadInput{
		BusinessLineID: c.line, PersonID: &anna, Custom: contact.Custom{"budget": json.RawMessage(`"5000"`)},
	})
	if string(withBudget.Custom["budget"]) != `"5000"` {
		t.Errorf("custom %s", withBudget.Custom)
	}
	mustRun[lead.Lead](t, e, c.owner, "lead.create", lead.CreateLeadInput{BusinessLineID: c.other, PersonID: &anna}) // the other line has no such field

	mustRun[contact.UpdatedPerson](t, e, c.owner, "person.delete", contact.PersonInput{PersonID: anna})
	_, err = e.run(c.owner, "lead.create", lead.CreateLeadInput{BusinessLineID: c.other, PersonID: &anna})
	wantError(t, err, contact.ErrPersonDeleted)

	mustRun[pipeline.UpdatedPipeline](t, e, c.owner, "pipeline.archive", pipeline.ArchivePipelineInput{PipelineID: c.otherPipes.ID})
	bert := e.newPerson(t, c.owner, "Bert")
	_, err = e.run(c.owner, "lead.create", lead.CreateLeadInput{BusinessLineID: c.other, PersonID: &bert, TargetPipelineID: &c.otherPipes.ID})
	wantError(t, err, pipeline.ErrPipelineArchived)
	mustRun[workspace.UpdatedBusinessLine](t, e, c.owner, "business_line.archive", workspace.BusinessLineInput{BusinessLineID: c.other})
	_, err = e.run(c.owner, "lead.create", lead.CreateLeadInput{BusinessLineID: c.other, PersonID: &bert})
	wantError(t, err, pipeline.ErrBusinessLineArchived)
	if n := e.eventCount(t, c.ws, "lead.create"); n != 3 {
		t.Errorf("%d lead.create events, want the 3 that succeeded", n)
	}
}

// Updating a lead (R-3.5.2): the fields given change, with If-Match; the changes are answered and
// kept; the nil id clears the target pipeline and the owner; a deleted lead is not changed; a member
// never reaches a lead of another line.
func TestUpdateLead(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	anna := e.newPerson(t, c.owner, "Anna")
	l := e.newLead(t, c.member, c.line, anna, "Webinar")

	up := mustRun[lead.UpdatedLead](t, e, c.member, "lead.update", lead.UpdateLeadInput{
		LeadID: l.ID, Title: ref(" Fair "), TargetPipelineID: &c.pipeline.ID, OwnerID: &uuid.Nil, Tags: []string{"hot"},
	}, 1)
	if up.Title != "Fair" || *up.TargetPipelineID != c.pipeline.ID || up.OwnerID != nil || !slices.Equal(up.Tags, []string{"hot"}) || up.Version != 2 {
		t.Errorf("updated %+v", up)
	}
	fields := make([]string, len(up.Changes))
	for i, ch := range up.Changes {
		fields[i] = ch.Field
	}
	if !slices.Equal(fields, []string{"title", "targetPipelineId", "ownerId", "tags"}) {
		t.Errorf("changes %v", fields)
	}
	same := mustRun[lead.UpdatedLead](t, e, c.member, "lead.update", lead.UpdateLeadInput{LeadID: l.ID, Title: ref("Fair")})
	if same.Version != 2 || len(same.Changes) != 0 {
		t.Errorf("an update that changes nothing: %+v", same)
	}
	cleared := mustRun[lead.UpdatedLead](t, e, c.member, "lead.update", lead.UpdateLeadInput{LeadID: l.ID, TargetPipelineID: &uuid.Nil, Tags: []string{}})
	if cleared.TargetPipelineID != nil || len(cleared.Tags) != 0 {
		t.Errorf("cleared %+v", cleared)
	}

	_, err := e.run(c.member, "lead.update", lead.UpdateLeadInput{LeadID: l.ID, Title: ref("Old")}, 1)
	wantError(t, err, command.ErrConflict)
	_, err = e.run(c.member, "lead.update", lead.UpdateLeadInput{LeadID: l.ID, TargetPipelineID: &c.otherPipes.ID})
	wantError(t, err, pipeline.ErrPipelineNotFound)
	_, err = e.run(c.owner, "lead.update", lead.UpdateLeadInput{LeadID: l.ID, TargetPipelineID: &c.otherPipes.ID})
	wantError(t, err, lead.ErrPipelineOtherLine)
	_, err = e.run(c.member, "lead.update", lead.UpdateLeadInput{LeadID: uuid.Must(uuid.NewV7()), Title: ref("X")})
	wantError(t, err, lead.ErrLeadNotFound)
	_, err = e.run(c.member, "lead.update", lead.UpdateLeadInput{LeadID: l.ID, Title: ref(" ")})
	wantError(t, err, invalid)

	hidden := e.newLead(t, c.owner, c.other, anna, "Other line")
	for name, in := range map[string]any{
		"lead.update": lead.UpdateLeadInput{LeadID: hidden.ID, Title: ref("X")}, "lead.set_score": lead.SetScoreInput{LeadID: hidden.ID},
		"lead.qualify": lead.LeadTarget{LeadID: hidden.ID}, "lead.disqualify": lead.DisqualifyInput{LeadID: hidden.ID, Reason: lead.ReasonSpam},
		"lead.reopen": lead.LeadTarget{LeadID: hidden.ID}, "lead.convert": lead.ConvertInput{LeadID: hidden.ID},
		"lead.delete": lead.LeadTarget{LeadID: hidden.ID}, "lead.restore": lead.LeadTarget{LeadID: hidden.ID},
	} {
		if _, err = e.run(c.member, name, in); !errors.Is(err, lead.ErrLeadNotFound) {
			t.Errorf("%s of another line's lead: %v, want lead_not_found", name, err)
		}
	}

	mustRun[lead.UpdatedLead](t, e, c.member, "lead.delete", lead.LeadTarget{LeadID: l.ID})
	_, err = e.run(c.member, "lead.update", lead.UpdateLeadInput{LeadID: l.ID, Title: ref("Gone")})
	wantError(t, err, lead.ErrLeadDeleted)
}

// Scores (R-3.5.2): set by a person or an agent with who set it, cleared when absent; the same score
// changes nothing; one out of 0 to 100 is refused.
func TestSetScore(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	l := e.newLead(t, c.owner, c.line, e.newPerson(t, c.owner, "Anna"), "")

	s := mustRun[lead.UpdatedLead](t, e, c.agent, "lead.set_score", lead.SetScoreInput{LeadID: l.ID, Score: ref(80)})
	if *s.Score != 80 || s.ScoreBy == nil || s.ScoreBy.Kind != command.ActorAgent || *s.ScoreBy.ID != c.agent.ID || s.Version != 2 ||
		len(s.Changes) != 1 || s.Changes[0].Field != "score" || s.Changes[0].From != nil || s.Changes[0].To != 80 {
		t.Errorf("scored %+v", s)
	}
	if same := mustRun[lead.UpdatedLead](t, e, c.owner, "lead.set_score", lead.SetScoreInput{LeadID: l.ID, Score: ref(80)}); same.Version != 2 || same.ScoreBy.Kind != command.ActorAgent {
		t.Errorf("the same score: %+v", same)
	}
	cleared := mustRun[lead.UpdatedLead](t, e, c.owner, "lead.set_score", lead.SetScoreInput{LeadID: l.ID})
	if cleared.Score != nil || cleared.ScoreBy != nil || cleared.Version != 3 {
		t.Errorf("cleared %+v", cleared)
	}
	for _, bad := range []int{-1, 101} {
		_, err := e.run(c.owner, "lead.set_score", lead.SetScoreInput{LeadID: l.ID, Score: ref(bad)})
		wantError(t, err, invalid)
	}
	zero := mustRun[lead.UpdatedLead](t, e, c.owner, "lead.set_score", lead.SetScoreInput{LeadID: l.ID, Score: ref(0)})
	if zero.Score == nil || *zero.Score != 0 || zero.ScoreBy.Kind != command.ActorUser {
		t.Errorf("a score of 0: %+v", zero)
	}
}

// Triage (R-3.5.3): qualify, disqualify with a reason and a note, reopen (which clears them); a move
// the table refuses is 409 lead_status_conflict and writes nothing.
func TestTriage(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	l := e.newLead(t, c.member, c.line, e.newPerson(t, c.owner, "Anna"), "")

	q := mustRun[lead.UpdatedLead](t, e, c.member, "lead.qualify", lead.LeadTarget{LeadID: l.ID}, 1)
	if q.Status != lead.StatusQualified || q.Version != 2 || len(q.Changes) != 1 || q.Changes[0].To != "qualified" {
		t.Errorf("qualified %+v", q)
	}
	_, err := e.run(c.member, "lead.qualify", lead.LeadTarget{LeadID: l.ID})
	wantError(t, err, lead.ErrStatusConflict)
	if !strings.Contains(err.Error(), "the lead is qualified") {
		t.Errorf("the conflict does not name the status: %v", err)
	}
	_, err = e.run(c.member, "lead.disqualify", lead.DisqualifyInput{LeadID: l.ID, Reason: "boring"})
	wantError(t, err, invalid)
	_, err = e.run(c.member, "lead.disqualify", lead.DisqualifyInput{LeadID: l.ID, Reason: lead.ReasonNoBudget, Note: strings.Repeat("n", 1001)})
	wantError(t, err, invalid)
	d := mustRun[lead.UpdatedLead](t, e, c.member, "lead.disqualify", lead.DisqualifyInput{LeadID: l.ID, Reason: lead.ReasonNoBudget, Note: " Next year\nmaybe "}, 2)
	if d.Status != lead.StatusDisqualified || d.DisqualifyReason != lead.ReasonNoBudget || d.DisqualifyNote != "Next year\nmaybe" || len(d.Changes) != 3 {
		t.Errorf("disqualified %+v", d)
	}
	for _, name := range []string{"lead.qualify", "lead.convert"} {
		var in any = lead.LeadTarget{LeadID: l.ID}
		if name == "lead.convert" {
			in = lead.ConvertInput{LeadID: l.ID}
		}
		_, err = e.run(c.member, name, in)
		wantError(t, err, lead.ErrStatusConflict)
	}
	r := mustRun[lead.UpdatedLead](t, e, c.member, "lead.reopen", lead.LeadTarget{LeadID: l.ID})
	if r.Status != lead.StatusNew || r.DisqualifyReason != "" || r.DisqualifyNote != "" {
		t.Errorf("reopened %+v", r)
	}
	_, err = e.run(c.member, "lead.reopen", lead.LeadTarget{LeadID: l.ID})
	wantError(t, err, lead.ErrStatusConflict)
	if n := e.eventCount(t, c.ws, "lead.qualify") + e.eventCount(t, c.ws, "lead.disqualify") + e.eventCount(t, c.ws, "lead.reopen"); n != 3 {
		t.Errorf("%d triage events, want 3", n)
	}
}

// Converting a lead (R-3.5.4) opens exactly one deal through deal creation, in the pipeline given,
// else the target, else the line's first; with the lead's title, owner, person, organisation and tags;
// gives the person and the organisation a relationship (prospect) with the line when they have none;
// marks the lead converted naming the deal; one event naming the lead, the deal, the person, the
// organisation and the relationships created.
func TestConvert(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	acme := e.newOrganisation(t, c.owner, "Acme")
	anna := e.newPerson(t, c.owner, "Anna")
	mustRun[contact.Relationship](t, e, c.owner, "relationship.create", contact.CreateRelationshipInput{
		BusinessLineID: c.line, OrganisationID: &acme, Status: contact.StatusCustomer,
	})
	l := mustRun[lead.Lead](t, e, c.member, "lead.create", lead.CreateLeadInput{
		BusinessLineID: c.line, PersonID: &anna, OrganisationID: &acme, Title: "Acme rollout", Tags: []string{"fair"},
	})

	res, err := e.run(c.member, "lead.convert", lead.ConvertInput{LeadID: l.ID, Motion: deal.Motion{AmountMinor: ref(int64(500000))}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	out, _ := res.Output.(lead.ConvertedLead)
	d := out.Deal
	if out.Status != lead.StatusConverted || out.ConvertedDealID == nil || *out.ConvertedDealID != d.ID || out.Version != 2 {
		t.Errorf("converted %+v", out.Lead)
	}
	if d.Title != "Acme rollout" || d.PipelineID != c.pipeline.ID || d.StageID != c.pipeline.Stages[0].ID || d.BusinessLineID != c.line ||
		*d.OrganisationID != acme || *d.OwnerID != c.member.ID || len(d.People) != 1 || d.People[0].PersonID != anna ||
		!slices.Equal(d.Tags, []string{"fair"}) || d.ValueMinor != 500000 || d.Currency != "EUR" {
		t.Errorf("deal %+v", d)
	}
	rels := contact.NewReader(e.store)
	p, err := rels.Person(context.Background(), c.owner, anna)
	if err != nil || len(p.Relationships) != 1 || p.Relationships[0].BusinessLineID != c.line || p.Relationships[0].Status != contact.StatusProspect {
		t.Errorf("the person's relationship: %+v %v", p.Relationships, err)
	}
	o, err := rels.Organisation(context.Background(), c.owner, acme)
	if err != nil || len(o.Relationships) != 1 || o.Relationships[0].Status != contact.StatusCustomer {
		t.Errorf("the organisation's relationship is kept: %+v %v", o.Relationships, err)
	}
	types := map[string]int{}
	for _, r := range res.Entities {
		types[r.Type]++
	}
	if types["lead"] != 1 || types["deal"] != 1 || types["person"] != 1 || types["organisation"] != 1 || types["relationship"] != 1 || len(res.Entities) != 5 {
		t.Errorf("entities %+v", res.Entities)
	}
	if e.eventCount(t, c.ws, "lead.convert") != 1 || e.eventCount(t, c.ws, "deal.create") != 0 {
		t.Error("a conversion is one event of its own")
	}
	var deals int
	e.query(t, c.ws, "SELECT count(*) FROM deals", nil, &deals)
	if deals != 1 {
		t.Errorf("%d deals, want exactly 1", deals)
	}
	_, err = e.run(c.member, "lead.convert", lead.ConvertInput{LeadID: l.ID})
	wantError(t, err, lead.ErrStatusConflict)
	e.query(t, c.ws, "SELECT count(*) FROM deals", nil, &deals)
	if deals != 1 {
		t.Errorf("a second conversion opened a deal: %d", deals)
	}
}

// An integration's lead has source api (R-3.5.1) and no owner: an integration is no member.
func TestCreateLeadByAnIntegration(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	anna := e.newPerson(t, c.owner, "Anna")
	integration := &command.Actor{
		Kind: command.ActorIntegration, ID: uuid.Must(uuid.NewV7()), Workspace: c.ws, Lines: command.OnlyLines(c.line), Scope: []string{"lead.create"},
	}
	l := mustRun[lead.Lead](t, e, integration, "lead.create", lead.CreateLeadInput{BusinessLineID: c.line, PersonID: &anna})
	if l.Source != lead.SourceAPI || l.OwnerID != nil {
		t.Errorf("an integration's lead: %+v", l)
	}
}

// Converting a lead of an organisation only (R-3.5.4) opens a deal without people, and only the
// organisation gets a relationship with the line.
func TestConvertAnOrganisationOnlyLead(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	acme := e.newOrganisation(t, c.owner, "Acme")
	l := mustRun[lead.Lead](t, e, c.owner, "lead.create", lead.CreateLeadInput{BusinessLineID: c.line, OrganisationID: &acme})
	res, err := e.run(c.owner, "lead.convert", lead.ConvertInput{LeadID: l.ID})
	if err != nil {
		t.Fatal(err)
	}
	out, _ := res.Output.(lead.ConvertedLead)
	if d := out.Deal; len(d.People) != 0 || d.OrganisationID == nil || *d.OrganisationID != acme {
		t.Errorf("deal %+v", d)
	}
	var rels, orgRels int
	e.query(t, c.ws, "SELECT count(*), count(*) FILTER (WHERE organisation_id = $1 AND business_line_id = $2 AND status = 'prospect') FROM relationships",
		[]any{acme, c.line}, &rels, &orgRels)
	if rels != 1 || orgRels != 1 {
		t.Errorf("%d relationships (%d of the organisation as a prospect), want just the organisation's", rels, orgRels)
	}
	for _, r := range res.Entities {
		if r.ID == uuid.Nil {
			t.Errorf("an entity without an id: %+v", r)
		}
	}
}

// Whatever deal creation refuses, conversion refuses, and writes nothing (R-3.5.4), also when the
// refusal comes from the lead's own data: its person deleted since, or its owner no longer in its line.
func TestConvertRefusedByTheLeadsOwnData(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	anna, bert := e.newPerson(t, c.owner, "Anna"), e.newPerson(t, c.owner, "Bert")
	gone := e.newLead(t, c.owner, c.line, anna, "Person gone")
	mustRun[contact.UpdatedPerson](t, e, c.owner, "person.delete", contact.PersonInput{PersonID: anna})

	mover := e.newMember(t, c.ws, command.RoleMember)
	moved := mustRun[lead.Lead](t, e, c.owner, "lead.create", lead.CreateLeadInput{BusinessLineID: c.line, PersonID: &bert, OwnerID: &mover.ID})
	var membership uuid.UUID
	e.query(t, c.ws, "SELECT id FROM memberships WHERE user_id = $1", []any{mover.ID}, &membership)
	mustRun[workspace.Membership](t, e, c.owner, "membership.change_access", workspace.ChangeAccessInput{MembershipID: membership, Lines: []uuid.UUID{c.other}})

	for _, r := range []struct {
		name string
		lead uuid.UUID
		want *command.Error
	}{
		{"its person deleted", gone.ID, contact.ErrPersonDeleted},
		{"its owner without the line", moved.ID, contact.ErrOwnerNoLineAccess},
	} {
		_, err := e.run(c.owner, "lead.convert", lead.ConvertInput{LeadID: r.lead})
		wantError(t, err, r.want)
		var deals, rels int
		e.query(t, c.ws, "SELECT (SELECT count(*) FROM deals), (SELECT count(*) FROM relationships)", nil, &deals, &rels)
		if got, gerr := e.reader.Lead(context.Background(), c.owner, r.lead); deals != 0 || rels != 0 || gerr != nil || got.Status != lead.StatusNew || got.Version != 1 {
			t.Errorf("%s: a refused conversion wrote: %d deals, %d relationships, %+v %v", r.name, deals, rels, got, gerr)
		}
	}
	if n := e.eventCount(t, c.ws, "lead.convert"); n != 0 {
		t.Errorf("%d lead.convert events, want none", n)
	}
}

// Which pipeline a conversion takes (R-3.5.4), and what it refuses: another line's pipeline, a stage of
// another pipeline, a line with no pipeline in use; a refusal writes nothing (no deal, the lead new).
func TestConvertPipelines(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	anna := e.newPerson(t, c.owner, "Anna")
	second := mustRun[pipeline.Pipeline](t, e, c.owner, "pipeline.create", pipeline.CreatePipelineInput{
		BusinessLineID: c.line, Name: "Renewals", Template: pipeline.TemplateGeneric,
	})

	byTarget := mustRun[lead.Lead](t, e, c.owner, "lead.create", lead.CreateLeadInput{BusinessLineID: c.line, PersonID: &anna, TargetPipelineID: &second.ID})
	if d := mustRun[lead.ConvertedLead](t, e, c.owner, "lead.convert", lead.ConvertInput{LeadID: byTarget.ID}).Deal; d.PipelineID != second.ID || d.StageID != second.Stages[0].ID {
		t.Errorf("the target pipeline: %+v", d)
	}
	asked := e.newLead(t, c.owner, c.line, anna, "Asked")
	d := mustRun[lead.ConvertedLead](t, e, c.owner, "lead.convert", lead.ConvertInput{
		LeadID: asked.ID, PipelineID: &second.ID, StageID: &second.Stages[1].ID, Title: "Renewal 2027",
	}).Deal
	if d.PipelineID != second.ID || d.StageID != second.Stages[1].ID || d.Title != "Renewal 2027" {
		t.Errorf("the pipeline and stage asked for: %+v", d)
	}

	l := e.newLead(t, c.owner, c.line, anna, "Refused")
	_, err := e.run(c.owner, "lead.convert", lead.ConvertInput{LeadID: l.ID, PipelineID: &c.otherPipes.ID})
	wantError(t, err, lead.ErrPipelineOtherLine)
	_, err = e.run(c.owner, "lead.convert", lead.ConvertInput{LeadID: l.ID, StageID: &second.Stages[0].ID})
	wantError(t, err, pipeline.ErrStageNotFound)
	_, err = e.run(c.owner, "lead.convert", lead.ConvertInput{LeadID: l.ID, Title: "a\tb"})
	wantError(t, err, invalid)

	mustRun[pipeline.UpdatedPipeline](t, e, c.owner, "pipeline.archive", pipeline.ArchivePipelineInput{PipelineID: c.otherPipes.ID})
	none := e.newLead(t, c.owner, c.other, anna, "No pipeline")
	_, err = e.run(c.owner, "lead.convert", lead.ConvertInput{LeadID: none.ID})
	wantError(t, err, lead.ErrNoPipeline)
	var deals int
	e.query(t, c.ws, "SELECT count(*) FROM deals", nil, &deals)
	if got, gerr := e.reader.Lead(context.Background(), c.owner, l.ID); deals != 2 || gerr != nil || got.Status != lead.StatusNew {
		t.Errorf("a refused conversion wrote: %d deals, %+v %v", deals, got, gerr)
	}
}

// Deleting and restoring (R-3.5.5): a deleted lead leaves the inbox, keeps its page, is not changed;
// deleting it again or restoring a lead in use changes nothing.
func TestDeleteRestore(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	l := e.newLead(t, c.owner, c.line, e.newPerson(t, c.owner, "Anna"), "")

	d := mustRun[lead.UpdatedLead](t, e, c.member, "lead.delete", lead.LeadTarget{LeadID: l.ID}, 1)
	if d.DeletedAt == nil || d.Version != 2 || len(d.Changes) != 1 || d.Changes[0].Field != "deletedAt" {
		t.Errorf("deleted %+v", d)
	}
	if again := mustRun[lead.UpdatedLead](t, e, c.member, "lead.delete", lead.LeadTarget{LeadID: l.ID}); again.Version != 2 || len(again.Changes) != 0 {
		t.Errorf("deleted again %+v", again)
	}
	if len(e.list(t, c.member, &lead.Filter{})) != 0 || len(e.list(t, c.member, &lead.Filter{Deleted: true})) != 1 {
		t.Error("a deleted lead is in the inbox")
	}
	for _, name := range []string{"lead.qualify", "lead.reopen"} {
		_, err := e.run(c.member, name, lead.LeadTarget{LeadID: l.ID})
		wantError(t, err, lead.ErrLeadDeleted)
	}
	r := mustRun[lead.UpdatedLead](t, e, c.member, "lead.restore", lead.LeadTarget{LeadID: l.ID})
	if r.DeletedAt != nil || r.Version != 3 {
		t.Errorf("restored %+v", r)
	}
	if again := mustRun[lead.UpdatedLead](t, e, c.member, "lead.restore", lead.LeadTarget{LeadID: l.ID}); again.Version != 3 || len(again.Changes) != 0 {
		t.Errorf("restored again %+v", again)
	}
}

// Restoring a lead whose person has another lead in use for the same product (one lead per person and
// product, docs/assumptions/inbound.md#a7) is 409 lead_exists. Product leads come from ingest (step
// 07); the product is set here as ingest will.
func TestRestoreKeepsOneLeadPerProduct(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	anna := e.newPerson(t, c.owner, "Anna")
	product := mustRun[pipeline.Product](t, e, c.owner, "product.create", pipeline.CreateProductInput{BusinessLineID: c.line, Name: "App"})
	first := e.newLead(t, c.owner, c.line, anna, "First")
	mustRun[lead.UpdatedLead](t, e, c.owner, "lead.delete", lead.LeadTarget{LeadID: first.ID})
	second := e.newLead(t, c.owner, c.line, anna, "Second")
	e.exec(t, c.ws, "UPDATE leads SET product_id = $1", product.ID)
	_, err := e.run(c.owner, "lead.restore", lead.LeadTarget{LeadID: first.ID})
	wantError(t, err, lead.ErrLeadExists)
	mustRun[lead.UpdatedLead](t, e, c.owner, "lead.delete", lead.LeadTarget{LeadID: second.ID})
	mustRun[lead.UpdatedLead](t, e, c.owner, "lead.restore", lead.LeadTarget{LeadID: first.ID})
}

// Any sequence of lead commands, run against the database, keeps the lead's row true to its status
// (the CHECKs: converted names its deal, disqualified its reason) and answers each refused move with
// lead_status_conflict, the status the transition table gives.
func TestCommandSequencesKeepTheStatusTrue(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	anna := e.newPerson(t, c.owner, "Anna")
	rapid.Check(t, func(rt *rapid.T) {
		l := e.newLead(rt, c.owner, c.line, anna, "")
		status := lead.StatusNew
		for _, a := range rapid.SliceOfN(rapid.SampledFrom(lead.Actions), 1, 8).Draw(rt, "actions") {
			var in any
			switch a {
			case lead.ActionQualify, lead.ActionReopen:
				in = lead.LeadTarget{LeadID: l.ID}
			case lead.ActionDisqualify:
				in = lead.DisqualifyInput{LeadID: l.ID, Reason: rapid.SampledFrom(lead.Reasons).Draw(rt, "reason")}
			case lead.ActionConvert:
				in = lead.ConvertInput{LeadID: l.ID}
			}
			want, terr := lead.Transition(status, a)
			_, err := e.run(c.owner, "lead."+string(a), in)
			if (terr == nil) != (err == nil) || (err != nil && !errors.Is(err, lead.ErrStatusConflict)) {
				rt.Fatalf("%s from %s: %v, the table says %v", a, status, err, terr)
			}
			if err == nil {
				status = want
			}
			got, gerr := e.reader.Lead(context.Background(), c.owner, l.ID)
			if gerr != nil || got.Status != status || (got.ConvertedDealID != nil) != (status == lead.StatusConverted) ||
				(got.DisqualifyReason != "") != (status == lead.StatusDisqualified) {
				rt.Fatalf("after %s: %+v %v, want %s", a, got, gerr, status)
			}
		}
	})
}

func refEqual(a, b command.EntityRef) bool {
	return a.Type == b.Type && a.ID == b.ID && (a.BusinessLine == nil) == (b.BusinessLine == nil) &&
		(a.BusinessLine == nil || *a.BusinessLine == *b.BusinessLine)
}
