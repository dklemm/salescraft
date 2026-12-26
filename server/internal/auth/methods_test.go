package auth_test

import (
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/auth"
	"github.com/chaordic-io/crm/server/internal/oidc"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// R-4.5.23: GET /v1/auth/methods needs no session and answers how the request's workspace signs in:
// its mode, and its provider's name once it has one, in either mode; a host that names no workspace
// is 404 workspace_not_found.
func TestSignInMethods(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace(t)
	other := e.newWorkspace(t)
	c := e.client(w.host())

	r := c.do(t, http.MethodGet, "/v1/auth/methods", nil)
	// Absent, not null (assumption auth#a8): the decoded body has no "oidc" key at all.
	if _, present := r.body["oidc"]; r.status != http.StatusOK || r.body["mode"] != "password" || present || r.header.Get("Cache-Control") != "no-store" {
		t.Fatalf("passwords, no provider: %d %s", r.status, r.raw)
	}
	exec := func(ws uuid.UUID, sql string, args ...any) {
		t.Helper()
		err := e.store.WithTenant(t.Context(), ws, func(_ *db.Queries, tx pgx.Tx) error {
			_, err := tx.Exec(t.Context(), sql, args...)
			return err
		})
		if err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	exec(w.Workspace.ID, `INSERT INTO oidc_providers (workspace_id, display_name, issuer, client_id) VALUES ($1, 'Acme SSO', 'https://idp.example', 'crm')`, w.Workspace.ID)
	for _, mode := range []string{"password", "oidc"} {
		exec(w.Workspace.ID, "UPDATE workspaces SET sign_in_mode = $1 WHERE id = $2", mode, w.Workspace.ID)
		r = c.do(t, http.MethodGet, "/v1/auth/methods", nil)
		provider, _ := r.body["oidc"].(map[string]any)
		if r.status != http.StatusOK || r.body["mode"] != mode || provider["displayName"] != "Acme SSO" {
			t.Fatalf("%s mode with a provider: %d %s", mode, r.status, r.raw)
		}
	}
	// Another workspace's provider is not this one's.
	r = e.client(other.host()).do(t, http.MethodGet, "/v1/auth/methods", nil)
	if _, present := r.body["oidc"]; r.body["mode"] != "password" || present {
		t.Fatalf("the other workspace: %s", r.raw)
	}
	if r = e.client("nowhere."+baseDomain).do(t, http.MethodGet, "/v1/auth/methods", nil); r.status != http.StatusNotFound || r.code() != "workspace_not_found" {
		t.Fatalf("no workspace: %d %s", r.status, r.raw)
	}
}

// The sign-in modes the public contract lists for GET /v1/auth/methods are the workspace's modes.
func TestSignInMethodsModeEnumListsTheModes(t *testing.T) {
	f, ok := reflect.TypeFor[auth.SignInMethods]().FieldByName("Mode")
	if !ok {
		t.Fatal("SignInMethods has no Mode field")
	}
	if got, want := strings.Split(f.Tag.Get("enum"), ","), []string{oidc.ModePassword, oidc.ModeOIDC}; !slices.Equal(got, want) {
		t.Errorf("SignInMethods.Mode enum = %v, want %v", got, want)
	}
}
