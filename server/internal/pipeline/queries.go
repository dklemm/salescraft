package pipeline

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// errNoActor is a bug in the caller: a query needs the actor it reads for.
var errNoActor = errors.New("pipeline: a query needs an actor with a workspace")

// Reader runs the catalogue's queries, each in the actor's workspace and limited to the business
// lines the actor may see.
type Reader struct {
	store *store.Store
}

// NewReader reads through the store.
func NewReader(st *store.Store) *Reader { return &Reader{store: st} }

// Filter narrows a catalogue list: to one business line (uuid.Nil: every line the reader may see),
// and with or without the archived records.
type Filter struct {
	BusinessLine uuid.UUID
	Archived     bool
}

func (f Filter) line() *uuid.UUID {
	if f.BusinessLine == uuid.Nil {
		return nil
	}
	return &f.BusinessLine
}

// read runs fn in a transaction scoped to the actor's workspace, with the lines the actor may see:
// all of them, or exactly lines.
func (r *Reader) read(ctx context.Context, actor *command.Actor, fn func(q *db.Queries, all bool, lines []uuid.UUID) error) error {
	if actor == nil || actor.Workspace == uuid.Nil {
		return errNoActor
	}
	all, lines := actor.HasAllLines(), slices.Clone(actor.Lines.Lines)
	if lines == nil {
		lines = []uuid.UUID{}
	}
	err := r.store.WithTenant(ctx, actor.Workspace, func(q *db.Queries, _ pgx.Tx) error { return fn(q, all, lines) })
	if err != nil {
		return fmt.Errorf("pipeline: read: %w", err)
	}
	return nil
}

// Products lists the products of the lines the actor may see, by line and name.
func (r *Reader) Products(ctx context.Context, actor *command.Actor, f Filter) ([]Product, error) {
	var out []Product
	err := r.read(ctx, actor, func(q *db.Queries, all bool, lines []uuid.UUID) error {
		rows, err := q.ListProducts(ctx, db.ListProductsParams{
			WorkspaceID: actor.Workspace, AllLines: all, Lines: lines, BusinessLineID: f.line(), IncludeArchived: f.Archived,
		})
		if err != nil {
			return fmt.Errorf("list the products: %w", err)
		}
		out = make([]Product, len(rows))
		for i := range rows {
			out[i] = productFrom(&rows[i])
		}
		return nil
	})
	return out, err
}

// Pipelines lists the pipelines of the lines the actor may see, by line and position, each with its
// stages in order.
func (r *Reader) Pipelines(ctx context.Context, actor *command.Actor, f Filter) ([]Pipeline, error) {
	var out []Pipeline
	err := r.read(ctx, actor, func(q *db.Queries, all bool, lines []uuid.UUID) error {
		rows, err := q.ListPipelines(ctx, db.ListPipelinesParams{
			WorkspaceID: actor.Workspace, AllLines: all, Lines: lines, BusinessLineID: f.line(), IncludeArchived: f.Archived,
		})
		if err != nil {
			return fmt.Errorf("list the pipelines: %w", err)
		}
		ids := make([]uuid.UUID, len(rows))
		for i := range rows {
			ids[i] = rows[i].ID
		}
		stages, err := q.ListStages(ctx, db.ListStagesParams{WorkspaceID: actor.Workspace, PipelineIds: ids})
		if err != nil {
			return fmt.Errorf("list the stages: %w", err)
		}
		byPipeline := map[uuid.UUID][]db.Stage{}
		for i := range stages {
			byPipeline[stages[i].PipelineID] = append(byPipeline[stages[i].PipelineID], stages[i])
		}
		out = make([]Pipeline, len(rows))
		for i := range rows {
			out[i] = pipelineFrom(&rows[i], byPipeline[rows[i].ID])
		}
		return nil
	})
	return out, err
}

// LostReasons lists the workspace's lost reasons in order; archived ones when asked for.
func (r *Reader) LostReasons(ctx context.Context, actor *command.Actor, archived bool) ([]LostReason, error) {
	var out []LostReason
	err := r.read(ctx, actor, func(q *db.Queries, _ bool, _ []uuid.UUID) error {
		rows, err := q.ListLostReasons(ctx, db.ListLostReasonsParams{WorkspaceID: actor.Workspace, IncludeArchived: archived})
		if err != nil {
			return fmt.Errorf("list the lost reasons: %w", err)
		}
		out = make([]LostReason, len(rows))
		for i := range rows {
			out[i] = lostReasonFrom(&rows[i])
		}
		return nil
	})
	return out, err
}
