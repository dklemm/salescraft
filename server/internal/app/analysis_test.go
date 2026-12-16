package app

import (
	"context"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/chaordic-io/crm/server/internal/agent"
	"github.com/chaordic-io/crm/server/internal/analysis"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/telemetry"
	"github.com/chaordic-io/crm/server/internal/testutil"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// The analysis queries over REST for an agent (docs/SPEC.md R-3.13.9): history,
// stale_records and stage_durations answer with a read token, refuse an input that contradicts
// itself, and follow the agent's policy like every query.
func TestAnalysisOverREST(t *testing.T) {
	s := newAgentServer(t)
	line := runAs[workspace.BusinessLine](t, s, "business_line.create", workspace.CreateBusinessLineInput{Name: "Partners", PipelineTemplate: pipeline.TemplateGeneric})
	pipes, err := pipeline.NewReader(s.st).Pipelines(t.Context(), s.system, pipeline.Filter{BusinessLine: line.ID})
	if err != nil || len(pipes) != 1 {
		t.Fatalf("pipelines %v %v", pipes, err)
	}
	p := pipes[0]
	d := runAs[deal.Deal](t, s, "deal.create", deal.CreateDealInput{PipelineID: p.ID, StageID: &p.Stages[0].ID, Title: "Acme renewal"})

	status, _, out := s.send(t, http.MethodGet, "/v1/analysis/history?entityType=deal&entityId="+d.ID.String(), s.host, s.read, "")
	events, _ := out["events"].([]any)
	if status != http.StatusOK || len(events) != 1 {
		t.Fatalf("history: %d %v", status, out)
	}
	if first, _ := events[0].(map[string]any); first["command"] != "deal.create" {
		t.Errorf("history: %v", first)
	}
	if status, _, out = s.send(t, http.MethodGet, "/v1/analysis/history?entityType=deal", s.host, s.read, ""); status != http.StatusUnprocessableEntity || out["code"] != "invalid_input" {
		t.Errorf("history without entityId: %d %v", status, out)
	}

	status, _, out = s.send(t, http.MethodGet, "/v1/analysis/stale-records?businessLine="+line.ID.String(), s.host, s.read, "")
	if missing, _ := out["dealsWithoutNextActivity"].([]any); status != http.StatusOK || len(missing) != 1 || out["dormantDays"] != float64(180) {
		t.Errorf("stale records: %d %v", status, out)
	}

	status, _, out = s.send(t, http.MethodGet, "/v1/analysis/stage-durations?pipeline="+p.ID.String(), s.host, s.read, "")
	if stages, _ := out["stages"].([]any); status != http.StatusOK || len(stages) != len(p.Stages) {
		t.Errorf("stage durations: %d %v", status, out)
	}
	if status, _, out = s.send(t, http.MethodGet, "/v1/analysis/stage-durations", s.host, s.read, ""); status != http.StatusUnprocessableEntity {
		t.Errorf("stage durations without a pipeline: %d %v", status, out)
	}

	runAs[agent.UpdatedAgent](t, s, "agent.set_policy", agent.SetPolicyInput{AgentID: s.agentID, Command: "history", Policy: "deny"})
	if status, _, out = s.send(t, http.MethodGet, "/v1/analysis/history", s.host, s.read, ""); status != http.StatusForbidden || out["code"] != "agent_policy_denied" {
		t.Errorf("a denied history: %d %v", status, out)
	}
}

// An analysis query past its statement timeout answers 503 analysis_timeout, not 500 internal, with
// the trace id, logged once at error level with the same trace id (docs/SPEC.md R-3.13.9). The analysis
// queries here read with a timeout of 200 ms, and wait on locks on the deals and the events.
func TestAnalysisTimeoutIs503(t *testing.T) {
	sc := newSessionClient(t, func(f *fixture) { f.analysis = []analysis.Option{analysis.WithTimeout(200 * time.Millisecond)} })
	owner, err := workspace.ActorFor(t.Context(), sc.st, sc.out.Workspace.ID, sc.out.Owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	res, err := command.NewLayer(sc.st, Commands(sc.svc)).Run(t.Context(), owner, "business_line.create",
		workspace.CreateBusinessLineInput{Name: "Partners", DefaultCurrency: "EUR", PipelineTemplate: pipeline.TemplateGeneric}, command.Options{})
	if err != nil {
		t.Fatal(err)
	}
	line, _ := res.Output.(workspace.BusinessLine)
	pipes, err := pipeline.NewReader(sc.st).Pipelines(t.Context(), owner, pipeline.Filter{BusinessLine: line.ID})
	if err != nil || len(pipes) != 1 {
		t.Fatalf("pipelines %v %v", pipes, err)
	}

	lock, err := sc.db.Owner.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Rollback(context.Background()) }()
	if _, err = lock.Exec(t.Context(), "LOCK TABLE deals, events IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		"/v1/analysis/history", "/v1/analysis/stale-records", "/v1/analysis/stage-durations?pipeline=" + pipes[0].ID.String(),
	} {
		sc.f.logs.ExpectError("query failed")
		status, body := sc.query(path)
		if status != http.StatusServiceUnavailable || body["code"] != analysis.CodeTimeout || body["traceId"] == "" || body["traceId"] == nil {
			t.Errorf("%s: %d %v", path, status, body)
		}
		var logged []testutil.Record
		for _, r := range sc.f.logs.Records() {
			if r.Level == slog.LevelError && r.Attrs[telemetry.TraceIDKey] == body["traceId"] {
				logged = append(logged, r)
			}
		}
		if len(logged) != 1 || logged[0].Message != "query failed" {
			t.Errorf("%s: error logs %+v", path, logged)
		}
	}
}
