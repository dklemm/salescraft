package report_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/app"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/demo"
	"github.com/chaordic-io/crm/server/internal/money"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/report"
	"github.com/chaordic-io/crm/server/internal/report/model"
	"github.com/chaordic-io/crm/server/internal/testutil"
)

// world is a random workspace built through the commands, and the same deals as the model holds them.
type world struct {
	c         cast
	mia       *command.Actor // a member with every line
	lines     []uuid.UUID
	pipelines []pipeline.Pipeline // with their stages' final probabilities
	model     model.Workspace
}

// tracked is a deal as the test knows it, apart from the database.
type tracked struct {
	model.Deal
	motion deal.Motion
}

// drawMotion is the motion fields of a deal of the motion type, a value up to 10^13 minor units,
// sometimes one field short (unpriced).
func drawMotion(t *rapid.T, motion pipeline.MotionType) deal.Motion {
	opt := func(label string, hi int64) *int64 {
		if rapid.IntRange(0, 5).Draw(t, label+"Missing") == 0 {
			return nil
		}
		return i64(rapid.Int64Range(0, hi).Draw(t, label))
	}
	var m deal.Motion
	switch motion {
	case pipeline.MotionConsulting:
		m.FeeType = rapid.SampledFrom([]deal.FeeType{deal.FeeFixed, deal.FeeTimeAndMaterials, deal.FeeRetainer, ""}).Draw(t, "feeType")
		switch m.FeeType {
		case deal.FeeFixed:
			m.FixedFeeMinor = opt("fixedFee", 10_000_000_000_000)
		case deal.FeeTimeAndMaterials:
			m.RateMinor, m.RateUnit = opt("rate", 1_000_000_000), deal.RateDay
			if rapid.Bool().Draw(t, "units") {
				u, err := money.NewDecimal(rapid.Int64Range(0, 1_000_000).Draw(t, "unitsCents"), 2)
				if err != nil {
					t.Fatalf("units: %v", err)
				}
				m.EstimatedUnits = &u
			}
		case deal.FeeRetainer:
			m.MonthlyFeeMinor = opt("monthlyFee", 10_000_000_000)
			if rapid.Bool().Draw(t, "months") {
				n := rapid.IntRange(1, 600).Draw(t, "retainerMonths")
				m.RetainerMonths = &n
			}
		}
	case pipeline.MotionSaaSSales:
		m.MRRMinor = opt("mrr", 800_000_000_000)
	default:
		m.AmountMinor = opt("amount", 10_000_000_000_000)
	}
	return m
}

// probability is a win probability: often 0 or 100, otherwise any.
func drawProbability(t *rapid.T, label string) int {
	return rapid.OneOf(rapid.SampledFrom([]int{0, 100}), rapid.IntRange(0, 100)).Draw(t, label)
}

// newWorld builds a random workspace: lines in several currencies with pipelines of each motion,
// stages with random probabilities, deals owned by the owner, another member or nobody, moved, won,
// lost, reopened, deleted and restored.
func (e env) newWorld(t *rapid.T) *world {
	w := &world{c: e.newCast(t)}
	w.mia = e.member(t, w.c.ws, "Mia", command.RoleMember)
	templates := []pipeline.Template{pipeline.TemplateConsulting, pipeline.TemplateSaaSSales, pipeline.TemplateGeneric}
	for i := range rapid.IntRange(1, 3).Draw(t, "lines") {
		tmpl := rapid.SampledFrom(templates).Draw(t, "template")
		line, p := e.newLine(t, w.c.owner, fmt.Sprintf("Line %d", i), rapid.SampledFrom([]string{"EUR", "CHF", "JPY"}).Draw(t, "currency"), tmpl)
		w.lines = append(w.lines, line)
		w.pipelines = append(w.pipelines, p)
		if rapid.Bool().Draw(t, "secondPipeline") {
			w.pipelines = append(w.pipelines, e.newPipeline(t, w.c.owner, line, "Second", rapid.SampledFrom(templates).Draw(t, "secondTemplate")))
		}
	}
	for i := range w.pipelines {
		for j := range w.pipelines[i].Stages {
			s := &w.pipelines[i].Stages[j]
			if rapid.Bool().Draw(t, "changeProbability") {
				prob := drawProbability(t, "probability")
				e.must(t, w.c.owner, "stage.update", pipeline.UpdateStageInput{StageID: s.ID, WinProbability: &prob}, s.Version)
				s.WinProbability = prob
			}
			w.model.Stages = append(w.model.Stages, model.Stage{ID: s.ID, Pipeline: s.PipelineID, Position: s.Position, WinProbability: s.WinProbability})
		}
	}
	lost := e.lostReason(t, w.c.owner)
	for range rapid.IntRange(0, 10).Draw(t, "deals") {
		d := e.newTrackedDeal(t, w)
		for range rapid.IntRange(0, 3).Draw(t, "ops") {
			e.step(t, w, &d, lost)
		}
		val, err := deal.Value(pipeline.MotionType(d.Motion), &d.motion)
		if err != nil {
			t.Fatalf("value: %v", err)
		}
		d.Value, d.Unpriced = val.Value, val.Incomplete != nil
		w.model.Deals = append(w.model.Deals, d.Deal)
	}
	return w
}

func (e env) newTrackedDeal(t *rapid.T, w *world) tracked {
	p := w.pipelines[rapid.IntRange(0, len(w.pipelines)-1).Draw(t, "pipeline")]
	stage := p.Stages[rapid.IntRange(0, len(p.Stages)-1).Draw(t, "stage")]
	in := deal.CreateDealInput{PipelineID: p.ID, StageID: &stage.ID, Title: "Deal", Motion: drawMotion(t, p.MotionType)}
	if rapid.Bool().Draw(t, "otherCurrency") {
		in.Currency = money.Code(rapid.SampledFrom([]string{"EUR", "USD", "BHD"}).Draw(t, "currency"))
	}
	owner := rapid.IntRange(0, 2).Draw(t, "owner")
	if owner == 1 {
		in.OwnerID = &w.mia.ID
	}
	created := mustRun[deal.Deal](t, e, w.c.owner, "deal.create", in)
	if owner == 2 {
		e.must(t, w.c.owner, "deal.update", deal.UpdateDealInput{DealID: created.ID, OwnerID: &uuid.Nil})
		created.OwnerID = nil
	}
	d := tracked{motion: in.Motion, Deal: model.Deal{
		ID: created.ID, Line: p.BusinessLineID, Pipeline: p.ID, Stage: stage.ID, Motion: string(p.MotionType),
		Currency: string(created.Currency), Status: "open",
	}}
	if created.OwnerID != nil {
		d.Owner = *created.OwnerID
	}
	return d
}

// step changes the deal as one command would: a move (within its pipeline or to another of its line
// and motion type), a win, a loss, a reopen, a delete or a restore.
func (e env) step(t *rapid.T, w *world, d *tracked, lost uuid.UUID) {
	target := deal.Target{DealID: d.ID}
	switch {
	case d.Deleted:
		e.must(t, w.c.owner, "deal.restore", target)
		d.Deleted = false
	case rapid.IntRange(0, 4).Draw(t, "delete") == 0:
		e.must(t, w.c.owner, "deal.delete", target)
		d.Deleted = true
	case d.Status != "open":
		e.must(t, w.c.owner, "deal.reopen", target)
		d.Status = "open"
	default:
		switch rapid.SampledFrom([]string{"move", "win", "lose"}).Draw(t, "op") {
		case "move":
			var to []pipeline.Pipeline
			for i := range w.pipelines {
				if p := &w.pipelines[i]; p.BusinessLineID == d.Line && string(p.MotionType) == d.Motion {
					to = append(to, *p)
				}
			}
			p := to[rapid.IntRange(0, len(to)-1).Draw(t, "toPipeline")]
			s := p.Stages[rapid.IntRange(0, len(p.Stages)-1).Draw(t, "toStage")]
			e.must(t, w.c.owner, "deal.move", deal.MoveDealInput{DealID: d.ID, StageID: s.ID})
			d.Pipeline, d.Stage = p.ID, s.ID
		case "win":
			e.must(t, w.c.owner, "deal.win", target)
			d.Status = "won"
		default:
			e.must(t, w.c.owner, "deal.lose", deal.LoseDealInput{DealID: d.ID, LostReasonID: lost})
			d.Status = "lost"
		}
	}
}

// asModel is the report as the model answers it.
func asModel(r *report.PipelineReport) model.Pipeline {
	out := model.Pipeline{Rows: map[uuid.UUID]model.Figures{}, Total: figuresOf(&r.Total)}
	for i := range r.Rows {
		id := uuid.Nil
		if r.Rows[i].Key.ID != nil {
			id = *r.Rows[i].Key.ID
		}
		out.Rows[id] = figuresOf(&r.Rows[i].DealFigures)
	}
	return out
}

func figuresOf(f *report.DealFigures) model.Figures {
	out := model.Figures{Count: f.Count, Unpriced: f.Unpriced}
	for _, v := range f.Values {
		if out.Money == nil {
			out.Money = map[model.Key]model.Amounts{}
		}
		out.Money[model.Key{Currency: string(v.Currency), Kind: string(v.Kind)}] = model.Amounts{Total: v.TotalMinor, Weighted: v.WeightedMinor}
	}
	return out
}

// Property (docs/SPEC.md R-3.16.1, R-3.16.2, R-3.16.3, R-3.16.4, R-3.16.7, R-2.6): on random workspaces, the pipeline report equals
// the reference model field by field, for the owner and for a member with chosen lines (whose report
// is the one of a workspace holding only their lines' deals), with every filter and grouping; a
// filter naming a line or pipeline hidden from the reader, or none, is the same 404 as a missing one.
// Invariants checked directly: the rows sum to the total (counts and amounts); weighted ≤ total per
// key; a stage at 100 % weighs its total, at 0 % nothing; stages in position order; values in order.
func TestPipelineMatchesTheModel(t *testing.T) {
	e := newEnv(t)
	rapid.Check(t, func(t *rapid.T) {
		w := e.newWorld(t)
		chosen := rapid.SliceOfNDistinct(rapid.SampledFrom(w.lines), 1, len(w.lines), rapid.ID).Draw(t, "chosen")
		member := e.member(t, w.c.ws, "Max", command.RoleMember, chosen...)
		for range 4 {
			reader, scope := w.c.owner, model.Scope{All: true}
			if rapid.Bool().Draw(t, "asMember") {
				reader, scope = member, model.Scope{Lines: chosen}
			}
			in, wantErr := w.drawInput(t, reader)
			r, err := e.reports.Pipeline(context.Background(), reader, &in)
			if wantErr != nil {
				wantError(t, err, wantErr)
				continue
			}
			if err != nil {
				t.Fatalf("report %+v: %v", in, err)
			}
			groupBy := string(r.GroupBy)
			want := model.PipelineReport(&w.model, scope, model.Filter{BusinessLine: in.BusinessLine, Pipeline: in.Pipeline, Owner: in.Owner}, groupBy)
			if groupBy == "none" {
				want.Rows = map[uuid.UUID]model.Figures{}
			}
			if got := asModel(&r); !reflect.DeepEqual(got, want) {
				t.Fatalf("report %+v by %s:\n got  %+v\n want %+v", in, groupBy, got, want)
			}
			checkInvariants(t, &r)
		}
	})
}

// drawInput is a random input for the reader, and the refusal it must get, if any.
func (w *world) drawInput(t *rapid.T, reader *command.Actor) (report.PipelineInput, *command.Error) {
	var (
		in   report.PipelineInput
		want *command.Error
	)
	switch rapid.IntRange(0, 4).Draw(t, "filter") {
	case 1:
		in.BusinessLine = rapid.SampledFrom(append(slices.Clone(w.lines), uuid.Must(uuid.NewV7()))).Draw(t, "line")
		if !slices.Contains(w.lines, in.BusinessLine) || !reader.CanAccessLine(in.BusinessLine) {
			want = pipeline.ErrBusinessLineNotFound
		}
	case 2:
		p := rapid.SampledFrom(w.pipelines).Draw(t, "pipeline")
		in.Pipeline = p.ID
		if rapid.IntRange(0, 5).Draw(t, "missingPipeline") == 0 {
			in.Pipeline = uuid.Must(uuid.NewV7())
		}
		if in.Pipeline != p.ID || !reader.CanAccessLine(p.BusinessLineID) {
			want = pipeline.ErrPipelineNotFound
		}
	case 3:
		in.Owner = rapid.SampledFrom([]uuid.UUID{w.c.owner.ID, w.mia.ID, uuid.Must(uuid.NewV7())}).Draw(t, "owner")
		if in.Owner != w.c.owner.ID && in.Owner != w.mia.ID {
			want = report.ErrMemberNotFound
		}
	case 4:
		in.BusinessLine = rapid.SampledFrom(w.lines).Draw(t, "line")
		in.Owner = rapid.SampledFrom([]uuid.UUID{w.c.owner.ID, w.mia.ID}).Draw(t, "owner")
		if !reader.CanAccessLine(in.BusinessLine) {
			want = pipeline.ErrBusinessLineNotFound
		}
	}
	groupings := []report.GroupBy{"", report.GroupPipeline, report.GroupBusinessLine, report.GroupOwner, report.GroupNone}
	if in.Pipeline != uuid.Nil {
		groupings = append(groupings, report.GroupStage)
	}
	in.GroupBy = rapid.SampledFrom(groupings).Draw(t, "groupBy")
	return in, want
}

// checkInvariants checks what holds of every pipeline report whatever the deals.
func checkInvariants(t fataler, r *report.PipelineReport) {
	t.Helper()
	sum := model.Figures{}
	for i := range r.Rows {
		row := &r.Rows[i]
		f := figuresOf(&row.DealFigures)
		sum.Count += f.Count
		sum.Unpriced += f.Unpriced
		for k, a := range f.Money {
			if sum.Money == nil {
				sum.Money = map[model.Key]model.Amounts{}
			}
			s := sum.Money[k]
			sum.Money[k] = model.Amounts{Total: s.Total + a.Total, Weighted: s.Weighted + a.Weighted}
		}
		if r.GroupBy == report.GroupStage {
			if row.Key.Position != i+1 || row.Key.WinProbability == nil {
				t.Fatalf("stage row %d: %+v", i, row.Key)
			}
			for _, v := range row.Values {
				if p := *row.Key.WinProbability; (p == 100 && v.WeightedMinor != v.TotalMinor) || (p == 0 && v.WeightedMinor != 0) {
					t.Fatalf("a stage at %d %% weighs %d of %d", p, v.WeightedMinor, v.TotalMinor)
				}
			}
		}
	}
	if r.GroupBy != report.GroupNone && !reflect.DeepEqual(sum, figuresOf(&r.Total)) {
		t.Fatalf("the rows sum to %+v, the total is %+v", sum, r.Total)
	}
	if r.Total.Unpriced > r.Total.Count {
		t.Fatalf("unpriced %d of %d", r.Total.Unpriced, r.Total.Count)
	}
	for i, v := range r.Total.Values {
		if v.WeightedMinor > v.TotalMinor || v.WeightedMinor < 0 {
			t.Fatalf("weighted %d of %d", v.WeightedMinor, v.TotalMinor)
		}
		if i > 0 && (r.Total.Values[i-1].Currency > v.Currency || (r.Total.Values[i-1].Currency == v.Currency && r.Total.Values[i-1].Kind >= v.Kind)) {
			t.Fatalf("values out of order: %+v", r.Total.Values)
		}
	}
}

// The rows, named and in order: by pipeline, by line name then position, each with its line; by line,
// by name; by owner, by name, the deals without an owner last; none, the total alone. The answer
// echoes its filters and grouping, and is as of its transaction.
func TestPipelineRows(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	zoe := e.member(t, c.ws, "zoe", command.RoleMember)
	ben := e.member(t, c.ws, "Ben", command.RoleMember)
	product, saas := e.newLine(t, c.owner, "product X", "CHF", pipeline.TemplateSaaSSales)
	advisory, consulting := e.newLine(t, c.owner, "Advisory", "EUR", pipeline.TemplateConsulting)
	extra := e.newPipeline(t, c.owner, advisory, "Audits", pipeline.TemplateGeneric)
	create := func(p *pipeline.Pipeline, owner *uuid.UUID, m deal.Motion) {
		in := deal.CreateDealInput{PipelineID: p.ID, Title: "Deal", Motion: m}
		if *owner != uuid.Nil {
			in.OwnerID = owner
		}
		d := mustRun[deal.Deal](t, e, c.owner, "deal.create", in)
		if *owner == uuid.Nil {
			e.must(t, c.owner, "deal.update", deal.UpdateDealInput{DealID: d.ID, OwnerID: &uuid.Nil})
		}
	}
	create(&saas, &zoe.ID, deal.Motion{MRRMinor: i64(100)})
	create(&extra, &ben.ID, deal.Motion{AmountMinor: i64(5)})
	create(&consulting, &uuid.Nil, deal.Motion{FeeType: deal.FeeFixed, FixedFeeMinor: i64(7)})
	before := time.Now()

	ids := func(r *report.PipelineReport) []string {
		var out []string
		for _, row := range r.Rows {
			out = append(out, row.Key.Name)
		}
		return out
	}
	r := e.pipelineReport(t, c.owner, &report.PipelineInput{})
	if r.GroupBy != report.GroupPipeline || !slices.Equal(ids(&r), []string{"Advisory", "Audits", "product X"}) || r.AsOf.After(time.Now()) || r.AsOf.Before(before.Add(-time.Minute)) {
		t.Errorf("by pipeline: %s %v as of %v", r.GroupBy, ids(&r), r.AsOf)
	}
	if *r.Rows[1].Key.BusinessLineID != advisory || *r.Rows[2].Key.BusinessLineID != product {
		t.Errorf("the pipelines' lines: %+v", r.Rows)
	}
	r = e.pipelineReport(t, c.owner, &report.PipelineInput{GroupBy: report.GroupBusinessLine})
	if !slices.Equal(ids(&r), []string{"Advisory", "product X"}) || r.Rows[0].Count != 2 {
		t.Errorf("by line: %v %+v", ids(&r), r.Rows)
	}
	r = e.pipelineReport(t, c.owner, &report.PipelineInput{GroupBy: report.GroupOwner})
	if !slices.Equal(ids(&r), []string{"Ben", "zoe", ""}) || r.Rows[2].Key.ID != nil || *r.Rows[0].Key.ID != ben.ID {
		t.Errorf("by owner: %v %+v", ids(&r), r.Rows)
	}
	r = e.pipelineReport(t, c.owner, &report.PipelineInput{GroupBy: report.GroupNone, FilterInput: report.FilterInput{BusinessLine: advisory}})
	if len(r.Rows) != 0 || r.Total.Count != 2 || r.Filters.BusinessLine == nil || *r.Filters.BusinessLine != advisory || r.Filters.Pipeline != nil {
		t.Errorf("none: %+v", r)
	}
	r = e.pipelineReport(t, c.owner, &report.PipelineInput{FilterInput: report.FilterInput{Pipeline: saas.ID}})
	if r.GroupBy != report.GroupStage || len(r.Rows) != len(saas.Stages) || r.Rows[0].Count != 1 || r.Rows[0].Values[0].Kind != report.KindARR ||
		r.Rows[0].Values[0].TotalMinor != 1200 || r.Rows[1].Count != 0 || len(r.Rows[1].Values) != 0 {
		t.Errorf("by stage: %+v", r.Rows)
	}

	_, err := e.reports.Pipeline(t.Context(), c.owner, &report.PipelineInput{GroupBy: report.GroupStage})
	wantError(t, err, command.Invalid(command.CodeInvalidInput, ""))
	_, err = e.reports.Pipeline(t.Context(), c.owner, &report.PipelineInput{GroupBy: "week"})
	wantError(t, err, command.Invalid(command.CodeInvalidInput, ""))
	if _, err = e.reports.Pipeline(t.Context(), nil, &report.PipelineInput{}); err == nil {
		t.Error("a report without an actor")
	}
}

// A figure beyond deal.MaxExactMinor (2^53-1) is refused with 422 amount_out_of_range rather than
// answered inexactly (docs/SPEC.md R-3.16.6): nine deals at deal.MaxAmountMinor (10^15 each,
// 9×10^15 in total) are answered exactly, a tenth makes the total too large, whatever the grouping;
// a filter that narrows the report back below the limit answers it again.
func TestPipelineFigureOutOfRange(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	mia := e.member(t, c.ws, "Mia", command.RoleMember)
	_, p := e.newLine(t, c.owner, "Big", "EUR", pipeline.TemplateGeneric)
	create := func(owner *command.Actor) {
		mustRun[deal.Deal](t, e, c.owner, "deal.create", deal.CreateDealInput{
			PipelineID: p.ID, Title: "Big", OwnerID: &owner.ID, Motion: deal.Motion{AmountMinor: i64(deal.MaxAmountMinor)},
		})
	}
	for range 9 {
		create(c.owner)
	}
	r := e.pipelineReport(t, c.owner, &report.PipelineInput{GroupBy: report.GroupNone})
	if len(r.Total.Values) != 1 || r.Total.Values[0].TotalMinor != 9*deal.MaxAmountMinor || r.Total.Values[0].TotalMinor > deal.MaxExactMinor {
		t.Fatalf("nine deals at the largest value: %+v", r.Total)
	}

	create(mia)
	groupings := []report.GroupBy{report.GroupNone, report.GroupPipeline, report.GroupBusinessLine, report.GroupOwner, report.GroupStage}
	for _, g := range groupings {
		_, err := e.reports.Pipeline(t.Context(), c.owner, &report.PipelineInput{GroupBy: g, FilterInput: report.FilterInput{Pipeline: p.ID}})
		wantError(t, err, command.Invalid(money.CodeOutOfRange, ""))
	}
	r = e.pipelineReport(t, c.owner, &report.PipelineInput{GroupBy: report.GroupOwner, FilterInput: report.FilterInput{Owner: c.owner.ID}})
	if r.Total.Count != 9 || r.Total.Values[0].TotalMinor != 9*deal.MaxAmountMinor || len(r.Rows) != 1 {
		t.Errorf("narrowed to the owner's nine deals: %+v", r)
	}
}

// Another workspace's deals never count, and its line, pipeline or member named in a filter is not
// found, as if it did not exist.
func TestPipelineIsolation(t *testing.T) {
	e := newEnv(t)
	a, b := e.newCast(t), e.newCast(t)
	_, pa := e.newLine(t, a.owner, "Mine", "EUR", pipeline.TemplateGeneric)
	lb, pb := e.newLine(t, b.owner, "Theirs", "EUR", pipeline.TemplateGeneric)
	mustRun[deal.Deal](t, e, a.owner, "deal.create", deal.CreateDealInput{PipelineID: pa.ID, Title: "Mine", Motion: deal.Motion{AmountMinor: i64(10)}})
	mustRun[deal.Deal](t, e, b.owner, "deal.create", deal.CreateDealInput{PipelineID: pb.ID, Title: "Theirs", Motion: deal.Motion{AmountMinor: i64(1000)}})
	r := e.pipelineReport(t, a.owner, &report.PipelineInput{GroupBy: report.GroupNone})
	if r.Total.Count != 1 || r.Total.Values[0].TotalMinor != 10 {
		t.Errorf("a's report: %+v", r.Total)
	}
	for _, c := range []struct {
		in   report.FilterInput
		want *command.Error
	}{
		{report.FilterInput{BusinessLine: lb}, pipeline.ErrBusinessLineNotFound},
		{report.FilterInput{Pipeline: pb.ID}, pipeline.ErrPipelineNotFound},
		{report.FilterInput{Owner: b.owner.ID}, report.ErrMemberNotFound},
	} {
		_, err := e.reports.Pipeline(t.Context(), a.owner, &report.PipelineInput{FilterInput: c.in})
		wantError(t, err, c.want)
	}
}

// The report runs in a read-only REPEATABLE READ transaction with its statement timeout (docs/SPEC.md
// R-3.16.6): a statement
// that waits past it (here on a lock another transaction holds) fails the report with ErrTimeout. The
// span of the request gets the report's grouping and row count, nothing else.
func TestPipelineTimeoutAndSpan(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	_, p := e.newLine(t, c.owner, "Partners", "EUR", pipeline.TemplateGeneric)

	rec := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec))
	ctx, span := tp.Tracer("test").Start(t.Context(), "request")
	if _, err := e.reports.Pipeline(ctx, c.owner, &report.PipelineInput{FilterInput: report.FilterInput{Pipeline: p.ID}}); err != nil {
		t.Fatal(err)
	}
	span.End()
	attrs := rec.Ended()[0].Attributes()
	if !slices.Contains(attrs, attribute.String("report.group_by", "stage")) || !slices.Contains(attrs, attribute.Int("report.rows", len(p.Stages))) || len(attrs) != 2 {
		t.Errorf("span attributes %v", attrs)
	}

	lock, err := e.db.Owner.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Rollback(context.Background()) }()
	if _, err = lock.Exec(t.Context(), "LOCK TABLE deals IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	quick := report.NewReader(e.store, report.WithTimeout(200*time.Millisecond))
	_, err = quick.Pipeline(t.Context(), c.owner, &report.PipelineInput{})
	if !errors.Is(err, report.ErrTimeout) {
		t.Errorf("a report waiting past its timeout: %v", err)
	}
}

// Against crm-core (docs/SPEC.md R-3.16.7): on the demo workspace, seeded through the real commands
// with backdated history, every pipeline's report by stage equals its board: per stage the count of
// open deals, and per currency their total and weighted total.
func TestPipelineEqualsTheBoardOnTheDemo(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	logger, _ := testutil.CaptureLogs(t)
	plan := demo.New(11, time.Now())
	if _, err := demo.Seed(t.Context(), &demo.Config{Store: e.store, Registry: app.Commands(nil), Logger: logger}, c.ws, &plan); err != nil {
		t.Fatalf("seed: %v", err)
	}
	ps, err := pipeline.NewReader(e.store).Pipelines(t.Context(), c.owner, pipeline.Filter{Archived: true})
	if err != nil || len(ps) == 0 {
		t.Fatalf("pipelines %v %v", ps, err)
	}
	open := 0
	for _, p := range ps {
		board, err := e.deals.Board(t.Context(), c.owner, p.ID, &deal.BoardFilter{}, nil, 1)
		if err != nil {
			t.Fatal(err)
		}
		r := e.pipelineReport(t, c.owner, &report.PipelineInput{FilterInput: report.FilterInput{Pipeline: p.ID}})
		if len(r.Rows) != len(board.Stages) {
			t.Fatalf("%s: %d rows, %d columns", p.Name, len(r.Rows), len(board.Stages))
		}
		for i, col := range board.Stages {
			row := r.Rows[i]
			var totals []deal.Total
			for _, v := range row.Values {
				totals = append(totals, deal.Total{Currency: v.Currency, ValueMinor: v.TotalMinor, WeightedValueMinor: v.WeightedMinor})
			}
			if *row.Key.ID != col.Stage.ID || row.Count != col.Count || !slices.Equal(totals, col.Totals) && (len(totals) != 0 || len(col.Totals) != 0) {
				t.Errorf("%s, stage %s: report %d %+v, board %d %+v", p.Name, col.Stage.Name, row.Count, totals, col.Count, col.Totals)
			}
			open += row.Count
		}
	}
	if all := e.pipelineReport(t, c.owner, &report.PipelineInput{GroupBy: report.GroupNone}); open == 0 || all.Total.Count != open {
		t.Errorf("%d open deals on the boards, %d in the report", open, all.Total.Count)
	}
}
