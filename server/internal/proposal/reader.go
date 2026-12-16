package proposal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// Reader runs the proposals' queries: everyone with the data permission (members, agents), each seeing
// only the proposals of business lines they may all work in.
type Reader struct {
	store *store.Store
	now   func() time.Time
}

// NewReader reads through the store; now is the clock expiry is read against (nil: time.Now).
func NewReader(st *store.Store, now func() time.Time) *Reader {
	if now == nil {
		now = time.Now
	}
	return &Reader{store: st, now: now}
}

// Filter narrows a list of proposals. Zero values filter nothing.
type Filter struct {
	Status       command.ProposalStatus
	Agent        uuid.UUID
	BusinessLine uuid.UUID
	Command      string
}

// Cursor is where a list of proposals continues.
type Cursor struct {
	// Rank is 0 for a proposal that was live (pending, not expired, not decided) at At, 1 for the rest.
	Rank      int32     `json:"r"`
	CreatedAt time.Time `json:"c"`
	ID        uuid.UUID `json:"i"`
	// At is the instant the walk's first page ranked the proposals at; every later page ranks against
	// it, so one that expires or is decided between pages is neither listed twice nor left out.
	At time.Time `json:"n"`
}

// CursorOf is the cursor after the proposal, in a walk ranked at at (Page.At).
func CursorOf(p *ListedProposal, at time.Time) Cursor {
	c := Cursor{Rank: 1, CreatedAt: p.CreatedAt, ID: p.ID, At: at}
	if liveAt(p, at) {
		c.Rank = 0
	}
	return c
}

// liveAt reports whether the proposal was pending and not expired at the instant: not decided by then.
func liveAt(p *ListedProposal, at time.Time) bool {
	if !at.Before(p.ExpiresAt) {
		return false
	}
	return p.DecidedAt == nil || p.DecidedAt.After(at)
}

// Page is a page of proposals and the instant its walk ranks them at: the cursor carries it on. Its
// proposals leave their inputs out (ListedProposal).
type Page struct {
	Proposals []ListedProposal
	At        time.Time
}

var errNoActor = errors.New("proposal: a query needs an actor with a workspace")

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
		return fmt.Errorf("proposal: read: %w", err)
	}
	return nil
}

// Proposals lists the proposals the actor may see: those live at the walk's instant first (the first
// page's now, which the cursor carries), then the rest, each oldest first; at most limit+1 after the
// cursor, so the caller knows whether more follow. A status shows as it is now. Each leaves its input
// out, with its size and summary in its place (ListedProposal), so the answer never carries a page of
// inputs of up to 1 MiB each; the rows read leave it out too (ListLiveProposals, ListSettledProposals
// read the size and summary stored beside it).
func (r *Reader) Proposals(ctx context.Context, actor *command.Actor, f *Filter, after *Cursor, limit int) (Page, error) {
	if actor == nil || actor.Workspace == uuid.Nil {
		return Page{}, errNoActor
	}
	now := r.now()
	page := Page{At: now}
	if after != nil && !after.At.IsZero() {
		page.At = after.At
	}
	l := listing{actor: actor, f: f, at: page.At, max: min(max(limit, 1), maxLimit) + 1}
	err := r.read(ctx, actor, func(q *db.Queries) error {
		rows, err := l.rows(ctx, q, after)
		if err != nil {
			return err
		}
		page.Proposals = make([]ListedProposal, 0, len(rows))
		for i := range rows {
			row := proposalOfRow(&rows[i])
			p, err := command.ProposalOf(&row, rows[i].AgentName, now)
			if err != nil {
				return err //nolint:wrapcheck // command says what failed
			}
			page.Proposals = append(page.Proposals, listed(&p, int(rows[i].InputBytes), json.RawMessage(rows[i].InputSummary)))
		}
		return nil
	})
	return page, err
}

// proposalOfRow is the listed row as a proposal without its input (which the list never reads).
func proposalOfRow(r *db.ListLiveProposalsRow) db.Proposal {
	return db.Proposal{
		WorkspaceID: r.WorkspaceID, ID: r.ID, AgentID: r.AgentID, Command: r.Command,
		ExpectedVersion: r.ExpectedVersion, Rationale: r.Rationale, BusinessLines: r.BusinessLines,
		Preview: r.Preview, Status: r.Status, CreatedAt: r.CreatedAt, ExpiresAt: r.ExpiresAt,
		DecidedBy: r.DecidedBy, DecidedAt: r.DecidedAt, RejectReason: r.RejectReason, EventID: r.EventID,
		InsightID: r.InsightID, InputBytes: r.InputBytes, InputSummary: r.InputSummary,
	}
}

// listing is one page of a walk: the live proposals at its instant (ListLiveProposals), then the rest
// (ListSettledProposals), as the status filter asks.
type listing struct {
	actor *command.Actor
	f     *Filter
	at    time.Time
	max   int // rows to read: the page's limit and one more
}

func (l *listing) rows(ctx context.Context, q *db.Queries, after *Cursor) ([]db.ListLiveProposalsRow, error) {
	live := l.f.Status == "" || l.f.Status == command.ProposalPending
	settled := l.f.Status != command.ProposalPending
	var rows []db.ListLiveProposalsRow
	if live && (after == nil || after.Rank == 0) {
		params := db.ListLiveProposalsParams{
			WorkspaceID: l.actor.Workspace, At: l.at, AllLines: l.actor.HasAllLines(), Lines: l.actor.LineList(),
			AgentID: nonNil(l.f.Agent), Line: nonNil(l.f.BusinessLine), Command: nonEmpty(l.f.Command),
			MaxRows: rowsParam(l.max),
		}
		if after != nil {
			params.AfterCreatedAt, params.AfterID = &after.CreatedAt, &after.ID
		}
		var err error
		if rows, err = q.ListLiveProposals(ctx, params); err != nil {
			return nil, fmt.Errorf("list the live proposals: %w", err)
		}
	}
	if !settled || len(rows) >= l.max {
		return rows, nil
	}
	params := db.ListSettledProposalsParams{
		WorkspaceID: l.actor.Workspace, At: l.at, AllLines: l.actor.HasAllLines(), Lines: l.actor.LineList(),
		AgentID: nonNil(l.f.Agent), Line: nonNil(l.f.BusinessLine), Command: nonEmpty(l.f.Command),
		MaxRows: rowsParam(l.max - len(rows)),
	}
	switch l.f.Status {
	case "":
	case command.ProposalExpired:
		params.Status = new(string(command.ProposalPending))
	default:
		params.Status = new(string(l.f.Status))
	}
	if after != nil && after.Rank == 1 {
		params.AfterCreatedAt, params.AfterID = &after.CreatedAt, &after.ID
	}
	rest, err := q.ListSettledProposals(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("list the settled proposals: %w", err)
	}
	for i := range rest {
		rows = append(rows, db.ListLiveProposalsRow(rest[i]))
	}
	return rows, nil
}

// maxLimit is the most proposals a page has.
const maxLimit = 1000

// rowsParam is a number of rows to read, at most a page's and one more, as the queries take it.
func rowsParam(n int) int32 { return int32(min(max(n, 0), maxLimit+1)) }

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

// Proposal is one proposal with its preview; one the actor may not see (another line's) is ErrNotFound.
func (r *Reader) Proposal(ctx context.Context, actor *command.Actor, id uuid.UUID) (command.Proposal, error) {
	now := r.now()
	var out command.Proposal
	err := r.read(ctx, actor, func(q *db.Queries) error {
		row, err := q.GetProposal(ctx, db.GetProposalParams{WorkspaceID: actor.Workspace, ID: id})
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return ErrNotFound
		case err != nil:
			return fmt.Errorf("read the proposal: %w", err)
		case !visible(actor, &row.Proposal):
			return ErrNotFound
		}
		out, err = command.ProposalOf(&row.Proposal, row.AgentName, now)
		return err //nolint:wrapcheck // command says what failed
	})
	return out, err
}
