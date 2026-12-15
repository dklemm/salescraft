package deal

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// maxOwnedOpen bounds the open deals of one owner that Attention reads: far more than a person
// works on at once (docs/SPEC.md: 5,000 open deals in a whole workspace).
const maxOwnedOpen = 5000

// Attention is what Today shows of an owner's deals: their open deals without a next activity, the
// longest untouched first, and their rotting deals, the longest idle first (docs/SPEC.md R-3.7.8),
// each at most limit, in the lines the actor may see (of one line, when line is not the nil id). The
// flags are computed on light rows of all the owner's open deals; only the deals shown are read in
// full.
func (r *Reader) Attention(ctx context.Context, actor *command.Actor, owner, line uuid.UUID, limit int) (missing, rotting []Deal, err error) {
	at := r.view()
	err = r.read(ctx, actor, func(q *db.Queries) error {
		rows, qerr := q.OwnedOpenDeals(ctx, db.OwnedOpenDealsParams{
			WorkspaceID: actor.Workspace, OwnerID: &owner, AllLines: actor.HasAllLines(), Lines: actor.LineList(),
			BusinessLineID: store.IDFilter(line), RowLimit: maxOwnedOpen,
		})
		if qerr != nil {
			return fmt.Errorf("list the owner's open deals: %w", qerr)
		}
		missingIDs, rottingIDs := attention(rows, at, limit)
		shown, lerr := dealsByID(ctx, q, actor.Workspace, append(slices.Clone(missingIDs), rottingIDs...), at)
		if lerr != nil {
			return lerr
		}
		missing, rotting = pick(shown, missingIDs), pick(shown, rottingIDs)
		return nil
	})
	return missing, rotting, err
}

// attention picks, of the owner's open deals (the longest untouched first), those without an open
// activity, in that order, and the rotting ones, the longest idle first, each at most limit.
func attention(rows []db.OwnedOpenDealsRow, at view, limit int) (missing, rotting []uuid.UUID) {
	type idle struct {
		id   uuid.UUID
		days int
	}
	var rot []idle
	missing = []uuid.UUID{}
	for i := range rows {
		d := &rows[i]
		if NextActivityMissing(true, boolCount(d.HasOpenActivity)) && len(missing) < limit {
			missing = append(missing, d.ID)
		}
		threshold := 0
		if d.RottingDays != nil {
			threshold = int(*d.RottingDays)
		}
		if Rotting(true, threshold, d.TouchedAt, at.now, at.loc) {
			rot = append(rot, idle{id: d.ID, days: IdleDays(d.TouchedAt, at.now, at.loc)})
		}
	}
	slices.SortStableFunc(rot, func(a, b idle) int { return b.days - a.days })
	rotting = []uuid.UUID{}
	for _, d := range rot[:min(len(rot), limit)] {
		rotting = append(rotting, d.id)
	}
	return missing, rotting
}

// dealsByID reads the deals in full, as the API shows them in the view, by id.
func dealsByID(ctx context.Context, q *db.Queries, workspace uuid.UUID, ids []uuid.UUID, at view) (map[uuid.UUID]Deal, error) {
	out := make(map[uuid.UUID]Deal, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.DealsByIDs(ctx, db.DealsByIDsParams{WorkspaceID: workspace, Ids: ids})
	if err != nil {
		return nil, fmt.Errorf("read the deals: %w", err)
	}
	all, err := loadAll(ctx, q, workspace, rows, at)
	if err != nil {
		return nil, err
	}
	for i := range all {
		out[all[i].ID] = all[i]
	}
	return out, nil
}

// pick is the deals of the ids, in their order.
func pick(deals map[uuid.UUID]Deal, ids []uuid.UUID) []Deal {
	out := make([]Deal, 0, len(ids))
	for _, id := range ids {
		if d, ok := deals[id]; ok {
			out = append(out, d)
		}
	}
	return out
}

// LockForActivity locks a deal an activity or a note is added to or changed on (package activity): one
// of a line the actor may see (deal_not_found otherwise, R-2.6), not deleted (deal_deleted) and of a
// line not archived (business_line_archived), which stays so until the transaction ends. Closed deals
// take activities and notes too.
func LockForActivity(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID) (db.Deal, error) {
	g, err := tx.Q.GetDeal(ctx, db.GetDealParams{WorkspaceID: actor.Workspace, ID: id})
	switch {
	case errors.Is(err, pgx.ErrNoRows) || (err == nil && !actor.CanAccessLine(g.BusinessLineID)):
		return db.Deal{}, ErrDealNotFound
	case err != nil:
		return db.Deal{}, fmt.Errorf("read the deal: %w", err)
	}
	if _, err = contact.ShareLine(ctx, tx, actor, g.BusinessLineID, ErrDealNotFound); err != nil {
		return db.Deal{}, fmt.Errorf("deal %s: %w", id, err)
	}
	d, err := tx.Q.LockDeal(ctx, db.LockDealParams{WorkspaceID: actor.Workspace, ID: id})
	switch {
	case err != nil:
		return db.Deal{}, fmt.Errorf("lock the deal: %w", err)
	case d.DeletedAt != nil:
		return db.Deal{}, ErrDealDeleted
	}
	return d, nil
}
