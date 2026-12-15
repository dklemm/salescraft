package activity_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/activity"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/pipeline"
)

// Property (docs/SPEC.md R-2.6, R-3.7.7, R-3.7.9): a member restricted to some lines never sees an
// activity or a note of a deal of another line, through the list, Today or any timeline, nor an event
// naming another line; they see every one of their lines' and every one linked to no deal; and every
// command naming an activity or a note of another line answers as if it did not exist.
func TestLineScopeProperty(t *testing.T) {
	e := newEnv(t)
	rapid.Check(t, func(rt *rapid.T) {
		c := e.newCast(rt)
		type linePipe struct {
			line uuid.UUID
			p    pipeline.Pipeline
			deal deal.Deal
		}
		lines := make([]linePipe, rapid.IntRange(2, 3).Draw(rt, "lines"))
		for i := range lines {
			lines[i].line, lines[i].p = e.newLine(rt, c.owner, "Line "+uuid.NewString())
			lines[i].deal = e.newDeal(rt, c.owner, &lines[i].p, "Deal")
		}
		visible := rapid.SliceOfNDistinct(rapid.IntRange(0, len(lines)-1), 1, len(lines)-1, rapid.ID).Draw(rt, "visible")
		var seeLines []uuid.UUID
		for _, i := range visible {
			seeLines = append(seeLines, lines[i].line)
		}
		m := e.newMember(rt, c.ws, command.RoleMember, seeLines...)
		anna := e.newPerson(rt, c.owner)
		sees := func(line *uuid.UUID) bool { return line == nil || slices.Contains(seeLines, *line) }

		var acts []activity.Activity
		var notes []activity.Note
		for range rapid.IntRange(1, 8).Draw(rt, "records") {
			links := activity.Links{PersonID: &anna.ID}
			assignee := &m.ID // the member's Today shows what is theirs and visible to them
			if k := rapid.IntRange(-1, len(lines)-1).Draw(rt, "deal"); k >= 0 {
				links.DealID = &lines[k].deal.ID
				if !sees(&lines[k].line) {
					assignee = nil // no access to the line: the creator is its assignee
				}
			}
			if rapid.Bool().Draw(rt, "note") {
				notes = append(notes, mustRun[activity.Note](rt, e, c.owner, "note.create", activity.CreateNoteInput{Body: "n", Links: links}))
				continue
			}
			a := mustRun[activity.Activity](rt, e, c.owner, "activity.create", activity.CreateActivityInput{
				ActivityFields: activity.ActivityFields{Type: "task", Subject: "a", DueDate: "2020-01-01", AssigneeID: assignee},
				Links:          links,
			})
			if rapid.Bool().Draw(rt, "done") {
				a = mustRun[activity.CompletedActivity](rt, e, c.owner, "activity.complete", activity.CompleteActivityInput{ActivityID: a.ID}).Activity
			}
			acts = append(acts, a)
		}
		ctx := context.Background()
		listed, err := e.reader.Activities(ctx, m, time.UTC, &activity.Filter{}, nil, 1000)
		if err != nil {
			rt.Fatalf("list: %v", err)
		}
		want := 0
		for i := range acts {
			if sees(acts[i].BusinessLineID) {
				want++
			}
		}
		if len(listed) != want {
			rt.Fatalf("the member lists %d of the %d activities they may see", len(listed), want)
		}
		for _, a := range listed {
			if !sees(a.BusinessLineID) {
				rt.Fatalf("the list shows an activity of a hidden line")
			}
		}
		today, err := e.reader.Today(ctx, m, time.UTC, e.deals, uuid.Nil)
		if err != nil {
			rt.Fatalf("today: %v", err)
		}
		for _, a := range today.Overdue {
			if !sees(a.BusinessLineID) {
				rt.Fatalf("Today shows an activity of a hidden line")
			}
		}
		check := func(tl *activity.Timeline) {
			for _, a := range tl.Planned {
				if !sees(a.BusinessLineID) {
					rt.Fatalf("a timeline plans an activity of a hidden line")
				}
			}
			for _, n := range tl.Pinned {
				if !sees(n.BusinessLineID) {
					rt.Fatalf("a timeline pins a note of a hidden line")
				}
			}
			for _, it := range tl.Items {
				switch {
				case it.Note != nil && !sees(it.Note.BusinessLineID), it.Activity != nil && !sees(it.Activity.BusinessLineID):
					rt.Fatalf("a timeline shows a %s of a hidden line", it.Kind)
				case it.Event != nil:
					for _, ref := range it.Event.Entities {
						if !sees(ref.BusinessLine) {
							rt.Fatalf("a timeline shows %s naming a hidden line", it.Event.Command)
						}
					}
				}
			}
		}
		tl, err := e.reader.Timeline(ctx, m, time.UTC, activity.EntityPerson, anna.ID, nil, 1000)
		if err != nil {
			rt.Fatalf("person timeline: %v", err)
		}
		check(&tl)
		for _, l := range lines {
			tl, err := e.reader.Timeline(ctx, m, time.UTC, activity.EntityDeal, l.deal.ID, nil, 1000)
			if !sees(&l.line) {
				wantError(rt, err, deal.ErrDealNotFound)
				continue
			}
			if err != nil {
				rt.Fatalf("deal timeline: %v", err)
			}
			check(&tl)
		}

		for _, a := range acts {
			if sees(a.BusinessLineID) {
				continue
			}
			for name, in := range map[string]any{
				"activity.update":   activity.UpdateActivityInput{ActivityID: a.ID, Subject: new("x")},
				"activity.complete": activity.CompleteActivityInput{ActivityID: a.ID},
				"activity.reopen":   activity.ActivityTarget{ActivityID: a.ID},
				"activity.delete":   activity.ActivityTarget{ActivityID: a.ID},
				"activity.restore":  activity.ActivityTarget{ActivityID: a.ID},
			} {
				_, err := e.run(m, name, in)
				wantError(rt, err, activity.ErrActivityNotFound)
			}
		}
		for _, n := range notes {
			if sees(n.BusinessLineID) {
				continue
			}
			for name, in := range map[string]any{
				"note.update":  activity.UpdateNoteInput{NoteID: n.ID, Body: "x"},
				"note.pin":     activity.PinNoteInput{NoteID: n.ID, Pinned: true},
				"note.delete":  activity.NoteTarget{NoteID: n.ID},
				"note.restore": activity.NoteTarget{NoteID: n.ID},
			} {
				_, err := e.run(m, name, in)
				wantError(rt, err, activity.ErrNoteNotFound)
			}
		}
	})
}
