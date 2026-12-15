package activity_test

import (
	"context"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/activity"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
)

// R-3.7.2, R-3.7.5: an agent's activity has no assignee unless it names one, and records the agent
// as its creator; an agent's note records the agent as its author, who alone changes its text, and
// deletes and restores it; an agent is never the author of another's note (a user's, or another
// agent's, even one with the user's id). crmd itself deletes and restores any note.
func TestAgentAndSystemActors(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	anna := e.newPerson(t, c.owner)
	agent := &command.Actor{Kind: command.ActorAgent, ID: uuid.Must(uuid.NewV7()), Workspace: c.ws, Role: command.RoleMember, Lines: command.AllLines()}
	other := &command.Actor{Kind: command.ActorAgent, ID: uuid.Must(uuid.NewV7()), Workspace: c.ws, Role: command.RoleMember, Lines: command.AllLines()}
	system := &command.Actor{Kind: command.ActorSystem, Workspace: c.ws}

	a := e.task(t, agent, "Research", "2030-01-01", activity.Links{PersonID: &anna.ID})
	if a.AssigneeID != nil || a.CreatedBy.Kind != command.ActorAgent || a.CreatedBy.ID == nil || *a.CreatedBy.ID != agent.ID {
		t.Errorf("an agent's activity: assignee %v, created by %+v", a.AssigneeID, a.CreatedBy)
	}
	named := mustRun[activity.Activity](t, e, agent, "activity.create", activity.CreateActivityInput{
		ActivityFields: activity.ActivityFields{Type: "call", Subject: "Call", DueDate: "2030-01-01", AssigneeID: &c.member.ID}, Links: activity.Links{PersonID: &anna.ID},
	})
	if named.AssigneeID == nil || *named.AssigneeID != c.member.ID {
		t.Errorf("an agent's activity naming an assignee: %v", named.AssigneeID)
	}

	mine := mustRun[activity.Note](t, e, agent, "note.create", activity.CreateNoteInput{Body: "Found their website", Links: activity.Links{PersonID: &anna.ID}})
	if mine.Author.Kind != command.ActorAgent || mine.Author.ID == nil || *mine.Author.ID != agent.ID {
		t.Errorf("an agent's note: author %+v", mine.Author)
	}
	if u := mustRun[activity.UpdatedNote](t, e, agent, "note.update", activity.UpdateNoteInput{NoteID: mine.ID, Body: "Found their site"}); u.Body != "Found their site" {
		t.Errorf("the agent's own note: %+v", u)
	}
	if d := mustRun[activity.UpdatedNote](t, e, agent, "note.delete", activity.NoteTarget{NoteID: mine.ID}); d.DeletedAt == nil {
		t.Errorf("the agent deleting its note: %+v", d)
	}
	if r := mustRun[activity.UpdatedNote](t, e, agent, "note.restore", activity.NoteTarget{NoteID: mine.ID}); r.DeletedAt != nil {
		t.Errorf("the agent restoring its note: %+v", r)
	}

	users := mustRun[activity.Note](t, e, c.member, "note.create", activity.CreateNoteInput{Body: "Met at the fair", Links: activity.Links{PersonID: &anna.ID}})
	sameID := *agent
	sameID.ID = c.member.ID // an agent with the user's id is not the user
	for _, n := range []struct {
		who  *command.Actor
		note activity.Note
	}{{agent, users}, {&sameID, users}, {other, mine}, {c.member, mine}} {
		_, err := e.run(n.who, "note.update", activity.UpdateNoteInput{NoteID: n.note.ID, Body: "Not mine"})
		wantError(t, err, activity.ErrNotAuthor)
		_, err = e.run(n.who, "note.delete", activity.NoteTarget{NoteID: n.note.ID})
		wantError(t, err, activity.ErrNotAuthor)
	}
	if d := mustRun[activity.UpdatedNote](t, e, c.owner, "note.delete", activity.NoteTarget{NoteID: mine.ID}); d.DeletedAt == nil {
		t.Errorf("an owner deleting an agent's note: %+v", d)
	}

	for _, n := range []activity.Note{users, mine} {
		if d := mustRun[activity.UpdatedNote](t, e, system, "note.delete", activity.NoteTarget{NoteID: n.ID}); d.DeletedAt == nil {
			t.Errorf("crmd deleting a note: %+v", d)
		}
		if r := mustRun[activity.UpdatedNote](t, e, system, "note.restore", activity.NoteTarget{NoteID: n.ID}); r.DeletedAt != nil {
			t.Errorf("crmd restoring a note: %+v", r)
		}
	}
	_, err := e.run(system, "note.update", activity.UpdateNoteInput{NoteID: users.ID, Body: "Not crmd's"})
	wantError(t, err, activity.ErrNotAuthor)
}

// R-3.7.4 (docs/assumptions/crm-core.md, the inherited assignee): the next activity inherits the
// completed one's assignee only while they may still be assigned to its line; one who lost access
// gives way to the completer (or, for an agent, nobody), while naming them is still refused.
func TestCompleteWithAnAssigneeWhoLostTheLine(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	d := e.newDeal(t, c.owner, &c.p, "Partnership")
	bob := e.newMember(t, c.ws, command.RoleMember, c.line)
	agent := &command.Actor{Kind: command.ActorAgent, ID: uuid.Must(uuid.NewV7()), Workspace: c.ws, Role: command.RoleMember, Lines: command.AllLines()}
	plan := func() activity.Activity {
		return mustRun[activity.Activity](t, e, c.owner, "activity.create", activity.CreateActivityInput{
			ActivityFields: activity.ActivityFields{Type: "call", Subject: "Call", DueDate: "2030-01-01", AssigneeID: &bob.ID}, Links: activity.Links{DealID: &d.ID},
		})
	}
	next := &activity.ActivityFields{Type: "email", Subject: "Follow up", DueDate: "2030-01-02"}

	kept := mustRun[activity.CompletedActivity](t, e, c.owner, "activity.complete", activity.CompleteActivityInput{ActivityID: plan().ID, Next: next})
	if kept.Next.AssigneeID == nil || *kept.Next.AssigneeID != bob.ID {
		t.Fatalf("while Bob has the line, the next one is his: %v", kept.Next.AssigneeID)
	}

	call, agentsCall, named := plan(), plan(), plan()
	e.exec(t, c.ws, "DELETE FROM membership_lines WHERE membership_id = (SELECT id FROM memberships WHERE user_id = $1)", bob.ID)
	done := mustRun[activity.CompletedActivity](t, e, c.owner, "activity.complete", activity.CompleteActivityInput{ActivityID: call.ID, Next: next})
	if !done.Done || done.Next == nil || done.Next.AssigneeID == nil || *done.Next.AssigneeID != c.owner.ID {
		t.Errorf("Bob lost the line: the next one is the completer's, got %+v", done.Next)
	}
	byAgent := mustRun[activity.CompletedActivity](t, e, agent, "activity.complete", activity.CompleteActivityInput{ActivityID: agentsCall.ID, Next: next})
	if byAgent.Next == nil || byAgent.Next.AssigneeID != nil {
		t.Errorf("completed by an agent: the next one has no assignee, got %+v", byAgent.Next)
	}
	asked := *next
	asked.AssigneeID = &bob.ID
	_, err := e.run(c.owner, "activity.complete", activity.CompleteActivityInput{ActivityID: named.ID, Next: &asked})
	wantError(t, err, contact.ErrOwnerNoLineAccess)
	if got := e.activities(t, c.owner, &activity.Filter{Deal: d.ID, Due: "done"}); len(got) != 3 {
		t.Errorf("the refused completion completed nothing: %d done, want 3", len(got))
	}
}

// R-3.7.1: the workspace's own types come after the built-in ones by label, whatever its case,
// whenever they were created; a type is not relabelled to a label in use, whatever its case.
func TestActivityTypeOrderAndRelabel(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	for _, in := range []activity.CreateActivityTypeInput{{Key: "workshop", Label: "Workshop"}, {Key: "beta", Label: "beta call"}, {Key: "alpha", Label: "Alpha"}} {
		mustRun[activity.ActivityType](t, e, c.owner, "activity_type.create", in)
	}
	keys := func() []string {
		t.Helper()
		types, err := e.reader.ActivityTypes(context.Background(), c.member, false)
		if err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, ty := range types {
			out = append(out, ty.Key)
		}
		return out
	}
	if got, want := keys(), []string{"call", "meeting", "email", "task", "deadline", "alpha", "beta", "workshop"}; !slices.Equal(got, want) {
		t.Errorf("types %v, want %v", got, want)
	}
	types, err := e.reader.ActivityTypes(context.Background(), c.member, false)
	if err != nil {
		t.Fatal(err)
	}
	alpha := types[5]
	_, err = e.run(c.owner, "activity_type.update", activity.UpdateActivityTypeInput{ActivityTypeID: *alpha.ID, Label: new(" WORKSHOP ")})
	wantError(t, err, activity.ErrActivityTypeLabelTaken)
	mustRun[activity.UpdatedActivityType](t, e, c.owner, "activity_type.update", activity.UpdateActivityTypeInput{ActivityTypeID: *alpha.ID, Label: new("Zoom")})
	if got, want := keys(), []string{"call", "meeting", "email", "task", "deadline", "beta", "workshop", "alpha"}; !slices.Equal(got, want) {
		t.Errorf("after relabelling: %v, want %v", got, want)
	}
}

// R-3.7.9: a timeline item's moment is its page's, which the page and its cursor are ordered by: an
// activity reopened between the page and the read of its records is shown at the moment it was done
// (a regression: its done time, read by the second statement, was dereferenced and panicked).
func TestTimelineItemOfAnActivityReopenedMeanwhile(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	anna := e.newPerson(t, c.owner)
	a := e.task(t, c.owner, "Call", "2030-01-01", activity.Links{PersonID: &anna.ID})
	done := mustRun[activity.CompletedActivity](t, e, c.owner, "activity.complete", activity.CompleteActivityInput{ActivityID: a.ID})
	page := activity.PageRow(activity.KindActivity, a.ID, *done.DoneAt)
	mustRun[activity.UpdatedActivity](t, e, c.owner, "activity.reopen", activity.ActivityTarget{ActivityID: a.ID})
	items, err := activity.TimelineItemsOf(context.Background(), e.store, c.owner, page)
	if err != nil || len(items) != 1 {
		t.Fatalf("items %+v %v", items, err)
	}
	if it := items[0]; it.Kind != activity.KindActivity || !it.At.Equal(*done.DoneAt) || it.Activity == nil || it.Activity.Done {
		t.Errorf("the reopened activity's item %+v", it)
	}
}
