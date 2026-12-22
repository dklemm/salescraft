package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/activity"
	"github.com/chaordic-io/crm/server/internal/auth"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/customfield"
	"github.com/chaordic-io/crm/server/internal/httpapi"
	"github.com/chaordic-io/crm/server/internal/lead"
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

// The workspace, invite, catalogue, custom field, contact, deal, activity, note, ingest key, prospect list, touch, lead, agent, outreach rule and insight commands are exposed; the operator command that creates
// workspaces and the sign-in commands (run by the auth service as the person signing in) are not.
// ingest.record is in the registry (inbound/07, docs/SPEC.md R-3.10.6) but runs from the ingest endpoint
// only: no REST route exposes it (httpapi.Exposed).
func TestCommandsHoldTheWorkspaceCommands(t *testing.T) {
	var names []string
	for _, c := range Commands(nil).All() {
		names = append(names, c.Info().Name)
	}
	want := []string{
		"activity.complete", "activity.create", "activity.delete", "activity.reopen", "activity.restore", "activity.update",
		"activity_type.archive", "activity_type.create", "activity_type.update",
		"agent.create", "agent.deactivate", "agent.reactivate", "agent.set_policy", "agent.update",
		"agent_token.create", "agent_token.revoke",
		"business_line.archive", "business_line.create", "business_line.restore", "business_line.update",
		"capture.submit", "capture_token.create", "capture_token.rename", "capture_token.revoke",
		"custom_field.archive", "custom_field.create", "custom_field.reorder", "custom_field.update",
		"deal.add_person", "deal.create", "deal.delete", "deal.lose", "deal.move", "deal.remove_person",
		"deal.reopen", "deal.restore", "deal.update", "deal.win",
		"import.discard", "import.run", "import.upload",
		"ingest.record", "ingest_key.create", "ingest_key.revoke",
		"insight.accept", "insight.create", "insight.dismiss",
		"invite.create", "invite.revoke",
		"lead.convert", "lead.create", "lead.delete", "lead.disqualify", "lead.qualify", "lead.reopen", "lead.restore",
		"lead.set_score", "lead.update",
		"lost_reason.archive", "lost_reason.create", "lost_reason.reorder", "lost_reason.update",
		"membership.change", "membership.change_access", "membership.change_role", "membership.remove",
		"membership.unblock", // docs/SPEC.md R-4.5.34, task auth/04
		"note.create", "note.delete", "note.pin", "note.restore", "note.update",
		"oauth.authorize", "oauth.deny", "oauth_grant.revoke",
		"oidc_provider.remove", "oidc_provider.set", // docs/SPEC.md §4.5, task auth/01
		"organisation.create", "organisation.delete", "organisation.merge", "organisation.restore", "organisation.update",
		"outreach.add_rule", "outreach.remove_rule", "outreach.unverify_country", "outreach.verify_country",
		"outreach_draft.create", "outreach_draft.discard", "outreach_draft.mark_sent",
		"person.create", "person.delete", "person.link_organisation", "person.merge", "person.restore", "person.unlink_organisation", "person.update",
		"pipeline.archive", "pipeline.create", "pipeline.update", "pql_rule.create", "pql_rule.delete", "pql_rule.update",
		"product.archive", "product.create", "product.update",
		"proposal.approve", "proposal.reject",
		"prospect_list.add_members", "prospect_list.archive", "prospect_list.create", "prospect_list.remove_members",
		"prospect_list.set_member_status", "prospect_list.unarchive", "prospect_list.update",
		"relationship.create", "relationship.delete", "relationship.update",
		"stage.create", "stage.delete", "stage.reorder", "stage.update",
		"touch.log", "user.set_locale", "workspace.rename",
		"workspace.set_sign_in_mode", // docs/SPEC.md R-4.5.31, task auth/03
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
	f.app.MountAPI(command.NewLayer(st, Commands(svc)), svc, Queries(st, svc, WithReports(f.reports...), WithAnalysis(f.analysis...)))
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

// sessionClient is a workspace whose owner is signed in, the API mounted for it, and query, which
// GETs a path of it with the owner's session and answers the status and the JSON body.
type sessionClient struct {
	db    *testutil.DB
	st    *store.Store
	svc   *auth.Service
	out   workspace.CreateOutput
	query func(path string) (int, map[string]any)
	// post runs the command with the body as the signed-in owner (the session cookie and its CSRF token).
	post func(command string, body any) (int, map[string]any)
	// postKeyed is post with an Idempotency-Key.
	postKeyed func(command, key string, body any) (int, map[string]any)
	// postTo posts the body to the path as the signed-in owner.
	postTo func(path string, body any) (int, map[string]any)
	// f is the app's fixture: the spans and logs the requests leave.
	f fixture
}

// newSessionClient is the owner of a new workspace signed in on crmd's API; setup changes the app's
// fixture before the API is mounted (its telemetry, say).
func newSessionClient(t *testing.T, setup ...func(*fixture)) sessionClient {
	t.Helper()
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
	for _, s := range setup {
		s(&f)
	}
	if f.crm {
		f.app.MountCRM(st, svc)
	} else {
		f.app.MountAPI(command.NewLayer(st, Commands(svc)), svc, Queries(st, svc, WithReports(f.reports...), WithAnalysis(f.analysis...)))
	}
	srv := f.server(t)
	host := out.Workspace.Slug + ".crm.test"
	send := func(method, path string, payload []byte, key string) (int, map[string]any) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, srv.URL+path, bytes.NewReader(payload))
		if err != nil {
			t.Fatal(err)
		}
		req.Host = host
		if key != "" {
			req.Header.Set(httpapi.HeaderIdempotencyKey, key)
		}
		req.AddCookie(svc.Cookies().Session(signed.Token, signed.Session.ExpiresAt, time.Now()))
		if method != http.MethodGet {
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set(auth.HeaderCSRF, signed.Me.CSRFToken)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		var body map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&body) // an empty body leaves it nil
		return resp.StatusCode, body
	}
	query := func(path string) (int, map[string]any) {
		t.Helper()
		return send(http.MethodGet, path, nil, "")
	}
	postKeyed := func(name, key string, body any) (int, map[string]any) {
		t.Helper()
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		return send(http.MethodPost, "/v1/commands/"+name, b, key)
	}
	postTo := func(path string, body any) (int, map[string]any) {
		t.Helper()
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		return send(http.MethodPost, path, b, "")
	}
	post := func(name string, body any) (int, map[string]any) {
		t.Helper()
		return postKeyed(name, "", body)
	}
	return sessionClient{db: d, st: st, svc: svc, out: out, query: query, post: post, postKeyed: postKeyed, postTo: postTo, f: f}
}

// The server's queries over REST with a session: every member reads the members and their own lines;
// only owners and admins read the open invites.
func TestQueriesOverREST(t *testing.T) {
	sc := newSessionClient(t)
	st, svc, out, query := sc.st, sc.svc, sc.out, sc.query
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
	// R-4.5.34: the blocked people, for owners and admins (none: the workspace signs in with passwords).
	if bstatus, bbody := query("/v1/members/blocked"); bstatus != http.StatusOK || bbody["blocked"] == nil {
		t.Errorf("blocked: %d %v", bstatus, bbody)
	}
	// R-4.5.23: the sign-in settings, for owners and admins.
	if sstatus, sbody := query("/v1/settings/sign-in"); sstatus != http.StatusOK || sbody["mode"] != "password" || sbody["provider"] != nil ||
		sbody["redirectUri"] != "https://"+out.Workspace.Slug+".crm.test/v1/auth/oidc/callback" {
		t.Errorf("sign-in settings: %d %v", sstatus, sbody)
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

	// People and organisations (docs/SPEC.md §3.3): lists by name a page at a time, and a record's page.
	run := func(name string, in any) any {
		t.Helper()
		res, err := command.NewLayer(st, Commands(svc)).Run(t.Context(), owner, name, in, command.Options{})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return res.Output
	}
	var anna contact.PersonCreated
	for _, n := range []string{"Carla", "Anna", "Bruno"} {
		out, _ := run("person.create", contact.CreatePersonInput{Name: n, Emails: []string{strings.ToLower(n) + "@example.com"}}).(contact.PersonCreated)
		if n == "Anna" {
			anna = out
		}
	}
	acme, _ := run("organisation.create", contact.CreateOrganisationInput{Name: "Acme", Domains: []string{"acme.example"}}).(contact.OrganisationCreated)
	run("relationship.create", contact.CreateRelationshipInput{BusinessLineID: line.ID, PersonID: &anna.ID, Status: contact.StatusCustomer})
	status, body = query("/v1/people?limit=2")
	page := list(body, "people")
	next, _ := body["nextCursor"].(string)
	if status != http.StatusOK || len(page) != 2 || next == "" {
		t.Fatalf("people, first page: %d %v", status, body)
	}
	if p, _ := page[0].(map[string]any); p["name"] != "Anna" || len(list(p, "relationships")) != 1 {
		t.Errorf("first person %v", p)
	}
	status, body = query("/v1/people?limit=2&cursor=" + next)
	if page = list(body, "people"); status != http.StatusOK || len(page) != 1 || body["nextCursor"] != nil {
		t.Errorf("people, last page: %d %v", status, body)
	}
	if status, body = query("/v1/people?q=ANNA&businessLine=" + line.ID.String() + "&status=customer&country=ch&deleted=true"); status != http.StatusOK || body["people"] == nil {
		t.Errorf("people, filtered: %d %v", status, body)
	}
	// Each filter reaches the reader as itself: a dropped or swapped one changes an answer below.
	names := func(path, key string) []string {
		t.Helper()
		code, got := query(path)
		if code != http.StatusOK {
			t.Fatalf("%s: %d %v", path, code, got)
		}
		out := []string{}
		for _, r := range list(got, key) {
			m, _ := r.(map[string]any)
			n, _ := m["name"].(string)
			out = append(out, n)
		}
		return out
	}
	for path, want := range map[string][]string{
		"/v1/people?q=ANNA": {"Anna"},
		"/v1/people?businessLine=" + line.ID.String() + "&status=customer": {"Anna"},
		"/v1/people?status=customer":                                       {"Anna"},
		"/v1/people?businessLine=" + line.ID.String() + "&status=prospect": {},
		"/v1/people?businessLine=" + owner.ID.String():                     {},
		"/v1/people?owner=" + owner.ID.String():                            {"Anna", "Bruno", "Carla"},
		"/v1/people?owner=" + line.ID.String():                             {},
		"/v1/people?country=ch":                                            {},
	} {
		if got := names(path, "people"); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", path, got, want)
		}
	}
	run("person.update", contact.UpdatePersonInput{PersonID: anna.ID, Country: new("ch")})
	if got := names("/v1/people?country=ch", "people"); !slices.Equal(got, []string{"Anna"}) {
		t.Errorf("people of CH: %v, want [Anna]", got)
	}
	run("person.delete", contact.PersonInput{PersonID: anna.ID})
	if got := names("/v1/people?q=anna", "people"); len(got) != 0 {
		t.Errorf("a deleted person listed: %v", got)
	}
	if got := names("/v1/people?q=anna&deleted=true", "people"); !slices.Equal(got, []string{"Anna"}) {
		t.Errorf("deleted=true: %v, want [Anna]", got)
	}
	run("person.restore", contact.PersonInput{PersonID: anna.ID})
	if status, body = query("/v1/people?cursor=not-a-cursor"); status != http.StatusUnprocessableEntity || body["code"] != "invalid_input" {
		t.Errorf("people, a forged cursor: %d %v", status, body)
	}
	if status, body = query("/v1/people?status=friend"); status != http.StatusUnprocessableEntity {
		t.Errorf("people, an unknown status: %d %v", status, body)
	}
	if status, body = query("/v1/people/" + anna.ID.String()); status != http.StatusOK || body["name"] != "Anna" || len(list(body, "emails")) != 1 {
		t.Errorf("a person: %d %v", status, body)
	}
	if status, body = query("/v1/people/" + uuid.Must(uuid.NewV7()).String()); status != http.StatusNotFound || body["code"] != "person_not_found" {
		t.Errorf("no such person: %d %v", status, body)
	}
	if status, body = query("/v1/organisations?q=acme"); status != http.StatusOK || len(list(body, "organisations")) != 1 {
		t.Errorf("organisations: %d %v", status, body)
	}
	if status, body = query("/v1/organisations/" + acme.ID.String()); status != http.StatusOK || body["peopleCount"] != float64(0) || len(list(body, "domains")) != 1 {
		t.Errorf("an organisation: %d %v", status, body)
	}
	if status, body = query("/v1/organisations/abc"); status != http.StatusUnprocessableEntity {
		t.Errorf("a malformed organisation id: %d %v", status, body)
	}
	if status, body = query("/v1/organisations/" + uuid.Must(uuid.NewV7()).String()); status != http.StatusNotFound || body["code"] != "organisation_not_found" {
		t.Errorf("no such organisation: %d %v", status, body)
	}
	// Organisations a page at a time, by name, as people are.
	for _, n := range []string{"Delta", "Beta"} {
		run("organisation.create", contact.CreateOrganisationInput{Name: n})
	}
	var orgs []string
	path := "/v1/organisations?limit=2"
	for pages := 0; ; pages++ {
		status, body = query(path)
		if status != http.StatusOK || pages > 2 {
			t.Fatalf("organisations, page %d: %d %v", pages, status, body)
		}
		page := list(body, "organisations")
		for _, o := range page {
			m, _ := o.(map[string]any)
			n, _ := m["name"].(string)
			orgs = append(orgs, n)
		}
		next, _ := body["nextCursor"].(string)
		if next == "" {
			if len(page) != 1 {
				t.Errorf("organisations, last page: %v", body)
			}
			break
		}
		path = "/v1/organisations?limit=2&cursor=" + next
	}
	if !slices.Equal(orgs, []string{"Acme", "Beta", "Delta"}) {
		t.Errorf("organisations by page: %v, want [Acme Beta Delta]", orgs)
	}
}

// Each query is tagged with the resource as its commands name it (the prefix of their names), so the
// contract has one tag per resource, never invite and invites side by side. A resource no command
// changes (currency, timeline, search) has a tag of its own, in the singular like the others (docs/SPEC.md §5.3).
func TestQueriesShareTheirCommandsTags(t *testing.T) {
	tags := map[string]bool{}
	for _, c := range Commands(nil).All() {
		tags[strings.SplitN(c.Info().Name, ".", 2)[0]] = true
	}
	withoutCommands := map[string]bool{"currency": true, "timeline": true, "search": true, "report": true, "analysis": true}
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

// Every status field of the contract offers exactly contact.Statuses, so a status added to the domain
// is one the queries and commands accept, never a 422 from a tag written out by hand.
func TestStatusEnumTagsAreStatuses(t *testing.T) {
	names := make([]string, len(contact.Statuses))
	for i, s := range contact.Statuses {
		names[i] = string(s)
	}
	want := strings.Join(names, ",")
	status := reflect.TypeFor[contact.Status]()
	found := 0
	for _, typ := range []reflect.Type{
		reflect.TypeFor[ContactsInput](), reflect.TypeFor[contact.Relationship](),
		reflect.TypeFor[contact.CreateRelationshipInput](), reflect.TypeFor[contact.UpdateRelationshipInput](),
	} {
		for f := range typ.Fields() {
			if f.Type != status && f.Type != reflect.PointerTo(status) {
				continue
			}
			found++
			if got := f.Tag.Get("enum"); got != want {
				t.Errorf("%s.%s enum %q, want %q", typ.Name(), f.Name, got, want)
			}
		}
	}
	if found != 4 {
		t.Errorf("%d Status fields, want 4", found)
	}
}

// GET /v1/activities?lead= keeps the activities linked to that lead, with the usual line access: a
// member who may not work in the lead's line gets none of them, while one who may gets them
// (docs/SPEC.md R-3.7.7, R-3.7.10). A malformed lead id is 422 on query.lead.
func TestActivitiesLeadFilterOverREST(t *testing.T) {
	w := newMemberREST(t, func(_, outbound uuid.UUID) auth.InviteCreateInput {
		return auth.InviteCreateInput{Email: "mo@example.com", Role: command.RoleMember, Lines: []uuid.UUID{outbound}}
	}, nil)
	run, get := w.run, w.get
	ann, _ := run("lead.create", lead.CreateLeadInput{BusinessLineID: w.inbound, Person: &contact.CreatePersonInput{Name: "Ann"}}).(lead.Lead)
	bob, _ := run("lead.create", lead.CreateLeadInput{BusinessLineID: w.outbound, Person: &contact.CreatePersonInput{Name: "Bob"}}).(lead.Lead)
	for _, a := range []struct {
		subject string
		lead    uuid.UUID
	}{{"Call Ann", ann.ID}, {"Mail Ann", ann.ID}, {"Call Bob", bob.ID}} {
		run("activity.create", activity.CreateActivityInput{
			ActivityFields: activity.ActivityFields{Type: "call", Subject: a.subject, DueDate: time.Now().UTC().AddDate(0, 0, 3).Format(time.DateOnly)},
			Links:          activity.Links{LeadID: &a.lead},
		})
	}

	subjects := func(path string, asOwner bool) []string {
		t.Helper()
		status, body := get(path, asOwner)
		if status != http.StatusOK {
			t.Fatalf("%s: %d %v", path, status, body)
		}
		got := []string{}
		for _, r := range asList(body, "activities") {
			m, _ := r.(map[string]any)
			if m["leadId"] == nil {
				t.Errorf("%s: %v carries no leadId", path, m)
			}
			s, _ := m["subject"].(string)
			got = append(got, s)
		}
		slices.Sort(got)
		return got
	}
	for _, c := range []struct {
		who     string
		asOwner bool
		lead    uuid.UUID
		want    []string
	}{
		{"owner", true, ann.ID, []string{"Call Ann", "Mail Ann"}},
		{"owner", true, bob.ID, []string{"Call Bob"}},
		{"member of Outbound", false, ann.ID, []string{}},
		{"member of Outbound", false, bob.ID, []string{"Call Bob"}},
		{"owner", true, uuid.New(), []string{}},
	} {
		path := "/v1/activities?lead=" + c.lead.String()
		if got := subjects(path, c.asOwner); !slices.Equal(got, c.want) {
			t.Errorf("%s, %s: %v, want %v", c.who, path, got, c.want)
		}
	}
	if got := subjects("/v1/activities?due=upcoming&lead="+ann.ID.String(), true); !slices.Equal(got, []string{"Call Ann", "Mail Ann"}) {
		t.Errorf("due=upcoming with the lead: %v", got)
	}
	if got := subjects("/v1/activities?due=done&lead="+ann.ID.String(), true); len(got) != 0 {
		t.Errorf("due=done with the lead: %v, want none", got)
	}
	status, body := get("/v1/activities?lead=not-a-uuid", true)
	if status != http.StatusUnprocessableEntity || !strings.Contains(fmt.Sprint(body), "query.lead") {
		t.Errorf("a malformed lead: %d %v", status, body)
	}
}
