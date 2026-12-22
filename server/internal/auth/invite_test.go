package auth_test

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/auth"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/testutil"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// newLine creates a business line as the actor.
func (e *env) newLine(t *testing.T, actor *command.Actor, name string) uuid.UUID {
	t.Helper()
	res, err := e.layer.Run(t.Context(), actor, "business_line.create", workspace.CreateBusinessLineInput{Name: name}, command.Options{})
	if err != nil {
		t.Fatal(err)
	}
	line, ok := res.Output.(workspace.BusinessLine)
	if !ok {
		t.Fatalf("output %T", res.Output)
	}
	return line.ID
}

// invite runs invite.create as the actor.
func (e *env) invite(t *testing.T, actor *command.Actor, in auth.InviteCreateInput) (auth.Invite, error) {
	t.Helper()
	res, err := e.layer.Run(t.Context(), actor, "invite.create", in, command.Options{})
	if err != nil {
		return auth.Invite{}, err
	}
	inv, ok := res.Output.(auth.Invite)
	if !ok {
		t.Fatalf("output %T", res.Output)
	}
	return inv, nil
}

// R-4.5.10: an invite is emailed over SMTP (Mailpit here) with a link to the workspace's host; the
// link's token accepts it over REST, creating the user with the password chosen and a membership with
// exactly the invite's role and business lines, and signs them in. Both are events.
func TestInviteEmailArrivesWithWorkingLink(t *testing.T) {
	mp := testutil.NewMailpit(t)
	mailer, err := auth.NewSMTPMailer(mp.SMTPURL+"?from=crm%40crm.test", "")
	if err != nil {
		t.Fatal(err)
	}
	e := newEnv(t, withMailer(mailer))
	w := e.newWorkspace(t)
	owner := e.ownerActor(t, w)
	consulting, saas := e.newLine(t, owner, "Consulting"), e.newLine(t, owner, "SaaS")
	_ = e.newLine(t, owner, "Hidden")

	// The owner invites over REST.
	oc := e.client(w.host()).login(t, w.Owner.Email, w.ownerPassword)
	invitee := newEmail()
	r := oc.do(t, http.MethodPost, "/v1/commands/invite.create", map[string]any{
		"email": invitee, "role": "member", "allLines": false, "businessLines": []uuid.UUID{saas, consulting, saas},
	})
	if r.status != http.StatusOK || r.body["email"] != invitee || r.body["role"] != "member" {
		t.Fatalf("invite.create: %d %s", r.status, r.raw)
	}
	if strings.Contains(r.raw, "token") {
		t.Errorf("the invite's output carries its token: %s", r.raw)
	}

	mails := mp.WaitFor(t, invitee, 1)
	mail := mails[0]
	if mail.Subject != "Olive Owner invited you to Acme" || mail.From != "crm@crm.test" {
		t.Errorf("mail %q from %q", mail.Subject, mail.From)
	}
	link := linkIn(t, mail.Text, "https://")
	if !strings.HasPrefix(link, "https://"+w.host()+auth.AcceptInvitePath+"#token=") {
		t.Fatalf("link %q", link)
	}

	pw := password()
	ic := e.client(w.host())
	r = ic.do(t, http.MethodPost, "/v1/auth/invites/accept", map[string]string{"token": tokenOf(t, link), "password": pw, "name": "Ivy Invitee"})
	ic.keep(t, r)
	user, _ := r.body["user"].(map[string]any)
	if user["email"] != invitee || user["name"] != "Ivy Invitee" || r.body["role"] != "member" {
		t.Errorf("accept: %s", r.raw)
	}

	// The membership has exactly the invite's role and lines.
	members, err := workspace.NewReader(e.store).Members(t.Context(), owner)
	if err != nil {
		t.Fatal(err)
	}
	var got *workspace.Member
	for i := range members {
		if members[i].Email == invitee {
			got = &members[i]
		}
	}
	want := []uuid.UUID{consulting, saas}
	slices.SortFunc(want, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	if got == nil || got.Role != command.RoleMember || got.Access.AllLines || !slices.Equal(got.Access.BusinessLines, want) {
		t.Fatalf("membership %+v, want member with %v", got, want)
	}
	// The new member works in those lines only, from the session the acceptance started.
	lines := ic.do(t, http.MethodPost, "/v1/commands/business_line.create", map[string]string{"name": "Mine"})
	if lines.status != http.StatusForbidden {
		t.Errorf("a member created a business line: %d", lines.status)
	}
	if login := e.client(w.host()).do(t, http.MethodPost, "/v1/auth/login", map[string]string{"email": invitee, "password": pw}); login.status != http.StatusOK {
		t.Errorf("sign-in with the chosen password: %d %s", login.status, login.raw)
	}
	evs := commandsOf(e.events(t, w.Workspace.ID))
	if !slices.Contains(evs, "invite.create") || !slices.Contains(evs, "invite.accept") {
		t.Errorf("events %v", evs)
	}
	if n := e.count(t, "SELECT count(*) FROM events WHERE arguments::text LIKE '%argon2%' OR result::text LIKE '%argon2%'"); n != 0 {
		t.Error("a password hash reached the event log")
	}

	// The link works once.
	r = e.client(w.host()).do(t, http.MethodPost, "/v1/auth/invites/accept", map[string]string{"token": tokenOf(t, link), "password": password()})
	if r.status != http.StatusConflict || r.code() != "invite_accepted" {
		t.Errorf("second use: %d %s", r.status, r.raw)
	}
}

// R-4.5.11: an invite cannot be accepted after it was accepted, revoked or expired (7 days), nor with a
// token of another workspace or one that is no token.
func TestInviteRejections(t *testing.T) {
	e := newEnv(t)
	w, other := e.newWorkspace(t), e.newWorkspace(t)
	owner := e.ownerActor(t, w)
	issue := func() (auth.Invite, string) {
		t.Helper()
		email := newEmail()
		inv, err := e.invite(t, owner, auth.InviteCreateInput{Email: email, Role: command.RoleMember, AllLines: true})
		if err != nil {
			t.Fatal(err)
		}
		msgs := e.sent.to(email)
		return inv, tokenOf(t, linkIn(t, msgs[len(msgs)-1].Body, "https://"))
	}
	accept := func(ws uuid.UUID, token string) error {
		_, err := e.svc.AcceptInvite(t.Context(), ws, token, password(), "", "192.0.2.1")
		return err
	}

	accepted, token := issue()
	if err := accept(w.Workspace.ID, token); err != nil {
		t.Fatal(err)
	}
	if err := accept(w.Workspace.ID, token); !errors.Is(err, auth.ErrInviteAccepted) {
		t.Errorf("reused: %v", err)
	}

	inv, token := issue()
	if _, err := e.layer.Run(t.Context(), owner, "invite.revoke", auth.InviteRevokeInput{InviteID: inv.ID}, command.Options{}); err != nil {
		t.Fatal(err)
	}
	if err := accept(w.Workspace.ID, token); !errors.Is(err, auth.ErrInviteRevoked) {
		t.Errorf("revoked: %v", err)
	}
	if _, err := e.layer.Run(t.Context(), owner, "invite.revoke", auth.InviteRevokeInput{InviteID: inv.ID}, command.Options{}); !errors.Is(err, auth.ErrInviteRevoked) {
		t.Errorf("revoked twice: %v", err)
	}
	// An accepted invite cannot be revoked (the membership is removed instead), and stays accepted.
	if _, err := e.layer.Run(t.Context(), owner, "invite.revoke", auth.InviteRevokeInput{InviteID: accepted.ID}, command.Options{}); !errors.Is(err, auth.ErrInviteAccepted) {
		t.Errorf("revoking an accepted invite: %v", err)
	}
	oc := e.client(w.host()).login(t, w.Owner.Email, w.ownerPassword)
	if r := oc.do(t, http.MethodPost, "/v1/commands/invite.revoke", map[string]any{"inviteId": accepted.ID}); r.status != http.StatusConflict || r.code() != "invite_accepted" {
		t.Errorf("revoking an accepted invite over REST: %d %s", r.status, r.raw)
	}
	if n := e.count(t, `SELECT count(*) FROM invites WHERE id = $1 AND accepted_at IS NOT NULL AND revoked_at IS NULL`, accepted.ID); n != 1 {
		t.Error("the accepted invite was revoked")
	}
	if _, err := e.layer.Run(t.Context(), owner, "invite.revoke", auth.InviteRevokeInput{InviteID: uuid.Must(uuid.NewV7())}, command.Options{}); !errors.Is(err, auth.ErrInviteNotFound) {
		t.Errorf("revoking no invite: %v", err)
	}

	_, token = issue()
	if err := accept(other.Workspace.ID, token); !errors.Is(err, auth.ErrInviteNotFound) {
		t.Errorf("on another workspace: %v", err)
	}
	for _, bad := range []string{"", "x", strings.Repeat("A", 43), token + "A"} {
		if err := accept(w.Workspace.ID, bad); !errors.Is(err, auth.ErrInviteNotFound) {
			t.Errorf("token %q: %v", bad, err)
		}
	}
	e.clock.Advance(auth.InviteLifetime - time.Second)
	_, fresh := issue()
	e.clock.Advance(time.Second)
	if err := accept(w.Workspace.ID, token); !errors.Is(err, auth.ErrInviteExpired) {
		t.Errorf("after 7 days: %v", err)
	}
	if err := accept(w.Workspace.ID, fresh); err != nil {
		t.Errorf("a fresh invite: %v", err)
	}
	// A password of the wrong length for a new user.
	_, token = issue()
	if _, err := e.svc.AcceptInvite(t.Context(), w.Workspace.ID, token, "short", "", "192.0.2.1"); !errors.Is(err, command.Invalid(command.CodeInvalidInput, "")) {
		t.Errorf("short password: %v", err)
	}
	r := e.client(w.host()).do(t, http.MethodPost, "/v1/auth/invites/accept", map[string]string{"token": token, "password": "short"})
	if r.status != http.StatusUnprocessableEntity || r.code() != "invalid_input" {
		t.Errorf("short password over REST: %d %s", r.status, r.raw)
	}
	if r := e.client(w.host()).do(t, http.MethodPost, "/v1/auth/invites/accept", map[string]string{"token": "nope", "password": password()}); r.status != http.StatusNotFound || r.code() != "invite_not_found" {
		t.Errorf("unknown token over REST: %d %s", r.status, r.raw)
	}
}

// R-4.5.12: who may invite whom: owners and admins (members, and agents, are refused); only an owner
// invites an owner; owners and admins are invited with all lines; the lines must be the workspace's;
// a member cannot be invited again.
func TestInviteRules(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace(t)
	owner := e.ownerActor(t, w)
	line := e.newLine(t, owner, "Consulting")
	adminEmail, _ := e.addMember(t, w.Workspace.ID, command.RoleAdmin, nil)
	memberEmail, _ := e.addMember(t, w.Workspace.ID, command.RoleMember, []uuid.UUID{line})
	actor := func(email string) *command.Actor {
		u, found := e.userID(t, email)
		if !found {
			t.Fatalf("no user %s", email)
		}
		a, err := workspace.ActorFor(t.Context(), e.store, w.Workspace.ID, u)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	admin, member := actor(adminEmail), actor(memberEmail)
	agent := *owner
	agent.Kind, agent.ID = command.ActorAgent, uuid.Must(uuid.NewV7())

	tests := []struct {
		name  string
		actor *command.Actor
		in    auth.InviteCreateInput
		want  *command.Error
	}{
		{"member invites", member, auth.InviteCreateInput{Email: newEmail(), Role: command.RoleMember, Lines: []uuid.UUID{line}}, command.ErrForbidden},
		{"agent invites", &agent, auth.InviteCreateInput{Email: newEmail(), Role: command.RoleMember, AllLines: true}, command.ErrForbidden},
		{"admin invites an owner", admin, auth.InviteCreateInput{Email: newEmail(), Role: command.RoleOwner, AllLines: true}, workspace.ErrOwnerRoleForbidden},
		{"an admin with chosen lines", owner, auth.InviteCreateInput{Email: newEmail(), Role: command.RoleAdmin, Lines: []uuid.UUID{line}}, workspace.ErrAccessFixedForRole},
		{"both", owner, auth.InviteCreateInput{Email: newEmail(), Role: command.RoleMember, AllLines: true, Lines: []uuid.UUID{line}}, command.Invalid(command.CodeInvalidInput, "")},
		{"a nil line", owner, auth.InviteCreateInput{Email: newEmail(), Role: command.RoleMember, Lines: []uuid.UUID{uuid.Nil}}, command.Invalid(command.CodeInvalidInput, "")},
		{"another workspace's line", owner, auth.InviteCreateInput{Email: newEmail(), Role: command.RoleMember, Lines: []uuid.UUID{uuid.Must(uuid.NewV7())}}, workspace.ErrBusinessLineNotFound},
		{"bad email", owner, auth.InviteCreateInput{Email: "Ivy <ivy@example.com>", Role: command.RoleMember, AllLines: true}, command.Invalid(command.CodeInvalidInput, "")},
		{"bad role", owner, auth.InviteCreateInput{Email: newEmail(), Role: "boss", AllLines: true}, command.Invalid(command.CodeInvalidInput, "")},
		{"a member again", admin, auth.InviteCreateInput{Email: strings.ToUpper(memberEmail), Role: command.RoleMember, AllLines: true}, workspace.ErrAlreadyMember},
	}
	for _, tt := range tests {
		if _, err := e.invite(t, tt.actor, tt.in); !errors.Is(err, tt.want) {
			t.Errorf("%s: %v, want %s", tt.name, err, tt.want.Code)
		}
	}
	if n := len(e.sent.sent); n != 0 {
		t.Errorf("%d emails sent by refused invites", n)
	}

	// An admin invites an admin, who gets all lines; an owner invites an owner.
	for _, tt := range []struct {
		by   *command.Actor
		role command.Role
	}{{admin, command.RoleAdmin}, {owner, command.RoleOwner}} {
		email := newEmail()
		inv, err := e.invite(t, tt.by, auth.InviteCreateInput{Email: email, Role: tt.role, AllLines: true})
		if err != nil {
			t.Fatalf("%s invites %s: %v", tt.by.Role, tt.role, err)
		}
		signed, err := e.svc.AcceptInvite(t.Context(), w.Workspace.ID, tokenOf(t, linkIn(t, e.sent.to(email)[0].Body, "https://")), password(), "", "192.0.2.1")
		if err != nil {
			t.Fatal(err)
		}
		if signed.Me.Role != tt.role || !signed.Me.Access.AllLines || inv.Role != tt.role {
			t.Errorf("accepted %s: %+v", tt.role, signed.Me)
		}
	}
	// A member invited with no lines joins with none (R-2.3; refused before
	// docs/decisions/2026-12-22-sign-in-is-per-workspace-either-passwords-or-one-oidc-provid.md).
	noLines := newEmail()
	if inv, err := e.invite(t, owner, auth.InviteCreateInput{Email: noLines, Role: command.RoleMember}); err != nil || inv.Access.AllLines || len(inv.Access.BusinessLines) != 0 {
		t.Fatalf("an invite with no lines: %+v, %v", inv, err)
	}
	signed, err := e.svc.AcceptInvite(t.Context(), w.Workspace.ID, tokenOf(t, linkIn(t, e.sent.to(noLines)[0].Body, "https://")), password(), "", "192.0.2.1")
	if err != nil || signed.Me.Access.AllLines || len(signed.Me.Access.BusinessLines) != 0 {
		t.Errorf("accepted with no lines: %+v, %v", signed.Me, err)
	}
	// Only an owner revokes an invite to the owner role.
	email := newEmail()
	inv, err := e.invite(t, owner, auth.InviteCreateInput{Email: email, Role: command.RoleOwner, AllLines: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.layer.Run(t.Context(), admin, "invite.revoke", auth.InviteRevokeInput{InviteID: inv.ID}, command.Options{}); !errors.Is(err, workspace.ErrOwnerRoleForbidden) {
		t.Errorf("admin revokes an owner invite: %v", err)
	}
	res, err := e.layer.Run(t.Context(), owner, "invite.revoke", auth.InviteRevokeInput{InviteID: inv.ID}, command.Options{})
	if revoked, ok := res.Output.(auth.Invite); err != nil || !ok || revoked.RevokedAt == nil {
		t.Errorf("owner revokes: %+v, %v", res.Output, err)
	}
}

// userID is the id of the user with this email.
func (e *env) userID(t *testing.T, email string) (uuid.UUID, bool) {
	t.Helper()
	var id uuid.UUID
	err := e.db.Superuser(t).QueryRow(t.Context(), "SELECT id FROM users WHERE email = lower($1)", email).Scan(&id)
	return id, err == nil
}

// Regression (R-4.5.7): accepting an invite checked an existing account's password without the
// sign-in limits, so a leaked invite link allowed unlimited guesses at the invitee's password.
func TestInviteAcceptForAnExistingUserIsRateLimited(t *testing.T) {
	e := newEnv(t)
	a, b := e.newWorkspace(t), e.newWorkspace(t)
	if _, err := e.invite(t, e.ownerActor(t, b), auth.InviteCreateInput{Email: a.Owner.Email, Role: command.RoleMember, AllLines: true}); err != nil {
		t.Fatal(err)
	}
	token := tokenOf(t, linkIn(t, e.sent.to(a.Owner.Email)[0].Body, "https://"))
	for i := range auth.LoginPerEmail.Max {
		if _, err := e.svc.AcceptInvite(t.Context(), b.Workspace.ID, token, "not my password", "", "192.0.2.30"); !errors.Is(err, auth.ErrInvalidCredentials) {
			t.Fatalf("attempt %d: %v", i, err)
		}
	}
	if _, err := e.svc.AcceptInvite(t.Context(), b.Workspace.ID, token, a.ownerPassword, "", "192.0.2.31"); !errors.Is(err, auth.ErrTooManyAttempts) {
		t.Fatalf("after %d wrong passwords: %v", auth.LoginPerEmail.Max, err)
	}
	r := e.client(b.host()).do(t, http.MethodPost, "/v1/auth/invites/accept", map[string]string{"token": token, "password": a.ownerPassword})
	if r.status != http.StatusTooManyRequests || r.code() != "too_many_attempts" {
		t.Errorf("over REST: %d %s", r.status, r.raw)
	}
	// The same limit guards sign-in: the attempts were counted for the email.
	if _, err := e.svc.Login(t.Context(), a.Workspace.ID, a.Owner.Email, a.ownerPassword, "192.0.2.32"); !errors.Is(err, auth.ErrTooManyAttempts) {
		t.Errorf("sign-in after the failed acceptances: %v", err)
	}
	e.clock.Advance(auth.LoginPerEmail.Window)
	if _, err := e.svc.AcceptInvite(t.Context(), b.Workspace.ID, token, a.ownerPassword, "", "192.0.2.33"); err != nil {
		t.Fatalf("after the window: %v", err)
	}
}

// Per client address every check counts, whatever the email (R-4.5.7).
func TestInviteAcceptPerAddressLimit(t *testing.T) {
	e := newEnv(t)
	a, b := e.newWorkspace(t), e.newWorkspace(t)
	for i := range auth.LoginPerIP.Max {
		if _, err := e.svc.Login(t.Context(), a.Workspace.ID, newEmail(), "whatever password", "192.0.2.40"); !errors.Is(err, auth.ErrInvalidCredentials) {
			t.Fatalf("attempt %d from one address: %v", i, err)
		}
	}
	if _, err := e.invite(t, e.ownerActor(t, b), auth.InviteCreateInput{Email: a.Owner.Email, Role: command.RoleMember, AllLines: true}); err != nil {
		t.Fatal(err)
	}
	token := tokenOf(t, linkIn(t, e.sent.to(a.Owner.Email)[0].Body, "https://"))
	if _, err := e.svc.AcceptInvite(t.Context(), b.Workspace.ID, token, a.ownerPassword, "", "192.0.2.40"); !errors.Is(err, auth.ErrTooManyAttempts) {
		t.Fatalf("from an address over its limit: %v", err)
	}
	if _, err := e.svc.AcceptInvite(t.Context(), b.Workspace.ID, token, a.ownerPassword, "", "192.0.2.41"); err != nil {
		t.Fatalf("from another address: %v", err)
	}
}

// R-4.5.13: an invitee who has an account with a password signs in with it to accept (a wrong one is
// invalid_credentials), keeps it, and gets the membership; the email is in their own locale.
func TestInviteForAnExistingUser(t *testing.T) {
	e := newEnv(t)
	a, b := e.newWorkspace(t), e.newWorkspace(t)
	if _, err := e.db.Superuser(t).Exec(t.Context(), "UPDATE users SET locale = 'fr' WHERE id = $1", a.Owner.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.invite(t, e.ownerActor(t, b), auth.InviteCreateInput{Email: a.Owner.Email, Role: command.RoleMember, AllLines: true}); err != nil {
		t.Fatal(err)
	}
	msg := e.sent.to(a.Owner.Email)[0]
	if msg.Subject != "Olive Owner vous invite à rejoindre Acme" {
		t.Errorf("subject %q, want French", msg.Subject)
	}
	token := tokenOf(t, linkIn(t, msg.Body, "https://"))
	if _, err := e.svc.AcceptInvite(t.Context(), b.Workspace.ID, token, "not my password", "", "192.0.2.1"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Errorf("wrong password: %v", err)
	}
	signed, err := e.svc.AcceptInvite(t.Context(), b.Workspace.ID, token, a.ownerPassword, "Someone Else", "192.0.2.1")
	if err != nil {
		t.Fatal(err)
	}
	if signed.Me.User.ID != a.Owner.ID || signed.Me.User.Name != "Olive Owner" || signed.Me.Workspace.ID != b.Workspace.ID {
		t.Errorf("signed in as %+v", signed.Me)
	}
	if _, err := e.svc.Login(t.Context(), a.Workspace.ID, a.Owner.Email, a.ownerPassword, "192.0.2.1"); err != nil {
		t.Errorf("their password changed: %v", err)
	}
}

// R-4.5.14: without SMTP, emails are written to stdout as plain text (recipient, subject, body with
// the link), and links use CRM_PUBLIC_URL in self-hosting mode; crmd warns once that email is not
// configured.
func TestInviteWithoutSMTP(t *testing.T) {
	var out bytes.Buffer
	logger, logs := testutil.CaptureLogs(t)
	mailer, err := auth.NewMailer(t.Context(), "", "no-reply@localhost", &out, logger)
	if err != nil {
		t.Fatal(err)
	}
	if rec, ok := logs.Find("email is not configured (CRM_SMTP_URL is unset): emails are written to stdout instead of being sent"); !ok || rec.Level.String() != "WARN" || len(logs.Records()) != 1 {
		t.Errorf("start-up warning: %+v", logs.Records())
	}
	e2 := newEnv(t, withMailer(mailer), withOrigins(auth.Origins{SingleWorkspace: "acme", PublicURL: "http://localhost:8080"}))
	w2 := e2.newWorkspace(t)
	email := newEmail()
	if _, err := e2.invite(t, e2.ownerActor(t, w2), auth.InviteCreateInput{Email: email, Role: command.RoleMember, AllLines: true}); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	for _, want := range []string{"To: " + email, "Subject: Olive Owner invited you to Acme", "http://localhost:8080/accept-invite#token=", "----- end of email -----"} {
		if !strings.Contains(text, want) {
			t.Errorf("stdout lacks %q:\n%s", want, text)
		}
	}
	// The structured logs carry none of it.
	for _, rec := range logs.Records() {
		if strings.Contains(rec.Message, "token=") {
			t.Errorf("a link reached the logs: %q", rec.Message)
		}
	}
}

// R-4.5.13: an invitee who has an account without a password (an owner created by crmd admin
// create-workspace who never set one) sets it when accepting. The password then signs them in to
// both workspaces; a name they give is taken only when theirs is blank; the event holds no hash, and
// the set-password link issued before stops working.
func TestInviteForAnExistingUserWithoutPassword(t *testing.T) {
	e := newEnv(t)
	inviter := e.newWorkspace(t)
	for _, tt := range []struct{ ownerName, given, want string }{
		{"", "Nia New", "Nia New"},
		{"Olive Owner", "Someone Else", "Olive Owner"},
	} {
		created, err := workspace.Create(t.Context(), e.store, e.svc, workspace.CreateInput{
			Slug: testutil.WorkspaceSlug(), Name: "Beta", OwnerEmail: newEmail(), OwnerName: tt.ownerName,
		})
		if err != nil {
			t.Fatal(err)
		}
		email := created.Owner.Email
		if _, err = e.invite(t, e.ownerActor(t, inviter), auth.InviteCreateInput{Email: email, Role: command.RoleMember, AllLines: true}); err != nil {
			t.Fatal(err)
		}
		body := e.sent.to(email)[0].Body
		if !strings.Contains(body, "choose your password") {
			t.Errorf("the email to an invitee without a password: %q", body)
		}
		token := tokenOf(t, linkIn(t, body, "https://"))
		if _, err = e.svc.AcceptInvite(t.Context(), inviter.Workspace.ID, token, "too short", tt.given, "192.0.2.1"); !errors.Is(err, command.Invalid(command.CodeInvalidInput, "")) {
			t.Errorf("a short password: %v", err)
		}
		pw := password()
		signed, err := e.svc.AcceptInvite(t.Context(), inviter.Workspace.ID, token, pw, tt.given, "192.0.2.1")
		if err != nil {
			t.Fatal(err)
		}
		if signed.Me.User.ID != created.Owner.ID || signed.Me.User.Name != tt.want || signed.Me.Workspace.ID != inviter.Workspace.ID {
			t.Errorf("signed in as %+v, want name %q", signed.Me.User, tt.want)
		}
		for name, wsID := range map[string]uuid.UUID{"the inviting workspace": inviter.Workspace.ID, "their own workspace": created.Workspace.ID} {
			if _, err := e.svc.Login(t.Context(), wsID, email, pw, "192.0.2.80"); err != nil {
				t.Errorf("sign in to %s: %v", name, err)
			}
		}
		for _, ev := range e.events(t, inviter.Workspace.ID) {
			if ev.Command == "invite.accept" && strings.Contains(string(ev.Arguments), "argon2") {
				t.Errorf("the event holds the hash: %s", ev.Arguments)
			}
		}
		if _, err := e.svc.SetPassword(t.Context(), created.Workspace.ID, tokenOf(t, created.SetPasswordLink), password()); !errors.Is(err, auth.ErrPasswordLinkInvalid) {
			t.Errorf("the set-password link after the password was set by accepting: %v", err)
		}
	}
	if n := e.count(t, "SELECT count(*) FROM events WHERE command = 'invite.accept' AND arguments::text LIKE '%argon2%'"); n != 0 {
		t.Errorf("%d invite.accept events hold a hash", n)
	}
}

// invite.accept as a new user, for an email that got an account between AcceptInvite's lookup and the
// command, is 409 version_conflict (accepting again uses the account): the invite stays pending, no
// user or membership is written, and nothing is logged at error level.
func TestInviteAcceptRaceWithNewAccount(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace(t)
	email, _ := e.addMember(t, e.newWorkspace(t).Workspace.ID, command.RoleMember, nil)
	inv, err := e.invite(t, e.ownerActor(t, w), auth.InviteCreateInput{Email: email, Role: command.RoleMember, AllLines: true})
	if err != nil {
		t.Fatal(err)
	}
	newID := uuid.Must(uuid.NewV7())
	actor := &command.Actor{Kind: command.ActorUser, ID: newID, Workspace: w.Workspace.ID, Role: command.RoleMember, Lines: command.AllLines()}
	err = e.svc.RunInviteAcceptAsNewUser(t.Context(), actor, inv.ID, newID, "$argon2id$not-used")
	if ce, ok := errors.AsType[*command.Error](err); !ok || ce.Kind != command.KindConflict || ce.Code != "version_conflict" {
		t.Fatalf("accept as a new user = %v, want 409 version_conflict", err)
	}
	if n := e.count(t, "SELECT count(*) FROM invites WHERE id = $1 AND accepted_at IS NULL AND revoked_at IS NULL", inv.ID); n != 1 {
		t.Error("the invite is no longer pending")
	}
	if n := e.count(t, "SELECT count(*) FROM users WHERE id = $1", newID); n != 0 {
		t.Error("a second user was created")
	}
	if n := e.count(t, "SELECT count(*) FROM memberships WHERE workspace_id = $1 AND user_id = (SELECT id FROM users WHERE email = $2)", w.Workspace.ID, email); n != 0 {
		t.Error("a membership was created")
	}
	for _, rec := range e.logs.Records() {
		if rec.Level.String() == "ERROR" {
			t.Errorf("error logged: %s", rec.Message)
		}
	}
}

// invite.accept for an existing user who had no password at AcceptInvite's lookup but set one (with
// their set-password or reset link) before the command ran is 409 version_conflict: the password they
// chose is kept, the invite stays pending and no membership is written.
func TestInviteAcceptKeepsPasswordSetMeanwhile(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace(t)
	created, err := workspace.Create(t.Context(), e.store, e.svc, workspace.CreateInput{Slug: testutil.WorkspaceSlug(), Name: "Beta", OwnerEmail: newEmail()})
	if err != nil {
		t.Fatal(err)
	}
	inv, err := e.invite(t, e.ownerActor(t, w), auth.InviteCreateInput{Email: created.Owner.Email, Role: command.RoleMember, AllLines: true})
	if err != nil {
		t.Fatal(err)
	}
	pw := password()
	if _, err = e.svc.SetPassword(t.Context(), created.Workspace.ID, tokenOf(t, created.SetPasswordLink), pw); err != nil {
		t.Fatal(err)
	}
	actor := &command.Actor{Kind: command.ActorUser, ID: created.Owner.ID, Workspace: w.Workspace.ID, Role: command.RoleMember, Lines: command.AllLines()}
	err = e.svc.RunInviteAcceptAsExistingUser(t.Context(), actor, inv.ID, created.Owner.ID, "$argon2id$not-used")
	if ce, ok := errors.AsType[*command.Error](err); !ok || ce.Kind != command.KindConflict || ce.Code != "version_conflict" {
		t.Fatalf("accept over a password set meanwhile = %v, want 409 version_conflict", err)
	}
	if _, err := e.svc.Login(t.Context(), created.Workspace.ID, created.Owner.Email, pw, "192.0.2.81"); err != nil {
		t.Errorf("sign in with the password set meanwhile: %v", err)
	}
	if n := e.count(t, "SELECT count(*) FROM invites WHERE id = $1 AND accepted_at IS NULL", inv.ID); n != 1 {
		t.Error("the invite is no longer pending")
	}
	if n := e.count(t, "SELECT count(*) FROM memberships WHERE workspace_id = $1 AND user_id = $2", w.Workspace.ID, created.Owner.ID); n != 0 {
		t.Error("a membership was created")
	}
}

// R-4.5.13: the invite email tells an invitee who has an account with a password to sign in with it,
// not to choose one; a new invitee is told to choose one.
func TestInviteEmailFitsTheInvitee(t *testing.T) {
	e := newEnv(t)
	a, b := e.newWorkspace(t), e.newWorkspace(t)
	fresh := newEmail()
	for _, email := range []string{a.Owner.Email, fresh} {
		if _, err := e.invite(t, e.ownerActor(t, b), auth.InviteCreateInput{Email: email, Role: command.RoleMember, AllLines: true}); err != nil {
			t.Fatal(err)
		}
	}
	if body := e.sent.to(a.Owner.Email)[0].Body; !strings.Contains(body, "enter your current password") || strings.Contains(body, "choose your password") {
		t.Errorf("to an account holder: %q", body)
	}
	if body := e.sent.to(fresh)[0].Body; !strings.Contains(body, "choose your password") {
		t.Errorf("to a new invitee: %q", body)
	}
}

// R-4.5.10 (A37): the invite email is sent inside invite.create's transaction, so a mail server that
// refuses it fails the command and stores nothing: no invite, no lines, no event. Over REST it is a 500,
// logged once as an error that keeps the reply code and not the invitee's address (E9).
func TestRefusedInviteEmailStoresNothing(t *testing.T) {
	mailer, err := auth.NewSMTPMailer(refusingSMTP(t, "550 5.1.1 {rcpt}: Recipient address rejected"), "no-reply@crm.test")
	if err != nil {
		t.Fatal(err)
	}
	e := newEnv(t, withMailer(mailer))
	w := e.newWorkspace(t)
	owner := e.ownerActor(t, w)
	line := e.newLine(t, owner, "Consulting")
	invitee := newEmail()
	if _, err := e.invite(t, owner, auth.InviteCreateInput{Email: invitee, Role: command.RoleMember, Lines: []uuid.UUID{line}}); err == nil || !strings.Contains(err.Error(), "550") {
		t.Errorf("invite.create with the email refused: %v", err)
	}

	e.logs.ExpectError("command failed")
	oc := e.client(w.host()).login(t, w.Owner.Email, w.ownerPassword)
	r := oc.do(t, http.MethodPost, "/v1/commands/invite.create", map[string]any{"email": invitee, "role": "member", "allLines": false, "businessLines": []uuid.UUID{line}})
	if r.status != http.StatusInternalServerError {
		t.Errorf("over REST: %d %s", r.status, r.raw)
	}
	if rec, ok := e.logs.Find("command failed"); !ok {
		t.Error("no error logged")
	} else if logged := fmt.Sprint(rec.Attrs); !strings.Contains(logged, "550") || strings.Contains(logged, invitee) {
		t.Errorf("logged %s", logged)
	}

	if n := e.count(t, `SELECT count(*) FROM invites WHERE workspace_id = $1`, w.Workspace.ID); n != 0 {
		t.Errorf("%d invites stored", n)
	}
	if n := e.count(t, `SELECT count(*) FROM invite_lines WHERE workspace_id = $1`, w.Workspace.ID); n != 0 {
		t.Errorf("%d invite lines stored", n)
	}
	if evs := commandsOf(e.events(t, w.Workspace.ID)); slices.Contains(evs, "invite.create") {
		t.Errorf("events %v", evs)
	}
}

// Two pending invites to one email can exist (invite.create refuses only current members). Once the
// first is accepted, accepting the second is a clean 409 already_member: no second membership, the
// invite stays pending, no event, nothing logged as an error.
func TestAcceptSecondInviteOfAMember(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace(t)
	owner := e.ownerActor(t, w)
	email, pw := newEmail(), password()
	var tokens []string
	var second auth.Invite
	for range 2 {
		inv, err := e.invite(t, owner, auth.InviteCreateInput{Email: email, Role: command.RoleMember, AllLines: true})
		if err != nil {
			t.Fatal(err)
		}
		second = inv
		msgs := e.sent.to(email)
		tokens = append(tokens, tokenOf(t, linkIn(t, msgs[len(msgs)-1].Body, "https://")))
	}
	if _, err := e.svc.AcceptInvite(t.Context(), w.Workspace.ID, tokens[0], pw, "", "192.0.2.90"); err != nil {
		t.Fatal(err)
	}
	before := e.events(t, w.Workspace.ID)
	if _, err := e.svc.AcceptInvite(t.Context(), w.Workspace.ID, tokens[1], pw, "", "192.0.2.90"); !errors.Is(err, workspace.ErrAlreadyMember) {
		t.Errorf("the second invite: %v", err)
	}
	r := e.client(w.host()).do(t, http.MethodPost, "/v1/auth/invites/accept", map[string]string{"token": tokens[1], "password": pw})
	if r.status != http.StatusConflict || r.code() != "already_member" || len(r.cookies) != 0 {
		t.Errorf("over REST: %d %s", r.status, r.raw)
	}
	if n := e.count(t, `SELECT count(*) FROM memberships m JOIN users u ON u.id = m.user_id WHERE m.workspace_id = $1 AND u.email = $2`, w.Workspace.ID, email); n != 1 {
		t.Errorf("%d memberships, want 1", n)
	}
	if n := e.count(t, `SELECT count(*) FROM invites WHERE id = $1 AND accepted_at IS NULL AND revoked_at IS NULL`, second.ID); n != 1 {
		t.Error("the second invite is no longer pending")
	}
	if after := e.events(t, w.Workspace.ID); len(after) != len(before) {
		t.Errorf("events %v after the refusal, want %v", commandsOf(after), commandsOf(before))
	}
}

// A line break in the inviter's or the workspace's name (names are checked for blankness and length
// only) becomes a space in the subject, so invites and reset links are still sent over SMTP, without
// an error.
func TestLineBreakInNamesStillSendsEmails(t *testing.T) {
	mp := testutil.NewMailpit(t)
	mailer, err := auth.NewSMTPMailer(mp.SMTPURL, "no-reply@crm.test")
	if err != nil {
		t.Fatal(err)
	}
	e := newEnv(t, withMailer(mailer))
	w := e.newWorkspace(t)
	owner := e.ownerActor(t, w)
	if _, err := e.db.Superuser(t).Exec(t.Context(), "UPDATE users SET name = $1 WHERE id = $2", "Olive\nOwner", w.Owner.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.layer.Run(t.Context(), owner, "workspace.rename", workspace.RenameInput{Name: "Acme\r\nLtd"}, command.Options{}); err != nil {
		t.Fatal(err)
	}
	invitee := newEmail()
	if _, err := e.invite(t, owner, auth.InviteCreateInput{Email: invitee, Role: command.RoleMember, AllLines: true}); err != nil {
		t.Fatalf("invite.create: %v", err)
	}
	if got := mp.WaitFor(t, invitee, 1)[0].Subject; got != "Olive Owner invited you to Acme  Ltd" {
		t.Errorf("invite subject %q", got)
	}
	e.svc.RequestReset(t.Context(), w.Workspace.ID, w.Owner.Email, "192.0.2.90")
	e.svc.Wait()
	if got := mp.WaitFor(t, w.Owner.Email, 1)[0].Subject; got != "Reset your password for Acme  Ltd" {
		t.Errorf("reset subject %q", got)
	}
}

// R-4.5.10: the name an invitee gives is at most MaxNameLength characters, counted in characters, not
// bytes; a longer one is refused with invalid_input and writes nothing.
func TestInviteAcceptNameLength(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace(t)
	owner := e.ownerActor(t, w)
	issue := func() (email, token string) {
		t.Helper()
		email = newEmail()
		if _, err := e.invite(t, owner, auth.InviteCreateInput{Email: email, Role: command.RoleMember, AllLines: true}); err != nil {
			t.Fatal(err)
		}
		msgs := e.sent.to(email)
		return email, tokenOf(t, linkIn(t, msgs[len(msgs)-1].Body, "https://"))
	}
	email, token := issue()
	before := len(e.events(t, w.Workspace.ID))
	_, err := e.svc.AcceptInvite(t.Context(), w.Workspace.ID, token, password(), strings.Repeat("ü", auth.MaxNameLength+1), "192.0.2.1")
	var cerr *command.Error
	if !errors.As(err, &cerr) || cerr.Kind != command.KindInvalid || cerr.Code != command.CodeInvalidInput {
		t.Errorf("a name of %d characters: %v", auth.MaxNameLength+1, err)
	}
	if n := e.count(t, "SELECT count(*) FROM users WHERE email = $1", email); n != 0 {
		t.Errorf("%d users written for a refused name", n)
	}
	if after := len(e.events(t, w.Workspace.ID)); after != before {
		t.Errorf("%d events written for a refused name", after-before)
	}

	name := strings.Repeat("ü", auth.MaxNameLength)
	signed, err := e.svc.AcceptInvite(t.Context(), w.Workspace.ID, token, password(), name, "192.0.2.1")
	if err != nil {
		t.Fatalf("a name of exactly %d characters: %v", auth.MaxNameLength, err)
	}
	if signed.Me.User.Name != name {
		t.Errorf("name %q", signed.Me.User.Name)
	}
}
