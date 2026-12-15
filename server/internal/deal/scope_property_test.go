package deal_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/pipeline"
)

// Property (docs/SPEC.md R-2.6, R-3.6.9): a member restricted to some lines sees exactly the deals of
// their lines through every query (the list, a page at a time, a deal's page, the boards), and every
// deal command naming a deal of another line answers as if it did not exist (404 deal_not_found);
// creating one in another line's pipeline is 404 pipeline_not_found, and moving a deal of theirs to
// another line's stage is 404 stage_not_found.
func TestLineScopeProperty(t *testing.T) {
	e := newEnv(t)
	rapid.Check(t, func(rt *rapid.T) {
		c := e.newCast(rt)
		type linePipe struct {
			line uuid.UUID
			p    pipeline.Pipeline
		}
		lines := make([]linePipe, rapid.IntRange(2, 4).Draw(rt, "lines"))
		for i := range lines {
			lines[i].line, lines[i].p = e.newLine(rt, c.owner, "Line "+uuid.NewString(), "EUR", pipeline.TemplateGeneric)
		}
		visible := rapid.SliceOfNDistinct(rapid.IntRange(0, len(lines)-1), 1, len(lines)-1, rapid.ID).Draw(rt, "visible")
		var deals []deal.Deal
		for range rapid.IntRange(1, 8).Draw(rt, "deals") {
			l := lines[rapid.IntRange(0, len(lines)-1).Draw(rt, "line")]
			stage := l.p.Stages[rapid.IntRange(0, len(l.p.Stages)-1).Draw(rt, "stage")]
			deals = append(deals, mustRun[deal.Deal](rt, e, c.owner, "deal.create", deal.CreateDealInput{
				PipelineID: l.p.ID, StageID: &stage.ID, Title: "Deal", Motion: deal.Motion{AmountMinor: i64(rapid.Int64Range(0, 1000).Draw(rt, "amount"))},
			}))
		}
		var seeLines []uuid.UUID
		for _, i := range visible {
			seeLines = append(seeLines, lines[i].line)
		}
		m := e.member(rt, c.ws, command.RoleMember, seeLines...)
		sees := func(d *deal.Deal) bool { return slices.Contains(seeLines, d.BusinessLineID) }
		want := 0
		for i := range deals {
			if sees(&deals[i]) {
				want++
			}
		}

		listed := e.deals(rt, m, &deal.Filter{})
		for i := range listed {
			if !sees(&listed[i]) {
				rt.Fatalf("the list shows a deal of a hidden line: %+v", listed[i])
			}
		}
		if len(listed) != want {
			rt.Fatalf("the member sees %d of the %d deals of their lines", len(listed), want)
		}
		var after *deal.Cursor
		paged := 0
		for {
			page, err := e.reader.Deals(context.Background(), m, &deal.Filter{}, after, 1)
			if err != nil {
				rt.Fatalf("page: %v", err)
			}
			if len(page) == 0 {
				break
			}
			if !sees(&page[0]) {
				rt.Fatalf("a page shows a deal of a hidden line: %+v", page[0])
			}
			paged++
			if len(page) < 2 {
				break
			}
			after = &deal.Cursor{ID: page[0].ID}
		}
		if paged != want {
			rt.Fatalf("pages show %d of %d deals", paged, want)
		}

		for _, l := range lines {
			hidden := !slices.Contains(seeLines, l.line)
			b, err := e.reader.Board(context.Background(), m, l.p.ID, &deal.BoardFilter{}, nil, 100)
			if hidden {
				if !errors.Is(err, pipeline.ErrPipelineNotFound) {
					rt.Fatalf("a hidden line's board: %v", err)
				}
				if got := e.deals(rt, m, &deal.Filter{BusinessLine: l.line}); len(got) != 0 {
					rt.Fatalf("filtering by a hidden line shows %d deals", len(got))
				}
				_, err = e.run(m, "deal.create", deal.CreateDealInput{PipelineID: l.p.ID, Title: "X"})
				wantError(rt, err, pipeline.ErrPipelineNotFound)
				continue
			}
			if err != nil {
				rt.Fatalf("board: %v", err)
			}
			for _, col := range b.Stages {
				for i := range col.Deals {
					if !sees(&col.Deals[i]) {
						rt.Fatalf("a board shows a deal of a hidden line")
					}
				}
			}
		}

		reasons, err := pipeline.NewReader(e.store).LostReasons(context.Background(), c.owner, false)
		if err != nil || len(reasons) == 0 {
			rt.Fatalf("lost reasons: %v %v", reasons, err)
		}
		for i := range deals {
			d := &deals[i]
			_, err := e.reader.Deal(context.Background(), m, d.ID)
			if sees(d) {
				if err != nil {
					rt.Fatalf("a deal of the member's line: %v", err)
				}
				hiddenStage := lines[slices.IndexFunc(lines, func(l linePipe) bool { return !slices.Contains(seeLines, l.line) })].p.Stages[0].ID
				_, err = e.run(m, "deal.move", deal.MoveDealInput{DealID: d.ID, StageID: hiddenStage})
				wantError(rt, err, pipeline.ErrStageNotFound)
				continue
			}
			wantError(rt, err, deal.ErrDealNotFound)
			for name, in := range map[string]any{
				"deal.update":        deal.UpdateDealInput{DealID: d.ID, Title: ptr("X")},
				"deal.move":          deal.MoveDealInput{DealID: d.ID, StageID: d.StageID},
				"deal.win":           deal.Target{DealID: d.ID},
				"deal.lose":          deal.LoseDealInput{DealID: d.ID, LostReasonID: reasons[0].ID},
				"deal.reopen":        deal.Target{DealID: d.ID},
				"deal.delete":        deal.Target{DealID: d.ID},
				"deal.restore":       deal.Target{DealID: d.ID},
				"deal.add_person":    deal.AddPersonInput{DealID: d.ID, PersonID: uuid.Must(uuid.NewV7())},
				"deal.remove_person": deal.RemovePersonInput{DealID: d.ID, PersonID: uuid.Must(uuid.NewV7())},
			} {
				want := deal.ErrDealNotFound
				if name == "deal.move" {
					want = pipeline.ErrStageNotFound // the stage is the hidden line's too
				}
				_, err := e.run(m, name, in)
				wantError(rt, err, want)
			}
		}
	})
}
