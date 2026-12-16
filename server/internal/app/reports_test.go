package app

import (
	"context"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.yaml.in/yaml/v3"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/report"
	"github.com/chaordic-io/crm/server/internal/telemetry"
	"github.com/chaordic-io/crm/server/internal/testutil"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// The pipeline report over REST (docs/SPEC.md R-3.16.7): GET /v1/reports/pipeline with its
// parameters reaching the reader as themselves, the default grouping, and its refusals: a grouping
// that is none or by stage without a pipeline, and a parameter that is no id, 422 invalid_input; a
// line, pipeline or owner that does not exist, its 404.
func TestPipelineReportOverREST(t *testing.T) {
	sc := newSessionClient(t)
	owner, err := workspace.ActorFor(t.Context(), sc.st, sc.out.Workspace.ID, sc.out.Owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	layer := command.NewLayer(sc.st, Commands(sc.svc))
	run := func(name string, in any) any {
		t.Helper()
		res, rerr := layer.Run(t.Context(), owner, name, in, command.Options{})
		if rerr != nil {
			t.Fatalf("%s: %v", name, rerr)
		}
		return res.Output
	}
	line, _ := run("business_line.create", workspace.CreateBusinessLineInput{Name: "Partners", DefaultCurrency: "EUR", PipelineTemplate: pipeline.TemplateGeneric}).(workspace.BusinessLine)
	pipes, err := pipeline.NewReader(sc.st).Pipelines(t.Context(), owner, pipeline.Filter{BusinessLine: line.ID})
	if err != nil || len(pipes) != 1 {
		t.Fatalf("pipelines %v %v", pipes, err)
	}
	p := pipes[0]
	run("deal.create", deal.CreateDealInput{PipelineID: p.ID, StageID: &p.Stages[2].ID, Title: "A", Motion: deal.Motion{AmountMinor: new(int64(12_345))}})

	status, body := sc.query("/v1/reports/pipeline")
	rows := asList(body, "rows")
	if status != http.StatusOK || body["groupBy"] != "pipeline" || len(rows) != 1 || body["asOf"] == nil {
		t.Fatalf("the report: %d %v", status, body)
	}
	total, _ := body["total"].(map[string]any)
	values, _ := total["values"].([]any)
	if v, _ := values[0].(map[string]any); total["count"] != 1.0 || v["currency"] != "EUR" || v["kind"] != "contract" || v["totalMinor"] != 12345.0 || v["weightedMinor"] != 4938.0 {
		t.Errorf("total %v", total) // 12,345 × 40 % = 4,938
	}
	status, body = sc.query("/v1/reports/pipeline?pipeline=" + p.ID.String() + "&owner=" + owner.ID.String() + "&businessLine=" + line.ID.String())
	filters, _ := body["filters"].(map[string]any)
	if status != http.StatusOK || body["groupBy"] != "stage" || len(asList(body, "rows")) != len(p.Stages) || filters["pipeline"] != p.ID.String() || filters["owner"] != owner.ID.String() {
		t.Errorf("by stage: %d %v", status, body)
	}
	for path, code := range map[string]string{
		"/v1/reports/pipeline?groupBy=stage":                    "invalid_input",
		"/v1/reports/pipeline?groupBy=week":                     "invalid_input",
		"/v1/reports/pipeline?pipeline=nope":                    "invalid_input",
		"/v1/reports/pipeline?businessLine=" + uuid.NewString(): "business_line_not_found",
		"/v1/reports/pipeline?pipeline=" + uuid.NewString():     "pipeline_not_found",
		"/v1/reports/pipeline?owner=" + uuid.NewString():        "member_not_found",
	} {
		if _, got := sc.query(path); got["code"] != code {
			t.Errorf("%s: %v, want %s", path, got, code)
		}
	}
}

// The forecast and the won/lost report over REST (docs/SPEC.md R-3.16.9, R-3.16.10): their
// parameters reaching the reader as themselves, the defaults (this quarter in tz, the forecast by
// month, no series), rates as decimal strings with their numerator and denominator; their refusals:
// a grouping by stage, an interval or a zone that is none, a date that is none, one date alone, a
// period of 5 years or more, 422 invalid_input; a line, pipeline or owner that does not exist, its 404.
func TestForecastAndWinLossOverREST(t *testing.T) {
	sc := newSessionClient(t)
	owner, err := workspace.ActorFor(t.Context(), sc.st, sc.out.Workspace.ID, sc.out.Owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	layer := command.NewLayer(sc.st, Commands(sc.svc))
	run := func(name string, in any) any {
		t.Helper()
		res, rerr := layer.Run(t.Context(), owner, name, in, command.Options{})
		if rerr != nil {
			t.Fatalf("%s: %v", name, rerr)
		}
		return res.Output
	}
	line, _ := run("business_line.create", workspace.CreateBusinessLineInput{Name: "Partners", DefaultCurrency: "EUR", PipelineTemplate: pipeline.TemplateGeneric}).(workspace.BusinessLine)
	pipes, err := pipeline.NewReader(sc.st).Pipelines(t.Context(), owner, pipeline.Filter{BusinessLine: line.ID})
	if err != nil || len(pipes) != 1 {
		t.Fatalf("pipelines %v %v", pipes, err)
	}
	p := pipes[0]
	won, _ := run("deal.create", deal.CreateDealInput{PipelineID: p.ID, Title: "Won", Motion: deal.Motion{AmountMinor: new(int64(900))}}).(deal.Deal)
	run("deal.win", deal.Target{DealID: won.ID})
	run("deal.create", deal.CreateDealInput{PipelineID: p.ID, StageID: &p.Stages[2].ID, Title: "Open", Motion: deal.Motion{AmountMinor: new(int64(12_345))}})

	status, body := sc.query("/v1/reports/forecast?tz=Europe/Zurich&groupBy=owner")
	buckets := asList(body, "buckets")
	period, _ := body["period"].(map[string]any)
	undated, _ := body["undated"].(map[string]any)
	if status != http.StatusOK || body["interval"] != "month" || body["groupBy"] != "owner" || len(buckets) != 3 || period["tz"] != "Europe/Zurich" ||
		body["today"] == nil || undated["count"] != 1.0 || len(asList(undated, "rows")) != 1 {
		t.Fatalf("the forecast: %d %v", status, body)
	}
	status, body = sc.query("/v1/reports/win-loss?interval=week&pipeline=" + p.ID.String() + "&owner=" + owner.ID.String() + "&businessLine=" + line.ID.String())
	total, _ := body["total"].(map[string]any)
	rate, _ := total["winRate"].(map[string]any)
	filters, _ := body["filters"].(map[string]any)
	if status != http.StatusOK || body["interval"] != "week" || len(asList(body, "series")) == 0 || total["won"] != 1.0 || rate["value"] != "1.0000" ||
		rate["numerator"] != 1.0 || rate["denominator"] != 1.0 || filters["pipeline"] != p.ID.String() {
		t.Errorf("won/lost: %d %v", status, body)
	}
	status, body = sc.query("/v1/reports/win-loss")
	total, _ = body["total"].(map[string]any)
	if status != http.StatusOK || body["interval"] != nil || len(asList(body, "series")) != 0 || total["won"] != 1.0 {
		t.Errorf("won/lost this quarter: %d %v", status, body)
	}
	for _, name := range []string{"forecast", "win-loss"} {
		for query, code := range map[string]string{
			"groupBy=stage":                    "invalid_input",
			"interval=day":                     "invalid_input",
			"tz=Mars/Olympus":                  "invalid_input",
			"from=2027-02-30&to=2027-03-01":    "invalid_input",
			"from=2027-01-01":                  "invalid_input",
			"from=2027-01-01&to=2032-01-01":    "invalid_input",
			"businessLine=" + uuid.NewString(): "business_line_not_found",
			"pipeline=" + uuid.NewString():     "pipeline_not_found",
			"owner=" + uuid.NewString():        "member_not_found",
		} {
			if _, got := sc.query("/v1/reports/" + name + "?" + query); got["code"] != code {
				t.Errorf("%s?%s: %v, want %s", name, query, got, code)
			}
		}
	}
}

// A report past its statement timeout answers 503 report_timeout, not 500 internal, with the trace id,
// logged once at error level with the same trace id (docs/SPEC.md R-3.16.6; docs/assumptions/reports.md#a9).
// The reports here read with a timeout of 200 ms, and wait on a lock on the deals.
func TestReportTimeoutIs503(t *testing.T) {
	sc := newSessionClient(t, func(f *fixture) { f.reports = []report.Option{report.WithTimeout(200 * time.Millisecond)} })
	lock, err := sc.db.Owner.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Rollback(context.Background()) }()
	if _, err = lock.Exec(t.Context(), "LOCK TABLE deals IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/v1/reports/pipeline", "/v1/reports/forecast", "/v1/reports/win-loss"} {
		sc.f.logs.ExpectError("query failed")
		status, body := sc.query(path)
		if status != http.StatusServiceUnavailable || body["code"] != report.CodeTimeout || body["traceId"] == "" || body["traceId"] == nil {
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

// Every member and agent reads reports within their lines (docs/assumptions/reports.md#a6): the
// reports' operations need no permission, and those that can time out describe their 503.
func TestReportsNeedNoPermission(t *testing.T) {
	spec, err := OpenAPI()
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]map[string]any `yaml:"paths"`
	}
	if err := yaml.Unmarshal(spec, &doc); err != nil {
		t.Fatal(err)
	}
	for path, id := range map[string]string{"/v1/reports/pipeline": "pipeline.snapshot", "/v1/reports/forecast": "forecast", "/v1/reports/win-loss": "win_loss"} {
		op := doc.Paths[path]["get"]
		if op == nil || op["operationId"] != id {
			t.Fatalf("GET %s: %v", path, op)
		}
		if _, ok := op["x-permission"]; ok {
			t.Errorf("%s needs a permission: %v", path, op["x-permission"])
		}
		if responses, _ := op["responses"].(map[string]any); responses["503"] == nil {
			t.Errorf("%s does not describe its 503", path)
		}
	}
}
