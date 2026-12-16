package contact

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// MergePeopleInput is the input of person.merge.
type MergePeopleInput struct {
	SurvivorID    uuid.UUID `json:"survivorId" doc:"The person who stays"`
	MergedID      uuid.UUID `json:"mergedId" doc:"The person merged into the survivor: deleted afterwards, with mergedInto naming the survivor"`
	MergedVersion *int64    `json:"mergedVersion,omitempty" minimum:"1" doc:"The merged person's version you read; 409 version_conflict when they changed since"`
	Fields        []string  `json:"fields,omitempty" maxItems:"100" pattern:"^(name|title|country|ownerId|custom[.][a-z][a-z0-9_]{0,62})$" doc:"The fields whose value is taken from the merged person: name, title, country, ownerId or custom.<key>. The others keep the survivor's value, or take the merged person's where the survivor has none"`
}

// VersionOf names the survivor: If-Match carries their version (mergedVersion the merged person's).
func (MergePeopleInput) VersionOf() string { return "surviving person" }

// Validate refuses a merge of a person with themselves and fields a merge does not take.
func (in MergePeopleInput) Validate() error {
	return checkMergeInput(in.SurvivorID, in.MergedID, in.Fields, personMergeFields)
}

// PersonMoved is what a person merge gave the survivor.
type PersonMoved struct {
	Emails        []string    `json:"emails" nullable:"false" doc:"The merged person's email addresses, now the survivor's (after theirs)"`
	Phones        []Phone     `json:"phones" nullable:"false" doc:"The merged person's phone numbers the survivor did not have, now theirs (after theirs)"`
	Organisations []uuid.UUID `json:"organisations" nullable:"false" doc:"The organisations the merged person was linked to and the survivor was not, now linked to the survivor"`
	CombinedLeads []uuid.UUID `json:"combinedLeads" nullable:"false" doc:"The merged person's leads in use of a product the survivor had a lead in use of too: their signals, activities and notes now the survivor's lead's, deleted and the survivor's; never also in leads"`
	MergeMoved
}

// MergedPeople is the answer of person.merge: the survivor as they are now, what changed on them, the
// merged person and what moved.
type MergedPeople struct {
	UpdatedPerson
	MergedID uuid.UUID   `json:"mergedId" doc:"The person merged away (deleted, mergedInto naming the survivor)"`
	Moved    PersonMoved `json:"moved"`
}

// EventResult is the answer without the survivor's relationships (the event records no business line).
//
//nolint:gocritic // hugeParam: a value receiver, so the output value the layer holds implements EventResult.
func (o MergedPeople) EventResult() any {
	o.Person = o.withoutLines()
	return o
}

// MergePeople merges one person into another (docs/SPEC.md R-3.3.8).
var MergePeople = command.Define(command.Info{
	Name: "person.merge", Permission: command.PermData,
	Summary: "Merge one person into another",
	Description: "Moves everything of the merged person (emails, phones, product users and signals, organisation links, deal places, activities, notes, " +
		"relationships, leads, places on prospect lists, person_ref custom values naming them) to the survivor and deletes the merged person, with mergedInto naming the survivor. " +
		"Where both had a relationship in use with a line, the survivor's stays, with the tags of both, and becomes do_not_contact when either was. " +
		"Where both have a lead in use of a product, the survivor's stays, with the merged one's signals, activities and notes, and the merged one is deleted. " +
		"Where both are on a prospect list, the survivor's place stays, excluded when either was. " +
		"A merge that changes a record of a business line you may not work in is 403 business_line_forbidden.",
}, mergePeople)

func mergePeople(ctx context.Context, tx command.Tx, actor *command.Actor, in MergePeopleInput) (MergedPeople, []command.EntityRef, error) {
	sv, m, err := lockPeoplePair(ctx, tx, actor, in)
	if err != nil {
		return MergedPeople{}, nil, err
	}
	s := subject{person: true, survivor: sv.ID, merge: m.ID}
	moved := PersonMoved{MergeMoved: newMergeMoved(), CombinedLeads: []uuid.UUID{}}
	ownKeys, err := prepareMerge(ctx, tx, actor, s, &moved.MergeMoved)
	if err != nil {
		return MergedPeople{}, nil, err
	}
	before, err := loadPerson(ctx, tx.Q, actor, &sv)
	if err != nil {
		return MergedPeople{}, nil, err
	}
	next, svCustom, mCustom, err := mergedPersonFields(&sv, &m, in.Fields, ownKeys)
	if err != nil {
		return MergedPeople{}, nil, err
	}
	err = movePersonDetails(ctx, tx, actor, s, &moved)
	if err != nil {
		return MergedPeople{}, nil, err
	}
	err = moveRelationships(ctx, tx, actor, s, &moved.MergeMoved)
	if err != nil {
		return MergedPeople{}, nil, err
	}
	folded, err := combineProductLeads(ctx, tx, actor, s)
	if err != nil {
		return MergedPeople{}, nil, err
	}
	moved.CombinedLeads = folded.leads
	err = moveLinked(ctx, tx, actor, s, &moved.MergeMoved, moved.CombinedLeads)
	if err != nil {
		return MergedPeople{}, nil, err
	}
	moved.Activities = unionIDs(moved.Activities, folded.activities)
	moved.Notes = unionIDs(moved.Notes, folded.notes)
	if _, err = tx.Q.MarkPersonMerged(ctx, db.MarkPersonMergedParams{WorkspaceID: actor.Workspace, ID: m.ID, MergedInto: &sv.ID, Custom: mCustom}); err != nil {
		return MergedPeople{}, nil, fmt.Errorf("mark the merged person: %w", err)
	}
	next.Custom = svCustom
	after, err := tx.Q.UpdatePerson(ctx, next)
	if err != nil {
		return MergedPeople{}, nil, fmt.Errorf("update the survivor: %w", err)
	}
	out, err := loadPerson(ctx, tx.Q, actor, &after)
	if err != nil {
		return MergedPeople{}, nil, err
	}
	refs := []command.EntityRef{{Type: "person", ID: sv.ID}, {Type: "person", ID: m.ID}}
	return MergedPeople{
		UpdatedPerson: UpdatedPerson{Person: out, Changes: personMergeChanges(&before, &out)},
		MergedID:      m.ID, Moved: moved,
	}, refs, nil
}

// lockPeoplePair locks the survivor and the merged person (in id order) and refuses a merge of one who
// is not found or deleted, or changed since the caller read them.
func lockPeoplePair(ctx context.Context, tx command.Tx, actor *command.Actor, in MergePeopleInput) (sv, m db.Person, err error) {
	locked := map[uuid.UUID]db.Person{}
	for _, id := range mergeOrder(in.SurvivorID, in.MergedID) {
		p, lerr := tx.Q.LockPerson(ctx, db.LockPersonParams{WorkspaceID: actor.Workspace, ID: id})
		if lerr != nil {
			return db.Person{}, db.Person{}, notFoundOr(lerr, ErrPersonNotFound, "lock the person")
		}
		locked[id] = p
	}
	sv, m = locked[in.SurvivorID], locked[in.MergedID]
	switch {
	case sv.DeletedAt != nil:
		return db.Person{}, db.Person{}, ErrPersonDeleted.WithDetail("the surviving person " + sv.ID.String() + " is deleted; restore them first")
	case m.DeletedAt != nil:
		return db.Person{}, db.Person{}, ErrPersonDeleted.WithDetail("the person to merge " + m.ID.String() + " is deleted")
	}
	if err = tx.CheckExpectedVersion(sv.Version); err != nil {
		return db.Person{}, db.Person{}, fmt.Errorf("person %s: %w", sv.ID, err)
	}
	err = checkMergedVersion(in.MergedVersion, m.Version)
	if err != nil {
		return db.Person{}, db.Person{}, err
	}
	// The addresses that move are claimed as on create, so a create running meanwhile finds them
	// with the survivor.
	err = lockPersonEmails(ctx, tx, actor, m.ID)
	if err != nil {
		return db.Person{}, db.Person{}, err
	}
	return sv, m, nil
}

func lockPersonEmails(ctx context.Context, tx command.Tx, actor *command.Actor, person uuid.UUID) error {
	rows, err := tx.Q.ListPersonEmails(ctx, db.ListPersonEmailsParams{WorkspaceID: actor.Workspace, PersonIds: []uuid.UUID{person}})
	if err != nil {
		return fmt.Errorf("read the emails: %w", err)
	}
	emails := make([]string, len(rows))
	for i := range rows {
		emails[i] = rows[i].Email
	}
	return lockKeys(ctx, tx, actor, "email", emails)
}

// mergedPersonFields are the survivor's fields after the merge, and the survivor's and the merged
// person's custom values (with references to the merged person naming the survivor), as JSON.
func mergedPersonFields(sv, m *db.Person, fields, refKeys []string) (next db.UpdatePersonParams, svCustom, mCustom []byte, err error) {
	next = db.UpdatePersonParams{
		WorkspaceID: sv.WorkspaceID, ID: sv.ID, Name: sv.Name, Title: sv.Title, Country: sv.Country, OwnerID: sv.OwnerID,
	}
	if takes(fields, "name", false, false) {
		next.Name = m.Name
	}
	if takes(fields, "title", sv.Title == "", m.Title == "") {
		next.Title = m.Title
	}
	if takes(fields, "country", sv.Country == "", m.Country == "") {
		next.Country = m.Country
	}
	if takes(fields, "ownerId", sv.OwnerID == nil, m.OwnerID == nil) {
		next.OwnerID = m.OwnerID
	}
	svVals, err := decodeCustom("person", sv.ID, sv.Custom)
	if err != nil {
		return next, nil, nil, err
	}
	mVals, err := decodeCustom("person", m.ID, m.Custom)
	if err != nil {
		return next, nil, nil, err
	}
	combined := rewriteOwnRefs(mergedCustom(svVals, mVals, fields), refKeys, m.ID, sv.ID)
	if svCustom, err = json.Marshal(combined); err != nil {
		return next, nil, nil, fmt.Errorf("encode the survivor's custom values: %w", err)
	}
	if mCustom, err = json.Marshal(rewriteOwnRefs(mVals, refKeys, m.ID, sv.ID)); err != nil {
		return next, nil, nil, fmt.Errorf("encode the merged person's custom values: %w", err)
	}
	return next, svCustom, mCustom, nil
}

// movePersonDetails gives the survivor the merged person's addresses, phones they do not have,
// product signals and users, organisation links and deal places.
func movePersonDetails(ctx context.Context, tx command.Tx, actor *command.Actor, s subject, moved *PersonMoved) error {
	ws := actor.Workspace
	var err error
	if moved.Emails, err = tx.Q.MovePersonEmails(ctx, db.MovePersonEmailsParams{WorkspaceID: ws, FromID: s.merge, ToID: s.survivor}); err != nil {
		return fmt.Errorf("move the emails: %w", err)
	}
	if err = tx.Q.DropRepeatedPhones(ctx, db.DropRepeatedPhonesParams{WorkspaceID: ws, FromID: s.merge, ToID: s.survivor}); err != nil {
		return fmt.Errorf("drop the repeated phones: %w", err)
	}
	phones, err := tx.Q.MovePersonPhones(ctx, db.MovePersonPhonesParams{WorkspaceID: ws, FromID: s.merge, ToID: s.survivor})
	if err != nil {
		return fmt.Errorf("move the phones: %w", err)
	}
	moved.Phones = make([]Phone, len(phones))
	for i := range phones {
		moved.Phones[i] = Phone{Label: phones[i].Label, Number: phones[i].Number}
	}
	// Their product signals follow them, so PQL evaluation finds them by the survivor (assumed
	// 2026-12-15, not confirmed; docs/assumptions/inbound.md#a95).
	if err = tx.Q.MovePersonSignals(ctx, db.MovePersonSignalsParams{WorkspaceID: ws, FromID: s.merge, ToID: s.survivor}); err != nil {
		return fmt.Errorf("move the signals: %w", err)
	}
	// Their product users follow them too, so the product's later events find the survivor.
	if err = tx.Q.MovePersonProductUsers(ctx, db.MovePersonProductUsersParams{WorkspaceID: ws, FromID: s.merge, ToID: s.survivor}); err != nil {
		return fmt.Errorf("move the product users: %w", err)
	}
	if moved.Organisations, err = movePersonLinks(ctx, tx, actor, s); err != nil {
		return err
	}
	if moved.Deals, err = tx.Q.MoveDealPeople(ctx, db.MoveDealPeopleParams{WorkspaceID: ws, FromID: s.merge, ToID: s.survivor}); err != nil {
		return fmt.Errorf("move the deal places: %w", err)
	}
	if len(moved.Deals) > 0 {
		if err = tx.Q.TouchDeals(ctx, db.TouchDealsParams{WorkspaceID: ws, Ids: moved.Deals}); err != nil {
			return fmt.Errorf("version the deals: %w", err)
		}
	}
	moved.Emails, moved.Organisations, moved.Deals = command.NonNil(moved.Emails), command.NonNil(moved.Organisations), command.NonNil(moved.Deals)
	return nil
}

// foldedLeads is what combineProductLeads changed: the merged person's leads folded, and the activities
// and notes linked to them, now linked to the survivor's leads.
type foldedLeads struct {
	leads, activities, notes []uuid.UUID
}

// combineProductLeads folds each lead in use the merged person has of a product the survivor has a lead
// in use of too into the survivor's: its signals, activities, notes and insights name the survivor's lead (both
// are of the product's line; activities and notes assumed 2026-12-16, not confirmed; listed in
// docs/assumptions/inbound.md), and it is to be deleted as it moves (one lead per person and
// product, docs/assumptions/inbound.md#a7). The survivor's lead keeps its status, score and PQL result
// until the product's next event evaluates it again (assumed 2026-12-16, not confirmed;
// docs/assumptions/inbound.md#a145).
func combineProductLeads(ctx context.Context, tx command.Tx, actor *command.Actor, s subject) (foldedLeads, error) {
	pairs, err := tx.Q.RepeatedProductLeads(ctx, db.RepeatedProductLeadsParams{WorkspaceID: actor.Workspace, FromID: s.merge, ToID: s.survivor})
	if err != nil {
		return foldedLeads{}, fmt.Errorf("read the product leads both have: %w", err)
	}
	out := foldedLeads{leads: make([]uuid.UUID, 0, len(pairs))}
	for _, p := range pairs {
		err = tx.Q.MoveLeadSignals(ctx, db.MoveLeadSignalsParams{WorkspaceID: actor.Workspace, FromLeadID: p.MergedLeadID, ToLeadID: p.SurvivorLeadID})
		if err != nil {
			return foldedLeads{}, fmt.Errorf("move the signals of lead %s: %w", p.MergedLeadID, err)
		}
		acts, err := tx.Q.MoveLeadActivities(ctx, db.MoveLeadActivitiesParams{WorkspaceID: actor.Workspace, FromLeadID: p.MergedLeadID, ToLeadID: p.SurvivorLeadID})
		if err != nil {
			return foldedLeads{}, fmt.Errorf("move the activities of lead %s: %w", p.MergedLeadID, err)
		}
		notes, err := tx.Q.MoveLeadNotes(ctx, db.MoveLeadNotesParams{WorkspaceID: actor.Workspace, FromLeadID: p.MergedLeadID, ToLeadID: p.SurvivorLeadID})
		if err != nil {
			return foldedLeads{}, fmt.Errorf("move the notes of lead %s: %w", p.MergedLeadID, err)
		}
		if merr := moveInsights(ctx, tx, actor.Workspace, "lead", p.MergedLeadID, p.SurvivorLeadID); merr != nil {
			return foldedLeads{}, merr
		}
		out.leads = append(out.leads, p.MergedLeadID)
		out.activities = append(out.activities, acts...)
		out.notes = append(out.notes, notes...)
	}
	return out, nil
}

// unionIDs is a with the ids of b it does not have after them, in order.
func unionIDs(a, b []uuid.UUID) []uuid.UUID {
	for _, id := range b {
		if !slices.Contains(a, id) {
			a = append(a, id)
		}
	}
	return a
}

// movePersonLinks gives the survivor the merged person's links to organisations they are not linked to
// (answered); the merged person's main organisation becomes the survivor's main one only while the
// survivor has none, whether its link moved or the survivor had one already (R-3.3.8). A link to a
// deleted organisation, on either side, does not count as a main one (R-3.3.7, assumed).
func movePersonLinks(ctx context.Context, tx command.Tx, actor *command.Actor, s subject) ([]uuid.UUID, error) {
	ws := actor.Workspace
	main, err := tx.Q.MergedMainOrganisation(ctx, db.MergedMainOrganisationParams{WorkspaceID: ws, FromID: s.merge, ToID: s.survivor})
	if err != nil {
		return nil, fmt.Errorf("read the main organisation: %w", err)
	}
	orgs, err := tx.Q.MovePersonLinks(ctx, db.MovePersonLinksParams{WorkspaceID: ws, FromID: s.merge, ToID: s.survivor})
	if err != nil {
		return nil, fmt.Errorf("move the organisation links: %w", err)
	}
	if err = tx.Q.DropPersonLinks(ctx, db.DropPersonLinksParams{WorkspaceID: ws, PersonID: s.merge}); err != nil {
		return nil, fmt.Errorf("drop the organisation links: %w", err)
	}
	for _, org := range main {
		err = tx.Q.ClearPrimaryOrganisation(ctx, db.ClearPrimaryOrganisationParams{WorkspaceID: ws, PersonID: s.survivor, OrganisationID: org})
		if err != nil {
			return nil, fmt.Errorf("clear the main organisation: %w", err)
		}
		err = tx.Q.MakePrimaryLinks(ctx, db.MakePrimaryLinksParams{WorkspaceID: ws, OrganisationID: org, PersonIds: []uuid.UUID{s.survivor}})
		if err != nil {
			return nil, fmt.Errorf("make the main organisation: %w", err)
		}
	}
	return orgs, nil
}

// personMergeChanges are the survivor's changes, as person.update answers them.
func personMergeChanges(before, after *Person) []command.Change {
	changes := command.AddChange([]command.Change{}, "name", before.Name, after.Name)
	changes = command.AddChange(changes, "title", before.Title, after.Title)
	changes = command.AddChange(changes, "country", before.Country, after.Country)
	changes = ownerChange(changes, before.OwnerID, after.OwnerID)
	changes = customChanges(changes, before.Custom, after.Custom)
	changes = listChange(changes, "emails", before.Emails, after.Emails)
	changes = listChange(changes, "phones", before.Phones, after.Phones)
	return listChange(changes, "organisations", before.Organisations, after.Organisations)
}
