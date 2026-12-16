package lead

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// LockForLink is the lead an activity or a note is linked to (docs/SPEC.md R-3.7.2, R-3.7.5), locked
// until the transaction ends, with its line share-locked, so neither is deleted or archived meanwhile.
// A lead of a line the actor may not see is lead_not_found, a deleted one lead_deleted, one of an
// archived line business_line_archived. Its status does not matter: a converted or disqualified lead
// keeps its history.
func LockForLink(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID) (db.Lead, error) {
	l, err := lockRow(ctx, tx, actor, id)
	if err == nil && l.DeletedAt != nil {
		return db.Lead{}, ErrLeadDeleted
	}
	return l, err
}

// lockRow locks a lead the actor may see (lead_not_found otherwise, R-2.6), deleted or not, of a line
// not archived; the line stays share-locked until the transaction ends.
func lockRow(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID) (db.Lead, error) {
	g, err := tx.Q.GetLead(ctx, db.GetLeadParams{WorkspaceID: actor.Workspace, ID: id})
	switch {
	case errors.Is(err, pgx.ErrNoRows) || (err == nil && !actor.CanAccessLine(g.BusinessLineID)):
		return db.Lead{}, ErrLeadNotFound
	case err != nil:
		return db.Lead{}, fmt.Errorf("read the lead: %w", err)
	}
	if _, err = contact.ShareLine(ctx, tx, actor, g.BusinessLineID, ErrLeadNotFound); err != nil {
		return db.Lead{}, fmt.Errorf("lead %s: %w", id, err)
	}
	l, err := tx.Q.LockLead(ctx, db.LockLeadParams{WorkspaceID: actor.Workspace, ID: id})
	if err != nil {
		return db.Lead{}, fmt.Errorf("lock the lead: %w", err)
	}
	return l, nil
}
