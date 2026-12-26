package auth_test

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/auth"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/testutil"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// R-4.5.3: the session cookie is HttpOnly, SameSite=Lax, for the whole host (no Domain), lives as long
// as the session, and is Secure with the __Host- prefix over HTTPS; the CSRF cookie is the same but
// readable by the page.
func TestCookieFlags(t *testing.T) {
	now := time.Now()
	expires := now.Add(auth.SessionLifetime)
	for _, secure := range []bool{true, false} {
		c := auth.Cookies{Secure: secure}
		prefix := ""
		if secure {
			prefix = "__Host-"
		}
		s, x := c.Session("tok", expires, now), c.CSRF("csrf", expires, now)
		if s.Name != prefix+"crm_session" || !s.HttpOnly || s.Secure != secure || s.SameSite != http.SameSiteLaxMode ||
			s.Path != "/" || s.Domain != "" || s.MaxAge != int(auth.SessionLifetime/time.Second) {
			t.Errorf("secure %v: session cookie %+v", secure, s)
		}
		if x.Name != prefix+"crm_csrf" || x.HttpOnly || x.Secure != secure || x.SameSite != http.SameSiteLaxMode || x.Path != "/" || x.Domain != "" {
			t.Errorf("secure %v: CSRF cookie %+v", secure, x)
		}
		for _, cl := range c.Clear() {
			if cl.MaxAge >= 0 || cl.Secure != secure {
				t.Errorf("secure %v: clearing cookie %+v", secure, cl)
			}
		}
	}
	// Hosted workspaces are served over HTTPS; self-hosted ones as their public URL says.
	for _, tt := range []struct {
		o    auth.Origins
		want bool
	}{
		{auth.Origins{BaseDomain: "crm.example.com"}, true},
		{auth.Origins{SingleWorkspace: "acme", PublicURL: "https://crm.example.com"}, true},
		{auth.Origins{SingleWorkspace: "acme", PublicURL: "http://localhost:8080"}, false},
	} {
		if got := tt.o.Secure(); got != tt.want {
			t.Errorf("%+v Secure = %v", tt.o, got)
		}
	}
}

// A session token is 256 random bits as unpadded base64url; ParseToken accepts exactly that spelling.
func TestParseToken(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		raw := rapid.SliceOfN(rapid.Byte(), 32, 32).Draw(t, "raw")
		tok := base64.RawURLEncoding.EncodeToString(raw)
		if _, ok := auth.ParseToken(tok); !ok {
			t.Fatalf("token %q refused", tok)
		}
		other := rapid.SliceOfN(rapid.Byte(), 0, 64).Filter(func(b []byte) bool { return len(b) != 32 }).Draw(t, "other")
		for _, s := range []string{base64.RawURLEncoding.EncodeToString(other), base64.URLEncoding.EncodeToString(raw), base64.StdEncoding.EncodeToString(raw), tok + " "} {
			if _, ok := auth.ParseToken(s); ok && s != tok {
				t.Fatalf("%q accepted", s)
			}
		}
	})
}

// R-4.5.3: reading the session cookie from any Cookie header never panics, and yields only a
// well-formed token from a cookie of the session cookie's name.
func FuzzSessionCookie(f *testing.F) {
	good := strings.Repeat("A", 43)
	f.Add("crm_session=" + good)
	f.Add("__Host-crm_session=" + good + "; crm_session=x")
	f.Add("crm_session=\"" + good + "\"")
	f.Add("a=b; crm_session=; crm_session=" + good)
	f.Add(";;;=;crm_session")
	f.Fuzz(func(t *testing.T, header string) {
		for _, secure := range []bool{true, false} {
			c := auth.Cookies{Secure: secure}
			r := &http.Request{Header: http.Header{"Cookie": {header}}}
			tok, ok := c.SessionToken(r)
			if !ok {
				if tok != "" {
					t.Fatalf("no token but %q", tok)
				}
				continue
			}
			if _, valid := auth.ParseToken(tok); !valid {
				t.Fatalf("SessionToken(%q) = %q, not a token", header, tok)
			}
			if !strings.Contains(header, c.SessionName()) || !strings.Contains(header, tok) {
				t.Fatalf("SessionToken(%q) = %q from elsewhere", header, tok)
			}
		}
	})
}

// R-4.5.4: a session lives 30 days after it was last seen. Using it slides the expiry (written at most
// every few minutes); an unused session expires; signing out ends it at once.
func TestSessionExpiryAndSliding(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace(t)
	signed, err := e.svc.Login(t.Context(), w.Workspace.ID, w.Owner.Email, w.ownerPassword, "192.0.2.1")
	if err != nil {
		t.Fatal(err)
	}
	if want := e.clock.Now().Add(auth.SessionLifetime); !signed.Session.ExpiresAt.Equal(want) {
		t.Errorf("expires %v, want %v", signed.Session.ExpiresAt, want)
	}
	auth1 := func() (auth.Session, error) {
		s, _, aerr := e.svc.Authenticate(t.Context(), w.Workspace.ID, signed.Token)
		return s, aerr
	}

	// Within a few minutes: valid, the expiry unchanged (no write).
	e.clock.Advance(time.Minute)
	s, err := auth1()
	if err != nil || !s.ExpiresAt.Equal(signed.Session.ExpiresAt) {
		t.Fatalf("after a minute: %+v, %v", s, err)
	}
	// After 29 days: still valid, and the expiry slides to 30 days from now.
	e.clock.Advance(29 * 24 * time.Hour)
	s, err = auth1()
	if want := e.clock.Now().Add(auth.SessionLifetime); err != nil || !s.ExpiresAt.Equal(want) {
		t.Fatalf("after 29 days: %+v, %v; want expiry %v", s, err, want)
	}
	// 29 more days unused: still valid, past the first expiry.
	e.clock.Advance(29 * 24 * time.Hour)
	if _, err = auth1(); err != nil {
		t.Fatalf("within 30 days of last use: %v", err)
	}
	// 31 days unused: expired.
	e.clock.Advance(31 * 24 * time.Hour)
	if _, err = auth1(); !errors.Is(err, command.ErrUnauthenticated) {
		t.Fatalf("31 days after last use: %v, want unauthenticated", err)
	}

	// Signing out ends the session.
	signed, err = e.svc.Login(t.Context(), w.Workspace.ID, w.Owner.Email, w.ownerPassword, "192.0.2.1")
	if err != nil {
		t.Fatal(err)
	}
	sess, actor, err := e.svc.Authenticate(t.Context(), w.Workspace.ID, signed.Token)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Logout(t.Context(), actor, &sess); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.svc.Authenticate(t.Context(), w.Workspace.ID, signed.Token); !errors.Is(err, command.ErrUnauthenticated) {
		t.Fatalf("after sign-out: %v", err)
	}
	// The token itself is never stored, only its hash.
	if n := e.count(t, "SELECT count(*) FROM sessions WHERE convert_from(token_hash, 'SQL_ASCII') LIKE '%' || $1 || '%'", signed.Token[:20]); n != 0 {
		t.Error("a session token is stored in clear")
	}
}

// R-4.5.5: a session belongs to the workspace it was made in: the same user's session of workspace A
// is refused on workspace B, also over REST with B's host; and a session whose user was removed from
// the workspace is refused.
func TestSessionOfAnotherWorkspaceIsRejected(t *testing.T) {
	e := newEnv(t)
	a, b := e.newWorkspace(t), e.newWorkspace(t)
	// A's owner is a member of B too.
	err := e.store.WithTenant(t.Context(), b.Workspace.ID, func(q *db.Queries, _ pgx.Tx) error {
		return e.join(t, q, b.Workspace.ID, a.Owner.ID, command.RoleMember, nil)
	})
	if err != nil {
		t.Fatal(err)
	}
	signed, err := e.svc.Login(t.Context(), a.Workspace.ID, a.Owner.Email, a.ownerPassword, "192.0.2.1")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.svc.Authenticate(t.Context(), b.Workspace.ID, signed.Token); !errors.Is(err, command.ErrUnauthenticated) {
		t.Errorf("A's session on B: %v", err)
	}
	inA := e.client(a.host()).login(t, a.Owner.Email, a.ownerPassword)
	inB := &client{e: e, host: b.host(), session: inA.session, csrf: inA.csrf}
	if r := inB.do(t, http.MethodGet, "/v1/auth/me", nil); r.status != http.StatusUnauthorized || r.code() != "unauthenticated" {
		t.Errorf("A's cookie on B's host: %d %s", r.status, r.raw)
	}
	if r := inA.do(t, http.MethodGet, "/v1/auth/me", nil); r.status != http.StatusOK {
		t.Errorf("A's cookie on A's host: %d %s", r.status, r.raw)
	}
	// A member who is removed loses their sessions at once.
	email, pw := e.addMember(t, a.Workspace.ID, command.RoleMember, nil)
	m := e.client(a.host()).login(t, email, pw)
	owner := e.client(a.host()).login(t, a.Owner.Email, a.ownerPassword)
	me := m.do(t, http.MethodGet, "/v1/auth/me", nil)
	if me.status != http.StatusOK {
		t.Fatalf("me: %d %s", me.status, me.raw)
	}
	members := owner.do(t, http.MethodPost, "/v1/commands/membership.remove", map[string]any{"membershipId": membershipOf(t, e, a.Workspace.ID, email)})
	if members.status != http.StatusOK {
		t.Fatalf("remove: %d %s", members.status, members.raw)
	}
	if r := m.do(t, http.MethodGet, "/v1/auth/me", nil); r.status != http.StatusUnauthorized {
		t.Errorf("a removed member's session: %d %s", r.status, r.raw)
	}
}

// Regression: removing a member deleted none of their sessions, and every request with the old cookie
// slid it further, so it signed them in again once they were added back (R-4.5.5).
func TestRemovedMemberSessionStaysDeadAfterReadding(t *testing.T) {
	e := newEnv(t)
	a, b := e.newWorkspace(t), e.newWorkspace(t)
	email, pw := e.addMember(t, a.Workspace.ID, command.RoleMember, nil)
	var user uuid.UUID
	if err := e.db.Superuser(t).QueryRow(t.Context(), `SELECT id FROM users WHERE email = $1`, email).Scan(&user); err != nil {
		t.Fatal(err)
	}
	err := e.store.WithTenant(t.Context(), b.Workspace.ID, func(q *db.Queries, _ pgx.Tx) error {
		return e.join(t, q, b.Workspace.ID, user, command.RoleMember, nil)
	})
	if err != nil {
		t.Fatal(err)
	}
	m := e.client(a.host()).login(t, email, pw)
	inB := e.client(b.host()).login(t, email, pw)
	owner := e.client(a.host()).login(t, a.Owner.Email, a.ownerPassword)
	if r := owner.do(t, http.MethodPost, "/v1/commands/membership.remove", map[string]any{"membershipId": membershipOf(t, e, a.Workspace.ID, email)}); r.status != http.StatusOK {
		t.Fatalf("remove: %d %s", r.status, r.raw)
	}
	if n := e.count(t, `SELECT count(*) FROM sessions WHERE user_id = $1 AND workspace_id = $2`, user, a.Workspace.ID); n != 0 {
		t.Errorf("sessions in the workspace after the removal: %d, want 0", n)
	}
	e.clock.Advance(time.Hour) // past the touch interval: a request with the old cookie would slide it
	if r := m.do(t, http.MethodGet, "/v1/auth/me", nil); r.status != http.StatusUnauthorized {
		t.Errorf("a removed member's session: %d %s", r.status, r.raw)
	}
	err = e.store.WithTenant(t.Context(), a.Workspace.ID, func(q *db.Queries, _ pgx.Tx) error {
		return e.join(t, q, a.Workspace.ID, user, command.RoleAdmin, nil)
	})
	if err != nil {
		t.Fatal(err)
	}
	if r := m.do(t, http.MethodGet, "/v1/auth/me", nil); r.status != http.StatusUnauthorized {
		t.Errorf("the old session after the member is added again: %d %s", r.status, r.raw)
	}
	if r := inB.do(t, http.MethodGet, "/v1/auth/me", nil); r.status != http.StatusOK {
		t.Errorf("their session in another workspace: %d %s", r.status, r.raw)
	}
}

// Regression: Authenticate slid the expiry of a session whose user was no longer a member.
func TestNonMemberSessionDoesNotSlide(t *testing.T) {
	e := newEnv(t)
	a := e.newWorkspace(t)
	email, pw := e.addMember(t, a.Workspace.ID, command.RoleMember, nil)
	signed, err := e.svc.Login(t.Context(), a.Workspace.ID, email, pw, "192.0.2.1")
	if err != nil {
		t.Fatal(err)
	}
	// The membership disappears without membership.remove (which would end the session too).
	if _, err := e.db.Superuser(t).Exec(t.Context(), `DELETE FROM memberships WHERE user_id = $1`, signed.Me.User.ID); err != nil {
		t.Fatal(err)
	}
	e.clock.Advance(time.Hour)
	if _, _, err := e.svc.Authenticate(t.Context(), a.Workspace.ID, signed.Token); !errors.Is(err, command.ErrUnauthenticated) {
		t.Fatalf("a non-member's session: %v", err)
	}
	var expires time.Time
	if err := e.db.Superuser(t).QueryRow(t.Context(), `SELECT expires_at FROM sessions WHERE id = $1`, signed.Session.ID).Scan(&expires); err != nil {
		t.Fatal(err)
	}
	if !expires.Equal(signed.Session.ExpiresAt) {
		t.Errorf("expires_at = %v, want it unchanged at %v", expires, signed.Session.ExpiresAt)
	}
}

// Regression: a session that ended between Authenticate's read and its touch (signed out in another
// tab, a password reset, the member removed) answered 500 with an error log; it is 401 (R-4.5.4), an
// expected outcome that is not logged as an error.
func TestSessionEndedDuringTheRequest(t *testing.T) {
	e := newEnv(t)
	a := e.newWorkspace(t)
	email, pw := e.addMember(t, a.Workspace.ID, command.RoleMember, nil)
	c := e.client(a.host()).login(t, email, pw)
	// The touch finds no row, as it does when another transaction deleted the session after the read.
	su := e.db.Superuser(t)
	if _, err := su.Exec(t.Context(), `
		CREATE FUNCTION skip_update() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN RETURN NULL; END';
		CREATE TRIGGER session_gone BEFORE UPDATE ON sessions FOR EACH ROW EXECUTE FUNCTION skip_update()`); err != nil {
		t.Fatal(err)
	}
	e.clock.Advance(time.Hour)
	if r := c.do(t, http.MethodGet, "/v1/auth/me", nil); r.status != http.StatusUnauthorized || r.body["code"] != "unauthenticated" {
		t.Errorf("a session that ended during the request: %d %s", r.status, r.raw)
	}
}

// membershipOf is the membership id of the user with this email in the workspace.
func membershipOf(t *testing.T, e *env, wsID uuid.UUID, email string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	err := e.db.Superuser(t).QueryRow(t.Context(), `SELECT m.id FROM memberships m JOIN users u ON u.id = m.user_id
		WHERE m.workspace_id = $1 AND u.email = $2`, wsID, email).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// R-4.5.6: signing in over REST sets the cookies and answers who is signed in; it is an event in the
// workspace. A wrong password, an unknown email and a user of another workspace get the same 401
// invalid_credentials, and none of them is logged as an error.
func TestLogin(t *testing.T) {
	e := newEnv(t)
	w, other := e.newWorkspace(t), e.newWorkspace(t)
	c := e.client(w.host())
	r := c.do(t, http.MethodPost, "/v1/auth/login", map[string]string{"email": strings.ToUpper(w.Owner.Email), "password": w.ownerPassword})
	if r.status != http.StatusOK || r.header.Get("Cache-Control") != "no-store" {
		t.Fatalf("login: %d %s", r.status, r.raw)
	}
	user, _ := r.body["user"].(map[string]any)
	access, _ := r.body["access"].(map[string]any)
	if user["email"] != w.Owner.Email || r.body["role"] != "owner" || access["allLines"] != true || r.body["csrfToken"] == "" {
		t.Errorf("login body %s", r.raw)
	}
	var names []string
	for _, ck := range r.cookies {
		names = append(names, ck.Name)
		if ck.Name == "__Host-crm_session" && (!ck.HttpOnly || !ck.Secure || ck.SameSite != http.SameSiteLaxMode || ck.Path != "/" || ck.Domain != "") {
			t.Errorf("session cookie %+v", ck)
		}
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"__Host-crm_csrf", "__Host-crm_session"}) { // hosted workspaces are served over HTTPS
		t.Errorf("cookies %v", names)
	}
	if got := commandsOf(e.events(t, w.Workspace.ID)); got[len(got)-1] != "session.create" {
		t.Errorf("events %v, want a session.create last", got)
	}

	for name, body := range map[string]map[string]string{
		"wrong password":                {"email": w.Owner.Email, "password": "not the password at all"},
		"unknown email":                 {"email": newEmail(), "password": w.ownerPassword},
		"other workspace":               {"email": other.Owner.Email, "password": other.ownerPassword},
		"unknown email, empty password": {"email": w.Owner.Email + "x", "password": ""}, // a user without a password: TestLoginWithoutPassword
		"long password":                 {"email": w.Owner.Email, "password": strings.Repeat("p", 128)},
		"malformed email":               {"email": "no at sign", "password": w.ownerPassword},
	} {
		r := e.client(w.host()).do(t, http.MethodPost, "/v1/auth/login", body)
		if r.status != http.StatusUnauthorized || r.code() != "invalid_credentials" || len(r.cookies) != 0 {
			t.Errorf("%s: %d %s", name, r.status, r.raw)
		}
	}
	for _, rec := range e.logs.Records() {
		if rec.Level >= 0 { // info and above: a failed sign-in logs nothing
			t.Errorf("log line %q %v", rec.Message, rec.Attrs)
		}
	}
	// A host that names no workspace.
	if r := e.client("nowhere."+baseDomain).do(t, http.MethodPost, "/v1/auth/login", map[string]string{"email": w.Owner.Email, "password": w.ownerPassword}); r.status != http.StatusNotFound || r.code() != "workspace_not_found" {
		t.Errorf("unknown workspace: %d %s", r.status, r.raw)
	}
}

// R-4.5.7: sign-in attempts are limited per email (failed ones) and per client address (all of them):
// beyond the limits even the right password is answered 429 too_many_attempts.
func TestLoginRateLimits(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace(t)
	for i := range auth.LoginPerEmail.Max {
		if _, err := e.svc.Login(t.Context(), w.Workspace.ID, w.Owner.Email, "wrong password!", "192.0.2.10"); !errors.Is(err, auth.ErrInvalidCredentials) {
			t.Fatalf("attempt %d: %v", i, err)
		}
	}
	if _, err := e.svc.Login(t.Context(), w.Workspace.ID, w.Owner.Email, w.ownerPassword, "192.0.2.11"); !errors.Is(err, auth.ErrTooManyAttempts) {
		t.Fatalf("after %d failures for the email: %v", auth.LoginPerEmail.Max, err)
	}
	r := e.client(w.host()).do(t, http.MethodPost, "/v1/auth/login", map[string]string{"email": w.Owner.Email, "password": w.ownerPassword})
	if r.status != http.StatusTooManyRequests || r.code() != "too_many_attempts" {
		t.Errorf("over REST: %d %s", r.status, r.raw)
	}
	// The window ends.
	e.clock.Advance(auth.LoginPerEmail.Window)
	if _, err := e.svc.Login(t.Context(), w.Workspace.ID, w.Owner.Email, w.ownerPassword, "192.0.2.12"); err != nil {
		t.Fatalf("after the window: %v", err)
	}
	// Per client address: every attempt counts, whatever the email.
	for i := range auth.LoginPerIP.Max {
		if _, err := e.svc.Login(t.Context(), w.Workspace.ID, newEmail(), "whatever password", "192.0.2.20"); !errors.Is(err, auth.ErrInvalidCredentials) {
			t.Fatalf("attempt %d from one address: %v", i, err)
		}
	}
	if _, err := e.svc.Login(t.Context(), w.Workspace.ID, w.Owner.Email, w.ownerPassword, "192.0.2.20"); !errors.Is(err, auth.ErrTooManyAttempts) {
		t.Fatalf("after %d attempts from one address: %v", auth.LoginPerIP.Max, err)
	}
	if _, err := e.svc.Login(t.Context(), w.Workspace.ID, w.Owner.Email, w.ownerPassword, "192.0.2.21"); err != nil {
		t.Fatalf("from another address: %v", err)
	}
}

// R-4.5.8: a cookie-authenticated write needs the session's CSRF token in X-CSRF-Token (403
// csrf_token_invalid otherwise); reads do not. A token of another session does not do.
func TestCSRF(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace(t)
	c := e.client(w.host()).login(t, w.Owner.Email, w.ownerPassword)
	other := e.client(w.host()).login(t, w.Owner.Email, w.ownerPassword)
	rename := func(csrf string) *response {
		return (&client{e: e, host: c.host, session: c.session, csrf: csrf}).do(t, http.MethodPost, "/v1/commands/workspace.rename", map[string]string{"name": "Renamed"})
	}
	for name, csrf := range map[string]string{"none": "", "another session's": other.csrf, "garbage": "abc"} {
		if r := rename(csrf); r.status != http.StatusForbidden || r.code() != "csrf_token_invalid" {
			t.Errorf("%s token: %d %s", name, r.status, r.raw)
		}
	}
	if r := rename(c.csrf); r.status != http.StatusOK || r.body["name"] != "Renamed" {
		t.Errorf("with the token: %d %s", r.status, r.raw)
	}
	if r := (&client{e: e, host: c.host, session: c.session}).do(t, http.MethodGet, "/v1/auth/me", nil); r.status != http.StatusOK {
		t.Errorf("a read without the token: %d %s", r.status, r.raw)
	}
	// Signing out is a write too.
	if r := (&client{e: e, host: c.host, session: c.session}).do(t, http.MethodPost, "/v1/auth/logout", nil); r.status != http.StatusForbidden {
		t.Errorf("sign-out without the token: %d %s", r.status, r.raw)
	}
	r := c.do(t, http.MethodPost, "/v1/auth/logout", nil)
	if r.status != http.StatusNoContent || len(r.cookies) != 2 {
		t.Errorf("sign-out: %d %s %v", r.status, r.raw, r.cookies)
	}
	if r := c.do(t, http.MethodGet, "/v1/auth/me", nil); r.status != http.StatusUnauthorized {
		t.Errorf("after sign-out: %d %s", r.status, r.raw)
	}
	if r := other.do(t, http.MethodGet, "/v1/auth/me", nil); r.status != http.StatusOK {
		t.Errorf("the other session after sign-out: %d %s", r.status, r.raw)
	}
	if got := commandsOf(e.events(t, w.Workspace.ID)); !slices.Contains(got, "session.revoke") {
		t.Errorf("events %v lack session.revoke", got)
	}
}

// R-4.5.9: the workspace of a request is the subdomain of the base domain (any port, any case), or
// the single workspace; any other host names none.
func TestOriginsSlug(t *testing.T) {
	hosted := auth.Origins{BaseDomain: "crm.example.com:8443"}
	rapid.Check(t, func(t *rapid.T) {
		slug := rapid.StringMatching(`[a-z0-9]([a-z0-9-]{0,20}[a-z0-9])?`).Draw(t, "slug")
		for _, host := range []string{slug + ".crm.example.com", slug + ".crm.example.com:8443", strings.ToUpper(slug) + ".CRM.example.com"} {
			if got, ok := hosted.Slug(host); !ok || got != slug {
				t.Fatalf("Slug(%q) = %q, %v", host, got, ok)
			}
		}
		for _, host := range []string{"crm.example.com", "a." + slug + ".crm.example.com", slug + ".crm.example.org", slug + "crm.example.com", "-" + slug + ".crm.example.com"} {
			if got, ok := hosted.Slug(host); ok {
				t.Fatalf("Slug(%q) = %q, want none", host, got)
			}
		}
	})
	single := auth.Origins{SingleWorkspace: "acme", PublicURL: "https://crm.example.com"}
	if got, ok := single.Slug("anything:80"); !ok || got != "acme" {
		t.Errorf("single: %q %v", got, ok)
	}
	if got := hosted.Link("acme", auth.ResetPasswordPath, "T"); got != "https://acme.crm.example.com:8443/reset-password#token=T" {
		t.Errorf("hosted link %q", got)
	}
	if got := single.Link("acme", auth.SetPasswordPath, "T"); got != "https://crm.example.com/set-password#token=T" {
		t.Errorf("single link %q", got)
	}
	if got := hosted.DefaultFrom(); got != "no-reply@crm.example.com" {
		t.Errorf("hosted from %q", got)
	}
	if got := (auth.Origins{SingleWorkspace: "acme", PublicURL: "http://localhost:8080/"}).DefaultFrom(); got != "no-reply@localhost" {
		t.Errorf("single from %q", got)
	}
	if err := (auth.Origins{SingleWorkspace: "acme"}).Validate(); !errors.Is(err, auth.ErrNoOrigin) {
		t.Errorf("Validate without a public URL: %v", err)
	}
	if err := single.Validate(); err != nil {
		t.Errorf("Validate: %v", err)
	}
}

// R-4.5.9: the workspace directory follows the workspaces (created, and a slug changed); the app role
// can read it but not write it.
func TestWorkspaceDirectory(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace(t)
	id, err := e.svc.ResolveWorkspace(t.Context(), w.host())
	if err != nil || id != w.Workspace.ID {
		t.Fatalf("resolve %s = %v, %v", w.host(), id, err)
	}
	if _, err := e.db.Owner.Exec(t.Context(), "BEGIN; SET LOCAL app.workspace_id = '"+w.Workspace.ID.String()+"'; UPDATE workspaces SET slug = 'renamed-"+w.Workspace.Slug+"'; COMMIT"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.ResolveWorkspace(t.Context(), w.host()); err == nil {
		t.Error("the old slug still resolves")
	}
	if id, err := e.svc.ResolveWorkspace(t.Context(), "renamed-"+w.host()); err != nil || id != w.Workspace.ID {
		t.Errorf("the new slug: %v, %v", id, err)
	}
	if _, err := e.db.App.Exec(t.Context(), "INSERT INTO workspace_slugs (slug, workspace_id) VALUES ('evil', $1)", w.Workspace.ID); err == nil {
		t.Error("the app role wrote the directory")
	}
	single := auth.New(&auth.Config{Store: e.store, Origins: auth.Origins{SingleWorkspace: "renamed-" + w.Workspace.Slug, PublicURL: "http://localhost"}})
	if id, err := single.ResolveWorkspace(t.Context(), "whatever.example.org"); err != nil || id != w.Workspace.ID {
		t.Errorf("single workspace: %v, %v", id, err)
	}
}

// R-4.5.7: the per-email limit holds for concurrent attempts too. Each attempt is counted before its
// password is checked, so of many concurrent failing sign-ins for one email, from as many addresses,
// exactly the limit reach the password check and the rest are refused.
func TestLoginPerEmailLimitUnderConcurrency(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace(t)
	const attempts = 3 * 10
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		checked int
		limited int
	)
	for i := range attempts {
		wg.Go(func() {
			_, err := e.svc.Login(t.Context(), w.Workspace.ID, w.Owner.Email, "wrong password!", fmt.Sprintf("198.51.100.%d", i))
			mu.Lock()
			defer mu.Unlock()
			switch {
			case errors.Is(err, auth.ErrInvalidCredentials):
				checked++
			case errors.Is(err, auth.ErrTooManyAttempts):
				limited++
			default:
				t.Errorf("attempt %d: %v", i, err)
			}
		})
	}
	wg.Wait()
	if checked != auth.LoginPerEmail.Max || limited != attempts-auth.LoginPerEmail.Max {
		t.Errorf("%d checked, %d refused; want %d checked", checked, limited, auth.LoginPerEmail.Max)
	}
}

// A successful sign-in does not count against the per-email limit: only failed ones do.
func TestLoginSuccessIsNotCounted(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace(t)
	for i := range 2 * auth.LoginPerEmail.Max {
		if _, err := e.svc.Login(t.Context(), w.Workspace.ID, w.Owner.Email, w.ownerPassword, fmt.Sprintf("198.51.100.%d", i)); err != nil {
			t.Fatalf("sign-in %d: %v", i, err)
		}
	}
}

// The argon2id hashes the process computes at once are bounded: with every hashing slot taken, a
// sign-in, an invite acceptance and a password set are refused with 429 too_many_attempts after a
// short wait instead of queuing without limit, and nothing is counted against the email. Once a slot
// frees up, signing in works.
func TestHashingIsBounded(t *testing.T) {
	e := newEnv(t, withHashLimit(1, 20*time.Millisecond))
	w := e.newWorkspace(t)
	invitee := newEmail()
	if _, err := e.invite(t, e.ownerActor(t, w), auth.InviteCreateInput{Email: invitee, Role: command.RoleMember, AllLines: true}); err != nil {
		t.Fatal(err)
	}
	inviteToken := tokenOf(t, linkIn(t, e.sent.to(invitee)[0].Body, "https://"))
	e.svc.RequestReset(t.Context(), w.Workspace.ID, w.Owner.Email, "198.51.100.200")
	e.svc.Wait()
	msgs := e.sent.to(w.Owner.Email)
	resetToken := tokenOf(t, linkIn(t, msgs[len(msgs)-1].Body, "https://"))

	release := e.svc.HoldHashSlots()
	for i := range auth.LoginPerEmail.Max + 1 {
		if _, err := e.svc.Login(t.Context(), w.Workspace.ID, w.Owner.Email, w.ownerPassword, "198.51.100.201"); !errors.Is(err, auth.ErrTooManyAttempts) {
			t.Fatalf("sign-in %d with every slot taken: %v", i, err)
		}
	}
	r := e.client(w.host()).do(t, http.MethodPost, "/v1/auth/login", map[string]string{"email": w.Owner.Email, "password": w.ownerPassword})
	if r.status != http.StatusTooManyRequests || r.code() != "too_many_attempts" {
		t.Errorf("over REST: %d %s", r.status, r.raw)
	}
	if _, err := e.svc.AcceptInvite(t.Context(), w.Workspace.ID, inviteToken, password(), "", "192.0.2.1"); !errors.Is(err, auth.ErrTooManyAttempts) {
		t.Errorf("accept an invite with every slot taken: %v", err)
	} else if ce, _ := errors.AsType[*command.Error](err); ce.Detail != auth.ErrHashingBusy.Detail {
		t.Errorf("accept an invite with every slot taken: detail %q, want the busy-server one", ce.Detail)
	}
	if _, err := e.svc.SetPassword(t.Context(), w.Workspace.ID, resetToken, password()); !errors.Is(err, auth.ErrTooManyAttempts) {
		t.Errorf("set a password with every slot taken: %v", err)
	} else if ce, _ := errors.AsType[*command.Error](err); ce.Detail != auth.ErrHashingBusy.Detail {
		t.Errorf("set a password with every slot taken: detail %q, want the busy-server one", ce.Detail)
	}
	release()
	if _, err := e.svc.Login(t.Context(), w.Workspace.ID, w.Owner.Email, w.ownerPassword, "198.51.100.202"); err != nil {
		t.Errorf("sign-in once a slot is free: %v", err)
	}
}

// A user who has no password yet (the first owner before they use their set-password link) cannot sign
// in, not even with the public password that unknown emails are checked against (dummyHash), and the
// answer is the same 401 invalid_credentials as for a wrong password.
func TestLoginWithoutPassword(t *testing.T) {
	e := newEnv(t)
	out, err := workspace.Create(t.Context(), e.store, e.svc, workspace.CreateInput{Slug: testutil.WorkspaceSlug(), Name: "Acme", OwnerEmail: newEmail()})
	if err != nil {
		t.Fatal(err)
	}
	for _, pw := range []string{auth.DummyPassword, "", password()} {
		if _, err := e.svc.Login(t.Context(), out.Workspace.ID, out.Owner.Email, pw, "192.0.2.60"); !errors.Is(err, auth.ErrInvalidCredentials) {
			t.Errorf("sign-in with %q: %v", pw, err)
		}
	}
	r := e.client(out.Workspace.Slug+"."+baseDomain).do(t, http.MethodPost, "/v1/auth/login", map[string]string{"email": out.Owner.Email, "password": auth.DummyPassword})
	if r.status != http.StatusUnauthorized || r.code() != "invalid_credentials" || len(r.cookies) != 0 {
		t.Errorf("over REST: %d %s", r.status, r.raw)
	}
	if n := e.count(t, `SELECT count(*) FROM sessions WHERE workspace_id = $1`, out.Workspace.ID); n != 0 {
		t.Errorf("%d sessions, want none", n)
	}
}

// R-4.5.1: a sign-in as an unknown email, or as a user without a password, hashes as a known one does
// (no user enumeration by timing): with every hashing slot taken, each is refused as busy rather than
// answered at once.
func TestLoginHashesWhoeverTheUser(t *testing.T) {
	e := newEnv(t, withHashLimit(1, 20*time.Millisecond))
	out, err := workspace.Create(t.Context(), e.store, e.svc, workspace.CreateInput{Slug: testutil.WorkspaceSlug(), Name: "Acme", OwnerEmail: newEmail()})
	if err != nil {
		t.Fatal(err)
	}
	release := e.svc.HoldHashSlots()
	defer release()
	for name, email := range map[string]string{"unknown email": newEmail(), "no password": out.Owner.Email} {
		_, err := e.svc.Login(t.Context(), out.Workspace.ID, email, password(), "192.0.2.61")
		if ce, _ := errors.AsType[*command.Error](err); !errors.Is(err, auth.ErrTooManyAttempts) || ce.Detail != auth.ErrHashingBusy.Detail {
			t.Errorf("%s with every slot taken: %v, want the busy-server answer", name, err)
		}
	}
}

// R-4.5.2: a password is up to 128 characters, so up to 512 bytes. A sign-in with a longer password is
// hashed only up to 512 bytes and never matches, even when those bytes are the user's password; a
// password of a megabyte is refused the same way, and nothing is logged as an error.
func TestLoginOverLongPassword(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace(t)
	pw := strings.Repeat("🔑", auth.MaxPasswordLength) // 512 bytes, the longest a password can be
	if len(pw) != 4*auth.MaxPasswordLength {
		t.Fatalf("password of %d bytes", len(pw))
	}
	email := e.addMemberWithPassword(t, w.Workspace.ID, command.RoleMember, nil, pw)
	for name, attempt := range map[string]string{"one byte more": pw + "x", "a megabyte": strings.Repeat("p", 1<<20), "a megabyte after the password": pw + strings.Repeat("p", 1<<20)} {
		if _, err := e.svc.Login(t.Context(), w.Workspace.ID, email, attempt, "192.0.2.62"); !errors.Is(err, auth.ErrInvalidCredentials) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := e.svc.Login(t.Context(), w.Workspace.ID, email, pw, "192.0.2.62"); err != nil {
		t.Errorf("the password itself: %v", err)
	}
}

// Spaces around the email, as autofill adds, do not fail a sign-in, nor a reset request: the user is
// looked up by the email as the rate limits count it.
func TestEmailWithSurroundingSpaces(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace(t)
	padded := "  " + w.Owner.Email + " \t"
	if r := e.client(w.host()).do(t, http.MethodPost, "/v1/auth/login", map[string]string{"email": padded, "password": w.ownerPassword}); r.status != http.StatusOK {
		t.Errorf("sign-in with spaces around the email: %d %s", r.status, r.raw)
	}
	e.svc.RequestReset(t.Context(), w.Workspace.ID, padded, "192.0.2.91")
	e.svc.Wait()
	if n := len(e.sent.to(w.Owner.Email)); n != 1 {
		t.Errorf("%d reset emails for an email with spaces around it, want 1", n)
	}
}
