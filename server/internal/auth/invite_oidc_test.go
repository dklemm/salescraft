package auth_test

import (
	"strings"
	"testing"

	"github.com/chaordic-io/crm/server/internal/auth"
	"github.com/chaordic-io/crm/server/internal/command"
)

// blocks is how many people are blocked in the workspace.
func (e *env) blocks(t *testing.T, w *ws) int {
	t.Helper()
	return e.count(t, "SELECT count(*) FROM blocked_members WHERE workspace_id = $1", w.Workspace.ID)
}

// R-4.5.35, R-4.5.27: in a workspace that signs in with its provider, the invite email names the
// provider, in the invitee's locale. To an email with no account it carries the workspace's address
// and no token (there is nothing to accept: the invitee joins on their sign-in); to one with an
// account, whether or not it has a password, the one-time accept link, the only way that account joins
// with the provider (changed from "no token" by
// docs/decisions/2026-12-22-an-existing-user-of-another-workspace-is-linked-by-a-provide.md).
func TestInviteEmailInOIDCMode(t *testing.T) {
	e := newEnv(t)
	a, b := e.newWorkspace(t), e.newWorkspace(t)
	su := e.db.Superuser(t)
	if _, err := su.Exec(t.Context(), `INSERT INTO oidc_providers (workspace_id, display_name, issuer, client_id) VALUES ($1, 'Acme SSO', 'https://idp.example', 'crm')`, b.Workspace.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := su.Exec(t.Context(), "UPDATE workspaces SET sign_in_mode = 'oidc', default_locale = 'de-CH' WHERE id = $1", b.Workspace.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := su.Exec(t.Context(), "UPDATE users SET locale = 'fr' WHERE id = $1", a.Owner.ID); err != nil {
		t.Fatal(err)
	}
	fresh, noPassword := newEmail(), newEmail()
	if _, err := su.Exec(t.Context(), "INSERT INTO users (id, email, locale) VALUES (uuidv7(), $1, 'it')", noPassword); err != nil {
		t.Fatal(err)
	}
	for _, email := range []string{fresh, a.Owner.Email, noPassword} {
		if _, err := e.invite(t, e.ownerActor(t, b), auth.InviteCreateInput{Email: email, Role: command.RoleMember, AllLines: true}); err != nil {
			t.Fatal(err)
		}
	}
	origin := "https://" + b.host() + "\n"
	if mails := e.sent.to(fresh); len(mails) != 1 || !strings.Contains(mails[0].Body, "melden Sie sich hier mit Acme SSO an") ||
		!strings.Contains(mails[0].Body, origin) || strings.Contains(mails[0].Body, "#token=") || strings.Contains(mails[0].Body, auth.AcceptInvitePath) {
		t.Errorf("the invite to an email with no account: %v", mails)
	}
	link := "https://" + b.host() + auth.AcceptInvitePath + "#token="
	for email, want := range map[string]string{a.Owner.Email: "connectez-vous avec Acme SSO", noPassword: "accedi con Acme SSO"} { //nolint:gosec // G101: email texts, no credentials
		mails := e.sent.to(email)
		if len(mails) != 1 {
			t.Fatalf("emails to %s: %d", email, len(mails))
		}
		if body := mails[0].Body; !strings.Contains(body, want) || !strings.Contains(body, link) {
			t.Errorf("the invite to the account %s: %q", email, body)
		}
	}
}

// R-4.5.35: an invite lifts the invitee's block in the workspace, in either mode (a block outlives a
// switch back to passwords), and only there. Its event then names the user too, so their history shows
// the block lifted; an invite that lifted no block names only the invite.
func TestInviteLiftsTheBlock(t *testing.T) {
	e := newEnv(t)
	a, b := e.newWorkspace(t), e.newWorkspace(t)
	su := e.db.Superuser(t)
	blocked := newEmail()
	var user string
	if err := su.QueryRow(t.Context(), "INSERT INTO users (id, email) VALUES (uuidv7(), $1) RETURNING id", blocked).Scan(&user); err != nil {
		t.Fatal(err)
	}
	for _, w := range []*ws{a, b} {
		if _, err := su.Exec(t.Context(), "INSERT INTO blocked_members (workspace_id, user_id, blocked_at) VALUES ($1, $2, now())", w.Workspace.ID, user); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.invite(t, e.ownerActor(t, a), auth.InviteCreateInput{Email: strings.ToUpper(blocked), Role: command.RoleMember, AllLines: true}); err != nil {
		t.Fatal(err)
	}
	if n := e.blocks(t, a); n != 0 {
		t.Errorf("still blocked in A: %d", n)
	}
	if n := e.blocks(t, b); n != 1 {
		t.Errorf("the invite to A lifted B's block: %d", n)
	}
	events := e.events(t, a.Workspace.ID)
	if last := events[len(events)-1]; last.Command != "invite.create" || !strings.Contains(string(last.Entities), `"user"`) ||
		!strings.Contains(string(last.Entities), user) {
		t.Errorf("the invite that lifted the block: %s %s", last.Command, last.Entities)
	}
	if _, err := e.invite(t, e.ownerActor(t, a), auth.InviteCreateInput{Email: newEmail(), Role: command.RoleMember, AllLines: true}); err != nil {
		t.Fatal(err)
	}
	events = e.events(t, a.Workspace.ID)
	if last := events[len(events)-1]; last.Command != "invite.create" || strings.Contains(string(last.Entities), `"user"`) {
		t.Errorf("an invite that lifted no block: %s %s", last.Command, last.Entities)
	}
}

// R-4.5.32, R-4.5.35 (assumed 2026-12-22, not confirmed; docs/assumptions/auth.md#a32): an invite sent
// in oidc mode carried no link, so after a switch back to passwords it stays open but has nothing to
// accept it with; revoked and sent again, the new invite carries an accept link.
func TestOIDCInviteHasNoLinkAfterASwitchBack(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace(t)
	su := e.db.Superuser(t)
	if _, err := su.Exec(t.Context(), `INSERT INTO oidc_providers (workspace_id, display_name, issuer, client_id) VALUES ($1, 'Acme SSO', 'https://idp.example', 'crm')`, w.Workspace.ID); err != nil {
		t.Fatal(err)
	}
	setMode := func(mode string) {
		t.Helper()
		if _, err := su.Exec(t.Context(), "UPDATE workspaces SET sign_in_mode = $2 WHERE id = $1", w.Workspace.ID, mode); err != nil {
			t.Fatal(err)
		}
	}
	setMode(auth.ModeOIDC)
	email := newEmail()
	owner := e.ownerActor(t, w)
	inv, err := e.invite(t, owner, auth.InviteCreateInput{Email: email, Role: command.RoleMember, AllLines: true})
	if err != nil {
		t.Fatal(err)
	}
	setMode(auth.ModePassword)

	if n := e.count(t, "SELECT count(*) FROM invites WHERE id = $1 AND accepted_at IS NULL AND revoked_at IS NULL", inv.ID); n != 1 {
		t.Errorf("the oidc-mode invite after the switch back: %d open", n)
	}
	mails := e.sent.to(email)
	if len(mails) != 1 || strings.Contains(mails[0].Body, "#token=") || strings.Contains(mails[0].Body, auth.AcceptInvitePath) {
		t.Fatalf("the oidc-mode invite: %v", mails)
	}

	if _, err := e.layer.Run(t.Context(), owner, "invite.revoke", auth.InviteRevokeInput{InviteID: inv.ID}, command.Options{}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.invite(t, owner, auth.InviteCreateInput{Email: email, Role: command.RoleMember, AllLines: true}); err != nil {
		t.Fatal(err)
	}
	if mails := e.sent.to(email); len(mails) != 2 || !strings.Contains(mails[1].Body, auth.AcceptInvitePath+"#token=") {
		t.Errorf("the invite sent again in password mode: %v", mails)
	}
}
