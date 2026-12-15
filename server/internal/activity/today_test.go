package activity_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/activity"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/deal"
)

// subjects are the activities' subjects, in order.
func subjects(as []activity.Activity) []string {
	out := []string{}
	for i := range as {
		out = append(out, as[i].Subject)
	}
	return out
}

// titles are the deals' titles, in order.
func titles(ds []deal.Deal) []string {
	out := []string{}
	for i := range ds {
		out = append(out, ds[i].Title)
	}
	return out
}

// R-3.7.8, R-3.6.11: Today is the reader's: the open activities assigned to them that are overdue and
// due today, in their time zone, by when due; and the open deals they own without a next activity
// and rotting. Done, upcoming and others' activities, and closed and others' deals, are not in it.
func TestToday(t *testing.T) {
	now := time.Date(2030, 6, 15, 14, 0, 0, 0, time.UTC) // 02:00 on the 16th in Auckland
	e := newEnv(t).at(now)
	c := e.newCast(t)
	me := c.owner
	anna := e.newPerson(t, me)
	busy := e.newDeal(t, me, &c.p, "Busy")
	idle := e.newDeal(t, me, &c.p, "Idle")
	older := e.newDeal(t, me, &c.p, "Older")
	theirs := mustRun[deal.Deal](t, e, me, "deal.create", deal.CreateDealInput{PipelineID: c.p.ID, Title: "Theirs", OwnerID: &c.member.ID})
	won := e.newDeal(t, me, &c.p, "Won")
	e.must(t, me, "deal.win", deal.Target{DealID: won.ID})
	for id, days := range map[uuid.UUID]int{busy.ID: 1, idle.ID: 20, older.ID: 40, theirs.ID: 40, won.ID: 40} {
		e.exec(t, c.ws, "UPDATE deals SET touched_at = $2 WHERE id = $1", id, now.AddDate(0, 0, -days))
	}
	at := func(h int) *time.Time { v := time.Date(2030, 6, 15, h, 0, 0, 0, time.UTC); return &v }
	plan := func(who *command.Actor, subject, dueDate string, dueAt *time.Time, links activity.Links) activity.Activity {
		return mustRun[activity.Activity](t, e, me, "activity.create", activity.CreateActivityInput{
			ActivityFields: activity.ActivityFields{Type: "call", Subject: subject, DueDate: dueDate, DueAt: dueAt, AssigneeID: &who.ID}, Links: links,
		})
	}
	plan(me, "yesterday", "2030-06-14", nil, activity.Links{PersonID: &anna.ID})
	plan(me, "this morning", "", at(13), activity.Links{DealID: &busy.ID})
	plan(me, "today", "2030-06-15", nil, activity.Links{DealID: &older.ID})
	plan(me, "tonight", "", at(18), activity.Links{PersonID: &anna.ID})
	plan(me, "Auckland's today", "2030-06-16", nil, activity.Links{PersonID: &anna.ID})
	plan(me, "next week", "2030-06-22", nil, activity.Links{PersonID: &anna.ID})
	plan(c.member, "someone else's", "2030-06-14", nil, activity.Links{PersonID: &anna.ID})
	done := plan(me, "done", "2030-06-14", nil, activity.Links{PersonID: &anna.ID})
	e.must(t, me, "activity.complete", activity.CompleteActivityInput{ActivityID: done.ID})
	// Completing it touched nothing here: it has no deal. Older keeps its open activity "today".

	today := e.today(t, me, time.UTC, uuid.Nil)
	if got := subjects(today.Overdue); !slices.Equal(got, []string{"yesterday", "this morning"}) {
		t.Errorf("overdue in UTC %v", got)
	}
	if got := subjects(today.Today); !slices.Equal(got, []string{"today", "tonight"}) {
		t.Errorf("today in UTC %v", got)
	}
	if got := titles(today.DealsWithoutNextActivity); !slices.Equal(got, []string{"Idle"}) {
		t.Errorf("without a next activity %v", got)
	}
	if got := titles(today.RottingDeals); !slices.Equal(got, []string{"Older", "Idle"}) {
		t.Errorf("rotting %v, want the longest idle first", got)
	}
	if r := today.RottingDeals[0]; r.IdleDays != 40 || r.RottingDays != 14 || !r.Rotting {
		t.Errorf("rotting card: idle %d, threshold %d", r.IdleDays, r.RottingDays)
	}

	auckland, err := deal.Zone("Pacific/Auckland")
	if err != nil {
		t.Fatal(err)
	}
	there := e.today(t, me, auckland, uuid.Nil)
	if got := subjects(there.Overdue); !slices.Equal(got, []string{"yesterday", "today", "this morning"}) {
		t.Errorf("overdue in Auckland %v", got)
	}
	if got := subjects(there.Today); !slices.Equal(got, []string{"tonight", "Auckland's today"}) {
		t.Errorf("today in Auckland %v", got)
	}
	for want, list := range map[deal.Due][]activity.Activity{deal.DueOverdue: there.Overdue, deal.DueToday: there.Today} {
		for _, a := range list {
			if a.Due != want {
				t.Errorf("%s is %s, listed as %s", a.Subject, a.Due, want)
			}
		}
	}

	// Another line: Today follows the line chosen, keeping the activities of no line.
	_, otherP := e.newLine(t, me, "Other")
	elsewhere := e.newDeal(t, me, &otherP, "Elsewhere")
	plan(me, "other line", "2030-06-14", nil, activity.Links{DealID: &elsewhere.ID})
	if got := subjects(e.today(t, me, time.UTC, c.line).Overdue); !slices.Equal(got, []string{"yesterday", "this morning"}) {
		t.Errorf("overdue of the line %v", got)
	}
	if got := subjects(e.today(t, me, time.UTC, uuid.Nil).Overdue); !slices.Contains(got, "other line") {
		t.Errorf("overdue of all lines %v", got)
	}
	// The deal lists follow the line too: a deal of the other line, idle and with nothing planned, is
	// in both lists of all lines and in neither of the first line's.
	stale := e.newDeal(t, me, &otherP, "Stale elsewhere")
	e.exec(t, c.ws, "UPDATE deals SET touched_at = $2 WHERE id = $1", stale.ID, now.AddDate(0, 0, -50))
	ofLine, ofAll := e.today(t, me, time.UTC, c.line), e.today(t, me, time.UTC, uuid.Nil)
	if slices.Contains(titles(ofLine.DealsWithoutNextActivity), stale.Title) || slices.Contains(titles(ofLine.RottingDeals), stale.Title) {
		t.Errorf("the line's deals: %v, %v", titles(ofLine.DealsWithoutNextActivity), titles(ofLine.RottingDeals))
	}
	if !slices.Contains(titles(ofAll.DealsWithoutNextActivity), stale.Title) || !slices.Contains(titles(ofAll.RottingDeals), stale.Title) {
		t.Errorf("all lines' deals: %v, %v", titles(ofAll.DealsWithoutNextActivity), titles(ofAll.RottingDeals))
	}
	// A member restricted to the first line sees nothing of the other, even assigned to it.
	if got := e.today(t, c.member, time.UTC, uuid.Nil); len(got.Overdue) != 1 || got.Overdue[0].Subject != "someone else's" || titles(got.DealsWithoutNextActivity)[0] != "Theirs" {
		t.Errorf("the member's day: %v, %v", subjects(got.Overdue), titles(got.DealsWithoutNextActivity))
	}
}

// R-3.7.10: GET /v1/activities' due filter keeps exactly the activities whose due state (as the answer
// says it, in the reader's zone) is the one asked for; done ones come latest done first; pages follow
// on by their cursor.
func TestActivitiesByDue(t *testing.T) {
	now := time.Date(2030, 6, 15, 14, 0, 0, 0, time.UTC)
	e := newEnv(t).at(now)
	c := e.newCast(t)
	anna := e.newPerson(t, c.owner)
	for i := range 12 {
		in := activity.CreateActivityInput{
			ActivityFields: activity.ActivityFields{Type: "task", Subject: "t" + string(rune('a'+i))},
			Links:          activity.Links{PersonID: &anna.ID},
		}
		if i%2 == 0 {
			in.DueDate = now.AddDate(0, 0, i/2-3).Format(time.DateOnly)
		} else {
			at := now.Add(time.Duration(i-6) * 5 * time.Hour)
			in.DueAt = &at
		}
		a := mustRun[activity.Activity](t, e, c.owner, "activity.create", in)
		if i%5 == 0 {
			e.must(t, c.owner, "activity.complete", activity.CompleteActivityInput{ActivityID: a.ID})
		}
	}
	ctx := context.Background()
	for _, zone := range []string{"UTC", "Pacific/Auckland", "America/Los_Angeles"} {
		loc, err := deal.Zone(zone)
		if err != nil {
			t.Fatal(err)
		}
		total := 0
		for _, due := range []deal.Due{deal.DueOverdue, deal.DueToday, deal.DueUpcoming, deal.DueDone} {
			list, err := e.reader.Activities(ctx, c.owner, loc, &activity.Filter{Due: due}, nil, 100)
			if err != nil {
				t.Fatal(err)
			}
			total += len(list)
			for i, a := range list {
				if a.Due != due {
					t.Errorf("%s: %s listed as %s is %s", zone, a.Subject, due, a.Due)
				}
				if i > 0 && due == deal.DueDone && a.DoneAt.After(*list[i-1].DoneAt) {
					t.Errorf("%s: done ones not latest first", zone)
				}
			}
		}
		if total != 12 {
			t.Errorf("%s: %d activities across the states, want 12", zone, total)
		}
	}

	// Pages of 5 by when due, each after the last one's cursor, give every activity once, in order.
	all, err := e.reader.Activities(ctx, c.owner, time.UTC, &activity.Filter{}, nil, 100)
	if err != nil || len(all) != 12 {
		t.Fatalf("all %d %v", len(all), err)
	}
	var paged []activity.Activity
	var after *activity.Cursor
	for range 4 {
		page, err := e.reader.Activities(ctx, c.owner, time.UTC, &activity.Filter{}, after, 5)
		if err != nil {
			t.Fatal(err)
		}
		page = page[:min(len(page), 5)]
		paged = append(paged, page...)
		if len(page) < 5 {
			break
		}
		cur := activity.CursorOf(&page[len(page)-1], false)
		after = &cur
	}
	if !slices.Equal(subjects(paged), subjects(all)) {
		t.Errorf("paged %v, all %v", subjects(paged), subjects(all))
	}
}

// today reads the actor's day in the zone.
func (e env) today(t *testing.T, a *command.Actor, loc *time.Location, line uuid.UUID) activity.Today {
	t.Helper()
	out, err := e.reader.Today(context.Background(), a, loc, e.deals, line)
	if err != nil {
		t.Fatalf("today: %v", err)
	}
	return out
}

// R-3.6.11: the board's cards and the deals carry the flags as the reader sees them: the next
// activity (the open one due first, with its due state in the reader's zone) or that one is missing,
// the days without a touch and whether the deal rots; a closed deal is never flagged.
func TestDealFlagsOnTheBoard(t *testing.T) {
	now := time.Date(2030, 6, 15, 14, 0, 0, 0, time.UTC)
	e := newEnv(t).at(now)
	c := e.newCast(t)
	planned := e.newDeal(t, c.owner, &c.p, "Planned")
	bare := e.newDeal(t, c.owner, &c.p, "Bare")
	lost := e.newDeal(t, c.owner, &c.p, "Won")
	e.must(t, c.owner, "deal.win", deal.Target{DealID: lost.ID})
	for _, id := range []uuid.UUID{planned.ID, bare.ID, lost.ID} {
		e.exec(t, c.ws, "UPDATE deals SET touched_at = $2 WHERE id = $1", id, now.AddDate(0, 0, -14))
	}
	e.task(t, c.owner, "Later", "2030-06-20", activity.Links{DealID: &planned.ID})
	first := e.task(t, c.owner, "First", "2030-06-16", activity.Links{DealID: &planned.ID})
	gone := e.task(t, c.owner, "Deleted", "2030-06-01", activity.Links{DealID: &planned.ID})
	e.must(t, c.owner, "activity.delete", activity.ActivityTarget{ActivityID: gone.ID})
	done := e.task(t, c.owner, "Done", "2030-06-01", activity.Links{DealID: &bare.ID})
	e.must(t, c.owner, "activity.complete", activity.CompleteActivityInput{ActivityID: done.ID})
	e.exec(t, c.ws, "UPDATE deals SET touched_at = $2 WHERE id = $1", bare.ID, now.AddDate(0, 0, -14)) // as if done long ago

	auckland, err := deal.Zone("Pacific/Auckland")
	if err != nil {
		t.Fatal(err)
	}
	for _, view := range []struct {
		loc *time.Location
		due deal.Due
	}{{time.UTC, deal.DueUpcoming}, {auckland, deal.DueToday}} {
		b, berr := e.deals.In(view.loc).Board(context.Background(), c.owner, c.p.ID, &deal.BoardFilter{}, nil, 100)
		if berr != nil {
			t.Fatal(berr)
		}
		cards := map[string]deal.Deal{}
		for _, col := range b.Stages {
			for _, d := range col.Deals {
				cards[d.Title] = d
			}
		}
		p, ok := cards["Planned"]
		if !ok || p.NextActivity == nil || p.NextActivity.ID != first.ID || p.NextActivity.Due != view.due || p.NextActivityMissing {
			t.Errorf("%s: planned card %+v", view.loc, p.NextActivity)
		}
		if p.IdleDays != 14 || !p.Rotting || p.RottingDays != 14 {
			t.Errorf("%s: planned card idle %d, rotting %v at %d", view.loc, p.IdleDays, p.Rotting, p.RottingDays)
		}
		if bare := cards["Bare"]; bare.NextActivity != nil || !bare.NextActivityMissing {
			t.Errorf("%s: bare card %+v, missing %v", view.loc, bare.NextActivity, bare.NextActivityMissing)
		}
		if _, onBoard := cards["Won"]; onBoard {
			t.Errorf("a won deal on the board")
		}
	}
	w, err := e.deals.Deal(context.Background(), c.owner, lost.ID)
	if err != nil || w.Rotting || w.NextActivityMissing {
		t.Errorf("a won deal: rotting %v, missing %v (%v)", w.Rotting, w.NextActivityMissing, err)
	}
}
