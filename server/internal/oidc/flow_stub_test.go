package oidc_test

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/auth"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/oidc"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// newStubSite makes a workspace in oidc mode whose provider is the stub provider at a path of its own,
// and answers it with that path.
func (e *flowEnv) newStubSite(t *testing.T) (s site, path string) {
	t.Helper()
	out, owner := e.newWorkspace(t)
	path = "/realms/" + strings.ToLower(uuid.NewString())
	e.set(t, owner, &oidc.SetProviderInput{DisplayName: "Stub", Issuer: e.idp.issuer(path), ClientID: "crm", ClientSecret: ptr("s3cr3t")})
	e.setMode(t, out.Workspace.ID, oidc.ModeOIDC)
	return site{out: out, owner: owner, host: out.Workspace.Slug + ".crm.test"}, path
}

// started starts the flow for the purpose and answers the state the provider would send back.
func (e *flowEnv) started(t *testing.T, s *site, purpose string, b *browser) string {
	t.Helper()
	u, err := url.Parse(e.authURL(t, s, purpose, b))
	if err != nil {
		t.Fatal(err)
	}
	return u.Query().Get("state")
}

// back is where the callback with the query sends the browser.
func (e *flowEnv) back(t *testing.T, s *site, query url.Values, b *browser) string {
	t.Helper()
	rec := e.callback(t, s, query.Encode(), b)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("callback: %d %s", rec.Code, rec.Body)
	}
	return rec.Header().Get("Location")
}

// R-4.5.25, R-4.5.30: a token endpoint that answers a 5xx is a provider that is down (oidc_unavailable,
// logged once at error), not a refused code; a 4xx (invalid_grant) is a refused code (oidc_failed, at
// info).
func TestTokenEndpointAnswers(t *testing.T) {
	t.Parallel()
	e := newStubFlowEnv(t)
	s, path := e.newStubSite(t)

	e.idp.answerTokens(path, http.StatusServiceUnavailable)
	b := newBrowser()
	state := e.started(t, &s, oidc.PurposeSignIn, b)
	e.logs.ExpectError("oidc sign-in failed")
	if got := errorOf(t, e.back(t, &s, url.Values{"code": {"c"}, "state": {state}}, b), oidc.SignInPagePath); got != oidc.ReasonUnavailable {
		t.Errorf("a token endpoint answering 503: %s", got)
	}

	e.idp.answerTokens(path, http.StatusBadRequest)
	b = newBrowser()
	state = e.started(t, &s, oidc.PurposeSignIn, b)
	if got := errorOf(t, e.back(t, &s, url.Values{"code": {"c"}, "state": {state}}, b), oidc.SignInPagePath); got != oidc.ReasonFailed {
		t.Errorf("a token endpoint answering 400: %s", got)
	}
	if why := e.refused(t, oidc.ReasonFailed).Attrs["why"]; why != "the provider refused the code (invalid_grant)" {
		t.Errorf("the refusal's why: %v", why)
	}
}

// R-4.5.25, R-4.5.28: the provider's own error answer (the person cancelled at the provider), with the
// flow's state, is oidc_failed: logged at info with the provider's code, no session, back to the sign-in
// page for a sign-in and to Settings → Sign-in for a link.
func TestProviderErrorAnswer(t *testing.T) {
	t.Parallel()
	e := newStubFlowEnv(t)
	s, _ := e.newStubSite(t)
	b := newBrowser()
	state := e.started(t, &s, oidc.PurposeSignIn, b)
	if got := errorOf(t, e.back(t, &s, url.Values{"error": {"access_denied"}, "state": {state}}, b), oidc.SignInPagePath); got != oidc.ReasonFailed {
		t.Errorf("a sign-in the provider refused: %s", got)
	}
	if _, ok := b.cookies["__Host-crm_session"]; ok {
		t.Error("a refused sign-in got a session")
	}
	if why := e.refused(t, oidc.ReasonFailed).Attrs["why"]; why != "the provider answered access_denied" {
		t.Errorf("the refusal's why: %v", why)
	}

	owner := e.keptPasswordSession(t, &s, s.owner.ID)
	state = e.started(t, &s, oidc.PurposeLink, owner)
	if got := errorOf(t, e.back(t, &s, url.Values{"error": {"access_denied"}, "state": {state}}, owner), oidc.LinkPagePath); got != oidc.ReasonFailed {
		t.Errorf("a link the provider refused: %s", got)
	}
}

// Regression: a link whose callback hit the sign-in limit went to /login?error=too_many_attempts, the
// sign-in page, though R-4.5.28 sends a link's outcome to Settings → Sign-in. The callback still counts
// against the limit (R-4.5.30).
func TestThrottledLinkGoesBackToTheLinkPage(t *testing.T) {
	t.Parallel()
	e := newStubFlowEnv(t)
	s, _ := e.newStubSite(t)
	owner := e.keptPasswordSession(t, &s, s.owner.ID)
	state := e.started(t, &s, oidc.PurposeLink, owner)
	for range auth.LoginPerIP.Max {
		e.start(t, &s, oidc.PurposeSignIn, newBrowser())
	}
	if got := errorOf(t, e.back(t, &s, url.Values{"code": {"c"}, "state": {state}}, owner), oidc.LinkPagePath); got != auth.ErrTooManyAttempts.Code {
		t.Errorf("a throttled link: %s", got)
	}
}

// R-4.5.28: a sign-in is sent back only with the codes the sign-in page knows: a link that raced
// another one (session.create's identity_taken or identity_already_linked) is oidc_failed or
// oidc_not_allowed for a sign-in, and keeps its own code for a link; an invite lost between the
// decision and the join is oidc_not_allowed, a block set between them oidc_blocked.
func TestCommandFailedReasons(t *testing.T) {
	for _, tc := range []struct {
		purpose string
		err     error
		want    string
	}{
		{oidc.PurposeSignIn, auth.ErrIdentityTaken, oidc.ReasonFailed},
		{oidc.PurposeSignIn, auth.ErrAlreadyLinked, oidc.ReasonNotAllowed},
		{oidc.PurposeLink, auth.ErrIdentityTaken, oidc.ReasonIdentityTaken},
		{oidc.PurposeLink, auth.ErrAlreadyLinked, oidc.ReasonAlreadyLinked},
		{oidc.PurposeSignIn, oidc.ErrJoinNotInvited, oidc.ReasonNotAllowed},
		{oidc.PurposeSignIn, oidc.ErrJoinBlocked, oidc.ReasonBlocked},
		{oidc.PurposeSignIn, errors.New("a bug"), oidc.ReasonFailed},
	} {
		if got := oidc.CommandFailedReason(tc.purpose, tc.err); got != tc.want {
			t.Errorf("%s, %v: %s, want %s", tc.purpose, tc.err, got, tc.want)
		}
	}
}

// R-4.5.27 (docs/assumptions/auth.md#a19): membership.join itself enforces that a user of other
// workspaces found by email joins only with an open invite here. An invite revoked after the sign-in's
// decision (which read it in its own transaction) refuses the join: no membership, no newcomer access,
// no event. With an open invite the same join takes it.
func TestJoinByEmailNeedsTheInviteInItsOwnTransaction(t *testing.T) {
	t.Parallel()
	e := newStubFlowEnv(t)
	other, _ := e.newWorkspace(t)
	s, _ := e.newStubSite(t) // a provider with newcomer access, which the join must not fall back to
	here, owner := s.out, s.owner
	email := newEmail()
	alice := e.addMemberWithEmail(t, other.Workspace.ID, email, command.RoleMember)
	system := &command.Actor{Kind: command.ActorSystem, Workspace: here.Workspace.ID}
	join := oidc.JoinInput{UserID: alice, ByEmail: true, Email: email}
	flow := command.NewLayer(e.store, command.MustRegistry(e.svc.JoinCommand()))
	runJoin := func() (command.Result, error) {
		return flow.Run(t.Context(), system, "membership.join", join, command.Options{})
	}

	inv := e.invite(t, owner, email)
	if _, err := e.run(owner, "invite.revoke", auth.InviteRevokeInput{InviteID: inv.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := runJoin(); !errors.Is(err, oidc.ErrJoinNotInvited) {
		t.Fatalf("a join by email after the invite was revoked: %v", err)
	}
	if e.isMember(t, here.Workspace.ID, alice) {
		t.Fatal("joined without an open invite")
	}
	if joins := e.arguments(t, here.Workspace.ID, "membership.join"); len(joins) != 0 {
		t.Errorf("membership.join events %v", joins)
	}

	open := e.invite(t, owner, email)
	res, err := runJoin()
	if err != nil {
		t.Fatal(err)
	}
	if out, ok := res.Output.(oidc.JoinOutput); !ok || out.InviteID == nil || *out.InviteID != open.ID {
		t.Errorf("joined with %+v, want the invite %s", res.Output, open.ID)
	}
	if !e.isMember(t, here.Workspace.ID, alice) {
		t.Error("no membership with an open invite")
	}

	// Regression: a second tab's join, decided while the invite was still open, ran after the first
	// one took it. It was refused (oidc_join_not_invited, sent to the sign-in page as oidc_not_allowed)
	// though she is a member now; it is already_member, which the flow signs in.
	if _, err := runJoin(); !errors.Is(err, workspace.ErrAlreadyMember) {
		t.Errorf("the same join again, after it took the invite: %v", err)
	}
	if joins := e.arguments(t, here.Workspace.ID, "membership.join"); len(joins) != 1 {
		t.Errorf("membership.join events %v", joins)
	}
}

// R-4.5.34: membership.join checks the block again in its own transaction, under the memberships lock a
// removal takes. A person blocked after the sign-in's decision (which read the block in its own
// transaction) is refused: no membership, no event, and the block stays, where joining would have
// lifted it. Let back in, the same join goes through.
// Regression: the join lifted a block set after the decision.
func TestJoinChecksTheBlockInItsOwnTransaction(t *testing.T) {
	t.Parallel()
	e := newStubFlowEnv(t)
	other, _ := e.newWorkspace(t)
	s, _ := e.newStubSite(t)
	here, owner := s.out, s.owner
	alice := e.addMemberWithEmail(t, other.Workspace.ID, newEmail(), command.RoleMember)
	system := &command.Actor{Kind: command.ActorSystem, Workspace: here.Workspace.ID}
	flow := command.NewLayer(e.store, command.MustRegistry(e.svc.JoinCommand()))
	runJoin := func() (command.Result, error) {
		return flow.Run(t.Context(), system, "membership.join", oidc.JoinInput{UserID: alice}, command.Options{})
	}
	err := e.store.WithTenant(t.Context(), here.Workspace.ID, func(q *db.Queries, _ pgx.Tx) error {
		return q.BlockMember(t.Context(), db.BlockMemberParams{WorkspaceID: here.Workspace.ID, UserID: alice, BlockedAt: time.Now()})
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := runJoin(); !errors.Is(err, oidc.ErrJoinBlocked) {
		t.Fatalf("a join after a block: %v", err)
	}
	if e.isMember(t, here.Workspace.ID, alice) {
		t.Fatal("joined while blocked")
	}
	if joins := e.arguments(t, here.Workspace.ID, "membership.join"); len(joins) != 0 {
		t.Errorf("membership.join events %v", joins)
	}
	if n := e.count(t, here.Workspace.ID, "SELECT count(*) FROM blocked_members WHERE user_id = $1", alice); n != 1 {
		t.Fatalf("the refused join lifted the block: %d", n)
	}

	if _, err := e.run(owner, "membership.unblock", workspace.UnblockInput{UserID: alice}); err != nil {
		t.Fatal(err)
	}
	if _, err := runJoin(); err != nil {
		t.Fatalf("a join after membership.unblock: %v", err)
	}
	if !e.isMember(t, here.Workspace.ID, alice) {
		t.Error("no membership after membership.unblock")
	}
}

// R-4.5.25: the provider must still be the one the sign-in started with. A callback after the provider
// was removed, or set to another issuer, is oidc_failed, logged at info with the cause, and makes no
// session and no user, and the code is not exchanged at the new provider.
func TestProviderGoneOrChangedSinceTheStart(t *testing.T) {
	t.Parallel()
	e := newStubFlowEnv(t)
	for _, tc := range []struct {
		name, why string
		change    func(s *site)
	}{
		{"removed", "the workspace has no provider any more", func(s *site) {
			if _, err := e.run(s.owner, "oidc_provider.remove", oidc.RemoveProviderInput{}); err != nil {
				t.Fatal(err)
			}
		}},
		{"another issuer", "the provider changed since the sign-in started", func(s *site) {
			other := "/realms/" + strings.ToLower(uuid.NewString())
			e.set(t, s.owner, &oidc.SetProviderInput{DisplayName: "Other", Issuer: e.idp.issuer(other), ClientID: "crm", ClientSecret: ptr("s3cr3t")})
		}},
	} {
		s, _ := e.newStubSite(t)
		b := newBrowser()
		state := e.started(t, &s, oidc.PurposeSignIn, b)
		e.setMode(t, s.out.Workspace.ID, oidc.ModePassword) // the provider changes only in password mode
		tc.change(&s)
		e.setMode(t, s.out.Workspace.ID, oidc.ModeOIDC)
		if got := errorOf(t, e.back(t, &s, url.Values{"code": {"c"}, "state": {state}}, b), oidc.SignInPagePath); got != oidc.ReasonFailed {
			t.Errorf("%s: %s", tc.name, got)
		}
		if _, ok := b.cookies["__Host-crm_session"]; ok {
			t.Errorf("%s: a session", tc.name)
		}
		if !e.refusedWhy(oidc.ReasonFailed, tc.why) {
			t.Errorf("%s: no refusal %q logged: %v", tc.name, tc.why, e.logs.Records())
		}
		for _, cmd := range []string{"membership.join", "session.create"} {
			if events := e.arguments(t, s.out.Workspace.ID, cmd); len(events) != 0 {
				t.Errorf("%s: %s events %v", tc.name, cmd, events)
			}
		}
	}
}

// refusedWhy reports whether a refusal for the reason was logged at info with the why.
func (e *flowEnv) refusedWhy(reason, why string) bool {
	for _, r := range e.logs.Records() {
		if r.Message == "oidc sign-in refused" && r.Level.String() == "INFO" && r.Attrs["reason"] == reason && r.Attrs["why"] == why {
			return true
		}
	}
	return false
}

// invite makes an invite for the email as a member with all lines.
func (e *flowEnv) invite(t *testing.T, actor *command.Actor, email string) auth.Invite {
	t.Helper()
	res, err := e.run(actor, "invite.create", auth.InviteCreateInput{Email: email, Role: command.RoleMember, AllLines: true})
	if err != nil {
		t.Fatal(err)
	}
	inv, ok := res.Output.(auth.Invite)
	if !ok {
		t.Fatalf("invite.create answered %T", res.Output)
	}
	return inv
}

// isMember says whether the user has a membership of the workspace.
func (e *flowEnv) isMember(t *testing.T, ws, user uuid.UUID) bool {
	t.Helper()
	found := false
	err := e.store.WithTenant(t.Context(), ws, func(q *db.Queries, _ pgx.Tx) error {
		_, err := q.GetMembershipByUser(t.Context(), db.GetMembershipByUserParams{WorkspaceID: ws, UserID: user})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		found = err == nil
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}
