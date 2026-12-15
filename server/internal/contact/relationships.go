package contact

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/customfield"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// Relationship is a person's or an organisation's standing with one business line, as the API shows it.
type Relationship struct {
	ID             uuid.UUID   `json:"id"`
	BusinessLineID uuid.UUID   `json:"businessLineId"`
	PersonID       *uuid.UUID  `json:"personId,omitempty" doc:"The person; absent for an organisation's relationship"`
	OrganisationID *uuid.UUID  `json:"organisationId,omitempty" doc:"The organisation; absent for a person's relationship"`
	Status         Status      `json:"status" enum:"prospect,active,customer,former,partner,do_not_contact"`
	ContactBasis   Basis       `json:"contactBasis" enum:"cold,inbound,consent,existing_customer,referral" doc:"Why the line may contact them; the outreach rules decide on it"`
	OwnerID        *uuid.UUID  `json:"ownerId,omitempty" doc:"The member who owns the relationship (a user id with access to the line); absent: nobody"`
	Tags           []string    `json:"tags" nullable:"false"`
	Custom         Custom      `json:"custom" nullable:"false" doc:"The custom field values by key"`
	Version        int64       `json:"version"`
	CreatedAt      time.Time   `json:"createdAt"`
	CreatedBy      Attribution `json:"createdBy"`
	DeletedAt      *time.Time  `json:"deletedAt,omitempty" doc:"When the relationship was deleted; absent while it is in use"`
}

func relationshipFrom(r *db.Relationship) (Relationship, error) {
	custom, err := decodeCustom("relationship", r.ID, r.Custom)
	if err != nil {
		return Relationship{}, err
	}
	tags := r.Tags
	if tags == nil {
		tags = []string{}
	}
	return Relationship{
		ID: r.ID, BusinessLineID: r.BusinessLineID, PersonID: r.PersonID, OrganisationID: r.OrganisationID,
		Status: Status(r.Status), ContactBasis: Basis(r.ContactBasis), OwnerID: r.OwnerID, Tags: tags, Custom: custom,
		Version: r.Version, CreatedAt: r.CreatedAt, CreatedBy: attribution(r.CreatedByKind, r.CreatedByID), DeletedAt: r.DeletedAt,
	}, nil
}

// refs are the event's references to the relationship (in its line) and its subject.
func (r *Relationship) refs() []command.EntityRef {
	refs := []command.EntityRef{command.InLine("relationship", r.ID, r.BusinessLineID)}
	if r.PersonID != nil {
		return append(refs, command.EntityRef{Type: "person", ID: *r.PersonID})
	}
	return append(refs, command.EntityRef{Type: "organisation", ID: *r.OrganisationID})
}

// CreateRelationshipInput is the input of relationship.create.
type CreateRelationshipInput struct {
	BusinessLineID uuid.UUID  `json:"businessLineId"`
	PersonID       *uuid.UUID `json:"personId,omitempty" doc:"The person; give exactly one of personId and organisationId"`
	OrganisationID *uuid.UUID `json:"organisationId,omitempty" doc:"The organisation; give exactly one of personId and organisationId"`
	Status         Status     `json:"status,omitempty" enum:"prospect,active,customer,former,partner,do_not_contact" doc:"Absent: prospect"`
	ContactBasis   Basis      `json:"contactBasis,omitempty" enum:"cold,inbound,consent,existing_customer,referral" doc:"Absent: cold, the basis the outreach rules allow least. An agent may give only cold (403 forbidden otherwise)"`
	OwnerID        *uuid.UUID `json:"ownerId,omitempty" doc:"A member with access to the line (a user id); absent: you, if you are one"`
	Tags           []string   `json:"tags,omitempty" maxItems:"50" doc:"Surrounding spaces dropped, repeats (whatever their case) dropped; each 1 to 50 characters"`
	Custom         Custom     `json:"custom,omitempty" doc:"Custom field values by key (the relationship fields of the workspace and the line; every required one)"`
}

// BusinessLines is the line the relationship is with.
func (in CreateRelationshipInput) BusinessLines() []uuid.UUID { //nolint:gocritic // hugeParam: the command layer finds this method on the input value
	return []uuid.UUID{in.BusinessLineID}
}

// VersionOf is NoVersion: a new relationship has no version to check.
func (CreateRelationshipInput) VersionOf() string { return command.NoVersion }

// Validate refuses a relationship without exactly one subject, and a status, basis or tags that are
// not ones.
func (in CreateRelationshipInput) Validate() error { //nolint:gocritic // hugeParam: the command layer finds this method on the input value
	if (in.PersonID == nil) == (in.OrganisationID == nil) {
		return command.Invalid(command.CodeInvalidInput, "give exactly one of personId and organisationId")
	}
	return checkRelationshipFields(in.Status, in.ContactBasis, in.Tags)
}

// checkRelationshipFields refuses a status or basis that is not one ("" is not given) and tags that
// break their rules.
func checkRelationshipFields(status Status, basis Basis, tags []string) error {
	switch {
	case status != "" && !status.Valid():
		return command.Invalid(command.CodeInvalidInput, "status is not a relationship status")
	case basis != "" && !basis.Valid():
		return command.Invalid(command.CodeInvalidInput, "contactBasis is not a contact basis")
	}
	if _, err := NormaliseTags(tags); err != nil {
		return command.Invalid(command.CodeInvalidInput, err.Error())
	}
	return nil
}

// CreateRelationship gives a person or organisation a relationship with a business line they have
// none with (docs/SPEC.md R-3.3.4).
var CreateRelationship = command.Define(command.Info{
	Name: "relationship.create", Permission: command.PermData,
	Summary: "Add a person or organisation to a business line",
}, createRelationship)

// lockRelationshipSubject serialises, until the transaction ends, the writes that give in's person or
// organisation a relationship with in's line: the lookup for one in use and the insert that follows
// see each other's work, so a second writer finds the first's relationship instead of failing on the
// unique index. Commands take it after the line and the subject's share locks.
func lockRelationshipSubject(ctx context.Context, tx command.Tx, actor *command.Actor, in *CreateRelationshipInput) error {
	subject := "organisation:"
	if in.PersonID != nil {
		subject = "person:" + in.PersonID.String()
	} else if in.OrganisationID != nil {
		subject += in.OrganisationID.String()
	}
	return lockKeys(ctx, tx, actor, "relationship", []string{subject + ":" + in.BusinessLineID.String()})
}

func createRelationship(ctx context.Context, tx command.Tx, actor *command.Actor, in CreateRelationshipInput) (Relationship, []command.EntityRef, error) { //nolint:gocritic // hugeParam: command.Handler takes the input by value
	if err := agentMayWarm(actor, BasisCold, StatusProspect, in.ContactBasis, ""); err != nil {
		return Relationship{}, nil, err
	}
	tags, err := NormaliseTags(in.Tags)
	if err != nil {
		return Relationship{}, nil, command.Invalid(command.CodeInvalidInput, err.Error())
	}
	line := in.BusinessLineID
	if err = lockLine(ctx, tx, actor, line); err != nil {
		return Relationship{}, nil, fmt.Errorf("business line %s: %w", line, err)
	}
	if in.PersonID != nil {
		err = sharePerson(ctx, tx, actor, *in.PersonID)
	} else {
		err = shareOrganisation(ctx, tx, actor, *in.OrganisationID)
	}
	if err != nil {
		return Relationship{}, nil, err
	}
	if lerr := lockRelationshipSubject(ctx, tx, actor, &in); lerr != nil {
		return Relationship{}, nil, lerr
	}
	var existing db.Relationship
	if in.PersonID != nil {
		existing, err = tx.Q.FindPersonRelationship(ctx, db.FindPersonRelationshipParams{
			WorkspaceID: actor.Workspace, PersonID: in.PersonID, BusinessLineID: line,
		})
	} else {
		existing, err = tx.Q.FindOrganisationRelationship(ctx, db.FindOrganisationRelationshipParams{
			WorkspaceID: actor.Workspace, OrganisationID: in.OrganisationID, BusinessLineID: line,
		})
	}
	switch {
	case err == nil:
		return Relationship{}, nil, ErrRelationshipExists.WithDetail("the relationship " + existing.ID.String() + " is theirs with this business line; change it instead")
	case !errors.Is(err, pgx.ErrNoRows):
		return Relationship{}, nil, fmt.Errorf("look up the relationship: %w", err)
	}
	owner, err := OwnerOf(ctx, tx, actor, in.OwnerID, &line, true)
	if err != nil {
		return Relationship{}, nil, err
	}
	vals, err := CustomValues(ctx, tx, actor, customfield.EntityRelationship, &line, in.Custom, customfield.ModeCreate)
	if err != nil {
		return Relationship{}, nil, err
	}
	custom, _, err := MergeCustom(Custom{}, vals)
	if err != nil {
		return Relationship{}, nil, err
	}
	status, basis := in.Status, in.ContactBasis
	if status == "" {
		status = StatusProspect
	}
	if basis == "" {
		basis = BasisCold // docs/assumptions/crm-core.md#a10
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Relationship{}, nil, fmt.Errorf("relationship id: %w", err)
	}
	kind, by := Creator(actor)
	r, err := tx.Q.CreateRelationship(ctx, db.CreateRelationshipParams{
		WorkspaceID: actor.Workspace, ID: id, BusinessLineID: line, PersonID: in.PersonID, OrganisationID: in.OrganisationID,
		Status: string(status), ContactBasis: string(basis), OwnerID: owner, Tags: tags, Custom: custom, CreatedByKind: kind, CreatedByID: by,
	})
	switch {
	case store.UniqueViolation(err, "relationships_person_line") || store.UniqueViolation(err, "relationships_organisation_line"):
		return Relationship{}, nil, ErrRelationshipExists
	case store.ForeignKeyViolation(err, ""):
		return Relationship{}, nil, ErrOwnerNotMember // the owner left the workspace meanwhile
	case err != nil:
		return Relationship{}, nil, fmt.Errorf("create the relationship: %w", err)
	}
	out, err := relationshipFrom(&r)
	if err != nil {
		return Relationship{}, nil, err
	}
	refs := out.refs()
	return out, refs, nil
}

// UpdateRelationshipInput is the input of relationship.update: the fields given change.
type UpdateRelationshipInput struct {
	RelationshipID uuid.UUID  `json:"relationshipId"`
	Status         Status     `json:"status,omitempty" enum:"prospect,active,customer,former,partner,do_not_contact" doc:"An agent may not move a relationship off do_not_contact (403 forbidden)"`
	ContactBasis   Basis      `json:"contactBasis,omitempty" enum:"cold,inbound,consent,existing_customer,referral" doc:"An agent may set only cold, or the basis the relationship has (403 forbidden otherwise)"`
	OwnerID        *uuid.UUID `json:"ownerId,omitempty" doc:"A member with access to the line (a user id); the nil id 00000000-0000-0000-0000-000000000000 removes the owner"`
	Tags           []string   `json:"tags,omitempty" maxItems:"50" doc:"Every tag ([] removes them all)"`
	Custom         Custom     `json:"custom,omitempty" doc:"The custom values that change, by key; null clears one"`
}

// Validate refuses a status, basis or tags that are not ones.
func (in UpdateRelationshipInput) Validate() error { //nolint:gocritic // hugeParam: the command layer finds this method on the input value
	return checkRelationshipFields(in.Status, in.ContactBasis, in.Tags)
}

// UpdatedRelationship is the answer of the commands that change a relationship: it and what changed.
type UpdatedRelationship struct {
	Relationship
	Changes []command.Change `json:"changes" nullable:"false"`
}

// UpdateRelationship changes a relationship's status, contact basis, owner, tags or custom values
// (If-Match: the relationship's version).
var UpdateRelationship = command.Define(command.Info{
	Name: "relationship.update", Permission: command.PermData,
	Summary: "Change a relationship's status, contact basis, owner, tags or custom values",
}, updateRelationship)

func updateRelationship(ctx context.Context, tx command.Tx, actor *command.Actor, in UpdateRelationshipInput) (UpdatedRelationship, []command.EntityRef, error) { //nolint:gocritic // hugeParam: command.Handler takes the input by value
	r, err := lockRelationship(ctx, tx, actor, in.RelationshipID)
	if err != nil {
		return UpdatedRelationship{}, nil, err
	}
	if werr := agentMayWarm(actor, Basis(r.ContactBasis), Status(r.Status), in.ContactBasis, in.Status); werr != nil {
		return UpdatedRelationship{}, nil, werr
	}
	line := r.BusinessLineID
	next := db.UpdateRelationshipParams{
		WorkspaceID: actor.Workspace, ID: r.ID, Status: r.Status, ContactBasis: r.ContactBasis, OwnerID: r.OwnerID, Tags: r.Tags, Custom: r.Custom,
	}
	changes := []command.Change{}
	if in.Status != "" {
		next.Status = string(in.Status)
		changes = command.AddChange(changes, "status", r.Status, next.Status)
	}
	if in.ContactBasis != "" {
		next.ContactBasis = string(in.ContactBasis)
		changes = command.AddChange(changes, "contactBasis", r.ContactBasis, next.ContactBasis)
	}
	if in.OwnerID != nil {
		if next.OwnerID, err = OwnerOf(ctx, tx, actor, in.OwnerID, &line, false); err != nil {
			return UpdatedRelationship{}, nil, err
		}
		changes = ownerChange(changes, r.OwnerID, next.OwnerID)
	}
	if in.Tags != nil {
		if next.Tags, err = NormaliseTags(in.Tags); err != nil {
			return UpdatedRelationship{}, nil, command.Invalid(command.CodeInvalidInput, err.Error())
		}
		changes = listChange(changes, "tags", command.NonNil(r.Tags), next.Tags)
	}
	if next.Custom, changes, err = UpdateCustom(ctx, tx, actor, customfield.EntityRelationship, &line, r.ID, r.Custom, in.Custom, changes); err != nil {
		return UpdatedRelationship{}, nil, err
	}
	if len(changes) > 0 {
		r, err = tx.Q.UpdateRelationship(ctx, next)
		if store.ForeignKeyViolation(err, "") {
			return UpdatedRelationship{}, nil, ErrOwnerNotMember // the owner left the workspace meanwhile
		}
		if err != nil {
			return UpdatedRelationship{}, nil, fmt.Errorf("update the relationship: %w", err)
		}
	}
	out, err := relationshipFrom(&r)
	if err != nil {
		return UpdatedRelationship{}, nil, err
	}
	return UpdatedRelationship{Relationship: out, Changes: changes}, out.refs(), nil
}

// DeleteRelationshipInput is the input of relationship.delete.
type DeleteRelationshipInput struct {
	RelationshipID uuid.UUID `json:"relationshipId"`
}

// DeleteRelationship takes a person or organisation out of a business line: the relationship leaves
// every list and page and is kept only for the record; the subject can be added to the line again
// (If-Match: the relationship's version).
var DeleteRelationship = command.Define(command.Info{
	Name: "relationship.delete", Permission: command.PermData,
	Summary: "Take a person or organisation out of a business line",
}, func(ctx context.Context, tx command.Tx, actor *command.Actor, in DeleteRelationshipInput) (UpdatedRelationship, []command.EntityRef, error) {
	r, err := lockRelationship(ctx, tx, actor, in.RelationshipID)
	if err != nil {
		return UpdatedRelationship{}, nil, err
	}
	if actor.Kind == command.ActorAgent && Status(r.Status) == StatusDoNotContact {
		// Deleting it would let the subject be added to the line again without the standing.
		return UpdatedRelationship{}, nil, ErrAgentWarmsContact.WithDetail(
			"an agent may not delete a do_not_contact relationship; a person removes it")
	}
	if r, err = tx.Q.DeleteRelationship(ctx, db.DeleteRelationshipParams{WorkspaceID: actor.Workspace, ID: r.ID}); err != nil {
		return UpdatedRelationship{}, nil, fmt.Errorf("delete the relationship: %w", err)
	}
	out, err := relationshipFrom(&r)
	if err != nil {
		return UpdatedRelationship{}, nil, err
	}
	return UpdatedRelationship{Relationship: out, Changes: DeletedChange(nil, r.DeletedAt)}, out.refs(), nil
})

// lockRelationship locks a relationship in use, of a line the actor may see, for a command that
// changes it, at the version the caller read. A relationship of a hidden line, or a deleted one, is not
// found (docs/SPEC.md R-2.6); one of an archived line is not changed (R-3.2.1), nor one whose person or
// organisation is deleted.
//
// Commands lock the line (shared) before the relationship; the relationship is read unlocked first to
// learn its line, which never changes.
func lockRelationship(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID) (db.Relationship, error) {
	g, err := tx.Q.GetRelationship(ctx, db.GetRelationshipParams{WorkspaceID: actor.Workspace, ID: id})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return db.Relationship{}, ErrRelationshipNotFound
	case err != nil:
		return db.Relationship{}, fmt.Errorf("read the relationship: %w", err)
	case !actor.CanAccessLine(g.Relationship.BusinessLineID) || g.Relationship.DeletedAt != nil:
		return db.Relationship{}, ErrRelationshipNotFound
	}
	if err = lockLine(ctx, tx, actor, g.Relationship.BusinessLineID); err != nil {
		return db.Relationship{}, fmt.Errorf("business line %s: %w", g.Relationship.BusinessLineID, err)
	}
	if g.SubjectDeleted {
		if g.Relationship.PersonID != nil {
			return db.Relationship{}, ErrPersonDeleted
		}
		return db.Relationship{}, ErrOrganisationDeleted
	}
	r, err := tx.Q.LockRelationship(ctx, db.LockRelationshipParams{WorkspaceID: actor.Workspace, ID: id})
	if err != nil {
		return db.Relationship{}, fmt.Errorf("lock the relationship: %w", err)
	}
	if r.DeletedAt != nil {
		return db.Relationship{}, ErrRelationshipNotFound // deleted meanwhile
	}
	if err = tx.CheckExpectedVersion(r.Version); err != nil {
		return db.Relationship{}, fmt.Errorf("relationship %s: %w", id, err)
	}
	return r, nil
}

// ErrAgentWarmsContact is the refusal of an agent that tried to give a relationship a contact basis other than cold, or to
// move it off do_not_contact or delete it while it is do_not_contact. The outreach rules bind agents with no override (docs/SPEC.md §2,
// §3.14), so an agent never loosens what they decide on (assumed 2026-12-14, not confirmed;
// docs/assumptions/crm-core.md).
var ErrAgentWarmsContact = command.ErrForbidden.WithDetail("an agent may not loosen what the outreach rules decide on")

// agentMayWarm refuses an agent that sets a contact basis other than cold or the one the relationship
// has (from, cold on create), or moves the status off do_not_contact (fromStatus to toStatus; "" is
// not given). People are not restricted.
func agentMayWarm(actor *command.Actor, from Basis, fromStatus Status, to Basis, toStatus Status) error {
	if actor.Kind != command.ActorAgent {
		return nil
	}
	if to != "" && to != BasisCold && to != from {
		return ErrAgentWarmsContact.WithDetail("an agent may set the contact basis only to cold; a person sets " + string(to) +
			", since the outreach rules decide on it and bind agents with no override")
	}
	if fromStatus == StatusDoNotContact && toStatus != "" && toStatus != StatusDoNotContact {
		return ErrAgentWarmsContact.WithDetail("an agent may not move a relationship off do_not_contact; a person changes the status")
	}
	return nil
}
