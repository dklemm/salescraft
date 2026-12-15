package report

import (
	"context"
	"fmt"
	"slices"
	"strings"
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
	Name           string     `json:"name" doc:"Its name as stored (empty for the deals without an owner)"`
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
		p, cerr := in.check(ctx, q, actor)
		if cerr != nil {
			return cerr
		}
		rows, rerr := q.ReportPipeline(ctx, in.params(actor))
		if rerr != nil {
			return fmt.Errorf("read the open deals: %w", rerr)
		}
		total, groups := newSums(), map[uuid.UUID]*sums{}
		for i := range rows {
			row := &rows[i]
			id := groupOf(row, groupBy)
			g := groups[id]
			if g == nil {
				g = newSums()
				groups[id] = g
			}
			for _, s := range []*sums{g, total} {
				if aerr := s.add(row.Deals, row.Unpriced, row.Currency, Kind(row.Kind), row.TotalMinor, row.WeightedMinor); aerr != nil {
					return aerr
				}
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

// groupOf is the row a group of deals adds to: its stage, pipeline, line or owner (uuid.Nil for none).
func groupOf(row *db.ReportPipelineRow, groupBy GroupBy) uuid.UUID {
	switch groupBy {
	case GroupStage:
		return row.StageID
	case GroupPipeline:
		return row.PipelineID
	case GroupBusinessLine:
		return row.BusinessLineID
	case GroupOwner:
		if row.OwnerID != nil {
			return *row.OwnerID
		}
	case GroupNone:
	}
	return uuid.Nil
}

// keyed is a row's key with its figures and what it is ordered by.
type keyed struct {
	key   RowKey
	order []string
	sums  *sums
}

// pipelineRows are the rows of the groups, named and in order: every stage of the pipeline p by
// position (by stage), or the groups that have deals.
func pipelineRows(ctx context.Context, q *db.Queries, actor *command.Actor, groupBy GroupBy, p *db.ReportPipelinesRow, groups map[uuid.UUID]*sums) ([]PipelineRow, error) {
	ids := make([]uuid.UUID, 0, len(groups))
	for id := range groups {
		if id != uuid.Nil {
			ids = append(ids, id)
		}
	}
	var (
		rows []keyed
		err  error
	)
	switch groupBy {
	case GroupNone:
		return []PipelineRow{}, nil
	case GroupStage:
		rows, err = stageRows(ctx, q, actor, p, groups)
	case GroupPipeline:
		rows, err = pipelineGroupRows(ctx, q, actor, ids, groups)
	case GroupBusinessLine:
		rows, err = lineRows(ctx, q, actor, ids, groups)
	default:
		rows, err = ownerRows(ctx, q, actor, ids, groups)
	}
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(rows, func(a, b keyed) int { return slices.Compare(a.order, b.order) })
	out := make([]PipelineRow, len(rows))
	for i := range rows {
		s := rows[i].sums
		if s == nil {
			s = newSums()
		}
		f, ferr := s.figures()
		if ferr != nil {
			return nil, ferr
		}
		out[i] = PipelineRow{Key: rows[i].key, DealFigures: f}
	}
	return out, nil
}

// sortable is n as text that orders like the number (positions are small and never negative).
func sortable(n int) string { return fmt.Sprintf("%010d", n) }

func stageRows(ctx context.Context, q *db.Queries, actor *command.Actor, p *db.ReportPipelinesRow, groups map[uuid.UUID]*sums) ([]keyed, error) {
	stages, err := q.ListStages(ctx, db.ListStagesParams{WorkspaceID: actor.Workspace, PipelineIds: []uuid.UUID{p.ID}})
	if err != nil {
		return nil, fmt.Errorf("read the stages: %w", err)
	}
	rows := make([]keyed, len(stages))
	for i := range stages {
		s := &stages[i]
		prob := int(s.WinProbability)
		rows[i] = keyed{
			key:   RowKey{ID: &s.ID, Name: s.Name, Position: int(s.Position), WinProbability: &prob},
			order: []string{sortable(int(s.Position))}, sums: groups[s.ID],
		}
	}
	return rows, nil
}

func pipelineGroupRows(ctx context.Context, q *db.Queries, actor *command.Actor, ids []uuid.UUID, groups map[uuid.UUID]*sums) ([]keyed, error) {
	ps, err := q.ReportPipelines(ctx, db.ReportPipelinesParams{WorkspaceID: actor.Workspace, Ids: ids})
	if err != nil {
		return nil, fmt.Errorf("read the pipelines: %w", err)
	}
	lineIDs := make([]uuid.UUID, len(ps))
	for i := range ps {
		lineIDs[i] = ps[i].BusinessLineID
	}
	lines, err := lineNames(ctx, q, actor, lineIDs)
	if err != nil {
		return nil, err
	}
	rows := make([]keyed, len(ps))
	for i := range ps {
		p := &ps[i]
		rows[i] = keyed{
			key:   RowKey{ID: &p.ID, Name: p.Name, BusinessLineID: &p.BusinessLineID},
			order: []string{strings.ToLower(lines[p.BusinessLineID]), p.BusinessLineID.String(), sortable(int(p.Position)), p.ID.String()},
			sums:  groups[p.ID],
		}
	}
	return rows, complete(len(rows), len(ids), "pipelines")
}

func lineRows(ctx context.Context, q *db.Queries, actor *command.Actor, ids []uuid.UUID, groups map[uuid.UUID]*sums) ([]keyed, error) {
	names, err := lineNames(ctx, q, actor, ids)
	if err != nil {
		return nil, err
	}
	rows := make([]keyed, 0, len(names))
	for id, name := range names {
		rows = append(rows, keyed{key: RowKey{ID: &id, Name: name}, order: []string{strings.ToLower(name), id.String()}, sums: groups[id]})
	}
	return rows, complete(len(rows), len(ids), "business lines")
}

func lineNames(ctx context.Context, q *db.Queries, actor *command.Actor, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	lines, err := q.ReportBusinessLines(ctx, db.ReportBusinessLinesParams{WorkspaceID: actor.Workspace, Ids: ids})
	if err != nil {
		return nil, fmt.Errorf("read the business lines: %w", err)
	}
	names := make(map[uuid.UUID]string, len(lines))
	for _, l := range lines {
		names[l.ID] = l.Name
	}
	return names, nil
}

func ownerRows(ctx context.Context, q *db.Queries, actor *command.Actor, ids []uuid.UUID, groups map[uuid.UUID]*sums) ([]keyed, error) {
	members, err := q.ReportMembers(ctx, db.ReportMembersParams{WorkspaceID: actor.Workspace, Ids: ids})
	if err != nil {
		return nil, fmt.Errorf("read the owners: %w", err)
	}
	rows := make([]keyed, 0, len(members)+1)
	for _, m := range members {
		rows = append(rows, keyed{
			key:   RowKey{ID: &m.UserID, Name: m.Name},
			order: []string{"0", strings.ToLower(m.Name), m.UserID.String()}, sums: groups[m.UserID],
		})
	}
	if err := complete(len(rows), len(ids), "owners"); err != nil {
		return nil, err
	}
	if s, ok := groups[uuid.Nil]; ok {
		rows = append(rows, keyed{order: []string{"1"}, sums: s}) // the deals without an owner, last
	}
	return rows, nil
}

// complete fails when a group's record was not found: the foreign keys keep every deal's line,
// pipeline and owner, so this is a bug.
func complete(found, want int, what string) error {
	if found == want {
		return nil
	}
	return fmt.Errorf("report: %d of %d %s found", found, want, what)
}
