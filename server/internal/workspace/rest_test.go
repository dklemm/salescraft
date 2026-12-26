package workspace_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/httpapi"
	"github.com/chaordic-io/crm/server/internal/testutil"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// The test's authenticator: the user named by this header, in the workspace named by the other, as
// their membership says now (sign-in comes with task foundation/05).
const (
	userHeader      = "X-Test-User"
	workspaceHeader = "X-Test-Workspace"
)

// Every workspace command over REST (E11: each command has a test per adapter): its route, its
// output, and its expected outcomes as problems.
func TestWorkspaceCommandsOverREST(t *testing.T) {
	e := newEnv(t)
	logger, _ := testutil.CaptureLogs(t)
	router := chi.NewRouter()
	httpapi.Mount(router, e.layer, func(r *http.Request) (command.Actor, error) {
		ws, errW := uuid.Parse(r.Header.Get(workspaceHeader))
		user, errU := uuid.Parse(r.Header.Get(userHeader))
		if errW != nil || errU != nil {
			return command.Actor{}, command.ErrUnauthenticated
		}
		a, err := workspace.ActorFor(r.Context(), e.store, ws, user)
		if err != nil {
			return command.Actor{}, command.ErrUnauthenticated
		}
		return *a, nil
	}, logger)
	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)

	r := newRoles(t, e)
	post := func(actor *command.Actor, name string, in any) (int, map[string]any) {
		t.Helper()
		body, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+httpapi.CommandPathPrefix+name, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(workspaceHeader, actor.Workspace.String())
		req.Header.Set(userHeader, actor.ID.String())
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		var out map[string]any
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatalf("%s: decode: %v", name, err)
		}
		return resp.StatusCode, out
	}

	steps := []struct {
		actor  *command.Actor
		name   string
		in     any
		status int
		check  string // a field of the output, or the problem's code
	}{
		{r.admin, "workspace.rename", map[string]any{"name": "Acme Group"}, 200, "name"},
		{r.member, "workspace.rename", map[string]any{"name": "Mine"}, 403, "forbidden"},
		{r.owner, "workspace.rename", map[string]any{"name": ""}, 422, "invalid_input"},
		{r.admin, "business_line.create", map[string]any{"name": "Consulting"}, 200, "id"},
		{r.admin, "business_line.create", map[string]any{"name": "consulting"}, 409, "business_line_name_taken"},
		{r.admin, "membership.change_role", map[string]any{"membershipId": r.membM, "role": "admin"}, 200, "role"},
		{r.admin, "membership.change_role", map[string]any{"membershipId": r.membM, "role": "owner"}, 403, "forbidden"},
		{r.owner, "membership.change_role", map[string]any{"membershipId": r.ownerM, "role": "member"}, 409, "last_owner"},
		{r.owner, "membership.change_role", map[string]any{"membershipId": r.membM, "role": "boss"}, 422, "invalid_input"},
		{r.owner, "membership.change_access", map[string]any{"membershipId": r.membM, "allLines": false, "businessLines": []uuid.UUID{uuid.Must(uuid.NewV7())}}, 422, "access_fixed_for_role"},
		{r.owner, "membership.change_role", map[string]any{"membershipId": r.membM, "role": "member"}, 200, "access"},
		{r.owner, "membership.change_access", map[string]any{"membershipId": r.membM, "allLines": false, "businessLines": []uuid.UUID{uuid.Must(uuid.NewV7())}}, 404, "business_line_not_found"},
		{r.owner, "membership.change_access", map[string]any{"membershipId": r.membM, "allLines": true}, 200, "access"},
		{r.owner, "membership.change", map[string]any{"membershipId": r.membM, "role": "admin", "allLines": false, "businessLines": []uuid.UUID{uuid.Must(uuid.NewV7())}}, 422, "access_fixed_for_role"},
		{r.admin, "membership.change", map[string]any{"membershipId": r.membM, "role": "owner", "allLines": true}, 403, "forbidden"},
		// A member's chosen set may be empty since R-2.3 was relaxed for people who join with no lines
		// (docs/decisions/2026-12-22-sign-in-is-per-workspace-either-passwords-or-one-oidc-provid.md);
		// it was 422 invalid_input before. Both all lines and a set is still refused.
		{r.owner, "membership.change", map[string]any{"membershipId": r.membM, "role": "member", "allLines": false}, 200, "access"},
		{r.owner, "membership.change", map[string]any{"membershipId": r.membM, "role": "member", "allLines": true, "businessLines": []uuid.UUID{uuid.Must(uuid.NewV7())}}, 422, "invalid_input"},
		{r.owner, "membership.change", map[string]any{"membershipId": r.membM, "role": "member", "allLines": false, "businessLines": []uuid.UUID{uuid.Must(uuid.NewV7())}}, 404, "business_line_not_found"},
		{r.owner, "membership.change", map[string]any{"membershipId": r.membM, "role": "admin", "allLines": true}, 200, "role"},
		{r.admin, "membership.remove", map[string]any{"membershipId": r.ownerM}, 403, "forbidden"},
		{r.admin, "membership.remove", map[string]any{"membershipId": r.membM}, 200, "removed"},
		{r.admin, "membership.remove", map[string]any{"membershipId": r.membM}, 404, "membership_not_found"},
	}
	for _, s := range steps {
		status, out := post(s.actor, s.name, s.in)
		_, hasField := out[s.check]
		if status != s.status || (status == 200 && !hasField) || (status != 200 && out["code"] != s.check) {
			t.Errorf("%s by %s = %d %v; want %d with %s", s.name, s.actor.Role, status, out, s.status, s.check)
		}
	}
}
