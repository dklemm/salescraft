package auth_test

import (
	"errors"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/auth"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/i18n"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// user.set_locale sets the person's own locale, in every workspace (Me shows it), as one event; an
// unsupported locale is invalid input and changes nothing; agents never run it.
func TestSetLocale(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace(t)
	owner := e.ownerActor(t, w)
	for _, locale := range i18n.Locales {
		res, err := e.layer.Run(t.Context(), owner, "user.set_locale", auth.SetLocaleInput{Locale: locale}, command.Options{})
		if err != nil {
			t.Fatalf("%s: %v", locale, err)
		}
		if u, ok := res.Output.(auth.User); !ok || u.Locale != locale || u.ID != w.Owner.ID {
			t.Errorf("%s: output %+v", locale, res.Output)
		}
	}
	_, err := e.layer.Run(t.Context(), owner, "user.set_locale", auth.SetLocaleInput{Locale: "pt-BR"}, command.Options{})
	if ce, ok := errors.AsType[*command.Error](err); !ok || ce.Code != command.CodeInvalidInput {
		t.Errorf("an unsupported locale: %v", err)
	}
	c := e.client(w.host()).login(t, w.Owner.Email, w.ownerPassword)
	me := c.do(t, "GET", "/v1/auth/me", nil)
	if user, _ := me.body["user"].(map[string]any); user["locale"] != i18n.Locales[len(i18n.Locales)-1] {
		t.Errorf("me after set_locale: %v", me.body)
	}

	// Over REST (E11: a test per adapter): the route, the schema's enum and the CSRF token.
	for _, locale := range i18n.Locales {
		if r := c.do(t, "POST", "/v1/commands/user.set_locale", map[string]string{"locale": locale}); r.status != http.StatusOK || r.body["locale"] != locale {
			t.Errorf("REST set_locale %s = %d %s", locale, r.status, r.raw)
		}
	}
	if r := c.do(t, "POST", "/v1/commands/user.set_locale", map[string]string{"locale": "fr"}); r.status != http.StatusOK {
		t.Fatalf("REST set_locale fr = %d %s", r.status, r.raw)
	}
	if user, _ := c.do(t, "GET", "/v1/auth/me", nil).body["user"].(map[string]any); user["locale"] != "fr" {
		t.Errorf("me after REST set_locale: %v", user)
	}
	if r := c.do(t, "POST", "/v1/commands/user.set_locale", map[string]string{"locale": "pt-BR"}); r.status != http.StatusUnprocessableEntity || r.code() != "invalid_input" {
		t.Errorf("REST unsupported locale = %d %s", r.status, r.raw)
	}
	noCSRF := &client{e: e, host: c.host, session: c.session}
	if r := noCSRF.do(t, "POST", "/v1/commands/user.set_locale", map[string]string{"locale": "de-CH"}); r.status != http.StatusForbidden || r.code() != "csrf_token_invalid" {
		t.Errorf("REST without the CSRF token = %d %s", r.status, r.raw)
	}
	if n := slices.Index(commandsOf(e.events(t, w.Workspace.ID)), "user.set_locale"); n < 0 {
		t.Error("no user.set_locale event")
	}
	agent := *owner
	agent.Kind = command.ActorAgent
	if _, err := e.layer.Run(t.Context(), &agent, "user.set_locale", auth.SetLocaleInput{Locale: "fr"}, command.Options{}); !errors.Is(err, command.ErrForbidden) {
		t.Errorf("an agent set a locale: %v", err)
	}
}

// The open invites: neither accepted nor revoked, expired ones included, newest first, with their
// access and only their own lines; owners and admins read them, members are refused; another
// workspace's invites never show.
func TestOpenInvites(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace(t)
	owner := e.ownerActor(t, w)
	line, other2 := e.newLine(t, owner, "Consulting"), e.newLine(t, owner, "Product X")
	invite := func(in auth.InviteCreateInput) auth.Invite {
		t.Helper()
		inv, err := e.invite(t, owner, in)
		if err != nil {
			t.Fatal(err)
		}
		e.clock.Advance(1)
		return inv
	}
	all := invite(auth.InviteCreateInput{Email: newEmail(), Role: command.RoleAdmin, AllLines: true})
	chosen := invite(auth.InviteCreateInput{Email: newEmail(), Role: command.RoleMember, Lines: []uuid.UUID{line}})
	// Closed invites with chosen lines: neither they nor their lines show.
	revoked := invite(auth.InviteCreateInput{Email: newEmail(), Role: command.RoleMember, Lines: []uuid.UUID{other2}})
	if _, err := e.layer.Run(t.Context(), owner, "invite.revoke", auth.InviteRevokeInput{InviteID: revoked.ID}, command.Options{}); err != nil {
		t.Fatal(err)
	}
	acceptedEmail := newEmail()
	invite(auth.InviteCreateInput{Email: acceptedEmail, Role: command.RoleMember, Lines: []uuid.UUID{line, other2}})
	if _, err := e.svc.AcceptInvite(t.Context(), w.Workspace.ID, tokenOf(t, linkIn(t, e.sent.to(acceptedEmail)[0].Body, "https://")), password(), "Acc", "192.0.2.1"); err != nil {
		t.Fatal(err)
	}
	other := e.newWorkspace(t)
	if _, err := e.invite(t, e.ownerActor(t, other), auth.InviteCreateInput{Email: newEmail(), Role: command.RoleMember, AllLines: true}); err != nil {
		t.Fatal(err)
	}
	// Past the first invites' expiry (7 days): they are still listed, so they can be revoked.
	e.clock.Advance(8 * 24 * time.Hour)
	fresh := invite(auth.InviteCreateInput{Email: newEmail(), Role: command.RoleMember, AllLines: true})

	got, err := e.svc.OpenInvites(t.Context(), owner)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].ID != fresh.ID || got[1].ID != chosen.ID || got[2].ID != all.ID {
		t.Fatalf("open invites %+v", got)
	}
	if !got[1].ExpiresAt.Before(e.clock.Now()) || !got[0].ExpiresAt.After(e.clock.Now()) {
		t.Errorf("expiry: %v and %v at %v", got[1].ExpiresAt, got[0].ExpiresAt, e.clock.Now())
	}
	if a := got[1].Access; a.AllLines || !slices.Equal(a.BusinessLines, []uuid.UUID{line}) {
		t.Errorf("chosen access %+v", a)
	}
	if a := got[2].Access; !a.AllLines || a.BusinessLines == nil || len(a.BusinessLines) != 0 {
		t.Errorf("all-lines access %+v", a)
	}

	// Regression: the lines are read by the listed invites' ids, not by their state again, so an
	// invite closed between the two reads keeps its lines (never chosen access with no lines).
	err = e.store.WithTenant(t.Context(), w.Workspace.ID, func(q *db.Queries, _ pgx.Tx) error {
		rows, lerr := q.ListLinesOfInvites(t.Context(), db.ListLinesOfInvitesParams{WorkspaceID: w.Workspace.ID, InviteIds: []uuid.UUID{revoked.ID, chosen.ID}})
		if lerr != nil {
			return lerr
		}
		if len(rows) != 2 {
			t.Errorf("lines of a revoked and an open invite: %+v", rows)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	member := *owner
	member.Role = command.RoleMember
	if _, err := e.svc.OpenInvites(t.Context(), &member); !errors.Is(err, command.ErrForbidden) {
		t.Errorf("a member read the invites: %v", err)
	}
	admin := *owner
	admin.Role = command.RoleAdmin
	if got, err := e.svc.OpenInvites(t.Context(), &admin); err != nil || len(got) != 3 {
		t.Errorf("an admin: %v %+v", err, got)
	}
}

// The locale enum the API contract publishes is exactly i18n.Locales (the list Validate and the
// database's app_locale domain follow), so the generated client offers every supported locale.
func TestSetLocaleEnumListsTheLocales(t *testing.T) {
	f, ok := reflect.TypeFor[auth.SetLocaleInput]().FieldByName("Locale")
	if !ok {
		t.Fatal("SetLocaleInput has no Locale field")
	}
	if got := strings.Split(f.Tag.Get("enum"), ","); !slices.Equal(got, i18n.Locales) {
		t.Errorf("SetLocaleInput.Locale enum = %v, want %v", got, i18n.Locales)
	}
}
