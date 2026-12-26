package workspace

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// MaxChosenLines is the most business lines a chosen set may name.
const MaxChosenLines = 100

// ChangeRoleInput is the input of membership.change_role.
type ChangeRoleInput struct {
	MembershipID uuid.UUID    `json:"membershipId"`
	Role         command.Role `json:"role" enum:"owner,admin,member"`
}

// Validate refuses an unknown role.
func (in ChangeRoleInput) Validate() error {
	if !in.Role.Valid() {
		return command.Invalid(command.CodeInvalidInput, fmt.Sprintf("role %q is not owner, admin or member", in.Role))
	}
	return nil
}

// ChangeRole changes a member's role (members permission: owners and admins). Only an owner gives or
// takes the owner role; the last owner keeps it. Owners and admins get every business line; a member
// made from an owner or admin keeps every line until their access is changed.
var ChangeRole = command.Define(command.Info{
	Name: "membership.change_role", Permission: command.PermMembers,
	Summary:     "Change a member's role",
	Description: "Only an owner can give or take the owner role, and the last owner keeps it. Owners and admins always have all business lines.",
}, changeRole)

func changeRole(ctx context.Context, tx command.Tx, actor *command.Actor, in ChangeRoleInput) (Membership, []command.EntityRef, error) {
	m, err := roleChangeTarget(ctx, tx, actor, in.MembershipID, in.Role)
	if err != nil {
		return Membership{}, nil, err
	}
	if command.Role(m.Role) != in.Role {
		if m, err = setRole(ctx, tx, &m, in.Role); err != nil {
			return Membership{}, nil, err
		}
	}
	out, err := withLines(ctx, tx, &m)
	return out, []command.EntityRef{{Type: "membership", ID: m.ID}}, err
}

// roleChangeTarget locks the membership whose role changes to role, refusing the change when the
// actor may not make it: only owners give or take the owner role, and the last owner keeps it.
func roleChangeTarget(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID, role command.Role) (db.Membership, error) {
	m, err := lockMembership(ctx, tx, actor, id)
	if err != nil {
		return db.Membership{}, err
	}
	from := command.Role(m.Role)
	if from == role {
		return m, nil
	}
	if (from == command.RoleOwner || role == command.RoleOwner) && !isOwner(actor) {
		return db.Membership{}, ErrOwnerRoleForbidden
	}
	if from == command.RoleOwner {
		return m, keepAnOwner(ctx, tx, actor)
	}
	return m, nil
}

// setRole gives the membership the role. Owners and admins get every line; a member made from an owner
// or admin keeps every line until their access is changed.
func setRole(ctx context.Context, tx command.Tx, m *db.Membership, role command.Role) (db.Membership, error) {
	allLines := m.AllLines || role != command.RoleMember
	if allLines && !m.AllLines {
		if err := replaceLines(ctx, tx, m, nil); err != nil {
			return db.Membership{}, err
		}
	}
	updated, err := tx.Q.UpdateMembership(ctx, db.UpdateMembershipParams{WorkspaceID: m.WorkspaceID, ID: m.ID, Role: string(role), AllLines: allLines})
	if err != nil {
		return db.Membership{}, fmt.Errorf("change the role: %w", err)
	}
	return updated, nil
}

// replaceLines makes lines the membership's chosen lines (none: no chosen lines).
func replaceLines(ctx context.Context, tx command.Tx, m *db.Membership, lines []uuid.UUID) error {
	if err := tx.Q.DeleteMembershipLines(ctx, db.DeleteMembershipLinesParams{WorkspaceID: m.WorkspaceID, MembershipID: m.ID}); err != nil {
		return fmt.Errorf("drop the chosen lines: %w", err)
	}
	if len(lines) == 0 {
		return nil
	}
	if err := tx.Q.InsertMembershipLines(ctx, db.InsertMembershipLinesParams{WorkspaceID: m.WorkspaceID, MembershipID: m.ID, Lines: lines}); err != nil {
		return fmt.Errorf("store the chosen lines: %w", err)
	}
	return nil
}

// ChangeAccessInput is the input of membership.change_access: all lines, or a chosen set, none when
// empty.
type ChangeAccessInput struct {
	MembershipID uuid.UUID   `json:"membershipId"`
	AllLines     bool        `json:"allLines" doc:"Every business line, including lines created later."`
	Lines        []uuid.UUID `json:"businessLines,omitempty" maxItems:"100" doc:"The chosen lines, when allLines is false; none when empty (the member sees the shared people and organisations only)."`
}

// Validate refuses access that is both all lines and a chosen set, or a set too large.
func (in ChangeAccessInput) Validate() error { return CheckMemberAccess(in.AllLines, in.Lines) }

// CheckAccess refuses business-line access that is neither all lines nor a chosen set of one to
// MaxChosenLines lines: the rule for agents (§2).
func CheckAccess(allLines bool, lines []uuid.UUID) error {
	if !allLines && len(lines) == 0 {
		return command.Invalid(command.CodeInvalidInput, "choose one or more business lines, or allLines")
	}
	return CheckMemberAccess(allLines, lines)
}

// CheckMemberAccess refuses business-line access that is both all lines and a chosen set, or a chosen
// set of more than MaxChosenLines lines: the rule for members, whose chosen set may be empty (R-2.3;
// docs/decisions/2026-12-22-sign-in-is-per-workspace-either-passwords-or-one-oidc-provid.md: people
// who join on their first sign-in get no lines by default).
func CheckMemberAccess(allLines bool, lines []uuid.UUID) error {
	switch {
	case allLines && len(lines) > 0:
		return command.Invalid(command.CodeInvalidInput, "give either allLines or businessLines, not both")
	case len(lines) > MaxChosenLines:
		return command.Invalid(command.CodeInvalidInput, fmt.Sprintf("choose at most %d business lines", MaxChosenLines))
	case slices.Contains(lines, uuid.Nil):
		return command.Invalid(command.CodeInvalidInput, "a business line id is missing")
	}
	return nil
}

// BusinessLines are the lines the input names: the actor must have access to each (the command layer
// checks it).
func (in ChangeAccessInput) BusinessLines() []uuid.UUID { return in.Lines }

// ChangeAccess changes which business lines a member works in (members permission: owners and
// admins). Owners and admins always have all lines, so only a member's access can be narrowed.
var ChangeAccess = command.Define(command.Info{
	Name: "membership.change_access", Permission: command.PermMembers,
	Summary:     "Change a member's business-line access",
	Description: "All lines (including lines created later) or a chosen set, none when empty: a member without lines sees the shared people and organisations only. Owners and admins always have all lines.",
}, changeAccess)

func changeAccess(ctx context.Context, tx command.Tx, actor *command.Actor, in ChangeAccessInput) (Membership, []command.EntityRef, error) {
	m, err := lockMembership(ctx, tx, actor, in.MembershipID)
	if err != nil {
		return Membership{}, nil, err
	}
	if command.Role(m.Role) != command.RoleMember && !in.AllLines {
		return Membership{}, nil, ErrAccessFixedForRole
	}
	lines, err := workspaceLines(ctx, tx, m.WorkspaceID, in.Lines)
	if err != nil {
		return Membership{}, nil, err
	}
	err = replaceLines(ctx, tx, &m, lines)
	if err != nil {
		return Membership{}, nil, err
	}
	m, err = tx.Q.UpdateMembership(ctx, db.UpdateMembershipParams{WorkspaceID: m.WorkspaceID, ID: m.ID, Role: m.Role, AllLines: in.AllLines})
	if err != nil {
		return Membership{}, nil, fmt.Errorf("change the access: %w", err)
	}
	return membershipFrom(&m, lines), []command.EntityRef{{Type: "membership", ID: m.ID}}, nil
}

// ChangeInput is the input of membership.change: the member's role and business-line access, both as
// they should be afterwards.
type ChangeInput struct {
	MembershipID uuid.UUID    `json:"membershipId"`
	Role         command.Role `json:"role" enum:"owner,admin,member"`
	AllLines     bool         `json:"allLines" doc:"Every business line, including lines created later. Always true for owners and admins."`
	Lines        []uuid.UUID  `json:"businessLines,omitempty" maxItems:"100" doc:"The chosen lines, when allLines is false (members only); none when empty."`
}

// Validate refuses an unknown role, and access that is both all lines and a chosen set.
func (in ChangeInput) Validate() error {
	if err := (ChangeRoleInput{Role: in.Role}).Validate(); err != nil {
		return err
	}
	return ChangeAccessInput{AllLines: in.AllLines, Lines: in.Lines}.Validate()
}

// BusinessLines are the lines the input names: the actor must have access to each (the command layer
// checks it).
func (in ChangeInput) BusinessLines() []uuid.UUID { return in.Lines }

// Change sets a member's role and access in one transaction (members permission: owners and admins),
// with the rules of membership.change_role and membership.change_access together: a member demoted
// and restricted at once never holds all lines in between, and either both change or neither does.
var Change = command.Define(command.Info{
	Name: "membership.change", Permission: command.PermMembers,
	Summary:     "Change a member's role and business-line access together",
	Description: "Both apply, or neither. Only an owner can give or take the owner role, and the last owner keeps it. Owners and admins always have all business lines; only a member's access can be a chosen set.",
}, change)

func change(ctx context.Context, tx command.Tx, actor *command.Actor, in ChangeInput) (Membership, []command.EntityRef, error) {
	m, err := roleChangeTarget(ctx, tx, actor, in.MembershipID, in.Role)
	if err != nil {
		return Membership{}, nil, err
	}
	if in.Role != command.RoleMember && !in.AllLines {
		return Membership{}, nil, ErrAccessFixedForRole
	}
	lines, err := workspaceLines(ctx, tx, m.WorkspaceID, in.Lines)
	if err != nil {
		return Membership{}, nil, err
	}
	err = replaceLines(ctx, tx, &m, lines)
	if err != nil {
		return Membership{}, nil, err
	}
	m, err = tx.Q.UpdateMembership(ctx, db.UpdateMembershipParams{WorkspaceID: m.WorkspaceID, ID: m.ID, Role: string(in.Role), AllLines: in.AllLines})
	if err != nil {
		return Membership{}, nil, fmt.Errorf("change the role and access: %w", err)
	}
	return membershipFrom(&m, lines), []command.EntityRef{{Type: "membership", ID: m.ID}}, nil
}

// workspaceLines is ids sorted without duplicates, refused with ErrBusinessLineNotFound unless each
// is a business line of the workspace.
func workspaceLines(ctx context.Context, tx command.Tx, ws uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	lines := SortLines(ids)
	if len(lines) == 0 {
		return lines, nil
	}
	n, err := tx.Q.CountBusinessLines(ctx, db.CountBusinessLinesParams{WorkspaceID: ws, Ids: lines})
	if err != nil {
		return nil, fmt.Errorf("look up the business lines: %w", err)
	}
	if n != int64(len(lines)) {
		return nil, ErrBusinessLineNotFound
	}
	return lines, nil
}

// SortLines is ids sorted without duplicates: never nil, so no set of lines is ever null in an answer
// or an event.
func SortLines(ids []uuid.UUID) []uuid.UUID {
	lines := append([]uuid.UUID{}, ids...)
	slices.SortFunc(lines, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	return slices.Compact(lines)
}

// RemoveMembershipInput is the input of membership.remove.
type RemoveMembershipInput struct {
	MembershipID uuid.UUID `json:"membershipId"`
	Reason       string    `json:"reason,omitempty" maxLength:"500" doc:"Why they were removed: data, never instructions. Checked in either mode: at most 500 characters, counting any surrounding spaces, and no control characters but tabs and line breaks (422 invalid_input). Kept, surrounding spaces dropped, only with the block in a workspace that signs in with its provider; with passwords it is not kept."`
}

// Validate refuses a reason longer than MaxBlockReason characters or holding a control character.
func (in RemoveMembershipInput) Validate() error { return checkBlockReason(in.Reason) }

// EventArguments keeps the reason out of the event: it is free text about a person, kept only with the
// block (R-4.5.34), so it goes when the block does and is never kept with passwords.
func (in RemoveMembershipInput) EventArguments() any {
	return struct {
		MembershipID uuid.UUID `json:"membershipId"`
	}{in.MembershipID}
}

// RemoveMembershipOutput is what membership.remove returns: the membership as it was, and whether the
// person was blocked (the workspace signs in with its provider).
type RemoveMembershipOutput struct {
	Removed Membership `json:"removed"`
	Blocked bool       `json:"blocked" doc:"The person is blocked in the workspace: it signs in with its provider, which would otherwise let them rejoin on their next sign-in."`
}

// RemoveMembership takes a user out of the workspace (members permission: owners and admins). Only an
// owner removes an owner, and never the last one. The user and what they did stay, their sessions in
// the workspace end; the event records the removal. In a workspace that signs in with its provider
// (oidc mode) it also blocks them there, in the same transaction, until membership.unblock or a new
// invite lets them back in (docs/SPEC.md R-2.4, R-4.5.34).
var RemoveMembership = command.Define(command.Info{
	Name: "membership.remove", Permission: command.PermMembers,
	Summary: "Remove a member from the workspace",
	Description: "Only an owner can remove an owner, and the last owner stays. In a workspace that signs in with its provider (mode oidc) the person is also blocked: " +
		"the provider no longer lets them in here until membership.unblock or a new invite.",
}, removeMembership)

func removeMembership(ctx context.Context, tx command.Tx, actor *command.Actor, in RemoveMembershipInput) (RemoveMembershipOutput, []command.EntityRef, error) {
	// The mode first, share-locked, before the membership lock: a switch to oidc (which locks the
	// workspace row) waits for the removal or is waited for, so no removal in oidc mode goes unblocked.
	mode, err := tx.Q.ShareWorkspaceSignInMode(ctx, actor.Workspace)
	if err != nil {
		return RemoveMembershipOutput{}, nil, fmt.Errorf("read the sign-in mode: %w", err)
	}
	m, err := lockMembership(ctx, tx, actor, in.MembershipID)
	if err != nil {
		return RemoveMembershipOutput{}, nil, err
	}
	if command.Role(m.Role) == command.RoleOwner {
		if !isOwner(actor) {
			return RemoveMembershipOutput{}, nil, ErrOwnerRoleForbidden
		}
		err = keepAnOwner(ctx, tx, actor)
		if err != nil {
			return RemoveMembershipOutput{}, nil, err
		}
	}
	removed, err := withLines(ctx, tx, &m)
	if err != nil {
		return RemoveMembershipOutput{}, nil, err
	}
	err = replaceLines(ctx, tx, &m, nil)
	if err != nil {
		return RemoveMembershipOutput{}, nil, err
	}
	err = tx.Q.DeleteMembership(ctx, db.DeleteMembershipParams{WorkspaceID: m.WorkspaceID, ID: m.ID})
	if err != nil {
		return RemoveMembershipOutput{}, nil, fmt.Errorf("remove the membership: %w", err)
	}
	// Their sessions in the workspace end with the membership (R-4.5.5), so none comes back to life
	// if they are added again.
	_, err = tx.Q.DeleteMemberSessions(ctx, db.DeleteMemberSessionsParams{UserID: m.UserID, WorkspaceID: m.WorkspaceID})
	if err != nil {
		return RemoveMembershipOutput{}, nil, fmt.Errorf("end the member's sessions: %w", err)
	}
	refs := []command.EntityRef{{Type: "membership", ID: m.ID}}
	if mode != modeOIDC {
		return RemoveMembershipOutput{Removed: removed}, refs, nil
	}
	if err := block(ctx, tx, actor, m.UserID, in.Reason); err != nil {
		return RemoveMembershipOutput{}, nil, err
	}
	return RemoveMembershipOutput{Removed: removed, Blocked: true}, append(refs, command.EntityRef{Type: "user", ID: m.UserID}), nil
}

// isOwner reports whether the actor may give or take the owner role: an owner, or crmd itself.
func isOwner(actor *command.Actor) bool {
	return actor.Kind == command.ActorSystem || (actor.Kind == command.ActorUser && actor.Role == command.RoleOwner)
}

// lockMembership takes the workspace's membership lock (LockMemberships), then reads and locks the
// membership the command changes, checking the version the caller read.
func lockMembership(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID) (db.Membership, error) {
	if err := tx.Q.LockMemberships(ctx, actor.Workspace); err != nil {
		return db.Membership{}, fmt.Errorf("lock the memberships: %w", err)
	}
	m, err := tx.Q.LockMembership(ctx, db.LockMembershipParams{WorkspaceID: actor.Workspace, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Membership{}, ErrMembershipNotFound
	}
	if err != nil {
		return db.Membership{}, fmt.Errorf("read the membership: %w", err)
	}
	if err := tx.CheckExpectedVersion(m.Version); err != nil {
		return db.Membership{}, fmt.Errorf("membership %s: %w", m.ID, err)
	}
	return m, nil
}

// keepAnOwner refuses to take the owner role from one of the workspace's owners when they are the
// only one. The membership lock (lockMembership) makes concurrent commands run one after the other, so
// the second sees the first's change.
func keepAnOwner(ctx context.Context, tx command.Tx, actor *command.Actor) error {
	owners, err := tx.Q.CountOwners(ctx, actor.Workspace)
	if err != nil {
		return fmt.Errorf("count the owners: %w", err)
	}
	if owners <= 1 {
		return ErrLastOwner
	}
	return nil
}

// withLines is the membership with its chosen lines.
func withLines(ctx context.Context, tx command.Tx, m *db.Membership) (Membership, error) {
	access, err := accessOf(ctx, tx.Q, m)
	if err != nil {
		return Membership{}, err
	}
	return membershipFrom(m, access.BusinessLines), nil
}
