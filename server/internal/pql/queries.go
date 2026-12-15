package pql

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// Reader runs the PQL rules' queries.
type Reader struct {
	store *store.Store
}

// NewReader reads through the store.
func NewReader(st *store.Store) *Reader { return &Reader{store: st} }

// Rules lists a product's rules, oldest first, the deleted ones too when asked. Every member and agent
// who may see the product's line may read them (the inbox names the rules a lead matched); a product
// that does not exist or is of a line hidden from the reader is pipeline.ErrProductNotFound.
func (r *Reader) Rules(ctx context.Context, actor *command.Actor, product uuid.UUID, deleted bool) ([]PQLRule, error) {
	var out []PQLRule
	err := r.read(ctx, actor, product, func(q *db.Queries) error {
		rows, err := q.ListPqlRules(ctx, db.ListPqlRulesParams{WorkspaceID: actor.Workspace, ProductID: product, Deleted: deleted})
		if err != nil {
			return fmt.Errorf("list the rules: %w", err)
		}
		out = make([]PQLRule, len(rows))
		for i := range rows {
			if out[i], err = ruleFrom(&rows[i]); err != nil {
				return err
			}
		}
		return nil
	})
	return out, err
}

// PQLPreview is how many of a product's leads a rule with these conditions would match now.
type PQLPreview struct { //nolint:revive // stutters on purpose: the OpenAPI schema takes the type's name, which must say what it is and not clash with another package's
	Leads    int `json:"leads" doc:"The product's new and qualified leads: those a rule change evaluates"`
	Matching int `json:"matching" doc:"Of them, the leads all of the conditions hold for now"`
}

// Preview counts the product's new and qualified leads all of the conditions hold for at now, as the
// rule editor shows before a rule is saved; it stores nothing. Only owners and admins may (permission
// settings, else command.ErrForbidden); conditions that ValidateConditions refuses are refused.
func (r *Reader) Preview(ctx context.Context, actor *command.Actor, product uuid.UUID, conds []PQLCondition, now time.Time) (PQLPreview, error) {
	if actor != nil && !command.Allowed(actor, command.PermSettings) {
		return PQLPreview{}, command.ErrForbidden
	}
	if err := ValidateConditions(conds); err != nil {
		return PQLPreview{}, err
	}
	defer observe(ctx, triggerPreview, time.Now())
	var out PQLPreview
	err := r.read(ctx, actor, product, func(q *db.Queries) error {
		leads, err := q.ListPqlLeads(ctx, db.ListPqlLeadsParams{WorkspaceID: actor.Workspace, ProductID: &product})
		if err != nil {
			return fmt.Errorf("read the product's leads: %w", err)
		}
		rule := []PQLRule{{Score: MinScore, Active: true, Conditions: conds}}
		people := make([]uuid.UUID, len(leads))
		for i := range leads {
			people[i] = *leads[i].PersonID // ListPqlLeads reads only leads with a person
		}
		signals, err := signalsOf(ctx, q, actor.Workspace, product, rule, people, now)
		if err != nil {
			return err
		}
		out.Leads = len(leads)
		for _, p := range people {
			if Evaluate(rule, signals[p], now).Matched() {
				out.Matching++
			}
		}
		return nil
	})
	return out, err
}

// read runs fn in the actor's workspace once the product is one the actor may see.
func (r *Reader) read(ctx context.Context, actor *command.Actor, product uuid.UUID, fn func(q *db.Queries) error) error {
	if actor == nil || actor.Workspace == uuid.Nil {
		return errors.New("pql: a query needs an actor with a workspace")
	}
	err := r.store.WithTenant(ctx, actor.Workspace, func(q *db.Queries, _ pgx.Tx) error {
		p, err := q.GetPqlProduct(ctx, db.GetPqlProductParams{WorkspaceID: actor.Workspace, ID: product})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !actor.CanAccessLine(p.BusinessLineID)) {
			return pipeline.ErrProductNotFound
		}
		if err != nil {
			return fmt.Errorf("read the product: %w", err)
		}
		return fn(q)
	})
	if err != nil {
		if expected, ok := errors.AsType[*command.Error](err); ok {
			return expected
		}
		return fmt.Errorf("pql: read: %w", err)
	}
	return nil
}
