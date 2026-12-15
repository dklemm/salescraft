package report

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/report/period"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// GroupBy is what a report's rows are keyed by.
type GroupBy string

// The groupings.
const (
	GroupStage        GroupBy = "stage"
	GroupPipeline     GroupBy = "pipeline"
	GroupBusinessLine GroupBy = "businessLine"
	GroupOwner        GroupBy = "owner"
	GroupNone         GroupBy = "none"
)

// FilterInput narrows the deals in scope (docs/SPEC.md R-3.16.1). Zero values filter nothing.
type FilterInput struct {
	BusinessLine uuid.UUID `query:"businessLine" doc:"Only the deals of this business line, one you may see (404 business_line_not_found otherwise)"`
	Pipeline     uuid.UUID `query:"pipeline" doc:"Only the deals of this pipeline, archived or not, of a line you may see (404 pipeline_not_found otherwise)"`
	Owner        uuid.UUID `query:"owner" doc:"Only the deals this member owns, a user id (404 member_not_found otherwise)"`
}

// AppliedFilters are the filters a report applied, as it answers them.
type AppliedFilters struct {
	BusinessLine *uuid.UUID `json:"businessLine,omitempty"`
	Pipeline     *uuid.UUID `json:"pipeline,omitempty"`
	Owner        *uuid.UUID `json:"owner,omitempty"`
}

// applied are the filters as answered.
func (in *FilterInput) applied() AppliedFilters {
	opt := func(id uuid.UUID) *uuid.UUID {
		if id == uuid.Nil {
			return nil
		}
		return &id
	}
	return AppliedFilters{BusinessLine: opt(in.BusinessLine), Pipeline: opt(in.Pipeline), Owner: opt(in.Owner)}
}

// check refuses a filter naming a line or pipeline that does not exist or is hidden from the actor
// (both answer the same 404, R-2.6), or an owner who is no member; it answers the pipeline filtered by,
// if any.
func (in *FilterInput) check(ctx context.Context, q *db.Queries, actor *command.Actor) (*db.ReportPipelinesRow, error) {
	if in.BusinessLine != uuid.Nil {
		lines, err := q.ReportBusinessLines(ctx, db.ReportBusinessLinesParams{WorkspaceID: actor.Workspace, Ids: []uuid.UUID{in.BusinessLine}})
		if err != nil {
			return nil, fmt.Errorf("read the business line: %w", err)
		}
		if len(lines) == 0 || !actor.CanAccessLine(in.BusinessLine) {
			return nil, pipeline.ErrBusinessLineNotFound
		}
	}
	if in.Owner != uuid.Nil {
		members, err := q.ReportMembers(ctx, db.ReportMembersParams{WorkspaceID: actor.Workspace, Ids: []uuid.UUID{in.Owner}})
		if err != nil {
			return nil, fmt.Errorf("read the owner: %w", err)
		}
		if len(members) == 0 {
			return nil, ErrMemberNotFound
		}
	}
	if in.Pipeline == uuid.Nil {
		return nil, nil //nolint:nilnil // no pipeline filter is a valid answer, not a failure
	}
	ps, err := q.ReportPipelines(ctx, db.ReportPipelinesParams{WorkspaceID: actor.Workspace, Ids: []uuid.UUID{in.Pipeline}})
	if err != nil {
		return nil, fmt.Errorf("read the pipeline: %w", err)
	}
	if len(ps) == 0 || !actor.CanAccessLine(ps[0].BusinessLineID) {
		return nil, pipeline.ErrPipelineNotFound
	}
	return &ps[0], nil
}

// params are the filters and the actor's line scope as the queries take them.
func (in *FilterInput) params(actor *command.Actor) db.ReportPipelineParams {
	return db.ReportPipelineParams{
		WorkspaceID: actor.Workspace, AllLines: actor.HasAllLines(), Lines: actor.LineList(),
		BusinessLineID: store.IDFilter(in.BusinessLine), PipelineID: store.IDFilter(in.Pipeline), OwnerID: store.IDFilter(in.Owner),
	}
}

// invalid is a 422 invalid_input naming the parameter.
func invalid(param, reason string) *command.Error {
	return command.Invalid(command.CodeInvalidInput, param+": "+reason)
}

// PeriodInput is a report's period (docs/SPEC.md R-3.16.5): calendar dates read in the reader's zone.
type PeriodInput struct {
	From string `query:"from" format:"date" doc:"The first day, in tz; with to. Absent with to: this quarter"`
	To   string `query:"to" format:"date" doc:"The last day, included, in tz; with from, at most 5 years after it"`
	TZ   string `query:"tz" maxLength:"64" doc:"Your IANA time zone (e.g. Europe/Zurich): the days, today and the buckets are yours; absent: UTC"`
}

// Resolve is the period the input names, as of now: this quarter in the zone when neither date is
// given. A zone that is none, one date without the other, a date that is none, an end before the start
// or a period of 5 years or more is 422 invalid_input.
func (in *PeriodInput) Resolve(now time.Time) (period.Period, error) {
	loc, err := deal.Zone(in.TZ)
	if err != nil {
		return period.Period{}, invalid("tz", err.Error())
	}
	switch {
	case in.From == "" && in.To == "":
		return period.QuarterOf(period.Today(now, loc), loc), nil
	case in.From == "" || in.To == "":
		return period.Period{}, invalid("from, to", "give both dates, or neither for this quarter")
	}
	from, err := period.ParseDate(in.From)
	if err != nil {
		return period.Period{}, invalid("from", err.Error())
	}
	to, err := period.ParseDate(in.To)
	if err != nil {
		return period.Period{}, invalid("to", err.Error())
	}
	p, err := period.New(from, to, loc)
	if err != nil {
		return period.Period{}, invalid("to", err.Error())
	}
	return p, nil
}

// IntervalInput is how a report cuts its period into buckets.
type IntervalInput struct {
	Interval period.Interval `query:"interval" enum:"week,month,quarter" doc:"week: ISO weeks from Monday; month; quarter: calendar quarters"`
}

// Or is the interval given, else def.
func (in IntervalInput) Or(def period.Interval) period.Interval {
	if in.Interval == "" {
		return def
	}
	return in.Interval
}
