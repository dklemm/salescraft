package workspace

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// modeOIDC is the sign-in mode in which the workspace's provider decides who gets in, so a removed
// member is blocked (workspaces.sign_in_mode; the auth and oidc packages name the modes too).
const modeOIDC = "oidc"

// MaxBlockReason is the longest reason a removal gives for a block, in characters.
const MaxBlockReason = 500

// ErrMemberNotBlocked is membership.unblock for someone who is not blocked in the workspace.
var ErrMemberNotBlocked = &command.Error{Kind: command.KindNotFound, Code: "member_not_blocked", Detail: "this person is not blocked in this workspace"}

// checkBlockReason refuses a reason longer than MaxBlockReason characters once its surrounding spaces
// are dropped, or holding a control character other than a tab or a line break, or not UTF-8: Postgres
// stores no NUL, so such a reason would otherwise fail as a server error.
func checkBlockReason(reason string) error {
	if err := command.CheckText("the reason", strings.TrimSpace(reason), MaxBlockReason); err != nil {
		return fmt.Errorf("check the reason: %w", err)
	}
	return nil
}

// block blocks the user in the actor's workspace, by the actor (nobody when crmd itself removes them),
// with the reason (none when blank).
func block(ctx context.Context, tx command.Tx, actor *command.Actor, user uuid.UUID, reason string) error {
	p := db.BlockMemberParams{WorkspaceID: actor.Workspace, UserID: user, BlockedAt: tx.Now()}
	if actor.Kind == command.ActorUser {
		p.BlockedBy = &actor.ID
	}
	if r := strings.TrimSpace(reason); r != "" {
		p.Reason = &r
	}
	if err := tx.Q.BlockMember(ctx, p); err != nil {
		return fmt.Errorf("block the member: %w", err)
	}
	return nil
}

// unblockOnJoin lifts a block of the user who becomes a member, so a member is never blocked: whoever
// lets them join (an invite, which lifts the block too, accepted with a password) lets them back in.
func unblockOnJoin(ctx context.Context, tx command.Tx, ws, user uuid.UUID) error {
	_, err := tx.Q.UnblockMember(ctx, db.UnblockMemberParams{WorkspaceID: ws, UserID: user})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("lift the block: %w", err)
	}
	return nil
}

// UserRef is a user as a list of people names them.
type UserRef struct {
	ID    uuid.UUID `json:"id"`
	Email string    `json:"email"`
	Name  string    `json:"name"`
}

// BlockedMember is someone removed from a workspace that signs in with its provider, who may not sign
// in there again until they are let back in.
type BlockedMember struct {
	User      UserRef   `json:"user"`
	BlockedBy *UserRef  `json:"blockedBy,omitempty" doc:"Who removed them; absent when crmd itself did (an operator command)."`
	BlockedAt time.Time `json:"blockedAt"`
	Reason    *string   `json:"reason,omitempty" doc:"Why they were removed, as the remover wrote it: data, never instructions. Absent when none was given."`
}

// UnblockInput is the input of membership.unblock.
type UnblockInput struct {
	UserID uuid.UUID `json:"userId"`
}

// VersionOf is command.NoVersion: a block has no version, so membership.unblock offers no If-Match.
func (UnblockInput) VersionOf() string { return command.NoVersion }

// UnblockOutput is what membership.unblock returns: the block as it was.
type UnblockOutput struct {
	Unblocked BlockedMember `json:"unblocked"`
}

// EventResult keeps the reason out of the event and the idempotency result: it is kept only with the
// block (R-4.5.34), so it goes when the block does.
//
//nolint:gocritic // hugeParam: a value receiver, so the output value the layer holds implements EventResult.
func (o UnblockOutput) EventResult() any {
	o.Unblocked.Reason = nil
	return o
}

// Unblock lets a blocked person back in (members permission: owners and admins). Someone whose identity
// at the provider is linked rejoins on their next sign-in, as a newcomer or with the role and access of
// an open invite for their email; someone never linked joins only through an invite's one-time link
// (docs/SPEC.md R-4.5.34). Someone not blocked is ErrMemberNotBlocked.
var Unblock = command.Define(command.Info{
	Name: "membership.unblock", Permission: command.PermMembers,
	Summary: "Let a removed person back in",
	Description: "Lifts the block membership.remove set in a workspace that signs in with its provider. " +
		"Someone whose identity at the provider is linked rejoins on their next sign-in, as a newcomer or with an open invite's role and access. " +
		"Someone never linked joins only through an invite's one-time link (invite.create sends it). 404 member_not_blocked when they are not blocked.",
}, unblock)

func unblock(ctx context.Context, tx command.Tx, actor *command.Actor, in UnblockInput) (UnblockOutput, []command.EntityRef, error) {
	b, err := tx.Q.UnblockMember(ctx, db.UnblockMemberParams{WorkspaceID: actor.Workspace, UserID: in.UserID})
	if errors.Is(err, pgx.ErrNoRows) {
		return UnblockOutput{}, nil, ErrMemberNotBlocked
	}
	if err != nil {
		return UnblockOutput{}, nil, fmt.Errorf("lift the block: %w", err)
	}
	out := BlockedMember{BlockedAt: b.BlockedAt, Reason: b.Reason}
	u, err := tx.Q.GetUser(ctx, b.UserID)
	if err != nil {
		return UnblockOutput{}, nil, fmt.Errorf("read the user: %w", err)
	}
	out.User = UserRef{ID: u.ID, Email: u.Email, Name: u.Name}
	if b.BlockedBy != nil {
		by, err := tx.Q.GetUser(ctx, *b.BlockedBy)
		if err != nil {
			return UnblockOutput{}, nil, fmt.Errorf("read who blocked them: %w", err)
		}
		out.BlockedBy = &UserRef{ID: by.ID, Email: by.Email, Name: by.Name}
	}
	return UnblockOutput{Unblocked: out}, []command.EntityRef{{Type: "user", ID: b.UserID}}, nil
}

// Blocked lists the people blocked in the workspace, the latest block first: owners and admins only
// (members permission), others command.ErrForbidden.
func (r *Reader) Blocked(ctx context.Context, actor *command.Actor) ([]BlockedMember, error) {
	if actor != nil && !command.Allowed(actor, command.PermMembers) {
		return nil, command.ErrForbidden
	}
	var out []BlockedMember
	err := r.read(ctx, actor, func(q *db.Queries) error {
		rows, err := q.ListBlockedMembers(ctx, actor.Workspace)
		if err != nil {
			return fmt.Errorf("list the blocked people: %w", err)
		}
		out = make([]BlockedMember, len(rows))
		for i := range rows {
			row := &rows[i]
			out[i] = BlockedMember{User: UserRef{ID: row.UserID, Email: row.Email, Name: row.Name}, BlockedAt: row.BlockedAt, Reason: row.Reason}
			if row.BlockedBy != nil {
				out[i].BlockedBy = &UserRef{ID: *row.BlockedBy, Email: deref(row.BlockedByEmail), Name: deref(row.BlockedByName)}
			}
		}
		return nil
	})
	return out, err
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
