package workspace

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// ErrAlreadyMember is the outcome when the user is a member of the workspace already.
var ErrAlreadyMember = &command.Error{Kind: command.KindConflict, Code: "already_member", Detail: "this person is a member of the workspace already"}

// ValidEmail reports whether s is a plain email address (local@domain, no display name), at most
// MaxEmail bytes.
func ValidEmail(s string) bool { return validEmail(s) }

// GivesOwnerRole reports whether the actor may give the owner role (R-2.2): an owner, or crmd itself.
func GivesOwnerRole(actor *command.Actor) bool { return isOwner(actor) }

// ChosenLines returns ids sorted without duplicates, refused with ErrBusinessLineNotFound unless each
// is a business line of the workspace.
func ChosenLines(ctx context.Context, tx command.Tx, ws uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	return workspaceLines(ctx, tx, ws, ids)
}

// Join makes the user a member of the workspace with exactly this role and access, as accepting an
// invite does (docs/SPEC.md §2: "the membership created on acceptance gets exactly that"), or as joining
// on a first sign-in with the workspace's provider does (membership.join). It takes
// the workspace's membership lock; a user who is a member already is ErrAlreadyMember. Owners and
// admins always get all lines. A block of the user in the workspace is lifted: a member is never
// blocked (docs/SPEC.md R-4.5.34).
func Join(ctx context.Context, tx command.Tx, ws, userID uuid.UUID, role command.Role, access Access) (Membership, error) {
	if !role.Valid() {
		return Membership{}, fmt.Errorf("workspace: join with role %q", role)
	}
	if err := tx.Q.LockMemberships(ctx, ws); err != nil {
		return Membership{}, fmt.Errorf("lock the memberships: %w", err)
	}
	_, err := tx.Q.GetMembershipByUser(ctx, db.GetMembershipByUserParams{WorkspaceID: ws, UserID: userID})
	if err == nil {
		return Membership{}, ErrAlreadyMember
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Membership{}, fmt.Errorf("read the membership: %w", err)
	}
	allLines := access.AllLines || role != command.RoleMember
	var lines []uuid.UUID
	if !allLines {
		// A member may have no lines at all: they see the shared people and organisations only (R-2.3).
		if lines, err = workspaceLines(ctx, tx, ws, access.BusinessLines); err != nil {
			return Membership{}, err
		}
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Membership{}, fmt.Errorf("membership id: %w", err)
	}
	m, err := tx.Q.CreateMembership(ctx, db.CreateMembershipParams{WorkspaceID: ws, ID: id, UserID: userID, Role: string(role), AllLines: allLines})
	if err != nil {
		return Membership{}, fmt.Errorf("create the membership: %w", err)
	}
	if err := replaceLines(ctx, tx, &m, lines); err != nil {
		return Membership{}, err
	}
	if err := unblockOnJoin(ctx, tx, ws, userID); err != nil {
		return Membership{}, err
	}
	return membershipFrom(&m, lines), nil
}
