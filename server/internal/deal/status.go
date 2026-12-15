package deal

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// WinDeal marks an open deal won (If-Match: the deal's version; docs/SPEC.md R-3.6.5).
var WinDeal = command.Define(command.Info{
	Name: "deal.win", Permission: command.PermData,
	Summary:     "Mark a deal won",
	Description: "An open deal only (409 deal_closed for a won or lost one: reopen it first). It leaves the board.",
}, func(ctx context.Context, tx command.Tx, actor *command.Actor, in Target) (UpdatedDeal, []command.EntityRef, error) {
	return closeDeal(ctx, tx, actor, in.DealID, StatusWon, nil, "")
})

// LoseDealInput is the input of deal.lose.
type LoseDealInput struct {
	DealID       uuid.UUID `json:"dealId"`
	LostReasonID uuid.UUID `json:"lostReasonId" doc:"One of the workspace's lost reasons in use (GET /v1/lost-reasons)"`
	Comment      string    `json:"comment,omitempty" maxLength:"1000" doc:"Why, in a few words; surrounding spaces are dropped"`
}

// Validate refuses a comment longer than MaxLostComment, or with a control character other than a
// tab or line break.
func (in LoseDealInput) Validate() error {
	if len([]rune(strings.TrimSpace(in.Comment))) > MaxLostComment {
		return command.Invalid(command.CodeInvalidInput, fmt.Sprintf("the comment is at most %d characters", MaxLostComment))
	}
	if command.HasNonTextControl(in.Comment) {
		return command.Invalid(command.CodeInvalidInput, "the comment holds a control character other than a tab or line break")
	}
	return nil
}

// LoseDeal marks an open deal lost, for one of the workspace's lost reasons (If-Match: the deal's
// version; docs/SPEC.md R-3.6.5, docs/assumptions/crm-core.md#a2).
var LoseDeal = command.Define(command.Info{
	Name: "deal.lose", Permission: command.PermData,
	Summary:     "Mark a deal lost, with a reason",
	Description: "An open deal only (409 deal_closed for a won or lost one: reopen it first). It leaves the board.",
}, func(ctx context.Context, tx command.Tx, actor *command.Actor, in LoseDealInput) (UpdatedDeal, []command.EntityRef, error) {
	r, err := tx.Q.ShareLostReason(ctx, db.ShareLostReasonParams{WorkspaceID: actor.Workspace, ID: in.LostReasonID})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return UpdatedDeal{}, nil, pipeline.ErrLostReasonNotFound
	case err != nil:
		return UpdatedDeal{}, nil, fmt.Errorf("read the lost reason: %w", err)
	case r.ArchivedAt != nil:
		return UpdatedDeal{}, nil, pipeline.ErrLostReasonArchived
	}
	return closeDeal(ctx, tx, actor, in.DealID, StatusLost, &r.ID, strings.TrimSpace(in.Comment))
})

// closeDeal wins or loses an open deal.
func closeDeal(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID, status Status, reason *uuid.UUID, comment string) (UpdatedDeal, []command.EntityRef, error) {
	d, _, err := lockDeal(ctx, tx, actor, id, false)
	if err != nil {
		return UpdatedDeal{}, nil, err
	}
	if d.Status != string(StatusOpen) {
		return UpdatedDeal{}, nil, ErrDealClosed
	}
	return setStatus(ctx, tx, actor, &d, status, d.Rank, reason, comment)
}

// setStatus gives the deal the status (at the rank), answering what changed.
func setStatus(ctx context.Context, tx command.Tx, actor *command.Actor, d *db.Deal, status Status, rank string, reason *uuid.UUID, comment string) (UpdatedDeal, []command.EntityRef, error) {
	next, err := tx.Q.SetDealStatus(ctx, db.SetDealStatusParams{
		WorkspaceID: actor.Workspace, ID: d.ID, Status: string(status), Rank: rank, LostReasonID: reason, LostComment: comment,
	})
	if err != nil {
		return UpdatedDeal{}, nil, fmt.Errorf("set the deal's status: %w", err)
	}
	changes := command.AddChange(nil, "status", d.Status, next.Status)
	changes = command.AddIDChange(changes, "lostReasonId", d.LostReasonID, next.LostReasonID)
	changes = command.AddChange(changes, "lostComment", d.LostComment, next.LostComment)
	changes = command.AddChange(changes, "rank", d.Rank, next.Rank)
	out, err := load(ctx, tx.Q, actor.Workspace, &next)
	if err != nil {
		return UpdatedDeal{}, nil, err
	}
	return UpdatedDeal{Deal: out, Changes: command.NonNil(changes)}, out.refs(), nil
}

// ReopenDeal opens a won or lost deal again, at the top of its stage's column (If-Match: the deal's
// version; docs/SPEC.md R-3.6.5). Reopening an open deal changes nothing.
var ReopenDeal = command.Define(command.Info{
	Name: "deal.reopen", Permission: command.PermData,
	Summary: "Reopen a won or lost deal",
}, func(ctx context.Context, tx command.Tx, actor *command.Actor, in Target) (UpdatedDeal, []command.EntityRef, error) {
	d, _, err := lockDeal(ctx, tx, actor, in.DealID, false)
	if err != nil {
		return UpdatedDeal{}, nil, err
	}
	if d.Status == string(StatusOpen) {
		return unchanged(ctx, tx, actor, &d)
	}
	rank, err := place(ctx, tx, actor, d.StageID, d.ID, Position{})
	if err != nil {
		return UpdatedDeal{}, nil, err
	}
	return setStatus(ctx, tx, actor, &d, StatusOpen, rank, nil, "")
})

// unchanged answers the deal as it is, with no changes.
func unchanged(ctx context.Context, tx command.Tx, actor *command.Actor, d *db.Deal) (UpdatedDeal, []command.EntityRef, error) {
	out, err := load(ctx, tx.Q, actor.Workspace, d)
	if err != nil {
		return UpdatedDeal{}, nil, err
	}
	return UpdatedDeal{Deal: out, Changes: []command.Change{}}, out.refs(), nil
}

// DeleteDeal deletes a deal softly: it leaves the board and the lists, its page still shows it, and
// nothing else is deleted (If-Match: the deal's version; docs/SPEC.md R-3.6.6). Deleting a deleted
// deal changes nothing.
var DeleteDeal = command.Define(command.Info{
	Name: "deal.delete", Permission: command.PermData,
	Summary: "Delete a deal",
}, func(ctx context.Context, tx command.Tx, actor *command.Actor, in Target) (UpdatedDeal, []command.EntityRef, error) {
	return setDeleted(ctx, tx, actor, in.DealID, true)
})

// RestoreDeal brings a deleted deal back, an open one at the top of its stage's column (If-Match: the
// deal's version). Restoring a deal in use changes nothing.
var RestoreDeal = command.Define(command.Info{
	Name: "deal.restore", Permission: command.PermData,
	Summary: "Restore a deleted deal",
}, func(ctx context.Context, tx command.Tx, actor *command.Actor, in Target) (UpdatedDeal, []command.EntityRef, error) {
	return setDeleted(ctx, tx, actor, in.DealID, false)
})

func setDeleted(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID, deleted bool) (UpdatedDeal, []command.EntityRef, error) {
	d, _, err := lockDeal(ctx, tx, actor, id, true)
	if err != nil {
		return UpdatedDeal{}, nil, err
	}
	if (d.DeletedAt != nil) == deleted {
		return unchanged(ctx, tx, actor, &d)
	}
	rank := d.Rank
	if !deleted && d.Status == string(StatusOpen) {
		if rank, err = place(ctx, tx, actor, d.StageID, d.ID, Position{}); err != nil {
			return UpdatedDeal{}, nil, err
		}
	}
	next, err := tx.Q.SetDealDeleted(ctx, db.SetDealDeletedParams{WorkspaceID: actor.Workspace, ID: d.ID, Deleted: deleted, Rank: rank})
	if err != nil {
		return UpdatedDeal{}, nil, fmt.Errorf("delete or restore the deal: %w", err)
	}
	out, err := load(ctx, tx.Q, actor.Workspace, &next)
	if err != nil {
		return UpdatedDeal{}, nil, err
	}
	changes := contact.DeletedChange(d.DeletedAt, next.DeletedAt)
	return UpdatedDeal{Deal: out, Changes: command.AddChange(changes, "rank", d.Rank, next.Rank)}, out.refs(), nil
}
