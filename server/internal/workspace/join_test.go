package workspace_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// join runs workspace.Join for a new user in a transaction of the workspace.
func (e env) join(t *testing.T, ws, user uuid.UUID, role command.Role, access workspace.Access) (workspace.Membership, error) {
	t.Helper()
	var m workspace.Membership
	err := e.store.WithTenant(t.Context(), ws, func(q *db.Queries, tx pgx.Tx) error {
		var err error
		m, err = workspace.Join(context.Background(), command.Tx{Q: q, SQL: tx}, ws, user, role, access)
		return err
	})
	return m, err
}

// newUser inserts a user and returns their id.
func (e env) newUser(t *testing.T) uuid.UUID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	err := e.store.WithGlobal(t.Context(), func(q *db.Queries, _ pgx.Tx) error {
		_, err := q.InsertUserIfNew(t.Context(), db.InsertUserIfNewParams{ID: id, Email: newEmail(), Locale: "en-US"})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// Join (accepting an invite) creates the membership with exactly the role and access given: owners
// and admins with all lines, members with all lines or exactly their chosen set, none when empty; a member cannot join
// twice, and the lines must be the workspace's.
func TestJoin(t *testing.T) {
	e := newEnv(t)
	out, owner := e.newWorkspace(t)
	ws := out.Workspace.ID
	a, b := e.newLine(t, owner, "A"), e.newLine(t, owner, "B")

	m, err := e.join(t, ws, e.newUser(t), command.RoleMember, workspace.Access{BusinessLines: []uuid.UUID{b, a, b}})
	want := []uuid.UUID{a, b}
	slices.SortFunc(want, func(x, y uuid.UUID) int { return slices.Compare(x[:], y[:]) })
	if err != nil || m.Role != command.RoleMember || m.Access.AllLines || !slices.Equal(m.Access.BusinessLines, want) {
		t.Fatalf("member with lines: %+v, %v", m, err)
	}
	if got, ok := e.membership(t, owner, m.ID); !ok || !slices.Equal(got.Access.BusinessLines, want) {
		t.Errorf("stored: %+v", got)
	}
	m, err = e.join(t, ws, e.newUser(t), command.RoleAdmin, workspace.Access{BusinessLines: []uuid.UUID{a}})
	if err != nil || !m.Access.AllLines || len(m.Access.BusinessLines) != 0 {
		t.Errorf("admin: %+v, %v", m, err)
	}
	user := e.newUser(t)
	if _, err := e.join(t, ws, user, command.RoleMember, workspace.Access{AllLines: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.join(t, ws, user, command.RoleMember, workspace.Access{AllLines: true}); !errors.Is(err, workspace.ErrAlreadyMember) {
		t.Errorf("twice: %v", err)
	}
	if _, err := e.join(t, ws, e.newUser(t), command.RoleMember, workspace.Access{BusinessLines: []uuid.UUID{uuid.Must(uuid.NewV7())}}); !errors.Is(err, workspace.ErrBusinessLineNotFound) {
		t.Errorf("another workspace's line: %v", err)
	}
	// A member without lines joins (they see the shared people and organisations only): refused before
	// R-2.3 allowed it for people who join on their first sign-in with no lines
	// (docs/decisions/2026-12-22-sign-in-is-per-workspace-either-passwords-or-one-oidc-provid.md).
	if m, err := e.join(t, ws, e.newUser(t), command.RoleMember, workspace.Access{}); err != nil || m.Access.AllLines || len(m.Access.BusinessLines) != 0 {
		t.Errorf("a member without lines: %+v, %v", m, err)
	}
	if _, err := e.join(t, ws, e.newUser(t), "boss", workspace.Access{AllLines: true}); err == nil {
		t.Error("an unknown role joined")
	}
}

func TestExportedRules(t *testing.T) {
	for s, want := range map[string]bool{"ivy@example.com": true, "Ivy <ivy@example.com>": false, " ivy@example.com": false, "ivy": false} {
		if workspace.ValidEmail(s) != want {
			t.Errorf("ValidEmail(%q) != %v", s, want)
		}
	}
	for _, tt := range []struct {
		a    command.Actor
		want bool
	}{
		{command.Actor{Kind: command.ActorUser, Role: command.RoleOwner}, true},
		{command.Actor{Kind: command.ActorUser, Role: command.RoleAdmin}, false},
		{command.Actor{Kind: command.ActorAgent, Role: command.RoleOwner}, false},
		{command.Actor{Kind: command.ActorSystem}, true},
	} {
		if workspace.GivesOwnerRole(&tt.a) != tt.want {
			t.Errorf("GivesOwnerRole(%+v) != %v", tt.a, tt.want)
		}
	}
}
