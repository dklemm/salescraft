package deal

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// Commands are this package's commands.
func Commands() []command.Command {
	return []command.Command{
		CreateDeal, UpdateDeal, MoveDealCommand, WinDeal, LoseDeal, ReopenDeal, DeleteDeal, RestoreDeal,
		AddPerson, RemovePerson,
	}
}

// UpdatedDeal is the answer of the commands that change a deal: the deal and what changed.
type UpdatedDeal struct {
	Deal
	Changes []command.Change `json:"changes" nullable:"false"`
}

// Target names the deal a command changes.
type Target struct {
	DealID uuid.UUID `json:"dealId"`
}

// sharePipeline share-locks a pipeline, so its stages do not change while a deal enters or leaves
// them. Callers share its line first.
func sharePipeline(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID) (db.Pipeline, error) {
	p, err := tx.Q.SharePipeline(ctx, db.SharePipelineParams{WorkspaceID: actor.Workspace, ID: id})
	switch {
	case errors.Is(err, pgx.ErrNoRows) || (err == nil && !actor.CanAccessLine(p.BusinessLineID)):
		return db.Pipeline{}, pipeline.ErrPipelineNotFound
	case err != nil:
		return db.Pipeline{}, fmt.Errorf("read the pipeline: %w", err)
	}
	return p, nil
}

// openPipeline shares a pipeline the actor may see, that is not archived and of a line that is not
// archived: one a deal may enter.
func openPipeline(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID) (db.BusinessLine, db.Pipeline, error) {
	g, err := tx.Q.GetPipeline(ctx, db.GetPipelineParams{WorkspaceID: actor.Workspace, ID: id})
	switch {
	case errors.Is(err, pgx.ErrNoRows) || (err == nil && !actor.CanAccessLine(g.BusinessLineID)):
		return db.BusinessLine{}, db.Pipeline{}, pipeline.ErrPipelineNotFound
	case err != nil:
		return db.BusinessLine{}, db.Pipeline{}, fmt.Errorf("read the pipeline: %w", err)
	}
	l, err := contact.ShareLine(ctx, tx, actor, g.BusinessLineID, pipeline.ErrPipelineNotFound)
	if err != nil {
		return db.BusinessLine{}, db.Pipeline{}, fmt.Errorf("pipeline %s: %w", id, err)
	}
	p, err := sharePipeline(ctx, tx, actor, id)
	if err == nil && p.ArchivedAt != nil {
		err = pipeline.ErrPipelineArchived
	}
	return l, p, err
}

// stageOf is a stage of the pipeline; another pipeline's, or none, is stage_not_found.
func stageOf(ctx context.Context, tx command.Tx, actor *command.Actor, p *db.Pipeline, id uuid.UUID) (db.Stage, error) {
	s, err := tx.Q.GetStage(ctx, db.GetStageParams{WorkspaceID: actor.Workspace, ID: id})
	switch {
	case errors.Is(err, pgx.ErrNoRows) || (err == nil && s.PipelineID != p.ID):
		return db.Stage{}, pipeline.ErrStageNotFound
	case err != nil:
		return db.Stage{}, fmt.Errorf("read the stage: %w", err)
	}
	return s, nil
}

// lockDeal locks a deal of a line the actor may see, for a command that changes it, at the version
// the caller read. A deal of a hidden line is not found (R-2.6); a deleted one is deal_deleted unless
// deleted is allowed; one of an archived line is not changed (R-3.2.1). Commands share the deal's
// line, then its pipeline and the pipelines in also (in id order), before they lock it, as the stage
// commands lock a pipeline before its deals. It answers the deal and the pipelines it shared.
func lockDeal(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID, deleted bool, also ...uuid.UUID) (db.Deal, map[uuid.UUID]db.Pipeline, error) {
	g, err := tx.Q.GetDeal(ctx, db.GetDealParams{WorkspaceID: actor.Workspace, ID: id})
	switch {
	case errors.Is(err, pgx.ErrNoRows) || (err == nil && !actor.CanAccessLine(g.BusinessLineID)):
		return db.Deal{}, nil, ErrDealNotFound
	case err != nil:
		return db.Deal{}, nil, fmt.Errorf("read the deal: %w", err)
	}
	if _, err = contact.ShareLine(ctx, tx, actor, g.BusinessLineID, ErrDealNotFound); err != nil {
		return db.Deal{}, nil, fmt.Errorf("deal %s: %w", id, err)
	}
	ids := append([]uuid.UUID{g.PipelineID}, also...)
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
	shared := make(map[uuid.UUID]db.Pipeline, len(ids))
	for _, pid := range slices.Compact(ids) {
		if shared[pid], err = sharePipeline(ctx, tx, actor, pid); err != nil {
			return db.Deal{}, nil, err
		}
	}
	d, err := tx.Q.LockDeal(ctx, db.LockDealParams{WorkspaceID: actor.Workspace, ID: id})
	switch {
	case err != nil:
		return db.Deal{}, nil, fmt.Errorf("lock the deal: %w", err)
	case d.PipelineID != g.PipelineID:
		return db.Deal{}, nil, command.ErrConflict // moved to another pipeline meanwhile
	case d.DeletedAt != nil && !deleted:
		return db.Deal{}, nil, ErrDealDeleted
	}
	if err = tx.CheckExpectedVersion(d.Version); err != nil {
		return db.Deal{}, nil, fmt.Errorf("deal %s: %w", id, err)
	}
	return d, shared, nil
}

// LiveOrganisation share-locks an organisation that is not deleted, so it stays so while a deal (or an
// activity or a note, package activity) takes it.
func LiveOrganisation(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID) error {
	o, err := tx.Q.ShareOrganisation(ctx, db.ShareOrganisationParams{WorkspaceID: actor.Workspace, ID: id})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return contact.ErrOrganisationNotFound
	case err != nil:
		return fmt.Errorf("read the organisation: %w", err)
	case o.DeletedAt != nil:
		return contact.ErrOrganisationDeleted
	}
	return nil
}

// LivePerson share-locks a person who is not deleted, so they stay so while a deal (or an activity or
// a note, package activity) takes them.
func LivePerson(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID) error {
	p, err := tx.Q.SharePerson(ctx, db.SharePersonParams{WorkspaceID: actor.Workspace, ID: id})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return contact.ErrPersonNotFound
	case err != nil:
		return fmt.Errorf("read the person: %w", err)
	case p.DeletedAt != nil:
		return contact.ErrPersonDeleted
	}
	return nil
}

// liveProduct share-locks a product of the line that is not archived.
func liveProduct(ctx context.Context, tx command.Tx, actor *command.Actor, id, line uuid.UUID) error {
	p, err := tx.Q.ShareProduct(ctx, db.ShareProductParams{WorkspaceID: actor.Workspace, ID: id})
	switch {
	case errors.Is(err, pgx.ErrNoRows) || (err == nil && p.BusinessLineID != line):
		return pipeline.ErrProductNotFound
	case err != nil:
		return fmt.Errorf("read the product: %w", err)
	case p.ArchivedAt != nil:
		return pipeline.ErrProductArchived
	}
	return nil
}

// tagsOf normalises a deal's tags as a relationship's are (contact.NormaliseTags; docs/SPEC.md
// R-3.6.2): a refusal is invalid_input.
func tagsOf(tags []string) ([]string, error) {
	out, err := contact.NormaliseTags(tags)
	if err != nil {
		return nil, command.Invalid(command.CodeInvalidInput, err.Error())
	}
	return out, nil
}

// stageChange records that the deals entered stage to (from stage from; nil for new deals), at the
// run's time: a dated run's (Tx.DatedAt), else the transaction's start, as the deals' stage_entered_at.
func stageChange(ctx context.Context, tx command.Tx, actor *command.Actor, from *uuid.UUID, to uuid.UUID, deals ...uuid.UUID) error {
	ids := make([]uuid.UUID, len(deals))
	for i := range ids {
		id, err := uuid.NewV7()
		if err != nil {
			return fmt.Errorf("stage change id: %w", err)
		}
		ids[i] = id
	}
	kind, by := contact.Creator(actor)
	err := tx.Q.InsertStageChanges(ctx, db.InsertStageChangesParams{
		WorkspaceID: actor.Workspace, Ids: ids, DealIds: deals, FromStageID: from, ToStageID: to, ActorKind: kind, ActorID: by,
		ChangedAt: tx.DatedAt(), // a dated run (demo data) dates the history; any other run the database's now()
	})
	if err != nil {
		return fmt.Errorf("record the stage change: %w", err)
	}
	return nil
}
