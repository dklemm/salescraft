package oidc_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/auth"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/oidc"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/testutil"
)

const setModeCommand = "workspace.set_sign_in_mode"

// switchMode runs workspace.set_sign_in_mode as the actor, at the expected version when one is given.
func (e *flowEnv) switchMode(actor *command.Actor, mode string, version ...int64) (oidc.SignInModeOutput, error) {
	res, err := e.run(actor, setModeCommand, oidc.SetSignInModeInput{Mode: mode}, version...)
	if err != nil {
		return oidc.SignInModeOutput{}, err
	}
	out, _ := res.Output.(oidc.SignInModeOutput)
	return out, nil
}

// mustSwitch is switchMode, failing the test when it is refused.
func (e *flowEnv) mustSwitch(t *testing.T, actor *command.Actor, mode string) oidc.SignInModeOutput {
	t.Helper()
	out, err := e.switchMode(actor, mode)
	if err != nil {
		t.Fatalf("switch to %s: %v", mode, err)
	}
	return out
}

// linkedOwner signs the site's owner in with a password and links them to Alice at the site's realm
// (purpose link, through Keycloak), as Settings → Sign-in's check does: the browser holds the owner's
// password session.
func (e *flowEnv) linkedOwner(t *testing.T, s *site) *browser {
	t.Helper()
	b := e.passwordSession(t, s, s.owner.ID)
	if loc := e.signIn(t, s, oidc.PurposeLink, &testutil.KeycloakAlice, b); loc != oidc.LinkPagePath+"?linked=1" {
		t.Fatalf("link the owner: %s", loc)
	}
	return b
}

// workspaceVersion is the workspace's version.
func (e *flowEnv) workspaceVersion(t *testing.T, ws uuid.UUID) int64 {
	t.Helper()
	var w db.Workspace
	err := e.store.WithTenant(t.Context(), ws, func(q *db.Queries, _ pgx.Tx) error {
		var err error
		w, err = q.GetWorkspace(t.Context(), ws)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return w.Version
}

// R-4.5.31: only owners switch the mode (admins, members and agents 403 forbidden); to oidc needs a
// provider (409 oidc_not_configured) and the owner's identity at its issuer (409 owner_not_linked: one
// at another issuer does not count); If-Match on the workspace; the event records the mode; back to
// password is always allowed, by an owner who never linked too; switching to the mode the workspace has
// changes nothing.
func TestSwitchModeOwnersOnly(t *testing.T) {
	t.Parallel()
	e := newFlowEnv(t)
	_, bare := e.newWorkspace(t)
	if _, err := e.switchMode(bare, oidc.ModeOIDC); !errors.Is(err, oidc.ErrModeNeedsProvider) {
		t.Errorf("no provider: %v", err)
	}

	s := e.newSite(t, oidc.ModePassword, testutil.KeycloakRealm)
	ws := s.out.Workspace.ID
	admin := e.addMember(t, ws, command.RoleAdmin)
	member := e.addMember(t, ws, command.RoleMember)
	for name, actor := range map[string]*command.Actor{"admin": admin, "member": member, "agent": asAgent(admin), "owner's agent": asAgent(s.owner)} {
		for _, mode := range []string{oidc.ModeOIDC, oidc.ModePassword} {
			if _, err := e.switchMode(actor, mode); !errors.Is(err, command.ErrForbidden) {
				t.Errorf("%s to %s: %v, want forbidden", name, mode, err)
			}
		}
	}
	if _, err := e.switchMode(s.owner, oidc.ModeOIDC); !errors.Is(err, oidc.ErrOwnerNotLinked) {
		t.Errorf("an owner never linked: %v", err)
	}
	err := e.store.WithGlobal(t.Context(), func(q *db.Queries, _ pgx.Tx) error {
		_, err := q.InsertUserIdentity(t.Context(), db.InsertUserIdentityParams{Issuer: e.kc.Issuer(testutil.KeycloakOtherRealm), Subject: "elsewhere", UserID: s.owner.ID, Now: e.clock.Now()})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.switchMode(s.owner, oidc.ModeOIDC); !errors.Is(err, oidc.ErrOwnerNotLinked) {
		t.Errorf("an owner linked at another issuer only: %v", err)
	}
	if got := e.arguments(t, ws, setModeCommand); len(got) != 0 {
		t.Errorf("refused switches wrote events: %v", got)
	}

	e.linkedOwner(t, &s)
	before := e.workspaceVersion(t, ws)
	if _, err = e.switchMode(s.owner, oidc.ModeOIDC, before-1); !errors.Is(err, command.ErrConflict) {
		t.Errorf("a stale If-Match: %v", err)
	}
	out, err := e.switchMode(s.owner, oidc.ModeOIDC, before)
	if err != nil || out.Mode != oidc.ModeOIDC || out.Version != before+1 {
		t.Fatalf("switch to oidc: %+v %v", out, err)
	}
	if m, err := e.auth.Methods(t.Context(), ws); err != nil || m.Mode != oidc.ModeOIDC {
		t.Errorf("methods after the switch: %+v %v", m, err)
	}
	kept := e.keptPasswordSession(t, &s, member.ID)
	if again := e.mustSwitch(t, s.owner, oidc.ModeOIDC); again.Version != out.Version || again.EndedSessions != 0 {
		t.Errorf("switching to the mode it has: %+v", again)
	}
	if status, _ := e.me(t, &s, kept); status != http.StatusOK {
		t.Errorf("a member's password session after switching to the mode it has: %d", status)
	}

	// Back to passwords: always allowed, here by an owner with no identity at the provider.
	coOwner := e.addMember(t, ws, command.RoleOwner)
	if back := e.mustSwitch(t, coOwner, oidc.ModePassword); back.Mode != oidc.ModePassword || back.Version != out.Version+1 {
		t.Errorf("switch back: %+v", back)
	}
	events := e.arguments(t, ws, setModeCommand)
	want := []map[string]any{
		{"mode": "oidc", "actorKind": "user"}, {"mode": "oidc", "actorKind": "user"}, {"mode": "password", "actorKind": "user"},
	}
	if len(events) != len(want) {
		t.Fatalf("events %v, want %v", events, want)
	}
	for i := range want {
		if !sameMap(events[i], want[i]) {
			t.Errorf("event %d: %v, want %v", i, events[i], want[i])
		}
	}
}

// R-4.5.31, R-4.5.5: the switch to oidc ends, in its transaction, every password session of the
// workspace but the owner's who switched; the others are 401 from then on. A session of the same
// person in another workspace goes on, and switching back brings none of the ended ones back.
func TestSwitchToOIDCEndsOtherPasswordSessions(t *testing.T) {
	t.Parallel()
	e := newFlowEnv(t)
	s := e.newSite(t, oidc.ModePassword, testutil.KeycloakRealm)
	ws := s.out.Workspace.ID
	owner := e.linkedOwner(t, &s)
	admin := e.addMemberWithEmail(t, ws, newEmail(), command.RoleAdmin)
	adminHere := e.passwordSession(t, &s, admin)
	memberHere := e.passwordSession(t, &s, e.addMemberWithEmail(t, ws, newEmail(), command.RoleMember))

	elsewhere := e.newSite(t, oidc.ModePassword, testutil.KeycloakOtherRealm)
	e.exec(t, elsewhere.out.Workspace.ID, "INSERT INTO memberships (workspace_id, id, user_id, role, all_lines) VALUES ($1, $2, $3, 'admin', true)",
		elsewhere.out.Workspace.ID, uuid.Must(uuid.NewV7()), admin)
	adminElsewhere := e.passwordSession(t, &elsewhere, admin)

	out := e.mustSwitch(t, s.owner, oidc.ModeOIDC)
	if out.EndedSessions != 2 {
		t.Errorf("ended %d sessions, want the admin's and the member's", out.EndedSessions)
	}
	if status, me := e.me(t, &s, owner); status != http.StatusOK || me.User.ID != s.owner.ID {
		t.Errorf("the owner who switched: %d", status)
	}
	for name, b := range map[string]*browser{"admin": adminHere, "member": memberHere} {
		if status, _ := e.me(t, &s, b); status != http.StatusUnauthorized {
			t.Errorf("the %s's password session after the switch: %d", name, status)
		}
	}
	if status, _ := e.me(t, &elsewhere, adminElsewhere); status != http.StatusOK {
		t.Errorf("the admin's session in another workspace: %d", status)
	}
	e.mustSwitch(t, s.owner, oidc.ModePassword)
	if status, _ := e.me(t, &s, adminHere); status != http.StatusUnauthorized {
		t.Errorf("an ended session after switching back: %d", status)
	}
}

// R-4.5.31, R-4.5.29: a session made with the provider is no password session. A switch back to
// password lets it go on, and a switch to oidc again ends only the password sessions made meanwhile,
// the same person's too.
func TestProviderSessionsGoOnThroughSwitches(t *testing.T) {
	t.Parallel()
	e := newFlowEnv(t)
	s := e.newSite(t, oidc.ModePassword, testutil.KeycloakRealm)
	ws := s.out.Workspace.ID
	e.linkedOwner(t, &s)
	if _, err := e.run(s.owner, "invite.create", auth.InviteCreateInput{Email: testutil.KeycloakBruno.Email, Role: command.RoleAdmin, AllLines: true}); err != nil {
		t.Fatal(err)
	}
	e.mustSwitch(t, s.owner, oidc.ModeOIDC)
	admin, provider := e.signedIn(t, &s, &testutil.KeycloakBruno)

	e.mustSwitch(t, s.owner, oidc.ModePassword)
	if status, _ := e.me(t, &s, provider); status != http.StatusOK {
		t.Errorf("the admin's provider session after switching to password: %d", status)
	}
	adminPassword := e.passwordSession(t, &s, admin.User.ID)
	memberPassword := e.passwordSession(t, &s, e.addMember(t, ws, command.RoleMember).ID)
	if out := e.mustSwitch(t, s.owner, oidc.ModeOIDC); out.EndedSessions != 2 {
		t.Errorf("switching to oidc again ended %d sessions, want the two password sessions", out.EndedSessions)
	}
	if status, me := e.me(t, &s, provider); status != http.StatusOK || me.User.ID != admin.User.ID {
		t.Errorf("the admin's provider session after switching to oidc again: %d", status)
	}
	for name, b := range map[string]*browser{"admin": adminPassword, "member": memberPassword} {
		if status, _ := e.me(t, &s, b); status != http.StatusUnauthorized {
			t.Errorf("the %s's password session after switching to oidc again: %d", name, status)
		}
	}
}

// R-4.5.32, R-4.5.31: a password sign-in holds the workspace's sign-in mode share-locked from reading
// it to committing its session, so a switch to oidc meanwhile waits for it and then ends that session
// too: no password session outlives the switch.
func TestSwitchWaitsForAPasswordSignIn(t *testing.T) {
	t.Parallel()
	e := newFlowEnv(t)
	s := e.newSite(t, oidc.ModePassword, testutil.KeycloakRealm)
	ws := s.out.Workspace.ID
	e.linkedOwner(t, &s)
	member := e.addMember(t, ws, command.RoleMember)
	ctx := t.Context()
	session := uuid.Must(uuid.NewV7())
	type switched struct {
		out oidc.SignInModeOutput
		err error
	}
	done := make(chan switched, 1)
	err := e.store.WithTenant(ctx, ws, func(q *db.Queries, tx pgx.Tx) error {
		mode, err := q.ShareWorkspaceSignInMode(ctx, ws)
		if err != nil || mode != oidc.ModePassword {
			return fmt.Errorf("the sign-in read mode %q: %w", mode, err)
		}
		var pid int
		if err := tx.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&pid); err != nil {
			return err
		}
		go func() {
			res, rerr := e.layer.Run(ctx, s.owner, setModeCommand, oidc.SetSignInModeInput{Mode: oidc.ModeOIDC}, command.Options{})
			out, _ := res.Output.(oidc.SignInModeOutput)
			done <- switched{out, rerr}
		}()
		if err := testutil.WaitBlocked(ctx, e.pool, pid, 1); err != nil {
			return fmt.Errorf("the switch did not wait for the sign-in: %w", err)
		}
		now := e.clock.Now()
		return q.InsertSession(ctx, db.InsertSessionParams{
			ID: session, TokenHash: bytes.Repeat([]byte{7}, 32), UserID: member.ID, WorkspaceID: ws,
			Now: now, ExpiresAt: now.Add(time.Hour), Method: auth.MethodPassword,
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case r := <-done:
		if r.err != nil || r.out.Mode != oidc.ModeOIDC || r.out.EndedSessions != 1 {
			t.Errorf("the switch that waited: %+v %v, want the sign-in's session ended", r.out, r.err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the switch did not finish")
	}
	if n := e.count(t, ws, "SELECT count(*) FROM sessions WHERE id = $1", session); n != 0 {
		t.Error("the sign-in's password session outlived the switch")
	}
}

// post sends the JSON body to the path on the site's host, as the browser.
func (e *flowEnv) post(t *testing.T, s *site, path string, body any, b *browser) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(string(raw)))
	req.Header.Set("Content-Type", "application/json")
	return e.serve(s.host, req, b)
}

// withPassword gives the user a new password and answers it and their email.
func (e *flowEnv) withPassword(t *testing.T, user uuid.UUID) (email, pw string) {
	t.Helper()
	pw = "pw-" + uuid.NewString()
	hash, err := auth.HashPassword(pw)
	if err != nil {
		t.Fatal(err)
	}
	err = e.store.WithGlobal(t.Context(), func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), "UPDATE users SET password_hash = $1 WHERE id = $2 RETURNING email", hash, user).Scan(&email)
	})
	if err != nil {
		t.Fatal(err)
	}
	return email, pw
}

// requestReset asks for a reset link for the email on the site's host: always 202.
func (e *flowEnv) requestReset(t *testing.T, s *site, email string) {
	t.Helper()
	if rec := e.post(t, s, "/v1/auth/password-reset/request", map[string]string{"email": email}, newBrowser()); rec.Code != http.StatusAccepted {
		t.Fatalf("reset request: %d %s", rec.Code, rec.Body)
	}
	e.auth.Wait()
}

// tokenSent is the token of the link in the last email sent to the address, whose link starts with
// prefix.
func (e *flowEnv) tokenSent(t *testing.T, addr, prefix string) string {
	t.Helper()
	sent := e.mail.to(addr)
	if len(sent) == 0 {
		t.Fatalf("no email to %s", addr)
	}
	for line := range strings.Lines(sent[len(sent)-1].Body) {
		if link, ok := strings.CutPrefix(strings.TrimSpace(line), prefix); ok {
			if _, token, ok := strings.Cut(link, "#token="); ok {
				return token
			}
		}
	}
	t.Fatalf("no %s link in %q", prefix, sent[len(sent)-1].Body)
	return ""
}

// refusedPassword fails unless the answer is 403 password_signin_disabled.
func refusedPassword(t *testing.T, what string, rec *httptest.ResponseRecorder) {
	t.Helper()
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `"code":"password_signin_disabled"`) {
		t.Errorf("%s: %d %s, want 403 password_signin_disabled", what, rec.Code, rec.Body)
	}
}

// R-4.5.32: in oidc mode every password route is refused, 403 password_signin_disabled, a wrong
// password too: signing in, accepting an invite, and setting a password with a reset link issued
// before the switch; a reset request is still 202 but sends nothing. The password stays. Switched back
// to password, each works again, the earlier links too.
func TestPasswordsRefusedInOIDCMode(t *testing.T) {
	t.Parallel()
	e := newFlowEnv(t)
	s := e.newSite(t, oidc.ModePassword, testutil.KeycloakRealm)
	ws := s.out.Workspace.ID
	user := e.addMemberWithEmail(t, ws, newEmail(), command.RoleMember)
	email, pw := e.withPassword(t, user)
	invitee := newEmail()
	if _, err := e.run(s.owner, "invite.create", auth.InviteCreateInput{Email: invitee, Role: command.RoleMember, AllLines: true}); err != nil {
		t.Fatal(err)
	}
	invite := e.tokenSent(t, invitee, "https://"+s.host+auth.AcceptInvitePath)
	e.requestReset(t, &s, email)
	reset := e.tokenSent(t, email, "https://"+s.host+auth.ResetPasswordPath)

	e.linkedOwner(t, &s)
	e.mustSwitch(t, s.owner, oidc.ModeOIDC)
	refusedPassword(t, "sign-in", e.post(t, &s, "/v1/auth/login", map[string]string{"email": email, "password": pw}, newBrowser()))
	refusedPassword(t, "a wrong password", e.post(t, &s, "/v1/auth/login", map[string]string{"email": email, "password": "not-the-password"}, newBrowser()))
	refusedPassword(t, "an invite", e.post(t, &s, "/v1/auth/invites/accept", map[string]string{"token": invite, "password": "a-new-password-1"}, newBrowser()))
	refusedPassword(t, "a reset link", e.post(t, &s, "/v1/auth/password-reset/confirm", map[string]string{"token": reset, "password": "a-new-password-2"}, newBrowser()))
	e.requestReset(t, &s, email)
	if sent := e.mail.to(email); len(sent) != 1 {
		t.Errorf("%d reset emails, want only the one sent before the switch", len(sent))
	}
	if e.count(t, ws, "SELECT count(*) FROM users WHERE id = $1 AND password_hash IS NOT NULL", user) != 1 {
		t.Error("the switch deleted the password")
	}
	for _, cmd := range []string{"invite.accept", "password.set", "password_reset.request"} {
		if n := len(e.arguments(t, ws, cmd)); n != map[string]int{"password_reset.request": 1}[cmd] {
			t.Errorf("%d %s events", n, cmd)
		}
	}

	e.mustSwitch(t, s.owner, oidc.ModePassword)
	if rec := e.post(t, &s, "/v1/auth/login", map[string]string{"email": email, "password": pw}, newBrowser()); rec.Code != http.StatusOK {
		t.Errorf("sign-in after switching back: %d %s", rec.Code, rec.Body)
	}
	if rec := e.post(t, &s, "/v1/auth/invites/accept", map[string]string{"token": invite, "password": "a-new-password-1"}, newBrowser()); rec.Code != http.StatusOK {
		t.Errorf("the invite after switching back: %d %s", rec.Code, rec.Body)
	}
	e.requestReset(t, &s, email)
	if sent := e.mail.to(email); len(sent) != 2 {
		t.Errorf("%d reset emails after switching back, want 2", len(sent))
	}
	if rec := e.post(t, &s, "/v1/auth/password-reset/confirm", map[string]string{"token": reset, "password": "a-new-password-2"}, newBrowser()); rec.Code != http.StatusOK {
		t.Errorf("the earlier reset link after switching back: %d %s", rec.Code, rec.Body)
	}
}

// count runs a count query in the workspace's tenant transaction.
func (e *flowEnv) count(t *testing.T, ws uuid.UUID, query string, args ...any) int {
	t.Helper()
	var n int
	err := e.store.WithTenant(t.Context(), ws, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), query, args...).Scan(&n)
	})
	if err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

// R-4.5.32: passwords are refused per workspace. A person in a workspace in oidc mode and in one in
// password mode resets their password in the second: its link works there (and not on the first's
// host), and they sign in with the new password there but not in the first.
func TestResetLinkOfAnotherWorkspaceStillWorks(t *testing.T) {
	t.Parallel()
	e := newFlowEnv(t)
	provider := e.newSite(t, oidc.ModePassword, testutil.KeycloakRealm)
	passwords := e.newSite(t, oidc.ModePassword, testutil.KeycloakOtherRealm)
	user := e.addMemberWithEmail(t, provider.out.Workspace.ID, newEmail(), command.RoleMember)
	e.exec(t, passwords.out.Workspace.ID, "INSERT INTO memberships (workspace_id, id, user_id, role, all_lines) VALUES ($1, $2, $3, 'member', true)",
		passwords.out.Workspace.ID, uuid.Must(uuid.NewV7()), user)
	email, _ := e.withPassword(t, user)
	e.linkedOwner(t, &provider)
	e.mustSwitch(t, provider.owner, oidc.ModeOIDC)

	e.requestReset(t, &provider, email)
	if sent := e.mail.to(email); len(sent) != 0 {
		t.Fatalf("the workspace in oidc mode sent a reset link: %v", sent)
	}
	e.requestReset(t, &passwords, email)
	token := e.tokenSent(t, email, "https://"+passwords.host+auth.ResetPasswordPath)
	refusedPassword(t, "the link on the oidc workspace's host", e.post(t, &provider, "/v1/auth/password-reset/confirm", map[string]string{"token": token, "password": "a-new-password-3"}, newBrowser()))
	b := newBrowser()
	if rec := e.post(t, &passwords, "/v1/auth/password-reset/confirm", map[string]string{"token": token, "password": "a-new-password-3"}, b); rec.Code != http.StatusOK {
		t.Fatalf("the link in its own workspace: %d %s", rec.Code, rec.Body)
	}
	if status, me := e.me(t, &passwords, b); status != http.StatusOK || me.User.ID != user {
		t.Errorf("signed in after the reset: %d %+v", status, me.User)
	}
	login := map[string]string{"email": email, "password": "a-new-password-3"}
	if rec := e.post(t, &passwords, "/v1/auth/login", login, newBrowser()); rec.Code != http.StatusOK {
		t.Errorf("the new password in its workspace: %d %s", rec.Code, rec.Body)
	}
	refusedPassword(t, "the new password in the oidc workspace", e.post(t, &provider, "/v1/auth/login", login, newBrowser()))
}
