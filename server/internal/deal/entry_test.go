package deal_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// deal.Create, the entry point another command (lead.convert) calls inside its own transaction, opens
// a deal as deal.create does, with its stage change and without an event of its own, and refuses the
// input deal.create's validation refuses (docs/decisions/2026-12-15-leads-reach-crm-core-through-exported-in-transaction-entry-p.md).
func TestCreateEntryPoint(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	_, p := e.newLine(t, c.owner, "Partners", "EUR", pipeline.TemplateGeneric)
	run := func(in deal.CreateDealInput) (deal.Deal, []command.EntityRef, error) {
		var (
			d    deal.Deal
			refs []command.EntityRef
		)
		err := e.store.WithTenant(context.Background(), c.ws, func(q *db.Queries, tx pgx.Tx) error {
			var cerr error
			d, refs, cerr = deal.Create(context.Background(), command.Tx{Q: q, SQL: tx}, c.owner, in)
			return cerr
		})
		return d, refs, err
	}
	d, refs, err := run(deal.CreateDealInput{PipelineID: p.ID, Title: " From a lead ", Motion: deal.Motion{AmountMinor: i64(900)}})
	if err != nil || d.Title != "From a lead" || d.StageID != p.Stages[0].ID || d.ValueMinor != 900 || len(refs) != 1 || refs[0].Type != "deal" {
		t.Fatalf("created %+v %+v %v", d, refs, err)
	}
	if changes := e.stageChanges(t, c.ws, d.ID); len(changes) != 1 {
		t.Errorf("stage changes %+v", changes)
	}
	var events int
	if err = e.store.WithTenant(context.Background(), c.ws, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), "SELECT count(*) FROM events WHERE command = 'deal.create'").Scan(&events)
	}); err != nil || events != 0 {
		t.Errorf("%d deal.create events (%v): the caller writes the one event", events, err)
	}
	if _, _, err = run(deal.CreateDealInput{PipelineID: p.ID, Title: "a\tb"}); !errors.Is(err, command.Invalid(command.CodeInvalidInput, "")) {
		t.Errorf("a title with a control character: %v", err)
	}
}
