package deal_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// A deal.move whose target stage is deleted after the move read it, while the move waits for the
// stage's pipeline, answers stage_not_found (an expected outcome, not a failure; R-3.6.3), not a
// foreign key violation: the move reads the stage again once the pipeline is share-locked.
func TestMoveToAStageDeletedMeanwhile(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	_, p := e.newLine(t, c.owner, "Partners", "EUR", pipeline.TemplateGeneric)
	d := e.newDeal(t, c.owner, &p, "A", &deal.Motion{})
	target := p.Stages[2].ID
	ctx := t.Context()

	// Hold the pipeline as stage.delete does, start the move, and delete the stage once the move
	// waits for the pipeline (after it read the stage).
	moved := make(chan error, 1)
	err := e.store.WithTenant(ctx, c.ws, func(q *db.Queries, _ pgx.Tx) error {
		if _, err := q.LockPipeline(ctx, db.LockPipelineParams{WorkspaceID: c.ws, ID: p.ID}); err != nil {
			return err
		}
		go func() {
			v := d.Version
			_, err := e.layer.Run(ctx, c.owner, "deal.move", deal.MoveDealInput{DealID: d.ID, StageID: target}, command.Options{ExpectedVersion: &v})
			moved <- err
		}()
		if err := e.waitForALockWait(ctx); err != nil {
			return err
		}
		return q.DeleteStage(ctx, db.DeleteStageParams{WorkspaceID: c.ws, ID: target})
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case err = <-moved:
		wantError(t, err, pipeline.ErrStageNotFound)
	case <-time.After(30 * time.Second):
		t.Fatal("the move did not finish")
	}
	if got := e.deal(t, c.owner, d.ID); got.StageID != p.Stages[0].ID {
		t.Errorf("the deal moved to %s", got.StageID)
	}
}

// waitForALockWait waits until a session of this database waits for a lock.
func (e env) waitForALockWait(ctx context.Context) error {
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		waiting := 0
		err := e.store.WithGlobal(ctx, func(_ *db.Queries, tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting)
		})
		if err != nil || waiting > 0 {
			return err
		}
		time.Sleep(10 * time.Millisecond)
	}
	return errors.New("no session waited for a lock")
}
