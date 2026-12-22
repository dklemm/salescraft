package auth_test

import (
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/auth"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/testutil"
)

// R-4.5.32: every command that signs in or sets a password with one checks the workspace's mode again
// in its own transaction, so a switch to oidc between the service's first check and the command still
// refuses it (password_signin_disabled) and writes nothing; a session made with the provider is still
// made.
func TestPasswordCommandsCheckTheModeInTheirTransaction(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace(t)
	owner := e.ownerActor(t, w)
	inv, err := e.invite(t, owner, auth.InviteCreateInput{Email: newEmail(), Role: command.RoleMember, AllLines: true})
	if err != nil {
		t.Fatal(err)
	}
	e.svc.RequestReset(t.Context(), w.Workspace.ID, w.Owner.Email, "192.0.2.50")
	e.svc.Wait()
	var tokenID uuid.UUID
	if err = e.db.Superuser(t).QueryRow(t.Context(), "SELECT id FROM password_tokens WHERE user_id = $1 AND purpose = 'reset'", w.Owner.ID).Scan(&tokenID); err != nil {
		t.Fatal(err)
	}
	if _, err = e.db.Superuser(t).Exec(t.Context(), "UPDATE workspaces SET sign_in_mode = 'oidc' WHERE id = $1", w.Workspace.ID); err != nil {
		t.Fatal(err)
	}
	events := len(e.events(t, w.Workspace.ID))
	sessions := e.count(t, "SELECT count(*) FROM sessions")
	tokens := e.count(t, "SELECT count(*) FROM password_tokens")

	newID := uuid.Must(uuid.NewV7())
	invitee := &command.Actor{Kind: command.ActorUser, ID: newID, Workspace: w.Workspace.ID, Role: command.RoleMember, Lines: command.AllLines()}
	for name, run := range map[string]func() error{
		"session.create":         func() error { return e.svc.RunPasswordSessionCreate(t.Context(), owner) },
		"password_reset.request": func() error { return e.svc.RunResetRequest(t.Context(), owner) },
		"password.set":           func() error { return e.svc.RunPasswordSet(t.Context(), owner, tokenID, "$argon2id$not-used") },
		"invite.accept": func() error {
			return e.svc.RunInviteAcceptAsNewUser(t.Context(), invitee, inv.ID, newID, "$argon2id$not-used")
		},
	} {
		if err := run(); !errors.Is(err, auth.ErrPasswordSignInDisabled) {
			t.Errorf("%s in oidc mode: %v", name, err)
		}
	}
	if n := len(e.events(t, w.Workspace.ID)); n != events {
		t.Errorf("the refused commands wrote %d events", n-events)
	}
	if s, p := e.count(t, "SELECT count(*) FROM sessions"), e.count(t, "SELECT count(*) FROM password_tokens"); s != sessions || p != tokens {
		t.Errorf("sessions %d → %d, password links %d → %d", sessions, s, tokens, p)
	}
	if _, err := e.svc.SignInWithProvider(t.Context(), w.Workspace.ID, w.Owner.ID, "https://idp.example", "olive", true); err != nil {
		t.Errorf("a provider's session in oidc mode: %v", err)
	}
}

// R-4.5.32: a password command whose service read password mode while a switch to oidc held the
// workspace waits for the switch (its share lock conflicts with the switch's), then is refused: the
// sign-in answers password_signin_disabled and makes no session, and the reset request sends nothing
// and logs no error (a switch meanwhile is an expected outcome, E9).
func TestPasswordCommandsWaitForASwitch(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace(t)
	ws := w.Workspace.ID
	super := e.db.Superuser(t)
	ctx := t.Context()
	sessions := e.count(t, "SELECT count(*) FROM sessions WHERE workspace_id = $1", ws)
	signedIn := make(chan error, 1)
	err := e.store.WithTenant(ctx, ws, func(q *db.Queries, tx pgx.Tx) error {
		if _, err := q.LockWorkspace(ctx, ws); err != nil {
			return err
		}
		var pid int
		if err := tx.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&pid); err != nil {
			return err
		}
		go func() {
			_, err := e.svc.Login(ctx, ws, w.Owner.Email, w.ownerPassword, "192.0.2.70")
			signedIn <- err
		}()
		e.svc.RequestReset(ctx, ws, w.Owner.Email, "192.0.2.71")
		if err := testutil.WaitBlocked(ctx, super, pid, 2); err != nil {
			return err
		}
		_, err := q.SetWorkspaceSignInMode(ctx, db.SetWorkspaceSignInModeParams{ID: ws, SignInMode: auth.ModeOIDC})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case err = <-signedIn:
		if !errors.Is(err, auth.ErrPasswordSignInDisabled) {
			t.Errorf("the sign-in that waited for the switch: %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the sign-in did not finish")
	}
	e.svc.Wait()
	if n := e.count(t, "SELECT count(*) FROM sessions WHERE workspace_id = $1", ws); n != sessions {
		t.Errorf("%d sessions made after the switch", n-sessions)
	}
	if n := e.count(t, "SELECT count(*) FROM password_tokens WHERE user_id = $1 AND purpose = 'reset'", w.Owner.ID); n != 0 {
		t.Errorf("%d reset links issued after the switch", n)
	}
	if sent := e.sent.to(w.Owner.Email); len(sent) != 0 {
		t.Errorf("%d reset emails sent after the switch", len(sent))
	}
	for _, r := range e.logs.Records() {
		if r.Level >= slog.LevelWarn {
			t.Errorf("logged %s %q", r.Level, r.Message)
		}
	}
}

// R-4.5.32 (the decision of 2026-12-22 on password commands re-checking the sign-in mode): in oidc
// mode a sign-in, an invite acceptance by an existing account and a password set are refused before
// anything is hashed, so with every hashing slot taken they still answer password_signin_disabled,
// never the busy server's answer.
func TestOIDCModeRefusesBeforeHashing(t *testing.T) {
	e := newEnv(t, withHashLimit(1, 20*time.Millisecond))
	w := e.newWorkspace(t)
	other := e.newWorkspace(t)
	if _, err := e.invite(t, e.ownerActor(t, w), auth.InviteCreateInput{Email: other.Owner.Email, Role: command.RoleMember, AllLines: true}); err != nil {
		t.Fatal(err)
	}
	inviteToken := tokenOf(t, linkIn(t, e.sent.to(other.Owner.Email)[0].Body, "https://"))
	e.svc.RequestReset(t.Context(), w.Workspace.ID, w.Owner.Email, "192.0.2.72")
	e.svc.Wait()
	msgs := e.sent.to(w.Owner.Email)
	resetToken := tokenOf(t, linkIn(t, msgs[len(msgs)-1].Body, "https://"))
	if _, err := e.db.Superuser(t).Exec(t.Context(), "UPDATE workspaces SET sign_in_mode = 'oidc' WHERE id = $1", w.Workspace.ID); err != nil {
		t.Fatal(err)
	}

	release := e.svc.HoldHashSlots()
	defer release()
	for name, run := range map[string]func() error{
		"sign-in": func() error {
			_, err := e.svc.Login(t.Context(), w.Workspace.ID, w.Owner.Email, w.ownerPassword, "192.0.2.73")
			return err
		},
		"an existing account accepting an invite": func() error {
			_, err := e.svc.AcceptInvite(t.Context(), w.Workspace.ID, inviteToken, other.ownerPassword, "", "192.0.2.74")
			return err
		},
		"a password set": func() error {
			_, err := e.svc.SetPassword(t.Context(), w.Workspace.ID, resetToken, password())
			return err
		},
	} {
		if err := run(); !errors.Is(err, auth.ErrPasswordSignInDisabled) {
			t.Errorf("%s with every hashing slot taken: %v, want password_signin_disabled", name, err)
		}
	}
}

// R-4.5.27 with R-4.5.32's lock: invite.accept's provider form checks the mode again first in its
// transaction, the workspace share-locked. In password mode it is password_mode; one that started in
// oidc mode waits for a switch to passwords and is then refused too. Neither makes a user, a
// membership, an identity or a session, and the invite stays open.
func TestProviderAcceptChecksTheModeInItsTransaction(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace(t)
	ws := w.Workspace.ID
	inv, invErr := e.invite(t, e.ownerActor(t, w), auth.InviteCreateInput{Email: newEmail(), Role: command.RoleMember, AllLines: true})
	if invErr != nil {
		t.Fatal(invErr)
	}
	super := e.db.Superuser(t)
	ctx := t.Context()
	accept := func() (uuid.UUID, error) {
		id := uuid.Must(uuid.NewV7())
		actor := &command.Actor{Kind: command.ActorUser, ID: id, Workspace: ws, Role: command.RoleMember, Lines: command.AllLines()}
		return id, e.svc.RunInviteAcceptWithProvider(ctx, actor, inv.ID, id, "https://idp.example.com", "subject-"+id.String())
	}
	madeNothing := func(name string, user uuid.UUID) {
		t.Helper()
		for what, query := range map[string]string{
			"user":       "SELECT count(*) FROM users WHERE id = $1",
			"membership": "SELECT count(*) FROM memberships WHERE user_id = $1",
			"identity":   "SELECT count(*) FROM user_identities WHERE user_id = $1",
			"session":    "SELECT count(*) FROM sessions WHERE user_id = $1",
		} {
			if n := e.count(t, query, user); n != 0 {
				t.Errorf("%s: made a %s", name, what)
			}
		}
		if n := e.count(t, "SELECT count(*) FROM invites WHERE id = $1 AND accepted_at IS NULL", inv.ID); n != 1 {
			t.Errorf("%s: the invite is no longer open", name)
		}
	}

	user, acceptErr := accept()
	if !errors.Is(acceptErr, auth.ErrPasswordMode) {
		t.Errorf("in password mode: %v, want password_mode", acceptErr)
	}
	madeNothing("in password mode", user)

	if _, execErr := super.Exec(ctx, "UPDATE workspaces SET sign_in_mode = 'oidc' WHERE id = $1", ws); execErr != nil {
		t.Fatal(execErr)
	}
	type result struct {
		user uuid.UUID
		err  error
	}
	accepted := make(chan result, 1)
	lockErr := e.store.WithTenant(ctx, ws, func(q *db.Queries, tx pgx.Tx) error {
		if _, err := q.LockWorkspace(ctx, ws); err != nil {
			return err
		}
		var pid int
		if err := tx.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&pid); err != nil {
			return err
		}
		go func() {
			u, uErr := accept()
			accepted <- result{u, uErr}
		}()
		if err := testutil.WaitBlocked(ctx, super, pid, 1); err != nil {
			return err
		}
		_, err := q.SetWorkspaceSignInMode(ctx, db.SetWorkspaceSignInModeParams{ID: ws, SignInMode: auth.ModePassword})
		return err
	})
	if lockErr != nil {
		t.Fatal(lockErr)
	}
	select {
	case r := <-accepted:
		if !errors.Is(r.err, auth.ErrPasswordMode) {
			t.Errorf("the acceptance that waited for the switch: %v, want password_mode", r.err)
		}
		madeNothing("after the switch", r.user)
	case <-time.After(30 * time.Second):
		t.Fatal("the acceptance did not finish")
	}
	for _, r := range e.logs.Records() {
		if r.Level >= slog.LevelWarn {
			t.Errorf("logged %s %q", r.Level, r.Message)
		}
	}
}
