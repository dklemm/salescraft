package app

import (
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/insight"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/proposal"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// An agent's insight over REST with the server's own commands (docs/SPEC.md R-3.13.8): the agent posts
// it with a suggested deal.move (checked against deal.move's schema), reads it back from /v1/insights;
// a person accepts it, which makes a pending proposal and moves nothing; approving that moves the deal.
func TestAgentInsightOverREST(t *testing.T) {
	s := newAgentServer(t)
	line := runAs[workspace.BusinessLine](t, s, "business_line.create", workspace.CreateBusinessLineInput{Name: "Partners", PipelineTemplate: pipeline.TemplateGeneric})
	pipes, err := pipeline.NewReader(s.st).Pipelines(t.Context(), s.system, pipeline.Filter{BusinessLine: line.ID})
	if err != nil || len(pipes) != 1 {
		t.Fatalf("pipelines %v %v", pipes, err)
	}
	p := pipes[0]
	d := runAs[deal.Deal](t, s, "deal.create", deal.CreateDealInput{PipelineID: p.ID, StageID: &p.Stages[0].ID, Title: "Acme renewal"})

	// A suggestion outside deal.move's schema is refused, naming it.
	status, out := s.command(t, s.write, "insight.create", `{"title":"Stalled","scopeType":"deal","scopeId":"`+d.ID.String()+
		`","severity":"warning","suggestions":[{"command":"deal.move","input":{"dealId":"`+d.ID.String()+`"}}]}`)
	errs, _ := out["errors"].([]any)
	var message string
	if len(errs) == 1 {
		first, _ := errs[0].(map[string]any)
		message, _ = first["message"].(string)
	}
	if status != http.StatusUnprocessableEntity || out["code"] != "invalid_input" || !strings.Contains(message, "suggestion 1 (deal.move)") {
		t.Errorf("a suggestion without its stage: %d %v", status, out)
	}

	status, out = s.command(t, s.write, "insight.create", `{"title":"Stalled","body":"**Moved on** after the call","scopeType":"deal","scopeId":"`+d.ID.String()+
		`","severity":"warning","suggestions":[{"command":"deal.move","input":{"dealId":"`+d.ID.String()+`","stageId":"`+p.Stages[1].ID.String()+
		`"},"rationale":"The call went well"}]}`)
	id, _ := out["id"].(string)
	if status != http.StatusOK || out["status"] != "new" || id == "" {
		t.Fatalf("insight.create: %d %v", status, out)
	}
	status, _, out = s.send(t, http.MethodGet, "/v1/insights?scopeType=deal&scopeId="+d.ID.String(), s.host, s.read, "")
	if list, _ := out["insights"].([]any); status != http.StatusOK || len(list) != 1 {
		t.Fatalf("insights: %d %v", status, out)
	}
	if status, _, out = s.send(t, http.MethodGet, "/v1/insights/"+id, s.host, s.read, ""); status != http.StatusOK || out["title"] != "Stalled" {
		t.Errorf("insight: %d %v", status, out)
	}
	// The agent cannot accept its own insight.
	if status, out = s.command(t, s.write, "insight.accept", `{"insightId":"`+id+`"}`); status != http.StatusForbidden || out["code"] != "forbidden" {
		t.Errorf("accepting by the agent: %d %v", status, out)
	}

	owner, err := workspace.ActorFor(t.Context(), s.st, s.ws, s.owner)
	if err != nil {
		t.Fatal(err)
	}
	res, err := s.layer.Run(t.Context(), owner, "insight.accept", insight.DecideInsightInput{InsightID: uuid.MustParse(id)}, command.Options{})
	if err != nil {
		t.Fatal(err)
	}
	accepted, ok := res.Output.(insight.AcceptedInsight)
	if !ok || len(accepted.Proposals) != 1 || accepted.Proposals[0].Rationale != "The call went well" ||
		len(accepted.Proposals[0].BusinessLines) != 1 || accepted.Proposals[0].BusinessLines[0] != line.ID {
		t.Fatalf("accepted %+v", res.Output)
	}
	still, err := deal.NewReader(s.st).Deal(t.Context(), s.system, d.ID)
	if err != nil || still.StageID != p.Stages[0].ID {
		t.Errorf("the deal moved before the approval: %v %v", still.StageID, err)
	}
	if _, err = s.layer.Run(t.Context(), owner, "proposal.approve", proposal.ApproveInput{ProposalID: accepted.Proposals[0].ID}, command.Options{}); err != nil {
		t.Fatal(err)
	}
	moved, err := deal.NewReader(s.st).Deal(t.Context(), s.system, d.ID)
	if err != nil || moved.StageID != p.Stages[1].ID {
		t.Errorf("the deal after the approval: %v %v", moved.StageID, err)
	}
	if len(s.f.logs.Records()) != 0 {
		t.Errorf("logged %v", s.f.logs.Records())
	}
}

// The contract's enums of an insight's status, severity and scope, and of the list's filters, are
// exactly the Go sets, in order: a new value reaches the API contract and the generated clients (make
// gen) or fails here.
func TestInsightEnumsAreTheGoSets(t *testing.T) {
	join := func(values ...string) string { return strings.Join(values, ",") }
	var statuses, severities, scopes []string
	for _, s := range insight.Statuses {
		statuses = append(statuses, string(s))
	}
	for _, s := range insight.Severities {
		severities = append(severities, string(s))
	}
	for _, s := range insight.ScopeTypes {
		scopes = append(scopes, string(s))
	}
	for _, c := range []struct {
		typ   reflect.Type
		field string
		want  string
	}{
		{reflect.TypeFor[insight.Insight](), "Status", join(statuses...)},
		{reflect.TypeFor[InsightsInput](), "Status", join(statuses...)},
		{reflect.TypeFor[insight.Insight](), "Severity", join(severities...)},
		{reflect.TypeFor[insight.CreateInsightInput](), "Severity", join(severities...)},
		{reflect.TypeFor[InsightsInput](), "Severity", join(severities...)},
		{reflect.TypeFor[insight.Insight](), "ScopeType", join(scopes...)},
		{reflect.TypeFor[insight.CreateInsightInput](), "ScopeType", join(scopes...)},
		{reflect.TypeFor[InsightsInput](), "ScopeType", join(scopes...)},
	} {
		f, ok := c.typ.FieldByName(c.field)
		if !ok {
			t.Fatalf("%s.%s: no field", c.typ.Name(), c.field)
		}
		if got := f.Tag.Get("enum"); got != c.want {
			t.Errorf("%s.%s enum %q, want %q", c.typ.Name(), c.field, got, c.want)
		}
	}
}
