package capture

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// Subject is a person or an organisation (one of the two set) to give a relationship with a line, and
// the rule for it: Next answers, for the relationship's standing (Exists false for a new one), the
// status and contact basis it gets, and for an existing one whether that changes it.
type Subject struct {
	PersonID       *uuid.UUID
	OrganisationID *uuid.UUID
	Next           func(Standing) (contact.Status, contact.Basis, bool)
}

// Relate gives each subject a relationship with the line, as capture.submit and ingest.record both do:
// a new one as Next says for no standing, owned by owner (nil: no owner); an existing one in use, read
// again under its lock, changed as Next says, owner, tags and custom values kept (one deleted meanwhile
// is left). It answers the references of the relationships created or changed.
func Relate(ctx context.Context, tx command.Tx, actor *command.Actor, line uuid.UUID, owner *uuid.UUID, subjects []Subject) ([]command.EntityRef, error) {
	if owner == nil {
		owner = &uuid.Nil // no owner: OwnerOf would otherwise make a person running it the owner
	}
	var refs []command.EntityRef
	for _, sub := range subjects {
		status, basis, _ := sub.Next(Standing{})
		r, created, err := contact.EnsureRelationship(ctx, tx, actor, contact.CreateRelationshipInput{
			BusinessLineID: line, PersonID: sub.PersonID, OrganisationID: sub.OrganisationID, Status: status,
			ContactBasis: basis, OwnerID: owner,
		})
		if err != nil {
			return nil, fmt.Errorf("the relationship with the line: %w", err)
		}
		if !created {
			changed, err := raise(ctx, tx, actor, r.ID, sub.Next)
			if err != nil {
				return nil, err
			}
			if !changed {
				continue
			}
		}
		refs = append(refs, contact.RelationshipRefs(&r)...)
	}
	return refs, nil
}

// raise gives an existing relationship, read again under its lock, the status and basis next says,
// and reports whether that changed it.
func raise(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID, next func(Standing) (contact.Status, contact.Basis, bool)) (bool, error) {
	r, err := tx.Q.LockRelationship(ctx, db.LockRelationshipParams{WorkspaceID: actor.Workspace, ID: id})
	if err != nil {
		return false, fmt.Errorf("lock the relationship: %w", err)
	}
	if r.DeletedAt != nil {
		return false, nil
	}
	status, basis, changed := next(Standing{Exists: true, Basis: contact.Basis(r.ContactBasis), Status: contact.Status(r.Status)})
	if !changed {
		return false, nil
	}
	if _, err := tx.Q.UpdateRelationship(ctx, db.UpdateRelationshipParams{
		WorkspaceID: actor.Workspace, ID: r.ID, Status: string(status), ContactBasis: string(basis), OwnerID: r.OwnerID, Tags: r.Tags, Custom: r.Custom,
	}); err != nil {
		return false, fmt.Errorf("update the relationship: %w", err)
	}
	return true, nil
}
