package app

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"go.yaml.in/yaml/v3"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/pipeline"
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

// Every member and agent reads reports within their lines (docs/assumptions/reports.md#a6): the
// report's operation needs no permission.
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
	op := doc.Paths["/v1/reports/pipeline"]["get"]
	if op == nil || op["operationId"] != "pipeline.snapshot" {
		t.Fatalf("GET /v1/reports/pipeline: %v", op)
	}
	if _, ok := op["x-permission"]; ok {
		t.Errorf("the pipeline report needs a permission: %v", op["x-permission"])
	}
}
