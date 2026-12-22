package oidc

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// joinInput is the input of membership.join: the person the workspace's provider vouched for, who is
// no member yet. NewUser: no user has their email, so one is made with UserID, Email and Name.
// ByEmail: the existing user was found by the provider's email, not by an identity linked to them, so
// they join only with an open invite here (R-4.5.27), checked again in the join's own transaction. The
// event records only who joined and whether they are new, as invite.accept's does.
type joinInput struct {
	UserID  uuid.UUID `json:"userId"`
	NewUser bool      `json:"newUser"`
	ByEmail bool      `json:"byEmail"`
	Email   string    `json:"email"`
	Name    string    `json:"name"`
}

// ErrJoinNotInvited is the refusal of a join by email whose open invite here is gone: it was
// revoked or expired after the sign-in's decision.
var ErrJoinNotInvited = &command.Error{
	Kind: command.KindForbidden, Code: "oidc_join_not_invited",
	Detail: "a user of other workspaces joins this one by email only with an open invite here",
}

// ErrJoinBlocked is the refusal of a join whose user was blocked in the workspace after the sign-in's
// decision: removed meanwhile (R-4.5.34).
var ErrJoinBlocked = &command.Error{
	Kind: command.KindForbidden, Code: "oidc_join_blocked",
	Detail: "the person was removed from the workspace and not let back in",
}

// EventArguments keeps the email and the name out of the event: they are the user's.
func (in joinInput) EventArguments() any {
	return struct {
		UserID  uuid.UUID `json:"userId"`
		NewUser bool      `json:"newUser"`
	}{in.UserID, in.NewUser}
}

// JoinOutput is what membership.join returns: the membership, and the invite it took its role and
// access from, if any.
type JoinOutput struct {
	Membership workspace.Membership `json:"membership"`
	InviteID   *uuid.UUID           `json:"inviteId,omitempty"`
}

// joinCommand is membership.join, run by crmd itself (actor system, permission operator: no person,
// agent or adapter runs it) for someone the workspace's provider let in who is no member yet
// (docs/SPEC.md R-4.5.27). In one transaction it makes their user if there is none (their verified
// email, their name from the ID token, the workspace's locale) and their membership: with the role and
// line access of the newest open invite for their email, which it marks accepted, otherwise as a member
// with the provider's newcomer access. An existing user found by email (ByEmail) with no open invite is
// refused (ErrJoinNotInvited) rather than given the newcomer access, unless they are a member already
// (workspace.ErrAlreadyMember: they joined meanwhile).
func (s *Service) joinCommand() command.Command {
	return command.Define(command.Info{
		Name: "membership.join", Permission: command.PermOperator,
		Summary: "Join the workspace on a first sign-in with its provider",
	}, func(ctx context.Context, tx command.Tx, actor *command.Actor, in joinInput) (JoinOutput, []command.EntityRef, error) {
		return s.join(ctx, tx, actor.Workspace, &in)
	})
}

func (s *Service) join(ctx context.Context, tx command.Tx, ws uuid.UUID, in *joinInput) (JoinOutput, []command.EntityRef, error) {
	// The block is checked again here, under the memberships lock a removal takes too: workspace.Join
	// lifts a block, so a removal that blocked them after the sign-in's decision would otherwise be
	// undone. A new user has no block.
	if err := tx.Q.LockMemberships(ctx, ws); err != nil {
		return JoinOutput{}, nil, fmt.Errorf("lock the memberships: %w", err)
	}
	if !in.NewUser {
		blocked, err := tx.Q.IsBlocked(ctx, db.IsBlockedParams{WorkspaceID: ws, UserID: in.UserID})
		if err != nil {
			return JoinOutput{}, nil, fmt.Errorf("read the block: %w", err)
		}
		if blocked {
			return JoinOutput{}, nil, ErrJoinBlocked
		}
	}
	email, err := joiningUser(ctx, tx, ws, in)
	if err != nil {
		return JoinOutput{}, nil, err
	}
	var (
		role   command.Role
		access workspace.Access
	)
	inv, err := tx.Q.GetOpenInviteByEmail(ctx, db.GetOpenInviteByEmailParams{WorkspaceID: ws, Email: email, Now: s.now()})
	invited := err == nil
	switch {
	case invited:
		lines, lerr := tx.Q.ListInviteLines(ctx, db.ListInviteLinesParams{WorkspaceID: ws, InviteID: inv.ID})
		if lerr != nil {
			return JoinOutput{}, nil, fmt.Errorf("read the invite's lines: %w", lerr)
		}
		role, access = command.Role(inv.Role), workspace.Access{AllLines: inv.AllLines, BusinessLines: lines}
	case errors.Is(err, pgx.ErrNoRows) && in.ByEmail && !in.NewUser:
		// The invite may be gone because they joined with it meanwhile (a second tab): then they are a
		// member, and simply sign in.
		_, merr := tx.Q.GetMembershipByUser(ctx, db.GetMembershipByUserParams{WorkspaceID: ws, UserID: in.UserID})
		if merr == nil {
			return JoinOutput{}, nil, workspace.ErrAlreadyMember
		}
		if !errors.Is(merr, pgx.ErrNoRows) {
			return JoinOutput{}, nil, fmt.Errorf("read the membership: %w", merr)
		}
		return JoinOutput{}, nil, ErrJoinNotInvited
	case errors.Is(err, pgx.ErrNoRows):
		p, perr := tx.Q.GetOIDCProvider(ctx, ws)
		if errors.Is(perr, pgx.ErrNoRows) {
			return JoinOutput{}, nil, ErrProviderNotFound
		}
		if perr != nil {
			return JoinOutput{}, nil, fmt.Errorf("read the provider: %w", perr)
		}
		role, access = command.RoleMember, workspace.Access{AllLines: p.NewcomerAllLines, BusinessLines: p.NewcomerLines}
	default:
		return JoinOutput{}, nil, fmt.Errorf("read the invites: %w", err)
	}
	m, err := workspace.Join(ctx, tx, ws, in.UserID, role, access)
	if err != nil {
		return JoinOutput{}, nil, err //nolint:wrapcheck // an expected outcome (*command.Error) or wrapped already
	}
	out := JoinOutput{Membership: m}
	refs := []command.EntityRef{{Type: "user", ID: in.UserID}, {Type: "membership", ID: m.ID}}
	if invited {
		now := s.now()
		if err := tx.Q.AcceptInvite(ctx, db.AcceptInviteParams{WorkspaceID: ws, ID: inv.ID, Now: &now, UserID: &in.UserID}); err != nil {
			return JoinOutput{}, nil, fmt.Errorf("mark the invite accepted: %w", err)
		}
		out.InviteID = &inv.ID
		refs = append(refs, command.EntityRef{Type: "invite", ID: inv.ID})
	}
	return out, refs, nil
}

// joiningUser makes the user who joins if they are new, or gives an existing one without a name the
// name the provider sent, and answers their email. An email that got a user meanwhile is
// command.ErrConflict.
func joiningUser(ctx context.Context, tx command.Tx, ws uuid.UUID, in *joinInput) (string, error) {
	if in.NewUser {
		w, err := tx.Q.GetWorkspace(ctx, ws)
		if err != nil {
			return "", fmt.Errorf("read the workspace: %w", err)
		}
		u, err := tx.Q.InsertUserIfNew(ctx, db.InsertUserIfNewParams{ID: in.UserID, Email: in.Email, Name: in.Name, Locale: w.DefaultLocale})
		if errors.Is(err, pgx.ErrNoRows) {
			return "", command.ErrConflict
		}
		if err != nil {
			return "", fmt.Errorf("create the user: %w", err)
		}
		return u.Email, nil
	}
	u, err := tx.Q.GetUser(ctx, in.UserID)
	if err != nil {
		return "", fmt.Errorf("read the user: %w", err)
	}
	if in.Name != "" {
		if err := tx.Q.SetUserNameIfBlank(ctx, db.SetUserNameIfBlankParams{ID: in.UserID, Name: in.Name}); err != nil {
			return "", fmt.Errorf("set the name: %w", err)
		}
	}
	return u.Email, nil
}
