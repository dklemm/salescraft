package contact

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/customfield"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// PersonOrganisation is an organisation a person works for.
type PersonOrganisation struct {
	OrganisationID uuid.UUID `json:"organisationId"`
	Name           string    `json:"name" doc:"The organisation's name"`
	JobTitle       string    `json:"jobTitle,omitempty" doc:"The person's job title there"`
	Primary        bool      `json:"primary" doc:"true: the person's main organisation"`
}

// Person is a person as the API shows them.
type Person struct {
	ID            uuid.UUID            `json:"id"`
	Name          string               `json:"name"`
	Title         string               `json:"title,omitempty"`
	Country       string               `json:"country,omitempty" doc:"ISO 3166-1 alpha-2 code; absent when not known"`
	Emails        []string             `json:"emails" nullable:"false" doc:"Lower-cased; the first is the main one"`
	Phones        []Phone              `json:"phones" nullable:"false"`
	Organisations []PersonOrganisation `json:"organisations" nullable:"false" doc:"The organisations (not deleted) the person works for, the main one first"`
	OwnerID       *uuid.UUID           `json:"ownerId,omitempty" doc:"The member who owns the person (a user id); absent: nobody"`
	Custom        Custom               `json:"custom" nullable:"false" doc:"The custom field values by key"`
	Relationships []Relationship       `json:"relationships" nullable:"false" doc:"The person's relationships with the business lines you may see"`
	Version       int64                `json:"version"`
	CreatedAt     time.Time            `json:"createdAt"`
	CreatedBy     Attribution          `json:"createdBy"`
	DeletedAt     *time.Time           `json:"deletedAt,omitempty" doc:"When the person was deleted; absent while they are not"`
	MergedInto    *uuid.UUID           `json:"mergedInto,omitempty" doc:"The person this one was merged into"`
}

// personFields are the fields of a person a create or update writes, normalised.
type personFields struct {
	name, title, country string
	emails               []string
	phones               []Phone
}

// checkPersonText refuses a name, title or country that breaks its rules.
func checkPersonText(name, title, country *string) error {
	if name != nil {
		if err := command.CheckName("the name", *name, MaxName); err != nil {
			return fmt.Errorf("check the name: %w", err)
		}
	}
	if title != nil {
		if err := checkText("the title", *title, MaxText); err != nil {
			return err
		}
	}
	if country != nil {
		if _, err := NormaliseCountry(*country); err != nil {
			return command.Invalid(command.CodeInvalidInput, "country is "+err.Error())
		}
	}
	return nil
}

// checkText refuses a text longer than maxLen characters once trimmed, or holding a control character.
func checkText(what, s string, maxLen int) error {
	s = strings.TrimSpace(s)
	if len([]rune(s)) > maxLen {
		return command.Invalid(command.CodeInvalidInput, fmt.Sprintf("%s is longer than %d characters", what, maxLen))
	}
	if command.HasControl(s) {
		return command.Invalid(command.CodeInvalidInput, what+" holds a control character")
	}
	return nil
}

// normaliseLists normalises a write's addresses and phones; nil stays nil (not given).
func normaliseLists(emails []string, phones []Phone) ([]string, []Phone, error) {
	if len(emails) > MaxEmails || len(phones) > MaxPhones {
		return nil, nil, command.Invalid(command.CodeInvalidInput, fmt.Sprintf("a person has at most %d emails and %d phones", MaxEmails, MaxPhones))
	}
	var err error
	if emails != nil {
		if emails, err = normaliseEmails(emails); err != nil {
			return nil, nil, command.Invalid(command.CodeInvalidInput, err.Error())
		}
	}
	if phones != nil {
		if phones, err = normalisePhones(phones); err != nil {
			return nil, nil, command.Invalid(command.CodeInvalidInput, err.Error())
		}
	}
	return emails, phones, nil
}

// CreatePersonInput is the input of person.create.
type CreatePersonInput struct {
	Name           string     `json:"name" minLength:"1" maxLength:"200" doc:"Surrounding spaces are dropped"`
	Title          string     `json:"title,omitempty" maxLength:"200"`
	Emails         []string   `json:"emails,omitempty" maxItems:"20" doc:"Email addresses, the main one first; stored lower-cased, repeats dropped. One the workspace already has gives that person back instead of a new one"`
	Phones         []Phone    `json:"phones,omitempty" maxItems:"20"`
	Country        string     `json:"country,omitempty" maxLength:"2" doc:"ISO 3166-1 alpha-2 code, in any case"`
	OwnerID        *uuid.UUID `json:"ownerId,omitempty" doc:"A member of the workspace (a user id); absent: you, if you are one"`
	OrganisationID *uuid.UUID `json:"organisationId,omitempty" doc:"An organisation the person works for, linked as their main one"`
	Custom         Custom     `json:"custom,omitempty" doc:"Custom field values by key (the person fields; every required one)"`
}

// VersionOf is NoVersion: a new person has no version to check.
func (CreatePersonInput) VersionOf() string { return command.NoVersion }

func (in CreatePersonInput) fields() (personFields, error) { //nolint:gocritic // hugeParam: the input is passed by value throughout
	if err := checkPersonText(&in.Name, &in.Title, &in.Country); err != nil {
		return personFields{}, err
	}
	emails, phones, err := normaliseLists(in.Emails, in.Phones)
	if err != nil {
		return personFields{}, err
	}
	country, _ := NormaliseCountry(in.Country) // checked above
	return personFields{
		name: strings.TrimSpace(in.Name), title: strings.TrimSpace(in.Title), country: country,
		emails: command.NonNil(emails), phones: nonNilPhones(phones),
	}, nil
}

// Validate refuses a blank name and addresses, phones or a country that are not ones.
func (in CreatePersonInput) Validate() error { //nolint:gocritic // hugeParam: the command layer finds this method on the input value
	_, err := in.fields()
	return err
}

// PersonCreated is the answer of person.create.
type PersonCreated struct {
	Person
	Created bool `json:"created" doc:"false: a person with one of these email addresses existed; this is them, unchanged"`
}

// CreatePerson adds a person, or gives back the one that has one of the addresses (docs/SPEC.md
// R-3.3.2).
var CreatePerson = command.Define(command.Info{
	Name: "person.create", Permission: command.PermData,
	Summary:     "Create a person",
	Description: "Creates a person, optionally linked to their organisation. A person who already has one of the email addresses is answered instead, unchanged, with created false; one who is deleted is 409 person_deleted.",
}, createPerson)

func createPerson(ctx context.Context, tx command.Tx, actor *command.Actor, in CreatePersonInput) (PersonCreated, []command.EntityRef, error) { //nolint:gocritic // hugeParam: command.Handler takes the input by value
	return newPerson(ctx, tx, actor, &in, customfield.ModeCreate)
}

// newPerson is person.create with the custom values checked in mode: ModeCreate requires every required
// field, ModeUpdate only checks the values given (a machine source, which cannot fill them).
func newPerson(ctx context.Context, tx command.Tx, actor *command.Actor, in *CreatePersonInput, mode customfield.Mode) (PersonCreated, []command.EntityRef, error) {
	f, err := in.fields()
	if err != nil {
		return PersonCreated{}, nil, err
	}
	// The dedupe comes first: a person who has one of the addresses is answered whatever the owner,
	// custom values and organisation say, since none of them is applied to them (R-3.3.2, assumed
	// 2026-12-14).
	err = lockKeys(ctx, tx, actor, "email", f.emails)
	if err != nil {
		return PersonCreated{}, nil, err
	}
	holder, err := emailHolder(ctx, tx, actor, f.emails, uuid.Nil)
	if err != nil {
		return PersonCreated{}, nil, err
	}
	if holder != nil {
		if holder.DeletedAt != nil {
			return PersonCreated{}, nil, ErrPersonDeleted.WithDetail("the person " + holder.ID.String() + " has this email address and is deleted; restore them")
		}
		p, lerr := loadPerson(ctx, tx.Q, actor, holder)
		if lerr != nil {
			return PersonCreated{}, nil, lerr
		}
		return PersonCreated{Person: p}, []command.EntityRef{{Type: "person", ID: p.ID}}, nil
	}
	owner, err := OwnerOf(ctx, tx, actor, in.OwnerID, nil, true)
	if err != nil {
		return PersonCreated{}, nil, err
	}
	vals, err := CustomValues(ctx, tx, actor, customfield.EntityPerson, nil, in.Custom, mode)
	if err != nil {
		return PersonCreated{}, nil, err
	}
	if in.OrganisationID != nil {
		err = shareOrganisation(ctx, tx, actor, *in.OrganisationID)
		if err != nil {
			return PersonCreated{}, nil, err
		}
	}
	custom, _, err := MergeCustom(Custom{}, vals)
	if err != nil {
		return PersonCreated{}, nil, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return PersonCreated{}, nil, fmt.Errorf("person id: %w", err)
	}
	kind, by := Creator(actor)
	r, err := tx.Q.CreatePerson(ctx, db.CreatePersonParams{
		WorkspaceID: actor.Workspace, ID: id, Name: f.name, Title: f.title, Country: f.country, Custom: custom,
		OwnerID: owner, CreatedByKind: kind, CreatedByID: by,
	})
	if store.ForeignKeyViolation(err, "") {
		return PersonCreated{}, nil, ErrOwnerNotMember // the owner left the workspace meanwhile
	}
	if err != nil {
		return PersonCreated{}, nil, fmt.Errorf("create the person: %w", err)
	}
	err = writeEmails(ctx, tx, actor, id, f.emails)
	if err != nil {
		return PersonCreated{}, nil, err
	}
	err = writePhones(ctx, tx, actor, id, f.phones)
	if err != nil {
		return PersonCreated{}, nil, err
	}
	refs := []command.EntityRef{{Type: "person", ID: id}}
	if in.OrganisationID != nil {
		_, err = tx.Q.UpsertPersonOrganisation(ctx, db.UpsertPersonOrganisationParams{
			WorkspaceID: actor.Workspace, PersonID: id, OrganisationID: *in.OrganisationID, IsPrimary: true,
		})
		if err != nil {
			return PersonCreated{}, nil, fmt.Errorf("link the organisation: %w", err)
		}
		refs = append(refs, command.EntityRef{Type: "organisation", ID: *in.OrganisationID})
	}
	p, err := loadPerson(ctx, tx.Q, actor, &r)
	if err != nil {
		return PersonCreated{}, nil, err
	}
	return PersonCreated{Person: p, Created: true}, refs, nil
}

// UpdatePersonInput is the input of person.update: the fields given change.
type UpdatePersonInput struct {
	PersonID uuid.UUID  `json:"personId"`
	Name     *string    `json:"name,omitempty" minLength:"1" maxLength:"200" doc:"Surrounding spaces are dropped"`
	Title    *string    `json:"title,omitempty" maxLength:"200" doc:"\"\" clears it"`
	Emails   []string   `json:"emails,omitempty" maxItems:"20" doc:"Every address, the main one first ([] removes them all); an address another person has is 409 person_email_taken"`
	Phones   []Phone    `json:"phones,omitempty" maxItems:"20" doc:"Every phone number, in order ([] removes them all)"`
	Country  *string    `json:"country,omitempty" maxLength:"2" doc:"ISO 3166-1 alpha-2 code, in any case; \"\" clears it"`
	OwnerID  *uuid.UUID `json:"ownerId,omitempty" doc:"A member of the workspace (a user id); the nil id 00000000-0000-0000-0000-000000000000 removes the owner"`
	Custom   Custom     `json:"custom,omitempty" doc:"The custom values that change, by key; null clears one"`
}

// Validate refuses a blank name and addresses, phones or a country that are not ones.
func (in UpdatePersonInput) Validate() error { //nolint:gocritic // hugeParam: the command layer finds this method on the input value
	if err := checkPersonText(in.Name, in.Title, in.Country); err != nil {
		return err
	}
	_, _, err := normaliseLists(in.Emails, in.Phones)
	return err
}

// UpdatedPerson is the answer of the commands that change a person: the person and what changed.
type UpdatedPerson struct {
	Person
	Changes []command.Change `json:"changes" nullable:"false"`
}

// UpdatePerson changes a person's fields (If-Match: the person's version).
var UpdatePerson = command.Define(command.Info{
	Name: "person.update", Permission: command.PermData,
	Summary: "Change a person's name, title, emails, phones, country, owner or custom values",
}, updatePerson)

func updatePerson(ctx context.Context, tx command.Tx, actor *command.Actor, in UpdatePersonInput) (UpdatedPerson, []command.EntityRef, error) { //nolint:gocritic // hugeParam: command.Handler takes the input by value
	emails, phones, err := normaliseLists(in.Emails, in.Phones)
	if err != nil {
		return UpdatedPerson{}, nil, err
	}
	p, err := lockPerson(ctx, tx, actor, in.PersonID)
	if err != nil {
		return UpdatedPerson{}, nil, err
	}
	if p.DeletedAt != nil {
		return UpdatedPerson{}, nil, ErrPersonDeleted
	}
	p, changes, err := changePerson(ctx, tx, actor, p, &in, emails, phones, false)
	if err != nil {
		return UpdatedPerson{}, nil, err
	}
	return updatedPerson(ctx, tx, actor, &p, changes)
}

// changePerson applies person.update's input to p, locked by the caller and not deleted, with emails
// and phones normalised: the row is written when a field changed, and touched (a new version) when
// only the lists changed or touch says something else of the person did. It answers the person as
// stored and the changes.
func changePerson(ctx context.Context, tx command.Tx, actor *command.Actor, p db.Person, in *UpdatePersonInput, emails []string, phones []Phone, touch bool) (db.Person, []command.Change, error) { //nolint:gocritic // hugeParam: the locked row, answered changed
	var err error
	next := db.UpdatePersonParams{
		WorkspaceID: actor.Workspace, ID: p.ID, Name: p.Name, Title: p.Title, Country: p.Country, OwnerID: p.OwnerID, Custom: p.Custom,
	}
	changes := []command.Change{}
	if in.Name != nil {
		next.Name = strings.TrimSpace(*in.Name)
		changes = command.AddChange(changes, "name", p.Name, next.Name)
	}
	if in.Title != nil {
		next.Title = strings.TrimSpace(*in.Title)
		changes = command.AddChange(changes, "title", p.Title, next.Title)
	}
	if in.Country != nil {
		next.Country, _ = NormaliseCountry(*in.Country) // checked by Validate
		changes = command.AddChange(changes, "country", p.Country, next.Country)
	}
	if in.OwnerID != nil {
		if next.OwnerID, err = OwnerOf(ctx, tx, actor, in.OwnerID, nil, false); err != nil {
			return db.Person{}, nil, err
		}
		changes = ownerChange(changes, p.OwnerID, next.OwnerID)
	}
	if next.Custom, changes, err = UpdateCustom(ctx, tx, actor, customfield.EntityPerson, nil, p.ID, p.Custom, in.Custom, changes); err != nil {
		return db.Person{}, nil, err
	}
	fieldsChanged := len(changes) > 0
	if changes, err = replaceEmails(ctx, tx, actor, p.ID, emails, changes); err != nil {
		return db.Person{}, nil, err
	}
	if changes, err = replacePhones(ctx, tx, actor, p.ID, phones, changes); err != nil {
		return db.Person{}, nil, err
	}
	switch {
	case fieldsChanged:
		p, err = tx.Q.UpdatePerson(ctx, next)
	case len(changes) > 0 || touch:
		p, err = tx.Q.TouchPerson(ctx, db.TouchPersonParams{WorkspaceID: actor.Workspace, ID: p.ID})
	}
	if store.ForeignKeyViolation(err, "") {
		return db.Person{}, nil, ErrOwnerNotMember // the owner left the workspace meanwhile
	}
	if err != nil {
		return db.Person{}, nil, fmt.Errorf("update the person: %w", err)
	}
	return p, changes, nil
}

// UpdateCustom applies a write's custom values to a record's, appending their changes.
func UpdateCustom(ctx context.Context, tx command.Tx, actor *command.Actor, entity customfield.EntityType, line *uuid.UUID,
	id uuid.UUID, stored []byte, raw Custom, changes []command.Change,
) ([]byte, []command.Change, error) {
	if len(raw) == 0 {
		return stored, changes, nil
	}
	vals, err := CustomValues(ctx, tx, actor, entity, line, raw, customfield.ModeUpdate)
	if err != nil {
		return nil, nil, err
	}
	old, err := decodeCustom(string(entity), id, stored)
	if err != nil {
		return nil, nil, err
	}
	merged, custom, err := MergeCustom(old, vals)
	if err != nil {
		return nil, nil, err
	}
	if len(custom) == 0 {
		return stored, changes, nil
	}
	return merged, append(changes, custom...), nil
}

// replaceEmails gives the person exactly the addresses (nil: leaves them), appending the change.
func replaceEmails(ctx context.Context, tx command.Tx, actor *command.Actor, person uuid.UUID, emails []string, changes []command.Change) ([]command.Change, error) {
	if emails == nil {
		return changes, nil
	}
	rows, err := tx.Q.ListPersonEmails(ctx, db.ListPersonEmailsParams{WorkspaceID: actor.Workspace, PersonIds: []uuid.UUID{person}})
	if err != nil {
		return nil, fmt.Errorf("read the emails: %w", err)
	}
	old := make([]string, len(rows))
	for i := range rows {
		old[i] = rows[i].Email
	}
	if slices.Equal(old, emails) {
		return changes, nil
	}
	err = lockKeys(ctx, tx, actor, "email", emails)
	if err != nil {
		return nil, err
	}
	holder, err := emailHolder(ctx, tx, actor, emails, person)
	if err != nil {
		return nil, err
	}
	if holder != nil {
		return nil, ErrPersonEmailTaken.WithDetail("the person " + holder.ID.String() + " has one of these email addresses; merge the two instead")
	}
	if err = tx.Q.DeletePersonEmails(ctx, db.DeletePersonEmailsParams{WorkspaceID: actor.Workspace, PersonID: person}); err != nil {
		return nil, fmt.Errorf("remove the emails: %w", err)
	}
	err = writeEmails(ctx, tx, actor, person, emails)
	if err != nil {
		return nil, err
	}
	return listChange(changes, "emails", old, emails), nil
}

// replacePhones gives the person exactly the phones (nil: leaves them), appending the change.
func replacePhones(ctx context.Context, tx command.Tx, actor *command.Actor, person uuid.UUID, phones []Phone, changes []command.Change) ([]command.Change, error) {
	if phones == nil {
		return changes, nil
	}
	rows, err := tx.Q.ListPersonPhones(ctx, db.ListPersonPhonesParams{WorkspaceID: actor.Workspace, PersonIds: []uuid.UUID{person}})
	if err != nil {
		return nil, fmt.Errorf("read the phones: %w", err)
	}
	old := make([]Phone, len(rows))
	for i := range rows {
		old[i] = Phone{Label: rows[i].Label, Number: rows[i].Number}
	}
	if slices.Equal(old, phones) {
		return changes, nil
	}
	if err = tx.Q.DeletePersonPhones(ctx, db.DeletePersonPhonesParams{WorkspaceID: actor.Workspace, PersonID: person}); err != nil {
		return nil, fmt.Errorf("remove the phones: %w", err)
	}
	err = writePhones(ctx, tx, actor, person, phones)
	if err != nil {
		return nil, err
	}
	return listChange(changes, "phones", old, phones), nil
}

// PersonInput names a person: the input of person.delete and person.restore.
type PersonInput struct {
	PersonID uuid.UUID `json:"personId"`
}

// DeletePerson deletes a person softly: they leave the lists, their page says so, and they can be
// restored; their relationships, deals and history stay. Deleting a deleted person changes nothing.
var DeletePerson = command.Define(command.Info{
	Name: "person.delete", Permission: command.PermData,
	Summary: "Delete a person (they can be restored)",
}, func(ctx context.Context, tx command.Tx, actor *command.Actor, in PersonInput) (UpdatedPerson, []command.EntityRef, error) {
	return setPersonDeleted(ctx, tx, actor, in.PersonID, true)
})

// RestorePerson restores a deleted person. Restoring one who is not deleted changes nothing.
var RestorePerson = command.Define(command.Info{
	Name: "person.restore", Permission: command.PermData,
	Summary: "Restore a deleted person",
}, func(ctx context.Context, tx command.Tx, actor *command.Actor, in PersonInput) (UpdatedPerson, []command.EntityRef, error) {
	return setPersonDeleted(ctx, tx, actor, in.PersonID, false)
})

func setPersonDeleted(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID, deleted bool) (UpdatedPerson, []command.EntityRef, error) {
	p, err := lockPerson(ctx, tx, actor, id)
	if err != nil {
		return UpdatedPerson{}, nil, err
	}
	if (p.DeletedAt != nil) == deleted {
		return updatedPerson(ctx, tx, actor, &p, []command.Change{})
	}
	if p.MergedInto != nil {
		return UpdatedPerson{}, nil, ErrPersonMerged.WithDetail("the person was merged into " + p.MergedInto.String() + "; they cannot be restored")
	}
	before := p.DeletedAt
	if p, err = tx.Q.SetPersonDeleted(ctx, db.SetPersonDeletedParams{WorkspaceID: actor.Workspace, ID: id, Deleted: deleted}); err != nil {
		return UpdatedPerson{}, nil, fmt.Errorf("delete or restore the person: %w", err)
	}
	return updatedPerson(ctx, tx, actor, &p, DeletedChange(before, p.DeletedAt))
}

// LinkOrganisationInput is the input of person.link_organisation.
type LinkOrganisationInput struct {
	PersonID       uuid.UUID `json:"personId"`
	OrganisationID uuid.UUID `json:"organisationId"`
	JobTitle       *string   `json:"jobTitle,omitempty" maxLength:"200" doc:"The person's job title there; absent: unchanged (none for a new link)"`
	Primary        *bool     `json:"primary,omitempty" doc:"true: their main organisation (another stops being it); absent: unchanged, and the first link is the main one"`
}

// VersionOf names the person: linking changes the person's version.
func (LinkOrganisationInput) VersionOf() string { return "person" }

// Validate refuses a job title that is too long.
func (in LinkOrganisationInput) Validate() error {
	if in.JobTitle != nil {
		return checkText("the job title", *in.JobTitle, MaxText)
	}
	return nil
}

// LinkOrganisation links a person to an organisation they work for, or changes the link's job title
// or whether it is their main one (If-Match: the person's version).
var LinkOrganisation = command.Define(command.Info{
	Name: "person.link_organisation", Permission: command.PermData,
	Summary: "Link a person to an organisation they work for, or change the link",
}, linkOrganisation)

func linkOrganisation(ctx context.Context, tx command.Tx, actor *command.Actor, in LinkOrganisationInput) (UpdatedPerson, []command.EntityRef, error) {
	p, err := lockPerson(ctx, tx, actor, in.PersonID)
	if err != nil {
		return UpdatedPerson{}, nil, err
	}
	if p.DeletedAt != nil {
		return UpdatedPerson{}, nil, ErrPersonDeleted
	}
	err = shareOrganisation(ctx, tx, actor, in.OrganisationID)
	if err != nil {
		return UpdatedPerson{}, nil, err
	}
	before, err := personOrganisations(ctx, tx, actor, p.ID)
	if err != nil {
		return UpdatedPerson{}, nil, err
	}
	if err := writeLink(ctx, tx, actor, &in); err != nil {
		return UpdatedPerson{}, nil, err
	}
	return organisationsChanged(ctx, tx, actor, &p, before, in.OrganisationID)
}

// writeLink links in's person, locked by the caller, to in's organisation, share-locked by the caller,
// or changes the link, as person.link_organisation does.
func writeLink(ctx context.Context, tx command.Tx, actor *command.Actor, in *LinkOrganisationInput) error {
	link := db.UpsertPersonOrganisationParams{WorkspaceID: actor.Workspace, PersonID: in.PersonID, OrganisationID: in.OrganisationID}
	existing, err := tx.Q.GetPersonOrganisation(ctx, db.GetPersonOrganisationParams{WorkspaceID: actor.Workspace, PersonID: in.PersonID, OrganisationID: in.OrganisationID})
	switch {
	case err == nil:
		link.JobTitle, link.IsPrimary = existing.JobTitle, existing.IsPrimary
	case errors.Is(err, pgx.ErrNoRows):
		n, cerr := tx.Q.CountPersonOrganisations(ctx, db.CountPersonOrganisationsParams{WorkspaceID: actor.Workspace, PersonID: in.PersonID})
		if cerr != nil {
			return fmt.Errorf("count the links: %w", cerr)
		}
		link.IsPrimary = n == 0
	default:
		return fmt.Errorf("read the link: %w", err)
	}
	if in.JobTitle != nil {
		link.JobTitle = strings.TrimSpace(*in.JobTitle)
	}
	if in.Primary != nil {
		link.IsPrimary = *in.Primary
	}
	if link.IsPrimary {
		err = tx.Q.ClearPrimaryOrganisation(ctx, db.ClearPrimaryOrganisationParams{WorkspaceID: actor.Workspace, PersonID: in.PersonID, OrganisationID: in.OrganisationID})
		if err != nil {
			return fmt.Errorf("clear the main organisation: %w", err)
		}
	}
	if _, err = tx.Q.UpsertPersonOrganisation(ctx, link); err != nil {
		return fmt.Errorf("link the organisation: %w", err)
	}
	return nil
}

// UnlinkOrganisationInput is the input of person.unlink_organisation.
type UnlinkOrganisationInput struct {
	PersonID       uuid.UUID `json:"personId"`
	OrganisationID uuid.UUID `json:"organisationId"`
}

// VersionOf names the person: unlinking changes the person's version.
func (UnlinkOrganisationInput) VersionOf() string { return "person" }

// UnlinkOrganisation removes the link between a person and an organisation (If-Match: the person's
// version); a person not linked to it is left as they are.
var UnlinkOrganisation = command.Define(command.Info{
	Name: "person.unlink_organisation", Permission: command.PermData,
	Summary: "Unlink a person from an organisation",
}, unlinkOrganisation)

func unlinkOrganisation(ctx context.Context, tx command.Tx, actor *command.Actor, in UnlinkOrganisationInput) (UpdatedPerson, []command.EntityRef, error) {
	p, err := lockPerson(ctx, tx, actor, in.PersonID)
	if err != nil {
		return UpdatedPerson{}, nil, err
	}
	if p.DeletedAt != nil {
		return UpdatedPerson{}, nil, ErrPersonDeleted
	}
	if _, err = tx.Q.GetOrganisation(ctx, db.GetOrganisationParams{WorkspaceID: actor.Workspace, ID: in.OrganisationID}); errors.Is(err, pgx.ErrNoRows) {
		return UpdatedPerson{}, nil, ErrOrganisationNotFound
	} else if err != nil {
		return UpdatedPerson{}, nil, fmt.Errorf("read the organisation: %w", err)
	}
	before, err := personOrganisations(ctx, tx, actor, p.ID)
	if err != nil {
		return UpdatedPerson{}, nil, err
	}
	_, err = tx.Q.DeletePersonOrganisation(ctx, db.DeletePersonOrganisationParams{WorkspaceID: actor.Workspace, PersonID: p.ID, OrganisationID: in.OrganisationID})
	if err != nil {
		return UpdatedPerson{}, nil, fmt.Errorf("unlink the organisation: %w", err)
	}
	return organisationsChanged(ctx, tx, actor, &p, before, in.OrganisationID)
}

// organisationsChanged answers a link or unlink: when the person's organisations changed, a new
// version of the person and the change.
func organisationsChanged(ctx context.Context, tx command.Tx, actor *command.Actor, p *db.Person, before []PersonOrganisation, org uuid.UUID) (UpdatedPerson, []command.EntityRef, error) {
	after, err := personOrganisations(ctx, tx, actor, p.ID)
	if err != nil {
		return UpdatedPerson{}, nil, err
	}
	changes := listChange([]command.Change{}, "organisations", before, after)
	if len(changes) > 0 {
		t, terr := tx.Q.TouchPerson(ctx, db.TouchPersonParams{WorkspaceID: actor.Workspace, ID: p.ID})
		if terr != nil {
			return UpdatedPerson{}, nil, fmt.Errorf("touch the person: %w", terr)
		}
		p = &t
	}
	out, refs, err := updatedPerson(ctx, tx, actor, p, changes)
	return out, append(refs, command.EntityRef{Type: "organisation", ID: org}), err
}

// personOrganisations are the organisations a person works for, as the API shows them.
func personOrganisations(ctx context.Context, tx command.Tx, actor *command.Actor, person uuid.UUID) ([]PersonOrganisation, error) {
	rows, err := tx.Q.ListPersonOrganisations(ctx, db.ListPersonOrganisationsParams{WorkspaceID: actor.Workspace, PersonIds: []uuid.UUID{person}})
	if err != nil {
		return nil, fmt.Errorf("read the person's organisations: %w", err)
	}
	out := make([]PersonOrganisation, len(rows))
	for i := range rows {
		out[i] = PersonOrganisation{OrganisationID: rows[i].OrganisationID, Name: rows[i].Name, JobTitle: rows[i].JobTitle, Primary: rows[i].IsPrimary}
	}
	return out, nil
}

// updatedPerson is a changed person as the command answers it, with the event's reference.
func updatedPerson(ctx context.Context, tx command.Tx, actor *command.Actor, p *db.Person, changes []command.Change) (UpdatedPerson, []command.EntityRef, error) {
	out, err := loadPerson(ctx, tx.Q, actor, p)
	if err != nil {
		return UpdatedPerson{}, nil, err
	}
	return UpdatedPerson{Person: out, Changes: changes}, []command.EntityRef{{Type: "person", ID: p.ID}}, nil
}

// lockPerson locks a person for a command that changes them, at the version the caller read.
func lockPerson(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID) (db.Person, error) {
	p, err := tx.Q.LockPerson(ctx, db.LockPersonParams{WorkspaceID: actor.Workspace, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Person{}, ErrPersonNotFound
	}
	if err != nil {
		return db.Person{}, fmt.Errorf("lock the person: %w", err)
	}
	if err = tx.CheckExpectedVersion(p.Version); err != nil {
		return db.Person{}, fmt.Errorf("person %s: %w", id, err)
	}
	return p, nil
}

// sharePerson share-locks a person who is not deleted, for a command that links a record to them.
func sharePerson(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID) error {
	p, err := tx.Q.SharePerson(ctx, db.SharePersonParams{WorkspaceID: actor.Workspace, ID: id})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return ErrPersonNotFound
	case err != nil:
		return fmt.Errorf("read the person: %w", err)
	case p.DeletedAt != nil:
		return ErrPersonDeleted
	}
	return nil
}

// lockKeys takes the dedupe lock of each value (kind email or domain), in sorted order.
func lockKeys(ctx context.Context, tx command.Tx, actor *command.Actor, kind string, values []string) error {
	keys := slices.Sorted(slices.Values(values))
	for _, v := range keys {
		if err := tx.Q.LockContactKey(ctx, db.LockContactKeyParams{WorkspaceID: actor.Workspace, Key: kind + ":" + v}); err != nil {
			return fmt.Errorf("lock the %s: %w", kind, err)
		}
	}
	return nil
}

// emailHolder is the person other than except who holds one of the addresses (the holder of the first
// address held, in the order given), deleted or not; nil when none does.
func emailHolder(ctx context.Context, tx command.Tx, actor *command.Actor, emails []string, except uuid.UUID) (*db.Person, error) {
	if len(emails) == 0 {
		return nil, nil //nolint:nilnil // no address, no holder
	}
	rows, err := tx.Q.FindPeopleByEmails(ctx, db.FindPeopleByEmailsParams{WorkspaceID: actor.Workspace, Emails: emails})
	if err != nil {
		return nil, fmt.Errorf("look up the emails: %w", err)
	}
	for _, e := range emails {
		for i := range rows {
			if rows[i].Email != e || rows[i].ID == except {
				continue
			}
			p, err := tx.Q.GetPerson(ctx, db.GetPersonParams{WorkspaceID: actor.Workspace, ID: rows[i].ID})
			if err != nil {
				return nil, fmt.Errorf("read the person with the email: %w", err)
			}
			return &p, nil
		}
	}
	return nil, nil //nolint:nilnil // nobody holds them
}

func writeEmails(ctx context.Context, tx command.Tx, actor *command.Actor, person uuid.UUID, emails []string) error {
	if len(emails) == 0 {
		return nil
	}
	err := tx.Q.InsertPersonEmails(ctx, db.InsertPersonEmailsParams{WorkspaceID: actor.Workspace, PersonID: person, Emails: emails})
	if err != nil {
		return fmt.Errorf("write the emails: %w", err)
	}
	return nil
}

func writePhones(ctx context.Context, tx command.Tx, actor *command.Actor, person uuid.UUID, phones []Phone) error {
	if len(phones) == 0 {
		return nil
	}
	labels, numbers := make([]string, len(phones)), make([]string, len(phones))
	for i, p := range phones {
		labels[i], numbers[i] = p.Label, p.Number
	}
	err := tx.Q.InsertPersonPhones(ctx, db.InsertPersonPhonesParams{WorkspaceID: actor.Workspace, PersonID: person, Labels: labels, Numbers: numbers})
	if err != nil {
		return fmt.Errorf("write the phones: %w", err)
	}
	return nil
}

func nonNilPhones(p []Phone) []Phone {
	if p == nil {
		return []Phone{}
	}
	return p
}
