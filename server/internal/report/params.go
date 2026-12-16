package report

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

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

// Check refuses a filter naming a line or pipeline that does not exist or is hidden from the actor
// (both answer the same 404, R-2.6), or an owner who is no member; it answers the pipeline filtered by,
// if any. The reports and the analysis tools (package analysis) share it, so they scope alike.
func (in *FilterInput) Check(ctx context.Context, q *db.Queries, actor *command.Actor) (*db.ReportPipelinesRow, error) {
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

// params are the filters and the actor's line scope as ReportDeals takes them, for the deals of the
// statuses; a report over a period adds its buckets (periodic.edges).
func (in *FilterInput) params(actor *command.Actor, statuses []string) db.ReportDealsParams {
	return db.ReportDealsParams{
		WorkspaceID: actor.Workspace, Statuses: statuses, AllLines: actor.HasAllLines(), Lines: actor.LineList(),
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
	To   string `query:"to" format:"date" doc:"The last day, included, in tz; with from, under 5 years after it"`
	TZ   string `query:"tz" maxLength:"64" doc:"Your IANA time zone (e.g. Europe/Zurich): the period's days and today are read in it; absent: UTC"`
}

// Resolve is the period the input names, as of now: this quarter in the zone when neither date is
// given. A zone that is none, one date without the other, a date that is none, an end before the start
// or an end on or after the start plus period.MaxYears years is 422 invalid_input.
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

// PeriodApplied is the period a report read, as it answers it.
type PeriodApplied struct {
	From  string    `json:"from" format:"date" doc:"The first day"`
	To    string    `json:"to" format:"date" doc:"The last day, included"`
	TZ    string    `json:"tz" doc:"The IANA zone the days are read in (UTC when none was given)"`
	Start time.Time `json:"start" doc:"The first instant of from in tz"`
	End   time.Time `json:"end" doc:"The first instant of the day after to in tz: the period is [start, end)"`
}

// BucketSpan is the part of a period a bucket is.
type BucketSpan struct {
	From    string    `json:"from" format:"date" doc:"Its first day"`
	To      string    `json:"to" format:"date" doc:"Its last day, included"`
	Start   time.Time `json:"start" doc:"Its first instant"`
	End     time.Time `json:"end" doc:"The first instant after it"`
	Partial bool      `json:"partial" doc:"The period cuts it: it starts after its week, month or quarter does, or ends before"`
}

// periodic is a report's period and its buckets as SQL receives them.
type periodic struct {
	p       period.Period
	buckets []period.Bucket
}

// newPeriodic is the period cut by the interval, or in one bucket (the whole period) without one.
func newPeriodic(p *period.Period, iv period.Interval) periodic {
	if iv == "" {
		return periodic{p: *p, buckets: []period.Bucket{{From: p.From, To: p.To, Start: p.Start, End: p.End}}}
	}
	return periodic{p: *p, buckets: p.Buckets(iv)}
}

// applied is the period as answered.
func (pc *periodic) applied() PeriodApplied {
	return PeriodApplied{From: pc.p.From.String(), To: pc.p.To.String(), TZ: pc.p.Loc.String(), Start: pc.p.Start, End: pc.p.End}
}

// spans are the buckets as answered.
func (pc *periodic) spans() []BucketSpan {
	out := make([]BucketSpan, len(pc.buckets))
	for i, b := range pc.buckets {
		out[i] = BucketSpan{From: b.From.String(), To: b.To.String(), Start: b.Start, End: b.End, Partial: b.Partial}
	}
	return out
}

// edges sets the period's buckets on the parameters: the instants each starts at, then the period's
// end (close times), and the dates each starts on, then the day after the period (expected close
// dates), so a bucket's number is its index plus 1; and today.
func (pc *periodic) edges(params *db.ReportDealsParams, today period.Date) {
	params.ClosedStart, params.ClosedEnd = pc.p.Start, pc.p.End
	params.ClosedEdges = pc.instants()
	params.CloseEdges = make([]pgtype.Date, 0, len(pc.buckets)+1)
	for _, b := range pc.buckets {
		params.CloseEdges = append(params.CloseEdges, pgDate(b.From))
	}
	params.CloseEdges = append(params.CloseEdges, pgDate(pc.p.To.AddDays(1)))
	params.Today = pgDate(today)
}

// instants are the instants the buckets start at, then the period's end.
func (pc *periodic) instants() []time.Time {
	out := make([]time.Time, 0, len(pc.buckets)+1)
	for _, b := range pc.buckets {
		out = append(out, b.Start)
	}
	return append(out, pc.p.End)
}

// bucket is the index of the bucket numbered n by SQL, and whether there is one.
func (pc *periodic) bucket(n int32) (int, bool) {
	return int(n) - 1, n >= 1 && int(n) <= len(pc.buckets)
}

func pgDate(d period.Date) pgtype.Date {
	return pgtype.Date{Time: time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, time.UTC), Valid: true}
}

// groupingIn is a grouping of a report over a period: pipeline, businessLine, owner or none (the
// default). By stage is the pipeline report's only.
func groupingIn(g GroupBy) (GroupBy, error) {
	switch g {
	case "":
		return GroupNone, nil
	case GroupPipeline, GroupBusinessLine, GroupOwner, GroupNone:
		return g, nil
	case GroupStage:
	}
	return "", invalid("groupBy", "not a grouping of this report")
}
