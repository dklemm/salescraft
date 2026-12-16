package report_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/app"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/demo"
	"github.com/chaordic-io/crm/server/internal/lead"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/report"
	"github.com/chaordic-io/crm/server/internal/report/model"
	"github.com/chaordic-io/crm/server/internal/report/period"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/testutil"
)

// funnelAsModel is the funnel as the model answers it.
func funnelAsModel(f *report.Funnel) model.Funnel {
	out := model.Funnel{Cohort: f.Cohort, Open: f.Open, Won: f.Won, Lost: f.Lost, WinRate: text(f.WinRate.Value), Reached: []int{}, Conversion: []string{}}
	for _, s := range f.Stages {
		out.Reached = append(out.Reached, s.Reached)
		out.Conversion = append(out.Conversion, text(s.Conversion.Value))
	}
	return out
}

func leadFiguresOf(f *report.LeadFigures) model.LeadFigures {
	return model.LeadFigures{Created: f.Created, Converted: f.Converted, Disqualified: f.Disqualified, Open: f.Open, Rate: text(f.ConversionRate.Value)}
}

// leadsAsModel is the lead conversion as the model answers it.
func leadsAsModel(l *report.LeadConversion) model.Leads {
	out := model.Leads{Total: leadFiguresOf(&l.Total), Sources: map[string]model.LeadFigures{}}
	for i := range l.Sources {
		out.Sources[l.Sources[i].Source] = leadFiguresOf(&l.Sources[i].LeadFigures)
	}
	return out
}

// wantFunnel is the model's funnel, its slices never nil (as the answer's).
func wantFunnel(ws *model.Workspace, scope model.Scope, f model.Filter, span *model.Span) model.Funnel {
	want := model.FunnelReport(ws, scope, f, span)
	if want.Reached == nil {
		want.Reached, want.Conversion = []int{}, []string{}
	}
	return want
}

// Property (docs/SPEC.md R-3.16.1, R-3.16.5, R-3.16.8, R-3.16.11, R-2.6; docs/assumptions/reports.md#a2):
// on random workspaces with a history in time (deals created in a stage, moved within and between
// pipelines, won, lost, reopened, deleted and restored; leads of every source created, qualified,
// disqualified, converted and deleted; moments at the zone's month edges and across DST changes), the
// conversion report equals the reference model field by field, for the owner and for a member with
// chosen lines, with every filter and zone; a filter naming a line or pipeline hidden from the reader,
// or none, is the same 404 as a missing one. Invariants checked directly (checkConversion).
func TestConversionMatchesTheModel(t *testing.T) {
	e := newEnv(t)
	reports := report.NewReader(e.store, report.WithClock(func() time.Time { return readAt }))
	rapid.Check(t, func(t *rapid.T) {
		w := e.newTimedWorld(t)
		for range 3 {
			reader, scope := w.drawReader(t, e)
			f, wantErr := w.drawFilter(t, reader)
			if f.Pipeline == uuid.Nil && wantErr == nil && rapid.IntRange(0, 2).Draw(t, "withPipeline") > 0 {
				f.Pipeline = rapid.SampledFrom(w.pipelines).Draw(t, "funnelPipeline").ID
				if !slices.ContainsFunc(w.pipelines, func(p pipeline.Pipeline) bool { return p.ID == f.Pipeline && reader.CanAccessLine(p.BusinessLineID) }) {
					wantErr = pipeline.ErrPipelineNotFound
				}
			}
			pin, p := w.drawPeriod(t)
			in := report.ConversionInput{FilterInput: f, PeriodInput: pin}
			r, err := reports.Conversion(context.Background(), reader, &in)
			if wantErr != nil {
				wantError(t, err, wantErr)
				continue
			}
			if err != nil {
				t.Fatalf("conversion %+v: %v", in, err)
			}
			if !r.Period.Start.Equal(p.Start) || !r.Period.End.Equal(p.End) || r.Period.TZ != p.Loc.String() {
				t.Fatalf("conversion %+v: period %+v", in, r.Period)
			}
			span := spans(&p, "")[0]
			if (r.Funnel != nil) != (f.Pipeline != uuid.Nil) {
				t.Fatalf("conversion %+v: funnel %+v", in, r.Funnel)
			}
			if r.Funnel != nil {
				want := wantFunnel(&w.model, scope, model.Filter{BusinessLine: f.BusinessLine, Pipeline: f.Pipeline, Owner: f.Owner}, &span)
				if got := funnelAsModel(r.Funnel); !reflect.DeepEqual(got, want) {
					t.Fatalf("funnel %+v:\n got  %+v\n want %+v", in, got, want)
				}
			}
			if got, want := leadsAsModel(&r.Leads), model.LeadsReport(&w.model, scope, f.BusinessLine, &span); !reflect.DeepEqual(got, want) {
				t.Fatalf("leads %+v:\n got  %+v\n want %+v", in, got, want)
			}
			checkConversion(t, &r)
		}
	})
}

// checkCounts checks a rate of counts: checkRate, over the numerator and denominator given.
func checkCounts(t fataler, what string, r report.Rate, num, den int) {
	t.Helper()
	checkRate(t, what, r)
	if r.Numerator != int64(num) || r.Denominator != int64(den) {
		t.Fatalf("%s: rate %+v of %d / %d", what, r, num, den)
	}
}

// checkConversion checks what holds of every conversion report whatever the deals and leads: the first
// stage reached by the whole cohort, reached never increasing, the cohort its open, won and lost
// deals, stages in position order, every rate in [0, 1] or null with its numerator and denominator;
// the sources add up to the total, in order.
func checkConversion(t fataler, r *report.ConversionReport) {
	t.Helper()
	if f := r.Funnel; f != nil {
		if f.Open+f.Won+f.Lost != f.Cohort || (len(f.Stages) > 0 && f.Stages[0].Reached != f.Cohort) {
			t.Fatalf("funnel %+v", f)
		}
		checkCounts(t, "win rate", f.WinRate, f.Won, f.Cohort)
		for i, s := range f.Stages {
			next := f.Won
			if i+1 < len(f.Stages) {
				next = f.Stages[i+1].Reached
			}
			if s.Key.Position != i+1 || s.Key.ID == nil || s.Key.WinProbability == nil {
				t.Fatalf("stage %d: %+v", i, s.Key)
			}
			checkCounts(t, "stage "+s.Key.Name, s.Conversion, next, s.Reached)
		}
	}
	var sum report.LeadFigures
	for i, s := range r.Leads.Sources {
		if i > 0 && r.Leads.Sources[i-1].Source >= s.Source || s.Created == 0 {
			t.Fatalf("sources %+v", r.Leads.Sources)
		}
		checkCounts(t, "source "+s.Source, s.ConversionRate, s.Converted, s.Created)
		sum.Created += s.Created
		sum.Converted += s.Converted
		sum.Disqualified += s.Disqualified
		sum.Open += s.Open
	}
	tot := r.Leads.Total
	if sum.Created != tot.Created || sum.Converted != tot.Converted || sum.Disqualified != tot.Disqualified || sum.Open != tot.Open ||
		tot.Converted+tot.Disqualified+tot.Open != tot.Created {
		t.Fatalf("the sources add up to %+v, the total is %+v", sum, tot)
	}
	checkCounts(t, "leads", tot.ConversionRate, tot.Converted, tot.Created)
}

// The conversion report's answer: the default period (this quarter in tz), the funnel only with a
// pipeline, the lead figures narrowed by line only (the owner filter does not apply to leads) and
// saying so; its refusals: a period the rules refuse (docs/SPEC.md R-3.16.5), 422 invalid_input; a
// reader without an actor, a failure. The request's span gets the row count, nothing else.
func TestConversionAnswer(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	line, p := e.newLine(t, c.owner, "Partners", "EUR", pipeline.TemplateGeneric)
	mia := e.member(t, c.ws, "Mia", command.RoleMember)
	now := time.Date(2027, time.March, 31, 22, 30, 0, 0, time.UTC) // 1 April in Zurich
	reports := report.NewReader(e.store, report.WithClock(func() time.Time { return now }))
	cl := e.clocked(c.ws)
	cl.create(t, time.Date(2027, time.April, 2, 0, 0, 0, 0, time.UTC), &deal.CreateDealInput{PipelineID: p.ID, Title: "A", Motion: deal.Motion{AmountMinor: i64(1)}})

	rec := tracetest.NewSpanRecorder()
	ctx, span := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)).Tracer("test").Start(t.Context(), "request")
	r, err := reports.Conversion(ctx, c.owner, &report.ConversionInput{FilterInput: report.FilterInput{Pipeline: p.ID, Owner: mia.ID}, PeriodInput: report.PeriodInput{TZ: "Europe/Zurich"}})
	span.End()
	if err != nil {
		t.Fatal(err)
	}
	if r.Period.From != "2027-04-01" || r.Period.To != "2027-06-30" || r.Funnel == nil || r.Funnel.Cohort != 0 || len(r.Funnel.Stages) != len(p.Stages) ||
		r.Filters.Owner == nil || r.Leads.BusinessLine != nil || r.Funnel.WinRate.Value != nil {
		t.Errorf("this quarter in Zurich, Mia's: %+v", r)
	}
	attrs := rec.Ended()[0].Attributes()
	if !slices.Contains(attrs, attribute.Int("report.rows", len(p.Stages))) || len(attrs) != 1 {
		t.Errorf("span attributes %v", attrs)
	}
	r, err = reports.Conversion(t.Context(), c.owner, &report.ConversionInput{FilterInput: report.FilterInput{Pipeline: p.ID, BusinessLine: line}, PeriodInput: report.PeriodInput{TZ: "Europe/Zurich"}})
	if err != nil || r.Funnel.Cohort != 1 || r.Funnel.Stages[0].Reached != 1 || r.Funnel.Open != 1 || r.Leads.BusinessLine == nil || *r.Leads.BusinessLine != line {
		t.Errorf("the line's: %+v %v", r, err)
	}
	r, err = reports.Conversion(t.Context(), c.owner, &report.ConversionInput{PeriodInput: report.PeriodInput{TZ: "Europe/Zurich"}})
	if err != nil || r.Funnel != nil || r.Leads.Total.Created != 0 || r.Leads.Total.ConversionRate.Value != nil || len(r.Leads.Sources) != 0 {
		t.Errorf("without a pipeline: %+v %v", r, err)
	}
	for _, in := range []report.ConversionInput{
		{PeriodInput: report.PeriodInput{From: "2027-01-01"}},
		{PeriodInput: report.PeriodInput{From: "2027-02-01", To: "2027-01-01"}},
		{PeriodInput: report.PeriodInput{From: "2027-01-01", To: "2032-01-01"}},
		{PeriodInput: report.PeriodInput{From: "2027-02-30", To: "2027-03-01"}},
		{PeriodInput: report.PeriodInput{TZ: "Mars/Olympus"}},
	} {
		_, err = reports.Conversion(t.Context(), c.owner, &in)
		wantError(t, err, command.Invalid(command.CodeInvalidInput, ""))
	}
	if _, err = reports.Conversion(t.Context(), nil, &report.ConversionInput{}); err == nil {
		t.Error("a conversion report without an actor")
	}
}

// Another workspace's deals and leads never count in the conversion report, and its line, pipeline or
// member named in a filter is not found.
func TestConversionIsolation(t *testing.T) {
	e := newEnv(t)
	iso := e.newIsolation(t)
	now := time.Now()
	in := report.ConversionInput{PeriodInput: report.PeriodInput{From: now.AddDate(0, 0, -1).UTC().Format(time.DateOnly), To: now.AddDate(0, 0, 1).UTC().Format(time.DateOnly)}}
	for _, cs := range []cast{iso.a, iso.b} {
		ps := e.pipelines(t, cs.owner, uuid.Nil)
		mustRun[lead.Lead](t, e, cs.owner, "lead.create", lead.CreateLeadInput{BusinessLineID: ps[0].BusinessLineID, Organisation: &contact.CreateOrganisationInput{Name: "Lead"}})
		if cs.ws == iso.a.ws {
			in.Pipeline = ps[0].ID
		}
	}
	r, err := e.reports.Conversion(t.Context(), iso.a.owner, &in)
	if err != nil || r.Funnel.Cohort != 1 || r.Leads.Total.Created != 1 {
		t.Errorf("a's conversion: %+v %v", r, err)
	}
	iso.refusesForeign(t, func(f report.FilterInput) error {
		_, err := e.reports.Conversion(t.Context(), iso.a.owner, &report.ConversionInput{FilterInput: f})
		return err
	})
}

// A conversion report past its statement timeout fails with ErrTimeout (docs/SPEC.md R-3.16.6).
func TestConversionTimeout(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	_, p := e.newLine(t, c.owner, "Partners", "EUR", pipeline.TemplateGeneric)
	unlock := e.lockDeals(t)
	defer unlock()
	_, err := report.NewReader(e.store, report.WithTimeout(200*time.Millisecond)).Conversion(t.Context(), c.owner, &report.ConversionInput{FilterInput: report.FilterInput{Pipeline: p.ID}})
	if !errors.Is(err, report.ErrTimeout) {
		t.Errorf("a conversion report waiting past its timeout: %v", err)
	}
}

// demoWorkspace is the deals, their stage entries, the stages and the leads of a workspace as the
// model holds them, read from the tables as they are (the stage entries from deal_stage_changes: each
// change's to stage, and the creation stage, the first change's from or the current stage).
func (e env) demoWorkspace(t *testing.T, ws uuid.UUID) model.Workspace {
	t.Helper()
	var out model.Workspace
	err := e.store.ReadTenant(t.Context(), ws, func(_ *db.Queries, tx pgx.Tx) error {
		rows, err := tx.Query(t.Context(), "SELECT id, pipeline_id, position FROM stages")
		if err != nil {
			return err
		}
		for rows.Next() {
			var s model.Stage
			if serr := rows.Scan(&s.ID, &s.Pipeline, &s.Position); serr != nil {
				return serr
			}
			out.Stages = append(out.Stages, s)
		}
		if rerr := rows.Err(); rerr != nil {
			return rerr
		}
		rows, err = tx.Query(t.Context(), `SELECT d.id, d.business_line_id, d.pipeline_id, d.stage_id, coalesce(d.owner_id, '00000000-0000-0000-0000-000000000000'),
			d.status, d.deleted_at IS NOT NULL, d.created_at,
			coalesce((SELECT array_agg(c.to_stage_id ORDER BY c.changed_at, c.id) FROM deal_stage_changes c WHERE c.deal_id = d.id), '{}'),
			coalesce((SELECT array_agg(c.changed_at ORDER BY c.changed_at, c.id) FROM deal_stage_changes c WHERE c.deal_id = d.id), '{}'),
			(SELECT c.from_stage_id FROM deal_stage_changes c WHERE c.deal_id = d.id ORDER BY c.changed_at, c.id LIMIT 1)
			FROM deals d`)
		if err != nil {
			return err
		}
		for rows.Next() {
			var (
				d     model.Deal
				to    []uuid.UUID
				at    []time.Time
				first *uuid.UUID
			)
			if serr := rows.Scan(&d.ID, &d.Line, &d.Pipeline, &d.Stage, &d.Owner, &d.Status, &d.Deleted, &d.CreatedAt, &to, &at, &first); serr != nil {
				return serr
			}
			switch {
			case len(to) == 0:
				d.Entries = append(d.Entries, model.Entry{Stage: d.Stage, At: d.CreatedAt})
			case first != nil:
				d.Entries = append(d.Entries, model.Entry{Stage: *first, At: d.CreatedAt})
			}
			for i := range to {
				d.Entries = append(d.Entries, model.Entry{Stage: to[i], At: at[i]})
			}
			out.Deals = append(out.Deals, d)
		}
		if rerr := rows.Err(); rerr != nil {
			return rerr
		}
		rows, err = tx.Query(t.Context(), "SELECT business_line_id, source, status, deleted_at IS NOT NULL, created_at FROM leads")
		if err != nil {
			return err
		}
		for rows.Next() {
			var l model.Lead
			if serr := rows.Scan(&l.Line, &l.Source, &l.Status, &l.Deleted, &l.CreatedAt); serr != nil {
				return serr
			}
			out.Leads = append(out.Leads, l)
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatalf("read the workspace: %v", err)
	}
	return out
}

// Against crm-core (docs/SPEC.md R-3.16.11): on the demo workspace, seeded through the real commands
// with backdated stage changes, every pipeline's funnel over the last 120 days and the lead conversion
// equal the reference model over the same rows; the demo's funnels are not all empty.
func TestConversionOnTheDemo(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	logger, _ := testutil.CaptureLogs(t)
	now := time.Now()
	plan := demo.New(11, now)
	if _, err := demo.Seed(t.Context(), &demo.Config{Store: e.store, Registry: app.Commands(nil), Logger: logger}, c.ws, &plan); err != nil {
		t.Fatalf("seed: %v", err)
	}
	ws := e.demoWorkspace(t, c.ws)
	ps, err := pipeline.NewReader(e.store).Pipelines(t.Context(), c.owner, pipeline.Filter{Archived: true})
	if err != nil || len(ps) == 0 {
		t.Fatalf("pipelines %v %v", ps, err)
	}
	today := period.Today(now, time.UTC)
	p, err := period.New(today.AddDays(-120), today, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	span := spans(&p, "")[0]
	cohort := 0
	for _, pl := range ps {
		r, err := e.reports.Conversion(t.Context(), c.owner, &report.ConversionInput{
			FilterInput: report.FilterInput{Pipeline: pl.ID}, PeriodInput: report.PeriodInput{From: p.From.String(), To: p.To.String()},
		})
		if err != nil {
			t.Fatal(err)
		}
		if got, want := funnelAsModel(r.Funnel), wantFunnel(&ws, model.Scope{All: true}, model.Filter{Pipeline: pl.ID}, &span); !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n got  %+v\n want %+v", pl.Name, got, want)
		}
		if got, want := leadsAsModel(&r.Leads), model.LeadsReport(&ws, model.Scope{All: true}, uuid.Nil, &span); !reflect.DeepEqual(got, want) {
			t.Errorf("leads:\n got  %+v\n want %+v", got, want)
		}
		checkConversion(t, &r)
		cohort += r.Funnel.Cohort
	}
	if cohort == 0 {
		t.Error("the demo's funnels are all empty")
	}
}
