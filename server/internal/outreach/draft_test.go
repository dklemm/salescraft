package outreach_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/outreach"
	"github.com/chaordic-io/crm/server/internal/prospect"
)

// draftFor is outreach_draft.create of an email to the person by the line.
func draftFor(line, person uuid.UUID) outreach.CreateDraftInput {
	return outreach.CreateDraftInput{
		DraftTarget: outreach.DraftTarget{BusinessLineID: line, Channel: command.ChannelEmail, PersonID: &person},
		Subject:     "  Your pilot  ", Body: "Hello Claire,\n\nShall we start the pilot in May?",
	}
}

// sentFor is outreach_draft.mark_sent of the draft as read.
func sentFor(d *outreach.OutreachDraft) outreach.MarkSentInput {
	return outreach.MarkSentInput{DraftID: d.ID, DraftTarget: outreach.DraftTarget{
		BusinessLineID: d.BusinessLineID, Channel: d.Channel, PersonID: d.PersonID, OrganisationID: d.OrganisationID,
	}}
}

// markSent runs outreach_draft.mark_sent with If-Match: the version.
func (e *env) markSent(a *command.Actor, in *outreach.MarkSentInput, version int64) (command.Result, error) {
	return e.layer.Run(context.Background(), a, "outreach_draft.mark_sent", in, command.Options{ExpectedVersion: &version})
}

// An agent drafts; a person sends it from their own mail and marks it sent, which logs the touch in the
// same transaction, moves the list's member and writes one event (R-3.11.6, docs/assumptions/agents.md#a9).
func TestDraftMarkedSentLogsTheTouch(t *testing.T) {
	e := newEnforcedEnv(t, nil)
	c := e.newCast(t)
	fr := e.person(t, c, "FR", "claire@example.fr")
	e.relate(t, c, c.line, fr, false, contact.BasisInbound, contact.StatusProspect)
	list := mustRun[prospect.ProspectList](t, e, c.owner, "prospect_list.create", prospect.CreateListInput{BusinessLineID: c.line, Name: "Pilots", Channel: command.ChannelEmail})
	mustRun[prospect.AddedProspectListMembers](t, e, c.owner, "prospect_list.add_members", prospect.AddMembersInput{
		ListID: list.ID, BusinessLineID: c.line, Channel: command.ChannelEmail, PersonIDs: []uuid.UUID{fr},
	})
	agent := e.storedAgent(t, c, nil)

	in := draftFor(c.line, fr)
	in.ListID = &list.ID
	d := mustRun[outreach.OutreachDraft](t, e, agent, "outreach_draft.create", in)
	if d.Status != outreach.DraftOpen || d.Subject != "Your pilot" || d.CreatedBy.Kind != command.ActorAgent || d.Version != 1 {
		t.Errorf("draft = %+v", d)
	}
	if n := e.count(t, c, "SELECT count(*) FROM activities"); n != 0 {
		t.Errorf("drafting logged %d activities: the CRM sends nothing", n)
	}

	// Agents send nothing, so they mark nothing sent.
	_, err := e.markSent(agent, new(sentFor(&d)), d.Version)
	wantCode(t, err, "forbidden")

	events := e.count(t, c, "SELECT count(*) FROM events")
	res, err := e.markSent(c.member, new(sentFor(&d)), d.Version)
	if err != nil {
		t.Fatalf("mark sent: %v", err)
	}
	sent, _ := res.Output.(outreach.SentDraft)
	if sent.Draft.Status != outreach.DraftSent || sent.Draft.ActivityID == nil || *sent.Draft.ActivityID != sent.Touch.ActivityID ||
		sent.Draft.DecidedBy == nil || sent.Draft.DecidedBy.Kind != command.ActorUser || sent.Draft.Version != 2 {
		t.Errorf("sent draft = %+v", sent.Draft)
	}
	if sent.Touch.Subject != "Your pilot" || !strings.HasSuffix(sent.Touch.Summary, "Shall we start the pilot in May?") || sent.Touch.Type != "email" {
		t.Errorf("touch = %+v", sent.Touch)
	}
	if sent.Touch.Member == nil || sent.Touch.Member.Status != prospect.StatusContacted {
		t.Errorf("member = %+v, want contacted", sent.Touch.Member)
	}
	if n := e.count(t, c, "SELECT count(*) FROM events") - events; n != 1 {
		t.Errorf("%d events, want 1", n)
	}

	// Sent once; a draft sent or discarded is decided.
	_, err = e.markSent(c.member, new(sentFor(&d)), sent.Draft.Version)
	wantCode(t, err, "outreach_draft_sent")
	_, err = e.run(c.member, "outreach_draft.discard", outreach.DraftInput{DraftID: d.ID})
	wantCode(t, err, "outreach_draft_sent")
}

// What the rules deny is refused on drafting (an agent always, a person without an override) and
// checked again when the draft is marked sent: a person may override it then, recorded in the event.
func TestDraftsAreOutreachCommands(t *testing.T) {
	e := newEnforcedEnv(t, nil)
	c := e.newCast(t)
	fr := e.person(t, c, "FR", "claire@example.fr")
	agent := e.storedAgent(t, c, nil)

	_, err := e.run(agent, "outreach_draft.create", draftFor(c.line, fr))
	if got := outreachDenied(t, err); got.Rule != "unverified-cold-email" {
		t.Errorf("refused by %s", got.Rule)
	}
	mustRun[outreach.VerifiedCountry](t, e, c.admin, "outreach.verify_country", outreach.VerifyCountryInput{Country: "FR", Note: "Checked the CNIL guidance"})
	d := mustRun[outreach.OutreachDraft](t, e, agent, "outreach_draft.create", draftFor(c.line, fr))
	mustRun[outreach.VerifiedCountry](t, e, c.admin, "outreach.unverify_country", outreach.CountryInput{Country: "FR"})

	_, err = e.markSent(c.member, new(sentFor(&d)), d.Version)
	outreachDenied(t, err)
	in := sentFor(&d)
	in.Override = &command.OutreachOverride{Reason: "Claire replied to our webinar invite"}
	res, err := e.markSent(c.member, &in, d.Version)
	if err != nil {
		t.Fatalf("mark sent with an override: %v", err)
	}
	if n := e.count(t, c, "SELECT count(*) FROM event_outreach_overrides WHERE event_id = $1 AND 'unverified-cold-email' = ANY (rules)", res.EventID); n != 1 {
		t.Errorf("the override is not recorded beside the event")
	}

	// Do-not-contact: no draft, not even by a person with a reason.
	dnc := e.person(t, c, "SE")
	e.relate(t, c, c.line, dnc, false, contact.BasisInbound, contact.StatusDoNotContact)
	in2 := draftFor(c.line, dnc)
	in2.Override = &command.OutreachOverride{Reason: "They asked us to call back"}
	if got := outreachDenied(t, func() error { _, err := e.run(c.owner, "outreach_draft.create", in2); return err }()); got.Overridable {
		t.Errorf("do-not-contact overridable")
	}
}

// mark_sent names the draft's line, channel and contact as read (its outreach targets are known before
// it is read): another is a conflict. If-Match is the draft's version. A discarded draft is not sent.
func TestMarkSentRefusals(t *testing.T) {
	e := newEnforcedEnv(t, nil)
	c := e.newCast(t)
	p := e.person(t, c, "SE")
	e.relate(t, c, c.line, p, false, contact.BasisReferral, contact.StatusActive)
	d := mustRun[outreach.OutreachDraft](t, e, c.owner, "outreach_draft.create", draftFor(c.line, p))

	other := sentFor(&d)
	other.Channel = command.ChannelPhone
	_, err := e.markSent(c.owner, &other, d.Version)
	wantCode(t, err, "outreach_draft_mismatch")
	_, err = e.markSent(c.owner, new(sentFor(&d)), d.Version+1)
	wantCode(t, err, "version_conflict")
	// A member of the other line never sees it.
	outsider := e.newUser(t, c.ws, command.RoleMember, c.other)
	_, err = e.run(outsider, "outreach_draft.discard", outreach.DraftInput{DraftID: d.ID})
	wantCode(t, err, "outreach_draft_not_found")

	discarded := mustRun[outreach.OutreachDraft](t, e, c.owner, "outreach_draft.discard", outreach.DraftInput{DraftID: d.ID})
	if discarded.Status != outreach.DraftDiscarded || discarded.DecidedAt == nil {
		t.Errorf("discarded = %+v", discarded)
	}
	_, err = e.run(c.owner, "outreach_draft.mark_sent", sentFor(&d))
	wantCode(t, err, "outreach_draft_discarded")
}

// A draft's input: exactly one of a person and an organisation, a subject of one line, a body that is
// text and not blank; a list of the line that has them.
func TestDraftInput(t *testing.T) {
	e := newEnforcedEnv(t, nil)
	c := e.newCast(t)
	p := e.person(t, c, "SE")
	e.relate(t, c, c.line, p, false, contact.BasisReferral, contact.StatusActive)

	blank := draftFor(c.line, p)
	blank.Body = " \n "
	_, err := e.run(c.owner, "outreach_draft.create", blank)
	wantCode(t, err, command.CodeInvalidInput)
	twoLines := draftFor(c.line, p)
	twoLines.Subject = "One\nTwo"
	_, err = e.run(c.owner, "outreach_draft.create", twoLines)
	wantCode(t, err, command.CodeInvalidInput)
	both := draftFor(c.line, p)
	org := e.organisation(t, c, "SE")
	both.OrganisationID = &org
	_, err = e.run(c.owner, "outreach_draft.create", both)
	wantCode(t, err, command.CodeInvalidInput)

	list := mustRun[prospect.ProspectList](t, e, c.owner, "prospect_list.create", prospect.CreateListInput{BusinessLineID: c.line, Name: "Q4", Channel: command.ChannelEmail})
	onList := draftFor(c.line, p)
	onList.ListID = &list.ID
	_, err = e.run(c.owner, "outreach_draft.create", onList)
	wantCode(t, err, "prospect_list_member_not_found")

	// Any text body within the limits is kept as written.
	rapid.Check(t, func(rt *rapid.T) {
		body := rapid.StringMatching(`[A-Za-zÄÖÜäöüß0-9 ,.!?\n\t-]{0,300}`).Draw(rt, "body")
		in := draftFor(c.line, p)
		in.Body, in.Subject = body, ""
		res, err := e.run(c.owner, "outreach_draft.create", in)
		if strings.TrimSpace(body) == "" {
			wantCode(rt, err, command.CodeInvalidInput)
			return
		}
		if err != nil {
			rt.Fatalf("body %q: %v", body, err)
		}
		if got, _ := res.Output.(outreach.OutreachDraft); got.Body != body {
			rt.Fatalf("body %q kept as %q", body, got.Body)
		}
	})
}

// The drafts list: newest first, of the lines the reader may work in, by person and status, paged.
func TestDraftsList(t *testing.T) {
	e := newEnforcedEnv(t, nil)
	c := e.newCast(t)
	p := e.person(t, c, "SE")
	for _, line := range []uuid.UUID{c.line, c.other} {
		e.relate(t, c, line, p, false, contact.BasisReferral, contact.StatusActive)
	}
	first := mustRun[outreach.OutreachDraft](t, e, c.owner, "outreach_draft.create", draftFor(c.line, p))
	second := mustRun[outreach.OutreachDraft](t, e, c.owner, "outreach_draft.create", draftFor(c.line, p))
	otherLine := mustRun[outreach.OutreachDraft](t, e, c.owner, "outreach_draft.create", draftFor(c.other, p))
	mustRun[outreach.OutreachDraft](t, e, c.owner, "outreach_draft.discard", outreach.DraftInput{DraftID: first.ID})

	ids := func(a *command.Actor, f outreach.DraftFilter, after *outreach.DraftCursor, limit int) []uuid.UUID {
		t.Helper()
		ds, err := e.reader.Drafts(context.Background(), a, &f, after, limit)
		if err != nil {
			t.Fatalf("drafts: %v", err)
		}
		out := make([]uuid.UUID, len(ds))
		for i := range ds {
			out[i] = ds[i].ID
		}
		return out
	}
	same := func(name string, got, want []uuid.UUID) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("%s: %v, want %v", name, got, want)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("%s: %v, want %v", name, got, want)
			}
		}
	}
	same("owner", ids(c.owner, outreach.DraftFilter{Person: p}, nil, 50), []uuid.UUID{otherLine.ID, second.ID, first.ID})
	same("member of the first line", ids(c.member, outreach.DraftFilter{}, nil, 50), []uuid.UUID{second.ID, first.ID})
	same("open ones", ids(c.owner, outreach.DraftFilter{Status: outreach.DraftOpen, BusinessLine: c.line}, nil, 50), []uuid.UUID{second.ID})
	same("a page after the cursor", ids(c.owner, outreach.DraftFilter{}, &outreach.DraftCursor{ID: second.ID}, 1), []uuid.UUID{first.ID})
}

// A merge moves the merged person's drafts to the survivor, as every reference (R-3.3.8).
func TestMergeMovesDrafts(t *testing.T) {
	e := newEnforcedEnv(t, nil)
	c := e.newCast(t)
	survivor, merged := e.person(t, c, "SE"), e.person(t, c, "SE")
	e.relate(t, c, c.line, merged, false, contact.BasisReferral, contact.StatusActive)
	d := mustRun[outreach.OutreachDraft](t, e, c.owner, "outreach_draft.create", draftFor(c.line, merged))
	mustRun[contact.MergedPeople](t, e, c.owner, "person.merge", contact.MergePeopleInput{SurvivorID: survivor, MergedID: merged})
	ds, err := e.reader.Drafts(context.Background(), c.owner, &outreach.DraftFilter{Person: survivor}, nil, 50)
	if err != nil || len(ds) != 1 || ds[0].ID != d.ID || ds[0].Version != 2 {
		t.Errorf("survivor's drafts = %+v, %v", ds, err)
	}
}

// Marking a draft sent is for people only (R-3.11.6): an agent is 403 forbidden whatever its policy for
// the command (deny, propose, auto) and whether or not the outreach rules allow it, before the policy,
// the rules or the propose path, so it never gets a Proposal of it.
func TestAgentsNeverMarkSent(t *testing.T) {
	e := newEnforcedEnv(t, nil)
	c := e.newCast(t)
	allowed := e.person(t, c, "SE")
	e.relate(t, c, c.line, allowed, false, contact.BasisReferral, contact.StatusActive)
	denied := e.person(t, c, "DE")
	toDenied := draftFor(c.line, denied)
	toDenied.Override = &command.OutreachOverride{Reason: "They asked for it at the fair"}
	drafts := []outreach.OutreachDraft{
		mustRun[outreach.OutreachDraft](t, e, c.owner, "outreach_draft.create", draftFor(c.line, allowed)),
		mustRun[outreach.OutreachDraft](t, e, c.owner, "outreach_draft.create", toDenied),
	}
	for _, p := range command.Policies {
		agent := e.storedAgent(t, c, map[string]command.Policy{"outreach_draft.mark_sent": p})
		for i := range drafts {
			before := e.count(t, c, "SELECT count(*) FROM proposals") + e.count(t, c, "SELECT count(*) FROM activities")
			_, err := e.markSent(agent, new(sentFor(&drafts[i])), drafts[i].Version)
			wantCode(t, err, "forbidden")
			if after := e.count(t, c, "SELECT count(*) FROM proposals") + e.count(t, c, "SELECT count(*) FROM activities"); after != before {
				t.Errorf("policy %s: an agent's mark_sent wrote %d rows", p, after-before)
			}
		}
	}
	integration := &command.Actor{
		Kind: command.ActorIntegration, ID: uuid.Must(uuid.NewV7()), Workspace: c.ws,
		Lines: command.OnlyLines(c.line), Scope: []string{"outreach_draft.mark_sent"},
	}
	_, err := e.markSent(integration, new(sentFor(&drafts[0])), drafts[0].Version)
	wantCode(t, err, "forbidden")
}

// A draft's message is sent once a person marks it sent: when its list was archived, or no longer has
// the person, since it was drafted, the touch is logged without the list and the draft is sent
// (assumed 2026-12-16, not confirmed; docs/assumptions/agents.md).
func TestMarkSentAfterTheListChanged(t *testing.T) {
	e := newEnforcedEnv(t, nil)
	c := e.newCast(t)
	newList := func(name string) prospect.ProspectList {
		return mustRun[prospect.ProspectList](t, e, c.owner, "prospect_list.create", prospect.CreateListInput{BusinessLineID: c.line, Name: name, Channel: command.ChannelEmail})
	}
	onList := func(list prospect.ProspectList) (outreach.OutreachDraft, prospect.ProspectListMember) {
		p := e.person(t, c, "SE")
		e.relate(t, c, c.line, p, false, contact.BasisReferral, contact.StatusActive)
		added := mustRun[prospect.AddedProspectListMembers](t, e, c.owner, "prospect_list.add_members", prospect.AddMembersInput{
			ListID: list.ID, BusinessLineID: c.line, Channel: command.ChannelEmail, PersonIDs: []uuid.UUID{p},
		})
		in := draftFor(c.line, p)
		in.ListID = &list.ID
		return mustRun[outreach.OutreachDraft](t, e, c.owner, "outreach_draft.create", in), added.Added[0]
	}
	sendWithoutList := func(name string, d *outreach.OutreachDraft) {
		t.Helper()
		res, err := e.markSent(c.owner, new(sentFor(d)), d.Version)
		if err != nil {
			t.Fatalf("%s: mark sent: %v", name, err)
		}
		sent, _ := res.Output.(outreach.SentDraft)
		if sent.Draft.Status != outreach.DraftSent || sent.Touch.ListID != nil || sent.Touch.Member != nil || len(sent.Touch.Changes) != 0 {
			t.Errorf("%s: sent %+v, touch %+v", name, sent.Draft, sent.Touch)
		}
		if sent.Draft.ListID == nil || *sent.Draft.ListID != *d.ListID {
			t.Errorf("%s: the draft lost its list: %+v", name, sent.Draft)
		}
	}

	archived := newList("Archived")
	d, _ := onList(archived)
	mustRun[prospect.UpdatedProspectList](t, e, c.owner, "prospect_list.archive", prospect.ProspectListTarget{ListID: archived.ID})
	sendWithoutList("archived list", &d)

	kept := newList("Kept")
	d, m := onList(kept)
	mustRun[prospect.RemovedProspectListMembers](t, e, c.owner, "prospect_list.remove_members", prospect.ProspectListMemberIDsInput{ListID: kept.ID, MemberIDs: []uuid.UUID{m.ID}})
	sendWithoutList("member removed", &d)

	// A list in use that still has the member: its member is contacted, as before.
	d, _ = onList(kept)
	res, err := e.markSent(c.owner, new(sentFor(&d)), d.Version)
	if sent, _ := res.Output.(outreach.SentDraft); err != nil || sent.Touch.Member == nil || sent.Touch.Member.Status != prospect.StatusContacted {
		t.Errorf("on the list: %+v, %v", sent.Touch, err)
	}
}

// The longest draft (a subject of MaxDraftSubject characters and a body of MaxDraftBody) is marked sent:
// its touch's summary, the subject, a blank line and the body, fits what LogTouchIn takes
// (prospect.MaxLoggedSummary), though it is longer than touch.log's own (prospect.MaxSummary).
func TestLongestDraftMarkedSent(t *testing.T) {
	if outreach.MaxDraftSubject+2+outreach.MaxDraftBody > prospect.MaxLoggedSummary {
		t.Fatalf("a draft's summary (%d) is longer than a logged touch's (%d)", outreach.MaxDraftSubject+2+outreach.MaxDraftBody, prospect.MaxLoggedSummary)
	}
	e := newEnforcedEnv(t, nil)
	c := e.newCast(t)
	p := e.person(t, c, "SE")
	e.relate(t, c, c.line, p, false, contact.BasisReferral, contact.StatusActive)
	in := draftFor(c.line, p)
	in.Subject, in.Body = strings.Repeat("s", outreach.MaxDraftSubject), strings.Repeat("b", outreach.MaxDraftBody)
	d := mustRun[outreach.OutreachDraft](t, e, c.owner, "outreach_draft.create", in)
	res, err := e.markSent(c.owner, new(sentFor(&d)), d.Version)
	if err != nil {
		t.Fatalf("mark sent: %v", err)
	}
	if sent, _ := res.Output.(outreach.SentDraft); len(sent.Touch.Summary) != outreach.MaxDraftSubject+2+outreach.MaxDraftBody || sent.Touch.Subject != in.Subject {
		t.Errorf("touch summary of %d characters, subject %q", len(sent.Touch.Summary), sent.Touch.Subject)
	}
}

// A merge moves the merged organisation's drafts to the survivor (R-3.3.8), and no other draft: not
// another organisation's, nor a person's.
func TestOrganisationMergeMovesDrafts(t *testing.T) {
	e := newEnforcedEnv(t, nil)
	c := e.newCast(t)
	survivor, merged, other := e.organisation(t, c, "SE"), e.organisation(t, c, "SE"), e.organisation(t, c, "SE")
	p := e.person(t, c, "SE")
	for _, o := range []uuid.UUID{merged, other} {
		e.relate(t, c, c.line, o, true, contact.BasisReferral, contact.StatusActive)
	}
	e.relate(t, c, c.line, p, false, contact.BasisReferral, contact.StatusActive)
	toOrg := func(o uuid.UUID) outreach.CreateDraftInput {
		in := draftFor(c.line, p)
		in.PersonID, in.OrganisationID = nil, &o
		return in
	}
	d := mustRun[outreach.OutreachDraft](t, e, c.owner, "outreach_draft.create", toOrg(merged))
	untouched := mustRun[outreach.OutreachDraft](t, e, c.owner, "outreach_draft.create", toOrg(other))
	personal := mustRun[outreach.OutreachDraft](t, e, c.owner, "outreach_draft.create", draftFor(c.line, p))
	mustRun[contact.MergedOrganisations](t, e, c.owner, "organisation.merge", contact.MergeOrganisationsInput{SurvivorID: survivor, MergedID: merged})

	drafts := func(f outreach.DraftFilter) []outreach.OutreachDraft {
		t.Helper()
		ds, err := e.reader.Drafts(context.Background(), c.owner, &f, nil, 50)
		if err != nil {
			t.Fatalf("drafts: %v", err)
		}
		return ds
	}
	if ds := drafts(outreach.DraftFilter{Organisation: survivor}); len(ds) != 1 || ds[0].ID != d.ID || ds[0].Version != 2 ||
		ds[0].OrganisationID == nil || *ds[0].OrganisationID != survivor || ds[0].PersonID != nil {
		t.Errorf("survivor's drafts = %+v", ds)
	}
	if ds := drafts(outreach.DraftFilter{Organisation: merged}); len(ds) != 0 {
		t.Errorf("the merged organisation keeps drafts: %+v", ds)
	}
	if ds := drafts(outreach.DraftFilter{Organisation: other}); len(ds) != 1 || ds[0].ID != untouched.ID || ds[0].Version != 1 {
		t.Errorf("another organisation's drafts = %+v", ds)
	}
	if ds := drafts(outreach.DraftFilter{Person: p}); len(ds) != 1 || ds[0].ID != personal.ID || ds[0].Version != 1 {
		t.Errorf("the person's drafts = %+v", ds)
	}
}
