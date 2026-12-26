package oidc_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/auth"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/oidc"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/testutil"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// membershipOf is the user's membership in the workspace.
func (e *flowEnv) membershipOf(t *testing.T, ws, user uuid.UUID) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	err := e.store.WithTenant(t.Context(), ws, func(q *db.Queries, _ pgx.Tx) error {
		m, err := q.GetMembershipByUser(t.Context(), db.GetMembershipByUserParams{WorkspaceID: ws, UserID: user})
		id = m.ID
		return err
	})
	if err != nil {
		t.Fatalf("membership of %s: %v", user, err)
	}
	return id
}

// remove removes the user from the site's workspace as its owner, and fails unless they are blocked.
func (e *flowEnv) remove(t *testing.T, s *site, user uuid.UUID) {
	t.Helper()
	res, err := e.run(s.owner, "membership.remove", workspace.RemoveMembershipInput{MembershipID: e.membershipOf(t, s.out.Workspace.ID, user)})
	if err != nil {
		t.Fatalf("membership.remove: %v", err)
	}
	if out, _ := res.Output.(workspace.RemoveMembershipOutput); !out.Blocked {
		t.Fatalf("membership.remove in oidc mode did not block: %+v", res.Output)
	}
}

// R-2.4, R-4.5.27, R-4.5.34: a member removed while the provider decides who gets in is blocked: their
// session ends, and the provider's next sign-in is refused (oidc_blocked, logged at info and counted)
// with no session and no join. Let back in (membership.unblock), they rejoin as a newcomer, with the
// newcomers' access whatever they had before.
func TestRemovedMemberIsBlockedUntilLetBackIn(t *testing.T) {
	t.Parallel()
	e := newFlowEnv(t)
	s := e.newSite(t, oidc.ModeOIDC, testutil.KeycloakRealm)
	me, b := e.signedIn(t, &s, &testutil.KeycloakAlice)
	if _, err := e.run(s.owner, "membership.change_role", workspace.ChangeRoleInput{MembershipID: e.membershipOf(t, s.out.Workspace.ID, me.User.ID), Role: command.RoleAdmin}); err != nil {
		t.Fatal(err)
	}

	e.remove(t, &s, me.User.ID)
	if status, _ := e.me(t, &s, b); status != http.StatusUnauthorized {
		t.Errorf("the removed member's session: %d", status)
	}
	if got := e.refusal(t, &s, &testutil.KeycloakAlice); got != oidc.ReasonBlocked {
		t.Fatalf("a removed member signing in: %s, want %s", got, oidc.ReasonBlocked)
	}
	if why := e.refused(t, oidc.ReasonBlocked).Attrs["why"]; why != "the person was removed from the workspace" {
		t.Errorf("why %v", why)
	}
	if joins := e.arguments(t, s.out.Workspace.ID, "membership.join"); len(joins) != 1 {
		t.Errorf("a blocked person joined: %v", joins)
	}

	if _, err := e.run(s.owner, "membership.unblock", workspace.UnblockInput{UserID: me.User.ID}); err != nil {
		t.Fatal(err)
	}
	back, _ := e.signedIn(t, &s, &testutil.KeycloakAlice)
	if back.User.ID != me.User.ID || back.Role != command.RoleMember || back.Access.AllLines || len(back.Access.BusinessLines) != 0 {
		t.Errorf("let back in as %+v, want %s as a newcomer", back, me.User.ID)
	}
	if joins := e.arguments(t, s.out.Workspace.ID, "membership.join"); len(joins) != 2 || joins[1]["newUser"] != false {
		t.Errorf("membership.join events %v", joins)
	}
	if got := e.signIns(t); got[oidc.ReasonBlocked] != 1 || got["joined"] != 2 {
		t.Errorf("crm_oidc_signin_total %v", got)
	}
}

// R-4.5.35: in oidc mode an invite is the role and access set in advance, and the clearest sign of
// wanting someone back: it lifts their block. She has an account, so its email carries the one-time
// accept link with the provider (R-4.5.27; changed from "carries no token" by
// docs/decisions/2026-12-22-an-existing-user-of-another-workspace-is-linked-by-a-provide.md); her
// identity is linked, so her plain sign-in joins her too, with exactly the invite's role and access,
// and the invite is marked accepted.
func TestInviteLetsABlockedPersonBackIn(t *testing.T) {
	t.Parallel()
	e := newFlowEnv(t)
	s := e.newSite(t, oidc.ModeOIDC, testutil.KeycloakRealm)
	me, _ := e.signedIn(t, &s, &testutil.KeycloakDora)
	e.remove(t, &s, me.User.ID)
	if got := e.refusal(t, &s, &testutil.KeycloakDora); got != oidc.ReasonBlocked {
		t.Fatalf("removed: %s", got)
	}

	res, err := e.run(s.owner, "invite.create", auth.InviteCreateInput{Email: testutil.KeycloakDora.Email, Role: command.RoleAdmin, AllLines: true})
	if err != nil {
		t.Fatal(err)
	}
	inv, _ := res.Output.(auth.Invite)
	mails := e.mail.to(testutil.KeycloakDora.Email)
	if len(mails) != 1 {
		t.Fatalf("emails to Dora: %v", mails)
	}
	body := mails[0].Body
	if !strings.Contains(body, "sign in with Keycloak") || !strings.Contains(body, "https://"+s.host+auth.AcceptInvitePath+"#token=") {
		t.Errorf("the invite in oidc mode to an account: %q", body)
	}

	back, _ := e.signedIn(t, &s, &testutil.KeycloakDora)
	if back.User.ID != me.User.ID || back.Role != command.RoleAdmin || !back.Access.AllLines {
		t.Errorf("joined with the invite as %+v", back)
	}
	var accepted *uuid.UUID
	err = e.store.WithTenant(t.Context(), s.out.Workspace.ID, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), "SELECT accepted_by FROM invites WHERE id = $1", inv.ID).Scan(&accepted)
	})
	if err != nil || accepted == nil || *accepted != me.User.ID {
		t.Errorf("the invite's accepted_by %v, %v", accepted, err)
	}
}

// Tenancy (R-4.5.34): a block is the workspace's own. A person blocked in A still signs in to, and
// joins, B with the same provider.
func TestBlockedInOneWorkspaceJoinsAnother(t *testing.T) {
	t.Parallel()
	e := newFlowEnv(t)
	a := e.newSite(t, oidc.ModeOIDC, testutil.KeycloakRealm)
	b := e.newSite(t, oidc.ModeOIDC, testutil.KeycloakRealm)
	me, _ := e.signedIn(t, &a, &testutil.KeycloakAlice)
	e.remove(t, &a, me.User.ID)
	if got := e.refusal(t, &a, &testutil.KeycloakAlice); got != oidc.ReasonBlocked {
		t.Fatalf("in A: %s", got)
	}
	// Her identity at the provider is known (A linked it), so B lets her join as a newcomer.
	inB, _ := e.signedIn(t, &b, &testutil.KeycloakAlice)
	if inB.User.ID != me.User.ID || inB.Workspace.ID != b.out.Workspace.ID {
		t.Errorf("in B: %+v", inB)
	}
	if got := e.refusal(t, &a, &testutil.KeycloakAlice); got != oidc.ReasonBlocked {
		t.Errorf("joining B lifted A's block: %s", got)
	}
}

// R-4.5.34: the person checked for a block is the identity's user, else the user with the email. A
// member from the password era, never linked at the provider and removed after the switch, is refused
// as blocked on their first sign-in with it, and does not join. Let back in, they are a user found by
// email, who joins only through an invite's one-time link (docs/assumptions/auth.md#a31, R-4.5.27):
// oidc_invite_link_needed (oidc_not_allowed before
// docs/decisions/2026-12-22-an-existing-user-of-another-workspace-is-linked-by-a-provide.md).
func TestBlockedByEmailWithoutALinkedIdentity(t *testing.T) {
	t.Parallel()
	e := newFlowEnv(t)
	s := e.newSite(t, oidc.ModeOIDC, testutil.KeycloakRealm)
	ws := s.out.Workspace.ID
	user := e.addMemberWithEmail(t, ws, testutil.KeycloakAlice.Email, command.RoleMember)
	e.remove(t, &s, user)

	if got := e.refusal(t, &s, &testutil.KeycloakAlice); got != oidc.ReasonBlocked {
		t.Fatalf("a removed member never linked, signing in: %s, want %s", got, oidc.ReasonBlocked)
	}
	if joins := e.arguments(t, ws, "membership.join"); len(joins) != 0 {
		t.Errorf("a blocked person joined: %v", joins)
	}

	if _, err := e.run(s.owner, "membership.unblock", workspace.UnblockInput{UserID: user}); err != nil {
		t.Fatal(err)
	}
	if got := e.refusal(t, &s, &testutil.KeycloakAlice); got != oidc.ReasonInviteLinkNeeded {
		t.Errorf("let back in without an invite: %s, want %s", got, oidc.ReasonInviteLinkNeeded)
	}
	if got := e.signIns(t); got[oidc.ReasonBlocked] != 1 || got[oidc.ReasonInviteLinkNeeded] != 1 {
		t.Errorf("crm_oidc_signin_total %v", got)
	}
}
