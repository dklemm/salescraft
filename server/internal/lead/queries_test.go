package lead_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/activity"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/lead"
)

// markPQL flags the lead as a PQL of a rule with the score, as PQL evaluation (step 08) will.
func (e env) markPQL(t fataler, ws, id uuid.UUID, score int) {
	t.Helper()
	e.exec(t, ws, "UPDATE leads SET pql_rule_ids = ARRAY[$2::uuid], pql_score = $3 WHERE id = $1", id, uuid.Must(uuid.NewV7()), score)
}

func titles(leads []lead.Lead) []string {
	out := make([]string, len(leads))
	for i := range leads {
		out[i] = leads[i].Title
	}
	return out
}

// The inbox (R-3.5.6): the new PQLs first, then newest first; narrowed by line, status, source, PQL,
// owner, person, organisation and a term; a page at a time, the cursor continuing where the page ended
// across the PQLs and the rest.
func TestListLeads(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	anna := e.newPerson(t, c.owner, "Anna Berg")
	acme := e.newOrganisation(t, c.owner, "Acme AG")
	first := e.newLead(t, c.member, c.line, anna, "First")
	mustRun[lead.Lead](t, e, c.agent, "lead.create", lead.CreateLeadInput{BusinessLineID: c.line, OrganisationID: &acme, Title: "Second"})
	e.newLead(t, c.owner, c.line, anna, "Third")
	qualifiedPQL := e.newLead(t, c.owner, c.line, anna, "Qualified PQL")
	e.newLead(t, c.owner, c.other, anna, "Other line")
	e.markPQL(t, c.ws, first.ID, 60)
	e.markPQL(t, c.ws, qualifiedPQL.ID, 90)
	mustRun[lead.UpdatedLead](t, e, c.owner, "lead.qualify", lead.LeadTarget{LeadID: qualifiedPQL.ID})

	if got := titles(e.list(t, c.owner, &lead.Filter{})); !slices.Equal(got, []string{"First", "Other line", "Qualified PQL", "Third", "Second"}) {
		t.Errorf("the inbox: %v", got)
	}
	if got := titles(e.list(t, c.member, &lead.Filter{})); !slices.Equal(got, []string{"First", "Qualified PQL", "Third", "Second"}) {
		t.Errorf("a member restricted to the line: %v", got)
	}
	for name, w := range map[string]struct {
		f    lead.Filter
		want []string
	}{
		"line":         {lead.Filter{BusinessLine: c.other}, []string{"Other line"}},
		"status":       {lead.Filter{Status: lead.StatusQualified}, []string{"Qualified PQL"}},
		"source":       {lead.Filter{Source: lead.SourceAgent}, []string{"Second"}},
		"PQL":          {lead.Filter{PQL: ref(true)}, []string{"First", "Qualified PQL"}},
		"not PQL":      {lead.Filter{PQL: ref(false), BusinessLine: c.line}, []string{"Third", "Second"}},
		"owner":        {lead.Filter{Owner: c.member.ID}, []string{"First"}},
		"person":       {lead.Filter{Person: anna, BusinessLine: c.line}, []string{"First", "Qualified PQL", "Third"}},
		"organisation": {lead.Filter{Organisation: acme}, []string{"Second"}},
		"the title":    {lead.Filter{Q: "THIRD"}, []string{"Third"}},
		"the org name": {lead.Filter{Q: "acme"}, []string{"Second"}},
		"the person":   {lead.Filter{Q: "berg", Status: lead.StatusNew, BusinessLine: c.line}, []string{"First", "Third"}},
		"a wildcard":   {lead.Filter{Q: "%"}, nil},
	} {
		if got := titles(e.list(t, c.owner, &w.f)); !slices.Equal(got, w.want) {
			t.Errorf("%s: %v, want %v", name, got, w.want)
		}
	}

	var pages []string
	var after *lead.Cursor
	for range 10 {
		rows, err := e.reader.Leads(context.Background(), c.owner, &lead.Filter{}, after, 2)
		if err != nil {
			t.Fatal(err)
		}
		page := rows[:min(len(rows), 2)]
		pages = append(pages, titles(page)...)
		if len(rows) <= 2 {
			break
		}
		cur := lead.CursorOf(&page[len(page)-1])
		after = &cur
	}
	if !slices.Equal(pages, []string{"First", "Other line", "Qualified PQL", "Third", "Second"}) {
		t.Errorf("paged: %v", pages)
	}
}

// One lead (R-3.5.6): deleted or not, with its person and organisation as they are now; another line's,
// or none, is lead_not_found.
func TestGetLead(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	anna := e.newPerson(t, c.owner, "Anna", "anna@acme.example")
	acme := mustRun[contact.OrganisationCreated](t, e, c.owner, "organisation.create", contact.CreateOrganisationInput{Name: "Acme", Domains: []string{"acme.example"}}).ID
	l := mustRun[lead.Lead](t, e, c.owner, "lead.create", lead.CreateLeadInput{BusinessLineID: c.line, PersonID: &anna, OrganisationID: &acme})
	mustRun[contact.UpdatedPerson](t, e, c.owner, "person.delete", contact.PersonInput{PersonID: anna})
	mustRun[lead.UpdatedLead](t, e, c.owner, "lead.delete", lead.LeadTarget{LeadID: l.ID})

	got, err := e.reader.Lead(context.Background(), c.member, l.ID)
	if err != nil || got.DeletedAt == nil || got.Person == nil || !got.Person.Deleted || got.Person.Email != "anna@acme.example" ||
		got.Organisation == nil || got.Organisation.Domain != "acme.example" || got.Organisation.Deleted || got.Consent != nil {
		t.Errorf("lead %+v %v", got, err)
	}
	hidden := e.newLead(t, c.owner, c.other, e.newPerson(t, c.owner, "Bert"), "")
	for _, id := range []uuid.UUID{hidden.ID, uuid.Must(uuid.NewV7())} {
		if _, err = e.reader.Lead(context.Background(), c.member, id); !errors.Is(err, lead.ErrLeadNotFound) {
			t.Errorf("%s: %v, want lead_not_found", id, err)
		}
	}
}

// The badges (R-3.5.6): leads in use per line the reader may see, by status, with the new PQLs.
func TestCounts(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	anna := e.newPerson(t, c.owner, "Anna")
	for range 3 {
		e.newLead(t, c.owner, c.line, anna, "")
	}
	pql := e.newLead(t, c.owner, c.line, anna, "PQL")
	e.markPQL(t, c.ws, pql.ID, 70)
	q := e.newLead(t, c.owner, c.line, anna, "")
	mustRun[lead.UpdatedLead](t, e, c.owner, "lead.qualify", lead.LeadTarget{LeadID: q.ID})
	gone := e.newLead(t, c.owner, c.line, anna, "")
	mustRun[lead.UpdatedLead](t, e, c.owner, "lead.delete", lead.LeadTarget{LeadID: gone.ID})
	e.newLead(t, c.owner, c.other, anna, "")

	counts, err := e.reader.Counts(context.Background(), c.member)
	if err != nil || len(counts) != 1 || counts[0] != (lead.InboxCounts{BusinessLineID: c.line, New: 4, Qualified: 1, NewPQL: 1}) {
		t.Errorf("a member's counts: %+v %v", counts, err)
	}
	if counts, err = e.reader.Counts(context.Background(), c.owner); err != nil || len(counts) != 2 {
		t.Errorf("an owner's counts: %+v %v", counts, err)
	}
	empty := e.newCast(t)
	if counts, err = e.reader.Counts(context.Background(), empty.owner); err != nil || counts == nil || len(counts) != 0 {
		t.Errorf("no leads: %#v %v", counts, err)
	}
	if _, err = e.reader.Counts(context.Background(), nil); err == nil {
		t.Error("a query without an actor")
	}
}

// A lead's timeline (R-3.7.9, the timeline's registration point) is the events that name it, newest
// first; another line's lead is lead_not_found; its person's timeline shows the lead's commands too
// (they name the person, as a deal's name its organisation), but not those of another line's lead.
func TestLeadTimeline(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	anna := e.newPerson(t, c.owner, "Anna")
	l := e.newLead(t, c.member, c.line, anna, "")
	mustRun[lead.UpdatedLead](t, e, c.member, "lead.qualify", lead.LeadTarget{LeadID: l.ID})
	mustRun[lead.UpdatedLead](t, e, c.member, "lead.set_score", lead.SetScoreInput{LeadID: l.ID, Score: ref(40)})

	tl, err := e.activities.Timeline(context.Background(), c.member, time.UTC, activity.EntityLead, l.ID, nil, 10)
	if err != nil {
		t.Fatal(err)
	}
	var commands []string
	for _, it := range tl.Items {
		commands = append(commands, it.Event.Command)
	}
	if !slices.Equal(commands, []string{"lead.set_score", "lead.qualify", "lead.create"}) || len(tl.Planned) != 0 || len(tl.Pinned) != 0 {
		t.Errorf("the lead's timeline: %v %+v", commands, tl)
	}
	if tl.Items[0].Actor.Kind != command.ActorUser || tl.Items[0].Actor.Name == "" || tl.Items[0].Event.Changes[0].Field != "score" {
		t.Errorf("the latest item: %+v", tl.Items[0])
	}
	hidden := e.newLead(t, c.owner, c.other, anna, "")
	if _, err = e.activities.Timeline(context.Background(), c.member, time.UTC, activity.EntityLead, hidden.ID, nil, 10); !errors.Is(err, lead.ErrLeadNotFound) {
		t.Errorf("another line's lead: %v", err)
	}
	person, err := e.activities.Timeline(context.Background(), c.member, time.UTC, activity.EntityPerson, anna, nil, 10)
	if err != nil {
		t.Fatal(err)
	}
	commands = commands[:0]
	for _, it := range person.Items {
		commands = append(commands, it.Event.Command)
	}
	if !slices.Equal(commands, []string{"lead.set_score", "lead.qualify", "lead.create", "person.create"}) {
		t.Errorf("the person's timeline shows the lead's commands, not another line's: %v", commands)
	}
}

// Line scope (R-2.6) over every query: a member restricted to some lines lists, counts, reads and
// searches only the leads of those lines, whatever leads exist.
func TestLineScopeOfTheQueries(t *testing.T) {
	e := newEnv(t)
	rapid.Check(t, func(rt *rapid.T) {
		ws := e.newCast(rt)
		inLine := map[uuid.UUID]bool{}
		for _, onLine := range rapid.SliceOfN(rapid.Bool(), 1, 6).Draw(rt, "leads") {
			line := ws.other
			if onLine {
				line = ws.line
			}
			person := e.newPerson(rt, ws.owner, "P")
			l := e.newLead(rt, ws.owner, line, person, "Scoped lead")
			inLine[l.ID] = onLine
			if rapid.Bool().Draw(rt, "qualify") {
				mustRun[lead.UpdatedLead](rt, e, ws.owner, "lead.qualify", lead.LeadTarget{LeadID: l.ID})
			}
		}
		listed := e.list(rt, ws.member, &lead.Filter{})
		for _, l := range listed {
			if !inLine[l.ID] {
				rt.Fatalf("listed another line's lead %s", l.ID)
			}
		}
		want := 0
		for id, ok := range inLine {
			_, err := e.reader.Lead(context.Background(), ws.member, id)
			if ok != (err == nil) || (!ok && !errors.Is(err, lead.ErrLeadNotFound)) {
				rt.Fatalf("lead %s (in the line: %v): %v", id, ok, err)
			}
			if ok {
				want++
			}
		}
		counts, err := e.reader.Counts(context.Background(), ws.member)
		total := int64(0)
		for _, n := range counts {
			if n.BusinessLineID != ws.line {
				rt.Fatalf("counted line %s", n.BusinessLineID)
			}
			total += n.New + n.Qualified
		}
		if err != nil || len(listed) != want || total != int64(want) {
			rt.Fatalf("listed %d, counted %d, want %d (%v)", len(listed), total, want, err)
		}
		res, err := e.search.Search(context.Background(), ws.member, "scoped lead")
		if err != nil || len(res.Leads) != min(want, 5) {
			rt.Fatalf("searched %d, want %d (%v)", len(res.Leads), min(want, 5), err)
		}
	})
}
