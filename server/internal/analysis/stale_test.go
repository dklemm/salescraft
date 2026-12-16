package analysis_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/activity"
	"github.com/chaordic-io/crm/server/internal/analysis"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/report"
)

// staleWorld is the hand-built workspace of the stale_records cases, read at 16 November 2026 09:00
// UTC: a consulting line (stage thresholds 14, 14, 21, 14, 7 days) and a training line.
type staleWorld struct {
	w                          ws
	mia, consultant            *command.Actor
	consulting, training       uuid.UUID
	pipe, trainingPipe         pipeline.Pipeline
	r1, r2, r3, r4, trainDeal  uuid.UUID
	acme, beta, delta, pat     uuid.UUID // the subjects
	acmeRel, deltaRel, betaRel uuid.UUID
	quinnRel                   uuid.UUID
}

var staleNow = utc(time.November, 16, 9)

func (e *env) newStaleWorld(t *testing.T) staleWorld {
	t.Helper()
	s := staleWorld{w: e.newWorkspace(t)}
	s.consulting, s.pipe = e.newLine(t, s.w, "Consulting")
	s.training, s.trainingPipe = e.newLine(t, s.w, "Training")
	s.mia = e.member(t, s.w.id, "Mia", command.RoleMember)
	s.consultant = e.member(t, s.w.id, "Carl", command.RoleMember, s.consulting)
	owner, p, sys := s.w.owner.ID, &s.pipe, s.w.sys
	activityOn := func(at time.Time, links activity.Links, done bool) {
		e.run(t, sys, at, "activity.create", activity.CreateActivityInput{
			ActivityFields: activity.ActivityFields{Type: "call", Subject: "Call", DueDate: "2026-11-20"}, Links: links, Done: done,
		})
	}

	// R1: 27 days idle in stage 1 (14): rotting, and without a next activity.
	s.r1 = e.newDeal(t, s.w, utc(time.October, 20, 9), p, 1, owner).ID
	// R2: 15 days idle in stage 3 (21), an activity planned: neither.
	s.r2 = e.newDeal(t, s.w, utc(time.November, 1, 9), p, 3, owner).ID
	activityOn(utc(time.November, 1, 10), activity.Links{DealID: &s.r2}, false)
	// R3 (Mia's): 7 days idle in stage 5 (7) in UTC, 6 in Tokyo; an activity planned.
	s.r3 = e.newDeal(t, s.w, utc(time.November, 9, 20), p, 5, s.mia.ID).ID
	activityOn(utc(time.November, 9, 21), activity.Links{DealID: &s.r3}, false)
	// R4: created 1 October, an activity completed on 10 November touched it (6 days): no next activity.
	s.r4 = e.newDeal(t, s.w, utc(time.October, 1, 9), p, 1, owner).ID
	activityOn(utc(time.November, 10, 9), activity.Links{DealID: &s.r4}, true)
	// Closed and deleted deals are never stale.
	won := e.newDeal(t, s.w, utc(time.October, 1, 9), p, 1, owner).ID
	e.run(t, sys, utc(time.October, 2, 9), "deal.win", deal.Target{DealID: won})
	gone := e.newDeal(t, s.w, utc(time.October, 1, 9), p, 1, owner).ID
	e.run(t, sys, utc(time.October, 2, 9), "deal.delete", deal.Target{DealID: gone})
	// The training line's deal: 46 days idle, rotting, no next activity.
	s.trainDeal = e.newDeal(t, s.w, utc(time.October, 1, 9), &s.trainingPipe, 1, owner).ID

	org := func(name string) uuid.UUID {
		return out[contact.OrganisationCreated](t, e.run(t, sys, utc(time.January, 1, 0), "organisation.create", contact.CreateOrganisationInput{Name: name})).ID
	}
	rel := func(at time.Time, line uuid.UUID, person, organisation *uuid.UUID, status contact.Status, relOwner *uuid.UUID) uuid.UUID {
		return out[contact.Relationship](t, e.run(t, sys, at, "relationship.create", contact.CreateRelationshipInput{
			BusinessLineID: line, PersonID: person, OrganisationID: organisation, Status: status, OwnerID: relOwner,
		})).ID
	}
	s.acme, s.beta, s.delta = org("Acme"), org("Beta"), org("Delta")
	gamma := org("Gamma")
	s.pat = out[contact.PersonCreated](t, e.run(t, sys, utc(time.January, 1, 0), "person.create", contact.CreatePersonInput{Name: "Pat"})).ID
	quinn := out[contact.PersonCreated](t, e.run(t, sys, utc(time.January, 1, 0), "person.create", contact.CreatePersonInput{Name: "Quinn"})).ID

	// Acme (Mia's): nothing since 5 January. Delta: only a deal in another line since. Quinn: the
	// training line's. Beta: a deal created 1 June (168 days). Pat: a call on 1 October. Gamma: active,
	// not a customer.
	s.acmeRel = rel(utc(time.January, 5, 0), s.consulting, nil, &s.acme, contact.StatusCustomer, &s.mia.ID)
	s.deltaRel = rel(utc(time.January, 5, 1), s.consulting, nil, &s.delta, contact.StatusCustomer, nil)
	s.quinnRel = rel(utc(time.January, 5, 2), s.training, &quinn, nil, contact.StatusCustomer, nil)
	s.betaRel = rel(utc(time.January, 5, 3), s.consulting, nil, &s.beta, contact.StatusCustomer, nil)
	rel(utc(time.January, 5, 4), s.consulting, &s.pat, nil, contact.StatusCustomer, nil)
	rel(utc(time.January, 5, 5), s.consulting, nil, &gamma, contact.StatusActive, nil)
	// Their deals are won when created, so they are no stale deals themselves.
	deltaDeal := e.newDeal(t, s.w, utc(time.October, 1, 0), &s.trainingPipe, 2, owner, func(in *deal.CreateDealInput) { in.OrganisationID = &s.delta })
	e.run(t, sys, utc(time.October, 1, 0), "deal.win", deal.Target{DealID: deltaDeal.ID})
	betaDeal := e.newDeal(t, s.w, utc(time.June, 1, 0), p, 2, owner, func(in *deal.CreateDealInput) { in.OrganisationID = &s.beta })
	e.run(t, sys, utc(time.June, 1, 0), "deal.win", deal.Target{DealID: betaDeal.ID})
	activityOn(utc(time.October, 1, 0), activity.Links{PersonID: &s.pat}, true)
	return s
}

func dealIDs(ds []analysis.StaleDeal) []uuid.UUID {
	out := make([]uuid.UUID, len(ds))
	for i := range ds {
		out[i] = ds[i].ID
	}
	return out
}

func relIDs(cs []analysis.DormantCustomer) []uuid.UUID {
	out := make([]uuid.UUID, len(cs))
	for i := range cs {
		out[i] = cs[i].RelationshipID
	}
	return out
}

// The golden case (docs/SPEC.md R-3.13.9, stale_records; R-3.6.11): rotting by the stage's threshold in
// calendar days, the longest idle first; open deals without an open activity, the longest untouched
// first; customer relationships untouched for the dormant days, touches through activities on the
// subject and its deals in the line, the longest untouched first.
func TestStaleRecordsGolden(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	s := e.newStaleWorld(t)
	r := e.reader(staleNow)
	ctx := context.Background()

	all, err := r.StaleRecords(ctx, s.w.owner, &analysis.StaleInput{})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := dealIDs(all.RottingDeals), []uuid.UUID{s.trainDeal, s.r1, s.r3}; !slices.Equal(got, want) {
		t.Fatalf("rotting %v, want %v", got, want)
	}
	if got, want := dealIDs(all.DealsWithoutNextActivity), []uuid.UUID{s.trainDeal, s.r1, s.r4}; !slices.Equal(got, want) {
		t.Fatalf("without a next activity %v, want %v", got, want)
	}
	if got, want := relIDs(all.DormantCustomers), []uuid.UUID{s.acmeRel, s.deltaRel, s.quinnRel}; !slices.Equal(got, want) {
		t.Fatalf("dormant %v, want %v", got, want)
	}
	if all.RottingDealsMore || all.DealsWithoutNextActivityMore || all.DormantCustomersMore || all.DormantDays != 180 || all.TZ != "UTC" {
		t.Fatalf("flags %+v", all)
	}
	r1 := all.RottingDeals[1]
	if r1.IdleDays != 27 || r1.RottingDays == nil || *r1.RottingDays != 14 || !r1.Rotting || r1.HasNextActivity ||
		r1.PipelineID != s.pipe.ID || r1.StageID != s.pipe.Stages[0].ID || r1.BusinessLineID != s.consulting || r1.Currency != "EUR" ||
		r1.OwnerID == nil || *r1.OwnerID != s.w.owner.ID || r1.Title != "Deal" || !r1.TouchedAt.Equal(utc(time.October, 20, 9)) {
		t.Fatalf("R1 %+v", r1)
	}
	if r4 := all.DealsWithoutNextActivity[2]; r4.IdleDays != 6 || r4.Rotting || !r4.TouchedAt.Equal(utc(time.November, 10, 9)) {
		t.Fatalf("R4 %+v", r4)
	}
	acme := all.DormantCustomers[0]
	if acme.SubjectType != "organisation" || acme.SubjectID != s.acme || acme.SubjectName != "Acme" || acme.BusinessLineID != s.consulting ||
		acme.OwnerID == nil || *acme.OwnerID != s.mia.ID || !acme.LastTouchedAt.Equal(utc(time.January, 5, 0)) || acme.IdleDays != 315 {
		t.Fatalf("Acme %+v", acme)
	}
	if q := all.DormantCustomers[2]; q.SubjectType != "person" || q.SubjectName != "Quinn" {
		t.Fatalf("Quinn %+v", q)
	}

	// 150 days: Beta's deal of 1 June (168 days ago) no longer saves it.
	shorter, err := r.StaleRecords(ctx, s.w.owner, &analysis.StaleInput{DormantDays: 150})
	if err != nil || !slices.Equal(relIDs(shorter.DormantCustomers), []uuid.UUID{s.acmeRel, s.deltaRel, s.quinnRel, s.betaRel}) || shorter.DormantDays != 150 {
		t.Fatalf("150 days: %v, %v", relIDs(shorter.DormantCustomers), err)
	}
	// 168 days reach Beta's deal, 169 do not: calendar days, the day of the touch being day 0.
	for days, wantBeta := range map[int]bool{168: true, 169: false} {
		got, gerr := r.StaleRecords(ctx, s.w.owner, &analysis.StaleInput{DormantDays: days})
		if gerr != nil || slices.Contains(relIDs(got.DormantCustomers), s.betaRel) != wantBeta {
			t.Fatalf("%d days: Beta dormant %v, want %v (%v)", days, relIDs(got.DormantCustomers), wantBeta, gerr)
		}
	}

	// In Tokyo R3 was touched on 10 November: 6 days, not rotting in stage 5 (7).
	tokyo, err := r.StaleRecords(ctx, s.w.owner, &analysis.StaleInput{TZ: "Asia/Tokyo"})
	if err != nil || !slices.Equal(dealIDs(tokyo.RottingDeals), []uuid.UUID{s.trainDeal, s.r1}) || tokyo.TZ != "Asia/Tokyo" {
		t.Fatalf("Tokyo: %v, %v", dealIDs(tokyo.RottingDeals), err)
	}

	// Limit 1: the first of each list, and that more were left out.
	one, err := r.StaleRecords(ctx, s.w.owner, &analysis.StaleInput{Limit: 1})
	if err != nil || !slices.Equal(dealIDs(one.RottingDeals), []uuid.UUID{s.trainDeal}) || !one.RottingDealsMore ||
		!slices.Equal(dealIDs(one.DealsWithoutNextActivity), []uuid.UUID{s.trainDeal}) || !one.DealsWithoutNextActivityMore ||
		!slices.Equal(relIDs(one.DormantCustomers), []uuid.UUID{s.acmeRel}) || !one.DormantCustomersMore {
		t.Fatalf("limit 1: %+v, %v", one, err)
	}
}

// More open deals than the read cap (R-3.13.9, A54): the lists hold what the capped read found, the
// longest untouched first, and both deal flags say they may be incomplete even under the limit.
func TestStaleRecordsOpenDealCap(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	s := e.newStaleWorld(t)
	ctx := context.Background()

	capped := analysis.NewReader(e.store, analysis.WithClock(func() time.Time { return staleNow }), analysis.WithOpenDealCap(2))
	got, err := capped.StaleRecords(ctx, s.w.owner, &analysis.StaleInput{})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(dealIDs(got.RottingDeals), []uuid.UUID{s.trainDeal, s.r1}) || !got.RottingDealsMore ||
		!slices.Equal(dealIDs(got.DealsWithoutNextActivity), []uuid.UUID{s.trainDeal, s.r1}) || !got.DealsWithoutNextActivityMore {
		t.Fatalf("capped at 2: %+v", got)
	}
	if !slices.Equal(relIDs(got.DormantCustomers), []uuid.UUID{s.acmeRel, s.deltaRel, s.quinnRel}) || got.DormantCustomersMore {
		t.Fatalf("the cap narrowed the dormant customers: %+v", got)
	}

	// A cap no smaller than the open deals leaves the flags to the limit.
	all := analysis.NewReader(e.store, analysis.WithClock(func() time.Time { return staleNow }), analysis.WithOpenDealCap(100))
	got, err = all.StaleRecords(ctx, s.w.owner, &analysis.StaleInput{})
	if err != nil || got.RottingDealsMore || got.DealsWithoutNextActivityMore {
		t.Fatalf("cap 100: %+v, %v", got, err)
	}
}

// The filters narrow the lists: the line both, the pipeline the deals only, the owner both.
func TestStaleRecordsFilters(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	s := e.newStaleWorld(t)
	r := e.reader(staleNow)
	ctx := context.Background()

	line, err := r.StaleRecords(ctx, s.w.owner, &analysis.StaleInput{BusinessLine: s.consulting})
	if err != nil || !slices.Equal(dealIDs(line.RottingDeals), []uuid.UUID{s.r1, s.r3}) ||
		!slices.Equal(relIDs(line.DormantCustomers), []uuid.UUID{s.acmeRel, s.deltaRel}) {
		t.Fatalf("line: %v %v, %v", dealIDs(line.RottingDeals), relIDs(line.DormantCustomers), err)
	}
	pipe, err := r.StaleRecords(ctx, s.w.owner, &analysis.StaleInput{Pipeline: s.trainingPipe.ID})
	if err != nil || !slices.Equal(dealIDs(pipe.RottingDeals), []uuid.UUID{s.trainDeal}) || len(pipe.DormantCustomers) != 3 {
		t.Fatalf("pipeline: %v %v, %v", dealIDs(pipe.RottingDeals), relIDs(pipe.DormantCustomers), err)
	}
	mias, err := r.StaleRecords(ctx, s.w.owner, &analysis.StaleInput{Owner: s.mia.ID})
	if err != nil || !slices.Equal(dealIDs(mias.RottingDeals), []uuid.UUID{s.r3}) || len(mias.DealsWithoutNextActivity) != 0 ||
		!slices.Equal(relIDs(mias.DormantCustomers), []uuid.UUID{s.acmeRel}) {
		t.Fatalf("Mia's: %+v, %v", mias, err)
	}
}

// A member of one line sees only its records (R-2.6); a filter naming a line or pipeline they may not
// see, or of another workspace, is not found, as is an owner who is no member; a zone that is none is
// refused; an actor without the data permission is forbidden.
func TestStaleRecordsScope(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	s := e.newStaleWorld(t)
	r := e.reader(staleNow)
	ctx := context.Background()

	mine, err := r.StaleRecords(ctx, s.consultant, &analysis.StaleInput{})
	if err != nil || !slices.Equal(dealIDs(mine.RottingDeals), []uuid.UUID{s.r1, s.r3}) ||
		!slices.Equal(dealIDs(mine.DealsWithoutNextActivity), []uuid.UUID{s.r1, s.r4}) ||
		!slices.Equal(relIDs(mine.DormantCustomers), []uuid.UUID{s.acmeRel, s.deltaRel}) {
		t.Fatalf("one line's member: %+v, %v", mine, err)
	}
	_, err = r.StaleRecords(ctx, s.consultant, &analysis.StaleInput{BusinessLine: s.training})
	wantError(t, err, pipeline.ErrBusinessLineNotFound)
	_, err = r.StaleRecords(ctx, s.consultant, &analysis.StaleInput{Pipeline: s.trainingPipe.ID})
	wantError(t, err, pipeline.ErrPipelineNotFound)
	_, err = r.StaleRecords(ctx, s.w.owner, &analysis.StaleInput{Owner: uuid.Must(uuid.NewV7())})
	wantError(t, err, report.ErrMemberNotFound)
	_, err = r.StaleRecords(ctx, s.w.owner, &analysis.StaleInput{TZ: "Local"})
	wantError(t, err, command.Invalid(command.CodeInvalidInput, ""))
	_, err = r.StaleRecords(ctx, s.w.owner, &analysis.StaleInput{DormantDays: analysis.MaxDormantDays + 1})
	wantError(t, err, command.Invalid(command.CodeInvalidInput, ""))

	// Another workspace sees none of it, and not its line.
	stranger := e.newWorkspace(t)
	theirs, err := r.StaleRecords(ctx, stranger.owner, &analysis.StaleInput{})
	if err != nil || len(theirs.RottingDeals)+len(theirs.DealsWithoutNextActivity)+len(theirs.DormantCustomers) != 0 {
		t.Fatalf("another workspace: %+v, %v", theirs, err)
	}
	_, err = r.StaleRecords(ctx, stranger.owner, &analysis.StaleInput{BusinessLine: s.consulting})
	wantError(t, err, pipeline.ErrBusinessLineNotFound)

	roleless := &command.Actor{Kind: command.ActorUser, ID: uuid.Must(uuid.NewV7()), Workspace: s.w.id, Lines: command.AllLines()}
	_, err = r.StaleRecords(ctx, roleless, &analysis.StaleInput{})
	wantError(t, err, command.ErrForbidden)
}

// The touches of a customer relationship through its subject's deals (docs/SPEC.md R-3.13.9): a
// person's deals are those they are on (deal_people), in the relationship's line only; an activity on
// one of those deals touches it when created, even while open; a deleted activity or a deleted deal
// touches nothing; a deleted relationship, or one of a deleted person or organisation, is never listed.
// Review finding server-store tests, 2026-12-16.
func TestStaleRecordsDormantTouchesThroughDeals(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	w := e.newWorkspace(t)
	consulting, pipe := e.newLine(t, w, "Consulting")
	_, trainingPipe := e.newLine(t, w, "Training")
	sys, owner := w.sys, w.owner.ID
	r := e.reader(staleNow)
	ctx := context.Background()

	org := func(name string) uuid.UUID {
		return out[contact.OrganisationCreated](t, e.run(t, sys, utc(time.January, 1, 0), "organisation.create", contact.CreateOrganisationInput{Name: name})).ID
	}
	person := func(name string) uuid.UUID {
		return out[contact.PersonCreated](t, e.run(t, sys, utc(time.January, 1, 0), "person.create", contact.CreatePersonInput{Name: name})).ID
	}
	customer := func(hour int, person, organisation *uuid.UUID) uuid.UUID {
		return out[contact.Relationship](t, e.run(t, sys, utc(time.January, 5, hour), "relationship.create", contact.CreateRelationshipInput{
			BusinessLineID: consulting, PersonID: person, OrganisationID: organisation, Status: contact.StatusCustomer,
		})).ID
	}
	openActivity := func(at time.Time, dealID uuid.UUID) uuid.UUID {
		return out[activity.Activity](t, e.run(t, sys, at, "activity.create", activity.CreateActivityInput{
			ActivityFields: activity.ActivityFields{Type: "call", Subject: "Call", DueDate: "2026-12-20"}, Links: activity.Links{DealID: &dealID},
		})).ID
	}
	won := func(at time.Time, p *pipeline.Pipeline, opt func(*deal.CreateDealInput)) uuid.UUID {
		id := e.newDeal(t, w, at, p, 2, owner, opt).ID
		e.run(t, sys, at, "deal.win", deal.Target{DealID: id})
		return id
	}

	petra, jules := person("Petra"), person("Jules")
	echo, fox, golf, hotel, india := org("Echo"), org("Fox"), org("Golf"), org("Hotel"), org("India")
	golfRel := customer(0, nil, &golf)
	petraRel := customer(1, &petra, nil)
	echoRel := customer(2, nil, &echo)
	foxRel := customer(3, nil, &fox)
	hotelRel := customer(4, nil, &hotel)
	customer(5, nil, &india)
	customer(6, &jules, nil)

	// Petra is on a deal of the line created 1 October, and on a later one of the training line, which
	// does not count.
	on := func(id uuid.UUID) func(*deal.CreateDealInput) {
		return func(in *deal.CreateDealInput) { in.People = []deal.PersonRole{{PersonID: id}} }
	}
	won(utc(time.October, 1, 0), &pipe, on(petra))
	won(utc(time.November, 1, 0), &trainingPipe, on(petra))
	// Echo's deal of 6 January has an activity planned on it on 2 October, still open.
	ofOrg := func(id uuid.UUID) func(*deal.CreateDealInput) {
		return func(in *deal.CreateDealInput) { in.OrganisationID = &id }
	}
	openActivity(utc(time.October, 2, 0), won(utc(time.January, 6, 0), &pipe, ofOrg(echo)))
	// Fox's deal of 6 January had an activity planned on 3 October, deleted on 4 October.
	foxAct := openActivity(utc(time.October, 3, 0), won(utc(time.January, 6, 1), &pipe, ofOrg(fox)))
	e.run(t, sys, utc(time.October, 4, 0), "activity.delete", activity.ActivityTarget{ActivityID: foxAct})
	// Golf's deal of 5 October, with an activity planned on it, was deleted on 6 October.
	golfDeal := e.newDeal(t, w, utc(time.October, 5, 0), &pipe, 1, owner, ofOrg(golf)).ID
	openActivity(utc(time.October, 5, 1), golfDeal)
	e.run(t, sys, utc(time.October, 6, 0), "deal.delete", deal.Target{DealID: golfDeal})
	// Hotel's relationship, India and Jules are deleted.
	e.run(t, sys, utc(time.October, 7, 0), "relationship.delete", contact.DeleteRelationshipInput{RelationshipID: hotelRel})
	e.run(t, sys, utc(time.October, 7, 0), "organisation.delete", contact.OrganisationInput{OrganisationID: india})
	e.run(t, sys, utc(time.October, 7, 0), "person.delete", contact.PersonInput{PersonID: jules})

	got, err := r.StaleRecords(ctx, w.owner, &analysis.StaleInput{})
	if err != nil || !slices.Equal(relIDs(got.DormantCustomers), []uuid.UUID{golfRel, foxRel}) {
		t.Fatalf("dormant for 180 days: %v, want Golf, Fox (%v)", relIDs(got.DormantCustomers), err)
	}
	// 30 days: all four, each last touched as the rule says.
	got, err = r.StaleRecords(ctx, w.owner, &analysis.StaleInput{DormantDays: 30})
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		id uuid.UUID
		at time.Time
	}{
		{golfRel, utc(time.January, 5, 0)},  // its creation: the deleted deal and its activity do not count
		{foxRel, utc(time.January, 6, 1)},   // its deal's creation (and win): the deleted activity does not count
		{petraRel, utc(time.October, 1, 0)}, // the deal she is on in the line, not the training line's
		{echoRel, utc(time.October, 2, 0)},  // the open activity on its deal
	}
	if len(got.DormantCustomers) != len(want) {
		t.Fatalf("dormant for 30 days: %v", relIDs(got.DormantCustomers))
	}
	for i, w := range want {
		if c := got.DormantCustomers[i]; c.RelationshipID != w.id || !c.LastTouchedAt.Equal(w.at) {
			t.Errorf("dormant %d: %s last touched %s, want %s at %s", i, c.RelationshipID, c.LastTouchedAt, w.id, w.at)
		}
	}
}
