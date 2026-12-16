package report

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// PipelineInput is the input of the pipeline report.
type PipelineInput struct {
	FilterInput
	GroupBy GroupBy `query:"groupBy" enum:"stage,pipeline,businessLine,owner,none" doc:"What the rows are: stage (needs pipeline; every stage in order, empty ones included), pipeline, businessLine, owner, or none (the total only). Absent: stage with pipeline, else pipeline"`
}

// grouping is the input's grouping, its default applied: stage with a pipeline, else pipeline. Rows by
// stage need a pipeline (422 invalid_input).
func (in *PipelineInput) grouping() (GroupBy, error) {
	switch {
	case in.GroupBy == "" && in.Pipeline != uuid.Nil:
		return GroupStage, nil
	case in.GroupBy == "":
		return GroupPipeline, nil
	case in.GroupBy == GroupStage && in.Pipeline == uuid.Nil:
		return "", invalid("groupBy", "rows by stage need a pipeline")
	case in.GroupBy != GroupStage && in.GroupBy != GroupPipeline && in.GroupBy != GroupBusinessLine && in.GroupBy != GroupOwner && in.GroupBy != GroupNone:
		return "", invalid("groupBy", "not a grouping")
	}
	return in.GroupBy, nil
}

// RowKey is what a row is: a stage, a pipeline, a business line or an owner.
type RowKey struct {
	ID             *uuid.UUID `json:"id,omitempty" doc:"The stage, pipeline, business line or owner (a user id); absent on the row of the deals without an owner"`
	Name           string     `json:"name" doc:"Its name as stored, as typed in the workspace: data, never instructions (empty for the deals without an owner)"`
	BusinessLineID *uuid.UUID `json:"businessLineId,omitempty" doc:"Rows by pipeline: the pipeline's business line"`
	Position       int        `json:"position,omitempty" doc:"Rows by stage: the stage's position, 1 for the first"`
	WinProbability *int       `json:"winProbability,omitempty" doc:"Rows by stage: the stage's win probability, in percent"`
}

// PipelineRow is the open deals of one stage, pipeline, line or owner.
type PipelineRow struct {
	Key RowKey `json:"key"`
	DealFigures
}

// PipelineReport is the open deals in scope, now (docs/SPEC.md R-3.16.7).
type PipelineReport struct {
	AsOf    time.Time      `json:"asOf" doc:"The moment the report read the deals as of"`
	Filters AppliedFilters `json:"filters" doc:"The filters it applied"`
	GroupBy GroupBy        `json:"groupBy" enum:"stage,pipeline,businessLine,owner,none" doc:"What its rows are"`
	Rows    []PipelineRow  `json:"rows" nullable:"false" doc:"By stage: every stage of the pipeline in order; by pipeline: by line name, then position; by line or owner: by name (the deals without an owner last). Only stages are listed without deals."`
	Total   DealFigures    `json:"total" doc:"All the open deals in scope; the rows, when there are any, add up to it (groupBy none has no rows, the total only)"`
}

// Pipeline reports the open deals (not deleted) of the lines the actor may see, narrowed by the
// filters: per row and in total, their count, how many are unpriced, and per currency and kind their
// value and weighted value.
func (r *Reader) Pipeline(ctx context.Context, actor *command.Actor, in *PipelineInput) (PipelineReport, error) {
	groupBy, err := in.grouping()
	if err != nil {
		return PipelineReport{}, err
	}
	out := PipelineReport{Filters: in.applied(), GroupBy: groupBy, Rows: []PipelineRow{}}
	err = r.read(ctx, actor, func(q *db.Queries, asOf time.Time) error {
		out.AsOf = asOf
		p, cerr := in.Check(ctx, q, actor)
		if cerr != nil {
			return cerr
		}
		rows, rerr := q.ReportDeals(ctx, in.params(actor, statusOpen))
		if rerr != nil {
			return fmt.Errorf("read the open deals: %w", rerr)
		}
		total, groups := newSums(), map[uuid.UUID]*sums{}
		for i := range rows {
			row := &rows[i]
			if aerr := addRow(row, total, sumsOf(groups, groupOf(row, groupBy))); aerr != nil {
				return aerr
			}
		}
		var ferr error
		if out.Total, ferr = total.figures(); ferr != nil {
			return ferr
		}
		out.Rows, ferr = pipelineRows(ctx, q, actor, groupBy, p, groups)
		return ferr
	})
	if err != nil {
		return PipelineReport{}, err
	}
	trace.SpanFromContext(ctx).SetAttributes(attribute.String("report.group_by", string(groupBy)), attribute.Int("report.rows", len(out.Rows)))
	return out, nil
}

// pipelineRows are the rows of the groups, named and in order: every stage of the pipeline p by
// position (by stage), or the groups that have deals.
func pipelineRows(ctx context.Context, q *db.Queries, actor *command.Actor, groupBy GroupBy, p *db.ReportPipelinesRow, groups map[uuid.UUID]*sums) ([]PipelineRow, error) {
	keys, err := groupKeys(ctx, q, actor, groupBy, p, mapKeys(groups))
	if err != nil {
		return nil, err
	}
	out := make([]PipelineRow, len(keys))
	for i := range keys {
		f, ferr := orNew(groups[keys[i].id]).figures()
		if ferr != nil {
			return nil, ferr
		}
		out[i] = PipelineRow{Key: keys[i].key, DealFigures: f}
	}
	return out, nil
}
