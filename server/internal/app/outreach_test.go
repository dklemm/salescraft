package app

import (
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/contact"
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
