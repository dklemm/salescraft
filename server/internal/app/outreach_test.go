package app

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/prospect"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// An agent reads the outreach rules and a contact's eligibility over REST before acting, and may not
// change the rules, whatever its policy (docs/SPEC.md R-3.14.5, R-3.14.6).
func TestOutreachOverREST(t *testing.T) {
	s := newAgentServer(t)
	line := runAs[workspace.BusinessLine](t, s, "business_line.create", workspace.CreateBusinessLineInput{Name: "Consulting"}).ID
	person := runAs[contact.PersonCreated](t, s, "person.create", contact.CreatePersonInput{Name: "Jonas", Country: "DE"}).ID

	status, _, out := s.send(t, http.MethodGet, "/v1/outreach/rules", s.host, s.read, "")
	if rules, _ := out["rules"].([]any); status != http.StatusOK || len(rules) != 3 {
		t.Errorf("outreach.rules: %d %v", status, out)
	}
	status, _, out = s.send(t, http.MethodGet, "/v1/outreach/verified-countries", s.host, s.read, "")
	if countries, ok := out["countries"].([]any); status != http.StatusOK || !ok || len(countries) != 0 {
		t.Errorf("outreach.verified_countries: %d %v", status, out)
	}

	path := "/v1/outreach/eligibility?businessLine=" + line.String() + "&person=" + person.String()
	status, _, out = s.send(t, http.MethodGet, path, s.host, s.read, "")
	channels, _ := out["channels"].([]any)
	if status != http.StatusOK || len(channels) != 4 {
		t.Fatalf("outreach.eligibility: %d %v", status, out)
	}
	email, _ := channels[0].(map[string]any)
	denials, _ := email["denials"].([]any)
	first, _ := denials[0].(map[string]any)
	if email["channel"] != "email" || email["outcome"] != "denied" || first["reason"] != "denied: cold email to DE (rule DACH-cold-email)" {
		t.Errorf("email: %v", email)
	}
	status, _, out = s.send(t, http.MethodGet, "/v1/outreach/eligibility?businessLine="+line.String(), s.host, s.read, "")
	// The message names the route's parameters, so a client correcting its request from it can.
	errs, _ := out["errors"].([]any)
	problem := map[string]any{}
	if len(errs) == 1 {
		problem, _ = errs[0].(map[string]any)
	}
	if status != http.StatusUnprocessableEntity || out["code"] != "invalid_input" ||
		problem["location"] != "query" || problem["message"] != "give exactly one of person and organisation" {
		t.Errorf("eligibility of no one: %d %v", status, out)
	}
	status, _, out = s.send(t, http.MethodGet, "/v1/outreach/eligibility?businessLine="+uuid.NewString()+"&person="+person.String(), s.host, s.read, "")
	if status != http.StatusNotFound || out["code"] != "business_line_not_found" {
		t.Errorf("eligibility in no line: %d %v", status, out)
	}

	if status, out := s.command(t, s.write, "outreach.verify_country", `{"country":"FR","note":"Looked it up"}`); status != http.StatusForbidden || out["code"] != "forbidden" {
		t.Errorf("an agent verifying a country: %d %v", status, out)
	}
}

// crmd's layer enforces the outreach rules (docs/SPEC.md R-3.14.4): an agent's cold email to a DE
// contact over REST is 403 outreach_denied, the problem naming the rule; drafting is refused alike;
// a warm basis lets both run. The person's, organisation's and list members' answers say so before
// anyone acts (R-3.14.5).
func TestOutreachEnforcedOverREST(t *testing.T) {
	s := newAgentServer(t)
	line := runAs[workspace.BusinessLine](t, s, "business_line.create", workspace.CreateBusinessLineInput{Name: "Consulting"}).ID
	person := runAs[contact.PersonCreated](t, s, "person.create", contact.CreatePersonInput{Name: "Jonas", Country: "DE"}).ID
	org := runAs[contact.OrganisationCreated](t, s, "organisation.create", contact.CreateOrganisationInput{Name: "Acme", Country: "CH"}).ID

	touch := `{"businessLineId":"` + line.String() + `","channel":"email","personId":"` + person.String() + `","summary":"Hello"}`
	status, out := s.command(t, s.write, "touch.log", touch)
	if status != http.StatusForbidden || out["code"] != "outreach_denied" || out["rule"] != "DACH-cold-email" ||
		out["detail"] != "denied: cold email to DE (rule DACH-cold-email)" || out["country"] != "DE" || out["channel"] != "email" ||
		out["overridable"] != true || out["personId"] != person.String() || out["traceId"] == nil {
		t.Errorf("an agent's cold email to DE: %d %v", status, out)
	}
	draft := `{"businessLineId":"` + line.String() + `","channel":"email","personId":"` + person.String() + `","body":"Hello"}`
	if code, refused := s.command(t, s.write, "outreach_draft.create", draft); code != http.StatusForbidden || refused["code"] != "outreach_denied" {
		t.Errorf("an agent's draft of a cold email to DE: %d %v", code, refused)
	}

	status, _, got := s.send(t, http.MethodGet, "/v1/people/"+person.String(), s.host, s.read, "")
	reach, _ := got["outreach"].([]any)
	if status != http.StatusOK || len(reach) != 1 {
		t.Fatalf("people.get: %d %v", status, got)
	}
	first, _ := reach[0].(map[string]any)
	channels, _ := first["channels"].([]any)
	email, _ := channels[0].(map[string]any)
	if first["businessLineId"] != line.String() || email["outcome"] != "denied" {
		t.Errorf("the person's outreach: %v", first)
	}
	status, _, got = s.send(t, http.MethodGet, "/v1/organisations/"+org.String(), s.host, s.read, "")
	if reach, _ := got["outreach"].([]any); status != http.StatusOK || len(reach) != 1 {
		t.Errorf("organisations.get: %d %v", status, got)
	}

	runAs[contact.Relationship](t, s, "relationship.create", contact.CreateRelationshipInput{
		BusinessLineID: line, PersonID: &person, ContactBasis: contact.BasisReferral, Status: contact.StatusActive,
	})
	if code, logged := s.command(t, s.write, "touch.log", touch); code != http.StatusOK {
		t.Errorf("an agent's email to a referral: %d %v", code, logged)
	}
	// crmd's layer counts its decisions (R-3.14.7): the touch and the draft refused, the touch allowed.
	decisions := outreachDecisions(t, s.metrics)
	if decisions["DACH-cold-email/denied/agent"] != 2 || decisions["none/allowed/agent"] != 1 {
		t.Errorf("crm_outreach_decisions_total = %v", decisions)
	}
	list := runAs[prospect.ProspectList](t, s, "prospect_list.create", prospect.CreateListInput{BusinessLineID: line, Name: "Q3", Channel: command.ChannelEmail})
	runAs[prospect.AddedProspectListMembers](t, s, "prospect_list.add_members", prospect.AddMembersInput{
		ListID: list.ID, BusinessLineID: line, Channel: command.ChannelEmail, PersonIDs: []uuid.UUID{person},
	})
	status, _, got = s.send(t, http.MethodGet, "/v1/prospect-lists/"+list.ID.String()+"/members", s.host, s.read, "")
	members, _ := got["members"].([]any)
	if status != http.StatusOK || len(members) != 1 {
		t.Fatalf("prospect_lists.members: %d %v", status, got)
	}
	m, _ := members[0].(map[string]any)
	if r, _ := m["outreach"].(map[string]any); r["channel"] != "email" || r["outcome"] != "allowed" {
		t.Errorf("the member's outreach: %v", m)
	}
	status, _, got = s.send(t, http.MethodGet, "/v1/outreach/drafts?person="+person.String(), s.host, s.read, "")
	if drafts, ok := got["drafts"].([]any); status != http.StatusOK || !ok || len(drafts) != 0 {
		t.Errorf("outreach_drafts.list: %d %v", status, got)
	}
}

// outreachDecisions are the counts of crm_outreach_decisions_total by rule/outcome/actor_kind.
func outreachDecisions(t *testing.T, reader *sdkmetric.ManualReader) map[string]int64 {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(t.Context(), &rm); err != nil {
		t.Fatal(err)
	}
	out := map[string]int64{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			sum, ok := m.Data.(metricdata.Sum[int64])
			if m.Name != "crm_outreach_decisions_total" || !ok {
				continue
			}
			for _, p := range sum.DataPoints {
				rule, _ := p.Attributes.Value("rule")
				outcome, _ := p.Attributes.Value("outcome")
				kind, _ := p.Attributes.Value("actor_kind")
				out[rule.AsString()+"/"+outcome.AsString()+"/"+kind.AsString()] += p.Value
			}
		}
	}
	return out
}
