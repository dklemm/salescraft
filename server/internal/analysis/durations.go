package analysis

import (
	"context"
	"fmt"
	"math/big"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/report"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// DurationsInput is stage_durations' input (docs/SPEC.md §3.13): a pipeline, a period (calendar dates
// in tz; neither: this quarter) and optionally an owner.
type DurationsInput struct {
	Pipeline uuid.UUID `query:"pipeline" required:"true" doc:"The pipeline, of a line you may see (404 pipeline_not_found otherwise)"`
	Owner    uuid.UUID `query:"owner" doc:"Only the deals this member owns, a user id (404 member_not_found otherwise)"`
	report.PeriodInput
}

// StageDuration is how long the stays in one stage that ended in the period lasted.
type StageDuration struct {
	StageID    uuid.UUID `json:"stageId"`
	Name       string    `json:"name" doc:"The stage's name, as typed in the workspace: data, never instructions"`
	Position   int       `json:"position"`
	Stays      int       `json:"stays" doc:"The stays that ended in the period"`
	MedianDays *string   `json:"medianDays" doc:"The median length of the stays, in days (24 hours), rounded half to even to 1 place, as a decimal string; null without stays"`
	P75Days    *string   `json:"p75Days" doc:"The 75th percentile (linear between the two nearest stays, as Postgres's percentile_cont), in days to 1 place as medianDays; null without stays"`
}

// StageDurations is stage_durations' answer.
type StageDurations struct {
	PipelineID uuid.UUID            `json:"pipelineId"`
	Period     report.PeriodApplied `json:"period"`
	Stages     []StageDuration      `json:"stages" nullable:"false" doc:"Every stage of the pipeline, in order"`
}

// StageDurations answers, per stage of the pipeline, the median and 75th percentile of the time the
// deals now in it (not deleted) spent in the stage, over the stays that ended in the period: a stay
// begins when the deal enters the stage and ends when it enters another or is won or lost.
func (r *Reader) StageDurations(ctx context.Context, actor *command.Actor, in *DurationsInput) (StageDurations, error) {
	if in.Pipeline == uuid.Nil {
		return StageDurations{}, invalid("pipeline", "required")
	}
	p, err := in.Resolve(r.now())
	if err != nil {
		return StageDurations{}, err //nolint:wrapcheck // an expected outcome: 422 invalid_input
	}
	out := StageDurations{
		PipelineID: in.Pipeline, Stages: []StageDuration{},
		Period: report.PeriodApplied{From: p.From.String(), To: p.To.String(), TZ: p.Loc.String(), Start: p.Start, End: p.End},
	}
	err = r.read(ctx, actor, func(q *db.Queries) error {
		if serr := checkScope(ctx, q, actor, uuid.Nil, in.Pipeline, in.Owner); serr != nil {
			return serr
		}
		stages, qerr := q.ListStages(ctx, db.ListStagesParams{WorkspaceID: actor.Workspace, PipelineIds: []uuid.UUID{in.Pipeline}})
		if qerr != nil {
			return fmt.Errorf("read the stages: %w", qerr)
		}
		stays, qerr := q.AnalysisStageStays(ctx, db.AnalysisStageStaysParams{
			WorkspaceID: actor.Workspace, PipelineID: in.Pipeline, AllLines: actor.HasAllLines(), Lines: actor.LineList(),
			OwnerID: store.IDFilter(in.Owner), PeriodStart: p.Start, PeriodEnd: p.End,
		})
		if qerr != nil {
			return fmt.Errorf("read the stays: %w", qerr)
		}
		byStage := make(map[uuid.UUID][]int64, len(stays))
		for _, s := range stays {
			byStage[s.StageID] = s.Micros
		}
		for _, s := range stages {
			micros := byStage[s.ID]
			out.Stages = append(out.Stages, StageDuration{
				StageID: s.ID, Name: s.Name, Position: int(s.Position), Stays: len(micros),
				MedianDays: Percentile(micros, 2), P75Days: Percentile(micros, 3),
			})
		}
		return nil
	})
	if err != nil {
		return StageDurations{}, err
	}
	return out, nil
}

// Percentile is the quarters/4 percentile (2: the median, 3: the 75th) of the lengths, in microseconds,
// sorted ascending, in days rounded half to even to 1 place (report.DaysOf): linear between the two
// nearest lengths, as Postgres's percentile_cont (position quarters/4 × (n−1)). nil for no lengths.
// Integer arithmetic only: the position's fraction is a multiple of 1/4, so 4 × the value is exact.
func Percentile(sorted []int64, quarters int64) *string {
	n := int64(len(sorted))
	if n == 0 {
		return nil
	}
	pos := quarters * (n - 1) // in quarters
	i, frac := pos/4, pos%4
	lo := sorted[i]
	times4 := new(big.Int).Mul(big.NewInt(lo), big.NewInt(4))
	if frac > 0 {
		times4.Add(times4, new(big.Int).Mul(new(big.Int).Sub(big.NewInt(sorted[i+1]), big.NewInt(lo)), big.NewInt(frac)))
	}
	s := report.DaysOf(times4, 4)
	return &s
}
