package activity_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/activity"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/lead"
)

// describe is each item of a timeline as kind:what (a note's text, an activity's subject, an event's
// command), in order.
func describe(items []activity.TimelineItem) []string {
	out := []string{}
	for _, it := range items {
		switch {
		case it.Note != nil:
			out = append(out, "note:"+it.Note.Body)
		case it.Activity != nil:
			out = append(out, "activity:"+it.Activity.Subject)
		case it.Event != nil:
			out = append(out, "event:"+it.Event.Command)
		}
	}
	return out
}

// R-3.7.9: a deal's timeline shows its planned activities and pinned notes, then its notes, done
// activities and the events that changed it, newest first, each with who did it (the person's name);
// the activity and note commands show as the activities and notes themselves. Pages follow on by
// their cursor, the planned and pinned ones only on the first.
func TestDealTimeline(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	d := e.newDeal(t, c.owner, &c.p, "Partnership")
	mustRun[activity.Note](t, e, c.member, "note.create", activity.CreateNoteInput{Body: "Met at the fair", Links: activity.Links{DealID: &d.ID}})
	planned := e.task(t, c.owner, "Send proposal", "2030-01-10", activity.Links{DealID: &d.ID})
	call := e.task(t, c.owner, "Intro call", "2030-01-01", activity.Links{DealID: &d.ID})
	e.must(t, c.member, "activity.complete", activity.CompleteActivityInput{ActivityID: call.ID})
	e.must(t, c.owner, "deal.update", deal.UpdateDealInput{DealID: d.ID, Title: new("Strategic partnership")})
	mustRun[activity.Note](t, e, c.owner, "note.create", activity.CreateNoteInput{Body: "Key account", Pinned: true, Links: activity.Links{DealID: &d.ID}})

	tl := e.timeline(t, c.member, activity.EntityDeal, d.ID, nil, 100)
	want := []string{"note:Key account", "event:deal.update", "activity:Intro call", "note:Met at the fair", "event:deal.create"}
	if got := describe(tl.Items); !slices.Equal(got, want) {
		t.Fatalf("items %v, want %v", got, want)
	}
	if len(tl.Planned) != 1 || tl.Planned[0].ID != planned.ID || len(tl.Pinned) != 1 || tl.Pinned[0].Body != "Key account" {
		t.Errorf("planned %v, pinned %v", subjects(tl.Planned), tl.Pinned)
	}
	update := tl.Items[1]
	if update.Actor.Kind != command.ActorUser || *update.Actor.ID != c.owner.ID || !strings.HasPrefix(update.Actor.Name, "User ") {
		t.Errorf("the update's actor %+v", update.Actor)
	}
	if ch := update.Event.Changes; len(ch) != 1 || ch[0].Field != "title" || ch[0].From != "Partnership" || ch[0].To != "Strategic partnership" {
		t.Errorf("the update's changes %+v", ch)
	}
	if ents := update.Event.Entities; len(ents) == 0 || ents[0].Type != "deal" || ents[0].BusinessLine == nil || *ents[0].BusinessLine != c.line {
		t.Errorf("the update's entities %+v", ents)
	}
	if a := tl.Items[2]; a.Actor.ID == nil || *a.Actor.ID != c.member.ID || a.Activity.DoneAt == nil || !a.At.Equal(*a.Activity.DoneAt) {
		t.Errorf("the call: done by %+v at %v", a.Actor, a.At)
	}
	for i := 1; i < len(tl.Items); i++ {
		if tl.Items[i].At.After(tl.Items[i-1].At) {
			t.Errorf("item %d is newer than the one before", i)
		}
	}

	var paged []activity.TimelineItem
	var after *activity.TimelineCursor
	for page := 0; ; page++ {
		p := e.timeline(t, c.member, activity.EntityDeal, d.ID, after, 2)
		if page > 0 && (len(p.Planned) != 0 || len(p.Pinned) != 0) {
			t.Errorf("page %d repeats the planned and pinned ones", page)
		}
		items := p.Items[:min(len(p.Items), 2)]
		paged = append(paged, items...)
		if len(p.Items) <= 2 {
			break
		}
		cur := activity.TimelineCursorOf(&items[len(items)-1])
		after = &cur
	}
	if got := describe(paged); !slices.Equal(got, want) {
		t.Errorf("paged %v, want %v", got, want)
	}

	_, err := e.reader.Timeline(context.Background(), c.member, time.UTC, activity.EntityDeal, uuid.Must(uuid.NewV7()), nil, 10)
	wantError(t, err, deal.ErrDealNotFound)
	_, err = e.reader.Timeline(context.Background(), c.member, time.UTC, activity.EntityPerson, uuid.Must(uuid.NewV7()), nil, 10)
	wantError(t, err, contact.ErrPersonNotFound)
	_, err = e.reader.Timeline(context.Background(), c.member, time.UTC, activity.EntityOrganisation, uuid.Must(uuid.NewV7()), nil, 10)
	wantError(t, err, contact.ErrOrganisationNotFound)
	// A lead has a timeline since inbound/02 (R-3.7.9; docs/decisions/2026-12-15-leads-reach-crm-core-through-exported-in-transaction-entry-p.md):
	// a deal's id is no lead, and another kind is none.
	_, err = e.reader.Timeline(context.Background(), c.member, time.UTC, activity.EntityLead, d.ID, nil, 10)
	wantError(t, err, lead.ErrLeadNotFound)
	_, err = e.reader.Timeline(context.Background(), c.member, time.UTC, activity.EntityType("quote"), d.ID, nil, 10)
	wantError(t, err, invalid)
}

// R-3.7.9 (R-2.6): a person's timeline shows a member only what the lines they may see allow: no note,
// activity or event of a deal of another line; a deal of another line has no timeline for them.
func TestTimelineLineScope(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	_, hiddenP := e.newLine(t, c.owner, "Hidden")
	anna := e.newPerson(t, c.owner)
	hidden := mustRun[deal.Deal](t, e, c.owner, "deal.create", deal.CreateDealInput{PipelineID: hiddenP.ID, Title: "Secret", People: []deal.PersonRole{{PersonID: anna.ID}}})
	mustRun[activity.Note](t, e, c.owner, "note.create", activity.CreateNoteInput{Body: "About Anna", Links: activity.Links{PersonID: &anna.ID}})
	mustRun[activity.Note](t, e, c.owner, "note.create", activity.CreateNoteInput{Body: "Secret note", Pinned: true, Links: activity.Links{PersonID: &anna.ID, DealID: &hidden.ID}})
	secret := e.task(t, c.owner, "Secret call", "2030-01-01", activity.Links{PersonID: &anna.ID, DealID: &hidden.ID})
	e.must(t, c.owner, "activity.complete", activity.CompleteActivityInput{ActivityID: secret.ID})
	e.task(t, c.owner, "Secret plan", "2030-01-02", activity.Links{PersonID: &anna.ID, DealID: &hidden.ID})
	e.must(t, c.owner, "person.update", contact.UpdatePersonInput{PersonID: anna.ID, Title: new("CEO")})

	all := e.timeline(t, c.owner, activity.EntityPerson, anna.ID, nil, 100)
	if got := describe(all.Items); !slices.Equal(got, []string{"event:person.update", "activity:Secret call", "note:Secret note", "note:About Anna", "event:deal.create", "event:person.create"}) {
		t.Errorf("the owner's timeline %v", got)
	}
	if len(all.Planned) != 1 || len(all.Pinned) != 1 {
		t.Errorf("the owner's planned %d, pinned %d", len(all.Planned), len(all.Pinned))
	}
	mine := e.timeline(t, c.member, activity.EntityPerson, anna.ID, nil, 100)
	if got := describe(mine.Items); !slices.Equal(got, []string{"event:person.update", "note:About Anna", "event:person.create"}) {
		t.Errorf("the member's timeline %v", got)
	}
	if len(mine.Planned) != 0 || len(mine.Pinned) != 0 {
		t.Errorf("the member sees planned %v, pinned %v", subjects(mine.Planned), mine.Pinned)
	}
	_, err := e.reader.Timeline(context.Background(), c.member, time.UTC, activity.EntityDeal, hidden.ID, nil, 10)
	wantError(t, err, deal.ErrDealNotFound)
}

// timeline reads a record's timeline as the actor sees it, in UTC.
func (e env) timeline(t *testing.T, a *command.Actor, entity activity.EntityType, id uuid.UUID, after *activity.TimelineCursor, limit int) activity.Timeline {
	t.Helper()
	out, err := e.reader.Timeline(context.Background(), a, time.UTC, entity, id, after, limit)
	if err != nil {
		t.Fatalf("timeline: %v", err)
	}
	return out
}

// R-3.7.9: an event carries the records it named, each person and organisation with its name, read
// with the page, so the reader sees who and what without reading each record; a deal has no name there.
func TestTimelineNamesTheRecords(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	anna := e.newPerson(t, c.owner)
	acme := mustRun[contact.OrganisationCreated](t, e, c.owner, "organisation.create", contact.CreateOrganisationInput{Name: "Acme"}).Organisation
	e.must(t, c.owner, "person.link_organisation", contact.LinkOrganisationInput{PersonID: anna.ID, OrganisationID: acme.ID})
	d := mustRun[deal.Deal](t, e, c.owner, "deal.create", deal.CreateDealInput{PipelineID: c.p.ID, Title: "Pilot", OrganisationID: &acme.ID, People: []deal.PersonRole{{PersonID: anna.ID}}})

	tl := e.timeline(t, c.member, activity.EntityOrganisation, acme.ID, nil, 100)
	names := map[string]string{}
	for _, it := range tl.Items {
		if it.Event == nil {
			continue
		}
		for _, ent := range it.Event.Entities {
			names[it.Event.Command+"/"+ent.Type+"/"+ent.ID.String()] = ent.Name
		}
	}
	want := map[string]string{
		"organisation.create/organisation/" + acme.ID.String():      "Acme",
		"person.link_organisation/person/" + anna.ID.String():       "Anna",
		"person.link_organisation/organisation/" + acme.ID.String(): "Acme",
		"deal.create/deal/" + d.ID.String():                         "",
		"deal.create/organisation/" + acme.ID.String():              "Acme",
		"deal.create/person/" + anna.ID.String():                    "Anna",
	}
	for k, v := range want {
		if got, ok := names[k]; !ok || got != v {
			t.Errorf("%s: name %q (present %v), want %q", k, got, ok, v)
		}
	}
}

// R-3.7.9: the first page shows at most 100 planned activities and 100 pinned notes, and says when the
// record has more, so the reader can be told the list is cut (an assumption, not confirmed: the review
// loop lists it in docs/assumptions/crm-core.md).
func TestTimelineSaysWhenPlannedAndPinnedAreCut(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	anna := e.newPerson(t, c.owner)
	links := activity.Links{PersonID: &anna.ID}
	for i := range activity.MaxPlanned {
		e.task(t, c.owner, fmt.Sprintf("Call %d", i), "2030-01-01", links)
		mustRun[activity.Note](t, e, c.owner, "note.create", activity.CreateNoteInput{Body: fmt.Sprintf("Pin %d", i), Pinned: true, Links: links})
	}
	full := e.timeline(t, c.owner, activity.EntityPerson, anna.ID, nil, 10)
	if len(full.Planned) != activity.MaxPlanned || full.PlannedMore || len(full.Pinned) != activity.MaxPlanned || full.PinnedMore {
		t.Errorf("at the cap: planned %d (more %v), pinned %d (more %v)", len(full.Planned), full.PlannedMore, len(full.Pinned), full.PinnedMore)
	}
	e.task(t, c.owner, "One more", "2030-01-02", links)
	mustRun[activity.Note](t, e, c.owner, "note.create", activity.CreateNoteInput{Body: "One more", Pinned: true, Links: links})
	over := e.timeline(t, c.owner, activity.EntityPerson, anna.ID, nil, 10)
	if len(over.Planned) != activity.MaxPlanned || !over.PlannedMore || len(over.Pinned) != activity.MaxPlanned || !over.PinnedMore {
		t.Errorf("over the cap: planned %d (more %v), pinned %d (more %v)", len(over.Planned), over.PlannedMore, len(over.Pinned), over.PinnedMore)
	}
	if over.Pinned[0].Body != "One more" || over.Planned[len(over.Planned)-1].Subject == "One more" {
		t.Errorf("the newest pinned note first and the latest due activity cut: %q, %q", over.Pinned[0].Body, over.Planned[len(over.Planned)-1].Subject)
	}
}
