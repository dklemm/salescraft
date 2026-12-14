// Package pipeline is the catalogue of the CRM core (docs/SPEC.md §3.2, §3.6): the products of a
// business line, its pipelines with their motion type and stages, and the workspace's lost reasons.
// It holds their commands (all with the settings permission: owners and admins), the pipeline
// templates with their stage names in every locale, and the queries that read the catalogue.
//
// Archived products, pipelines and lost reasons stay for the records that name them, and cannot be
// changed; a stage is deleted, and one that still holds deals cannot be until they are moved
// (StageDealsMover).
package pipeline

import (
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// MaxName is the longest name of a product, pipeline or stage, or label of a lost reason, in characters.
const MaxName = 100

// MaxRottingDays is the longest rotting threshold of a stage, in days.
const MaxRottingDays = 365

// MotionType decides a deal's fields and how its value is computed (docs/SPEC.md §3.4). A pipeline's
// motion type never changes.
type MotionType string

// The motion types.
const (
	MotionConsulting MotionType = "consulting"
	MotionSaaSSales  MotionType = "saas_sales"
	MotionGeneric    MotionType = "generic"
)

// MotionTypes are every motion type.
var MotionTypes = []MotionType{MotionConsulting, MotionSaaSSales, MotionGeneric}

// Valid reports whether m is one of MotionTypes.
func (m MotionType) Valid() bool { return slices.Contains(MotionTypes, m) }

// The expected outcomes of this package's commands (docs/SPEC.md §5.3).
var (
	ErrBusinessLineNotFound = command.NotFound("business_line_not_found", "no such business line in this workspace")
	// ErrBusinessLineArchived: the line is archived; restore it first.
	ErrBusinessLineArchived = &command.Error{Kind: command.KindConflict, Code: "business_line_archived", Detail: "the business line is archived; restore it first"}

	ErrProductNotFound  = command.NotFound("product_not_found", "no such product in this workspace")
	ErrProductNameTaken = &command.Error{Kind: command.KindConflict, Code: "product_name_taken", Detail: "another product of the business line has this name"}
	ErrProductArchived  = &command.Error{Kind: command.KindConflict, Code: "product_archived", Detail: "the product is archived"}

	ErrPipelineNotFound  = command.NotFound("pipeline_not_found", "no such pipeline in this workspace")
	ErrPipelineNameTaken = &command.Error{Kind: command.KindConflict, Code: "pipeline_name_taken", Detail: "another pipeline of the business line has this name"}
	ErrPipelineArchived  = &command.Error{Kind: command.KindConflict, Code: "pipeline_archived", Detail: "the pipeline is archived"}

	ErrStageNotFound  = command.NotFound("stage_not_found", "no such stage in this workspace")
	ErrStageNameTaken = &command.Error{Kind: command.KindConflict, Code: "stage_name_taken", Detail: "another stage of the pipeline has this name"}
	// ErrStageHasDeals: deals are still in the stage; name the stage they move to (moveDealsTo).
	ErrStageHasDeals = &command.Error{Kind: command.KindConflict, Code: "stage_has_deals", Detail: "deals are in this stage: choose the stage they move to"}

	ErrLostReasonNotFound   = command.NotFound("lost_reason_not_found", "no such lost reason in this workspace")
	ErrLostReasonLabelTaken = &command.Error{Kind: command.KindConflict, Code: "lost_reason_label_taken", Detail: "another lost reason has this label"}
	ErrLostReasonArchived   = &command.Error{Kind: command.KindConflict, Code: "lost_reason_archived", Detail: "the lost reason is archived"}
)

// Product is a product as the API shows it.
type Product struct {
	ID             uuid.UUID  `json:"id"`
	BusinessLineID uuid.UUID  `json:"businessLineId"`
	Name           string     `json:"name"`
	Version        int64      `json:"version"`
	CreatedAt      time.Time  `json:"createdAt"`
	ArchivedAt     *time.Time `json:"archivedAt,omitempty" doc:"When the product was archived; absent while it is in use"`
}

func productFrom(p *db.Product) Product {
	return Product{ID: p.ID, BusinessLineID: p.BusinessLineID, Name: p.Name, Version: p.Version, CreatedAt: p.CreatedAt, ArchivedAt: p.ArchivedAt}
}

// Stage is a stage as the API shows it.
type Stage struct {
	ID             uuid.UUID `json:"id"`
	PipelineID     uuid.UUID `json:"pipelineId"`
	Name           string    `json:"name"`
	Position       int       `json:"position" minimum:"1" doc:"1 for the first stage of the pipeline"`
	WinProbability int       `json:"winProbability" minimum:"0" maximum:"100" doc:"The default chance, in percent, that a deal in this stage is won"`
	RottingDays    int       `json:"rottingDays" minimum:"0" maximum:"365" doc:"Days without a touch after which a deal in this stage rots; 0: never"`
	Version        int64     `json:"version"`
}

func stageFrom(s *db.Stage) Stage {
	rotting := 0
	if s.RottingDays != nil {
		rotting = int(*s.RottingDays)
	}
	return Stage{
		ID: s.ID, PipelineID: s.PipelineID, Name: s.Name, Position: int(s.Position),
		WinProbability: int(s.WinProbability), RottingDays: rotting, Version: s.Version,
	}
}

// Pipeline is a pipeline with its stages, in order, as the API shows it.
type Pipeline struct {
	ID             uuid.UUID  `json:"id"`
	BusinessLineID uuid.UUID  `json:"businessLineId"`
	Name           string     `json:"name"`
	MotionType     MotionType `json:"motionType" enum:"consulting,saas_sales,generic"`
	Position       int        `json:"position" minimum:"1" doc:"1 for the line's first pipeline"`
	Version        int64      `json:"version" doc:"Changes with the pipeline and when its stages are added, removed or reordered"`
	CreatedAt      time.Time  `json:"createdAt"`
	ArchivedAt     *time.Time `json:"archivedAt,omitempty" doc:"When the pipeline was archived; absent while it is in use"`
	Stages         []Stage    `json:"stages" nullable:"false"`
}

func pipelineFrom(p *db.Pipeline, stages []db.Stage) Pipeline {
	out := Pipeline{
		ID: p.ID, BusinessLineID: p.BusinessLineID, Name: p.Name, MotionType: MotionType(p.MotionType),
		Position: int(p.Position), Version: p.Version, CreatedAt: p.CreatedAt, ArchivedAt: p.ArchivedAt,
		Stages: make([]Stage, 0, len(stages)),
	}
	for i := range stages {
		out.Stages = append(out.Stages, stageFrom(&stages[i]))
	}
	return out
}

// LostReason is a lost reason as the API shows it.
type LostReason struct {
	ID         uuid.UUID  `json:"id"`
	Label      string     `json:"label"`
	Position   int        `json:"position" minimum:"1"`
	Version    int64      `json:"version"`
	CreatedAt  time.Time  `json:"createdAt"`
	ArchivedAt *time.Time `json:"archivedAt,omitempty" doc:"When the reason was archived; absent while it is offered"`
}

func lostReasonFrom(r *db.LostReason) LostReason {
	return LostReason{ID: r.ID, Label: r.Label, Position: int(r.Position), Version: r.Version, CreatedAt: r.CreatedAt, ArchivedAt: r.ArchivedAt}
}

// checkName refuses a name that is blank or longer than MaxName characters.
func checkName(what, name string) error {
	if err := command.CheckName(what, name, MaxName); err != nil {
		return fmt.Errorf("check %s: %w", what, err)
	}
	return nil
}

// checkStageNumbers refuses a win probability outside 0-100 or a rotting threshold outside 0-365.
func checkStageNumbers(winProbability, rottingDays *int) error {
	if winProbability != nil && (*winProbability < 0 || *winProbability > 100) {
		return command.Invalid(command.CodeInvalidInput, "the win probability is a percentage from 0 to 100")
	}
	if rottingDays != nil && (*rottingDays < 0 || *rottingDays > MaxRottingDays) {
		return command.Invalid(command.CodeInvalidInput, fmt.Sprintf("the rotting threshold is 0 (never) to %d days", MaxRottingDays))
	}
	return nil
}

// checkIDList refuses a list that names an id twice.
func checkIDList(what string, ids []uuid.UUID) error {
	seen := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		if seen[id] {
			return command.Invalid(command.CodeInvalidInput, what+" names "+id.String()+" twice")
		}
		seen[id] = true
	}
	return nil
}

// visible returns notFound when the line is hidden from the actor. The catalogue's commands need the
// settings permission, which only roles with every line hold; the check keeps a record of a hidden
// line looking as if it did not exist should that ever change (docs/SPEC.md R-2.6).
func visible(actor *command.Actor, line uuid.UUID, notFound *command.Error) error {
	if actor.CanAccessLine(line) {
		return nil
	}
	return notFound
}

// rottingDaysParam is a stage's rotting threshold as the database holds it: NULL for never (0).
func rottingDaysParam(days int) *int32 {
	if days == 0 {
		return nil
	}
	d := int32(days) //nolint:gosec // checked to be 1-365 by checkStageNumbers
	return &d
}

// Commands are this package's commands. moveDeals moves a stage's deals to another stage of its
// pipeline when the stage is deleted; nil while there are no deals to move.
func Commands(moveDeals StageDealsMover) []command.Command {
	return []command.Command{
		CreateProduct, UpdateProduct, ArchiveProduct,
		CreatePipeline, UpdatePipeline, ArchivePipeline,
		CreateStage, UpdateStage, ReorderStages, deleteStageCommand(moveDeals),
		CreateLostReason, UpdateLostReason, ArchiveLostReason, ReorderLostReasons,
	}
}
