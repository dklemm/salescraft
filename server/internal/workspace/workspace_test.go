package workspace_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// roles is a workspace's cast: its owner, an admin, a member with all lines, and an agent.
type roles struct {
	ws                    uuid.UUID
	owner, admin, member  *command.Actor
	ownerM, adminM, membM uuid.UUID
}

func newRoles(t *testing.T, e env) roles {
	t.Helper()
	created, owner := e.newWorkspace(t)
	ws := created.Workspace.ID
	admin := e.addMember(t, ws, command.RoleAdmin, nil)
	mem := e.addMember(t, ws, command.RoleMember, nil)
	return roles{
		ws: ws, owner: owner, admin: admin.actor, member: mem.actor,
		ownerM: created.Membership.ID, adminM: admin.membership, membM: mem.membership,
	}
}

// R-2.1: owners and admins hold the settings and members permissions; members and agents (whatever
// their role) are refused, and a refused command writes nothing.
func TestSettingsAndMembersCommandsAreForOwnersAndAdmins(t *testing.T) {
	e := newEnv(t)
	r := newRoles(t, e)
	refused := []struct {
		name  string
		actor *command.Actor
	}{
		{"member", r.member},
		{"agent with the owner role", asAgent(r.owner)},
		{"agent with the admin role", asAgent(r.admin)},
		{"agent", asAgent(r.member)},
	}
	inputs := map[string]any{
		"workspace.rename":         workspace.RenameInput{Name: "Renamed"},
		"business_line.create":     workspace.CreateBusinessLineInput{Name: "Refused"},
		"membership.change_role":   workspace.ChangeRoleInput{MembershipID: r.membM, Role: command.RoleAdmin},
		"membership.change_access": workspace.ChangeAccessInput{MembershipID: r.membM, AllLines: true},
		"membership.change":        workspace.ChangeInput{MembershipID: r.membM, Role: command.RoleAdmin, AllLines: true},
		"membership.remove":        workspace.RemoveMembershipInput{MembershipID: r.membM},
	}
	before := len(e.events(t, r.ws))
	for name, in := range inputs {
		for _, ref := range refused {
			t.Run(name+" by "+ref.name, func(t *testing.T) {
				_, err := e.run(ref.actor, name, in)
				wantError(t, err, command.ErrForbidden)
			})
		}
	}
	if after := len(e.events(t, r.ws)); after != before {
		t.Errorf("refused commands wrote %d events", after-before)
	}
}

func TestRename(t *testing.T) {
	e := newEnv(t)
	r := newRoles(t, e)
	for i, actor := range []*command.Actor{r.owner, r.admin} {
		name := []string{"  Acme Group ", "Acme Holdings"}[i]
		res, err := e.run(actor, "workspace.rename", workspace.RenameInput{Name: name}, int64(i+1))
		if err != nil {
			t.Fatalf("rename by %s: %v", actor.Role, err)
		}
		w, ok := res.Output.(workspace.Workspace)
		if !ok || w.Name != strings.TrimSpace(name) || w.Version != int64(i+2) || w.ID != r.ws {
			t.Errorf("rename by %s = %+v", actor.Role, res.Output)
		}
	}
	current, err := e.reader.Current(t.Context(), r.member)
	if err != nil || current.Name != "Acme Holdings" || current.Version != 3 {
		t.Errorf("Current = %+v, %v", current, err)
	}

	_, err = e.run(r.owner, "workspace.rename", workspace.RenameInput{Name: "Stale"}, 1)
	wantError(t, err, command.ErrConflict)
	for _, blank := range []string{"", "   ", strings.Repeat("x", workspace.MaxWorkspaceName+1)} {
		_, err = e.run(r.owner, "workspace.rename", workspace.RenameInput{Name: blank})
		wantError(t, err, command.Invalid(command.CodeInvalidInput, ""))
	}
	evs := e.events(t, r.ws)
	if last := evs[len(evs)-1]; last.Command != "workspace.rename" || last.ActorID != r.admin.ID || last.ActorKind != "user" {
		t.Errorf("last event = %s by %s %s", last.Command, last.ActorKind, last.ActorID)
	}
}

func TestCreateBusinessLine(t *testing.T) {
	e := newEnv(t)
	r := newRoles(t, e)
	res, err := e.run(r.admin, "business_line.create", workspace.CreateBusinessLineInput{Name: " Consulting "})
	if err != nil {
		t.Fatal(err)
	}
	line, ok := res.Output.(workspace.BusinessLine)
	if !ok || line.Name != "Consulting" || line.Version != 1 || line.ID.Version() != 7 {
		t.Errorf("created %+v", res.Output)
	}
	// A business line belongs to itself, so its events are hidden from members without it (crm-core:
	// EntityRef.BusinessLine, docs/SPEC.md §3.12).
	if len(res.Entities) != 1 || res.Entities[0].Type != "business_line" || res.Entities[0].ID != line.ID ||
		res.Entities[0].BusinessLine == nil || *res.Entities[0].BusinessLine != line.ID {
		t.Errorf("entities %+v", res.Entities)
	}
	e.newLine(t, r.owner, "Product X")

	_, err = e.run(r.owner, "business_line.create", workspace.CreateBusinessLineInput{Name: "CONSULTING"})
	wantError(t, err, workspace.ErrBusinessLineNameTaken)
	_, err = e.run(r.owner, "business_line.create", workspace.CreateBusinessLineInput{Name: " "})
	wantError(t, err, command.Invalid(command.CodeInvalidInput, ""))

	// Names are unique per workspace only.
	_, other := e.newWorkspace(t)
	e.newLine(t, other, "Consulting")

	lines, err := e.reader.BusinessLines(t.Context(), r.member, false)
	if err != nil || len(lines) != 2 || lines[0].Name != "Consulting" || lines[1].Name != "Product X" {
		t.Errorf("BusinessLines = %+v, %v", lines, err)
	}
}

// R-2.2: only owners give or take the owner role; admins manage the other roles. Owners and admins
// get every business line.
func TestChangeRole(t *testing.T) {
	e := newEnv(t)
	r := newRoles(t, e)
	line := e.newLine(t, r.owner, "Consulting")
	restricted := e.addMember(t, r.ws, command.RoleMember, []uuid.UUID{line})

	change := func(actor *command.Actor, m uuid.UUID, role command.Role) (workspace.Membership, error) {
		res, err := e.run(actor, "membership.change_role", workspace.ChangeRoleInput{MembershipID: m, Role: role})
		if err != nil {
			return workspace.Membership{}, err
		}
		out, _ := res.Output.(workspace.Membership)
		return out, nil
	}

	// An admin promotes a restricted member to admin: all lines from then on.
	m, err := change(r.admin, restricted.membership, command.RoleAdmin)
	if err != nil || m.Role != command.RoleAdmin || !m.Access.AllLines || len(m.Access.BusinessLines) != 0 || m.Version != 2 {
		t.Fatalf("member to admin = %+v, %v", m, err)
	}
	if a := e.actorFor(t, r.ws, restricted.user); a.Role != command.RoleAdmin || !a.HasAllLines() {
		t.Errorf("actor after promotion = %+v", a)
	}
	// Back to member: they keep all lines until their access is changed.
	if m, err = change(r.admin, restricted.membership, command.RoleMember); err != nil || m.Role != command.RoleMember || !m.Access.AllLines {
		t.Errorf("admin to member = %+v, %v", m, err)
	}

	// The owner role: admins can neither give nor take it.
	_, err = change(r.admin, r.membM, command.RoleOwner)
	wantError(t, err, workspace.ErrOwnerRoleForbidden)
	_, err = change(r.admin, r.ownerM, command.RoleAdmin)
	wantError(t, err, workspace.ErrOwnerRoleForbidden)
	_, err = change(r.admin, r.ownerM, command.RoleMember)
	wantError(t, err, workspace.ErrOwnerRoleForbidden)

	// The last owner keeps the role, even when they give it up themselves.
	_, err = change(r.owner, r.ownerM, command.RoleAdmin)
	wantError(t, err, workspace.ErrLastOwner)

	// The owner makes another owner; then either may step down, not both.
	if m, err = change(r.owner, r.adminM, command.RoleOwner); err != nil || m.Role != command.RoleOwner || !m.Access.AllLines {
		t.Fatalf("admin to owner = %+v, %v", m, err)
	}
	if _, err = change(r.owner, r.ownerM, command.RoleAdmin); err != nil {
		t.Fatalf("owner steps down with a second owner: %v", err)
	}
	newOwner := e.actorFor(t, r.ws, r.admin.ID)
	_, err = change(newOwner, r.adminM, command.RoleMember)
	wantError(t, err, workspace.ErrLastOwner)

	// Unchanged role: nothing to do, still one event, no new version.
	before, _ := e.membership(t, r.owner, r.membM)
	if m, err = change(newOwner, r.membM, command.RoleMember); err != nil || m.Version != before.Version {
		t.Errorf("same role = %+v, %v", m, err)
	}

	// Unknown memberships, and those of another workspace, do not exist.
	_, err = change(newOwner, uuid.Must(uuid.NewV7()), command.RoleAdmin)
	wantError(t, err, workspace.ErrMembershipNotFound)
	otherWS, _ := e.newWorkspace(t)
	_, err = change(newOwner, otherWS.Membership.ID, command.RoleAdmin)
	wantError(t, err, workspace.ErrMembershipNotFound)

	_, err = change(newOwner, r.membM, "boss")
	wantError(t, err, command.Invalid(command.CodeInvalidInput, ""))
	_, err = e.run(newOwner, "membership.change_role", workspace.ChangeRoleInput{MembershipID: r.membM, Role: command.RoleAdmin}, 99)
	wantError(t, err, command.ErrConflict)
}

// R-2.3: access is all lines or a chosen set, none when empty, for members only; owners and admins
// always have all lines.
func TestChangeAccess(t *testing.T) {
	e := newEnv(t)
	r := newRoles(t, e)
	a, b := e.newLine(t, r.owner, "Consulting"), e.newLine(t, r.owner, "Product X")
	access := func(actor *command.Actor, m uuid.UUID, all bool, lines ...uuid.UUID) (workspace.Membership, error) {
		res, err := e.run(actor, "membership.change_access", workspace.ChangeAccessInput{MembershipID: m, AllLines: all, Lines: lines})
		if err != nil {
			return workspace.Membership{}, err
		}
		out, _ := res.Output.(workspace.Membership)
		return out, nil
	}

	m, err := access(r.admin, r.membM, false, b, a, b)
	want := []uuid.UUID{a, b}
	slices.SortFunc(want, func(x, y uuid.UUID) int { return strings.Compare(x.String(), y.String()) })
	if err != nil || m.Access.AllLines || !slices.Equal(m.Access.BusinessLines, want) || m.Version != 2 {
		t.Fatalf("chosen set = %+v, %v", m, err)
	}
	if got, _ := e.membership(t, r.owner, r.membM); got.Access.AllLines || !slices.Equal(got.Access.BusinessLines, want) {
		t.Errorf("Members shows %+v", got.Access)
	}
	if m, err = access(r.owner, r.membM, false, a); err != nil || !slices.Equal(m.Access.BusinessLines, []uuid.UUID{a}) {
		t.Errorf("narrowed = %+v, %v", m, err)
	}
	if m, err = access(r.owner, r.membM, true); err != nil || !m.Access.AllLines || len(m.Access.BusinessLines) != 0 {
		t.Errorf("all lines = %+v, %v", m, err)
	}
	// No lines at all: refused (invalid_input) until R-2.3 allowed it for people who join with no
	// lines (docs/decisions/2026-12-22-sign-in-is-per-workspace-either-passwords-or-one-oidc-provid.md).
	if m, err = access(r.owner, r.membM, false); err != nil || m.Access.AllLines || len(m.Access.BusinessLines) != 0 {
		t.Errorf("no lines = %+v, %v", m, err)
	}
	if got, _ := e.membership(t, r.owner, r.membM); got.Access.AllLines || len(got.Access.BusinessLines) != 0 {
		t.Errorf("Members shows %+v for no lines", got.Access)
	}

	// Owners and admins always have all lines.
	_, err = access(r.owner, r.adminM, false, a)
	wantError(t, err, workspace.ErrAccessFixedForRole)
	_, err = access(r.owner, r.ownerM, false, a)
	wantError(t, err, workspace.ErrAccessFixedForRole)
	if _, err = access(r.owner, r.adminM, true); err != nil {
		t.Errorf("all lines for an admin: %v", err)
	}

	// Lines must be the workspace's own.
	_, err = access(r.owner, r.membM, false, uuid.Must(uuid.NewV7()))
	wantError(t, err, workspace.ErrBusinessLineNotFound)
	_, otherOwner := e.newWorkspace(t)
	_, err = access(r.owner, r.membM, false, a, e.newLine(t, otherOwner, "Theirs"))
	wantError(t, err, workspace.ErrBusinessLineNotFound)

	for _, bad := range []workspace.ChangeAccessInput{
		{MembershipID: r.membM, AllLines: true, Lines: []uuid.UUID{a}},
		{MembershipID: r.membM, Lines: []uuid.UUID{uuid.Nil}},
		{MembershipID: r.membM, Lines: make([]uuid.UUID, workspace.MaxChosenLines+1)},
	} {
		_, err = e.run(r.owner, "membership.change_access", bad)
		wantError(t, err, command.Invalid(command.CodeInvalidInput, ""))
	}
	_, err = e.run(r.owner, "membership.change_access", workspace.ChangeAccessInput{MembershipID: r.membM, AllLines: true}, 1)
	wantError(t, err, command.ErrConflict)
}

// membership.change sets role and access in one transaction (assumed 2026-12-14, not confirmed): a
// member demoted and restricted at once never holds all lines, and a refusal changes neither.
func TestChange(t *testing.T) {
	e := newEnv(t)
	r := newRoles(t, e)
	a, b := e.newLine(t, r.owner, "Consulting"), e.newLine(t, r.owner, "Product X")
	change := func(actor *command.Actor, in workspace.ChangeInput, version ...int64) (workspace.Membership, error) {
		res, err := e.run(actor, "membership.change", in, version...)
		if err != nil {
			return workspace.Membership{}, err
		}
		out, _ := res.Output.(workspace.Membership)
		return out, nil
	}

	// The admin is made a member restricted to one line: one command, one new version, one event.
	before := len(e.events(t, r.ws))
	m, err := change(r.owner, workspace.ChangeInput{MembershipID: r.adminM, Role: command.RoleMember, Lines: []uuid.UUID{a}}, 1)
	if err != nil || m.Role != command.RoleMember || m.Access.AllLines || !slices.Equal(m.Access.BusinessLines, []uuid.UUID{a}) || m.Version != 2 {
		t.Fatalf("admin to restricted member = %+v, %v", m, err)
	}
	if n := len(e.events(t, r.ws)) - before; n != 1 {
		t.Errorf("%d events, want 1", n)
	}
	if got := e.actorFor(t, r.ws, r.admin.ID); got.Role != command.RoleMember || got.HasAllLines() {
		t.Errorf("actor after the change = %+v", got)
	}
	// Back to admin: all lines, the chosen ones dropped.
	if m, err = change(r.owner, workspace.ChangeInput{MembershipID: r.adminM, Role: command.RoleAdmin, AllLines: true}); err != nil ||
		m.Role != command.RoleAdmin || !m.Access.AllLines || len(m.Access.BusinessLines) != 0 {
		t.Errorf("back to admin = %+v, %v", m, err)
	}
	// Access alone, the role unchanged.
	if m, err = change(r.admin, workspace.ChangeInput{MembershipID: r.membM, Role: command.RoleMember, Lines: []uuid.UUID{b, a, b}}); err != nil ||
		m.Role != command.RoleMember || len(m.Access.BusinessLines) != 2 {
		t.Errorf("access only = %+v, %v", m, err)
	}

	// Refusals change neither the role nor the access.
	unchanged := func(id uuid.UUID, want workspace.Member) {
		t.Helper()
		if got, _ := e.membership(t, r.owner, id); got.Role != want.Role || got.Version != want.Version || got.Access.AllLines != want.Access.AllLines {
			t.Errorf("after a refusal %+v, want %+v", got, want)
		}
	}
	admin, _ := e.membership(t, r.owner, r.adminM)
	_, err = change(r.owner, workspace.ChangeInput{MembershipID: r.adminM, Role: command.RoleMember, Lines: []uuid.UUID{uuid.Must(uuid.NewV7())}})
	wantError(t, err, workspace.ErrBusinessLineNotFound)
	unchanged(r.adminM, admin)
	_, err = change(r.owner, workspace.ChangeInput{MembershipID: r.adminM, Role: command.RoleAdmin, Lines: []uuid.UUID{a}})
	wantError(t, err, workspace.ErrAccessFixedForRole)
	unchanged(r.adminM, admin)
	_, err = change(r.owner, workspace.ChangeInput{MembershipID: r.adminM, Role: command.RoleMember, Lines: []uuid.UUID{a}}, admin.Version-1)
	wantError(t, err, command.ErrConflict)
	unchanged(r.adminM, admin)

	// The role rules of membership.change_role hold.
	_, err = change(r.admin, workspace.ChangeInput{MembershipID: r.membM, Role: command.RoleOwner, AllLines: true})
	wantError(t, err, workspace.ErrOwnerRoleForbidden)
	_, err = change(r.admin, workspace.ChangeInput{MembershipID: r.ownerM, Role: command.RoleMember, Lines: []uuid.UUID{a}})
	wantError(t, err, workspace.ErrOwnerRoleForbidden)
	_, err = change(r.owner, workspace.ChangeInput{MembershipID: r.ownerM, Role: command.RoleMember, Lines: []uuid.UUID{a}})
	wantError(t, err, workspace.ErrLastOwner)
	_, err = change(r.owner, workspace.ChangeInput{MembershipID: uuid.Must(uuid.NewV7()), Role: command.RoleMember, AllLines: true})
	wantError(t, err, workspace.ErrMembershipNotFound)

	// A member may have no lines (docs/decisions/2026-12-22-sign-in-is-per-workspace-either-passwords-or-one-oidc-provid.md:
	// newcomers join with none by default), so a change to member with an empty set is no longer invalid.
	if _, err = change(r.owner, workspace.ChangeInput{MembershipID: r.membM, Role: command.RoleMember}); err != nil {
		t.Errorf("a member with no lines: %v", err)
	}
	if got, _ := e.membership(t, r.owner, r.membM); got.Access.AllLines || len(got.Access.BusinessLines) != 0 {
		t.Errorf("a member with no lines has %+v", got)
	}

	for _, bad := range []workspace.ChangeInput{
		{MembershipID: r.membM, Role: "boss", AllLines: true},
		{MembershipID: r.membM, Role: command.RoleMember, AllLines: true, Lines: []uuid.UUID{a}},
		{MembershipID: r.membM, Role: command.RoleMember, Lines: []uuid.UUID{uuid.Nil}},
	} {
		_, err = e.run(r.owner, "membership.change", bad)
		wantError(t, err, command.Invalid(command.CodeInvalidInput, ""))
	}
}

// R-2.4: admins remove members and admins; only owners remove owners, and never the last one.
func TestRemoveMembership(t *testing.T) {
	e := newEnv(t)
	r := newRoles(t, e)
	line := e.newLine(t, r.owner, "Consulting")
	restricted := e.addMember(t, r.ws, command.RoleMember, []uuid.UUID{line})

	res, err := e.run(r.admin, "membership.remove", workspace.RemoveMembershipInput{MembershipID: restricted.membership})
	if err != nil {
		t.Fatal(err)
	}
	out, _ := res.Output.(workspace.RemoveMembershipOutput)
	if out.Removed.ID != restricted.membership || !slices.Equal(out.Removed.Access.BusinessLines, []uuid.UUID{line}) {
		t.Errorf("removed %+v", out.Removed)
	}
	if _, ok := e.membership(t, r.owner, restricted.membership); ok {
		t.Error("the removed membership is still listed")
	}
	if _, err = workspace.ActorFor(t.Context(), e.store, r.ws, restricted.user); !errors.Is(err, workspace.ErrNotMember) {
		t.Errorf("ActorFor a removed member: %v", err)
	}
	_, err = e.run(r.admin, "membership.remove", workspace.RemoveMembershipInput{MembershipID: restricted.membership})
	wantError(t, err, workspace.ErrMembershipNotFound)

	_, err = e.run(r.admin, "membership.remove", workspace.RemoveMembershipInput{MembershipID: r.ownerM})
	wantError(t, err, workspace.ErrOwnerRoleForbidden)
	_, err = e.run(r.owner, "membership.remove", workspace.RemoveMembershipInput{MembershipID: r.ownerM})
	wantError(t, err, workspace.ErrLastOwner)

	// With a second owner, the first may leave.
	mustRun[workspace.Membership](t, e, r.owner, "membership.change_role", workspace.ChangeRoleInput{MembershipID: r.adminM, Role: command.RoleOwner})
	if _, err = e.run(r.owner, "membership.remove", workspace.RemoveMembershipInput{MembershipID: r.ownerM}); err != nil {
		t.Fatalf("an owner leaves a workspace with another owner: %v", err)
	}
	members, err := e.reader.Members(t.Context(), r.member)
	if err != nil || len(members) != 2 {
		t.Fatalf("Members = %+v, %v", members, err)
	}
	if members[0].Role != command.RoleOwner || members[0].UserID != r.admin.ID || members[0].Email == "" {
		t.Errorf("remaining owner %+v", members[0])
	}
}

// R-2.5: two owners taking the owner role from each other at the same time leave one owner.
func TestLastOwnerHoldsUnderConcurrency(t *testing.T) {
	e := newEnv(t)
	for range 5 {
		created, owner := e.newWorkspace(t)
		second := e.addMember(t, created.Workspace.ID, command.RoleOwner, nil)
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for i, c := range []struct {
			actor *command.Actor
			m     uuid.UUID
		}{{owner, second.membership}, {second.actor, created.Membership.ID}} {
			wg.Go(func() {
				_, errs[i] = e.run(c.actor, "membership.change_role", workspace.ChangeRoleInput{MembershipID: c.m, Role: command.RoleMember})
			})
		}
		wg.Wait()
		ok := 0
		for _, err := range errs {
			switch {
			case err == nil:
				ok++
			case errors.Is(err, workspace.ErrLastOwner), errors.Is(err, workspace.ErrOwnerRoleForbidden):
			default:
				t.Fatalf("unexpected error: %v", err)
			}
		}
		owners := 0
		members, err := e.reader.Members(t.Context(), owner)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range members {
			if m.Role == command.RoleOwner {
				owners++
			}
		}
		if ok != 1 || owners != 1 {
			t.Fatalf("%d commands succeeded, %d owners left; want 1 and 1", ok, owners)
		}
	}
}

// The operator command is crmd's alone: no person, whatever their role, runs it, and no adapter
// exposes it.
func TestCreateIsForCrmdOnly(t *testing.T) {
	cmd := workspace.CreateCommand(workspace.NoSetPasswordLinks{})
	e := newEnv(t, cmd)
	_, owner := e.newWorkspace(t)
	_, err := e.run(owner, "workspace.create", workspace.CreateInput{Slug: "x", Name: "X", OwnerEmail: "x@example.com"})
	wantError(t, err, command.ErrForbidden)
	for _, c := range workspace.Commands() {
		if c.Info().Name == "workspace.create" || c.Info().Permission == command.PermOperator {
			t.Errorf("%s is exposed", c.Info().Name)
		}
	}
}

func TestCreate(t *testing.T) {
	e := newEnv(t)
	slug := "acme-" + strings.ToLower(uuid.Must(uuid.NewV7()).String()[:8])
	email := newEmail()
	out, err := workspace.Create(t.Context(), e.store, links{}, workspace.CreateInput{
		Slug: slug, Name: " Acme ", OwnerEmail: strings.ToUpper(email), OwnerName: "Olive",
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.Workspace.Slug != slug || out.Workspace.Name != "Acme" || out.Workspace.DefaultLocale != "en-US" || out.Workspace.Version != 1 {
		t.Errorf("workspace %+v", out.Workspace)
	}
	if !out.NewUser || out.Owner.Email != email || out.Owner.Name != "Olive" || out.Owner.HasPassword {
		t.Errorf("owner %+v (new %v)", out.Owner, out.NewUser)
	}
	if out.Membership.Role != command.RoleOwner || !out.Membership.Access.AllLines || out.Membership.UserID != out.Owner.ID {
		t.Errorf("membership %+v", out.Membership)
	}
	if !strings.Contains(out.SetPasswordLink, slug) {
		t.Errorf("link %q", out.SetPasswordLink)
	}
	evs := e.events(t, out.Workspace.ID)
	if len(evs) != 1 || evs[0].Command != "workspace.create" || evs[0].ActorKind != "system" {
		t.Fatalf("events %+v", evs)
	}
	if strings.Contains(string(evs[0].Result), "set-password") || !strings.Contains(string(evs[0].Result), email) {
		t.Errorf("the event's result %s keeps the link, or lacks the owner", evs[0].Result)
	}

	// The same person owns a second workspace: the user is theirs already.
	again, err := workspace.Create(t.Context(), e.store, links{}, workspace.CreateInput{Slug: slug + "-2", Name: "Acme 2", OwnerEmail: email})
	if err != nil || again.NewUser || again.Owner.ID != out.Owner.ID || again.Owner.Name != "Olive" {
		t.Errorf("second workspace = %+v, %v", again, err)
	}

	_, err = workspace.Create(t.Context(), e.store, links{}, workspace.CreateInput{Slug: slug, Name: "Copy", OwnerEmail: newEmail()})
	wantError(t, err, workspace.ErrSlugTaken)
	for _, bad := range []workspace.CreateInput{
		{Slug: "-acme", Name: "A", OwnerEmail: email},
		{Slug: "Acme", Name: "A", OwnerEmail: email},
		{Slug: "acme-x", Name: " ", OwnerEmail: email},
		{Slug: "acme-x", Name: "A", OwnerEmail: "Olive <" + email + ">"},
		{Slug: "acme-x", Name: "A", OwnerEmail: "not an email"},
		{Slug: "acme-x", Name: "A", OwnerEmail: email, OwnerName: strings.Repeat("n", workspace.MaxUserName+1)},
	} {
		_, err = workspace.Create(t.Context(), e.store, links{}, bad)
		wantError(t, err, command.Invalid(command.CodeInvalidInput, ""))
	}
}

func TestQueriesNeedAnActor(t *testing.T) {
	e := newEnv(t)
	if _, err := e.reader.Current(t.Context(), nil); err == nil {
		t.Error("Current without an actor")
	}
	if _, err := e.reader.Members(t.Context(), &command.Actor{}); err == nil {
		t.Error("Members without a workspace")
	}
	gone := &command.Actor{Kind: command.ActorUser, ID: uuid.Must(uuid.NewV7()), Workspace: uuid.Must(uuid.NewV7()), Role: command.RoleOwner}
	if _, err := e.reader.Current(t.Context(), gone); !errors.Is(err, workspace.ErrWorkspaceNotFound) {
		t.Errorf("Current of a missing workspace: %v", err)
	}
	if _, err := workspace.ActorFor(context.Background(), e.store, gone.Workspace, gone.ID); !errors.Is(err, workspace.ErrNotMember) {
		t.Errorf("ActorFor a stranger: %v", err)
	}
}

// The database holds owners and admins to all lines too, whatever writes the row.
func TestDatabaseKeepsOwnersAndAdminsOnAllLines(t *testing.T) {
	e := newEnv(t)
	created, _ := e.newWorkspace(t)
	for _, role := range []string{"owner", "admin"} {
		err := e.store.WithTenant(t.Context(), created.Workspace.ID, func(_ *db.Queries, tx pgx.Tx) error {
			tag, err := tx.Exec(t.Context(), "UPDATE memberships SET role = $1, all_lines = false WHERE id = $2", role, created.Membership.ID)
			if err == nil && tag.RowsAffected() != 1 {
				t.Fatalf("updated %d rows", tag.RowsAffected())
			}
			return err
		})
		if err == nil || !strings.Contains(err.Error(), "memberships_owners_and_admins_have_all_lines") {
			t.Errorf("%s without all lines: %v", role, err)
		}
	}
}
