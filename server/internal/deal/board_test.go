package deal_test

import (
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/money"
	"github.com/chaordic-io/crm/server/internal/pipeline"
)

// R-3.6.8: a pipeline's board has a column per stage, in order, each with the count of its open deals
// and their totals and weighted totals per currency (no conversion, D15), and its cards in rank
// order; won, lost and deleted deals are not on it; owner and tag filters narrow cards, counts and
// totals alike.
func TestBoardTotalsPerCurrency(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	_, p := e.newLine(t, c.owner, "Partners", "EUR", pipeline.TemplateGeneric)
	member := e.member(t, c.ws, command.RoleMember)
	create := func(title, currency string, amount int64, stage int, tags ...string) deal.Deal {
		t.Helper()
		return mustRun[deal.Deal](t, e, c.owner, "deal.create", deal.CreateDealInput{
			PipelineID: p.ID, StageID: &p.Stages[stage].ID, Title: title, Currency: money.Code(currency),
			Motion: deal.Motion{AmountMinor: i64(amount)}, Tags: tags,
		})
	}
	create("A", "EUR", 1_000_01, 0, "Big")
	create("B", "EUR", 333, 0)
	create("C", "USD", 5_000, 0, "big")
	create("D", "EUR", 2_000, 3)
	won := create("Won", "EUR", 9_999, 0)
	mustRun[deal.UpdatedDeal](t, e, c.owner, "deal.win", deal.Target{DealID: won.ID})
	gone := create("Gone", "EUR", 9_999, 0)
	mustRun[deal.UpdatedDeal](t, e, c.owner, "deal.delete", deal.Target{DealID: gone.ID})
	mine := mustRun[deal.Deal](t, e, c.owner, "deal.create", deal.CreateDealInput{
		PipelineID: p.ID, Title: "Mine", OwnerID: &member.ID, Motion: deal.Motion{AmountMinor: i64(7)},
	})

	b := e.board(t, c.owner, p.ID, &deal.BoardFilter{})
	if b.Pipeline.ID != p.ID || b.Pipeline.Name != "Partners" || len(b.Stages) != len(p.Stages) {
		t.Fatalf("board %+v", b.Pipeline)
	}
	for i, col := range b.Stages {
		if col.Stage.ID != p.Stages[i].ID {
			t.Errorf("column %d is stage %s, want %s", i, col.Stage.Name, p.Stages[i].Name)
		}
	}
	first := b.Stages[0] // Qualified, 10 %
	titles := func(ds []deal.Deal) []string {
		var out []string
		for _, d := range ds {
			out = append(out, d.Title)
		}
		return out
	}
	if first.Count != 4 || !slices.Equal(titles(first.Deals), []string{"Mine", "C", "B", "A"}) {
		t.Errorf("first column: %d, %v", first.Count, titles(first.Deals))
	}
	// EUR: 100001 + 333 + 7, weighted 10 % each, rounded half to even per deal: 10000 + 33 + 1.
	want := []deal.Total{
		{Currency: "EUR", ValueMinor: 100_341, WeightedValueMinor: 10_034},
		{Currency: "USD", ValueMinor: 5_000, WeightedValueMinor: 500},
	}
	if !slices.Equal(first.Totals, want) {
		t.Errorf("totals %+v, want %+v", first.Totals, want)
	}
	if d := b.Stages[3]; d.Count != 1 || !slices.Equal(d.Totals, []deal.Total{{Currency: "EUR", ValueMinor: 2_000, WeightedValueMinor: 1_200}}) {
		t.Errorf("fourth column %+v", d)
	}
	if empty := b.Stages[1]; empty.Count != 0 || len(empty.Totals) != 0 || len(empty.Deals) != 0 {
		t.Errorf("an empty column %+v", empty)
	}

	// Filters: tags (whatever their case), owner.
	tagged := e.board(t, c.owner, p.ID, &deal.BoardFilter{Tags: []string{"BIG"}}).Stages[0]
	if tagged.Count != 2 || !slices.Equal(titles(tagged.Deals), []string{"C", "A"}) || len(tagged.Totals) != 2 {
		t.Errorf("tagged: %d %v %+v", tagged.Count, titles(tagged.Deals), tagged.Totals)
	}
	owned := e.board(t, c.owner, p.ID, &deal.BoardFilter{Owner: member.ID}).Stages[0]
	if owned.Count != 1 || owned.Deals[0].ID != mine.ID || owned.Totals[0].ValueMinor != 7 {
		t.Errorf("owned: %+v", owned)
	}

	// One column a page at a time: Stage and a cursor after the last card read.
	page, err := e.reader.Board(t.Context(), c.owner, p.ID, &deal.BoardFilter{Stage: p.Stages[0].ID}, nil, 2)
	if err != nil || len(page.Stages) != 1 || len(page.Stages[0].Deals) != 3 || page.Stages[0].Count != 4 {
		t.Fatalf("first page: %+v %v", page, err)
	}
	last := page.Stages[0].Deals[1]
	page, err = e.reader.Board(t.Context(), c.owner, p.ID, &deal.BoardFilter{Stage: p.Stages[0].ID}, &deal.BoardCursor{Stage: p.Stages[0].ID, Rank: last.Rank, ID: last.ID}, 2)
	if err != nil || !slices.Equal(titles(page.Stages[0].Deals), []string{"B", "A"}) {
		t.Errorf("second page: %v %v", titles(page.Stages[0].Deals), err)
	}
	_, err = e.reader.Board(t.Context(), c.owner, p.ID, &deal.BoardFilter{Stage: uuid.Must(uuid.NewV7())}, nil, 2)
	wantError(t, err, pipeline.ErrStageNotFound)
	_, err = e.reader.Board(t.Context(), c.owner, uuid.Must(uuid.NewV7()), &deal.BoardFilter{}, nil, 2)
	wantError(t, err, pipeline.ErrPipelineNotFound)

	// An archived pipeline's board still shows its deals.
	e.must(t, c.owner, "pipeline.archive", pipeline.ArchivePipelineInput{PipelineID: p.ID})
	if b := e.board(t, c.owner, p.ID, &deal.BoardFilter{}); b.Pipeline.ArchivedAt == nil || b.Stages[0].Count != 4 {
		t.Errorf("archived board %+v", b.Pipeline)
	}
}

// R-3.6.8: GET /v1/deals lists deals newest first, a page at a time, filtered by line, pipeline,
// stage, status, owner, organisation, person and tag; a deal's page shows it deleted or not.
func TestListDeals(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	line, p := e.newLine(t, c.owner, "Partners", "EUR", pipeline.TemplateGeneric)
	other, q := e.newLine(t, c.owner, "Advisory", "EUR", pipeline.TemplateConsulting)
	a := e.newDeal(t, c.owner, &p, "A", &deal.Motion{})
	b := mustRun[deal.Deal](t, e, c.owner, "deal.create", deal.CreateDealInput{PipelineID: p.ID, StageID: &p.Stages[1].ID, Title: "B", Tags: []string{"Hot"}})
	cc := e.newDeal(t, c.owner, &q, "C", &deal.Motion{})
	mustRun[deal.UpdatedDeal](t, e, c.owner, "deal.win", deal.Target{DealID: cc.ID})
	ids := func(ds []deal.Deal) []uuid.UUID {
		var out []uuid.UUID
		for _, d := range ds {
			out = append(out, d.ID)
		}
		return out
	}
	for name, tc := range map[string]struct {
		f    deal.Filter
		want []uuid.UUID
	}{
		"all, newest first": {deal.Filter{}, []uuid.UUID{cc.ID, b.ID, a.ID}},
		"a line":            {deal.Filter{BusinessLine: line}, []uuid.UUID{b.ID, a.ID}},
		"another line":      {deal.Filter{BusinessLine: other}, []uuid.UUID{cc.ID}},
		"a pipeline":        {deal.Filter{Pipeline: q.ID}, []uuid.UUID{cc.ID}},
		"a stage":           {deal.Filter{Stage: p.Stages[1].ID}, []uuid.UUID{b.ID}},
		"won":               {deal.Filter{Status: deal.StatusWon}, []uuid.UUID{cc.ID}},
		"open":              {deal.Filter{Status: deal.StatusOpen}, []uuid.UUID{b.ID, a.ID}},
		"owned":             {deal.Filter{Owner: c.owner.ID}, []uuid.UUID{cc.ID, b.ID, a.ID}},
		"owned by nobody":   {deal.Filter{Owner: uuid.Must(uuid.NewV7())}, nil},
		"a tag":             {deal.Filter{Tags: []string{" hot "}}, []uuid.UUID{b.ID}},
		"an organisation":   {deal.Filter{Organisation: uuid.Must(uuid.NewV7())}, nil},
	} {
		if got := ids(e.deals(t, c.owner, &tc.f)); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
	page, err := e.reader.Deals(t.Context(), c.owner, &deal.Filter{}, &deal.Cursor{ID: b.ID}, 1)
	if err != nil || !slices.Equal(ids(page), []uuid.UUID{a.ID}) {
		t.Errorf("after B: %v %v", ids(page), err)
	}
	if got := e.deal(t, c.owner, b.ID); got.Title != "B" || got.WinProbability != p.Stages[1].WinProbability {
		t.Errorf("deal %+v", got)
	}
	_, err = e.reader.Deal(t.Context(), c.owner, uuid.Must(uuid.NewV7()))
	wantError(t, err, deal.ErrDealNotFound)
}

// A column total beyond MaxExactMinor (what a browser reads exactly) is amount_out_of_range, not a
// rounded number: nine deals at the largest value in one currency fit, ten do not.
func TestBoardTotalBeyondExact(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	_, p := e.newLine(t, c.owner, "Partners", "EUR", pipeline.TemplateGeneric)
	for range 9 {
		e.newDeal(t, c.owner, &p, "Big", &deal.Motion{AmountMinor: i64(deal.MaxAmountMinor)})
	}
	if tot := e.board(t, c.owner, p.ID, &deal.BoardFilter{}).Stages[0].Totals; len(tot) != 1 || tot[0].ValueMinor != 9*deal.MaxAmountMinor {
		t.Fatalf("nine: %+v", tot)
	}
	e.newDeal(t, c.owner, &p, "Big", &deal.Motion{AmountMinor: i64(deal.MaxAmountMinor)})
	_, err := e.reader.Board(t.Context(), c.owner, p.ID, &deal.BoardFilter{}, nil, 10)
	wantError(t, err, deal.ErrTotalOutOfRange)
}
