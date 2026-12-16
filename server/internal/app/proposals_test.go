package app

import (
	"encoding/json"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/proposal"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// An agent's command its policy proposes, over REST (docs/SPEC.md R-3.12.4, R-3.12.5, R-3.13.7): 202
// with the pending Proposal, carrying the CRM-Rationale header's text, and nothing moved; the agent and
// people read it from /v1/proposals; a person's approval moves the deal, as the agent, approved by them.
func TestAgentProposalOverREST(t *testing.T) {
	s := newAgentServer(t)
	line := runAs[workspace.BusinessLine](t, s, "business_line.create", workspace.CreateBusinessLineInput{Name: "Partners", PipelineTemplate: pipeline.TemplateGeneric})
	pipes, err := pipeline.NewReader(s.st).Pipelines(t.Context(), s.system, pipeline.Filter{BusinessLine: line.ID})
	if err != nil || len(pipes) != 1 {
		t.Fatalf("pipelines %v %v", pipes, err)
	}
	p := pipes[0]
	d := runAs[deal.Deal](t, s, "deal.create", deal.CreateDealInput{PipelineID: p.ID, StageID: &p.Stages[0].ID, Title: "Acme renewal"})

	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, s.url+"/v1/commands/deal.move",
		strings.NewReader(`{"dealId":"`+d.ID.String()+`","stageId":"`+p.Stages[1].ID.String()+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Host = s.host
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+s.write)
	req.Header.Set("CRM-Rationale", url.PathEscape("Signed the NDA — ready to move"))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var proposed struct {
		Proposal command.Proposal `json:"proposal"`
	}
	err = json.NewDecoder(resp.Body).Decode(&proposed)
	_ = resp.Body.Close()
	got := proposed.Proposal
	switch {
	case err != nil || resp.StatusCode != http.StatusAccepted:
		t.Fatalf("deal.move: %d %v", resp.StatusCode, err)
	case got.Status != command.ProposalPending || got.Command != "deal.move" || got.AgentID != s.agentID || got.AgentName != "Triage":
		t.Errorf("proposal %+v", got)
	case got.Rationale != "Signed the NDA — ready to move" || len(got.BusinessLines) != 1 || got.BusinessLines[0] != line.ID:
		t.Errorf("rationale %q, lines %v", got.Rationale, got.BusinessLines)
	}
	still, err := deal.NewReader(s.st).Deal(t.Context(), s.system, d.ID)
	if err != nil || still.StageID != p.Stages[0].ID {
		t.Errorf("the deal moved before the approval: %v %v", still.StageID, err)
	}

	// The agent reads its proposal back: the list with its input's size and summary in place of the
	// input (agents/13), proposals.get with the input.
	status, _, out := s.send(t, http.MethodGet, "/v1/proposals?status=pending", s.host, s.read, "")
	list, _ := out["proposals"].([]any)
	if status != http.StatusOK || len(list) != 1 {
		t.Fatalf("proposals: %d %v", status, out)
	}
	if listed, _ := list[0].(map[string]any); listed["input"] != nil || listed["inputBytes"] != float64(len(got.Input)) || listed["inputSummary"] == nil {
		t.Errorf("listed proposal %v", listed)
	}
	if status, _, out = s.send(t, http.MethodGet, "/v1/proposals/"+got.ID.String(), s.host, s.read, ""); status != http.StatusOK || out["status"] != "pending" || out["input"] == nil {
		t.Errorf("proposal: %d %v", status, out)
	}
	// The agent cannot approve it itself.
	if status, out = s.command(t, s.write, "proposal.approve", `{"proposalId":"`+got.ID.String()+`"}`); status != http.StatusForbidden || out["code"] != "forbidden" {
		t.Errorf("approval by the agent: %d %v", status, out)
	}

	owner, err := workspace.ActorFor(t.Context(), s.st, s.ws, s.owner)
	if err != nil {
		t.Fatal(err)
	}
	res, err := s.layer.Run(t.Context(), owner, "proposal.approve", proposal.ApproveInput{ProposalID: got.ID}, command.Options{})
	if err != nil {
		t.Fatal(err)
	}
	moved, err := deal.NewReader(s.st).Deal(t.Context(), s.system, d.ID)
	if err != nil || moved.StageID != p.Stages[1].ID {
		t.Errorf("the deal after the approval: %v %v", moved.StageID, err)
	}
	if approved, ok := res.Output.(proposal.Approved); !ok || approved.Proposal.Status != command.ProposalApproved || approved.Proposal.EventID == nil {
		t.Errorf("approval %+v", res.Output)
	}
	if status, _, out = s.send(t, http.MethodGet, "/v1/proposals/"+got.ID.String(), s.host, s.read, ""); status != http.StatusOK || out["status"] != "approved" {
		t.Errorf("proposal after the approval: %d %v", status, out)
	}
}

// The contract's enums of a proposal's status and of the list's status filter are exactly
// command.ProposalStatuses, in order: a new status reaches the API contract and the generated clients
// (make gen) or fails here.
func TestProposalStatusEnumsAreTheGoSet(t *testing.T) {
	statuses := make([]string, 0, len(command.ProposalStatuses))
	for _, s := range command.ProposalStatuses {
		statuses = append(statuses, string(s))
	}
	want := strings.Join(statuses, ",")
	for name, typ := range map[string]reflect.Type{
		"Proposal.Status": reflect.TypeFor[command.Proposal](), "ListedProposal.Status": reflect.TypeFor[proposal.ListedProposal](),
		"ProposalsInput.Status": reflect.TypeFor[ProposalsInput](),
	} {
		f, ok := typ.FieldByName("Status")
		if !ok {
			t.Fatalf("%s: no field", name)
		}
		if got := f.Tag.Get("enum"); got != want {
			t.Errorf("%s enum %q, want %q", name, got, want)
		}
	}
}

// A rationale holding a NUL (%00), which Postgres cannot store, is 422 invalid_rationale, not a failure
// of the server: nothing is stored and nothing is logged (R-3.12.3).
func TestAgentRationaleWithNUL(t *testing.T) {
	s := newAgentServer(t)
	for _, rationale := range []string{"%00", "signed%00", "bell%07"} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, s.url+"/v1/commands/deal.move",
			strings.NewReader(`{"dealId":"`+uuid.NewString()+`","stageId":"`+uuid.NewString()+`"}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Host = s.host
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+s.write)
		req.Header.Set("CRM-Rationale", rationale)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var problem struct {
			Code string `json:"code"`
		}
		err = json.NewDecoder(resp.Body).Decode(&problem)
		_ = resp.Body.Close()
		if err != nil || resp.StatusCode != http.StatusUnprocessableEntity || problem.Code != command.ErrInvalidRationale.Code {
			t.Errorf("rationale %s: %d %s %v", rationale, resp.StatusCode, problem.Code, err)
		}
	}
	page, err := proposal.NewReader(s.st, nil).Proposals(t.Context(), s.system, &proposal.Filter{}, nil, 10)
	if err != nil || len(page.Proposals) != 0 {
		t.Errorf("proposals %v, %v", page.Proposals, err)
	}
	if len(s.f.logs.Records()) != 0 {
		t.Errorf("logged %v", s.f.logs.Records())
	}
}
