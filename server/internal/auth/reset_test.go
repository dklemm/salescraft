package auth_test

import (
	"context"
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

// R-4.5.15: a reset request answers the same for every email (202, empty body): a member of the
// workspace gets a link by email; an unknown email, and a user of another workspace, get nothing.
func TestResetNoEnumeration(t *testing.T) {
	mp := testutil.NewMailpit(t)
	mailer, err := auth.NewSMTPMailer(mp.SMTPURL, "no-reply@crm.test")
	if err != nil {
		t.Fatal(err)
	}
	e := newEnv(t, withMailer(mailer))
	w, other := e.newWorkspace(t), e.newWorkspace(t)
	unknown := newEmail()
	var answers []string
	for _, email := range []string{w.Owner.Email, unknown, other.Owner.Email} {
		r := e.client(w.host()).do(t, http.MethodPost, "/v1/auth/password-reset/request", map[string]string{"email": email})
		answers = append(answers, r.raw)
		if r.status != http.StatusAccepted || r.raw != "" || len(r.cookies) != 0 {
			t.Errorf("request for %s: %d %q", email, r.status, r.raw)
		}
	}
	e.svc.Wait()
	mails := mp.WaitFor(t, w.Owner.Email, 1)
	if mails[0].Subject != "Reset your password for Acme" || !strings.Contains(mails[0].Text, "https://"+w.host()+auth.ResetPasswordPath+"#token=") {
		t.Errorf("mail %q: %s", mails[0].Subject, mails[0].Text)
	}
	if answers[0] != answers[1] || answers[1] != answers[2] {
		t.Errorf("the answers differ: %q", answers)
	}
	if n := len(mp.Messages(t, unknown)) + len(mp.Messages(t, other.Owner.Email)); n != 0 {
		t.Errorf("%d emails to an unknown email or a user of another workspace", n)
	}
	if n := e.count(t, "SELECT count(*) FROM password_tokens WHERE purpose = 'reset'"); n != 1 {
		t.Errorf("%d reset links stored, want 1", n)
	}
	if got := commandsOf(e.events(t, w.Workspace.ID)); !slices.Contains(got, "password_reset.request") {
		t.Errorf("events %v", got)
	}
	// Past the per-email limit the answer is still 202, and nothing more is sent.
	for range auth.ResetPerEmail.Max {
		e.svc.RequestReset(t.Context(), w.Workspace.ID, w.Owner.Email, "192.0.2.30")
	}
	e.svc.Wait()
	if got := len(e.sentReset(t)); got != auth.ResetPerEmail.Max {
		t.Errorf("%d reset links after %d more requests, want %d", got, auth.ResetPerEmail.Max, auth.ResetPerEmail.Max)
	}
}

// R-4.5.7: reset requests are limited per client address too: past ResetPerIP.Max requests one
// address triggers no more links, whatever the email; another address still does.
func TestResetPerAddressLimit(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace(t)
	emails := make([]string, auth.ResetPerIP.Max+2)
	for i := range emails {
		emails[i], _ = e.addMember(t, w.Workspace.ID, command.RoleMember, nil)
	}
	for _, email := range emails[:auth.ResetPerIP.Max+1] {
		e.svc.RequestReset(t.Context(), w.Workspace.ID, email, "192.0.2.50")
	}
	e.svc.Wait()
	if got := len(e.sentReset(t)); got != auth.ResetPerIP.Max {
		t.Errorf("%d reset links after %d requests from one address, want %d", got, auth.ResetPerIP.Max+1, auth.ResetPerIP.Max)
	}
	e.svc.RequestReset(t.Context(), w.Workspace.ID, emails[len(emails)-1], "192.0.2.51")
	e.svc.Wait()
	if got := len(e.sentReset(t)); got != auth.ResetPerIP.Max+1 {
		t.Errorf("%d reset links after a request from another address, want %d", got, auth.ResetPerIP.Max+1)
	}
}

// sentReset lists the reset links stored.
func (e *env) sentReset(t *testing.T) []string {
	t.Helper()
	rows, err := e.db.Superuser(t).Query(t.Context(), "SELECT id::text FROM password_tokens WHERE purpose = 'reset'")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	return ids
}

// R-4.5.16: a reset link sets a new password once, within an hour; every other session of the user, in
// every workspace, ends; the old password stops working and the new one works.
func TestResetLinkWorksOnce(t *testing.T) {
	e := newEnv(t)
	w, other := e.newWorkspace(t), e.newWorkspace(t)
	email, oldPW := e.addMember(t, w.Workspace.ID, command.RoleMember, nil)
	if _, err := e.invite(t, e.ownerActor(t, other), auth.InviteCreateInput{Email: email, Role: command.RoleMember, AllLines: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.AcceptInvite(t.Context(), other.Workspace.ID, tokenOf(t, linkIn(t, e.sent.to(email)[0].Body, "https://")), oldPW, "", "192.0.2.1"); err != nil {
		t.Fatal(err)
	}
	here := e.client(w.host()).login(t, email, oldPW)
	there := e.client(other.host()).login(t, email, oldPW)

	e.svc.RequestReset(t.Context(), w.Workspace.ID, email, "192.0.2.40")
	e.svc.Wait()
	msgs := e.sent.to(email)
	link := linkIn(t, msgs[len(msgs)-1].Body, "https://"+w.host()+auth.ResetPasswordPath+"#token=")
	newPW := password()
	c := e.client(w.host())
	r := c.do(t, http.MethodPost, "/v1/auth/password-reset/confirm", map[string]string{"token": tokenOf(t, link), "password": newPW})
	c.keep(t, r)

	for name, cl := range map[string]*client{"this workspace": here, "another workspace": there} {
		if old := cl.do(t, http.MethodGet, "/v1/auth/me", nil); old.status != http.StatusUnauthorized {
			t.Errorf("the old session in %s: %d", name, old.status)
		}
	}
	if me := c.do(t, http.MethodGet, "/v1/auth/me", nil); me.status != http.StatusOK {
		t.Errorf("the new session: %d %s", me.status, me.raw)
	}
	if _, err := e.svc.Login(t.Context(), w.Workspace.ID, email, oldPW, "192.0.2.41"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Errorf("the old password: %v", err)
	}
	if _, err := e.svc.Login(t.Context(), other.Workspace.ID, email, newPW, "192.0.2.41"); err != nil {
		t.Errorf("the new password in the other workspace: %v", err)
	}
	r = e.client(w.host()).do(t, http.MethodPost, "/v1/auth/password-reset/confirm", map[string]string{"token": tokenOf(t, link), "password": password()})
	if r.status != http.StatusNotFound || r.code() != "password_link_invalid" {
		t.Errorf("second use: %d %s", r.status, r.raw)
	}
	if got := commandsOf(e.events(t, w.Workspace.ID)); !slices.Contains(got, "password.set") {
		t.Errorf("events %v", got)
	}

	// A link expires after an hour, and works only on its own workspace.
	e.svc.RequestReset(t.Context(), w.Workspace.ID, email, "192.0.2.42")
	e.svc.Wait()
	msgs = e.sent.to(email)
	token := tokenOf(t, linkIn(t, msgs[len(msgs)-1].Body, "https://"))
	if _, err := e.svc.SetPassword(t.Context(), other.Workspace.ID, token, password()); !errors.Is(err, auth.ErrPasswordLinkInvalid) {
		t.Errorf("on another workspace: %v", err)
	}
	if _, err := e.svc.SetPassword(t.Context(), w.Workspace.ID, token, "too short"); !errors.Is(err, command.Invalid(command.CodeInvalidInput, "")) {
		t.Errorf("a short password: %v", err)
	}
	e.clock.Advance(auth.ResetLifetime)
	if _, err := e.svc.SetPassword(t.Context(), w.Workspace.ID, token, password()); !errors.Is(err, auth.ErrPasswordLinkInvalid) {
		t.Errorf("after an hour: %v", err)
	}
}

// R-3.1.1, R-4.5.17: the first owner's set-password link from crmd admin create-workspace points to
// the workspace's host, lasts 7 days (well past a reset link's hour), sets the password once, and signs
// them in; it is never in the event log.
func TestSetPasswordLink(t *testing.T) {
	e := newEnv(t)
	out, err := workspace.Create(t.Context(), e.store, e.svc, workspace.CreateInput{Slug: testutil.WorkspaceSlug(), Name: "Acme", OwnerEmail: newEmail()})
	if err != nil {
		t.Fatal(err)
	}
	e.clock.Advance(auth.ResetLifetime + time.Minute) // R-3.1.1: a set-password link outlives a reset link
	prefix := "https://" + out.Workspace.Slug + "." + baseDomain + auth.SetPasswordPath + "#token="
	if !strings.HasPrefix(out.SetPasswordLink, prefix) {
		t.Fatalf("link %q", out.SetPasswordLink)
	}
	token := tokenOf(t, out.SetPasswordLink)
	if n := e.count(t, "SELECT count(*) FROM events WHERE result::text LIKE '%' || $1 || '%'", token); n != 0 {
		t.Error("the link reached the event log")
	}
	pw := password()
	signed, err := e.svc.SetPassword(t.Context(), out.Workspace.ID, token, pw)
	if err != nil || signed.Me.Role != command.RoleOwner {
		t.Fatalf("set the password: %+v, %v", signed.Me, err)
	}
	if _, err := e.svc.SetPassword(t.Context(), out.Workspace.ID, token, pw); !errors.Is(err, auth.ErrPasswordLinkInvalid) {
		t.Errorf("second use: %v", err)
	}
	e.clock.Advance(auth.SetPasswordLifetime + time.Second)
	if _, err := e.svc.Login(t.Context(), out.Workspace.ID, out.Owner.Email, pw, "192.0.2.50"); err != nil {
		t.Errorf("sign in: %v", err)
	}
}

// R-3.1.1: a set-password link works until its 7 days are up and not after.
func TestSetPasswordLinkLifetime(t *testing.T) {
	if auth.SetPasswordLifetime != 7*24*time.Hour {
		t.Errorf("SetPasswordLifetime = %v, want 7 days", auth.SetPasswordLifetime)
	}
	e := newEnv(t)
	links := make([]workspace.CreateOutput, 2)
	for i := range links {
		out, err := workspace.Create(t.Context(), e.store, e.svc, workspace.CreateInput{Slug: testutil.WorkspaceSlug(), Name: "Acme", OwnerEmail: newEmail()})
		if err != nil {
			t.Fatal(err)
		}
		links[i] = out
	}
	e.clock.Advance(auth.SetPasswordLifetime - time.Second)
	if _, err := e.svc.SetPassword(t.Context(), links[0].Workspace.ID, tokenOf(t, links[0].SetPasswordLink), password()); err != nil {
		t.Errorf("a second before 7 days: %v", err)
	}
	e.clock.Advance(time.Second)
	if _, err := e.svc.SetPassword(t.Context(), links[1].Workspace.ID, tokenOf(t, links[1].SetPasswordLink), password()); !errors.Is(err, auth.ErrPasswordLinkInvalid) {
		t.Errorf("after 7 days: %v", err)
	}
}

// A password change ends every one-time password link issued before it, whichever way the password
// changed and whichever workspace the link belongs to: the first owner's 7-day set-password link stops
// working once they reset their password with a reset link, and a second reset link stops working once
// the first is used (OWASP Forgot Password Cheat Sheet: outstanding tokens are invalidated).
func TestPasswordChangeEndsEarlierLinks(t *testing.T) {
	e := newEnv(t)
	out, err := workspace.Create(t.Context(), e.store, e.svc, workspace.CreateInput{Slug: testutil.WorkspaceSlug(), Name: "Acme", OwnerEmail: newEmail()})
	if err != nil {
		t.Fatal(err)
	}
	setToken := tokenOf(t, out.SetPasswordLink)
	resetLink := func(ip string) string {
		t.Helper()
		e.svc.RequestReset(t.Context(), out.Workspace.ID, out.Owner.Email, ip)
		e.svc.Wait()
		msgs := e.sent.to(out.Owner.Email)
		return tokenOf(t, linkIn(t, msgs[len(msgs)-1].Body, "https://"))
	}
	first, second := resetLink("192.0.2.60"), resetLink("192.0.2.61")
	pw := password()
	if _, err := e.svc.SetPassword(t.Context(), out.Workspace.ID, first, pw); err != nil {
		t.Fatalf("reset with the first link: %v", err)
	}
	for name, token := range map[string]string{"the set-password link": setToken, "the second reset link": second} {
		r := e.client(out.Workspace.Slug+"."+baseDomain).do(t, http.MethodPost, "/v1/auth/password-reset/confirm",
			map[string]string{"token": token, "password": password()})
		if r.status != http.StatusNotFound || r.code() != "password_link_invalid" {
			t.Errorf("%s after the password changed: %d %s", name, r.status, r.raw)
		}
	}
	if _, err := e.svc.Login(t.Context(), out.Workspace.ID, out.Owner.Email, pw, "192.0.2.62"); err != nil {
		t.Errorf("the password set with the first link: %v", err)
	}
	// A link issued after the change works.
	if _, err := e.svc.SetPassword(t.Context(), out.Workspace.ID, resetLink("192.0.2.63"), password()); err != nil {
		t.Errorf("a link issued after the change: %v", err)
	}
}

// password.set itself refuses a link whose password version is stale (the password changed between
// the link's lookup and the command), and changes nothing.
func TestPasswordSetRefusesStaleLink(t *testing.T) {
	e := newEnv(t)
	out, err := workspace.Create(t.Context(), e.store, e.svc, workspace.CreateInput{Slug: testutil.WorkspaceSlug(), Name: "Acme", OwnerEmail: newEmail()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.db.Superuser(t).Exec(t.Context(), "UPDATE users SET password_version = password_version + 1 WHERE id = $1", out.Owner.ID); err != nil {
		t.Fatal(err)
	}
	var tokenID uuid.UUID
	if err = e.db.Superuser(t).QueryRow(t.Context(), "SELECT id FROM password_tokens WHERE user_id = $1", out.Owner.ID).Scan(&tokenID); err != nil {
		t.Fatal(err)
	}
	actor, err := workspace.ActorFor(t.Context(), e.store, out.Workspace.ID, out.Owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svc.RunPasswordSet(t.Context(), actor, tokenID, "$argon2id$not-used"); !errors.Is(err, auth.ErrPasswordLinkInvalid) {
		t.Errorf("password.set with a stale link: %v", err)
	}
	if n := e.count(t, "SELECT count(*) FROM users WHERE id = $1 AND password_hash IS NULL", out.Owner.ID); n != 1 {
		t.Error("the password was set")
	}
}

// E9: a mail server's refusal usually quotes the recipient ("550 5.1.1 <jane@example.com>: ..."). The
// error logged when a reset link cannot be sent keeps the status code and never the address.
func TestRefusedResetEmailLogsNoAddress(t *testing.T) {
	mailer, err := auth.NewSMTPMailer(refusingSMTP(t, "550 5.1.1 {rcpt}: Recipient address rejected"), "no-reply@crm.test")
	if err != nil {
		t.Fatal(err)
	}
	e2 := newEnv(t, withMailer(mailer))
	w := e2.newWorkspace(t)
	e2.logs.ExpectError("password reset email failed")
	e2.svc.RequestReset(t.Context(), w.Workspace.ID, w.Owner.Email, "192.0.2.70")
	e2.svc.Wait()
	rec, ok := e2.logs.Find("password reset email failed")
	if !ok {
		t.Fatal("no error logged")
	}
	logged := fmt.Sprint(rec.Attrs)
	if !strings.Contains(logged, "550") || strings.Contains(logged, w.Owner.Email) || strings.Contains(logged, "Recipient address rejected") {
		t.Errorf("logged %s", logged)
	}
}

// R-4.5.5: a removed person's access ends, including through a reset link they asked for before the
// removal: the link no longer sets a password or starts a session in the workspace.
func TestResetLinkOfRemovedMember(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace(t)
	email, _ := e.addMember(t, w.Workspace.ID, command.RoleMember, nil)
	user, _ := e.userID(t, email)
	e.svc.RequestReset(t.Context(), w.Workspace.ID, email, "192.0.2.80")
	e.svc.Wait()
	msgs := e.sent.to(email)
	if len(msgs) != 1 {
		t.Fatalf("%d reset emails", len(msgs))
	}
	token := tokenOf(t, linkIn(t, msgs[0].Body, "https://"))
	var before string
	if err := e.db.Superuser(t).QueryRow(t.Context(), `SELECT password_hash FROM users WHERE id = $1`, user).Scan(&before); err != nil {
		t.Fatal(err)
	}
	if _, err := e.layer.Run(t.Context(), e.ownerActor(t, w), "membership.remove", workspace.RemoveMembershipInput{MembershipID: membershipOf(t, e, w.Workspace.ID, email)}, command.Options{}); err != nil {
		t.Fatalf("remove: %v", err)
	}

	if _, err := e.svc.SetPassword(t.Context(), w.Workspace.ID, token, password()); !errors.Is(err, auth.ErrPasswordLinkInvalid) {
		t.Errorf("the link after the removal: %v", err)
	}
	r := e.client(w.host()).do(t, http.MethodPost, "/v1/auth/password-reset/confirm", map[string]string{"token": token, "password": password()})
	if r.status != http.StatusNotFound || r.code() != "password_link_invalid" || len(r.cookies) != 0 {
		t.Errorf("over REST: %d %s", r.status, r.raw)
	}
	if n := e.count(t, `SELECT count(*) FROM sessions WHERE user_id = $1`, user); n != 0 {
		t.Errorf("%d sessions of the removed member, want none", n)
	}
	if n := e.count(t, `SELECT count(*) FROM users WHERE id = $1 AND password_hash = $2`, user, before); n != 1 {
		t.Error("the removed member's password changed")
	}
}

// blockingMailer is a mailer whose sends take until release is closed; they are then recorded.
type blockingMailer struct {
	release chan struct{}
	recorder
}

func (m *blockingMailer) Send(ctx context.Context, msg auth.Message) error {
	<-m.release
	return m.recorder.Send(ctx, msg)
}

// WaitContext waits for the reset emails still being sent (crmd calls it at shutdown, before the store
// closes), or gives up when its context ends.
func TestWaitContextWaitsForResetEmails(t *testing.T) {
	mailer := &blockingMailer{release: make(chan struct{})}
	e := newEnv(t, withMailer(mailer))
	w := e.newWorkspace(t)
	e.svc.RequestReset(t.Context(), w.Workspace.ID, w.Owner.Email, "192.0.2.92")
	short, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if e.svc.WaitContext(short) {
		t.Error("WaitContext reported the email sent while it was still being sent")
	}
	close(mailer.release)
	if !e.svc.WaitContext(t.Context()) {
		t.Fatal("WaitContext gave up")
	}
	if n := len(mailer.to(w.Owner.Email)); n != 1 {
		t.Errorf("%d reset emails sent, want 1", n)
	}
}
