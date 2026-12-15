package lead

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

// errNoActor is a bug in the caller: a query needs the actor it reads for.
var errNoActor = errors.New("lead: a query needs an actor with a workspace")

// Reader runs the leads' queries in the actor's workspace: only the leads of the business lines the
// actor may see (docs/SPEC.md R-2.6).
type Reader struct {
	store *store.Store
}

// NewReader reads through the store.
func NewReader(st *store.Store) *Reader { return &Reader{store: st} }

// read runs fn in a transaction scoped to the actor's workspace; an expected outcome is answered as
// it is.
func (r *Reader) read(ctx context.Context, actor *command.Actor, fn func(q *db.Queries) error) error {
	if actor == nil || actor.Workspace == uuid.Nil {
		return errNoActor
	}
	err := r.store.WithTenant(ctx, actor.Workspace, func(q *db.Queries, _ pgx.Tx) error { return fn(q) })
	if expected, ok := errors.AsType[*command.Error](err); ok {
		return expected
	}
	if err != nil {
		return fmt.Errorf("lead: read: %w", err)
	}
	return nil
}

// Filter narrows a list of leads. Zero values filter nothing.
type Filter struct {
	// BusinessLine keeps the leads of this line; Status, Source and Owner those with this status,
	// source and owner; Person and Organisation those of this person or organisation.
	BusinessLine, Owner, Person, Organisation uuid.UUID
	Status                                    Status
	Source                                    Source
	// PQL, when set, keeps the PQLs (true) or the leads no PQL rule matched (false).
	PQL *bool
	// Q is matched, whatever its case, anywhere in the title and in the names of the lead's person and
	// organisation.
	Q string
	// Deleted adds the deleted leads.
	Deleted bool
}

// Cursor is where a list of leads continues: after this lead, in the list's order (the new PQLs first,
// then newest first).
type Cursor struct {
	PQLFirst bool      `json:"p"`
	At       time.Time `json:"a"`
	ID       uuid.UUID `json:"i"`
}

// CursorOf is the cursor after the lead.
func CursorOf(l *Lead) Cursor {
	return Cursor{PQLFirst: l.Status == StatusNew && l.PQL, At: l.CreatedAt, ID: l.ID}
}

// Leads lists up to limit+1 leads of the lines the actor may see, the new PQLs first, then newest
// first, after the cursor (nil: from the first); the caller cuts the page and makes the next cursor
// from the last lead shown (docs/SPEC.md R-3.5.6).
func (r *Reader) Leads(ctx context.Context, actor *command.Actor, f *Filter, after *Cursor, limit int) ([]Lead, error) {
	var out []Lead
	err := r.read(ctx, actor, func(q *db.Queries) error {
		p := db.ListLeadsParams{
			WorkspaceID: actor.Workspace, AllLines: actor.HasAllLines(), Lines: actor.LineList(), IncludeDeleted: f.Deleted,
			BusinessLineID: store.IDFilter(f.BusinessLine), OwnerID: store.IDFilter(f.Owner), PersonID: store.IDFilter(f.Person),
			OrganisationID: store.IDFilter(f.Organisation), Pql: f.PQL, RowLimit: store.RowLimit(limit),
		}
		if f.Status != "" {
			s := string(f.Status)
			p.Status = &s
		}
		if f.Source != "" {
			s := string(f.Source)
			p.Source = &s
		}
		p.Q = store.ContainsPattern(f.Q)
		if after != nil {
			p.AfterPql, p.AfterAt, p.AfterID = after.PQLFirst, &after.At, &after.ID
		}
		rows, err := q.ListLeads(ctx, p)
		if err != nil {
			return fmt.Errorf("list the leads: %w", err)
		}
		out, err = load(ctx, q, actor.Workspace, rows)
		return err
	})
	return out, err
}

// Lead is one lead, deleted or not; one of a line the actor may not see, or none, is ErrLeadNotFound
// (docs/SPEC.md R-3.5.6).
func (r *Reader) Lead(ctx context.Context, actor *command.Actor, id uuid.UUID) (Lead, error) {
	var out Lead
	err := r.read(ctx, actor, func(q *db.Queries) error {
		l, err := q.GetLead(ctx, db.GetLeadParams{WorkspaceID: actor.Workspace, ID: id})
		switch {
		case errors.Is(err, pgx.ErrNoRows) || (err == nil && !actor.CanAccessLine(l.BusinessLineID)):
			return ErrLeadNotFound
		case err != nil:
			return fmt.Errorf("read the lead: %w", err)
		}
		out, err = loadOne(ctx, q, actor.Workspace, &l)
		return err
	})
	return out, err
}

// InboxCounts are a business line's leads in use by status, and its new leads that are PQLs.
type InboxCounts struct {
	BusinessLineID uuid.UUID `json:"businessLineId"`
	New            int64     `json:"new"`
	Qualified      int64     `json:"qualified"`
	Disqualified   int64     `json:"disqualified"`
	Converted      int64     `json:"converted"`
	NewPQL         int64     `json:"newPql" doc:"The new leads that are PQLs"`
}

// Counts are the leads (not deleted) of each line the actor may see that has any, counted by status,
// by line id (docs/SPEC.md R-3.5.6).
func (r *Reader) Counts(ctx context.Context, actor *command.Actor) ([]InboxCounts, error) {
	out := []InboxCounts{}
	err := r.read(ctx, actor, func(q *db.Queries) error {
		rows, err := q.CountLeads(ctx, db.CountLeadsParams{WorkspaceID: actor.Workspace, AllLines: actor.HasAllLines(), Lines: actor.LineList()})
		if err != nil {
			return fmt.Errorf("count the leads: %w", err)
		}
		for _, row := range rows {
			if len(out) == 0 || out[len(out)-1].BusinessLineID != row.BusinessLineID {
				out = append(out, InboxCounts{BusinessLineID: row.BusinessLineID})
			}
			c := &out[len(out)-1]
			switch Status(row.Status) {
			case StatusNew:
				c.New, c.NewPQL = row.Leads, row.Pql
			case StatusQualified:
				c.Qualified = row.Leads
			case StatusDisqualified:
				c.Disqualified = row.Leads
			case StatusConverted:
				c.Converted = row.Leads
			}
		}
		return nil
	})
	return out, err
}
