package oidc_test

// The sign-in provider's settings (docs/SPEC.md §2, §4.5; docs/proposals/auth.md §3.1, §3.2):
// oidc_provider.set and oidc_provider.remove for owners and admins, checked against the provider's
// discovery document, the client secret sealed and never shown or recorded, the issuer and client id
// fixed while the workspace signs in with the provider; GET /v1/settings/sign-in's reader.

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/oidc"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

const secretText = "s3cr3t-from-the-provider"

func providerInput(issuer string) *oidc.SetProviderInput {
	return &oidc.SetProviderInput{DisplayName: " Acme SSO ", Issuer: issuer, ClientID: "crm-client", ClientSecret: ptr(secretText)}
}

// R-4.5.18, R-4.5.19, R-4.5.23: set, change, keep, clear: the provider as the reader shows it, its secret sealed for the workspace
// and never shown.
func TestSetProvider(t *testing.T) {
	e := newEnv(t)
	ws, owner := e.newWorkspace(t)
	id := ws.Workspace.ID

	settings, err := e.reader.Settings(t.Context(), owner)
	if err != nil || settings.Mode != oidc.ModePassword || settings.Provider != nil ||
		settings.RedirectURI != "https://"+ws.Workspace.Slug+".crm.test/v1/auth/oidc/callback" {
		t.Fatalf("before: %+v %v", settings, err)
	}

	issuer := e.idp.issuer("/realms/acme")
	in := providerInput(issuer)
	in.AllowedDomains = []string{"Example.COM", "acme.example", "example.com"}
	p := e.set(t, owner, in)
	if p.DisplayName != "Acme SSO" || p.Issuer != issuer || p.ClientID != "crm-client" || !p.HasClientSecret || !p.SecretReadable ||
		!slices.Equal(p.AllowedDomains, []string{"acme.example", "example.com"}) || p.NewcomerAccess.AllLines ||
		len(p.NewcomerAccess.BusinessLines) != 0 || p.Version != 1 {
		t.Fatalf("set: %+v", p)
	}
	sealed := e.storedSecret(t, id)
	if bytes.Contains(sealed, []byte(secretText)) {
		t.Fatal("the secret is stored in the clear")
	}
	if plain, oerr := oidc.NewSealer(sessionKey, oidc.ClientSecretInfo).Open(id, sealed); oerr != nil || string(plain) != secretText {
		t.Fatalf("the stored secret opens to %q, %v", plain, oerr)
	}

	// Changed at the version read, without a secret: the stored one is kept.
	line := mustLine(t, e, owner, "Consulting")
	change := &oidc.SetProviderInput{DisplayName: "Acme", Issuer: issuer, ClientID: "crm-client-2", NewcomerAccess: oidc.NewcomerAccess{BusinessLines: []uuid.UUID{line, line}}}
	p = e.set(t, owner, change, 1)
	if p.Version != 2 || p.ClientID != "crm-client-2" || !p.HasClientSecret || len(p.AllowedDomains) != 0 ||
		!slices.Equal(p.NewcomerAccess.BusinessLines, []uuid.UUID{line}) || !bytes.Equal(e.storedSecret(t, id), sealed) {
		t.Fatalf("changed: %+v", p)
	}
	// All lines for newcomers; then the secret cleared with "".
	change.NewcomerAccess = oidc.NewcomerAccess{AllLines: true}
	change.ClientSecret = ptr("")
	p = e.set(t, owner, change, 2)
	if p.HasClientSecret || p.SecretReadable || !p.NewcomerAccess.AllLines || len(p.NewcomerAccess.BusinessLines) != 0 || e.storedSecret(t, id) != nil {
		t.Fatalf("cleared: %+v", p)
	}

	settings, err = e.reader.Settings(t.Context(), owner)
	if err != nil || settings.Provider == nil || settings.Provider.Version != 3 || settings.Provider.HasClientSecret {
		t.Fatalf("after: %+v %v", settings, err)
	}
}

// R-4.5.19: a client secret of 512 characters is stored, however many bytes each takes (a regression:
// the database once held sealed values of up to 1024 bytes, so this one was a 500).
func TestLongestSecretIsStored(t *testing.T) {
	e := newEnv(t)
	ws, owner := e.newWorkspace(t)
	for _, char := range []string{"é", "€", "𝄞"} {
		in := providerInput(e.idp.issuer("/long"))
		in.ClientSecret = ptr(strings.Repeat(char, oidc.MaxClientSecret))
		version := []int64{}
		if s, _ := e.reader.Settings(t.Context(), owner); s.Provider != nil {
			version = append(version, s.Provider.Version)
		}
		if p := e.set(t, owner, in, version...); !p.HasClientSecret || !p.SecretReadable {
			t.Fatalf("a secret of %d %q: %+v", oidc.MaxClientSecret, char, p)
		}
		plain, err := oidc.NewSealer(sessionKey, oidc.ClientSecretInfo).Open(ws.Workspace.ID, e.storedSecret(t, ws.Workspace.ID))
		if err != nil || string(plain) != *in.ClientSecret {
			t.Fatalf("the stored secret of %q: %v", char, err)
		}
	}
}

// R-4.5.21: a secret sealed under another CRM_SESSION_KEY still counts as stored, but no longer opens.
func TestSecretUnreadableUnderAnotherKey(t *testing.T) {
	e := newEnv(t)
	ws, owner := e.newWorkspace(t)
	e.set(t, owner, providerInput(e.idp.issuer("/rotated")))
	rotated := oidc.New(&oidc.Config{SessionKey: []byte("another key, another key, another"), Client: e.idp.trust()})
	r := oidc.NewReader(e.store, rotated, func(string) string { return "https://x.crm.test" })
	s, err := r.Settings(t.Context(), owner)
	if err != nil || s.Provider == nil || !s.Provider.HasClientSecret || s.Provider.SecretReadable {
		t.Fatalf("under another key: %+v %v", s.Provider, err)
	}
	_ = ws
}

// R-4.5.19, R-4.5.20: If-Match: a stale version is a conflict that changes nothing; so is any version for a provider
// that does not exist yet.
func TestSetProviderIfMatch(t *testing.T) {
	e := newEnv(t)
	ws, owner := e.newWorkspace(t)
	issuer := e.idp.issuer("/v")
	_, err := e.run(owner, "oidc_provider.set", *providerInput(issuer), 1)
	wantError(t, err, command.ErrConflict)
	e.set(t, owner, providerInput(issuer))
	renamed := providerInput(issuer)
	renamed.DisplayName = "Renamed"
	e.set(t, owner, renamed, 1)
	stale := providerInput(issuer)
	stale.DisplayName = "Stale"
	_, err = e.run(owner, "oidc_provider.set", *stale, 1)
	wantError(t, err, command.ErrConflict)
	_, err = e.run(owner, "oidc_provider.remove", oidc.RemoveProviderInput{}, 1)
	wantError(t, err, command.ErrConflict)
	s, _ := e.reader.Settings(t.Context(), owner)
	if s.Provider == nil || s.Provider.DisplayName != "Renamed" || s.Provider.Version != 2 {
		t.Fatalf("after the conflicts: %+v", s.Provider)
	}
	_ = ws
}

// R-4.5.20: remove: at the version read; then there is nothing to remove.
func TestRemoveProvider(t *testing.T) {
	e := newEnv(t)
	_, owner := e.newWorkspace(t)
	_, err := e.run(owner, "oidc_provider.remove", oidc.RemoveProviderInput{})
	wantError(t, err, oidc.ErrProviderNotFound)
	e.set(t, owner, providerInput(e.idp.issuer("/gone")))
	res, err := e.run(owner, "oidc_provider.remove", oidc.RemoveProviderInput{}, 1)
	if removed, ok := res.Output.(oidc.RemoveProviderOutput); err != nil || !ok || removed.Removed.ClientID != "crm-client" {
		t.Fatalf("remove: %+v %v", res.Output, err)
	}
	s, err := e.reader.Settings(t.Context(), owner)
	if err != nil || s.Provider != nil {
		t.Fatalf("after removing: %+v %v", s, err)
	}
	_, err = e.run(owner, "oidc_provider.remove", oidc.RemoveProviderInput{})
	wantError(t, err, oidc.ErrProviderNotFound)
}

// R-4.5.19, R-4.5.23 (§2): owners and admins set up the provider; members and agents, whatever their role, are refused, and so
// is their reading of the settings.
func TestProviderPermission(t *testing.T) {
	e := newEnv(t)
	ws, owner := e.newWorkspace(t)
	issuer := e.idp.issuer("/perm")
	admin := e.addMember(t, ws.Workspace.ID, command.RoleAdmin)
	member := e.addMember(t, ws.Workspace.ID, command.RoleMember)
	for name, actor := range map[string]*command.Actor{"member": member, "agent": asAgent(owner), "admin's agent": asAgent(admin)} {
		_, err := e.run(actor, "oidc_provider.set", *providerInput(issuer))
		wantError(t, err, command.ErrForbidden)
		_, err = e.run(actor, "oidc_provider.remove", oidc.RemoveProviderInput{})
		wantError(t, err, command.ErrForbidden)
		if _, err = e.reader.Settings(t.Context(), actor); err == nil || !strings.Contains(err.Error(), "forbidden") {
			t.Errorf("%s reads the settings: %v", name, err)
		}
	}
	if n := e.idp.count("/perm"); n != 0 {
		t.Errorf("a refused command fetched the discovery document %d times", n)
	}
	e.set(t, admin, providerInput(issuer))
	if _, err := e.run(admin, "oidc_provider.remove", oidc.RemoveProviderInput{}); err != nil {
		t.Errorf("an admin removes: %v", err)
	}
	if _, err := e.reader.Settings(t.Context(), admin); err != nil {
		t.Errorf("an admin reads: %v", err)
	}
}

// R-4.5.19, R-4.5.22: the discovery document decides: another issuer named in it is a mismatch (a trailing slash too),
// one that cannot be read is unreachable, and one on the loopback address is unreachable for the
// service crmd runs with. Nothing is stored.
func TestProviderDiscoveryCheck(t *testing.T) {
	e := newEnv(t)
	_, owner := e.newWorkspace(t)
	_, err := e.run(owner, "oidc_provider.set", *providerInput(e.idp.naming("/mismatch", "https://elsewhere.example/realm")))
	wantError(t, err, oidc.ErrIssuerMismatchRefusal)
	if !strings.Contains(err.Error(), "https://elsewhere.example/realm") {
		t.Errorf("the mismatch does not name the document's issuer: %v", err)
	}
	slash := e.idp.issuer("/slash")
	_, err = e.run(owner, "oidc_provider.set", *providerInput(slash + "/"))
	wantError(t, err, oidc.ErrIssuerMismatchRefusal) // the document names it without the slash
	trailing := e.idp.naming("/trailing", e.idp.srv.URL+"/trailing/")
	_, err = e.run(owner, "oidc_provider.set", *providerInput(trailing))
	wantError(t, err, oidc.ErrIssuerMismatchRefusal)
	_, err = e.run(owner, "oidc_provider.set", *providerInput(e.idp.srv.URL + "/missing"))
	wantError(t, err, oidc.ErrIssuerUnreachableRefusal)

	// The service crmd runs with reaches public addresses only: the test server is on the loopback.
	public := oidc.New(&oidc.Config{SessionKey: sessionKey})
	layer := command.NewLayer(e.store, command.MustRegistry(oidc.Commands(public)...))
	_, err = layer.Run(t.Context(), owner, "oidc_provider.set", *providerInput(e.idp.issuer("/private")), command.Options{})
	wantError(t, err, oidc.ErrIssuerUnreachableRefusal)
	if !strings.Contains(err.Error(), "public address") {
		t.Errorf("the refusal does not say why: %v", err)
	}
	if n := e.idp.count("/private"); n != 0 {
		t.Errorf("the private address was reached %d times", n)
	}
	// With CRM_OIDC_PRIVATE_ISSUERS=on a link-local address is still refused, and the refusal says so,
	// not that only public addresses are reached.
	private := oidc.New(&oidc.Config{SessionKey: sessionKey, PrivateIssuers: true})
	layer = command.NewLayer(e.store, command.MustRegistry(oidc.Commands(private)...))
	_, err = layer.Run(t.Context(), owner, "oidc_provider.set", *providerInput("https://169.254.169.254/realm"), command.Options{})
	wantError(t, err, oidc.ErrIssuerUnreachableRefusal)
	if !strings.Contains(err.Error(), "never reaches (link-local, multicast or reserved)") || strings.Contains(err.Error(), "public addresses only") {
		t.Errorf("the refusal with private issuers on: %v", err)
	}
	if s, _ := e.reader.Settings(t.Context(), owner); s.Provider != nil {
		t.Fatalf("a refused provider was stored: %+v", s.Provider)
	}
}

// R-4.5.22: a provider read once is kept: setting it again within the hour does not fetch it again.
func TestDiscoveryIsCached(t *testing.T) {
	e := newEnv(t)
	_, owner := e.newWorkspace(t)
	issuer := e.idp.issuer("/cached")
	e.set(t, owner, providerInput(issuer))
	e.set(t, owner, providerInput(issuer), 1)
	if n := e.idp.count("/cached"); n != 1 {
		t.Errorf("fetched %d times", n)
	}
}

// R-4.5.22: a provider read is kept for an hour, then read again.
func TestDiscoveryExpiresAfterAnHour(t *testing.T) {
	e := newEnv(t)
	_, owner := e.newWorkspace(t)
	var mu sync.Mutex
	now := time.Now()
	clock := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}
	advance := func(d time.Duration) {
		mu.Lock()
		defer mu.Unlock()
		now = now.Add(d)
	}
	svc := oidc.New(&oidc.Config{SessionKey: sessionKey, Client: e.idp.trust(), Now: clock})
	layer := command.NewLayer(e.store, command.MustRegistry(oidc.Commands(svc)...))
	issuer := e.idp.issuer("/hour")
	for i, step := range []struct {
		wait    time.Duration
		fetches int
	}{{0, 1}, {oidc.DiscoveryMaxAge - time.Second, 1}, {time.Second, 2}, {time.Minute, 2}} {
		advance(step.wait)
		opts := command.Options{}
		if i > 0 {
			opts.ExpectedVersion = ptr(int64(i))
		}
		if _, err := layer.Run(t.Context(), owner, "oidc_provider.set", *providerInput(issuer), opts); err != nil {
			t.Fatalf("set %d: %v", i, err)
		}
		if n := e.idp.count("/hour"); n != step.fetches {
			t.Fatalf("after set %d: fetched %d times, want %d", i, n, step.fetches)
		}
	}
}

// R-4.5.22: a failed read is not kept: once the provider is fixed, the next set reads it again and
// succeeds.
func TestFailedDiscoveryIsNotCached(t *testing.T) {
	e := newEnv(t)
	_, owner := e.newWorkspace(t)
	mismatched := e.idp.naming("/fixed-mismatch", "https://elsewhere.example")
	_, err := e.run(owner, "oidc_provider.set", *providerInput(mismatched))
	wantError(t, err, oidc.ErrIssuerMismatchRefusal)
	e.idp.issuer("/fixed-mismatch")
	e.set(t, owner, providerInput(mismatched))

	missing := e.idp.srv.URL + "/fixed-missing"
	_, err = e.run(owner, "oidc_provider.set", *providerInput(missing))
	wantError(t, err, oidc.ErrIssuerUnreachableRefusal)
	e.idp.issuer("/fixed-missing")
	e.set(t, owner, providerInput(missing), 1)
	for _, path := range []string{"/fixed-mismatch", "/fixed-missing"} {
		if n := e.idp.count(path); n != 2 {
			t.Errorf("%s fetched %d times, want 2", path, n)
		}
	}
}

// R-4.5.22: a discovery document is read up to 64 KiB; a longer one cannot be read.
func TestDiscoveryDocumentLimit(t *testing.T) {
	e := newEnv(t)
	_, owner := e.newWorkspace(t)
	if oidc.MaxDocument != 64<<10 {
		t.Fatalf("MaxDocument is %d", oidc.MaxDocument)
	}
	e.set(t, owner, providerInput(e.idp.padded("/at-limit", oidc.MaxDocument)))
	_, err := e.run(owner, "oidc_provider.set", *providerInput(e.idp.padded("/over-limit", oidc.MaxDocument+1)), 1)
	wantError(t, err, oidc.ErrIssuerUnreachableRefusal)
	if n := e.idp.count("/over-limit"); n != 1 {
		t.Errorf("the long document was fetched %d times", n)
	}
}

// R-4.5.19: what the input's rules refuse, before anything is fetched.
func TestSetProviderValidation(t *testing.T) {
	e := newEnv(t)
	ws, owner := e.newWorkspace(t)
	issuer := e.idp.issuer("/valid")
	for name, change := range map[string]func(*oidc.SetProviderInput){
		"blank name":          func(in *oidc.SetProviderInput) { in.DisplayName = "  " },
		"long name":           func(in *oidc.SetProviderInput) { in.DisplayName = strings.Repeat("n", 61) },
		"http issuer":         func(in *oidc.SetProviderInput) { in.Issuer = strings.Replace(issuer, "https://", "http://", 1) },
		"issuer with a query": func(in *oidc.SetProviderInput) { in.Issuer = issuer + "?a=1" },
		"issuer with a user":  func(in *oidc.SetProviderInput) { in.Issuer = "https://u@" + strings.TrimPrefix(issuer, "https://") },
		"issuer without host": func(in *oidc.SetProviderInput) { in.Issuer = "https:///realm" },
		"blank client id":     func(in *oidc.SetProviderInput) { in.ClientID = " " },
		"secret with a break": func(in *oidc.SetProviderInput) { in.ClientSecret = ptr("a\nb") },
		"long secret":         func(in *oidc.SetProviderInput) { in.ClientSecret = ptr(strings.Repeat("s", 513)) },
		"not a domain":        func(in *oidc.SetProviderInput) { in.AllowedDomains = []string{"not a domain"} },
		"an address":          func(in *oidc.SetProviderInput) { in.AllowedDomains = []string{"me@example.com"} },
		"a URL":               func(in *oidc.SetProviderInput) { in.AllowedDomains = []string{"https://example.com"} },
		"all and chosen lines": func(in *oidc.SetProviderInput) {
			in.NewcomerAccess = oidc.NewcomerAccess{AllLines: true, BusinessLines: []uuid.UUID{uuid.New()}}
		},
	} {
		in := providerInput(issuer)
		change(in)
		_, err := e.run(owner, "oidc_provider.set", *in)
		if err == nil || !strings.Contains(err.Error(), command.CodeInvalidInput) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if n := e.idp.count("/valid"); n != 0 {
		t.Errorf("refused input fetched the document %d times", n)
	}
	// A line of another workspace, or none at all, is not found.
	other, otherOwner := e.newWorkspace(t)
	foreign := mustLine(t, e, otherOwner, "Theirs")
	for _, line := range []uuid.UUID{foreign, uuid.Must(uuid.NewV7())} {
		in := providerInput(issuer)
		in.NewcomerAccess = oidc.NewcomerAccess{BusinessLines: []uuid.UUID{line}}
		_, err := e.run(owner, "oidc_provider.set", *in)
		wantError(t, err, workspace.ErrBusinessLineNotFound)
	}
	_, _ = ws, other
}

// R-4.5.19, R-4.5.20: while the workspace signs in with the provider, its issuer and client id stay as they are and it
// cannot be removed; its name, secret, domains and newcomers' lines still change.
func TestOIDCModeRefusals(t *testing.T) {
	e := newEnv(t)
	ws, owner := e.newWorkspace(t)
	issuer := e.idp.issuer("/mode")
	e.set(t, owner, providerInput(issuer))
	e.setMode(t, ws.Workspace.ID, oidc.ModeOIDC)

	otherIssuer := e.idp.issuer("/mode-other")
	for name, change := range map[string]func(*oidc.SetProviderInput){
		"issuer":    func(in *oidc.SetProviderInput) { in.Issuer = otherIssuer },
		"client id": func(in *oidc.SetProviderInput) { in.ClientID = "another" },
	} {
		in := providerInput(issuer)
		change(in)
		_, err := e.run(owner, "oidc_provider.set", *in)
		wantError(t, err, oidc.ErrSignInModeOIDC)
		t.Logf("%s: %v", name, err)
	}
	_, err := e.run(owner, "oidc_provider.remove", oidc.RemoveProviderInput{})
	wantError(t, err, oidc.ErrSignInModeOIDC)

	in := providerInput(issuer)
	in.DisplayName, in.ClientSecret, in.AllowedDomains = "Renamed", ptr("rotated"), []string{"acme.example"}
	if p := e.set(t, owner, in); p.DisplayName != "Renamed" || p.Version != 2 {
		t.Fatalf("a change in oidc mode: %+v", p)
	}
	s, _ := e.reader.Settings(t.Context(), owner)
	if s.Mode != oidc.ModeOIDC || s.Provider == nil || s.Provider.Issuer != issuer {
		t.Fatalf("settings: %+v", s)
	}
}

// R-4.5.21: no event holds the client secret, sealed or in the clear: set records whether it was kept, set or
// cleared.
func TestEventsHoldNoSecret(t *testing.T) {
	e := newEnv(t)
	ws, owner := e.newWorkspace(t)
	issuer := e.idp.issuer("/events")
	e.set(t, owner, providerInput(issuer))
	sealed := e.storedSecret(t, ws.Workspace.ID)
	keep := providerInput(issuer)
	keep.ClientSecret = nil
	e.set(t, owner, keep, 1)
	cleared := providerInput(issuer)
	cleared.ClientSecret = ptr("")
	e.set(t, owner, cleared, 2)
	if _, err := e.run(owner, "oidc_provider.remove", oidc.RemoveProviderInput{}, 3); err != nil {
		t.Fatal(err)
	}
	var changes []string
	for _, ev := range e.events(t, ws.Workspace.ID) {
		if !strings.HasPrefix(ev.Command, "oidc_provider.") {
			continue
		}
		all := string(ev.Arguments) + string(ev.Result) + string(ev.Entities)
		for _, leak := range []string{secretText, base64.StdEncoding.EncodeToString(sealed), base64.RawURLEncoding.EncodeToString(sealed)} {
			if strings.Contains(all, leak) {
				t.Errorf("%s's event holds %q: %s", ev.Command, leak, all)
			}
		}
		if ev.Command == "oidc_provider.set" {
			var args struct {
				ClientSecret string `json:"clientSecret"`
			}
			if err := json.Unmarshal(ev.Arguments, &args); err != nil {
				t.Fatal(err)
			}
			changes = append(changes, args.ClientSecret)
		}
	}
	if !slices.Equal(changes, []string{"set", "kept", "cleared"}) {
		t.Errorf("the events record the secret's changes as %v", changes)
	}
}

// R-4.5.18, R-4.5.21: one workspace's provider is its own: another's owner neither reads it nor changes or removes it.
func TestProviderIsolation(t *testing.T) {
	e := newEnv(t)
	a, ownerA := e.newWorkspace(t)
	_, ownerB := e.newWorkspace(t)
	e.set(t, ownerA, providerInput(e.idp.issuer("/a")))
	s, err := e.reader.Settings(t.Context(), ownerB)
	if err != nil || s.Provider != nil {
		t.Fatalf("B reads %+v, %v", s.Provider, err)
	}
	_, err = e.run(ownerB, "oidc_provider.remove", oidc.RemoveProviderInput{})
	wantError(t, err, oidc.ErrProviderNotFound)
	b := e.set(t, ownerB, providerInput(e.idp.issuer("/b")))
	if b.Version != 1 {
		t.Fatalf("B's own provider: %+v", b)
	}
	s, _ = e.reader.Settings(t.Context(), ownerA)
	if s.Provider == nil || !strings.HasSuffix(s.Provider.Issuer, "/a") || s.Provider.Version != 1 {
		t.Fatalf("A's provider after B's: %+v", s.Provider)
	}
	// A secret sealed for A does not open for B.
	if _, err := oidc.NewSealer(sessionKey, oidc.ClientSecretInfo).Open(uuid.Must(uuid.NewV7()), e.storedSecret(t, a.Workspace.ID)); err == nil {
		t.Fatal("A's sealed secret opens for another workspace")
	}
}

func mustLine(t *testing.T, e *env, actor *command.Actor, name string) uuid.UUID {
	t.Helper()
	res, err := e.run(actor, "business_line.create", workspace.CreateBusinessLineInput{Name: name})
	if err != nil {
		t.Fatalf("create line: %v", err)
	}
	line, ok := res.Output.(workspace.BusinessLine)
	if !ok {
		t.Fatalf("create line: output %T", res.Output)
	}
	return line.ID
}

// The sign-in modes the contract lists for GET /v1/settings/sign-in are the workspace's modes.
func TestSignInSettingsModeEnumListsTheModes(t *testing.T) {
	f, ok := reflect.TypeFor[oidc.SignInSettings]().FieldByName("Mode")
	if !ok {
		t.Fatal("SignInSettings has no Mode field")
	}
	if got, want := strings.Split(f.Tag.Get("enum"), ","), []string{oidc.ModePassword, oidc.ModeOIDC}; !slices.Equal(got, want) {
		t.Errorf("SignInSettings.Mode enum = %v, want %v", got, want)
	}
}
