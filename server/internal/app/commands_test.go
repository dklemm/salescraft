package app

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chaordic-io/crm/server/internal/auth"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/customfield"
	"github.com/chaordic-io/crm/server/internal/httpapi"
	"github.com/chaordic-io/crm/server/internal/money"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/testutil"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

type pingInput struct{}

type pingOutput struct{}

// No placeholder command ships: the server's registry holds only real commands, and each is exposed.
func TestCommandsAreMountedUnderV1(t *testing.T) {
	if Commands(nil) == nil {
		t.Fatal("no registry")
	}
	ping := command.Define(command.Info{Name: "test.ping", Permission: command.PermData},
		func(context.Context, command.Tx, *command.Actor, pingInput) (pingOutput, []command.EntityRef, error) {
			return pingOutput{}, nil, nil
		})
	f := newFixture(t)
	f.app.MountCommands(command.NewLayer(nil, command.MustRegistry(ping)), httpapi.Unauthenticated)
	srv := f.server(t)

	resp := do(t, http.MethodPost, srv.URL+httpapi.CommandPathPrefix+"test.ping", nil)
	var p httpapi.Problem
	if err := json.Unmarshal([]byte(resp.Body), &p); err != nil {
		t.Fatalf("body %q: %v", resp.Body, err)
	}
	if resp.StatusCode != http.StatusUnauthorized || p.Code != "unauthenticated" || p.TraceID != traceID(t, resp) {
		t.Errorf("POST without credentials = %d %+v", resp.StatusCode, p)
	}
	// The span is named after the command's route.
	var named bool
	for _, s := range f.spans.Ended() {
		named = named || s.Name() == "POST "+httpapi.CommandPathPrefix+"test.ping"
	}
	if !named {
		t.Error("no span named after the command's route")
	}
}

// The workspace, invite, catalogue and custom field commands are exposed; the operator command that creates
// workspaces and the sign-in commands (run by the auth service as the person signing in) are not.
func TestCommandsHoldTheWorkspaceCommands(t *testing.T) {
	var names []string
	for _, c := range Commands(nil).All() {
		names = append(names, c.Info().Name)
	}
	want := []string{
		"business_line.archive", "business_line.create", "business_line.restore", "business_line.update",
		"custom_field.archive", "custom_field.create", "custom_field.reorder", "custom_field.update",
		"invite.create", "invite.revoke",
		"lost_reason.archive", "lost_reason.create", "lost_reason.reorder", "lost_reason.update",
		"membership.change", "membership.change_access", "membership.change_role", "membership.remove",
		"pipeline.archive", "pipeline.create", "pipeline.update",
		"product.archive", "product.create", "product.update",
		"stage.create", "stage.delete", "stage.reorder", "stage.update",
		"user.set_locale", "workspace.rename",
	}
	if !slices.Equal(names, want) {
		t.Errorf("commands %v, want %v", names, want)
	}
}

// MountAPI serves /v1 for the workspace the host names: a host that names none is 404
// workspace_not_found; on a workspace's host, commands and sign-in need a session. Health checks need
// no workspace.
func TestMountAPI(t *testing.T) {
	d := testutil.NewDB(t)
	st := store.New(d.App)
	svc := auth.New(&auth.Config{Store: st, Origins: auth.Origins{BaseDomain: "crm.test"}, SessionKey: make([]byte, 32)})
	out, err := workspace.Create(t.Context(), st, svc, workspace.CreateInput{Slug: testutil.WorkspaceSlug(), Name: "Acme", OwnerEmail: "olive@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	f := newFixture(t)
	f.app.MountAPI(command.NewLayer(st, Commands(svc)), svc, Queries(st, svc))
	srv := f.server(t)
	send := func(method, host, path string) (int, string) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, srv.URL+path, http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = host
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		var p httpapi.Problem
		_ = json.NewDecoder(resp.Body).Decode(&p) // a body that is no problem leaves the code empty
		return resp.StatusCode, p.Code
	}
	host := out.Workspace.Slug + ".crm.test"
	for _, tt := range []struct {
		method, host, path string
		status             int
		code               string
	}{
		{http.MethodGet, "nowhere.crm.test", "/v1/auth/me", 404, "workspace_not_found"},
		{http.MethodPost, "crm.test", httpapi.CommandPathPrefix + "workspace.rename", 404, "workspace_not_found"},
		{http.MethodGet, host, "/v1/auth/me", 401, "unauthenticated"},
		{http.MethodPost, host, httpapi.CommandPathPrefix + "workspace.rename", 401, "unauthenticated"},
		{http.MethodGet, host, "/v1/members", 401, "unauthenticated"},
		{http.MethodGet, "nowhere.crm.test", "/v1/invites", 404, "workspace_not_found"},
		{http.MethodGet, "nowhere.crm.test", "/healthz", 200, ""},
	} {
		if status, code := send(tt.method, tt.host, tt.path); status != tt.status || code != tt.code {
			t.Errorf("%s %s%s = %d %q, want %d %q", tt.method, tt.host, tt.path, status, code, tt.status, tt.code)
		}
	}
}

// The server's queries over REST with a session: every member reads the members and their own lines;
// only owners and admins read the open invites.
func TestQueriesOverREST(t *testing.T) {
	d := testutil.NewDB(t)
	st := store.New(d.App)
	svc := auth.New(&auth.Config{Store: st, Origins: auth.Origins{BaseDomain: "crm.test"}, SessionKey: make([]byte, 32)})
	out, err := workspace.Create(t.Context(), st, svc, workspace.CreateInput{Slug: testutil.WorkspaceSlug(), Name: "Acme", OwnerEmail: "olive@example.com", OwnerName: "Olive"})
	if err != nil {
		t.Fatal(err)
	}
	_, token, _ := strings.Cut(out.SetPasswordLink, "#token=")
	signed, err := svc.SetPassword(t.Context(), out.Workspace.ID, token, "a long enough password")
	if err != nil {
		t.Fatal(err)
	}
	f := newFixture(t)
	f.app.MountAPI(command.NewLayer(st, Commands(svc)), svc, Queries(st, svc))
	srv := f.server(t)
	host := out.Workspace.Slug + ".crm.test"
	query := func(path string) (int, map[string]any) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+path, http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = host
		req.AddCookie(svc.Cookies().Session(signed.Token, signed.Session.ExpiresAt, time.Now()))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		var body map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&body) // an empty body leaves it nil
		return resp.StatusCode, body
	}
	status, body := query("/v1/members")
	members, _ := body["members"].([]any)
	if status != http.StatusOK || len(members) != 1 {
		t.Fatalf("members: %d %v", status, body)
	}
	if m, _ := members[0].(map[string]any); m["email"] != "olive@example.com" || m["role"] != "owner" {
		t.Errorf("member %v", m)
	}
	if lstatus, lbody := query("/v1/business-lines"); lstatus != http.StatusOK || lbody["businessLines"] == nil {
		t.Errorf("business lines: %d %v", lstatus, lbody)
	}
	if istatus, ibody := query("/v1/invites"); istatus != http.StatusOK || ibody["invites"] == nil {
		t.Errorf("invites: %d %v", istatus, ibody)
	}
	status, body = query("/v1/currencies")
	currencies, _ := body["currencies"].([]any)
	if status != http.StatusOK || len(currencies) != len(money.Currencies()) {
		t.Fatalf("currencies: %d %v", status, body)
	}
	found := false
	for _, c := range currencies {
		if m, _ := c.(map[string]any); m["code"] == "JPY" {
			found = m["exponent"] == float64(0)
		}
	}
	if !found {
		t.Errorf("JPY with exponent 0 not in %v", currencies)
	}

	// The catalogue: a line created with its first pipeline, read back over REST (R-3.2.2).
	owner, aerr := workspace.ActorFor(t.Context(), st, out.Workspace.ID, out.Owner.ID)
	if aerr != nil {
		t.Fatal(aerr)
	}
	res, rerr := command.NewLayer(st, Commands(svc)).Run(t.Context(), owner, "business_line.create",
		workspace.CreateBusinessLineInput{Name: "Advisory", PipelineTemplate: pipeline.TemplateConsulting}, command.Options{})
	if rerr != nil {
		t.Fatal(rerr)
	}
	line, _ := res.Output.(workspace.BusinessLine)
	list := func(m map[string]any, key string) []any {
		l, _ := m[key].([]any)
		return l
	}
	status, body = query("/v1/pipelines?businessLine=" + line.ID.String())
	pipelines := list(body, "pipelines")
	if status != http.StatusOK || len(pipelines) != 1 {
		t.Fatalf("pipelines: %d %v", status, body)
	}
	if p, _ := pipelines[0].(map[string]any); p["name"] != "Advisory" || p["motionType"] != "consulting" || len(list(p, "stages")) != 5 {
		t.Errorf("pipeline %v", p)
	}
	if status, body = query("/v1/lost-reasons"); status != http.StatusOK || len(list(body, "lostReasons")) != 6 {
		t.Errorf("lost reasons: %d %v", status, body)
	}
	if status, body = query("/v1/products?archived=true"); status != http.StatusOK || body["products"] == nil {
		t.Errorf("products: %d %v", status, body)
	}
	if status, body = query("/v1/business-lines?archived=true"); status != http.StatusOK || len(list(body, "businessLines")) != 1 {
		t.Errorf("business lines: %d %v", status, body)
	}
	if status, body = query("/v1/pipelines?businessLine=abc"); status != http.StatusUnprocessableEntity || body["code"] != "invalid_input" {
		t.Errorf("a malformed line id: %d %v", status, body)
	}

	// Custom fields (docs/SPEC.md §3.8): a deal field of the line, read back over REST.
	_, rerr = command.NewLayer(st, Commands(svc)).Run(t.Context(), owner, "custom_field.create", customfield.CreateCustomFieldInput{
		EntityType: customfield.EntityDeal, BusinessLineID: &line.ID, Key: "fee_basis", Label: "Fee basis", Type: customfield.TypeSingleSelect,
		Options: []customfield.Option{{Key: "fixed", Label: "Fixed"}},
	}, command.Options{})
	if rerr != nil {
		t.Fatal(rerr)
	}
	status, body = query("/v1/custom-fields?entityType=deal&businessLine=" + line.ID.String())
	fields := list(body, "customFields")
	if status != http.StatusOK || len(fields) != 1 {
		t.Fatalf("custom fields: %d %v", status, body)
	}
	if f, _ := fields[0].(map[string]any); f["key"] != "fee_basis" || f["businessLineId"] != line.ID.String() || len(list(f, "options")) != 1 {
		t.Errorf("custom field %v", f)
	}
	if status, body = query("/v1/custom-fields?entityType=person"); status != http.StatusOK || len(list(body, "customFields")) != 0 {
		t.Errorf("person fields: %d %v", status, body)
	}
	if status, body = query("/v1/custom-fields?entityType=invoice"); status != http.StatusUnprocessableEntity || body["code"] != "invalid_input" {
		t.Errorf("an unknown entity type: %d %v", status, body)
	}
}

// Each query is tagged with the resource as its commands name it (the prefix of their names), so the
// contract has one tag per resource, never invite and invites side by side. A resource no command
// changes (currency) has a tag of its own, in the singular like the others (docs/SPEC.md §5.3).
func TestQueriesShareTheirCommandsTags(t *testing.T) {
	tags := map[string]bool{}
	for _, c := range Commands(nil).All() {
		tags[strings.SplitN(c.Info().Name, ".", 2)[0]] = true
	}
	withoutCommands := map[string]bool{"currency": true}
	for _, q := range Queries(nil, nil) {
		if !tags[q.Tag] && !withoutCommands[q.Tag] {
			t.Errorf("%s is tagged %q, which no command uses", q.ID, q.Tag)
		}
	}
	for tag := range withoutCommands {
		if tags[tag] {
			t.Errorf("%s has commands now: drop it from the tags without commands", tag)
		}
	}
}
