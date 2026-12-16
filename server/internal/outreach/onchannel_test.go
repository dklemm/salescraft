package outreach_test

import (
	"context"
	"errors"
	"reflect"
	"strconv"
	"testing"

	"github.com/google/uuid"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/outreach"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// subjectPool is people and organisations whose facts differ in every way the rules decide on, and
// some that share their facts (one organisation's people without a relationship of their own; two
// people of one country without any): what OnChannel decides once for several members.
func (e *env) subjectPool(t tb, c *cast) []outreach.Subject {
	t.Helper()
	de := e.organisation(t, c, "DE")
	e.relate(t, c, c.line, de, true, contact.BasisInbound, contact.StatusProspect)
	se := e.organisation(t, c, "SE")
	fr := e.organisation(t, c, "", "acme.fr")
	unknown := e.organisation(t, c, "")
	var people []uuid.UUID
	for range 3 { // the DE organisation's people: its standing, its country
		p := e.person(t, c, "")
		e.link(t, c, p, de)
		people = append(people, p)
	}
	own := e.person(t, c, "") // the DE organisation's, with a cold relationship of their own
	e.link(t, c, own, de)
	e.relate(t, c, c.line, own, false, contact.BasisCold, contact.StatusProspect)
	both := e.person(t, c, "AT") // two countries, the stricter wins
	e.link(t, c, both, se)
	dnc := e.person(t, c, "SE")
	e.relate(t, c, c.line, dnc, false, contact.BasisConsent, contact.StatusDoNotContact)
	people = append(people, own, both, dnc,
		e.person(t, c, "DE"), e.person(t, c, "DE"), // equal facts, no organisation
		e.person(t, c, "", "anna@example.de"), e.person(t, c, "", "bo@example.de"), // a TLD hint each
		e.person(t, c, ""), e.person(t, c, "US"))
	gone := e.person(t, c, "DE")
	mustRun[contact.UpdatedPerson](t, e, c.owner, "person.delete", contact.PersonInput{PersonID: gone})
	people = append(people, gone, uuid.Must(uuid.NewV7()))
	var out []outreach.Subject
	for i := range people {
		out = append(out, outreach.Subject{Person: &people[i]})
	}
	for _, o := range []uuid.UUID{de, se, fr, unknown, uuid.Must(uuid.NewV7())} {
		out = append(out, outreach.Subject{Organisation: &o})
	}
	return out
}

// alone is what Eligibility says about the line reaching the subject on the channel, asked alone; nil
// for a deleted or unknown subject.
func (e *env) alone(ctx context.Context, t tb, actor *command.Actor, line uuid.UUID, ch command.Channel, s outreach.Subject) *outreach.ChannelEligibility {
	t.Helper()
	el, err := e.reader.Eligibility(ctx, actor, outreach.EligibilityQuery{BusinessLine: line, Subject: s})
	if errors.Is(err, contact.ErrPersonNotFound) || errors.Is(err, contact.ErrOrganisationNotFound) {
		return nil
	}
	if err != nil {
		t.Fatalf("eligibility of %+v: %v", s, err)
	}
	for i := range el.Channels {
		if el.Channels[i].Channel == ch {
			return &el.Channels[i]
		}
	}
	t.Fatalf("eligibility of %+v has no %s", s, ch)
	return nil
}

// A list's members decided together (the facts read at once, members with equal facts decided once)
// are each what deciding that member alone gives (R-3.14.5), in the order of the members, whatever the
// mix, the repeats and the channel.
func TestOnChannelIsEachDecidedAlone(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	pool := e.subjectPool(t, c)
	ctx := context.Background()
	rapid.Check(t, func(rt *rapid.T) {
		subjects := rapid.SliceOfN(rapid.SampledFrom(pool), 0, 12).Draw(rt, "subjects")
		ch := rapid.SampledFrom(command.Channels).Draw(rt, "channel")
		got, err := e.reader.OnChannel(ctx, c.owner, c.line, ch, subjects)
		if err != nil || len(got) != len(subjects) {
			rt.Fatalf("on channel: %d of %d, %v", len(got), len(subjects), err)
		}
		for i, s := range subjects {
			if want := e.alone(ctx, rt, c.owner, c.line, ch, s); !reflect.DeepEqual(got[i], want) {
				rt.Fatalf("member %d (%+v): together %+v, alone %+v", i, s, got[i], want)
			}
		}
	})
}

// A person's page shows the lines in use only: an archived line is left out until it is restored
// (R-3.14.5).
func TestInLinesLeavesOutArchivedLines(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	p := e.person(t, c, "DE")
	ctx := context.Background()
	mustRun[workspace.UpdatedBusinessLine](t, e, c.owner, "business_line.archive", workspace.BusinessLineInput{BusinessLineID: c.other})
	lines, err := e.reader.InLines(ctx, c.owner, outreach.Subject{Person: &p})
	if err != nil || len(lines) != 1 || lines[0].BusinessLineID != c.line {
		t.Fatalf("with the other line archived: %+v, %v", lines, err)
	}
	mustRun[workspace.UpdatedBusinessLine](t, e, c.owner, "business_line.restore", workspace.BusinessLineInput{BusinessLineID: c.other})
	if lines, err = e.reader.InLines(ctx, c.owner, outreach.Subject{Person: &p}); err != nil || len(lines) != 2 {
		t.Fatalf("restored: %+v, %v", lines, err)
	}
}

// BenchmarkOnChannel decides a prospect list's page of 200 members (the page limit): 40 organisations
// of 5 people each, a quarter of the organisations and every tenth person with a relationship of their
// own. Its facts are read in a few set-based queries, not a few per member (the members page is held to
// the API's p95 under 300 ms, .agents/review-context.md). Run with go test -bench OnChannel.
func BenchmarkOnChannel(b *testing.B) {
	e := newEnv(b)
	c := e.newCast(b)
	countries := []string{"DE", "SE", "FR", "US", ""}
	var subjects []outreach.Subject
	for i := range 40 {
		org := e.organisation(b, c, countries[i%len(countries)])
		if i%4 == 0 {
			e.relate(b, c, c.line, org, true, contact.BasisInbound, contact.StatusProspect)
		}
		for j := range 5 {
			p := e.person(b, c, countries[(i+j)%len(countries)], "p"+strconv.Itoa(i*5+j)+"@example.de")
			e.link(b, c, p, org)
			if (i*5+j)%10 == 0 {
				e.relate(b, c, c.line, p, false, contact.BasisCold, contact.StatusProspect)
			}
			subjects = append(subjects, outreach.Subject{Person: &p})
		}
	}
	for b.Loop() {
		if _, err := e.reader.OnChannel(b.Context(), c.owner, c.line, command.ChannelEmail, subjects); err != nil {
			b.Fatal(err)
		}
	}
}
