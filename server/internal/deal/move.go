package deal

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// Position is where a deal goes in its board column: right after one open deal of the stage, or
// right before one; neither: first (docs/assumptions/crm-core.md#a6).
type Position struct {
	AfterDealID  *uuid.UUID `json:"afterDealId,omitempty" doc:"The open deal of the stage it comes right after (the card above it); wins over beforeDealId"`
	BeforeDealID *uuid.UUID `json:"beforeDealId,omitempty" doc:"The open deal of the stage it comes right before (the card below it)"`
}

// errNotInColumn is a neighbour that is not an open deal of the stage.
var errNotInColumn = command.Invalid(command.CodeInvalidInput, "afterDealId and beforeDealId name open deals of the stage the deal goes to")

// place is the rank of the deal at pos in the stage's column (the deal itself left out of the
// column), holding the column's lock until the transaction ends. When the key would be longer than
// MaxRankLen, the column is rebalanced: its other deals get new keys (docs/SPEC.md R-3.6.4).
func place(ctx context.Context, tx command.Tx, actor *command.Actor, stage, deal uuid.UUID, pos Position) (string, error) {
	if err := tx.Q.LockDealColumn(ctx, db.LockDealColumnParams{WorkspaceID: actor.Workspace, StageID: stage}); err != nil {
		return "", fmt.Errorf("lock the column: %w", err)
	}
	rows, err := tx.Q.ColumnRanks(ctx, db.ColumnRanksParams{WorkspaceID: actor.Workspace, StageID: stage})
	if err != nil {
		return "", fmt.Errorf("read the column: %w", err)
	}
	rows = slices.DeleteFunc(rows, func(r db.ColumnRanksRow) bool { return r.ID == deal })
	find := func(id uuid.UUID) int {
		return slices.IndexFunc(rows, func(r db.ColumnRanksRow) bool { return r.ID == id })
	}
	at := 0
	switch {
	case pos.AfterDealID != nil:
		if at = find(*pos.AfterDealID) + 1; at == 0 {
			return "", errNotInColumn
		}
	case pos.BeforeDealID != nil:
		if at = find(*pos.BeforeDealID); at < 0 {
			return "", errNotInColumn
		}
	}
	lo, hi := "", ""
	if at > 0 {
		lo = rows[at-1].Rank
	}
	if at < len(rows) {
		hi = rows[at].Rank
	}
	if key, berr := Between(lo, hi); berr == nil && len(key) <= MaxRankLen {
		return key, nil
	}
	ids := make([]uuid.UUID, len(rows))
	for i := range rows {
		ids[i] = rows[i].ID
	}
	keys := Spread(len(rows) + 1)
	mine := keys[at]
	keys = slices.Delete(keys, at, at+1)
	err = tx.Q.SetDealRanks(ctx, db.SetDealRanksParams{WorkspaceID: actor.Workspace, Ids: ids, Ranks: keys})
	if err != nil {
		return "", fmt.Errorf("rebalance the column: %w", err)
	}
	return mine, nil
}

// MoveDealInput is the input of deal.move.
type MoveDealInput struct {
	DealID  uuid.UUID `json:"dealId"`
	StageID uuid.UUID `json:"stageId" doc:"The stage it goes to: its own (to reorder it), another of its pipeline, or one of another pipeline of the same business line and motion type"`
	Position
}

// MoveDealCommand moves an open deal to a stage, at a place in the stage's column (If-Match: the
// deal's version; docs/SPEC.md R-3.6.3).
var MoveDealCommand = command.Define(command.Info{
	Name: "deal.move", Permission: command.PermData,
	Summary:     "Move a deal to a stage, or to another place in its column",
	Description: "Moving it to the stage it is in only reorders the column. Another pipeline must be of the deal's business line and motion type (422 pipeline_motion_mismatch). A won or lost deal is moved only after deal.reopen (409 deal_closed).",
}, moveDeal)

func moveDeal(ctx context.Context, tx command.Tx, actor *command.Actor, in MoveDealInput) (UpdatedDeal, []command.EntityRef, error) {
	target, err := tx.Q.GetStage(ctx, db.GetStageParams{WorkspaceID: actor.Workspace, ID: in.StageID})
	if errors.Is(err, pgx.ErrNoRows) {
		return UpdatedDeal{}, nil, pipeline.ErrStageNotFound
	}
	if err != nil {
		return UpdatedDeal{}, nil, fmt.Errorf("read the stage: %w", err)
	}
	tp, err := tx.Q.GetPipeline(ctx, db.GetPipelineParams{WorkspaceID: actor.Workspace, ID: target.PipelineID})
	if err != nil {
		return UpdatedDeal{}, nil, fmt.Errorf("read the stage's pipeline: %w", err)
	}
	if !actor.CanAccessLine(tp.BusinessLineID) {
		return UpdatedDeal{}, nil, pipeline.ErrStageNotFound
	}
	d, shared, err := lockDeal(ctx, tx, actor, in.DealID, false, tp.ID)
	switch {
	case err != nil:
		return UpdatedDeal{}, nil, err
	case tp.BusinessLineID != d.BusinessLineID || tp.MotionType != d.MotionType:
		return UpdatedDeal{}, nil, ErrPipelineMotionMismatch
	case shared[tp.ID].ArchivedAt != nil:
		return UpdatedDeal{}, nil, pipeline.ErrPipelineArchived
	case d.Status != string(StatusOpen):
		return UpdatedDeal{}, nil, ErrDealClosed
	}
	// Read the stage again now that its pipeline is share-locked: a stage.delete may have deleted it
	// between the first read and the lock.
	tpLocked := shared[tp.ID]
	if target, err = stageOf(ctx, tx, actor, &tpLocked, in.StageID); err != nil {
		return UpdatedDeal{}, nil, err
	}
	rank, err := place(ctx, tx, actor, target.ID, d.ID, in.Position)
	if err != nil {
		return UpdatedDeal{}, nil, err
	}
	moved, err := tx.Q.MoveDeal(ctx, db.MoveDealParams{WorkspaceID: actor.Workspace, ID: d.ID, PipelineID: tp.ID, StageID: target.ID, Rank: rank})
	if err != nil {
		return UpdatedDeal{}, nil, fmt.Errorf("move the deal: %w", err)
	}
	if moved.StageID != d.StageID {
		err = stageChange(ctx, tx, actor, &d.StageID, moved.StageID, d.ID)
		if err != nil {
			return UpdatedDeal{}, nil, err
		}
	}
	changes := command.AddChange(nil, "pipelineId", d.PipelineID, moved.PipelineID)
	changes = command.AddChange(changes, "stageId", d.StageID, moved.StageID)
	changes = command.AddChange(changes, "rank", d.Rank, moved.Rank)
	out, err := load(ctx, tx.Q, actor.Workspace, &moved)
	if err != nil {
		return UpdatedDeal{}, nil, err
	}
	return UpdatedDeal{Deal: out, Changes: command.NonNil(changes)}, out.refs(), nil
}

// MoveStageDeals moves every deal of stage from (closed and deleted ones too) to stage to of the same
// pipeline, in the command's transaction: stage.delete with moveDealsTo (pipeline.StageDealsMover).
// The moved deals enter the stage now, with their stage changes recorded, and their open ones come
// after the column's own deals, in the order they had.
func MoveStageDeals(ctx context.Context, tx command.Tx, actor *command.Actor, from, to uuid.UUID) error {
	if err := tx.Q.LockDealColumn(ctx, db.LockDealColumnParams{WorkspaceID: actor.Workspace, StageID: to}); err != nil {
		return fmt.Errorf("lock the column: %w", err)
	}
	moved, err := tx.Q.MoveStageDeals(ctx, db.MoveStageDealsParams{WorkspaceID: actor.Workspace, FromStageID: from, ToStageID: to})
	if err != nil || len(moved) == 0 {
		return wrap("move the stage's deals", err)
	}
	ids := make([]uuid.UUID, len(moved))
	for i := range moved {
		ids[i] = moved[i].ID
	}
	err = stageChange(ctx, tx, actor, &from, to, ids...)
	if err != nil {
		return err
	}
	column, err := tx.Q.ColumnRanks(ctx, db.ColumnRanksParams{WorkspaceID: actor.Workspace, StageID: to})
	if err != nil {
		return fmt.Errorf("read the column: %w", err)
	}
	// The column's own deals first, then the moved ones; each part keeps its order (ColumnRanks
	// sorts by rank, which each part's keys follow).
	isMoved := func(r db.ColumnRanksRow) bool { return slices.Contains(ids, r.ID) }
	order := slices.DeleteFunc(slices.Clone(column), isMoved)
	for _, r := range column {
		if isMoved(r) {
			order = append(order, r)
		}
	}
	ordered := make([]uuid.UUID, len(order))
	for i := range order {
		ordered[i] = order[i].ID
	}
	err = tx.Q.SetDealRanks(ctx, db.SetDealRanksParams{WorkspaceID: actor.Workspace, Ids: ordered, Ranks: Spread(len(ordered))})
	return wrap("rank the moved deals", err)
}

// wrap is err with context, or nil.
func wrap(what string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", what, err)
}
