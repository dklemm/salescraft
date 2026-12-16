package analysis_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/analysis"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/pipeline"
)

// historyWorld is a workspace whose event log holds, dated by crmd itself: a consulting deal created
// on 1 October and moved on 2 October, a training deal created on 3 October and an organisation
// created on 4 October; then, at the real time, an organisation created by an agent; and the owner's
// own commands (the lines and pipelines).
type historyWorld struct {
	w                    ws
	agent, consultant    *command.Actor
	consulting, training uuid.UUID
	pipe, trainingPipe   pipeline.Pipeline
	d1, t1, acme, botOrg uuid.UUID
}

func (e *env) newHistoryWorld(t *testing.T) historyWorld {
	t.Helper()
	h := historyWorld{w: e.newWorkspace(t)}
	h.consulting, h.pipe = e.newLine(t, h.w, "Consulting")
	h.training, h.trainingPipe = e.newLine(t, h.w, "Training")
	h.consultant = e.member(t, h.w.id, "Carl", command.RoleMember, h.consulting)
	h.agent = &command.Actor{Kind: command.ActorAgent, ID: uuid.Must(uuid.NewV7()), Workspace: h.w.id, Role: command.RoleMember, Lines: command.AllLines()}
	h.d1 = e.newDeal(t, h.w, utc(time.October, 1, 9), &h.pipe, 1, h.w.owner.ID).ID
	e.move(t, h.w, utc(time.October, 2, 9), h.d1, &h.pipe, 2)
	h.t1 = e.newDeal(t, h.w, utc(time.October, 3, 9), &h.trainingPipe, 1, h.w.owner.ID).ID
	h.acme = out[contact.OrganisationCreated](t, e.run(t, h.w.sys, utc(time.October, 4, 9), "organisation.create", contact.CreateOrganisationInput{Name: "Acme"})).ID
	h.botOrg = out[contact.OrganisationCreated](t, e.run(t, h.agent, time.Time{}, "organisation.create", contact.CreateOrganisationInput{Name: "Bot Org"})).ID
	return h
}

// history reads the whole history the input names (at most 1,000 events), which must succeed.
func history(t fataler, r *analysis.Reader, actor *command.Actor, in *analysis.HistoryInput) []analysis.HistoryEvent {
	t.Helper()
	events, err := r.History(context.Background(), actor, in, nil, maxHistory)
	if err != nil {
		t.Fatalf("history %+v: %v", in, err)
	}
	return events
}

const maxHistory = 1000

// commands are the events' commands, in order.
func commands(events []analysis.HistoryEvent) []string {
	out := make([]string, len(events))
	for i := range events {
		out[i] = events[i].Command
	}
	return out
}

func names(e *analysis.HistoryEvent, typ string) []uuid.UUID {
	var out []uuid.UUID
	for _, ref := range e.Entities {
		if ref.Type == typ {
			out = append(out, ref.ID)
		}
	}
	return out
}

// A record's history is the events naming it, newest first, each with its actor, changes and records
// (docs/SPEC.md R-3.13.9, history).
func TestHistoryOfARecord(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	h := e.newHistoryWorld(t)
	r := e.reader(time.Now())

	events := history(t, r, h.w.owner, &analysis.HistoryInput{EntityType: "deal", EntityID: h.d1})
	if got := commands(events); !slices.Equal(got, []string{"deal.move", "deal.create"}) {
		t.Fatalf("the deal's history %v", got)
	}
	move := events[0]
	if !move.OccurredAt.Equal(utc(time.October, 2, 9)) || move.Actor.Kind != command.ActorSystem || move.Actor.ID != nil ||
		len(move.Changes) == 0 || !slices.Contains(names(&move, "deal"), h.d1) {
		t.Fatalf("the move %+v", move)
	}
	acme := history(t, r, h.w.owner, &analysis.HistoryInput{EntityType: "organisation", EntityID: h.acme})
	if len(acme) != 1 || acme[0].Command != "organisation.create" || len(acme[0].Changes) != 0 {
		t.Fatalf("Acme's history %+v", acme)
	}
	if i := slices.IndexFunc(acme[0].Entities, func(ref command.EntityRef) bool { return ref.ID == h.acme }); i < 0 || acme[0].Entities[i].Name != "Acme" {
		t.Fatalf("Acme's name on its event %+v", acme[0].Entities)
	}
	if none := history(t, r, h.w.owner, &analysis.HistoryInput{EntityType: "deal", EntityID: uuid.Must(uuid.NewV7())}); len(none) != 0 {
		t.Fatalf("an unknown record's history %+v", none)
	}
}

// The filters: a period [since, until), the kind of actor, the actor (a user named) and the command.
func TestHistoryFilters(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	h := e.newHistoryWorld(t)
	r := e.reader(time.Now())

	period := history(t, r, h.w.owner, &analysis.HistoryInput{Since: utc(time.October, 1, 9), Until: utc(time.October, 3, 9)})
	if got := commands(period); !slices.Equal(got, []string{"deal.move", "deal.create"}) {
		t.Fatalf("1–3 October: %v", got)
	}
	since := history(t, r, h.w.owner, &analysis.HistoryInput{Since: utc(time.October, 3, 9), Until: utc(time.October, 5, 0)})
	if got := commands(since); !slices.Equal(got, []string{"organisation.create", "deal.create"}) {
		t.Fatalf("3–5 October: %v", got)
	}
	agents := history(t, r, h.w.owner, &analysis.HistoryInput{ActorKind: command.ActorAgent})
	if len(agents) != 1 || agents[0].Actor.Kind != command.ActorAgent || agents[0].Actor.ID == nil || *agents[0].Actor.ID != h.agent.ID ||
		!slices.Contains(names(&agents[0], "organisation"), h.botOrg) {
		t.Fatalf("the agents' events %+v", agents)
	}
	if byAgent := history(t, r, h.w.owner, &analysis.HistoryInput{Actor: h.agent.ID}); len(byAgent) != 1 || byAgent[0].ID != agents[0].ID {
		t.Fatalf("the agent's events %+v", byAgent)
	}
	olive := history(t, r, h.w.owner, &analysis.HistoryInput{Actor: h.w.owner.ID})
	if len(olive) == 0 {
		t.Fatal("the owner's events: none")
	}
	for _, ev := range olive {
		if ev.Actor.Kind != command.ActorUser || ev.Actor.Name != "Olive" || *ev.Actor.ID != h.w.owner.ID {
			t.Fatalf("the owner's event %+v", ev)
		}
	}
	if moves := history(t, r, h.w.owner, &analysis.HistoryInput{Command: "deal.move"}); len(moves) != 1 || moves[0].Command != "deal.move" {
		t.Fatalf("the moves %+v", moves)
	}
	if none := history(t, r, h.w.owner, &analysis.HistoryInput{Command: "deal.move", ActorKind: command.ActorUser}); len(none) != 0 {
		t.Fatalf("the people's moves %+v", none)
	}
}

// A member of one line never sees an event naming another line (R-2.6), whether asked for the record
// or for the whole log; another workspace sees none of it; an input that contradicts itself is refused.
func TestHistoryScope(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	h := e.newHistoryWorld(t)
	r := e.reader(time.Now())
	ctx := context.Background()

	if hidden := history(t, r, h.consultant, &analysis.HistoryInput{EntityType: "deal", EntityID: h.t1}); len(hidden) != 0 {
		t.Fatalf("another line's deal: %+v", hidden)
	}
	all := history(t, r, h.w.owner, &analysis.HistoryInput{})
	mine := history(t, r, h.consultant, &analysis.HistoryInput{})
	for _, ev := range mine {
		for _, ref := range ev.Entities {
			if ref.ID == h.t1 || ref.ID == h.training || ref.ID == h.trainingPipe.ID || (ref.BusinessLine != nil && *ref.BusinessLine == h.training) {
				t.Fatalf("one line's member sees %+v", ev)
			}
		}
	}
	if len(mine) >= len(all) || !slices.Contains(commands(mine), "organisation.create") || !slices.Contains(commands(mine), "deal.move") {
		t.Fatalf("one line's member sees %v of %v", commands(mine), commands(all))
	}

	stranger := e.newWorkspace(t)
	for _, ev := range history(t, r, stranger.owner, &analysis.HistoryInput{}) {
		if slices.ContainsFunc(all, func(o analysis.HistoryEvent) bool { return o.ID == ev.ID }) {
			t.Fatalf("another workspace sees %+v", ev)
		}
	}
	if theirs := history(t, r, stranger.owner, &analysis.HistoryInput{EntityType: "deal", EntityID: h.d1}); len(theirs) != 0 {
		t.Fatalf("another workspace sees the deal's history %+v", theirs)
	}

	for _, in := range []analysis.HistoryInput{
		{EntityType: "deal"},
		{EntityID: h.d1},
		{EntityType: "Deal", EntityID: h.d1},
		{Since: utc(time.October, 2, 0), Until: utc(time.October, 2, 0)},
		{Since: utc(time.October, 3, 0), Until: utc(time.October, 2, 0)},
	} {
		_, err := r.History(ctx, h.w.owner, &in, nil, 10)
		wantError(t, err, command.Invalid(command.CodeInvalidInput, ""))
	}
}

// Paging never loses or repeats an event: the pages of any size, each continued after the last event
// of the one before, are the whole history in order, newest first.
func TestHistoryPaging(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	h := e.newHistoryWorld(t)
	r := e.reader(time.Now())
	// Two more events in the same instant, so the cursor's id breaks the tie.
	for range 2 {
		e.run(t, h.w.sys, utc(time.October, 2, 9), "deal.move", deal.MoveDealInput{DealID: h.d1, StageID: h.pipe.Stages[2].ID})
		e.run(t, h.w.sys, utc(time.October, 2, 9), "deal.move", deal.MoveDealInput{DealID: h.d1, StageID: h.pipe.Stages[1].ID})
	}
	all := history(t, r, h.w.owner, &analysis.HistoryInput{})
	for i := 1; i < len(all); i++ {
		prev, cur := all[i-1], all[i]
		if cur.OccurredAt.After(prev.OccurredAt) || (cur.OccurredAt.Equal(prev.OccurredAt) && cur.ID.String() >= prev.ID.String()) {
			t.Fatalf("not newest first at %d: %+v after %+v", i, cur, prev)
		}
	}
	rapid.Check(t, func(rt *rapid.T) {
		limit := rapid.IntRange(1, 4).Draw(rt, "limit")
		in := analysis.HistoryInput{}
		if rapid.Bool().Draw(rt, "of the deal") {
			in = analysis.HistoryInput{EntityType: "deal", EntityID: h.d1}
		}
		want := history(rt, r, h.w.owner, &in)
		var got []analysis.HistoryEvent
		var after *analysis.HistoryCursor
		for {
			page, err := r.History(context.Background(), h.w.owner, &in, after, limit)
			if err != nil {
				rt.Fatal(err)
			}
			if len(page) <= limit {
				got = append(got, page...)
				break
			}
			got = append(got, page[:limit]...)
			c := analysis.HistoryCursorOf(&page[limit-1])
			after = &c
		}
		ids := func(es []analysis.HistoryEvent) []uuid.UUID {
			out := make([]uuid.UUID, len(es))
			for i := range es {
				out[i] = es[i].ID
			}
			return out
		}
		if !slices.Equal(ids(got), ids(want)) {
			rt.Fatalf("pages of %d: %v, want %v", limit, ids(got), ids(want))
		}
	})
}
