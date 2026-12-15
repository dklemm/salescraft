package activity_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/activity"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// R-3.7.5: note.create writes Markdown about a deal (taking its line), a person or an organisation, by
// its author; a blank note, one over 100,000 characters, with a control character other than tabs and
// line breaks, or about nothing is refused; so is one about a deleted record.
func TestCreateNote(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	d := e.newDeal(t, c.owner, &c.p, "Partnership")
	anna := e.newPerson(t, c.owner)
	body := "# Call notes\n\n- budget **approved**\n\tnext: demo"
	n := mustRun[activity.Note](t, e, c.member, "note.create", activity.CreateNoteInput{Body: body, Links: activity.Links{DealID: &d.ID, PersonID: &anna.ID}})
	if n.Body != body || n.Pinned || *n.DealID != d.ID || *n.PersonID != anna.ID || n.BusinessLineID == nil || *n.BusinessLineID != c.line {
		t.Errorf("note %+v", n)
	}
	if n.Author.Kind != command.ActorUser || *n.Author.ID != c.member.ID || n.EditedAt != nil {
		t.Errorf("author %+v, edited %v", n.Author, n.EditedAt)
	}
	pinned := mustRun[activity.Note](t, e, c.owner, "note.create", activity.CreateNoteInput{Body: "Key account", Pinned: true, Links: activity.Links{PersonID: &anna.ID}})
	if !pinned.Pinned || pinned.BusinessLineID != nil {
		t.Errorf("pinned note %+v", pinned)
	}
	for name, in := range map[string]activity.CreateNoteInput{
		"blank":        {Body: " \n\t ", Links: activity.Links{PersonID: &anna.ID}},
		"too long":     {Body: strings.Repeat("ä", activity.MaxNote+1), Links: activity.Links{PersonID: &anna.ID}},
		"control":      {Body: "bell\a", Links: activity.Links{PersonID: &anna.ID}},
		"about none":   {Body: "x"},
		"nil ids only": {Body: "x", Links: activity.Links{PersonID: &uuid.Nil}},
	} {
		_, err := e.run(c.owner, "note.create", in)
		if err == nil {
			t.Errorf("%s: accepted", name)
			continue
		}
		wantError(t, err, invalid)
	}
	if long := mustRun[activity.Note](t, e, c.owner, "note.create", activity.CreateNoteInput{Body: strings.Repeat("ä", activity.MaxNote), Links: activity.Links{PersonID: &anna.ID}}); len([]rune(long.Body)) != activity.MaxNote {
		t.Errorf("a note of %d characters", len([]rune(long.Body)))
	}
	e.must(t, c.owner, "deal.delete", deal.Target{DealID: d.ID})
	_, err := e.run(c.owner, "note.create", activity.CreateNoteInput{Body: "x", Links: activity.Links{DealID: &d.ID}})
	wantError(t, err, deal.ErrDealDeleted)
	acme := mustRun[contact.OrganisationCreated](t, e, c.owner, "organisation.create", contact.CreateOrganisationInput{Name: "Acme"}).Organisation
	e.must(t, c.owner, "organisation.delete", contact.OrganisationInput{OrganisationID: acme.ID})
	_, err = e.run(c.owner, "note.create", activity.CreateNoteInput{Body: "x", Links: activity.Links{OrganisationID: &acme.ID}})
	wantError(t, err, contact.ErrOrganisationDeleted)
}

// R-3.7.5: only a note's author changes its text (If-Match), which marks it edited; anyone who sees it
// pins it; its author, an owner or an admin deletes and restores it; a deleted note is not changed.
func TestChangeNote(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	colleague := e.newMember(t, c.ws, command.RoleMember)
	admin := e.newMember(t, c.ws, command.RoleAdmin)
	anna := e.newPerson(t, c.owner)
	n := mustRun[activity.Note](t, e, c.member, "note.create", activity.CreateNoteInput{Body: "First", Links: activity.Links{PersonID: &anna.ID}})

	u := mustRun[activity.UpdatedNote](t, e, c.member, "note.update", activity.UpdateNoteInput{NoteID: n.ID, Body: "First, edited"}, n.Version)
	if u.Body != "First, edited" || u.EditedAt == nil || len(u.Changes) != 1 || u.Changes[0].Field != "body" {
		t.Errorf("updated %+v", u)
	}
	_, err := e.run(c.member, "note.update", activity.UpdateNoteInput{NoteID: n.ID, Body: "Stale"}, n.Version)
	wantError(t, err, command.ErrConflict)
	for _, who := range []*command.Actor{colleague, admin, c.owner} {
		_, err = e.run(who, "note.update", activity.UpdateNoteInput{NoteID: n.ID, Body: "Not mine"})
		wantError(t, err, activity.ErrNotAuthor)
	}

	p := mustRun[activity.UpdatedNote](t, e, colleague, "note.pin", activity.PinNoteInput{NoteID: n.ID, Pinned: true})
	if !p.Pinned || len(p.Changes) != 1 {
		t.Errorf("pinned %+v", p)
	}
	if again := mustRun[activity.UpdatedNote](t, e, colleague, "note.pin", activity.PinNoteInput{NoteID: n.ID, Pinned: true}); len(again.Changes) != 0 {
		t.Errorf("pinning again changed %v", again.Changes)
	}

	_, err = e.run(colleague, "note.delete", activity.NoteTarget{NoteID: n.ID})
	wantError(t, err, activity.ErrNotAuthor)
	del := mustRun[activity.UpdatedNote](t, e, admin, "note.delete", activity.NoteTarget{NoteID: n.ID})
	if del.DeletedAt == nil || len(del.Changes) != 1 {
		t.Errorf("deleted %+v", del)
	}
	for name, in := range map[string]any{
		"note.update": activity.UpdateNoteInput{NoteID: n.ID, Body: "x"},
		"note.pin":    activity.PinNoteInput{NoteID: n.ID},
	} {
		_, err = e.run(c.member, name, in)
		wantError(t, err, activity.ErrNoteDeleted)
	}
	if res := mustRun[activity.UpdatedNote](t, e, c.member, "note.restore", activity.NoteTarget{NoteID: n.ID}); res.DeletedAt != nil {
		t.Errorf("restored %+v", res)
	}
	_, err = e.run(c.member, "note.update", activity.UpdateNoteInput{NoteID: uuid.Must(uuid.NewV7()), Body: "x"})
	wantError(t, err, activity.ErrNoteNotFound)
}

// R-3.7.7: a note about a deal belongs to the deal's line: a member who may not see the line gets
// note_not_found from every command, their own author rights notwithstanding. Notes of an archived
// line are not changed, even by their author.
func TestNoteLineScope(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	hiddenLine, hiddenP := e.newLine(t, c.owner, "Hidden")
	hidden := e.newDeal(t, c.owner, &hiddenP, "Secret")
	n := mustRun[activity.Note](t, e, c.owner, "note.create", activity.CreateNoteInput{Body: "Secret", Links: activity.Links{DealID: &hidden.ID}})
	for name, in := range map[string]any{
		"note.update":  activity.UpdateNoteInput{NoteID: n.ID, Body: "x"},
		"note.pin":     activity.PinNoteInput{NoteID: n.ID, Pinned: true},
		"note.delete":  activity.NoteTarget{NoteID: n.ID},
		"note.restore": activity.NoteTarget{NoteID: n.ID},
	} {
		_, err := e.run(c.member, name, in)
		wantError(t, err, activity.ErrNoteNotFound)
	}
	_, err := e.run(c.member, "note.create", activity.CreateNoteInput{Body: "x", Links: activity.Links{DealID: &hidden.ID}})
	wantError(t, err, deal.ErrDealNotFound)

	e.must(t, c.owner, "business_line.archive", workspace.BusinessLineInput{BusinessLineID: hiddenLine})
	for name, in := range map[string]any{
		"note.update":  activity.UpdateNoteInput{NoteID: n.ID, Body: "x"},
		"note.pin":     activity.PinNoteInput{NoteID: n.ID, Pinned: true},
		"note.delete":  activity.NoteTarget{NoteID: n.ID},
		"note.restore": activity.NoteTarget{NoteID: n.ID},
	} {
		_, err = e.run(c.owner, name, in)
		wantError(t, err, pipeline.ErrBusinessLineArchived)
	}
}
