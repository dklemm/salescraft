package workspace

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

// ErrNotMember is returned by ActorFor when the user has no membership in the workspace.
var ErrNotMember = errors.New("workspace: the user is not a member of this workspace")

// errNoActor is a bug in the caller: a query needs the actor it reads for.
var errNoActor = errors.New("workspace: a query needs an actor with a workspace")

// ActorFor is the actor a user acts as in a workspace, read from their membership: the role and the
// business-line access as they are now. Adapters build the actor of each request with it, so a
// change of role or access applies from the next request on. ErrNotMember when there is no membership.
func ActorFor(ctx context.Context, st *store.Store, workspaceID, userID uuid.UUID) (*command.Actor, error) {
	var actor *command.Actor
	err := st.WithTenant(ctx, workspaceID, func(q *db.Queries, _ pgx.Tx) error {
		m, err := q.GetMembershipByUser(ctx, db.GetMembershipByUserParams{WorkspaceID: workspaceID, UserID: userID})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotMember
		}
		if err != nil {
			return fmt.Errorf("read the membership: %w", err)
		}
		access, err := accessOf(ctx, q, &m)
		if err != nil {
			return err
		}
		actor = &command.Actor{Kind: command.ActorUser, ID: userID, Workspace: workspaceID, Role: command.Role(m.Role), Lines: access.lineAccess()}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("workspace: actor for user %s: %w", userID, err)
	}
	return actor, nil
}

// accessOf reads a membership's access.
func accessOf(ctx context.Context, q *db.Queries, m *db.Membership) (Access, error) {
	if m.AllLines {
		return Access{AllLines: true, BusinessLines: []uuid.UUID{}}, nil
	}
	rows, err := q.ListMembershipLines(ctx, db.ListMembershipLinesParams{WorkspaceID: m.WorkspaceID, MembershipID: &m.ID})
	if err != nil {
		return Access{}, fmt.Errorf("read the chosen lines: %w", err)
	}
	lines := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		lines[i] = r.BusinessLineID
	}
	return Access{BusinessLines: lines}, nil
}

// Scope is the business lines a reader may see: every line, or exactly Lines. Queries of line-scoped
// records (deals, leads, relationships) filter by it in SQL: `WHERE (@all_lines OR business_line_id =
// ANY (@lines))`.
type Scope struct {
	All   bool
	Lines []uuid.UUID
}

// ScopeOf is the actor's scope: owners, admins and crmd itself see every line (docs/SPEC.md §2).
func ScopeOf(actor *command.Actor) Scope {
	if actor.HasAllLines() {
		return Scope{All: true}
	}
	return Scope{Lines: slices.Clone(actor.Lines.Lines)}
}

// Visible returns notFound when a record of the business line is hidden from the actor, nil when the
// actor may see and change it. A command naming a record by its id checks the record's line with it,
// so a record in a line the actor has no access to looks as if it did not exist (docs/SPEC.md §2:
// "hidden").
func Visible(actor *command.Actor, line uuid.UUID, notFound *command.Error) error {
	if actor.CanAccessLine(line) {
		return nil
	}
	return notFound
}

// Reader runs the workspace's queries (docs/SPEC.md §4.1: reads go through a query layer next to the
// command layer). Each query reads only the actor's workspace.
type Reader struct {
	store *store.Store
}

// NewReader reads through the store.
func NewReader(st *store.Store) *Reader { return &Reader{store: st} }

// read runs fn in a transaction scoped to the actor's workspace.
func (r *Reader) read(ctx context.Context, actor *command.Actor, fn func(q *db.Queries) error) error {
	if actor == nil || actor.Workspace == uuid.Nil {
		return errNoActor
	}
	err := r.store.WithTenant(ctx, actor.Workspace, func(q *db.Queries, _ pgx.Tx) error { return fn(q) })
	if err != nil {
		return fmt.Errorf("workspace: read: %w", err)
	}
	return nil
}

// Current is the actor's workspace.
func (r *Reader) Current(ctx context.Context, actor *command.Actor) (Workspace, error) {
	var w Workspace
	err := r.read(ctx, actor, func(q *db.Queries) error {
		row, err := q.GetWorkspace(ctx, actor.Workspace)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrWorkspaceNotFound
		}
		if err != nil {
			return fmt.Errorf("read the workspace: %w", err)
		}
		w = workspaceFrom(&row)
		return nil
	})
	return w, err
}

// Member is a membership with its user's email and name.
type Member struct {
	Membership
	Email string `json:"email"`
	Name  string `json:"name"`
}

// Members lists the workspace's members with their role and access, oldest membership first. Every
// member of the workspace may read it (to see who is on the team).
func (r *Reader) Members(ctx context.Context, actor *command.Actor) ([]Member, error) {
	var members []Member
	err := r.read(ctx, actor, func(q *db.Queries) error {
		rows, err := q.ListMembers(ctx, actor.Workspace)
		if err != nil {
			return fmt.Errorf("list the members: %w", err)
		}
		chosen, err := q.ListMembershipLines(ctx, db.ListMembershipLinesParams{WorkspaceID: actor.Workspace})
		if err != nil {
			return fmt.Errorf("list the chosen lines: %w", err)
		}
		lines := map[uuid.UUID][]uuid.UUID{}
		for _, c := range chosen {
			lines[c.MembershipID] = append(lines[c.MembershipID], c.BusinessLineID)
		}
		members = make([]Member, len(rows))
		for i := range rows {
			m := &rows[i].Membership
			members[i] = Member{Membership: membershipFrom(m, lines[m.ID]), Email: rows[i].Email, Name: rows[i].Name}
		}
		return nil
	})
	return members, err
}

// BusinessLines lists the business lines the actor may work in, by name: every line for owners,
// admins and members with all lines (including lines created after they joined), otherwise their
// chosen set. Archived lines are left out unless archived is true.
func (r *Reader) BusinessLines(ctx context.Context, actor *command.Actor, archived bool) ([]BusinessLine, error) {
	var lines []BusinessLine
	err := r.read(ctx, actor, func(q *db.Queries) error {
		scope := ScopeOf(actor)
		rows, err := q.ListBusinessLines(ctx, db.ListBusinessLinesParams{
			WorkspaceID: actor.Workspace, AllLines: scope.All, Lines: scope.Lines, IncludeArchived: archived,
		})
		if err != nil {
			return fmt.Errorf("list the business lines: %w", err)
		}
		lines = make([]BusinessLine, len(rows))
		for i := range rows {
			lines[i] = businessLineFrom(&rows[i])
		}
		return nil
	})
	return lines, err
}
