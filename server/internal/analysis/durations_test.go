package analysis_test

import (
	"context"
	"errors"
	"math/big"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/analysis"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/report"
)

// durationsWorld is the hand-built history of the golden case: a consulting pipeline (stages 1–5)
// whose deals moved through Q4 2026, plus one that moved in September and one deleted.
type durationsWorld struct {
	w     ws
	mia   *command.Actor
	line  uuid.UUID
	pipe  pipeline.Pipeline
	other pipeline.Pipeline // of another line
}

func (e *env) newDurationsWorld(t *testing.T) durationsWorld {
	t.Helper()
	d := durationsWorld{w: e.newWorkspace(t)}
	d.line, d.pipe = e.newLine(t, d.w, "Consulting")
	_, d.other = e.newLine(t, d.w, "Training")
	d.mia = e.member(t, d.w.id, "Mia", command.RoleMember)
	reasons, err := pipeline.NewReader(e.store).LostReasons(t.Context(), d.w.owner, false)
	if err != nil || len(reasons) == 0 {
		t.Fatalf("lost reasons %v %v", reasons, err)
	}
	owner, p, sys := d.w.owner.ID, &d.pipe, d.w.sys

	// A: stage 1 for 2.5 days, stage 2 for 7.0, stage 3 for 1.5 until won.
	a := e.newDeal(t, d.w, utc(time.October, 1, 0), p, 1, owner).ID
	e.move(t, d.w, utc(time.October, 3, 12), a, p, 2)
	e.move(t, d.w, utc(time.October, 10, 12), a, p, 3)
	e.run(t, sys, utc(time.October, 12, 0), "deal.win", deal.Target{DealID: a})
	// B: stage 1 for 1.0, stage 2 for 2.0, still in stage 3 (no stay ended there).
	b := e.newDeal(t, d.w, utc(time.October, 2, 0), p, 1, owner).ID
	e.move(t, d.w, utc(time.October, 3, 0), b, p, 2)
	e.move(t, d.w, utc(time.October, 5, 0), b, p, 3)
	// C (Mia's): stage 1 for 4.0, stage 2 for 15.0 until lost.
	c := e.newDeal(t, d.w, utc(time.October, 1, 0), p, 1, d.mia.ID).ID
	e.move(t, d.w, utc(time.October, 5, 0), c, p, 2)
	e.run(t, sys, utc(time.October, 20, 0), "deal.lose", deal.LoseDealInput{DealID: c, LostReasonID: reasons[0].ID})
	// G: won after 1.0 day in stage 1, reopened, moved on: its stay in stage 1 is 5.0 days.
	g := e.newDeal(t, d.w, utc(time.October, 1, 0), p, 1, owner).ID
	e.run(t, sys, utc(time.October, 2, 0), "deal.win", deal.Target{DealID: g})
	e.run(t, sys, utc(time.October, 4, 0), "deal.reopen", deal.Target{DealID: g})
	e.move(t, d.w, utc(time.October, 6, 0), g, p, 2)
	// D: 2.0 days in stage 1, ending at 23:00 UTC on 30 September: 1 October in Zurich.
	dd := e.newDeal(t, d.w, utc(time.September, 28, 23), p, 1, owner).ID
	e.move(t, d.w, utc(time.September, 30, 23), dd, p, 2)
	// E: deleted, so never counted.
	gone := e.newDeal(t, d.w, utc(time.October, 1, 0), p, 1, owner).ID
	e.move(t, d.w, utc(time.October, 2, 0), gone, p, 2)
	e.run(t, sys, utc(time.October, 3, 0), "deal.delete", deal.Target{DealID: gone})
	// Another line's pipeline has its own deals.
	o := e.newDeal(t, d.w, utc(time.October, 1, 0), &d.other, 1, owner).ID
	e.move(t, d.w, utc(time.October, 2, 0), o, &d.other, 2)
	return d
}

// stagesOf are the answer's stages as (stays, median, p75), "-" for null.
func stagesOf(r *analysis.StageDurations) [][3]string {
	text := func(s *string) string {
		if s == nil {
			return "-"
		}
		return *s
	}
	out := make([][3]string, len(r.Stages))
	for i, s := range r.Stages {
		out[i] = [3]string{big.NewInt(int64(s.Stays)).String(), text(s.MedianDays), text(s.P75Days)}
	}
	return out
}

// The golden case, worked by hand (docs/SPEC.md R-3.13.9, stage_durations): stays end at the next stage
// or the deal's close; a reopened deal's closed time counts in its stay; open stays, deleted deals,
// stays ended before the period and other pipelines' deals do not count; the median is the mean of the
// two middles and p75 linear between neighbours, both rounded half to even to tenths of a day.
func TestStageDurationsGolden(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	d := e.newDurationsWorld(t)
	r := e.reader(utc(time.November, 16, 9))

	// Stage 1: 1.0, 2.5, 4.0, 5.0 → median 3.25 → 3.2; p75 at 2.25 → 4.25 → 4.2. Stage 2: 2.0, 7.0,
	// 15.0 → 7.0; p75 at 1.5 → 11.0. Stage 3: A's 1.5 only. Stages 4 and 5: none.
	want := [][3]string{{"4", "3.2", "4.2"}, {"3", "7.0", "11.0"}, {"1", "1.5", "1.5"}, {"0", "-", "-"}, {"0", "-", "-"}}
	explicit, err := r.StageDurations(t.Context(), d.w.owner, &analysis.DurationsInput{
		Pipeline: d.pipe.ID, PeriodInput: report.PeriodInput{From: "2026-10-01", To: "2026-12-31"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := stagesOf(&explicit); !slices.Equal(got, want) {
		t.Fatalf("stages %v, want %v", got, want)
	}
	for i, s := range explicit.Stages {
		if s.StageID != d.pipe.Stages[i].ID || s.Name != d.pipe.Stages[i].Name || s.Position != i+1 {
			t.Fatalf("stage %d is %+v, want %+v", i, s, d.pipe.Stages[i])
		}
	}
	if explicit.Period.From != "2026-10-01" || explicit.Period.To != "2026-12-31" || explicit.Period.TZ != "UTC" || explicit.PipelineID != d.pipe.ID {
		t.Fatalf("period %+v of %s", explicit.Period, explicit.PipelineID)
	}

	// No dates: this quarter at the reader's clock, the same answer.
	quarter, err := r.StageDurations(t.Context(), d.w.owner, &analysis.DurationsInput{Pipeline: d.pipe.ID})
	if err != nil || !slices.Equal(stagesOf(&quarter), want) || quarter.Period != explicit.Period {
		t.Fatalf("this quarter: %v %+v, %v", stagesOf(&quarter), quarter.Period, err)
	}

	// In Zurich D's stay ended on 1 October: stage 1 is 1.0, 2.0, 2.5, 4.0, 5.0 → median 2.5, p75 4.0.
	zurich, err := r.StageDurations(t.Context(), d.w.owner, &analysis.DurationsInput{
		Pipeline: d.pipe.ID, PeriodInput: report.PeriodInput{From: "2026-10-01", To: "2026-12-31", TZ: "Europe/Zurich"},
	})
	if err != nil || stagesOf(&zurich)[0] != [3]string{"5", "2.5", "4.0"} {
		t.Fatalf("Zurich: %v, %v", stagesOf(&zurich), err)
	}

	// Mia's deals: C only.
	mias, err := r.StageDurations(t.Context(), d.w.owner, &analysis.DurationsInput{Pipeline: d.pipe.ID, Owner: d.mia.ID})
	wantMia := [][3]string{{"1", "4.0", "4.0"}, {"1", "15.0", "15.0"}, {"0", "-", "-"}, {"0", "-", "-"}, {"0", "-", "-"}}
	if err != nil || !slices.Equal(stagesOf(&mias), wantMia) {
		t.Fatalf("Mia's: %v, %v", stagesOf(&mias), err)
	}

	// The deals behind every stay ended in September: D's stay in stage 1.
	september, err := r.StageDurations(t.Context(), d.w.owner, &analysis.DurationsInput{
		Pipeline: d.pipe.ID, PeriodInput: report.PeriodInput{From: "2026-09-01", To: "2026-09-30"},
	})
	if err != nil || stagesOf(&september)[0] != [3]string{"1", "2.0", "2.0"} || september.Stages[1].Stays != 0 {
		t.Fatalf("September: %v, %v", stagesOf(&september), err)
	}
}

// A pipeline of a line the reader may not see, of another workspace or of none is not found; an owner
// who is no member is not found; the pipeline is required and the period checked as the reports'.
func TestStageDurationsRefusals(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	d := e.newDurationsWorld(t)
	r := e.reader(utc(time.November, 16, 9))
	ctx := context.Background()
	trainer := e.member(t, d.w.id, "Tom", command.RoleMember, d.other.BusinessLineID)
	stranger := e.newWorkspace(t)

	_, err := r.StageDurations(ctx, trainer, &analysis.DurationsInput{Pipeline: d.pipe.ID})
	wantError(t, err, pipeline.ErrPipelineNotFound)
	_, err = r.StageDurations(ctx, stranger.owner, &analysis.DurationsInput{Pipeline: d.pipe.ID})
	wantError(t, err, pipeline.ErrPipelineNotFound)
	_, err = r.StageDurations(ctx, d.w.owner, &analysis.DurationsInput{Pipeline: uuid.Must(uuid.NewV7())})
	wantError(t, err, pipeline.ErrPipelineNotFound)
	_, err = r.StageDurations(ctx, d.w.owner, &analysis.DurationsInput{Pipeline: d.pipe.ID, Owner: uuid.Must(uuid.NewV7())})
	wantError(t, err, report.ErrMemberNotFound)
	_, err = r.StageDurations(ctx, d.w.owner, &analysis.DurationsInput{})
	wantError(t, err, command.Invalid(command.CodeInvalidInput, ""))
	for _, p := range []report.PeriodInput{{From: "2026-10-01"}, {From: "2026-10-02", To: "2026-10-01"}, {TZ: "Mars/Olympus"}} {
		_, err = r.StageDurations(ctx, d.w.owner, &analysis.DurationsInput{Pipeline: d.pipe.ID, PeriodInput: p})
		wantError(t, err, command.Invalid(command.CodeInvalidInput, ""))
	}

	// The trainer sees their own line's pipeline: its deal's stay in stage 1 (1.0 day).
	own, err := r.StageDurations(ctx, trainer, &analysis.DurationsInput{Pipeline: d.other.ID})
	if err != nil || stagesOf(&own)[0] != [3]string{"1", "1.0", "1.0"} {
		t.Fatalf("own line: %v, %v", stagesOf(&own), err)
	}
}

// A query that runs past its statement timeout is ErrTimeout (503 analysis_timeout), never a hang.
func TestAnalysisTimeout(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	d := e.newDurationsWorld(t)
	lock, err := e.db.Owner.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Rollback(context.Background()) }()
	if _, err = lock.Exec(t.Context(), "LOCK TABLE deal_stage_changes IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	r := analysis.NewReader(e.store, analysis.WithTimeout(100*time.Millisecond))
	_, err = r.StageDurations(t.Context(), d.w.owner, &analysis.DurationsInput{Pipeline: d.pipe.ID})
	var unavailable interface{ Unavailable() string }
	if !errors.Is(err, analysis.ErrTimeout) || !errors.As(err, &unavailable) || unavailable.Unavailable() != analysis.CodeTimeout {
		t.Fatalf("error %v, want the timeout", err)
	}
}

// Over random histories (moves, wins, losses, reopens at random times), stage_durations equals a model
// built from the definition: a deal's stays are its stage entries, each ending at the next entry or,
// for the last one of a deal that is closed now, at its latest close.
func TestStageDurationsModel(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	rapid.Check(t, func(rt *rapid.T) {
		w := e.newWorkspace(rt)
		_, p := e.newLine(rt, w, "Line")
		reasons, err := pipeline.NewReader(e.store).LostReasons(context.Background(), w.owner, false)
		if err != nil || len(reasons) == 0 {
			rt.Fatalf("lost reasons %v %v", reasons, err)
		}
		stays := make([][]int64, len(p.Stages))
		for range rapid.IntRange(1, 3).Draw(rt, "deals") {
			at := utc(time.January, 1, 0).Add(time.Duration(rapid.IntRange(0, 2000).Draw(rt, "start")) * time.Minute)
			stage := rapid.IntRange(1, len(p.Stages)).Draw(rt, "stage")
			id := e.newDeal(rt, w, at, &p, stage, w.owner.ID).ID
			entered, open, closedAt := at, true, time.Time{}
			for range rapid.IntRange(0, 5).Draw(rt, "steps") {
				at = at.Add(time.Duration(rapid.IntRange(1, 500).Draw(rt, "hours")) * time.Hour)
				switch {
				case !open:
					e.run(rt, w.sys, at, "deal.reopen", deal.Target{DealID: id})
					open = true
				case rapid.Bool().Draw(rt, "move"):
					to := rapid.IntRange(1, len(p.Stages)).Draw(rt, "to")
					e.move(rt, w, at, id, &p, to)
					if to != stage {
						stays[stage-1] = append(stays[stage-1], at.Sub(entered).Microseconds())
						stage, entered = to, at
					}
				case rapid.Bool().Draw(rt, "won"):
					e.run(rt, w.sys, at, "deal.win", deal.Target{DealID: id})
					open, closedAt = false, at
				default:
					e.run(rt, w.sys, at, "deal.lose", deal.LoseDealInput{DealID: id, LostReasonID: reasons[0].ID})
					open, closedAt = false, at
				}
			}
			if !open {
				stays[stage-1] = append(stays[stage-1], closedAt.Sub(entered).Microseconds())
			}
		}
		got, err := e.reader(utc(time.June, 1, 0)).StageDurations(context.Background(), w.owner, &analysis.DurationsInput{
			Pipeline: p.ID, PeriodInput: report.PeriodInput{From: "2026-01-01", To: "2026-12-31"},
		})
		if err != nil {
			rt.Fatal(err)
		}
		for i, s := range got.Stages {
			micros := slices.Sorted(slices.Values(stays[i]))
			if s.Stays != len(micros) || !equal(s.MedianDays, analysis.Percentile(micros, 2)) || !equal(s.P75Days, analysis.Percentile(micros, 3)) {
				rt.Fatalf("stage %d: %d stays %v %v, model %v", i+1, s.Stays, s.MedianDays, s.P75Days, micros)
			}
		}
	})
}

func equal(a, b *string) bool { return (a == nil && b == nil) || (a != nil && b != nil && *a == *b) }

// Percentile equals an exact rational reference: position quarters/4 × (n−1), linear between the two
// nearest values, in days rounded half to even to tenths; the 0th is the least, the 100th the greatest,
// and it never decreases with quarters.
func TestPercentileReference(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		values := rapid.SliceOfN(rapid.Int64Range(0, 400*86_400_000_000), 1, 30).Draw(t, "micros")
		// Lengths on tenths and twentieths of a day too, so ties to even happen.
		if rapid.Bool().Draw(t, "round") {
			for i := range values {
				values[i] -= values[i] % 4_320_000_000
			}
		}
		slices.Sort(values)
		prev := new(big.Rat).SetInt64(-1)
		for q := range int64(5) {
			got := analysis.Percentile(values, q)
			want := reference(values, q)
			if got == nil || *got != want {
				t.Fatalf("Percentile(%v, %d) = %v, want %s", values, q, got, want)
			}
			v, _ := new(big.Rat).SetString(*got)
			if v.Cmp(prev) < 0 {
				t.Fatalf("Percentile decreases at %d: %s after %s", q, v, prev)
			}
			prev = v
		}
		if *analysis.Percentile(values, 0) != reference(values[:1], 0) || *analysis.Percentile(values, 4) != reference(values[len(values)-1:], 0) {
			t.Fatalf("the ends of %v are not its least and greatest", values)
		}
	})
	if analysis.Percentile(nil, 2) != nil {
		t.Fatal("no lengths have a percentile")
	}
	for _, c := range []struct {
		micros []int64
		want   string
	}{
		{[]int64{0, 4_320_000_000}, "0.0"},                     // 0.025 days: 0.25 tenths → 0
		{[]int64{4_320_000_000 * 3, 4_320_000_000 * 3}, "0.2"}, // 0.15 days: 1.5 tenths, a tie → 2
		{[]int64{4_320_000_000 * 5, 4_320_000_000 * 5}, "0.2"}, // 0.25 days: 2.5 tenths, a tie → 2
	} {
		if got := analysis.Percentile(c.micros, 2); *got != c.want {
			t.Fatalf("median of %v = %s, want %s", c.micros, *got, c.want)
		}
	}
}

// reference is the percentile computed with exact rationals.
func reference(sorted []int64, quarters int64) string {
	n := int64(len(sorted))
	pos := new(big.Rat).SetFrac64(quarters*(n-1), 4)
	i := new(big.Int).Quo(pos.Num(), pos.Denom()).Int64()
	frac := new(big.Rat).Sub(pos, new(big.Rat).SetInt64(i))
	v := new(big.Rat).SetInt64(sorted[i])
	if frac.Sign() > 0 {
		v.Add(v, new(big.Rat).Mul(frac, new(big.Rat).SetInt64(sorted[i+1]-sorted[i])))
	}
	tenthsOfDay := new(big.Rat).Quo(new(big.Rat).Mul(v, big.NewRat(10, 1)), new(big.Rat).SetInt64(86_400_000_000))
	// Round half to even.
	floor := new(big.Int).Quo(tenthsOfDay.Num(), tenthsOfDay.Denom())
	rem := new(big.Rat).Sub(tenthsOfDay, new(big.Rat).SetInt(floor))
	switch rem.Cmp(big.NewRat(1, 2)) {
	case 1:
		floor.Add(floor, big.NewInt(1))
	case 0:
		if floor.Bit(0) == 1 {
			floor.Add(floor, big.NewInt(1))
		}
	}
	whole, tenth := new(big.Int).QuoRem(floor, big.NewInt(10), new(big.Int))
	return whole.String() + "." + tenth.String()
}
