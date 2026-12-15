package contact

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// The entry points other features' commands call inside their own transaction (a lead's person and
// organisation, the relationship a conversion needs): the same rules as the commands, one source of
// truth (docs/decisions/2026-12-15-leads-reach-crm-core-through-exported-in-transaction-entry-p.md).
// The calling command writes the one event; these write none.

// MatchOrCreatePerson is person.create inside the caller's transaction: the person who has one of the
// addresses (created false, unchanged), or a new one (R-3.3.2). The input is validated here.
func MatchOrCreatePerson(ctx context.Context, tx command.Tx, actor *command.Actor, in CreatePersonInput) (PersonCreated, []command.EntityRef, error) { //nolint:gocritic // hugeParam: the command's input, by value as the command takes it
	return createPerson(ctx, tx, actor, in)
}

// MatchOrCreateOrganisation is organisation.create inside the caller's transaction: the organisation
// that has one of the domains (created false, unchanged), or a new one (R-3.3.3). The input is
// validated here.
func MatchOrCreateOrganisation(ctx context.Context, tx command.Tx, actor *command.Actor, in CreateOrganisationInput) (OrganisationCreated, []command.EntityRef, error) { //nolint:gocritic // hugeParam: the command's input, by value as the command takes it
	return createOrganisation(ctx, tx, actor, in)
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
