package contact_test

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/activity"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/customfield"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/lead"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/prospect"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/testutil"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// The records of inbound a merge moves (docs/SPEC.md R-3.3.8): leads, product users and product
// leads, and places on prospect lists, once per list.

// newInboundMergeEnv is newMergeEnv with the lead and prospect list commands.
func newInboundMergeEnv(tb testing.TB) env {
	tb.Helper()
	d := testutil.NewDB(tb)
	st := store.New(d.App)
	cmds := workspace.Commands()
	cmds = append(cmds, pipeline.Commands(deal.MoveStageDeals)...)
	cmds = append(cmds, customfield.Commands()...)
	cmds = append(cmds, contact.Commands()...)
	cmds = append(cmds, deal.Commands()...)
	cmds = append(cmds, activity.Commands()...)
	cmds = append(cmds, lead.Commands()...)
	cmds = append(cmds, prospect.Commands()...)
	return env{store: st, layer: command.NewLayer(st, command.MustRegistry(cmds...)), reader: contact.NewReader(st)}
}

// newList creates a prospect list of the line, worked by email.
func (e env) newList(t fataler, a *command.Actor, line uuid.UUID, name string) prospect.ProspectList {
	t.Helper()
	return mustRun[prospect.ProspectList](t, e, a, "prospect_list.create", prospect.CreateListInput{BusinessLineID: line, Name: name, Channel: command.ChannelEmail})
}

// addMembers puts the people and organisations on the list, answering their member ids in that order.
func (e env) addMembers(t fataler, a *command.Actor, l *prospect.ProspectList, people, orgs []uuid.UUID) []uuid.UUID {
	t.Helper()
	added := mustRun[prospect.AddedProspectListMembers](t, e, a, "prospect_list.add_members", prospect.AddMembersInput{
		ListID: l.ID, BusinessLineID: l.BusinessLineID, Channel: l.Channel, PersonIDs: people, OrganisationIDs: orgs,
	}).Added
	ids := make([]uuid.UUID, len(added))
	for i := range added {
		ids[i] = added[i].ID
	}
	return ids
}

// exclude sets the members excluded, for the reason.
func (e env) exclude(t fataler, a *command.Actor, list uuid.UUID, reason string, members ...uuid.UUID) {
	t.Helper()
	mustRun[prospect.ProspectListMemberStatusChanged](t, e, a, "prospect_list.set_member_status", prospect.SetMemberStatusInput{
		ProspectListMemberIDsInput: prospect.ProspectListMemberIDsInput{ListID: list, MemberIDs: members},
		Status:                     prospect.StatusExcluded, ExcludedReason: reason,
	})
}

// member is a list member's subject, status and reason.
type member struct {
	person, org *uuid.UUID
	status      string
	reason      *string
}

// members are a list's members by id, read as the app role in the workspace.
func (e env) members(t fataler, ws, list uuid.UUID) map[uuid.UUID]member {
	t.Helper()
	out := map[uuid.UUID]member{}
	err := e.store.WithTenant(context.Background(), ws, func(_ *db.Queries, tx pgx.Tx) error {
		rows, err := tx.Query(context.Background(), "SELECT id, person_id, organisation_id, status, excluded_reason FROM prospect_list_members WHERE list_id = $1", list)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var (
				id uuid.UUID
				m  member
			)
			if err := rows.Scan(&id, &m.person, &m.org, &m.status, &m.reason); err != nil {
				return err
			}
			out[id] = m
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatalf("read the list's members: %v", err)
	}
	return out
}

// productLead is a product's lead of a person, made as ingest makes it, with one signal: the product
// user, the lead and the signal's ids.
type productLead struct{ user, lead, signal uuid.UUID }

// newProduct creates a product of the line with an ingest key, answering both.
func (e env) newProduct(t fataler, ws, line uuid.UUID, name string) (product, key uuid.UUID) {
	t.Helper()
	err := e.store.WithTenant(context.Background(), ws, func(q *db.Queries, _ pgx.Tx) error {
		p, err := q.CreateProduct(context.Background(), db.CreateProductParams{WorkspaceID: ws, ID: uuid.Must(uuid.NewV7()), BusinessLineID: line, Name: name})
		if err != nil {
			return err
		}
		k, err := q.CreateIngestKey(context.Background(), db.CreateIngestKeyParams{
			WorkspaceID: ws, ID: uuid.Must(uuid.NewV7()), ProductID: p.ID, Name: "Key", Salt: make([]byte, 32), SecretHint: "abcd", CreatedByKind: "system",
		})
		product, key = p.ID, k.ID
		return err
	})
	if err != nil {
		t.Fatalf("create the product: %v", err)
	}
	return product, key
}

func (e env) newProductLead(t fataler, ws, line, product, key, person uuid.UUID, externalID string) productLead {
	t.Helper()
	ctx := context.Background()
	out := productLead{user: uuid.Must(uuid.NewV7()), lead: uuid.Must(uuid.NewV7()), signal: uuid.Must(uuid.NewV7())}
	err := e.store.WithTenant(ctx, ws, func(q *db.Queries, _ pgx.Tx) error {
		if _, err := q.CreateProductUser(ctx, db.CreateProductUserParams{
			WorkspaceID: ws, ID: out.user, ProductID: product, ExternalUserID: externalID, PersonID: person,
		}); err != nil {
			return err
		}
		if _, err := q.CreateIngestLead(ctx, db.CreateIngestLeadParams{
			WorkspaceID: ws, ID: out.lead, BusinessLineID: line, Title: "Lead " + externalID, PersonID: &person, ProductID: &product, CreatedByKind: "system",
		}); err != nil {
			return err
		}
		_, err := q.InsertSignal(ctx, db.InsertSignalParams{
			WorkspaceID: ws, ID: out.signal, ProductID: product, PersonID: person, LeadID: out.lead, Type: "signup",
			ExternalEventID: "e-" + externalID, Properties: []byte("{}"), OccurredAt: time.Now(), IngestKeyID: key,
		})
		return err
	})
	if err != nil {
		t.Fatalf("create the product lead: %v", err)
	}
	return out
}

// leadRow is a lead's person, organisation and whether it is deleted.
type leadRow struct {
	person, org *uuid.UUID
	deleted     bool
	version     int64
}

func (e env) leadRow(t fataler, ws, id uuid.UUID) leadRow {
	t.Helper()
	var l leadRow
	err := e.store.WithTenant(context.Background(), ws, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), "SELECT person_id, organisation_id, deleted_at IS NOT NULL, version FROM leads WHERE id = $1", id).
			Scan(&l.person, &l.org, &l.deleted, &l.version)
	})
	if err != nil {
		t.Fatalf("read lead %s: %v", id, err)
	}
	return l
}

// eventMoved is what the last event of the command in the workspace says moved.
func (e env) eventMoved(t fataler, ws uuid.UUID, cmd string) map[string][]uuid.UUID {
	t.Helper()
	raw := scalar[[]byte](t, e, ws, "SELECT result FROM events WHERE command = $1 ORDER BY occurred_at DESC, id DESC LIMIT 1", cmd)
	var res struct {
		Moved map[string]json.RawMessage `json:"moved"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatalf("read the event's result: %v", err)
	}
	out := map[string][]uuid.UUID{}
	for _, k := range []string{"leads", "combinedLeads", "listMembers", "combinedListMembers", "activities", "notes"} {
		if v, ok := res.Moved[k]; ok {
			var ids []uuid.UUID
			if err := json.Unmarshal(v, &ids); err != nil {
				t.Fatalf("moved.%s: %v", k, err)
			}
			out[k] = ids
		}
	}
	return out
}

func sameIDs(got, want []uuid.UUID) bool {
	a, b := slices.Clone(got), slices.Clone(want)
	slices.SortFunc(a, compareIDs)
	slices.SortFunc(b, compareIDs)
	return slices.Equal(a, b)
}

// R-3.3.8: person.merge gives the survivor the merged person's leads (deleted ones too), product users
// and places on prospect lists. A product both have a lead in use of keeps the survivor's, which takes
// the merged lead's signals; the merged lead is deleted. A list both are on keeps the survivor's place,
// excluded with the merged one's reason when only the merged one's was; the merged one's place goes.
// The event records what moved.
func TestPersonMergeMovesLeadsAndListMembers(t *testing.T) {
	e := newInboundMergeEnv(t)
	c := e.newCast(t)
	line, _ := e.lineWithPipeline(t, c.owner, "Product")
	sv := e.newPerson(t, c.owner, "Anna Example", "anna@acme.example")
	m := e.newPerson(t, c.owner, "Anna Exampel", "anna.e@beta.example")

	// Leads: one of the merged person's by hand, and one deleted.
	manual := mustRun[lead.Lead](t, e, c.owner, "lead.create", lead.CreateLeadInput{BusinessLineID: line, PersonID: &m.ID})
	gone := mustRun[lead.Lead](t, e, c.owner, "lead.create", lead.CreateLeadInput{BusinessLineID: line, PersonID: &m.ID, Title: "Gone"})
	mustRun[lead.UpdatedLead](t, e, c.owner, "lead.delete", lead.LeadTarget{LeadID: gone.ID}, gone.Version)
	// Product leads: both have one of app; only the merged person one of tool.
	app, appKey := e.newProduct(t, c.ws, line, "App")
	tool, toolKey := e.newProduct(t, c.ws, line, "Tool")
	svApp := e.newProductLead(t, c.ws, line, app, appKey, sv.ID, "sv-app")
	mApp := e.newProductLead(t, c.ws, line, app, appKey, m.ID, "m-app")
	mTool := e.newProductLead(t, c.ws, line, tool, toolKey, m.ID, "m-tool")

	// Lists: both on "Both" (the merged one excluded); only the merged one on "Merged".
	both := e.newList(t, c.owner, line, "Both")
	mergedOnly := e.newList(t, c.owner, line, "Merged")
	bothIDs := e.addMembers(t, c.owner, &both, []uuid.UUID{sv.ID, m.ID}, nil)
	svOnBoth, mOnBoth := bothIDs[0], bothIDs[1]
	e.exclude(t, c.owner, both.ID, "Asked not to be emailed", mOnBoth)
	mOnMerged := e.addMembers(t, c.owner, &mergedOnly, []uuid.UUID{m.ID}, nil)[0]

	// The folded lead's note (linked to it only) and planned call (linked to it and the merged person).
	leadNote := mustRun[activity.Note](t, e, c.owner, "note.create", activity.CreateNoteInput{Body: "Asked for pricing", Links: activity.Links{LeadID: &mApp.lead}})
	leadCall := mustRun[activity.Activity](t, e, c.owner, "activity.create", activity.CreateActivityInput{
		ActivityFields: activity.ActivityFields{Type: "call", Subject: "Pricing call", DueDate: "2030-01-01"},
		Links:          activity.Links{LeadID: &mApp.lead, PersonID: &m.ID},
	})

	manualBefore := e.leadRow(t, c.ws, manual.ID)
	out := mustRun[contact.MergedPeople](t, e, c.owner, "person.merge", contact.MergePeopleInput{SurvivorID: sv.ID, MergedID: m.ID}, sv.Version)

	// Leads.
	for _, id := range []uuid.UUID{manual.ID, gone.ID, mTool.lead, mApp.lead} {
		if l := e.leadRow(t, c.ws, id); l.person == nil || *l.person != sv.ID {
			t.Errorf("lead %s: person %v, want the survivor", id, l.person)
		}
	}
	if l := e.leadRow(t, c.ws, manual.ID); l.deleted || l.version != manualBefore.version+1 {
		t.Errorf("the merged person's lead: deleted %v, version %d; want in use, a new version (%d)", l.deleted, l.version, manualBefore.version+1)
	}
	if !e.leadRow(t, c.ws, gone.ID).deleted || e.leadRow(t, c.ws, mTool.lead).deleted {
		t.Error("a deleted lead must stay deleted, and a product lead the survivor had none of in use")
	}
	if !e.leadRow(t, c.ws, mApp.lead).deleted || e.leadRow(t, c.ws, svApp.lead).deleted {
		t.Error("the merged person's lead of a product the survivor has a lead of must be deleted, the survivor's kept")
	}
	if n := scalar[int64](t, e, c.ws, "SELECT count(*) FROM leads WHERE person_id = $1 AND product_id = $2 AND deleted_at IS NULL", sv.ID, app); n != 1 {
		t.Errorf("the survivor has %d leads of the product in use, want 1", n)
	}
	if got := scalar[uuid.UUID](t, e, c.ws, "SELECT lead_id FROM signals WHERE id = $1", mApp.signal); got != svApp.lead {
		t.Errorf("the merged lead's signal names lead %s, want the survivor's %s", got, svApp.lead)
	}
	if got := scalar[uuid.UUID](t, e, c.ws, "SELECT lead_id FROM signals WHERE id = $1", mTool.signal); got != mTool.lead {
		t.Errorf("the moved lead's signal names lead %s, want its own %s", got, mTool.lead)
	}
	// The folded lead's note and call name the survivor's lead, a new version each (assumed 2026-12-16,
	// not confirmed; listed in docs/assumptions/inbound.md).
	for _, r := range []struct {
		table string
		id    uuid.UUID
		was   int64
	}{{"notes", leadNote.ID, leadNote.Version}, {"activities", leadCall.ID, leadCall.Version}} {
		if got := scalar[uuid.UUID](t, e, c.ws, "SELECT lead_id FROM "+r.table+" WHERE id = $1", r.id); got != svApp.lead {
			t.Errorf("the folded lead's %s %s names lead %s, want the survivor's %s", r.table, r.id, got, svApp.lead)
		}
		if v := scalar[int64](t, e, c.ws, "SELECT version FROM "+r.table+" WHERE id = $1", r.id); v <= r.was {
			t.Errorf("the folded lead's %s %s: version %d, want a new one after %d", r.table, r.id, v, r.was)
		}
	}
	if got := scalar[uuid.UUID](t, e, c.ws, "SELECT person_id FROM activities WHERE id = $1", leadCall.ID); got != sv.ID {
		t.Errorf("the folded lead's call is person %s's, want the survivor's", got)
	}
	// Product users and signals.
	for _, pu := range []uuid.UUID{mApp.user, mTool.user} {
		if got := scalar[uuid.UUID](t, e, c.ws, "SELECT person_id FROM product_users WHERE id = $1", pu); got != sv.ID {
			t.Errorf("product user %s is person %s, want the survivor", pu, got)
		}
	}
	if n := scalar[int64](t, e, c.ws, "SELECT count(*) FROM signals WHERE person_id = $1", m.ID); n != 0 {
		t.Errorf("%d signals still name the merged person", n)
	}

	// Prospect lists: the survivor once on each.
	bm := e.members(t, c.ws, both.ID)
	if len(bm) != 1 {
		t.Fatalf("list Both has %d members, want the survivor once: %v", len(bm), bm)
	}
	if s, ok := bm[svOnBoth]; !ok || *s.person != sv.ID || s.status != "excluded" || s.reason == nil || *s.reason != "Asked not to be emailed" {
		t.Errorf("the survivor's place on Both: %+v, want theirs, excluded with the merged one's reason", s)
	}
	mm := e.members(t, c.ws, mergedOnly.ID)
	if s, ok := mm[mOnMerged]; len(mm) != 1 || !ok || *s.person != sv.ID || s.status != "to_contact" {
		t.Errorf("list Merged: %v, want the merged person's place, now the survivor's, as it was", mm)
	}

	// The answer and the event say what moved.
	want := map[string][]uuid.UUID{
		"leads": {manual.ID, gone.ID, mTool.lead}, "combinedLeads": {mApp.lead},
		"listMembers": {mOnMerged}, "combinedListMembers": {mOnBoth},
		"activities": {leadCall.ID}, "notes": {leadNote.ID},
	}
	got := map[string][]uuid.UUID{
		"leads": out.Moved.Leads, "combinedLeads": out.Moved.CombinedLeads,
		"listMembers": out.Moved.ListMembers, "combinedListMembers": out.Moved.CombinedListMembers,
		"activities": out.Moved.Activities, "notes": out.Moved.Notes,
	}
	ev := e.eventMoved(t, c.ws, "person.merge")
	for k, w := range want {
		if !sameIDs(got[k], w) {
			t.Errorf("moved.%s = %v, want %v", k, got[k], w)
		}
		if !sameIDs(ev[k], w) {
			t.Errorf("the event's moved.%s = %v, want %v", k, ev[k], w)
		}
	}
}

// R-3.3.8: where both people are on a list and neither or only the survivor is excluded, the
// survivor's place stays as it is.
func TestPersonMergeKeepsTheSurvivorsPlace(t *testing.T) {
	e := newInboundMergeEnv(t)
	c := e.newCast(t)
	line, _ := e.lineWithPipeline(t, c.owner, "Product")
	sv := e.newPerson(t, c.owner, "Anna")
	m := e.newPerson(t, c.owner, "Anna E")
	l := e.newList(t, c.owner, line, "List")
	ids := e.addMembers(t, c.owner, &l, []uuid.UUID{sv.ID, m.ID}, nil)
	e.exclude(t, c.owner, l.ID, "Bounced", ids[0])
	mustRun[contact.MergedPeople](t, e, c.owner, "person.merge", contact.MergePeopleInput{SurvivorID: sv.ID, MergedID: m.ID}, sv.Version)
	got := e.members(t, c.ws, l.ID)
	if s, ok := got[ids[0]]; len(got) != 1 || !ok || s.status != "excluded" || *s.reason != "Bounced" {
		t.Errorf("members %v, want the survivor's place excluded as it was", got)
	}
}

// R-3.3.8: organisation.merge gives the survivor the merged organisation's leads and places on lists,
// once per list.
func TestOrganisationMergeMovesLeadsAndListMembers(t *testing.T) {
	e := newInboundMergeEnv(t)
	c := e.newCast(t)
	line, _ := e.lineWithPipeline(t, c.owner, "Consulting")
	sv := e.newOrganisation(t, c.owner, "Acme", "acme.example")
	m := e.newOrganisation(t, c.owner, "Acme Ltd", "acme.co.example")
	l := mustRun[lead.Lead](t, e, c.owner, "lead.create", lead.CreateLeadInput{BusinessLineID: line, OrganisationID: &m.ID})
	both := e.newList(t, c.owner, line, "Both")
	ids := e.addMembers(t, c.owner, &both, nil, []uuid.UUID{sv.ID, m.ID})
	out := mustRun[contact.MergedOrganisations](t, e, c.owner, "organisation.merge", contact.MergeOrganisationsInput{SurvivorID: sv.ID, MergedID: m.ID}, sv.Version)

	if r := e.leadRow(t, c.ws, l.ID); r.org == nil || *r.org != sv.ID {
		t.Errorf("the lead's organisation is %v, want the survivor", r.org)
	}
	got := e.members(t, c.ws, both.ID)
	if s, ok := got[ids[0]]; len(got) != 1 || !ok || *s.org != sv.ID || s.status != "to_contact" {
		t.Errorf("members %v, want the survivor's place once, as it was", got)
	}
	if !sameIDs(out.Moved.Leads, []uuid.UUID{l.ID}) || !sameIDs(out.Moved.CombinedListMembers, []uuid.UUID{ids[1]}) || len(out.Moved.ListMembers) != 0 {
		t.Errorf("moved %+v, want the lead and the merged organisation's place combined", out.Moved)
	}
}

// R-2.6, R-3.3.8: a merge that moves a lead or a place on a list of a line the actor may not work in
// is refused, and changes nothing.
func TestMergeRefusesLeadsAndListsOfHiddenLines(t *testing.T) {
	e := newInboundMergeEnv(t)
	c := e.newCast(t)
	shown, _ := e.lineWithPipeline(t, c.owner, "Shown")
	hidden, _ := e.lineWithPipeline(t, c.owner, "Hidden")
	restricted := e.member(t, c.ws, command.RoleMember, shown)

	sv := e.newPerson(t, c.owner, "Anna")
	m := e.newPerson(t, c.owner, "Anna E")
	l := mustRun[lead.Lead](t, e, c.owner, "lead.create", lead.CreateLeadInput{BusinessLineID: hidden, PersonID: &m.ID})
	_, err := e.run(restricted, "person.merge", contact.MergePeopleInput{SurvivorID: sv.ID, MergedID: m.ID}, sv.Version)
	wantError(t, err, command.ErrLineForbidden)
	if r := e.leadRow(t, c.ws, l.ID); *r.person != m.ID {
		t.Error("a refused merge moved the lead")
	}

	o1 := e.newOrganisation(t, c.owner, "Acme")
	o2 := e.newOrganisation(t, c.owner, "Acme Ltd")
	list := e.newList(t, c.owner, hidden, "Hidden list")
	e.addMembers(t, c.owner, &list, nil, []uuid.UUID{o2.ID})
	_, err = e.run(restricted, "organisation.merge", contact.MergeOrganisationsInput{SurvivorID: o1.ID, MergedID: o2.ID}, o1.Version)
	wantError(t, err, command.ErrLineForbidden)
	for _, mb := range e.members(t, c.ws, list.ID) {
		if *mb.org != o2.ID {
			t.Error("a refused merge moved the place on the list")
		}
	}
}

// Tenancy: a merge in one workspace never reaches another's leads, product users, signals or places
// on lists, and a person of another workspace cannot be merged (person_not_found).
func TestPersonMergeStaysInItsWorkspace(t *testing.T) {
	e := newInboundMergeEnv(t)
	a, b := e.newCast(t), e.newCast(t)
	lineA, _ := e.lineWithPipeline(t, a.owner, "A")
	lineB, _ := e.lineWithPipeline(t, b.owner, "B")
	svA := e.newPerson(t, a.owner, "Anna")
	mA := e.newPerson(t, a.owner, "Anna E")
	pB := e.newPerson(t, b.owner, "Bert")
	productB, keyB := e.newProduct(t, b.ws, lineB, "B app")
	plB := e.newProductLead(t, b.ws, lineB, productB, keyB, pB.ID, "b-1")
	leadB := mustRun[lead.Lead](t, e, b.owner, "lead.create", lead.CreateLeadInput{BusinessLineID: lineB, PersonID: &pB.ID})
	listB := e.newList(t, b.owner, lineB, "B list")
	memberB := e.addMembers(t, b.owner, &listB, []uuid.UUID{pB.ID}, nil)[0]
	mustRun[lead.Lead](t, e, a.owner, "lead.create", lead.CreateLeadInput{BusinessLineID: lineA, PersonID: &mA.ID})

	// B's person named from A is not found, as survivor or as the one merged.
	_, err := e.run(a.owner, "person.merge", contact.MergePeopleInput{SurvivorID: svA.ID, MergedID: pB.ID}, svA.Version)
	wantError(t, err, contact.ErrPersonNotFound)
	_, err = e.run(a.owner, "person.merge", contact.MergePeopleInput{SurvivorID: pB.ID, MergedID: mA.ID}, pB.Version)
	wantError(t, err, contact.ErrPersonNotFound)

	before := e.leadRow(t, b.ws, leadB.ID)
	mustRun[contact.MergedPeople](t, e, a.owner, "person.merge", contact.MergePeopleInput{SurvivorID: svA.ID, MergedID: mA.ID}, svA.Version)
	if r := e.leadRow(t, b.ws, leadB.ID); *r.person != pB.ID || r.version != before.version {
		t.Errorf("B's lead changed: %+v", r)
	}
	if r := e.leadRow(t, b.ws, plB.lead); *r.person != pB.ID || r.deleted {
		t.Errorf("B's product lead changed: %+v", r)
	}
	if got := scalar[uuid.UUID](t, e, b.ws, "SELECT person_id FROM product_users WHERE id = $1", plB.user); got != pB.ID {
		t.Errorf("B's product user is person %s", got)
	}
	if got := e.members(t, b.ws, listB.ID); len(got) != 1 || *got[memberB].person != pB.ID {
		t.Errorf("B's list changed: %v", got)
	}
}
