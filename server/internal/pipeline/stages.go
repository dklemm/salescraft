package pipeline

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// MaxReorder is the most ids a reorder command names.
const MaxReorder = 1000

// CreateStageInput is the input of stage.create.
type CreateStageInput struct {
	PipelineID     uuid.UUID `json:"pipelineId"`
	Name           string    `json:"name" minLength:"1" maxLength:"100" doc:"Unique in the pipeline, whatever its case; surrounding spaces are dropped."`
	WinProbability int       `json:"winProbability" minimum:"0" maximum:"100" doc:"The default chance, in percent, that a deal in this stage is won"`
	RottingDays    int       `json:"rottingDays,omitempty" minimum:"0" maximum:"365" doc:"Days without a touch after which a deal in this stage rots; 0 or absent: never"`
}

// VersionOf is the pipeline: If-Match carries the version of the pipeline the stage is added to.
func (CreateStageInput) VersionOf() string { return "pipeline" }

// Validate refuses a blank name and numbers out of range.
func (in CreateStageInput) Validate() error {
	if err := checkName("the name", in.Name); err != nil {
		return err
	}
	return checkStageNumbers(&in.WinProbability, &in.RottingDays)
}

// StageCreated is the answer of stage.create: the new stage, and its pipeline with every stage.
type StageCreated struct {
	Stage    Stage    `json:"stage"`
	Pipeline Pipeline `json:"pipeline"`
}

// CreateStage adds a stage at the end of a pipeline that is not archived (If-Match: the pipeline's
// version).
var CreateStage = command.Define(command.Info{
	Name: "stage.create", Permission: command.PermSettings,
	Summary: "Add a stage at the end of a pipeline",
}, createStage)

func createStage(ctx context.Context, tx command.Tx, actor *command.Actor, in CreateStageInput) (StageCreated, []command.EntityRef, error) {
	p, err := lockOpenPipeline(ctx, tx, actor, in.PipelineID)
	if err != nil {
		return StageCreated{}, nil, err
	}
	s, err := insertStage(ctx, tx, &p, in.Name, in.WinProbability, in.RottingDays)
	if err != nil {
		return StageCreated{}, nil, err
	}
	out, refs, err := touched(ctx, tx, &p, s.ID)
	return StageCreated{Stage: stageFrom(&s), Pipeline: out}, refs, err
}

// insertStage adds a stage at the end of the locked pipeline.
func insertStage(ctx context.Context, tx command.Tx, p *db.Pipeline, name string, winProbability, rottingDays int) (db.Stage, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return db.Stage{}, fmt.Errorf("stage id: %w", err)
	}
	s, err := tx.Q.CreateStage(ctx, db.CreateStageParams{
		WorkspaceID: p.WorkspaceID, ID: id, PipelineID: p.ID, Name: strings.TrimSpace(name),
		WinProbability: int16(winProbability), //nolint:gosec // checked to be 0-100
		RottingDays:    rottingDaysParam(rottingDays),
	})
	if store.UniqueViolation(err, "stages_name") {
		return db.Stage{}, ErrStageNameTaken
	}
	if err != nil {
		return db.Stage{}, fmt.Errorf("create the stage: %w", err)
	}
	return s, nil
}

// touched gives the pipeline a new version after its stages changed, and answers it with its stages
// and the references of the pipeline and the stage.
func touched(ctx context.Context, tx command.Tx, p *db.Pipeline, stage uuid.UUID) (Pipeline, []command.EntityRef, error) {
	np, err := tx.Q.TouchPipeline(ctx, db.TouchPipelineParams{WorkspaceID: p.WorkspaceID, ID: p.ID})
	if err != nil {
		return Pipeline{}, nil, fmt.Errorf("version the pipeline: %w", err)
	}
	out, err := withStages(ctx, tx, &np)
	refs := []command.EntityRef{command.InLine("pipeline", np.ID, np.BusinessLineID)}
	if stage != uuid.Nil {
		refs = append(refs, command.InLine("stage", stage, np.BusinessLineID))
	}
	return out, refs, err
}

// UpdateStageInput is the input of stage.update: the fields given change, the others stay.
type UpdateStageInput struct {
	StageID        uuid.UUID `json:"stageId"`
	Name           *string   `json:"name,omitempty" minLength:"1" maxLength:"100" doc:"Unique in the pipeline, whatever its case; surrounding spaces are dropped."`
	WinProbability *int      `json:"winProbability,omitempty" minimum:"0" maximum:"100"`
	RottingDays    *int      `json:"rottingDays,omitempty" minimum:"0" maximum:"365" doc:"0: deals in this stage never rot"`
}

// VersionOf is the stage: If-Match carries the stage's version, not its pipeline's.
func (UpdateStageInput) VersionOf() string { return "stage" }

// Validate refuses a blank name and numbers out of range.
func (in UpdateStageInput) Validate() error {
	if in.Name != nil {
		if err := checkName("the name", *in.Name); err != nil {
			return err
		}
	}
	return checkStageNumbers(in.WinProbability, in.RottingDays)
}

// UpdatedStage is the answer of stage.update: the stage and what changed.
type UpdatedStage struct {
	Stage
	Changes []command.Change `json:"changes" nullable:"false"`
}

// UpdateStage renames a stage or changes its win probability or rotting threshold (If-Match: the
// stage's version). Deals already in the stage take the new values from then on. A change raises the
// pipeline's version too, as every change to its stages does (R-3.2.6).
var UpdateStage = command.Define(command.Info{
	Name: "stage.update", Permission: command.PermSettings,
	Summary: "Change a stage",
}, updateStage)

func updateStage(ctx context.Context, tx command.Tx, actor *command.Actor, in UpdateStageInput) (UpdatedStage, []command.EntityRef, error) {
	s, p, err := lockStage(ctx, tx, actor, in.StageID)
	if err != nil {
		return UpdatedStage{}, nil, err
	}
	before := stageFrom(&s)
	after := before
	if in.Name != nil {
		after.Name = strings.TrimSpace(*in.Name)
	}
	if in.WinProbability != nil {
		after.WinProbability = *in.WinProbability
	}
	if in.RottingDays != nil {
		after.RottingDays = *in.RottingDays
	}
	changes := command.AddChange([]command.Change{}, "name", before.Name, after.Name)
	changes = command.AddChange(changes, "winProbability", before.WinProbability, after.WinProbability)
	changes = command.AddChange(changes, "rottingDays", before.RottingDays, after.RottingDays)
	if len(changes) > 0 {
		s, err = tx.Q.UpdateStage(ctx, db.UpdateStageParams{
			WorkspaceID: actor.Workspace, ID: s.ID, Name: after.Name,
			WinProbability: int16(after.WinProbability), //nolint:gosec // checked to be 0-100
			RottingDays:    rottingDaysParam(after.RottingDays),
		})
		if store.UniqueViolation(err, "stages_name") {
			return UpdatedStage{}, nil, ErrStageNameTaken
		}
		if err != nil {
			return UpdatedStage{}, nil, fmt.Errorf("update the stage: %w", err)
		}
		if _, err = tx.Q.TouchPipeline(ctx, db.TouchPipelineParams{WorkspaceID: p.WorkspaceID, ID: p.ID}); err != nil {
			return UpdatedStage{}, nil, fmt.Errorf("version the pipeline: %w", err)
		}
	}
	return UpdatedStage{Stage: stageFrom(&s), Changes: changes}, []command.EntityRef{command.InLine("stage", s.ID, p.BusinessLineID)}, nil
}

// ReorderStagesInput is the input of stage.reorder.
type ReorderStagesInput struct {
	PipelineID uuid.UUID   `json:"pipelineId"`
	StageIDs   []uuid.UUID `json:"stageIds" minItems:"1" maxItems:"1000" nullable:"false" doc:"Every stage of the pipeline, each once, in the new order"`
}

// VersionOf is the pipeline: If-Match carries the version of the pipeline whose stages are reordered.
func (ReorderStagesInput) VersionOf() string { return "pipeline" }

// Validate refuses an id named twice.
func (in ReorderStagesInput) Validate() error {
	if len(in.StageIDs) == 0 || len(in.StageIDs) > MaxReorder {
		return command.Invalid(command.CodeInvalidInput, fmt.Sprintf("name 1 to %d stages", MaxReorder))
	}
	return checkIDList("stageIds", in.StageIDs)
}

// ReorderStages puts a pipeline's stages in a new order (If-Match: the pipeline's version).
var ReorderStages = command.Define(command.Info{
	Name: "stage.reorder", Permission: command.PermSettings,
	Summary: "Reorder a pipeline's stages",
}, reorderStages)

func reorderStages(ctx context.Context, tx command.Tx, actor *command.Actor, in ReorderStagesInput) (Pipeline, []command.EntityRef, error) {
	p, err := lockOpenPipeline(ctx, tx, actor, in.PipelineID)
	if err != nil {
		return Pipeline{}, nil, err
	}
	stages, err := tx.Q.ListStages(ctx, db.ListStagesParams{WorkspaceID: actor.Workspace, PipelineIds: []uuid.UUID{p.ID}})
	if err != nil {
		return Pipeline{}, nil, fmt.Errorf("read the stages: %w", err)
	}
	ids := make([]uuid.UUID, len(stages))
	for i := range stages {
		ids[i] = stages[i].ID
	}
	if !sameSet(ids, in.StageIDs) {
		return Pipeline{}, nil, command.Invalid(command.CodeInvalidInput, "stageIds must name every stage of the pipeline, and only those")
	}
	err = tx.Q.ReorderStages(ctx, db.ReorderStagesParams{WorkspaceID: actor.Workspace, PipelineID: p.ID, Ids: in.StageIDs})
	if err != nil {
		return Pipeline{}, nil, fmt.Errorf("reorder the stages: %w", err)
	}
	return touched(ctx, tx, &p, uuid.Nil)
}

// sameSet reports whether a and b hold the same ids (neither has one twice).
func sameSet(a, b []uuid.UUID) bool {
	if len(a) != len(b) {
		return false
	}
	for _, id := range b {
		if !slices.Contains(a, id) {
			return false
		}
	}
	return true
}

// DeleteStageInput is the input of stage.delete.
type DeleteStageInput struct {
	StageID     uuid.UUID  `json:"stageId"`
	MoveDealsTo *uuid.UUID `json:"moveDealsTo,omitempty" doc:"Another stage of the same pipeline that the stage's deals move to; required when it holds deals"`
}

// VersionOf is the stage: If-Match carries the version of the stage deleted.
func (DeleteStageInput) VersionOf() string { return "stage" }

// Validate refuses moving the deals to the stage being deleted.
func (in DeleteStageInput) Validate() error {
	if in.MoveDealsTo != nil && *in.MoveDealsTo == in.StageID {
		return command.Invalid(command.CodeInvalidInput, "moveDealsTo must be another stage")
	}
	return nil
}

// StageDealsMover moves every deal in stage from to stage to, another stage of the same pipeline, in
// the command's transaction. The deals feature provides it (app.Commands); until it exists no stage
// holds deals.
type StageDealsMover func(ctx context.Context, tx command.Tx, actor *command.Actor, from, to uuid.UUID) error

// deleteStageCommand is stage.delete, moving deals with moveDeals.
func deleteStageCommand(moveDeals StageDealsMover) *command.Def[DeleteStageInput, Pipeline] {
	return command.Define(command.Info{
		Name: "stage.delete", Permission: command.PermSettings,
		Summary:     "Delete a stage",
		Description: "A stage that holds deals is deleted only with moveDealsTo, another stage of the same pipeline its deals move to (409 stage_has_deals otherwise).",
	}, func(ctx context.Context, tx command.Tx, actor *command.Actor, in DeleteStageInput) (Pipeline, []command.EntityRef, error) {
		return deleteStage(ctx, tx, actor, in, moveDeals)
	})
}

func deleteStage(ctx context.Context, tx command.Tx, actor *command.Actor, in DeleteStageInput, moveDeals StageDealsMover) (Pipeline, []command.EntityRef, error) {
	s, p, err := lockStage(ctx, tx, actor, in.StageID)
	if err != nil {
		return Pipeline{}, nil, err
	}
	if in.MoveDealsTo != nil {
		err = moveStageDeals(ctx, tx, actor, &s, *in.MoveDealsTo, moveDeals)
	}
	if err != nil {
		return Pipeline{}, nil, err
	}
	err = tx.Q.DeleteStage(ctx, db.DeleteStageParams{WorkspaceID: actor.Workspace, ID: s.ID})
	if store.ForeignKeyViolation(err, "") {
		return Pipeline{}, nil, ErrStageHasDeals
	}
	if err != nil {
		return Pipeline{}, nil, fmt.Errorf("delete the stage: %w", err)
	}
	return touched(ctx, tx, &p, s.ID)
}

// moveStageDeals moves the deals of stage from to stage to, which must be another stage of its pipeline.
func moveStageDeals(ctx context.Context, tx command.Tx, actor *command.Actor, from *db.Stage, to uuid.UUID, moveDeals StageDealsMover) error {
	target, err := tx.Q.LockStage(ctx, db.LockStageParams{WorkspaceID: actor.Workspace, ID: to})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && target.PipelineID != from.PipelineID) {
		return command.Invalid(command.CodeInvalidInput, "moveDealsTo must be another stage of the same pipeline")
	}
	if err != nil {
		return fmt.Errorf("read the stage the deals move to: %w", err)
	}
	if moveDeals == nil {
		return nil
	}
	if err := moveDeals(ctx, tx, actor, from.ID, target.ID); err != nil {
		return fmt.Errorf("move the stage's deals: %w", err)
	}
	return nil
}

// lockStage locks a stage the actor may see, at the version the caller read, and before it its
// pipeline, which must not be archived.
func lockStage(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID) (db.Stage, db.Pipeline, error) {
	pipelineID, err := tx.Q.GetStagePipeline(ctx, db.GetStagePipelineParams{WorkspaceID: actor.Workspace, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Stage{}, db.Pipeline{}, ErrStageNotFound
	}
	if err != nil {
		return db.Stage{}, db.Pipeline{}, fmt.Errorf("read the stage's pipeline: %w", err)
	}
	p, err := lockPipelineAnyVersion(ctx, tx, actor, pipelineID)
	if errors.Is(err, ErrPipelineNotFound) {
		return db.Stage{}, db.Pipeline{}, ErrStageNotFound
	}
	if err != nil {
		return db.Stage{}, db.Pipeline{}, err
	}
	if p.ArchivedAt != nil {
		return db.Stage{}, db.Pipeline{}, ErrPipelineArchived
	}
	s, err := tx.Q.LockStage(ctx, db.LockStageParams{WorkspaceID: actor.Workspace, ID: id})
	if errors.Is(err, pgx.ErrNoRows) { // deleted meanwhile
		return db.Stage{}, db.Pipeline{}, ErrStageNotFound
	}
	if err != nil {
		return db.Stage{}, db.Pipeline{}, fmt.Errorf("read the stage: %w", err)
	}
	if err := tx.CheckExpectedVersion(s.Version); err != nil {
		return db.Stage{}, db.Pipeline{}, fmt.Errorf("stage %s: %w", id, err)
	}
	return s, p, nil
}
