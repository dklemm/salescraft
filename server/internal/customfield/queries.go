package customfield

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
var errNoActor = errors.New("customfield: a query needs an actor with a workspace")

// Reader runs the custom fields' query in the actor's workspace, limited to the business lines the
// actor may see.
type Reader struct {
	store *store.Store
}

// NewReader reads through the store.
func NewReader(st *store.Store) *Reader { return &Reader{store: st} }

// Filter narrows the list of fields: to one entity type (""; every one), to the fields of a record of
// one business line (uuid.Nil: every line the reader may see), and with or without the archived ones.
type Filter struct {
	EntityType   EntityType
	BusinessLine uuid.UUID
	Archived     bool
}

// CustomFields lists the workspace-wide fields and those of the lines the actor may see, by entity
// type, the workspace's before the lines', and position. With a business line, it lists the fields a
// record of that line has: the workspace-wide ones and the line's.
func (r *Reader) CustomFields(ctx context.Context, actor *command.Actor, f Filter) ([]CustomField, error) {
	if actor == nil || actor.Workspace == uuid.Nil {
		return nil, errNoActor
	}
	params := db.ListCustomFieldsParams{
		WorkspaceID: actor.Workspace, AllLines: actor.HasAllLines(), Lines: slices.Clone(actor.Lines.Lines), IncludeArchived: f.Archived,
	}
	if params.Lines == nil {
		params.Lines = []uuid.UUID{}
	}
	if f.EntityType != "" {
		t := string(f.EntityType)
		params.EntityType = &t
	}
	if f.BusinessLine != uuid.Nil {
		params.BusinessLineID = &f.BusinessLine
	}
	var out []CustomField
	err := r.store.WithTenant(ctx, actor.Workspace, func(q *db.Queries, _ pgx.Tx) error {
		rows, err := q.ListCustomFields(ctx, params)
		if err != nil {
			return fmt.Errorf("list the custom fields: %w", err)
		}
		out = make([]CustomField, len(rows))
		for i := range rows {
			if out[i], err = fieldFrom(&rows[i]); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("customfield: read: %w", err)
	}
	return out, nil
}

// Defs are the definitions of the entity type's fields in the actor's workspace that the actor may
// see, archived ones included: what a command that writes a record's custom values passes to
// Validate. The fields of lines hidden from the actor are left out, so a key of one is refused as a key
// no field has, and the refusal tells the actor nothing about the hidden line (docs/SPEC.md R-2.6).
func Defs(ctx context.Context, q *db.Queries, actor *command.Actor, entity EntityType) ([]Def, error) {
	if actor == nil || actor.Workspace == uuid.Nil {
		return nil, errNoActor
	}
	rows, err := q.ListCustomFieldDefs(ctx, db.ListCustomFieldDefsParams{WorkspaceID: actor.Workspace, EntityType: string(entity)})
	if err != nil {
		return nil, fmt.Errorf("customfield: read the %s fields: %w", entity, err)
	}
	out := make([]Def, 0, len(rows))
	for i := range rows {
		if rows[i].BusinessLineID != nil && !actor.CanAccessLine(*rows[i].BusinessLineID) {
			continue
		}
		f, err := fieldFrom(&rows[i])
		if err != nil {
			return nil, err
		}
		out = append(out, f.Def())
	}
	return out, nil
}
