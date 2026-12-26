package oidc_test

import (
	"encoding/json"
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

// startAccept is POST /v1/auth/oidc/start with purpose accept_invite and the token, as the browser.
func (e *flowEnv) startAccept(t *testing.T, s *site, token string, b *browser) *httptest.ResponseRecorder {
	t.Helper()
	return e.post(t, s, "/v1/auth/oidc/start", map[string]string{"purpose": oidc.PurposeAcceptInvite, "inviteToken": token}, b)
}

// accept accepts the invite of the token with the provider as the Keycloak user, and answers where
// the callback sent the browser.
func (e *flowEnv) accept(t *testing.T, s *site, token string, u *testutil.KeycloakUser, b *browser) string {
	t.Helper()
	rec := e.startAccept(t, s, token, b)
	var out struct {
		URL string `json:"url"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil || out.URL == "" {
		t.Fatalf("start accept_invite: %d %s", rec.Code, rec.Body)
	}
	return e.finish(t, s, out.URL, u, b)
}

// finish signs the Keycloak user in at the provider's URL and answers where the callback sent the
// browser.
func (e *flowEnv) finish(t *testing.T, s *site, authURL string, u *testutil.KeycloakUser, b *browser) string {
	t.Helper()
	back := e.kc.Login(t, authURL, u)
	rec := e.callback(t, s, back.RawQuery, b)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("callback: %d %s", rec.Code, rec.Body)
	}
	return rec.Header().Get("Location")
}

// startedAccept starts accept_invite for the token and answers the provider's URL.
func (e *flowEnv) startedAccept(t *testing.T, s *site, token string, b *browser) string {
	t.Helper()
	rec := e.startAccept(t, s, token, b)
	var out struct {
		URL string `json:"url"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("start accept_invite: %d %s", rec.Code, rec.Body)
	}
	return out.URL
}

// inviteLink invites the email to the site as a member of the line (none: all lines) and answers the
// invite and the token of the accept link its email carries.
func (e *flowEnv) inviteLink(t *testing.T, s *site, email string, role command.Role, line uuid.UUID) (inv auth.Invite, token string) {
	t.Helper()
	in := auth.InviteCreateInput{Email: email, Role: role, AllLines: line == uuid.Nil}
	if line != uuid.Nil {
		in.Lines = []uuid.UUID{line}
	}
	res, err := e.run(s.owner, "invite.create", in)
	if err != nil {
		t.Fatal(err)
	}
	inv, ok := res.Output.(auth.Invite)
	if !ok {
		t.Fatalf("invite.create answered %T", res.Output)
	}
	return inv, e.tokenSent(t, email, "https://"+s.host+auth.AcceptInvitePath)
}

// acceptedBy is who accepted the invite, nil while nobody has.
func (e *flowEnv) acceptedBy(t *testing.T, ws, invite uuid.UUID) *uuid.UUID {
	t.Helper()
	var accepted *uuid.UUID
	err := e.store.WithTenant(t.Context(), ws, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), "SELECT accepted_by FROM invites WHERE id = $1", invite).Scan(&accepted)
	})
	if err != nil {
		t.Fatal(err)
	}
	return accepted
}

// R-4.5.10, R-4.5.27, R-4.5.35 (docs/decisions/2026-12-22-an-existing-user-of-another-workspace-is-linked-by-a-provide.md):
// in oidc mode the invite to an email that has an account (here a member of another workspace) carries
// the one-time accept link; the invite to an email with no account carries only the workspace's
// address. A plain sign-in by the account's email is refused (oidc_invite_link_needed, logged at info
// and counted) and makes nothing: no membership, no identity, no event. Accepting with the link joins
// them with exactly the invite's role and access, links their identity, marks the invite accepted and
// signs them in with a provider's session; invite.accept's event records the identity, no email.
func TestOtherWorkspacesUserJoinsThroughTheInviteLink(t *testing.T) {
	t.Parallel()
	e := newFlowEnv(t)
	other, _ := e.newWorkspace(t)
	s := e.newSite(t, oidc.ModeOIDC, testutil.KeycloakRealm)
	ws := s.out.Workspace.ID
	issuer := e.kc.Issuer(s.realm)
	dora := e.addMemberWithEmail(t, other.Workspace.ID, testutil.KeycloakDora.Email, command.RoleMember)
	line := e.newLine(t, s.owner, "Consulting")
	inv, token := e.inviteLink(t, &s, testutil.KeycloakDora.Email, command.RoleMember, line)
	if body := e.mail.to(testutil.KeycloakDora.Email)[0].Body; !strings.Contains(body, "sign in with Keycloak") {
		t.Errorf("the invite to an account in oidc mode: %q", body)
	}
	fresh := newEmail()
	if _, err := e.run(s.owner, "invite.create", auth.InviteCreateInput{Email: fresh, Role: command.RoleMember, AllLines: true}); err != nil {
		t.Fatal(err)
	}
	if mails := e.mail.to(fresh); len(mails) != 1 || strings.Contains(mails[0].Body, "#token=") ||
		strings.Contains(mails[0].Body, auth.AcceptInvitePath) || !strings.Contains(mails[0].Body, "https://"+s.host+"\n") {
		t.Errorf("the invite to an email with no account: %v", mails)
	}

	if got := e.refusal(t, &s, &testutil.KeycloakDora); got != oidc.ReasonInviteLinkNeeded {
		t.Fatalf("a plain sign-in of another workspace's user: %s, want %s", got, oidc.ReasonInviteLinkNeeded)
	}
	e.refused(t, oidc.ReasonInviteLinkNeeded)
	if e.isMember(t, ws, dora) {
		t.Fatal("a plain sign-in joined")
	}
	if _, linked := e.identity(t, dora, issuer); linked {
		t.Fatal("a plain sign-in linked the identity")
	}
	for _, cmd := range []string{"membership.join", "session.create", "invite.accept"} {
		if events := e.arguments(t, ws, cmd); len(events) != 0 {
			t.Errorf("a plain sign-in wrote %s: %v", cmd, events)
		}
	}
	if by := e.acceptedBy(t, ws, inv.ID); by != nil {
		t.Errorf("a plain sign-in accepted the invite: %s", by)
	}

	b := newBrowser()
	if loc := e.accept(t, &s, token, &testutil.KeycloakDora, b); loc != oidc.SignedInPath {
		t.Fatalf("accepted with the link to %s", loc)
	}
	status, me := e.me(t, &s, b)
	if status != http.StatusOK || me.User.ID != dora || me.Role != command.RoleMember || me.Access.AllLines ||
		len(me.Access.BusinessLines) != 1 || me.Access.BusinessLines[0] != line {
		t.Fatalf("joined as %d %+v", status, me)
	}
	if sub, linked := e.identity(t, dora, issuer); !linked || sub == "" {
		t.Error("the identity was not linked")
	}
	if by := e.acceptedBy(t, ws, inv.ID); by == nil || *by != dora {
		t.Errorf("the invite's accepted_by %v", by)
	}
	accepts := e.arguments(t, ws, "invite.accept")
	if len(accepts) != 1 || accepts[0]["method"] != auth.MethodOIDC || accepts[0]["issuer"] != issuer || accepts[0]["subject"] == "" ||
		accepts[0]["userId"] != dora.String() || accepts[0]["newUser"] != false {
		t.Errorf("invite.accept events %v", accepts)
	}
	raw, err := json.Marshal(accepts)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), testutil.KeycloakDora.Email) || strings.Contains(string(raw), "passwordHash") {
		t.Errorf("invite.accept's event holds the email or a hash: %s", raw)
	}
	if n := e.count(t, ws, "SELECT count(*) FROM sessions WHERE user_id = $1 AND method = 'oidc' AND absolute_expires_at IS NOT NULL", dora); n != 1 {
		t.Errorf("provider sessions of the invitee: %d", n)
	}
	if got := e.signIns(t); got[oidc.ReasonInviteLinkNeeded] != 1 || got["joined"] != 1 {
		t.Errorf("crm_oidc_signin_total %v", got)
	}

	// From now on the linked identity signs her in.
	if again, _ := e.signedIn(t, &s, &testutil.KeycloakDora); again.User.ID != dora {
		t.Errorf("signed in again as %s", again.User.ID)
	}
}

// R-4.5.27: the token is the proof, not the provider's email. The invite is for the account's email
// in the CRM, the provider vouches for another one: the identity is linked to the invited user, whose
// email stays, and no user is made for the provider's email. A blank name is filled from the ID
// token, a name already set is kept.
func TestTheInviteLinkLinksWhateverEmailTheProviderSends(t *testing.T) {
	t.Parallel()
	e := newFlowEnv(t)
	other, _ := e.newWorkspace(t)
	s := e.newSite(t, oidc.ModeOIDC, testutil.KeycloakRealm)
	crmEmail, namedEmail := newEmail(), newEmail()
	alice := e.addMemberWithEmail(t, other.Workspace.ID, crmEmail, command.RoleMember)
	bruno := e.addMemberWithEmail(t, other.Workspace.ID, namedEmail, command.RoleMember)
	err := e.store.WithGlobal(t.Context(), func(_ *db.Queries, tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), "UPDATE users SET name = 'Bruno Already Named' WHERE id = $1", bruno)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	_, aliceToken := e.inviteLink(t, &s, crmEmail, command.RoleAdmin, uuid.Nil)
	_, brunoToken := e.inviteLink(t, &s, namedEmail, command.RoleMember, uuid.Nil)

	b := newBrowser()
	if loc := e.accept(t, &s, aliceToken, &testutil.KeycloakAlice, b); loc != oidc.SignedInPath {
		t.Fatalf("accepted to %s", loc)
	}
	_, me := e.me(t, &s, b)
	if me.User.ID != alice || me.User.Email != crmEmail || me.User.Name != "Alice Adams" || me.Role != command.RoleAdmin || !me.Access.AllLines {
		t.Errorf("joined as %+v", me)
	}
	if e.userExists(t, testutil.KeycloakAlice.Email) {
		t.Error("a user was made for the provider's email")
	}
	b = newBrowser()
	if loc := e.accept(t, &s, brunoToken, &testutil.KeycloakBruno, b); loc != oidc.SignedInPath {
		t.Fatalf("accepted to %s", loc)
	}
	if _, me := e.me(t, &s, b); me.User.ID != bruno || me.User.Name != "Bruno Already Named" {
		t.Errorf("Bruno joined as %+v, want %s with his name kept", me.User, bruno)
	}
}

// R-4.5.11, R-4.5.24, R-4.5.27, R-4.5.28: the link works once. A token that is no open invite here is
// refused with its code at the start (unknown 404 invite_not_found, used, revoked or expired 409), and,
// when that happened after the start, at the callback, sent to the sign-in page with the same code.
// Every refusal makes no session, links nothing and joins nobody.
func TestTheInviteLinkWorksOnce(t *testing.T) {
	t.Parallel()
	e := newFlowEnv(t)
	other, _ := e.newWorkspace(t)
	s := e.newSite(t, oidc.ModeOIDC, testutil.KeycloakRealm)
	ws := s.out.Workspace.ID
	issuer := e.kc.Issuer(s.realm)
	startCode := func(name, token string, status int, code string) {
		t.Helper()
		rec := e.startAccept(t, &s, token, newBrowser())
		if rec.Code != status || !strings.Contains(rec.Body.String(), `"code":"`+code+`"`) {
			t.Errorf("start, %s: %d %s, want %d %s", name, rec.Code, rec.Body, status, code)
		}
	}
	refusedAt := func(name, loc, code string, b *browser) {
		t.Helper()
		if got := errorOf(t, loc, oidc.SignInPagePath); got != code {
			t.Errorf("callback, %s: %s, want %s", name, got, code)
		}
		if _, ok := b.cookies["__Host-crm_session"]; ok {
			t.Errorf("callback, %s: a session", name)
		}
	}

	// Used: two flows start with the token; the first accepts, the second is refused at its callback,
	// and a third cannot start.
	dora := e.addMemberWithEmail(t, other.Workspace.ID, testutil.KeycloakDora.Email, command.RoleMember)
	_, token := e.inviteLink(t, &s, testutil.KeycloakDora.Email, command.RoleMember, uuid.Nil)
	first, second := newBrowser(), newBrowser()
	firstURL, secondURL := e.startedAccept(t, &s, token, first), e.startedAccept(t, &s, token, second)
	if loc := e.finish(t, &s, firstURL, &testutil.KeycloakDora, first); loc != oidc.SignedInPath {
		t.Fatalf("the first acceptance went to %s", loc)
	}
	refusedAt("used", e.finish(t, &s, secondURL, &testutil.KeycloakBruno, second), "invite_accepted", second)
	if e.userExists(t, testutil.KeycloakBruno.Email) {
		t.Error("the used link made a user")
	}
	startCode("used", token, http.StatusConflict, "invite_accepted")

	// Revoked and expired after the start, then at the start.
	alice := e.addMemberWithEmail(t, other.Workspace.ID, testutil.KeycloakAlice.Email, command.RoleMember)
	inv, token := e.inviteLink(t, &s, testutil.KeycloakAlice.Email, command.RoleMember, uuid.Nil)
	b := newBrowser()
	authURL := e.startedAccept(t, &s, token, b)
	if _, err := e.run(s.owner, "invite.revoke", auth.InviteRevokeInput{InviteID: inv.ID}); err != nil {
		t.Fatal(err)
	}
	refusedAt("revoked", e.finish(t, &s, authURL, &testutil.KeycloakAlice, b), "invite_revoked", b)
	startCode("revoked", token, http.StatusConflict, "invite_revoked")

	inv, token = e.inviteLink(t, &s, testutil.KeycloakAlice.Email, command.RoleMember, uuid.Nil)
	b = newBrowser()
	authURL = e.startedAccept(t, &s, token, b)
	now := e.clock.Now()
	e.exec(t, ws, "UPDATE invites SET created_at = $2, expires_at = $3 WHERE id = $1", inv.ID, now.Add(-auth.InviteLifetime), now.Add(-time.Second))
	refusedAt("expired", e.finish(t, &s, authURL, &testutil.KeycloakAlice, b), "invite_expired", b)
	startCode("expired", token, http.StatusConflict, "invite_expired")

	startCode("unknown", strings.Repeat("A", 43), http.StatusNotFound, "invite_not_found")
	startCode("malformed", "not-a-token", http.StatusNotFound, "invite_not_found")
	if e.isMember(t, ws, alice) {
		t.Error("a refused link joined")
	}
	if _, linked := e.identity(t, alice, issuer); linked {
		t.Error("a refused link linked the identity")
	}
	if accepts := e.arguments(t, ws, "invite.accept"); len(accepts) != 1 || accepts[0]["userId"] != dora.String() {
		t.Errorf("invite.accept events %v", accepts)
	}
	for _, code := range []string{"invite_accepted", "invite_revoked", "invite_expired"} {
		e.refused(t, code)
	}
}

// R-4.5.27: the identity is linked only to the invited user. One that is someone else's already (Bruno
// joined here as a newcomer, so his identity is his) is identity_taken, and the invite stays open; an
// invitee linked to another identity at the provider is identity_already_linked.
func TestTheInviteLinkDoesNotTakeAnotherUsersIdentity(t *testing.T) {
	t.Parallel()
	e := newFlowEnv(t)
	other, _ := e.newWorkspace(t)
	s := e.newSite(t, oidc.ModeOIDC, testutil.KeycloakRealm)
	ws := s.out.Workspace.ID
	issuer := e.kc.Issuer(s.realm)
	bruno, _ := e.signedIn(t, &s, &testutil.KeycloakBruno)
	alice := e.addMemberWithEmail(t, other.Workspace.ID, newEmail(), command.RoleMember)
	inv, token := e.inviteLink(t, &s, e.emailOf(t, alice), command.RoleMember, uuid.Nil)

	b := newBrowser()
	if got := errorOf(t, e.accept(t, &s, token, &testutil.KeycloakBruno, b), oidc.SignInPagePath); got != oidc.ReasonIdentityTaken {
		t.Errorf("someone else's identity: %s", got)
	}
	if _, ok := b.cookies["__Host-crm_session"]; ok {
		t.Error("a session with someone else's identity")
	}
	if e.isMember(t, ws, alice) || e.acceptedBy(t, ws, inv.ID) != nil {
		t.Error("someone else's identity joined the invitee or used the invite")
	}
	if sub, _ := e.identity(t, bruno.User.ID, issuer); sub == "" {
		t.Error("Bruno lost his identity")
	}

	// Alice's account is linked to another identity at the provider (as another workspace with the same
	// provider would have linked it): her invite accepted with this identity is refused.
	err := e.store.WithGlobal(t.Context(), func(q *db.Queries, _ pgx.Tx) error {
		_, err := q.InsertUserIdentity(t.Context(), db.InsertUserIdentityParams{Issuer: issuer, Subject: "another-subject", UserID: alice, Now: e.clock.Now()})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	b = newBrowser()
	if got := errorOf(t, e.accept(t, &s, token, &testutil.KeycloakAlice, b), oidc.SignInPagePath); got != oidc.ReasonAlreadyLinked {
		t.Errorf("an invitee linked to another identity: %s", got)
	}
	if e.isMember(t, ws, alice) || e.acceptedBy(t, ws, inv.ID) != nil {
		t.Error("an invitee linked elsewhere joined")
	}
}

// emailOf is the user's email.
func (e *flowEnv) emailOf(t *testing.T, user uuid.UUID) string {
	t.Helper()
	var email string
	err := e.store.WithGlobal(t.Context(), func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), "SELECT email FROM users WHERE id = $1", user).Scan(&email)
	})
	if err != nil {
		t.Fatal(err)
	}
	return email
}

// R-4.5.24, R-4.5.27: accept_invite works only in oidc mode (password_mode at the start; a workspace
// switched to passwords after the start is refused at the callback), and only accept_invite takes a
// token, which it needs (422 invalid_input).
func TestAcceptInviteNeedsOIDCModeAndAToken(t *testing.T) {
	t.Parallel()
	e := newFlowEnv(t)
	other, _ := e.newWorkspace(t)
	s := e.newSite(t, oidc.ModeOIDC, testutil.KeycloakRealm)
	ws := s.out.Workspace.ID
	alice := e.addMemberWithEmail(t, other.Workspace.ID, testutil.KeycloakAlice.Email, command.RoleMember)
	_, token := e.inviteLink(t, &s, testutil.KeycloakAlice.Email, command.RoleMember, uuid.Nil)
	for _, tc := range []struct {
		name string
		body map[string]string
	}{
		{"accept_invite without a token", map[string]string{"purpose": oidc.PurposeAcceptInvite}},
		{"signin with a token", map[string]string{"purpose": oidc.PurposeSignIn, "inviteToken": token}},
	} {
		if rec := e.post(t, &s, "/v1/auth/oidc/start", tc.body, newBrowser()); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "invalid_input") {
			t.Errorf("%s: %d %s", tc.name, rec.Code, rec.Body)
		}
	}

	b := newBrowser()
	authURL := e.startedAccept(t, &s, token, b)
	e.setMode(t, ws, oidc.ModePassword)
	if got := errorOf(t, e.finish(t, &s, authURL, &testutil.KeycloakAlice, b), oidc.SignInPagePath); got != oidc.ReasonPasswordMode {
		t.Errorf("switched to passwords after the start: %s", got)
	}
	if rec := e.startAccept(t, &s, token, newBrowser()); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), oidc.ReasonPasswordMode) {
		t.Errorf("start in password mode: %d %s", rec.Code, rec.Body)
	}
	if e.isMember(t, ws, alice) {
		t.Error("joined in password mode")
	}
}

// R-4.5.27, assumption A34 (docs/assumptions/auth.md#a34): an invite sent in password mode to an email
// with no account carries the accept link; once the workspace is in oidc mode, accepting it with the
// provider makes the invitee's user: the invite's email (not the provider's), the ID token's name, the
// workspace's locale and no password hash (NULL, so a later password sign-in finds no password to
// check). The identity is linked, the membership has the invite's role and access, invite.accept's
// event records a new user, and the session is a provider's.
func TestTheInviteLinkMakesTheInvitedUser(t *testing.T) {
	t.Parallel()
	e := newFlowEnv(t)
	s := e.newSite(t, oidc.ModePassword, testutil.KeycloakRealm)
	ws := s.out.Workspace.ID
	issuer := e.kc.Issuer(s.realm)
	e.exec(t, ws, "UPDATE workspaces SET default_locale = 'de-CH' WHERE id = $1", ws)
	line := e.newLine(t, s.owner, "Consulting")
	email := newEmail()
	inv, token := e.inviteLink(t, &s, email, command.RoleMember, line)
	e.setMode(t, ws, oidc.ModeOIDC)

	b := newBrowser()
	if loc := e.accept(t, &s, token, &testutil.KeycloakAlice, b); loc != oidc.SignedInPath {
		t.Fatalf("accepted to %s", loc)
	}
	status, me := e.me(t, &s, b)
	if status != http.StatusOK || me.User.Email != email || me.User.Name != "Alice Adams" || me.Role != command.RoleMember ||
		me.Access.AllLines || len(me.Access.BusinessLines) != 1 || me.Access.BusinessLines[0] != line {
		t.Fatalf("joined as %d %+v", status, me)
	}
	if e.userExists(t, testutil.KeycloakAlice.Email) {
		t.Error("a user was made for the provider's email")
	}
	var (
		locale string
		hashed bool
	)
	err := e.store.WithGlobal(t.Context(), func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), "SELECT locale::text, password_hash IS NOT NULL FROM users WHERE id = $1", me.User.ID).Scan(&locale, &hashed)
	})
	if err != nil {
		t.Fatal(err)
	}
	if locale != "de-CH" || hashed {
		t.Errorf("the new user's locale %q, password hash stored %v", locale, hashed)
	}
	if sub, linked := e.identity(t, me.User.ID, issuer); !linked || sub == "" {
		t.Error("the identity was not linked")
	}
	if by := e.acceptedBy(t, ws, inv.ID); by == nil || *by != me.User.ID {
		t.Errorf("the invite's accepted_by %v", by)
	}
	accepts := e.arguments(t, ws, "invite.accept")
	if len(accepts) != 1 || accepts[0]["method"] != auth.MethodOIDC || accepts[0]["issuer"] != issuer ||
		accepts[0]["userId"] != me.User.ID.String() || accepts[0]["newUser"] != true {
		t.Errorf("invite.accept events %v", accepts)
	}
	if n := e.count(t, ws, "SELECT count(*) FROM sessions WHERE user_id = $1 AND method = 'oidc' AND absolute_expires_at IS NOT NULL", me.User.ID); n != 1 {
		t.Errorf("provider sessions of the invitee: %d", n)
	}
}
