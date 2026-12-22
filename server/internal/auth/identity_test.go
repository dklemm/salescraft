package auth_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/auth"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

const issuer = "https://idp.example/realms/acme"

// wantNoSession checks that the user has no session in the workspace and that no session.create of
// theirs is recorded there: a refused person never gets a session (R-4.5.28).
func (e *env) wantNoSession(t *testing.T, ws, user uuid.UUID, what string) {
	t.Helper()
	if n := e.count(t, `SELECT count(*) FROM sessions WHERE workspace_id = $1 AND user_id = $2`, ws, user); n != 0 {
		t.Errorf("%s: %d sessions", what, n)
	}
	if n := e.count(t, `SELECT count(*) FROM events WHERE workspace_id = $1 AND command = 'session.create' AND actor_id = $2`, ws, user); n != 0 {
		t.Errorf("%s: %d session.create events", what, n)
	}
}

// R-4.5.28: a refused person never gets a session. SignInWithProvider refuses a user who is no member
// of the workspace, and a sign-in whose link fails (the identity is someone else's, or the user has
// another one at the issuer) leaves neither a session nor its event: the link and the session are one
// transaction.
func TestSignInWithProviderRefusals(t *testing.T) {
	e := newEnv(t)
	a, b := e.newWorkspace(t), e.newWorkspace(t)
	outsider := b.Owner.ID
	if _, err := e.svc.SignInWithProvider(t.Context(), a.Workspace.ID, outsider, issuer, "sub-outsider", true); !errors.Is(err, command.ErrUnauthenticated) {
		t.Errorf("a user who is no member: %v, want unauthenticated", err)
	}
	if n := e.count(t, `SELECT count(*) FROM user_identities WHERE user_id = $1`, outsider); n != 0 {
		t.Errorf("a user who is no member was linked: %d identities", n)
	}
	e.wantNoSession(t, a.Workspace.ID, outsider, "a user who is no member")

	if err := e.svc.LinkIdentity(t.Context(), e.ownerActor(t, a), issuer, "sub-owner"); err != nil {
		t.Fatal(err)
	}
	email, _ := e.addMember(t, a.Workspace.ID, command.RoleMember, nil)
	bruno, ok := e.userID(t, email)
	if !ok {
		t.Fatal("no user for the member")
	}
	if _, err := e.svc.SignInWithProvider(t.Context(), a.Workspace.ID, bruno, issuer, "sub-owner", true); !errors.Is(err, auth.ErrIdentityTaken) {
		t.Errorf("linking someone else's identity: %v, want identity_taken", err)
	}
	e.wantNoSession(t, a.Workspace.ID, bruno, "linking someone else's identity")

	bActor, err := workspace.ActorFor(t.Context(), e.store, a.Workspace.ID, bruno)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svc.LinkIdentity(t.Context(), bActor, issuer, "sub-bruno"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.SignInWithProvider(t.Context(), a.Workspace.ID, bruno, issuer, "sub-bruno-2", true); !errors.Is(err, auth.ErrAlreadyLinked) {
		t.Errorf("a second identity at the issuer: %v, want identity_already_linked", err)
	}
	e.wantNoSession(t, a.Workspace.ID, bruno, "a second identity at the issuer")
	if n := e.count(t, `SELECT count(*) FROM user_identities WHERE subject = 'sub-bruno-2'`); n != 0 {
		t.Errorf("the second identity was stored")
	}
}

// R-4.5.27: an identity that is the user's already changes nothing, however it is linked again: two
// tabs that finish a first sign-in together both sign in, and one identity is stored.
func TestLinkingOnesOwnIdentityAgain(t *testing.T) {
	e := newEnv(t)
	a := e.newWorkspace(t)
	owner := e.ownerActor(t, a)
	for range 2 {
		if err := e.svc.LinkIdentity(t.Context(), owner, issuer, "sub-owner"); err != nil {
			t.Fatalf("user_identity.link: %v", err)
		}
		if _, err := e.svc.SignInWithProvider(t.Context(), a.Workspace.ID, owner.ID, issuer, "sub-owner", true); err != nil {
			t.Fatalf("session.create with the link: %v", err)
		}
	}
	if n := e.count(t, `SELECT count(*) FROM user_identities WHERE user_id = $1`, owner.ID); n != 1 {
		t.Errorf("%d identities stored, want 1", n)
	}
	if n := e.count(t, `SELECT count(*) FROM sessions WHERE user_id = $1 AND method = 'oidc'`, owner.ID); n != 2 {
		t.Errorf("%d provider sessions, want 2", n)
	}
}
