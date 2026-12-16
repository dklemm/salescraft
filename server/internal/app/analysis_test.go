package app

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel/sdk/metric/metricdata"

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

// The query tool over REST for an agent (docs/SPEC.md R-3.13.10): GET /v1/analysis/query with the SQL
// and its parameters in the query string answers columns and rows with a read token; what Postgres
// refuses is 422 query_invalid, logged nowhere; analysis_schema lists the views; both follow the
// agent's policy like every query; and crmd's server times each run by outcome.
func TestQueryOverREST(t *testing.T) {
	s := newAgentServer(t)
	line := runAs[workspace.BusinessLine](t, s, "business_line.create", workspace.CreateBusinessLineInput{Name: "Partners", PipelineTemplate: pipeline.TemplateGeneric})
	q := url.Values{"sql": {"SELECT name, $1::int + 1 AS n FROM business_lines WHERE id = $2"}, "param": {"41", line.ID.String()}}
	status, _, out := s.send(t, http.MethodGet, "/v1/analysis/query?"+q.Encode(), s.host, s.read, "")
	rows, _ := out["rows"].([]any)
	if status != http.StatusOK || len(rows) != 1 || fmt.Sprint(rows[0]) != "[Partners 42]" || out["truncated"] != false {
		t.Fatalf("query: %d %v", status, out)
	}
	if cols, _ := out["columns"].([]any); len(cols) != 2 || fmt.Sprint(cols[1]) != "map[name:n type:integer]" {
		t.Errorf("columns %v", out["columns"])
	}
	q = url.Values{"sql": {"WITH x AS (DELETE FROM deals RETURNING id) SELECT * FROM x"}}
	if status, _, out = s.send(t, http.MethodGet, "/v1/analysis/query?"+q.Encode(), s.host, s.read, ""); status != http.StatusUnprocessableEntity || out["code"] != analysis.CodeQueryInvalid {
		t.Errorf("a write: %d %v", status, out)
	}
	if status, _, out = s.send(t, http.MethodGet, "/v1/analysis/query", s.host, s.read, ""); status != http.StatusUnprocessableEntity {
		t.Errorf("no SQL: %d %v", status, out)
	}
	status, _, out = s.send(t, http.MethodGet, "/v1/analysis/schema", s.host, s.read, "")
	if views, _ := out["views"].([]any); status != http.StatusOK || len(views) < 19 {
		t.Errorf("schema: %d %v", status, out)
	}

	var rm metricdata.ResourceMetrics
	if err := s.metrics.Collect(t.Context(), &rm); err != nil {
		t.Fatal(err)
	}
	outcomes := map[string]uint64{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if h, ok := m.Data.(metricdata.Histogram[float64]); ok && m.Name == "crm_analysis_query_duration_seconds" {
				for _, dp := range h.DataPoints {
					o, _ := dp.Attributes.Value("outcome")
					outcomes[o.AsString()] += dp.Count
				}
			}
		}
	}
	if outcomes["ok"] != 1 || outcomes["invalid"] != 1 {
		t.Errorf("crm_analysis_query_duration_seconds by outcome: %v, want ok 1, invalid 1", outcomes)
	}

	for _, name := range []string{"query", "analysis_schema"} {
		runAs[agent.UpdatedAgent](t, s, "agent.set_policy", agent.SetPolicyInput{AgentID: s.agentID, Command: name, Policy: "deny"})
	}
	q = url.Values{"sql": {"SELECT 1"}}
	for _, path := range []string{"/v1/analysis/query?" + q.Encode(), "/v1/analysis/schema"} {
		if status, _, out = s.send(t, http.MethodGet, path, s.host, s.read, ""); status != http.StatusForbidden || out["code"] != "agent_policy_denied" {
			t.Errorf("%s denied: %d %v", path, status, out)
		}
	}
}

// The query tool's limits fit the transport (docs/SPEC.md R-3.13.10): crmd's own server (Serve, its
// MaxHeaderBytes) answers a query string at the tool's encoded limit with the rows, and one past it
// but within the limit on a request's head with 422 invalid_input as problem+json, never a bare 431.
func TestQueryLimitsFitTheRequestLine(t *testing.T) {
	if analysis.QueryMaxEncoded+64<<10 > MaxHeaderBytes {
		t.Fatalf("QueryMaxEncoded %d leaves less than 64 KiB of the head's %d bytes", analysis.QueryMaxEncoded, MaxHeaderBytes)
	}
	s := newAgentServer(t)
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.WithoutCancel(t.Context()))
	served := make(chan error, 1)
	go func() { served <- s.f.app.Serve(ctx, ln) }()
	t.Cleanup(func() {
		cancel()
		if err := <-served; err != nil {
			t.Errorf("Serve: %v", err)
		}
	})
	s.url = "http://" + ln.Addr().String()

	param := strings.Repeat("é", 1000) // 6,000 bytes percent-encoded
	values := func(n int) url.Values {
		q := url.Values{}
		refs := make([]string, n)
		for i := range n {
			refs[i] = fmt.Sprintf("$%d::text", i+1)
			q.Add("param", param)
		}
		q.Set("sql", "SELECT length(concat("+strings.Join(refs, ", ")+"))")
		return q
	}
	status, _, out := s.send(t, http.MethodGet, "/v1/analysis/query?"+values(43).Encode(), s.host, s.read, "")
	if rows, _ := out["rows"].([]any); status != http.StatusOK || len(rows) != 1 || fmt.Sprint(rows[0]) != "[43000]" {
		t.Errorf("at the encoded limit: %d %v", status, out)
	}
	for name, q := range map[string]url.Values{
		"past the encoded limit":        values(100),
		"a parameter over 10,000 chars": {"sql": {"SELECT $1::text"}, "param": {strings.Repeat("a", analysis.QueryMaxParam+1)}},
	} {
		status, hdr, out := s.send(t, http.MethodGet, "/v1/analysis/query?"+q.Encode(), s.host, s.read, "")
		if status != http.StatusUnprocessableEntity || out["code"] != "invalid_input" || !strings.HasPrefix(hdr.Get("Content-Type"), "application/problem+json") {
			t.Errorf("%s: %d %s %v, want 422 invalid_input as problem+json", name, status, hdr.Get("Content-Type"), out)
		}
	}
}
