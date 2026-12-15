package activity_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/activity"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// R-3.7.1: the workspace's own activity types: a key no other type has (built-in ones included), a
// label unique among the types in use; relabelled with changes, archived (once), then refused for new
// activities while those that have it keep it. Only owners and admins change them; everyone reads them.
func TestActivityTypes(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	demo := mustRun[activity.ActivityType](t, e, c.owner, "activity_type.create", activity.CreateActivityTypeInput{Key: "demo", Label: " Demo ", Icon: "presentation"})
	if demo.Key != "demo" || demo.Label != "Demo" || demo.Icon != "presentation" || demo.BuiltIn || demo.ID == nil {
		t.Errorf("type %+v", demo)
	}
	_, err := e.run(c.owner, "activity_type.create", activity.CreateActivityTypeInput{Key: "call", Label: "Ring"})
	wantError(t, err, activity.ErrActivityTypeKeyTaken)
	_, err = e.run(c.owner, "activity_type.create", activity.CreateActivityTypeInput{Key: "demo", Label: "Other"})
	wantError(t, err, activity.ErrActivityTypeKeyTaken)
	_, err = e.run(c.owner, "activity_type.create", activity.CreateActivityTypeInput{Key: "demo2", Label: "DEMO"})
	wantError(t, err, activity.ErrActivityTypeLabelTaken)
	for _, bad := range []activity.CreateActivityTypeInput{{Key: "Demo", Label: "x"}, {Key: "d", Label: " "}, {Key: "d", Label: "x", Icon: "Big Icon"}} {
		_, err = e.run(c.owner, "activity_type.create", bad)
		wantError(t, err, invalid)
	}
	_, err = e.run(c.member, "activity_type.create", activity.CreateActivityTypeInput{Key: "lunch", Label: "Lunch"})
	wantError(t, err, command.ErrForbidden)

	upd := mustRun[activity.UpdatedActivityType](t, e, c.owner, "activity_type.update", activity.UpdateActivityTypeInput{ActivityTypeID: *demo.ID, Label: new("Product demo")}, demo.Version)
	if upd.Label != "Product demo" || len(upd.Changes) != 1 || upd.Changes[0].Field != "label" {
		t.Errorf("update %+v", upd)
	}
	_, err = e.run(c.owner, "activity_type.update", activity.UpdateActivityTypeInput{ActivityTypeID: *demo.ID, Icon: new("x")}, demo.Version)
	wantError(t, err, command.ErrConflict)
	_, err = e.run(c.owner, "activity_type.update", activity.UpdateActivityTypeInput{ActivityTypeID: uuid.Must(uuid.NewV7())})
	wantError(t, err, activity.ErrActivityTypeNotFound)

	person := e.newPerson(t, c.owner)
	kept := mustRun[activity.Activity](t, e, c.owner, "activity.create", activity.CreateActivityInput{
		ActivityFields: activity.ActivityFields{Type: "demo", Subject: "Show the product", DueDate: "2030-01-01"}, Links: activity.Links{PersonID: &person.ID},
	})
	archived := mustRun[activity.UpdatedActivityType](t, e, c.owner, "activity_type.archive", activity.ActivityTypeTarget{ActivityTypeID: *demo.ID})
	if archived.ArchivedAt == nil || len(archived.Changes) != 1 {
		t.Errorf("archive %+v", archived)
	}
	if again := mustRun[activity.UpdatedActivityType](t, e, c.owner, "activity_type.archive", activity.ActivityTypeTarget{ActivityTypeID: *demo.ID}); len(again.Changes) != 0 {
		t.Errorf("archiving again changed %v", again.Changes)
	}
	_, err = e.run(c.owner, "activity_type.update", activity.UpdateActivityTypeInput{ActivityTypeID: *demo.ID, Label: new("Again")})
	wantError(t, err, activity.ErrActivityTypeArchived)
	_, err = e.run(c.owner, "activity.create", activity.CreateActivityInput{
		ActivityFields: activity.ActivityFields{Type: "demo", Subject: "Again", DueDate: "2030-01-01"}, Links: activity.Links{PersonID: &person.ID},
	})
	wantError(t, err, activity.ErrActivityTypeArchived)
	_, err = e.run(c.owner, "activity.create", activity.CreateActivityInput{
		ActivityFields: activity.ActivityFields{Type: "lunch", Subject: "Lunch", DueDate: "2030-01-01"}, Links: activity.Links{PersonID: &person.ID},
	})
	wantError(t, err, activity.ErrActivityTypeNotFound)
	// The activity keeps its archived type, and changes that leave the type alone still go through.
	kept2 := mustRun[activity.UpdatedActivity](t, e, c.owner, "activity.update", activity.UpdateActivityInput{ActivityID: kept.ID, Subject: new("Show it")})
	if kept2.Type != "demo" || kept2.Subject != "Show it" {
		t.Errorf("activity of an archived type %+v", kept2)
	}

	ctx := context.Background()
	types, err := e.reader.ActivityTypes(ctx, c.member, false)
	if err != nil || len(types) != 5 || !types[0].BuiltIn || types[0].Key != "call" {
		t.Errorf("types in use %+v %v", types, err)
	}
	if all, _ := e.reader.ActivityTypes(ctx, c.member, true); len(all) != 6 || all[5].Key != "demo" || all[5].ArchivedAt == nil {
		t.Errorf("all types %+v", all)
	}
}

// R-3.7.2: activity.create links an activity to a deal (taking its line), a person or an
// organisation; it is due on a day or at a time, exactly one; its assignee is the creator unless
// another member with access to the line is named. A done one touches its deal.
func TestCreateActivity(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	d := e.newDeal(t, c.owner, &c.p, "Partnership")
	anna := e.newPerson(t, c.owner)
	acme := mustRun[contact.OrganisationCreated](t, e, c.owner, "organisation.create", contact.CreateOrganisationInput{Name: "Acme"}).Organisation
	at := time.Now().Add(48 * time.Hour).Truncate(time.Second)

	call := mustRun[activity.Activity](t, e, c.member, "activity.create", activity.CreateActivityInput{
		ActivityFields: activity.ActivityFields{Type: "call", Subject: "  Intro call ", DueAt: &at, DurationMinutes: 30, Body: "Ask about\n\tbudget"},
		Links:          activity.Links{DealID: &d.ID, PersonID: &anna.ID},
	})
	if call.Subject != "Intro call" || call.BusinessLineID == nil || *call.BusinessLineID != c.line || call.DealID == nil || *call.PersonID != anna.ID {
		t.Errorf("activity %+v", call)
	}
	if call.AssigneeID == nil || *call.AssigneeID != c.member.ID || call.Done || call.Due != deal.DueUpcoming || call.DurationMinutes != 30 || !call.DueAt.Equal(at) {
		t.Errorf("assignee %v, done %v, due %s, duration %d, at %v", call.AssigneeID, call.Done, call.Due, call.DurationMinutes, call.DueAt)
	}
	if call.CreatedBy.Kind != command.ActorUser || *call.CreatedBy.ID != c.member.ID {
		t.Errorf("created by %+v", call.CreatedBy)
	}
	orgOnly := e.task(t, c.owner, "Send brochure", "2020-01-01", activity.Links{OrganisationID: &acme.ID, DealID: &uuid.Nil})
	if orgOnly.BusinessLineID != nil || orgOnly.DealID != nil || orgOnly.Due != deal.DueOverdue {
		t.Errorf("an organisation's activity %+v", orgOnly)
	}

	refusals := []struct {
		name string
		in   activity.CreateActivityInput
		who  *command.Actor
		want *command.Error
	}{
		{"no link", activity.CreateActivityInput{ActivityFields: activity.ActivityFields{Type: "task", Subject: "x", DueDate: "2030-01-01"}}, c.owner, invalid},
		{"both dues", activity.CreateActivityInput{ActivityFields: activity.ActivityFields{Type: "task", Subject: "x", DueDate: "2030-01-01", DueAt: &at}, Links: activity.Links{PersonID: &anna.ID}}, c.owner, invalid},
		{"no due", activity.CreateActivityInput{ActivityFields: activity.ActivityFields{Type: "task", Subject: "x"}, Links: activity.Links{PersonID: &anna.ID}}, c.owner, invalid},
		{"bad day", activity.CreateActivityInput{ActivityFields: activity.ActivityFields{Type: "task", Subject: "x", DueDate: "2030-02-30"}, Links: activity.Links{PersonID: &anna.ID}}, c.owner, invalid},
		{"subject with a line break", activity.CreateActivityInput{ActivityFields: activity.ActivityFields{Type: "task", Subject: "a\nb", DueDate: "2030-01-01"}, Links: activity.Links{PersonID: &anna.ID}}, c.owner, invalid},
		// Not UTF-8: refused like a control character, the one rule of command.CheckLine (review finding
		// server-inbound duplication, 2026-12-15), not left to fail in the database.
		{"subject not UTF-8", activity.CreateActivityInput{ActivityFields: activity.ActivityFields{Type: "task", Subject: "a\xffb", DueDate: "2030-01-01"}, Links: activity.Links{PersonID: &anna.ID}}, c.owner, invalid},
		{"long duration", activity.CreateActivityInput{ActivityFields: activity.ActivityFields{Type: "task", Subject: "x", DueDate: "2030-01-01", DurationMinutes: 1441}, Links: activity.Links{PersonID: &anna.ID}}, c.owner, invalid},
		{"no such deal", activity.CreateActivityInput{ActivityFields: activity.ActivityFields{Type: "task", Subject: "x", DueDate: "2030-01-01"}, Links: activity.Links{DealID: ref(uuid.Must(uuid.NewV7()))}}, c.owner, deal.ErrDealNotFound},
		{"no such person", activity.CreateActivityInput{ActivityFields: activity.ActivityFields{Type: "task", Subject: "x", DueDate: "2030-01-01"}, Links: activity.Links{PersonID: ref(uuid.Must(uuid.NewV7()))}}, c.owner, contact.ErrPersonNotFound},
		{"assignee not a member", activity.CreateActivityInput{ActivityFields: activity.ActivityFields{Type: "task", Subject: "x", DueDate: "2030-01-01", AssigneeID: ref(uuid.Must(uuid.NewV7()))}, Links: activity.Links{PersonID: &anna.ID}}, c.owner, contact.ErrOwnerNotMember},
	}
	for _, r := range refusals {
		_, err := e.run(r.who, "activity.create", r.in)
		if err == nil {
			t.Errorf("%s: accepted", r.name)
			continue
		}
		wantError(t, err, r.want)
	}

	// An assignee must have access to the deal's line; agents are never assignees (docs/assumptions/crm-core.md#a7).
	otherLine, otherP := e.newLine(t, c.owner, "Product")
	other := e.newDeal(t, c.owner, &otherP, "Other")
	_, err := e.run(c.owner, "activity.create", activity.CreateActivityInput{
		ActivityFields: activity.ActivityFields{Type: "task", Subject: "x", DueDate: "2030-01-01", AssigneeID: &c.member.ID}, Links: activity.Links{DealID: &other.ID},
	})
	wantError(t, err, contact.ErrOwnerNoLineAccess)
	_ = otherLine

	// Deleted records take no activities.
	e.must(t, c.owner, "person.delete", contact.PersonInput{PersonID: anna.ID})
	_, err = e.run(c.owner, "activity.create", activity.CreateActivityInput{
		ActivityFields: activity.ActivityFields{Type: "task", Subject: "x", DueDate: "2030-01-01"}, Links: activity.Links{PersonID: &anna.ID},
	})
	wantError(t, err, contact.ErrPersonDeleted)
	e.must(t, c.owner, "deal.delete", deal.Target{DealID: other.ID})
	_, err = e.run(c.owner, "activity.create", activity.CreateActivityInput{
		ActivityFields: activity.ActivityFields{Type: "task", Subject: "x", DueDate: "2030-01-01"}, Links: activity.Links{DealID: &other.ID},
	})
	wantError(t, err, deal.ErrDealDeleted)

	// A call logged as done touches its deal: it no longer rots.
	e.exec(t, c.ws, "UPDATE deals SET touched_at = now() - interval '60 days' WHERE id = $1", d.ID)
	if before := e.deal(t, c.owner, d.ID); !before.Rotting || before.IdleDays < 59 {
		t.Fatalf("a deal untouched for 60 days: rotting %v, idle %d", before.Rotting, before.IdleDays)
	}
	logged := mustRun[activity.Activity](t, e, c.owner, "activity.create", activity.CreateActivityInput{
		ActivityFields: activity.ActivityFields{Type: "call", Subject: "Checked in", DueDate: day(time.Now(), time.UTC, 0)}, Links: activity.Links{DealID: &d.ID}, Done: true,
	})
	if !logged.Done || logged.DoneAt == nil || logged.DoneBy == nil || *logged.DoneBy.ID != c.owner.ID || logged.Due != deal.DueDone {
		t.Errorf("logged call %+v", logged)
	}
	if after := e.deal(t, c.owner, d.ID); after.Rotting || after.IdleDays != 0 || after.Version != d.Version {
		t.Errorf("after the call: rotting %v, idle %d, version %d (was %d)", after.Rotting, after.IdleDays, after.Version, d.Version)
	}
}

// R-3.7.3: activity.update changes the fields given and answers what changed; a due day becomes a due
// time and back; the nil id removes the assignee; a stale version is a conflict.
func TestUpdateActivity(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	d := e.newDeal(t, c.owner, &c.p, "Partnership")
	a := e.task(t, c.owner, "Prepare", "2030-05-01", activity.Links{DealID: &d.ID})
	at := time.Date(2030, 5, 2, 9, 30, 0, 0, time.UTC)
	u := mustRun[activity.UpdatedActivity](t, e, c.owner, "activity.update", activity.UpdateActivityInput{
		ActivityID: a.ID, Type: new("meeting"), Subject: new("Workshop"), DueAt: &at, DurationMinutes: new(90), AssigneeID: &c.member.ID, Body: new("Agenda"),
	}, a.Version)
	if u.Type != "meeting" || u.Subject != "Workshop" || u.DueDate != "" || !u.DueAt.Equal(at) || u.DurationMinutes != 90 || *u.AssigneeID != c.member.ID || u.Body != "Agenda" {
		t.Errorf("updated %+v", u)
	}
	var fields []string
	for _, ch := range u.Changes {
		fields = append(fields, ch.Field)
	}
	if want := []string{"type", "subject", "dueDate", "dueAt", "durationMinutes", "assigneeId", "body"}; !slices.Equal(fields, want) {
		t.Errorf("changes %v, want %v", fields, want)
	}
	back := mustRun[activity.UpdatedActivity](t, e, c.owner, "activity.update", activity.UpdateActivityInput{ActivityID: a.ID, DueDate: new("2030-05-03"), AssigneeID: &uuid.Nil, DurationMinutes: new(0)})
	if back.DueDate != "2030-05-03" || back.DueAt != nil || back.AssigneeID != nil || back.DurationMinutes != 0 {
		t.Errorf("back %+v", back)
	}
	if same := mustRun[activity.UpdatedActivity](t, e, c.owner, "activity.update", activity.UpdateActivityInput{ActivityID: a.ID, Subject: new("Workshop")}); len(same.Changes) != 0 || same.Version != back.Version {
		t.Errorf("an update changing nothing: %v, version %d", same.Changes, same.Version)
	}
	_, err := e.run(c.owner, "activity.update", activity.UpdateActivityInput{ActivityID: a.ID, Subject: new("Old")}, a.Version)
	wantError(t, err, command.ErrConflict)
	_, err = e.run(c.owner, "activity.update", activity.UpdateActivityInput{ActivityID: a.ID, DueDate: new("2030-01-01"), DueAt: &at})
	wantError(t, err, invalid)
	_, err = e.run(c.owner, "activity.update", activity.UpdateActivityInput{ActivityID: a.ID, Type: new("lunch")})
	wantError(t, err, activity.ErrActivityTypeNotFound)
	_, err = e.run(c.owner, "activity.update", activity.UpdateActivityInput{ActivityID: uuid.Must(uuid.NewV7()), Subject: new("x")})
	wantError(t, err, activity.ErrActivityNotFound)
}

// R-3.7.4: activity.complete marks an activity done and, in the same command and event, schedules the
// next one, linked to the same records and assigned as the completed one; completing what is done
// changes nothing; activity.reopen opens it again.
func TestCompleteActivity(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	d := e.newDeal(t, c.owner, &c.p, "Partnership")
	anna := e.newPerson(t, c.owner)
	first := mustRun[activity.Activity](t, e, c.owner, "activity.create", activity.CreateActivityInput{
		ActivityFields: activity.ActivityFields{Type: "call", Subject: "Intro", DueDate: "2030-01-01", AssigneeID: &c.member.ID},
		Links:          activity.Links{DealID: &d.ID, PersonID: &anna.ID},
	})
	if got := e.deal(t, c.owner, d.ID); got.NextActivity == nil || got.NextActivity.ID != first.ID || got.NextActivityMissing {
		t.Errorf("the deal's next activity %+v, missing %v", got.NextActivity, got.NextActivityMissing)
	}
	e.exec(t, c.ws, "UPDATE deals SET touched_at = now() - interval '30 days' WHERE id = $1", d.ID)
	events := e.eventCount(t, c.ws, "activity.complete")
	done := mustRun[activity.CompletedActivity](t, e, c.owner, "activity.complete", activity.CompleteActivityInput{
		ActivityID: first.ID, Next: &activity.ActivityFields{Type: "meeting", Subject: "Demo", DueDate: "2030-02-01"},
	}, first.Version)
	if !done.Done || done.DoneBy == nil || *done.DoneBy.ID != c.owner.ID || len(done.Changes) != 1 || done.Changes[0].Field != "done" {
		t.Errorf("completed %+v", done.UpdatedActivity)
	}
	next := done.Next
	if next == nil || next.Subject != "Demo" || *next.DealID != d.ID || *next.PersonID != anna.ID || *next.BusinessLineID != c.line || *next.AssigneeID != c.member.ID {
		t.Fatalf("next %+v", next)
	}
	if n := e.eventCount(t, c.ws, "activity.complete") - events; n != 1 || e.eventCount(t, c.ws, "activity.create") != 1 {
		t.Errorf("%d complete events; create events %d (the next one comes with the completion)", n, e.eventCount(t, c.ws, "activity.create"))
	}
	got := e.deal(t, c.owner, d.ID)
	if got.NextActivity == nil || got.NextActivity.ID != next.ID || got.IdleDays != 0 || got.Rotting {
		t.Errorf("after completing: next %+v, idle %d, rotting %v", got.NextActivity, got.IdleDays, got.Rotting)
	}

	again := mustRun[activity.CompletedActivity](t, e, c.owner, "activity.complete", activity.CompleteActivityInput{ActivityID: first.ID})
	if len(again.Changes) != 0 || again.Next != nil || !again.DoneAt.Equal(*done.DoneAt) {
		t.Errorf("completing again %+v", again)
	}
	_, err := e.run(c.owner, "activity.complete", activity.CompleteActivityInput{ActivityID: next.ID, Next: &activity.ActivityFields{Type: "task", Subject: "x"}})
	wantError(t, err, invalid)

	reopened := mustRun[activity.UpdatedActivity](t, e, c.owner, "activity.reopen", activity.ActivityTarget{ActivityID: first.ID})
	if reopened.Done || reopened.DoneAt != nil || reopened.DoneBy != nil || len(reopened.Changes) != 1 {
		t.Errorf("reopened %+v", reopened)
	}
	if open := mustRun[activity.UpdatedActivity](t, e, c.owner, "activity.reopen", activity.ActivityTarget{ActivityID: first.ID}); len(open.Changes) != 0 {
		t.Errorf("reopening an open activity changed %v", open.Changes)
	}

	// Without an assignee of its own, the next one is the completer's.
	lone := e.task(t, c.member, "Follow up", "2030-03-01", activity.Links{PersonID: &anna.ID})
	cleared := mustRun[activity.UpdatedActivity](t, e, c.member, "activity.update", activity.UpdateActivityInput{ActivityID: lone.ID, AssigneeID: &uuid.Nil})
	if cleared.AssigneeID != nil {
		t.Fatal("assignee not cleared")
	}
	n := mustRun[activity.CompletedActivity](t, e, c.member, "activity.complete", activity.CompleteActivityInput{
		ActivityID: lone.ID, Next: &activity.ActivityFields{Type: "email", Subject: "Mail", DueDate: "2030-03-02"},
	})
	if n.Next.AssigneeID == nil || *n.Next.AssigneeID != c.member.ID || n.Next.BusinessLineID != nil {
		t.Errorf("next of an unassigned activity %+v", n.Next)
	}
}

// R-3.7.7: activity.delete deletes softly (out of every list, not changed until restored);
// activity.restore brings it back; either again changes nothing.
func TestDeleteAndRestoreActivity(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	anna := e.newPerson(t, c.owner)
	a := e.task(t, c.owner, "Prepare", "2030-05-01", activity.Links{PersonID: &anna.ID})
	del := mustRun[activity.UpdatedActivity](t, e, c.owner, "activity.delete", activity.ActivityTarget{ActivityID: a.ID}, a.Version)
	if del.DeletedAt == nil || len(del.Changes) != 1 || del.Changes[0].Field != "deletedAt" {
		t.Errorf("deleted %+v", del)
	}
	if again := mustRun[activity.UpdatedActivity](t, e, c.owner, "activity.delete", activity.ActivityTarget{ActivityID: a.ID}); len(again.Changes) != 0 {
		t.Errorf("deleting again changed %v", again.Changes)
	}
	for name, in := range map[string]any{
		"activity.update":   activity.UpdateActivityInput{ActivityID: a.ID, Subject: new("x")},
		"activity.complete": activity.CompleteActivityInput{ActivityID: a.ID},
		"activity.reopen":   activity.ActivityTarget{ActivityID: a.ID},
	} {
		_, err := e.run(c.owner, name, in)
		wantError(t, err, activity.ErrActivityDeleted)
	}
	if list := e.activities(t, c.owner, &activity.Filter{Person: anna.ID}); len(list) != 0 {
		t.Errorf("a deleted activity listed: %+v", list)
	}
	res := mustRun[activity.UpdatedActivity](t, e, c.owner, "activity.restore", activity.ActivityTarget{ActivityID: a.ID})
	if res.DeletedAt != nil || len(e.activities(t, c.owner, &activity.Filter{Person: anna.ID})) != 1 {
		t.Errorf("restored %+v", res)
	}
}

// R-3.7.7: an activity of a deal belongs to the deal's line: a member who may not see the line gets
// activity_not_found from every command and never sees it listed; one linked only to a person is seen
// by everyone. The event of an activity records its line. Activities of an archived line are not
// changed.
func TestActivityLineScope(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	hiddenLine, hiddenP := e.newLine(t, c.owner, "Hidden")
	hidden := e.newDeal(t, c.owner, &hiddenP, "Secret")
	anna := e.newPerson(t, c.owner)
	secret := e.task(t, c.owner, "Secret call", "2030-01-01", activity.Links{DealID: &hidden.ID, PersonID: &anna.ID})
	open := e.task(t, c.owner, "Open call", "2030-01-02", activity.Links{PersonID: &anna.ID})

	for name, in := range map[string]any{
		"activity.update":   activity.UpdateActivityInput{ActivityID: secret.ID, Subject: new("x")},
		"activity.complete": activity.CompleteActivityInput{ActivityID: secret.ID},
		"activity.reopen":   activity.ActivityTarget{ActivityID: secret.ID},
		"activity.delete":   activity.ActivityTarget{ActivityID: secret.ID},
		"activity.restore":  activity.ActivityTarget{ActivityID: secret.ID},
	} {
		_, err := e.run(c.member, name, in)
		wantError(t, err, activity.ErrActivityNotFound)
	}
	_, err := e.run(c.member, "activity.create", activity.CreateActivityInput{
		ActivityFields: activity.ActivityFields{Type: "task", Subject: "x", DueDate: "2030-01-01"}, Links: activity.Links{DealID: &hidden.ID},
	})
	wantError(t, err, deal.ErrDealNotFound)
	list := e.activities(t, c.member, &activity.Filter{Person: anna.ID})
	if len(list) != 1 || list[0].ID != open.ID {
		t.Errorf("the member sees %+v, want only the open call", list)
	}
	if all := e.activities(t, c.owner, &activity.Filter{Person: anna.ID}); len(all) != 2 {
		t.Errorf("the owner sees %d activities, want 2", len(all))
	}
	var lines []uuid.UUID
	err = e.store.WithTenant(context.Background(), c.ws, func(_ *db.Queries, tx pgx.Tx) error {
		rows, qerr := tx.Query(context.Background(), `SELECT el.business_line_id FROM event_lines el JOIN events ev ON ev.id = el.event_id
			WHERE ev.command = 'activity.create' AND ev.entities @> jsonb_build_array(jsonb_build_object('type', 'activity', 'id', $1::uuid))`, secret.ID)
		if qerr != nil {
			return qerr
		}
		defer rows.Close()
		for rows.Next() {
			var l uuid.UUID
			if serr := rows.Scan(&l); serr != nil {
				return serr
			}
			lines = append(lines, l)
		}
		return rows.Err()
	})
	if err != nil || !slices.Equal(lines, []uuid.UUID{hiddenLine}) {
		t.Errorf("the event's lines %v %v, want the deal's", lines, err)
	}

	e.must(t, c.owner, "business_line.archive", workspace.BusinessLineInput{BusinessLineID: hiddenLine})
	_, err = e.run(c.owner, "activity.update", activity.UpdateActivityInput{ActivityID: secret.ID, Subject: new("x")})
	wantError(t, err, pipeline.ErrBusinessLineArchived)
}

// activities lists the activities as the actor sees them, in UTC.
func (e env) activities(t *testing.T, a *command.Actor, f *activity.Filter) []activity.Activity {
	t.Helper()
	out, err := e.reader.Activities(context.Background(), a, time.UTC, f, nil, 1000)
	if err != nil {
		t.Fatalf("list activities: %v", err)
	}
	return out
}

// deal reads a deal as the actor sees it.
func (e env) deal(t *testing.T, a *command.Actor, id uuid.UUID) deal.Deal {
	t.Helper()
	d, err := e.deals.Deal(context.Background(), a, id)
	if err != nil {
		t.Fatalf("read deal %s: %v", id, err)
	}
	return d
}

// must runs a command that must succeed.
func (e env) must(t *testing.T, a *command.Actor, name string, in any) {
	t.Helper()
	if _, err := e.run(a, name, in); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
}
