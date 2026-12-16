package report

import (
	"context"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// ConversionInput is the input of the conversion report.
type ConversionInput struct {
	FilterInput
	PeriodInput
}

// FunnelStage is a stage of the funnel: how many of the cohort reached it, and how many of those went
// on.
type FunnelStage struct {
	Key        RowKey `json:"key" doc:"The stage: its id, name, position (1 for the first) and win probability"`
	Reached    int    `json:"reached" doc:"The deals of the cohort that reached this stage or a later one (a won deal reaches every stage)"`
	Conversion Rate   `json:"conversion" doc:"The share of them that reached the next stage: reached(next) / reached(this); for the last stage, the share won: won / reached(this)"`
}

// Funnel is the stage funnel of one pipeline over the deals that entered it in the period.
type Funnel struct {
	Cohort  int           `json:"cohort" doc:"The deals in scope now in the pipeline whose first entry into one of its stages is in the period (their creation there, or a move into it)"`
	Open    int           `json:"open" doc:"Of the cohort, the deals open now"`
	Won     int           `json:"won" doc:"Of the cohort, the deals won now"`
	Lost    int           `json:"lost" doc:"Of the cohort, the deals lost now"`
	WinRate Rate          `json:"winRate" doc:"won / cohort"`
	Stages  []FunnelStage `json:"stages" nullable:"false" doc:"Every stage of the pipeline in position order; reached never increases from one stage to the next, and the first stage's is the cohort"`
}

// LeadFigures are the leads created in the period, by their status now.
type LeadFigures struct {
	Created        int  `json:"created" doc:"The leads created in the period (not deleted)"`
	Converted      int  `json:"converted" doc:"Of them, the leads converted into a deal"`
	Disqualified   int  `json:"disqualified" doc:"Of them, the leads disqualified"`
	Open           int  `json:"open" doc:"Of them, the leads still new or qualified"`
	ConversionRate Rate `json:"conversionRate" doc:"converted / created"`
}

// LeadSourceRow is the leads of one source.
type LeadSourceRow struct {
	Source string `json:"source" enum:"agent,api,import,ingest,manual" doc:"How the leads came in"`
	LeadFigures
}

// LeadConversion is lead-to-deal conversion over the period.
type LeadConversion struct {
	BusinessLine *uuid.UUID      `json:"businessLine,omitempty" doc:"The only filter leads are narrowed by: owner and pipeline do not apply to leads"`
	Total        LeadFigures     `json:"total" doc:"Every lead in scope created in the period"`
	Sources      []LeadSourceRow `json:"sources" nullable:"false" doc:"By source, the sources with leads only, by name; they add up to the total"`
}

// ConversionReport is stage conversion and lead conversion over a period (docs/SPEC.md R-3.16.11).
type ConversionReport struct {
	AsOf    time.Time      `json:"asOf" doc:"The moment the report read the deals and leads as of"`
	Filters AppliedFilters `json:"filters" doc:"The filters it applied"`
	Period  PeriodApplied  `json:"period" doc:"The period it covers"`
	Funnel  *Funnel        `json:"funnel,omitempty" doc:"With pipeline: the stage funnel of that pipeline; absent without one"`
	Leads   LeadConversion `json:"leads" doc:"Lead-to-deal conversion of the leads created in the period, by source"`
}

// Conversion reports, over the period, the stage funnel of the pipeline filtered by (when one is) and
// the conversion of the leads created in the period by source.
func (r *Reader) Conversion(ctx context.Context, actor *command.Actor, in *ConversionInput) (ConversionReport, error) {
	p, err := in.Resolve(r.now())
	if err != nil {
		return ConversionReport{}, err
	}
	pc := newPeriodic(&p, "")
	out := ConversionReport{Filters: in.applied(), Period: pc.applied(), Leads: LeadConversion{BusinessLine: in.applied().BusinessLine}}
	err = r.read(ctx, actor, func(q *db.Queries, asOf time.Time) error {
		out.AsOf = asOf
		pipe, cerr := in.Check(ctx, q, actor)
		if cerr != nil {
			return cerr
		}
		if pipe != nil {
			f, ferr := funnel(ctx, q, actor, &in.FilterInput, pipe, &pc)
			if ferr != nil {
				return ferr
			}
			out.Funnel = &f
		}
		var lerr error
		out.Leads.Total, out.Leads.Sources, lerr = leadConversion(ctx, q, actor, &in.FilterInput, &pc)
		return lerr
	})
	if err != nil {
		return ConversionReport{}, err
	}
	rows := len(out.Leads.Sources)
	if out.Funnel != nil {
		rows += len(out.Funnel.Stages)
	}
	trace.SpanFromContext(ctx).SetAttributes(attribute.Int("report.rows", rows))
	return out, nil
}

// funnel is the stage funnel of the pipeline p over the period.
func funnel(ctx context.Context, q *db.Queries, actor *command.Actor, in *FilterInput, p *db.ReportPipelinesRow, pc *periodic) (Funnel, error) {
	rows, err := q.ReportFunnel(ctx, db.ReportFunnelParams{
		WorkspaceID: actor.Workspace, PipelineID: p.ID, AllLines: actor.HasAllLines(), Lines: actor.LineList(),
		BusinessLineID: store.IDFilter(in.BusinessLine), OwnerID: store.IDFilter(in.Owner), PeriodStart: pc.p.Start, PeriodEnd: pc.p.End,
	})
	if err != nil {
		return Funnel{}, fmt.Errorf("read the funnel: %w", err)
	}
	keys, err := stageKeys(ctx, q, actor, p)
	if err != nil {
		return Funnel{}, err
	}
	var out Funnel
	reached := make([]int64, len(keys))
	for _, row := range rows {
		n := int(row.Deals)
		out.Cohort += n
		switch row.Status {
		case "won":
			out.Won += n
		case "lost":
			out.Lost += n
		default:
			out.Open += n
		}
		for i := range keys {
			if int(row.Reach) >= keys[i].key.Position {
				reached[i] += row.Deals
			}
		}
	}
	if out.WinRate, err = newRate(big.NewInt(int64(out.Won)), big.NewInt(int64(out.Cohort))); err != nil {
		return Funnel{}, err
	}
	out.Stages = make([]FunnelStage, len(keys))
	for i := range keys {
		next := int64(out.Won)
		if i+1 < len(keys) {
			next = reached[i+1]
		}
		rate, rerr := newRate(big.NewInt(next), big.NewInt(reached[i]))
		if rerr != nil {
			return Funnel{}, rerr
		}
		out.Stages[i] = FunnelStage{Key: keys[i].key, Reached: int(reached[i]), Conversion: rate}
	}
	return out, nil
}

// leadConversion is the conversion of the leads in scope created in the period, in total and by
// source (the sources with leads, by name).
func leadConversion(ctx context.Context, q *db.Queries, actor *command.Actor, in *FilterInput, pc *periodic) (LeadFigures, []LeadSourceRow, error) {
	rows, err := q.ReportLeads(ctx, db.ReportLeadsParams{
		WorkspaceID: actor.Workspace, AllLines: actor.HasAllLines(), Lines: actor.LineList(),
		BusinessLineID: store.IDFilter(in.BusinessLine), PeriodStart: pc.p.Start, PeriodEnd: pc.p.End,
	})
	if err != nil {
		return LeadFigures{}, nil, fmt.Errorf("read the leads: %w", err)
	}
	var total leadCounts
	bySource := map[string]*leadCounts{}
	for _, row := range rows {
		s := bySource[row.Source]
		if s == nil {
			s = &leadCounts{}
			bySource[row.Source] = s
		}
		s.add(row.Status, int(row.Leads))
		total.add(row.Status, int(row.Leads))
	}
	sources := make([]string, 0, len(bySource))
	for s := range bySource {
		sources = append(sources, s)
	}
	slices.SortFunc(sources, strings.Compare)
	out := make([]LeadSourceRow, len(sources))
	for i, s := range sources {
		f, ferr := bySource[s].figures()
		if ferr != nil {
			return LeadFigures{}, nil, ferr
		}
		out[i] = LeadSourceRow{Source: s, LeadFigures: f}
	}
	t, err := total.figures()
	return t, out, err
}

// leadCounts are leads counted by their status now.
type leadCounts struct {
	created, converted, disqualified, open int
}

func (c *leadCounts) add(status string, n int) {
	c.created += n
	switch status {
	case "converted":
		c.converted += n
	case "disqualified":
		c.disqualified += n
	default: // new or qualified
		c.open += n
	}
}

func (c *leadCounts) figures() (LeadFigures, error) {
	rate, err := newRate(big.NewInt(int64(c.converted)), big.NewInt(int64(c.created)))
	if err != nil {
		return LeadFigures{}, err
	}
	return LeadFigures{Created: c.created, Converted: c.converted, Disqualified: c.disqualified, Open: c.open, ConversionRate: rate}, nil
}
