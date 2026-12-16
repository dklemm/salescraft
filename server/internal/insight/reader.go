package insight

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// Reader runs the insights' queries: everyone with the data permission (members, agents), each seeing
// only the insights of business lines they may all work in.
type Reader struct {
	store *store.Store
}

// NewReader reads through the store.
func NewReader(st *store.Store) *Reader { return &Reader{store: st} }

// Filter narrows a list of insights. Zero values filter nothing.
type Filter struct {
	Status       Status
	Severity     Severity
	Agent        uuid.UUID
	BusinessLine uuid.UUID
	ScopeType    ScopeType
	ScopeID      uuid.UUID
}

// Cursor is where a list of insights continues: after the insight it names, newest first.
type Cursor struct {
	CreatedAt time.Time `json:"c"`
	ID        uuid.UUID `json:"i"`
}

// CursorOf is the cursor after the insight.
func CursorOf(in *Insight) Cursor { return Cursor{CreatedAt: in.CreatedAt, ID: in.ID} }

// maxLimit is the most insights a page has.
const maxLimit = 1000

var errNoActor = errors.New("insight: a query needs an actor with a workspace")

func (r *Reader) read(ctx context.Context, actor *command.Actor, fn func(q *db.Queries) error) error {
	if actor == nil || actor.Workspace == uuid.Nil {
		return errNoActor
	}
	if !command.Allowed(actor, command.PermData) {
		return command.ErrForbidden
	}
	err := r.store.WithTenant(ctx, actor.Workspace, func(q *db.Queries, _ pgx.Tx) error { return fn(q) })
	if expected, ok := errors.AsType[*command.Error](err); ok {
		return expected
	}
	if err != nil {
		return fmt.Errorf("insight: read: %w", err)
	}
	return nil
}

// Insights lists the insights the actor may see, newest first: at most limit+1 after the cursor, so
// the caller knows whether more follow.
func (r *Reader) Insights(ctx context.Context, actor *command.Actor, f *Filter, after *Cursor, limit int) ([]Insight, error) {
	if actor == nil {
		return nil, errNoActor
	}
	params := db.ListInsightsParams{
		WorkspaceID: actor.Workspace, AllLines: actor.HasAllLines(), Lines: actor.LineList(),
		Status: nonEmpty(string(f.Status)), Severity: nonEmpty(string(f.Severity)), AgentID: nonNil(f.Agent),
		Line: nonNil(f.BusinessLine), ScopeType: nonEmpty(string(f.ScopeType)), ScopeID: nonNil(f.ScopeID),
		MaxRows: int32(min(max(limit, 1), maxLimit) + 1),
	}
	if after != nil {
		params.BeforeCreatedAt, params.BeforeID = &after.CreatedAt, &after.ID
	}
	var out []Insight
	err := r.read(ctx, actor, func(q *db.Queries) error {
		rows, err := q.ListInsights(ctx, params)
		if err != nil {
			return fmt.Errorf("list the insights: %w", err)
		}
		out = make([]Insight, 0, len(rows))
		for i := range rows {
			in, err := insightOf(&rows[i].Insight, rows[i].AgentName, rows[i].ProposalIds)
			if err != nil {
				return err
			}
			out = append(out, in)
		}
		return nil
	})
	return out, err
}

// Insight is one insight; one the actor may not see (another line's) is ErrNotFound.
func (r *Reader) Insight(ctx context.Context, actor *command.Actor, id uuid.UUID) (Insight, error) {
	var out Insight
	err := r.read(ctx, actor, func(q *db.Queries) error {
		row, err := q.GetInsight(ctx, db.GetInsightParams{WorkspaceID: actor.Workspace, ID: id})
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return ErrNotFound
		case err != nil:
			return fmt.Errorf("read the insight: %w", err)
		case !visible(actor, row.Insight.BusinessLines):
			return ErrNotFound
		}
		out, err = insightOf(&row.Insight, row.AgentName, row.ProposalIds)
		return err
	})
	return out, err
}

func nonNil(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

func nonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
