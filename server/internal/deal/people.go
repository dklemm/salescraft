package deal

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// AddPersonInput is the input of deal.add_person.
type AddPersonInput struct {
	DealID   uuid.UUID `json:"dealId"`
	PersonID uuid.UUID `json:"personId" doc:"A person who is not deleted"`
	Role     Role      `json:"role,omitempty" enum:"decision_maker,champion,influencer,user,blocker,other" doc:"Absent: other"`
}

// Validate refuses a role that is not one.
func (in AddPersonInput) Validate() error {
	if in.Role != "" && !in.Role.Valid() {
		return command.Invalid(command.CodeInvalidInput, "role: not a role")
	}
	return nil
}

// AddPerson adds a person to a deal with a role, or changes their role in it (If-Match: the deal's
// version; docs/SPEC.md R-3.6.7).
var AddPerson = command.Define(command.Info{
	Name: "deal.add_person", Permission: command.PermData,
	Summary: "Add a person to a deal, or change their role in it",
}, func(ctx context.Context, tx command.Tx, actor *command.Actor, in AddPersonInput) (UpdatedDeal, []command.EntityRef, error) {
	d, _, err := lockDeal(ctx, tx, actor, in.DealID, false)
	if err != nil {
		return UpdatedDeal{}, nil, err
	}
	if err = LivePerson(ctx, tx, actor, in.PersonID); err != nil {
		return UpdatedDeal{}, nil, err
	}
	role := in.Role
	if role == "" {
		role = RoleOther
	}
	old, err := tx.Q.UpsertDealPerson(ctx, db.UpsertDealPersonParams{WorkspaceID: actor.Workspace, DealID: d.ID, PersonID: in.PersonID, Role: string(role)})
	if err != nil {
		return UpdatedDeal{}, nil, fmt.Errorf("add the person to the deal: %w", err)
	}
	return peopleChanged(ctx, tx, actor, &d, in.PersonID, old, string(role))
})

// RemovePersonInput is the input of deal.remove_person.
type RemovePersonInput struct {
	DealID   uuid.UUID `json:"dealId"`
	PersonID uuid.UUID `json:"personId"`
}

// RemovePerson takes a person off a deal; a person not on it leaves the deal as it is (If-Match: the
// deal's version; docs/SPEC.md R-3.6.7).
var RemovePerson = command.Define(command.Info{
	Name: "deal.remove_person", Permission: command.PermData,
	Summary: "Take a person off a deal",
}, func(ctx context.Context, tx command.Tx, actor *command.Actor, in RemovePersonInput) (UpdatedDeal, []command.EntityRef, error) {
	d, _, err := lockDeal(ctx, tx, actor, in.DealID, false)
	if err != nil {
		return UpdatedDeal{}, nil, err
	}
	old, err := tx.Q.DeleteDealPerson(ctx, db.DeleteDealPersonParams{WorkspaceID: actor.Workspace, DealID: d.ID, PersonID: in.PersonID})
	if errors.Is(err, pgx.ErrNoRows) {
		return unchanged(ctx, tx, actor, &d)
	}
	if err != nil {
		return UpdatedDeal{}, nil, fmt.Errorf("take the person off the deal: %w", err)
	}
	return peopleChanged(ctx, tx, actor, &d, in.PersonID, old, "")
})

// peopleChanged gives the deal a new version when the person's role in it changed (from, to: "" for
// none), answering the change (people.<personId>) and the references of the deal and the person.
func peopleChanged(ctx context.Context, tx command.Tx, actor *command.Actor, d *db.Deal, person uuid.UUID, from, to string) (UpdatedDeal, []command.EntityRef, error) {
	if from == to {
		return unchanged(ctx, tx, actor, d)
	}
	next, err := tx.Q.TouchDeal(ctx, db.TouchDealParams{WorkspaceID: actor.Workspace, ID: d.ID})
	if err != nil {
		return UpdatedDeal{}, nil, fmt.Errorf("version the deal: %w", err)
	}
	out, err := load(ctx, tx.Q, actor.Workspace, &next)
	if err != nil {
		return UpdatedDeal{}, nil, err
	}
	nilIfEmpty := func(s string) any {
		if s == "" {
			return nil
		}
		return s
	}
	change := command.Change{Field: "people." + person.String(), From: nilIfEmpty(from), To: nilIfEmpty(to)}
	refs := append(out.refs(), command.EntityRef{Type: "person", ID: person})
	return UpdatedDeal{Deal: out, Changes: []command.Change{change}}, refs, nil
}
