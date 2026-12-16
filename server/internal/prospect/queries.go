package prospect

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
var errNoActor = errors.New("prospect: a query needs an actor with a workspace")

// Reader runs the prospect lists' queries in the actor's workspace: only the lists of the business
// lines the actor may see (docs/SPEC.md R-2.6).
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
		return fmt.Errorf("prospect: read: %w", err)
	}
	return nil
}

// ProspectListMemberCounts are a list's members by status.
type ProspectListMemberCounts struct { //nolint:revive // stutters on purpose: the OpenAPI schema takes the type's name, which must say what it is and not clash with another package's
	ToContact int64 `json:"toContact"`
	Contacted int64 `json:"contacted"`
	Replied   int64 `json:"replied"`
	Converted int64 `json:"converted"`
	Excluded  int64 `json:"excluded"`
	Total     int64 `json:"total"`
}

// ListWithCounts is a list with its members counted by status.
type ListWithCounts struct {
	ProspectList
	Counts ProspectListMemberCounts `json:"counts" doc:"The list's members by status"`
}

// ListFilter narrows the lists. Zero values filter nothing.
type ListFilter struct {
	// BusinessLine keeps the lists of this line.
	BusinessLine uuid.UUID
	// Archived keeps the archived lists too.
	Archived bool
}

// Lists are the lists of the lines the actor may see, by line and name, each with its members counted
// by status (docs/SPEC.md R-3.11.5).
func (r *Reader) Lists(ctx context.Context, actor *command.Actor, f ListFilter) ([]ListWithCounts, error) {
	var out []ListWithCounts
	err := r.read(ctx, actor, func(q *db.Queries) error {
		rows, err := q.ListProspectLists(ctx, db.ListProspectListsParams{
			WorkspaceID: actor.Workspace, AllLines: actor.HasAllLines(), Lines: actor.LineList(),
			BusinessLineID: store.IDFilter(f.BusinessLine), IncludeArchived: f.Archived,
		})
		if err != nil {
			return fmt.Errorf("list the prospect lists: %w", err)
		}
		out = make([]ListWithCounts, len(rows))
		for i := range rows {
			row := &rows[i]
			l := db.ProspectList{
				WorkspaceID: row.WorkspaceID, ID: row.ID, BusinessLineID: row.BusinessLineID, Name: row.Name, Description: row.Description,
				Channel: row.Channel, OwnerID: row.OwnerID, Version: row.Version, CreatedByKind: row.CreatedByKind, CreatedByID: row.CreatedByID,
				CreatedAt: row.CreatedAt, ArchivedAt: row.ArchivedAt,
			}
			out[i] = ListWithCounts{ProspectList: listFrom(&l), Counts: ProspectListMemberCounts{
				ToContact: row.ToContact, Contacted: row.Contacted, Replied: row.Replied, Converted: row.Converted, Excluded: row.Excluded,
				Total: row.ToContact + row.Contacted + row.Replied + row.Converted + row.Excluded,
			}}
		}
		return nil
	})
	return out, err
}

// MemberCursor is where a list of members continues: after this member, by when it was added.
type MemberCursor struct {
	AddedAt time.Time `json:"a"`
	ID      uuid.UUID `json:"i"`
}

// MemberCursorOf is the cursor after the member.
func MemberCursorOf(m *ProspectListMember) MemberCursor {
	return MemberCursor{AddedAt: m.AddedAt, ID: m.ID}
}

// Members is the list, archived or not, and up to limit+1 of its members (of one status, unless status
// is ""), in the order they were added, after the cursor (nil: from the first), each with the name of
// the person or the organisation, read together. A list the actor may not see is ErrListNotFound
// (docs/SPEC.md R-3.11.5). The caller cuts the page and makes the next cursor from the last member
// shown.
func (r *Reader) Members(ctx context.Context, actor *command.Actor, list uuid.UUID, status Status, after *MemberCursor, limit int) (ProspectList, []ProspectListMember, error) {
	var (
		the ProspectList
		out []ProspectListMember
	)
	err := r.read(ctx, actor, func(q *db.Queries) error {
		l, err := q.GetProspectList(ctx, db.GetProspectListParams{WorkspaceID: actor.Workspace, ID: list})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !actor.CanAccessLine(l.BusinessLineID)) {
			return ErrListNotFound
		}
		if err != nil {
			return fmt.Errorf("read the prospect list: %w", err)
		}
		the = listFrom(&l)
		// The first page reads after a cursor before every member: the zero time and the nil UUID.
		p := db.ListProspectListMembersParams{WorkspaceID: actor.Workspace, ListID: list, RowLimit: store.RowLimit(limit)}
		if after != nil {
			p.AfterAt, p.AfterID = after.AddedAt, after.ID
		}
		var rows []db.ListProspectListMembersRow
		if status == "" {
			rows, err = q.ListProspectListMembers(ctx, p)
		} else {
			rows, err = membersOfStatus(ctx, q, &p, status)
		}
		if err != nil {
			return fmt.Errorf("list the members: %w", err)
		}
		out = make([]ProspectListMember, len(rows))
		for i := range rows {
			row := &rows[i]
			m := memberFrom(&db.ProspectListMember{
				WorkspaceID: row.WorkspaceID, ID: row.ID, ListID: row.ListID, PersonID: row.PersonID, OrganisationID: row.OrganisationID,
				Status: row.Status, ExcludedReason: row.ExcludedReason, AddedByKind: row.AddedByKind, AddedByID: row.AddedByID,
				AddedAt: row.AddedAt, StatusChangedAt: row.StatusChangedAt, Version: row.Version,
			})
			m.Name, m.Deleted = row.Name, row.Deleted
			out[i] = m
		}
		return nil
	})
	return the, out, err
}

// membersOfStatus reads the page of p's members of one status, through the query that binds the
// status to its index.
func membersOfStatus(ctx context.Context, q *db.Queries, p *db.ListProspectListMembersParams, status Status) ([]db.ListProspectListMembersRow, error) {
	rows, err := q.ListProspectListMembersOfStatus(ctx, db.ListProspectListMembersOfStatusParams{
		WorkspaceID: p.WorkspaceID, ListID: p.ListID, Status: string(status), AfterAt: p.AfterAt, AfterID: p.AfterID, RowLimit: p.RowLimit,
	})
	if err != nil {
		return nil, fmt.Errorf("list the members of status %s: %w", status, err)
	}
	out := make([]db.ListProspectListMembersRow, len(rows))
	for i := range rows {
		out[i] = db.ListProspectListMembersRow(rows[i])
	}
	return out, nil
}
