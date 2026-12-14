package pipeline

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// CreatePipelineInput is the input of pipeline.create.
type CreatePipelineInput struct {
	BusinessLineID uuid.UUID  `json:"businessLineId"`
	Name           string     `json:"name" minLength:"1" maxLength:"100" doc:"Unique among the line's pipelines in use, whatever its case; surrounding spaces are dropped."`
	Template       Template   `json:"template" enum:"consulting,saas_sales,generic,empty" doc:"The stages to start with, named in your language; empty: none"`
	MotionType     MotionType `json:"motionType,omitempty" enum:"consulting,saas_sales,generic" doc:"How deals in the pipeline are valued; the template's own by default, required for the empty template. It never changes."`
}

// BusinessLines is the line the pipeline is created in.
func (in CreatePipelineInput) BusinessLines() []uuid.UUID { return []uuid.UUID{in.BusinessLineID} }

// Validate refuses a blank name, an unknown template or motion type, and the empty template without
// a motion type.
func (in CreatePipelineInput) Validate() error {
	if err := checkName("the name", in.Name); err != nil {
		return err
	}
	if !in.Template.Valid() {
		return command.Invalid(command.CodeInvalidInput, fmt.Sprintf("template %q is not consulting, saas_sales, generic or empty", in.Template))
	}
	if in.MotionType != "" && !in.MotionType.Valid() {
		return command.Invalid(command.CodeInvalidInput, fmt.Sprintf("motion type %q is not consulting, saas_sales or generic", in.MotionType))
	}
	if in.Template == TemplateEmpty && in.MotionType == "" {
		return command.Invalid(command.CodeInvalidInput, "a pipeline from the empty template needs a motion type")
	}
	return nil
}

// CreatePipeline adds a pipeline to a business line that is not archived, from a template whose stage
// names are in the creating person's language.
var CreatePipeline = command.Define(command.Info{
	Name: "pipeline.create", Permission: command.PermSettings,
	Summary:     "Create a pipeline in a business line",
	Description: "The template's stages are named in your language and can be renamed. A workspace without lost reasons gets the usual ones with its first pipeline.",
}, createPipeline)

func createPipeline(ctx context.Context, tx command.Tx, actor *command.Actor, in CreatePipelineInput) (Pipeline, []command.EntityRef, error) {
	if _, err := LockLine(ctx, tx, actor, in.BusinessLineID); err != nil {
		return Pipeline{}, nil, err
	}
	return CreateInLockedLine(ctx, tx, actor, NewPipeline{BusinessLine: in.BusinessLineID, Name: in.Name, Template: in.Template, Motion: in.MotionType})
}

// UpdatePipelineInput is the input of pipeline.update.
type UpdatePipelineInput struct {
	PipelineID uuid.UUID `json:"pipelineId"`
	Name       string    `json:"name" minLength:"1" maxLength:"100" doc:"Unique among the line's pipelines in use, whatever its case; surrounding spaces are dropped."`
}

// Validate refuses a blank or overlong name.
func (in UpdatePipelineInput) Validate() error { return checkName("the name", in.Name) }

// UpdatedPipeline is the answer of pipeline.update and pipeline.archive: the pipeline and what changed.
type UpdatedPipeline struct {
	Pipeline
	Changes []command.Change `json:"changes" nullable:"false"`
}

// UpdatePipeline renames a pipeline (If-Match: the pipeline's version). Its motion type never changes.
var UpdatePipeline = command.Define(command.Info{
	Name: "pipeline.update", Permission: command.PermSettings,
	Summary: "Rename a pipeline",
}, updatePipeline)

func updatePipeline(ctx context.Context, tx command.Tx, actor *command.Actor, in UpdatePipelineInput) (UpdatedPipeline, []command.EntityRef, error) {
	p, err := lockOpenPipeline(ctx, tx, actor, in.PipelineID)
	if err != nil {
		return UpdatedPipeline{}, nil, err
	}
	name := strings.TrimSpace(in.Name)
	changes := command.AddChange(nil, "name", p.Name, name)
	if len(changes) > 0 {
		p, err = tx.Q.RenamePipeline(ctx, db.RenamePipelineParams{WorkspaceID: actor.Workspace, ID: p.ID, Name: name})
		if store.UniqueViolation(err, "pipelines_name") {
			return UpdatedPipeline{}, nil, ErrPipelineNameTaken
		}
		if err != nil {
			return UpdatedPipeline{}, nil, fmt.Errorf("rename the pipeline: %w", err)
		}
	}
	return updatedPipeline(ctx, tx, &p, changes)
}

// ArchivePipelineInput is the input of pipeline.archive.
type ArchivePipelineInput struct {
	PipelineID uuid.UUID `json:"pipelineId"`
}

// ArchivePipeline archives a pipeline: it stays for its deals and reports, and is no longer offered
// for new deals. Archiving an archived pipeline changes nothing.
var ArchivePipeline = command.Define(command.Info{
	Name: "pipeline.archive", Permission: command.PermSettings,
	Summary: "Archive a pipeline",
}, archivePipeline)

func archivePipeline(ctx context.Context, tx command.Tx, actor *command.Actor, in ArchivePipelineInput) (UpdatedPipeline, []command.EntityRef, error) {
	p, err := lockPipeline(ctx, tx, actor, in.PipelineID)
	if err != nil {
		return UpdatedPipeline{}, nil, err
	}
	if p.ArchivedAt != nil {
		return updatedPipeline(ctx, tx, &p, nil)
	}
	p, err = tx.Q.ArchivePipeline(ctx, db.ArchivePipelineParams{WorkspaceID: actor.Workspace, ID: p.ID})
	if err != nil {
		return UpdatedPipeline{}, nil, fmt.Errorf("archive the pipeline: %w", err)
	}
	return updatedPipeline(ctx, tx, &p, []command.Change{{Field: "archivedAt", From: nil, To: p.ArchivedAt}})
}

func updatedPipeline(ctx context.Context, tx command.Tx, p *db.Pipeline, changes []command.Change) (UpdatedPipeline, []command.EntityRef, error) {
	out, err := withStages(ctx, tx, p)
	if err != nil {
		return UpdatedPipeline{}, nil, err
	}
	if changes == nil {
		changes = []command.Change{}
	}
	return UpdatedPipeline{Pipeline: out, Changes: changes}, []command.EntityRef{command.InLine("pipeline", p.ID, p.BusinessLineID)}, nil
}

// withStages is the pipeline with its stages as they are now.
func withStages(ctx context.Context, tx command.Tx, p *db.Pipeline) (Pipeline, error) {
	stages, err := tx.Q.ListStages(ctx, db.ListStagesParams{WorkspaceID: p.WorkspaceID, PipelineIds: []uuid.UUID{p.ID}})
	if err != nil {
		return Pipeline{}, fmt.Errorf("read the stages: %w", err)
	}
	return pipelineFrom(p, stages), nil
}

// lockPipeline locks a pipeline the actor may see, at the version the caller read.
func lockPipeline(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID) (db.Pipeline, error) {
	p, err := lockPipelineAnyVersion(ctx, tx, actor, id)
	if err != nil {
		return db.Pipeline{}, err
	}
	if err := tx.CheckExpectedVersion(p.Version); err != nil {
		return db.Pipeline{}, fmt.Errorf("pipeline %s: %w", id, err)
	}
	return p, nil
}

// lockOpenPipeline is lockPipeline for a command that changes the pipeline: an archived one is refused.
func lockOpenPipeline(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID) (db.Pipeline, error) {
	p, err := lockPipeline(ctx, tx, actor, id)
	if err == nil && p.ArchivedAt != nil {
		return db.Pipeline{}, ErrPipelineArchived
	}
	return p, err
}

// lockPipelineAnyVersion locks a pipeline the actor may see, whatever its version, for a command that
// changes it or its stages (whose If-Match may name another record, a stage). A pipeline of an
// archived line is refused: the line's catalogue does not change until it is restored (R-3.2.1;
// assumed 2026-12-14, not confirmed; docs/assumptions/crm-core.md, review finding server-crm#1).
func lockPipelineAnyVersion(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID) (db.Pipeline, error) {
	p, err := tx.Q.LockPipeline(ctx, db.LockPipelineParams{WorkspaceID: actor.Workspace, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Pipeline{}, ErrPipelineNotFound
	}
	if err != nil {
		return db.Pipeline{}, fmt.Errorf("read the pipeline: %w", err)
	}
	if err := visible(actor, p.BusinessLineID, ErrPipelineNotFound); err != nil {
		return db.Pipeline{}, err
	}
	return p, lineInUse(ctx, tx, actor, p.BusinessLineID)
}
