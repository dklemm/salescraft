package contact

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/customfield"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// The entry points other features' commands call inside their own transaction (a lead's person and
// organisation, the relationship a conversion needs): the same rules as the commands, one source of
// truth (docs/decisions/2026-12-15-leads-reach-crm-core-through-exported-in-transaction-entry-p.md).
// The calling command writes the one event; these write none.

// EntryOption changes how an entry point applies a command's rules.
type EntryOption func(*entryOptions)

type entryOptions struct{ mode customfield.Mode }

// FromMachine is for a machine source (product ingest, capture.submit), which cannot fill the
// workspace's required custom fields: a person or an organisation it creates is created without them,
// the values it gives still checked; they stay required of people and agents editing the record
// (assumed 2026-12-16, not confirmed; docs/assumptions/inbound.md#a146).
func FromMachine() EntryOption { return func(o *entryOptions) { o.mode = customfield.ModeUpdate } }

func entryMode(opts []EntryOption) customfield.Mode {
	o := entryOptions{mode: customfield.ModeCreate}
	for _, opt := range opts {
		opt(&o)
	}
	return o.mode
}

// MatchOrCreatePerson is person.create inside the caller's transaction: the person who has one of the
// addresses (created false, unchanged), or a new one (R-3.3.2). The input is validated here.
func MatchOrCreatePerson(ctx context.Context, tx command.Tx, actor *command.Actor, in CreatePersonInput, opts ...EntryOption) (PersonCreated, []command.EntityRef, error) { //nolint:gocritic // hugeParam: the command's input, by value as the command takes it
	return newPerson(ctx, tx, actor, &in, entryMode(opts))
}

// MatchOrCreateOrganisation is organisation.create inside the caller's transaction: the organisation
// that has one of the domains (created false, unchanged), or a new one (R-3.3.3). The input is
// validated here.
func MatchOrCreateOrganisation(ctx context.Context, tx command.Tx, actor *command.Actor, in CreateOrganisationInput, opts ...EntryOption) (OrganisationCreated, []command.EntityRef, error) { //nolint:gocritic // hugeParam: the command's input, by value as the command takes it
	return newOrganisation(ctx, tx, actor, &in, entryMode(opts))
}

// EnsureRelationship gives the person or the organisation (exactly one of in's) a relationship with
// in's line, as relationship.create does, unless they have one in use already: that one is answered,
// unchanged, with created false. in is validated here. Two transactions ensuring the same subject's
// relationship with the line at once take turns (lockRelationshipSubject), so the second answers the first's.
func EnsureRelationship(ctx context.Context, tx command.Tx, actor *command.Actor, in CreateRelationshipInput) (Relationship, bool, error) { //nolint:gocritic // hugeParam: the command's input, by value as the command takes it
	if err := in.Validate(); err != nil {
		return Relationship{}, false, err
	}
	if err := lockRelationshipSubject(ctx, tx, actor, &in); err != nil {
		return Relationship{}, false, err
	}
	var (
		existing db.Relationship
		err      error
	)
	if in.PersonID != nil {
		existing, err = tx.Q.FindPersonRelationship(ctx, db.FindPersonRelationshipParams{
			WorkspaceID: actor.Workspace, PersonID: in.PersonID, BusinessLineID: in.BusinessLineID,
		})
	} else {
		existing, err = tx.Q.FindOrganisationRelationship(ctx, db.FindOrganisationRelationshipParams{
			WorkspaceID: actor.Workspace, OrganisationID: in.OrganisationID, BusinessLineID: in.BusinessLineID,
		})
	}
	switch {
	case err == nil:
		r, rerr := relationshipFrom(&existing)
		return r, false, rerr
	case !errors.Is(err, pgx.ErrNoRows):
		return Relationship{}, false, fmt.Errorf("look up the relationship: %w", err)
	}
	r, _, err := createRelationship(ctx, tx, actor, in)
	if err != nil {
		return Relationship{}, false, err
	}
	return r, true, nil
}

// RelationshipRefs are the event's references to the relationship (in its line) and its subject.
func RelationshipRefs(r *Relationship) []command.EntityRef { return r.refs() }

// PersonChange is what one write inside the caller's transaction changes of a person: person.update's
// fields, a phone number added after theirs, and an organisation linked.
type PersonChange struct {
	UpdatePersonInput
	// AddPhone is added after the person's phone numbers, unless they have it ("": none); a person with
	// MaxPhones numbers already is refused, as person.update would refuse them all.
	AddPhone string
	// Link is linked to the person as person.link_organisation would (nil: none), as their main
	// organisation when they have none; a link they have already keeps its job title.
	Link *uuid.UUID
}

// ApplyPersonChange applies a PersonChange with the rules of person.update and
// person.link_organisation, under one lock of the person and one write of their row: a bulk write
// (an import) changes a person in one pass. It answers the event's references (the person, and the
// organisation linked), not the person: nothing is read back. in is validated here.
func ApplyPersonChange(ctx context.Context, tx command.Tx, actor *command.Actor, in *PersonChange) ([]command.EntityRef, error) {
	if err := in.Validate(); err != nil {
		return nil, err
	}
	p, err := lockPerson(ctx, tx, actor, in.PersonID)
	if err != nil {
		return nil, err
	}
	if p.DeletedAt != nil {
		return nil, ErrPersonDeleted
	}
	upd := in.UpdatePersonInput
	if in.AddPhone != "" && upd.Phones == nil {
		if upd.Phones, err = withPhone(ctx, tx, actor, p.ID, in.AddPhone); err != nil {
			return nil, err
		}
	}
	emails, phones, err := normaliseLists(upd.Emails, upd.Phones)
	if err != nil {
		return nil, err
	}
	refs := []command.EntityRef{{Type: "person", ID: p.ID}}
	linked := false
	if in.Link != nil {
		if linked, err = linkIfNew(ctx, tx, actor, p.ID, *in.Link); err != nil {
			return nil, err
		}
		refs = append(refs, command.EntityRef{Type: "organisation", ID: *in.Link})
	}
	if _, _, err = changePerson(ctx, tx, actor, p, &upd, emails, phones, linked); err != nil {
		return nil, err
	}
	return refs, nil
}

// withPhone is the person's phones with number added after them; nil when they have it already.
func withPhone(ctx context.Context, tx command.Tx, actor *command.Actor, person uuid.UUID, number string) ([]Phone, error) {
	rows, err := tx.Q.ListPersonPhones(ctx, db.ListPersonPhonesParams{WorkspaceID: actor.Workspace, PersonIds: []uuid.UUID{person}})
	if err != nil {
		return nil, fmt.Errorf("read the phones: %w", err)
	}
	phones := make([]Phone, 0, len(rows)+1)
	for i := range rows {
		if rows[i].Number == number {
			return nil, nil
		}
		phones = append(phones, Phone{Label: rows[i].Label, Number: rows[i].Number})
	}
	return append(phones, Phone{Number: number}), nil
}

// linkIfNew links the person, locked by the caller, to the organisation (not deleted), as their main
// one when they have none; it answers whether their organisations changed. A link they have, with a
// main organisation, is left without a write.
func linkIfNew(ctx context.Context, tx command.Tx, actor *command.Actor, person, org uuid.UUID) (bool, error) {
	if err := shareOrganisation(ctx, tx, actor, org); err != nil {
		return false, err
	}
	before, err := personOrganisations(ctx, tx, actor, person)
	if err != nil {
		return false, err
	}
	in := LinkOrganisationInput{PersonID: person, OrganisationID: org}
	switch {
	case !slices.ContainsFunc(before, func(o PersonOrganisation) bool { return o.Primary }):
		main := true
		in.Primary = &main
	case slices.ContainsFunc(before, func(o PersonOrganisation) bool { return o.OrganisationID == org }):
		return false, nil
	}
	// Either way the write changes their organisations: a first link becomes the main one, or a new
	// link is added beside the main one.
	if err := writeLink(ctx, tx, actor, &in); err != nil {
		return false, err
	}
	return true, nil
}

// ChangeOrganisation is organisation.update inside the caller's transaction: the fields in gives
// change, with the command's rules. in is validated here. It answers the event's reference (the
// organisation), not the organisation: nothing is read back.
func ChangeOrganisation(ctx context.Context, tx command.Tx, actor *command.Actor, in UpdateOrganisationInput) ([]command.EntityRef, error) { //nolint:gocritic // hugeParam: the command's input, by value as the command takes it
	if err := in.Validate(); err != nil {
		return nil, err
	}
	o, _, err := changeOrganisation(ctx, tx, actor, &in)
	if err != nil {
		return nil, err
	}
	return []command.EntityRef{{Type: "organisation", ID: o.ID}}, nil
}
