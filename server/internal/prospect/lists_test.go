package prospect_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/prospect"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// Creating and changing a list (docs/SPEC.md R-3.11.1): the creator owns it; its name is unique in
// its line whatever its case (another line may use it); a member works only in their lines' lists;
// updates check the version, record what changed and clear the owner with the nil id; an archived
// list changes no more until unarchived; a list of an archived line is not changed.
func TestCreateAndUpdateList(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)

	l := mustRun[prospect.ProspectList](t, e, c.member, "prospect_list.create", prospect.CreateListInput{
		BusinessLineID: c.line, Name: "  Zurich CFOs ", Description: "Finance leads\nin Zurich", Channel: command.ChannelEmail,
	})
	if l.Name != "Zurich CFOs" || l.OwnerID == nil || *l.OwnerID != c.member.ID || l.Version != 1 || l.Channel != command.ChannelEmail ||
		l.CreatedBy.Kind != command.ActorUser || *l.CreatedBy.ID != c.member.ID || l.BusinessLineID != c.line {
		t.Errorf("created %+v", l)
	}
	_, err := e.run(c.owner, "prospect_list.create", prospect.CreateListInput{BusinessLineID: c.line, Name: "zurich cfos", Channel: command.ChannelPhone})
	wantError(t, err, prospect.ErrNameTaken)
	e.newList(t, c.owner, c.other, "Zurich CFOs", command.ChannelPhone) // another line's
	_, err = e.run(c.member, "prospect_list.create", prospect.CreateListInput{BusinessLineID: c.other, Name: "Mine", Channel: command.ChannelEmail})
	wantError(t, err, command.ErrLineForbidden)
	_, err = e.run(c.owner, "prospect_list.create", prospect.CreateListInput{BusinessLineID: c.line, Name: "Owned", Channel: command.ChannelSMS, OwnerID: ref(uuid.Must(uuid.NewV7()))})
	wantError(t, err, contact.ErrOwnerNotMember)
	for name, in := range map[string]prospect.CreateListInput{
		"a blank name":       {BusinessLineID: c.line, Name: "  ", Channel: command.ChannelEmail},
		"a long name":        {BusinessLineID: c.line, Name: strings.Repeat("n", 101), Channel: command.ChannelEmail},
		"a name of 2 lines":  {BusinessLineID: c.line, Name: "a\nb", Channel: command.ChannelEmail},
		"a long description": {BusinessLineID: c.line, Name: "D", Description: strings.Repeat("d", 2001), Channel: command.ChannelEmail},
		"no channel":         {BusinessLineID: c.line, Name: "C"},
		"a fax channel":      {BusinessLineID: c.line, Name: "C", Channel: "fax"},
	} {
		if _, cerr := e.run(c.owner, "prospect_list.create", in); !errors.Is(cerr, invalid) {
			t.Errorf("%s: %v, want invalid_input", name, cerr)
		}
	}

	up := mustRun[prospect.UpdatedProspectList](t, e, c.member, "prospect_list.update", prospect.UpdateListInput{
		ListID: l.ID, Name: ref("Zurich finance"), Channel: ref(command.ChannelLinkedIn), OwnerID: &uuid.Nil,
	}, 1)
	if up.Name != "Zurich finance" || up.Channel != command.ChannelLinkedIn || up.OwnerID != nil || up.Version != 2 || len(up.Changes) != 3 {
		t.Errorf("updated %+v", up)
	}
	_, err = e.run(c.member, "prospect_list.update", prospect.UpdateListInput{ListID: l.ID, Description: ref("x")}, 1)
	wantError(t, err, command.ErrConflict)
	same := mustRun[prospect.UpdatedProspectList](t, e, c.member, "prospect_list.update", prospect.UpdateListInput{ListID: l.ID, Name: ref("Zurich finance")}, 2)
	if same.Version != 2 || len(same.Changes) != 0 {
		t.Errorf("an update that changes nothing: %+v", same)
	}
	other := e.newList(t, c.owner, c.other, "Hidden", command.ChannelEmail)
	_, err = e.run(c.member, "prospect_list.update", prospect.UpdateListInput{ListID: other.ID, Name: ref("Mine")})
	wantError(t, err, prospect.ErrListNotFound)
	_, err = e.run(c.member, "prospect_list.archive", prospect.ProspectListTarget{ListID: other.ID})
	wantError(t, err, prospect.ErrListNotFound)
	_, err = e.run(c.owner, "prospect_list.update", prospect.UpdateListInput{ListID: uuid.Must(uuid.NewV7()), Name: ref("None")})
	wantError(t, err, prospect.ErrListNotFound)

	// Renaming to a name the line has, whatever its case, is refused (and writes no event).
	e.newList(t, c.owner, c.line, "Basel CFOs", command.ChannelEmail)
	_, err = e.run(c.member, "prospect_list.update", prospect.UpdateListInput{ListID: l.ID, Name: ref("basel cfos")}, 2)
	wantError(t, err, prospect.ErrNameTaken)

	bea := e.newPerson(t, c.owner, "Bea")
	updated := l
	updated.Channel = up.Channel
	member := e.add(t, c.member, &updated, bea).Added[0]
	arch := mustRun[prospect.UpdatedProspectList](t, e, c.member, "prospect_list.archive", prospect.ProspectListTarget{ListID: l.ID}, 2)
	if arch.ArchivedAt == nil || len(arch.Changes) != 1 || arch.Changes[0].Field != "archivedAt" {
		t.Errorf("archived %+v", arch)
	}
	if again := mustRun[prospect.UpdatedProspectList](t, e, c.member, "prospect_list.archive", prospect.ProspectListTarget{ListID: l.ID}); len(again.Changes) != 0 {
		t.Errorf("archiving an archived list changed %v", again.Changes)
	}
	_, err = e.run(c.member, "prospect_list.update", prospect.UpdateListInput{ListID: l.ID, Name: ref("Again")})
	wantError(t, err, prospect.ErrListArchived)
	anna := e.newPerson(t, c.owner, "Anna")
	_, err = e.run(c.member, "prospect_list.add_members", prospect.AddMembersInput{ListID: l.ID, BusinessLineID: c.line, Channel: command.ChannelLinkedIn, PersonIDs: []uuid.UUID{anna}})
	wantError(t, err, prospect.ErrListArchived)
	members := prospect.ProspectListMemberIDsInput{ListID: l.ID, MemberIDs: []uuid.UUID{member.ID}}
	_, err = e.run(c.member, "prospect_list.remove_members", members)
	wantError(t, err, prospect.ErrListArchived)
	_, err = e.run(c.member, "prospect_list.set_member_status", prospect.SetMemberStatusInput{ProspectListMemberIDsInput: members, Status: prospect.StatusReplied})
	wantError(t, err, prospect.ErrListArchived)
	var status string
	e.query(t, c.ws, "SELECT status FROM prospect_list_members WHERE id = $1", []any{member.ID}, &status)
	if status != string(prospect.StatusToContact) || e.eventCount(t, c.ws, "prospect_list.remove_members")+e.eventCount(t, c.ws, "prospect_list.set_member_status") != 0 {
		t.Errorf("an archived list's member changed: status %s", status)
	}
	back := mustRun[prospect.UpdatedProspectList](t, e, c.member, "prospect_list.unarchive", prospect.ProspectListTarget{ListID: l.ID})
	if back.ArchivedAt != nil || len(back.Changes) != 1 {
		t.Errorf("unarchived %+v", back)
	}

	mustRun[workspace.UpdatedBusinessLine](t, e, c.owner, "business_line.archive", workspace.BusinessLineInput{BusinessLineID: c.other})
	_, err = e.run(c.owner, "prospect_list.update", prospect.UpdateListInput{ListID: other.ID, Name: ref("Archived line")})
	wantError(t, err, pipeline.ErrBusinessLineArchived)
	_, err = e.run(c.owner, "prospect_list.create", prospect.CreateListInput{BusinessLineID: c.other, Name: "New", Channel: command.ChannelEmail})
	wantError(t, err, pipeline.ErrBusinessLineArchived)

	if n := e.eventCount(t, c.ws, "prospect_list.update"); n != 2 {
		t.Errorf("%d update events, want 2 (a refused one writes none)", n)
	}
}

// Members (docs/SPEC.md R-3.11.2, R-3.11.3): add_members adds people and organisations to be
// contacted, leaving those on the list already; it names the list's line and channel, and refuses
// another line, another channel, an unknown or deleted person or organisation; remove_members and
// set_member_status name members of the list; excluded needs a reason and only excluded has one; a
// status set again is left as it is. Each event names the list and the people and organisations.
func TestMembers(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	l := e.newList(t, c.member, c.line, "Prospects", command.ChannelEmail)
	anna, bert := e.newPerson(t, c.owner, "Anna"), e.newPerson(t, c.owner, "Bert")
	acme := e.newOrganisation(t, c.owner, "Acme")

	res, err := e.run(c.member, "prospect_list.add_members", prospect.AddMembersInput{
		ListID: l.ID, BusinessLineID: c.line, Channel: command.ChannelEmail, PersonIDs: []uuid.UUID{anna}, OrganisationIDs: []uuid.UUID{acme},
	})
	if err != nil {
		t.Fatal(err)
	}
	added, _ := res.Output.(prospect.AddedProspectListMembers)
	if len(added.Added) != 2 || added.AlreadyMembers != 0 {
		t.Fatalf("added %+v", added)
	}
	for _, m := range added.Added {
		if m.Status != prospect.StatusToContact || m.ListID != l.ID || m.AddedBy.Kind != command.ActorUser || m.Version != 1 {
			t.Errorf("member %+v", m)
		}
	}
	if !hasEntities(res.Entities, "prospect_list", "person", "organisation") {
		t.Errorf("entities %+v", res.Entities)
	}
	again := e.add(t, c.member, &l, anna, bert)
	if len(again.Added) != 1 || *again.Added[0].PersonID != bert || again.AlreadyMembers != 1 {
		t.Errorf("adding again %+v", again)
	}

	other := e.newList(t, c.owner, c.other, "Other line", command.ChannelEmail)
	for name, c2 := range map[string]struct {
		in   prospect.AddMembersInput
		want *command.Error
	}{
		"another line":            {prospect.AddMembersInput{ListID: l.ID, BusinessLineID: c.other, Channel: command.ChannelEmail, PersonIDs: []uuid.UUID{anna}}, prospect.ErrOtherLine},
		"another channel":         {prospect.AddMembersInput{ListID: l.ID, BusinessLineID: c.line, Channel: command.ChannelPhone, PersonIDs: []uuid.UUID{anna}}, prospect.ErrChannelChanged},
		"an unknown person":       {prospect.AddMembersInput{ListID: l.ID, BusinessLineID: c.line, Channel: command.ChannelEmail, PersonIDs: []uuid.UUID{uuid.Must(uuid.NewV7())}}, contact.ErrPersonNotFound},
		"an unknown organisation": {prospect.AddMembersInput{ListID: l.ID, BusinessLineID: c.line, Channel: command.ChannelEmail, OrganisationIDs: []uuid.UUID{uuid.Must(uuid.NewV7())}}, contact.ErrOrganisationNotFound},
		"no one":                  {prospect.AddMembersInput{ListID: l.ID, BusinessLineID: c.line, Channel: command.ChannelEmail}, invalid},
		"one twice":               {prospect.AddMembersInput{ListID: l.ID, BusinessLineID: c.line, Channel: command.ChannelEmail, PersonIDs: []uuid.UUID{anna, anna}}, invalid},
		"the nil id":              {prospect.AddMembersInput{ListID: l.ID, BusinessLineID: c.line, Channel: command.ChannelEmail, PersonIDs: []uuid.UUID{uuid.Nil}}, invalid},
		"501 at once":             {prospect.AddMembersInput{ListID: l.ID, BusinessLineID: c.line, Channel: command.ChannelEmail, PersonIDs: newIDs(501)}, invalid},
		"a fax":                   {prospect.AddMembersInput{ListID: l.ID, BusinessLineID: c.line, Channel: "fax", PersonIDs: []uuid.UUID{anna}}, invalid},
		"a blank override":        {prospect.AddMembersInput{ListID: l.ID, BusinessLineID: c.line, Channel: command.ChannelEmail, PersonIDs: []uuid.UUID{anna}, Override: &command.OutreachOverride{Reason: " "}}, command.Invalid("outreach_override_reason_required", "")},
	} {
		if _, aerr := e.run(c.owner, "prospect_list.add_members", c2.in); !errors.Is(aerr, c2.want) { // the owner sees every line
			t.Errorf("%s: %v, want %s", name, aerr, c2.want.Code)
		}
	}
	_, err = e.run(c.member, "prospect_list.add_members", prospect.AddMembersInput{ListID: other.ID, BusinessLineID: c.line, Channel: command.ChannelEmail, PersonIDs: []uuid.UUID{anna}})
	wantError(t, err, prospect.ErrListNotFound) // a hidden list, named with a line the member sees
	gone := e.newPerson(t, c.owner, "Gone")
	mustRun[contact.UpdatedPerson](t, e, c.owner, "person.delete", contact.PersonInput{PersonID: gone})
	_, err = e.run(c.member, "prospect_list.add_members", prospect.AddMembersInput{ListID: l.ID, BusinessLineID: c.line, Channel: command.ChannelEmail, PersonIDs: []uuid.UUID{gone}})
	wantError(t, err, contact.ErrPersonDeleted)

	// An override is recorded in the event's arguments.
	carl := e.newPerson(t, c.owner, "Carl")
	reason := "Met at the fair; asked for our brochure"
	mustRun[prospect.AddedProspectListMembers](t, e, c.member, "prospect_list.add_members", prospect.AddMembersInput{
		ListID: l.ID, BusinessLineID: c.line, Channel: command.ChannelEmail, PersonIDs: []uuid.UUID{carl}, Override: &command.OutreachOverride{Reason: reason},
	})
	var args []byte
	e.query(t, c.ws, "SELECT arguments FROM events WHERE command = 'prospect_list.add_members' ORDER BY occurred_at DESC, id DESC LIMIT 1", nil, &args)
	if !strings.Contains(string(args), reason) {
		t.Errorf("event arguments %s: want the override's reason", args)
	}

	_, members, err := e.reader.Members(context.Background(), c.member, l.ID, "", nil, 100)
	if err != nil || len(members) != 4 {
		t.Fatalf("members %v %v", members, err)
	}
	byName := map[string]prospect.ProspectListMember{}
	for _, m := range members {
		byName[m.Name] = m
	}
	ids := func(names ...string) []uuid.UUID {
		var out []uuid.UUID
		for _, n := range names {
			out = append(out, byName[n].ID)
		}
		return out
	}

	_, err = e.run(c.member, "prospect_list.set_member_status", prospect.SetMemberStatusInput{ProspectListMemberIDsInput: prospect.ProspectListMemberIDsInput{ListID: l.ID, MemberIDs: ids("Anna")}, Status: prospect.StatusExcluded})
	wantError(t, err, prospect.ErrReasonRequired)
	_, err = e.run(c.member, "prospect_list.set_member_status", prospect.SetMemberStatusInput{ProspectListMemberIDsInput: prospect.ProspectListMemberIDsInput{ListID: l.ID, MemberIDs: ids("Anna")}, Status: prospect.StatusReplied, ExcludedReason: "no"})
	wantError(t, err, prospect.ErrReasonUnwanted)
	_, err = e.run(c.member, "prospect_list.set_member_status", prospect.SetMemberStatusInput{ProspectListMemberIDsInput: prospect.ProspectListMemberIDsInput{ListID: l.ID, MemberIDs: ids("Anna")}, Status: "bounced"})
	wantError(t, err, invalid)
	_, err = e.run(c.member, "prospect_list.set_member_status", prospect.SetMemberStatusInput{ProspectListMemberIDsInput: prospect.ProspectListMemberIDsInput{ListID: l.ID, MemberIDs: []uuid.UUID{uuid.Must(uuid.NewV7())}}, Status: prospect.StatusReplied})
	wantError(t, err, prospect.ErrMemberNotFound)

	ex := mustRun[prospect.ProspectListMemberStatusChanged](t, e, c.member, "prospect_list.set_member_status", prospect.SetMemberStatusInput{
		ProspectListMemberIDsInput: prospect.ProspectListMemberIDsInput{ListID: l.ID, MemberIDs: ids("Anna", "Acme")}, Status: prospect.StatusExcluded, ExcludedReason: " Works for a competitor ",
	})
	if len(ex.Changed) != 2 || ex.Unchanged != 0 || ex.Changed[0].ExcludedReason != "Works for a competitor" || ex.Changed[0].Version != 2 {
		t.Errorf("excluded %+v", ex)
	}
	same := mustRun[prospect.ProspectListMemberStatusChanged](t, e, c.member, "prospect_list.set_member_status", prospect.SetMemberStatusInput{
		ProspectListMemberIDsInput: prospect.ProspectListMemberIDsInput{ListID: l.ID, MemberIDs: ids("Anna", "Bert")}, Status: prospect.StatusExcluded, ExcludedReason: "Works for a competitor",
	})
	if len(same.Changed) != 1 || same.Unchanged != 1 || *same.Changed[0].PersonID != bert {
		t.Errorf("excluded again %+v", same)
	}
	replied := mustRun[prospect.ProspectListMemberStatusChanged](t, e, c.member, "prospect_list.set_member_status", prospect.SetMemberStatusInput{
		ProspectListMemberIDsInput: prospect.ProspectListMemberIDsInput{ListID: l.ID, MemberIDs: ids("Anna")}, Status: prospect.StatusReplied,
	})
	if len(replied.Changed) != 1 || replied.Changed[0].ExcludedReason != "" || replied.Changed[0].Status != prospect.StatusReplied {
		t.Errorf("replied %+v", replied)
	}

	removed := mustRun[prospect.RemovedProspectListMembers](t, e, c.member, "prospect_list.remove_members", prospect.ProspectListMemberIDsInput{ListID: l.ID, MemberIDs: ids("Bert")})
	if len(removed.Removed) != 1 || *removed.Removed[0].PersonID != bert {
		t.Errorf("removed %+v", removed)
	}
	_, err = e.run(c.member, "prospect_list.remove_members", prospect.ProspectListMemberIDsInput{ListID: l.ID, MemberIDs: ids("Bert")})
	wantError(t, err, prospect.ErrMemberNotFound)
	_, err = e.run(c.member, "prospect_list.remove_members", prospect.ProspectListMemberIDsInput{ListID: l.ID, MemberIDs: append(ids("Anna"), ids("Anna")...)})
	wantError(t, err, invalid)
	_, err = e.run(c.member, "prospect_list.remove_members", prospect.ProspectListMemberIDsInput{ListID: l.ID})
	wantError(t, err, invalid)
	if n := e.eventCount(t, c.ws, "prospect_list.remove_members"); n != 1 {
		t.Errorf("%d removal events, want 1", n)
	}
}

func newIDs(n int) []uuid.UUID {
	out := make([]uuid.UUID, n)
	for i := range out {
		out[i] = uuid.Must(uuid.NewV7())
	}
	return out
}

func hasEntities(refs []command.EntityRef, types ...string) bool {
	for _, typ := range types {
		if !slices.ContainsFunc(refs, func(r command.EntityRef) bool { return r.Type == typ }) {
			return false
		}
	}
	return true
}

// The queries (docs/SPEC.md R-3.11.5): the lists of the reader's lines by name with their members
// counted by status, archived ones only when asked; a list's members in the order they were added,
// with their names, a status at a time and a page at a time; a hidden list is not found.
func TestListQueries(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	ctx := context.Background()
	b := e.newList(t, c.owner, c.line, "B list", command.ChannelEmail)
	a := e.newList(t, c.owner, c.line, "a list", command.ChannelPhone)
	hidden := e.newList(t, c.owner, c.other, "Hidden", command.ChannelSMS)
	people := make([]uuid.UUID, 5)
	for i := range people {
		people[i] = e.newPerson(t, c.owner, "P"+string(rune('0'+i)))
	}
	added := e.add(t, c.owner, &b, people...)
	mustRun[prospect.ProspectListMemberStatusChanged](t, e, c.owner, "prospect_list.set_member_status", prospect.SetMemberStatusInput{
		ProspectListMemberIDsInput: prospect.ProspectListMemberIDsInput{ListID: b.ID, MemberIDs: []uuid.UUID{added.Added[0].ID, added.Added[1].ID}}, Status: prospect.StatusContacted,
	})
	mustRun[prospect.UpdatedProspectList](t, e, c.owner, "prospect_list.archive", prospect.ProspectListTarget{ListID: a.ID})

	names := func(ls []prospect.ListWithCounts) []string {
		var out []string
		for _, l := range ls {
			out = append(out, l.Name)
		}
		return out
	}
	for name, q := range map[string]struct {
		actor *command.Actor
		f     prospect.ListFilter
		want  []string
	}{
		"the owner":              {c.owner, prospect.ListFilter{}, []string{"B list", "Hidden"}},
		"the owner, archived":    {c.owner, prospect.ListFilter{Archived: true}, []string{"a list", "B list", "Hidden"}},
		"the owner, one line":    {c.owner, prospect.ListFilter{BusinessLine: c.other}, []string{"Hidden"}},
		"the member":             {c.member, prospect.ListFilter{Archived: true}, []string{"a list", "B list"}},
		"the member, other line": {c.member, prospect.ListFilter{BusinessLine: c.other}, nil},
	} {
		ls, err := e.reader.Lists(ctx, q.actor, q.f)
		if err != nil {
			t.Fatal(err)
		}
		// By line, then name whatever its case: within a line the order is the one wanted.
		if got := names(ls); !sameSet(got, q.want) || !inOrder(got, q.want) {
			t.Errorf("%s: %v, want %v", name, got, q.want)
		}
	}
	ls, err := e.reader.Lists(ctx, c.member, prospect.ListFilter{})
	if err != nil || len(ls) != 1 {
		t.Fatalf("member's lists %v %v", ls, err)
	}
	if got := ls[0].Counts; got != (prospect.ProspectListMemberCounts{ToContact: 3, Contacted: 2, Total: 5}) {
		t.Errorf("counts %+v", got)
	}

	list, page, err := e.reader.Members(ctx, c.member, b.ID, "", nil, 2)
	if err != nil || len(page) != 3 || page[0].Name != "P0" || page[1].Name != "P1" {
		t.Fatalf("first page %+v %v", page, err)
	}
	// The list comes with its members, read together: its line and channel are the members' outreach's.
	if list.ID != b.ID || list.BusinessLineID != c.line || list.Channel != command.ChannelEmail || list.ArchivedAt != nil {
		t.Errorf("the members' list %+v", list)
	}
	next := prospect.MemberCursorOf(&page[1])
	_, rest, err := e.reader.Members(ctx, c.member, b.ID, "", &next, 10)
	if err != nil || len(rest) != 3 || rest[0].Name != "P2" {
		t.Errorf("next page %+v %v", rest, err)
	}
	_, contacted, err := e.reader.Members(ctx, c.member, b.ID, prospect.StatusContacted, nil, 10)
	if err != nil || len(contacted) != 2 {
		t.Errorf("contacted %+v %v", contacted, err)
	}
	if _, _, herr := e.reader.Members(ctx, c.member, hidden.ID, "", nil, 10); !errors.Is(herr, prospect.ErrListNotFound) {
		t.Errorf("a hidden list's members: %v", herr)
	}
	if _, _, uerr := e.reader.Members(ctx, c.owner, uuid.Must(uuid.NewV7()), "", nil, 10); !errors.Is(uerr, prospect.ErrListNotFound) {
		t.Errorf("an unknown list's members: %v", uerr)
	}
	// An archived list is still answered, with its members.
	if archived, none, aerr := e.reader.Members(ctx, c.member, a.ID, "", nil, 10); aerr != nil || archived.ID != a.ID || archived.ArchivedAt == nil || len(none) != 0 {
		t.Errorf("an archived list: %+v, %+v, %v", archived, none, aerr)
	}
	mustRun[contact.UpdatedPerson](t, e, c.owner, "person.delete", contact.PersonInput{PersonID: people[0]})
	_, page, err = e.reader.Members(ctx, c.member, b.ID, "", nil, 1)
	if err != nil || !page[0].Deleted || page[1].Deleted {
		t.Errorf("a deleted person's member %+v %v", page, err)
	}
}

// inOrder reports whether got keeps the order of want among the names of one line ("a list" and "B
// list" are of one line).
func inOrder(got, want []string) bool {
	return slices.Index(got, "a list") <= slices.Index(got, "B list") || !slices.Contains(want, "a list")
}

func sameSet(a, b []string) bool {
	x, y := slices.Clone(a), slices.Clone(b)
	slices.Sort(x)
	slices.Sort(y)
	return slices.Equal(x, y)
}

// The outreach hook (docs/SPEC.md §3.14): prospect_list.add_members and touch.log are outreach commands
// registered in a registry, which refuses an outreach command without it; add_members' targets are each person and
// organisation added, on the channel, for the line, all complete.
func TestOutreachCommandsAreScoped(t *testing.T) {
	names := map[string]bool{}
	for _, c := range prospect.Commands() {
		names[c.Info().Name] = true
	}
	// Drafting outreach is an outreach command too (docs/SPEC.md §3.14), of package outreach, whose
	// tests check every name of command.OutreachCommands is one of the two packages' commands.
	for _, name := range []string{"touch.log", "prospect_list.add_members"} {
		if !names[name] || !slices.Contains(command.OutreachCommands, name) {
			t.Errorf("outreach command %s is not one of the package's commands, or not in command.OutreachCommands", name)
		}
	}
	if _, err := command.NewRegistry(prospect.Commands()...); err != nil {
		t.Fatalf("registry: %v", err)
	}
	rapid.Check(t, func(rt *rapid.T) {
		line := uuid.Must(uuid.NewV7())
		channel := rapid.SampledFrom(command.Channels).Draw(rt, "channel")
		people := newIDs(rapid.IntRange(0, 5).Draw(rt, "people"))
		orgs := newIDs(rapid.IntRange(0, 5).Draw(rt, "orgs"))
		in := prospect.AddMembersInput{ListID: uuid.Must(uuid.NewV7()), BusinessLineID: line, Channel: channel, PersonIDs: people, OrganisationIDs: orgs}
		targets := in.OutreachTargets()
		if len(targets) != len(people)+len(orgs) {
			rt.Fatalf("%d targets for %d people and %d organisations", len(targets), len(people), len(orgs))
		}
		for i, tg := range targets {
			if tg.BusinessLine != line || tg.Channel != channel || (tg.Person == nil) == (tg.Organisation == nil) {
				rt.Fatalf("target %d: %+v", i, tg)
			}
			if i < len(people) && *tg.Person != people[i] || i >= len(people) && *tg.Organisation != orgs[i-len(people)] {
				rt.Fatalf("target %d names %+v", i, tg)
			}
		}
	})
}

// Property (docs/SPEC.md R-2.6): a member restricted to some lines never sees, counts or changes a list
// of another line: the list query leaves it out, its members are not found, and every command naming
// it answers prospect_list_not_found (or, naming its line, business_line_forbidden).
func TestLineScopeProperty(t *testing.T) {
	e := newEnv(t)
	rapid.Check(t, func(rt *rapid.T) {
		c := e.newCast(rt)
		lines := []uuid.UUID{c.line, c.other, e.newLine(rt, c.owner, "Line "+uuid.NewString())}
		visible := rapid.SliceOfNDistinct(rapid.IntRange(0, 2), 1, 2, rapid.ID).Draw(rt, "visible")
		var see []uuid.UUID
		for _, i := range visible {
			see = append(see, lines[i])
		}
		m := e.newMember(rt, c.ws, command.RoleMember, see...)
		anna := e.newPerson(rt, c.owner, "Anna")
		var made []prospect.ProspectList
		memberOf := map[uuid.UUID]uuid.UUID{}
		for i := range rapid.IntRange(1, 5).Draw(rt, "lists") {
			line := lines[rapid.IntRange(0, 2).Draw(rt, "line")]
			l := e.newList(rt, c.owner, line, "L"+string(rune('a'+i)), rapid.SampledFrom(command.Channels).Draw(rt, "channel"))
			added := e.add(rt, c.owner, &l, anna)
			memberOf[l.ID] = added.Added[0].ID
			made = append(made, l)
		}
		ctx := context.Background()
		listed, err := e.reader.Lists(ctx, m, prospect.ListFilter{Archived: true})
		if err != nil {
			rt.Fatal(err)
		}
		for _, l := range made {
			sees := slices.Contains(see, l.BusinessLineID)
			shown := slices.ContainsFunc(listed, func(x prospect.ListWithCounts) bool { return x.ID == l.ID })
			if sees != shown {
				rt.Fatalf("list of line %s: shown %v, sees the line %v", l.BusinessLineID, shown, sees)
			}
			_, _, merr := e.reader.Members(ctx, m, l.ID, "", nil, 10)
			_, uerr := e.run(m, "prospect_list.update", prospect.UpdateListInput{ListID: l.ID, Description: ref("x")})
			_, aerr := e.run(m, "prospect_list.add_members", prospect.AddMembersInput{ListID: l.ID, BusinessLineID: l.BusinessLineID, Channel: l.Channel, PersonIDs: []uuid.UUID{anna}})
			members := prospect.ProspectListMemberIDsInput{ListID: l.ID, MemberIDs: []uuid.UUID{memberOf[l.ID]}}
			_, sterr := e.run(m, "prospect_list.set_member_status", prospect.SetMemberStatusInput{ProspectListMemberIDsInput: members, Status: prospect.StatusReplied})
			_, rerr := e.run(m, "prospect_list.remove_members", members)
			_, serr := e.run(m, "prospect_list.archive", prospect.ProspectListTarget{ListID: l.ID})
			if sees {
				if merr != nil || uerr != nil || serr != nil || aerr != nil || sterr != nil || rerr != nil {
					rt.Fatalf("a list of a line seen: %v %v %v %v %v %v", merr, uerr, serr, aerr, sterr, rerr)
				}
				continue
			}
			if !errors.Is(merr, prospect.ErrListNotFound) || !errors.Is(uerr, prospect.ErrListNotFound) || !errors.Is(serr, prospect.ErrListNotFound) ||
				!errors.Is(sterr, prospect.ErrListNotFound) || !errors.Is(rerr, prospect.ErrListNotFound) || !errors.Is(aerr, command.ErrLineForbidden) {
				rt.Fatalf("a hidden list: %v %v %v %v %v %v", merr, uerr, serr, aerr, sterr, rerr)
			}
		}
	})
}

// The event of add_members keeps the list in its line, so a reader who may not see the line never
// sees it (docs/SPEC.md §3.12, "Event lines").
func TestEventLines(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	l := e.newList(t, c.owner, c.line, "Lines", command.ChannelEmail)
	e.add(t, c.owner, &l, e.newPerson(t, c.owner, "Anna"))
	var lines []byte
	e.query(t, c.ws, `SELECT coalesce(json_agg(el.business_line_id), '[]') FROM event_lines el JOIN events ev ON ev.id = el.event_id
		WHERE ev.command = 'prospect_list.add_members'`, nil, &lines)
	var got []uuid.UUID
	if err := json.Unmarshal(lines, &got); err != nil || !slices.Equal(got, []uuid.UUID{c.line}) {
		t.Errorf("event lines %s %v", lines, err)
	}
}
