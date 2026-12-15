package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"

	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/pql"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// The PQL rules' queries over REST (docs/SPEC.md R-3.10.10): a product's rules, and the match preview,
// whose conditions come as JSON in the query and are refused at query.conditions when they are none.
func TestPQLQueriesOverREST(t *testing.T) {
	sc := newSessionClient(t)
	system := &command.Actor{Kind: command.ActorSystem, Workspace: sc.out.Workspace.ID}
	layer := command.NewLayer(sc.st, Commands(sc.svc))
	run := func(name string, in any) any {
		t.Helper()
		res, err := layer.Run(t.Context(), system, name, in, command.Options{})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return res.Output
	}
	line, _ := run("business_line.create", workspace.CreateBusinessLineInput{Name: "Product-led"}).(workspace.BusinessLine)
	product, _ := run("product.create", pipeline.CreateProductInput{BusinessLineID: line.ID, Name: "App"}).(pipeline.Product)
	run("pql_rule.create", pql.CreatePQLRuleInput{
		ProductID: product.ID, Name: "Activated", Score: 40, Conditions: []pql.PQLCondition{{Kind: pql.KindEvent, Type: "activated"}},
	})

	status, body := sc.query("/v1/products/" + product.ID.String() + "/pql-rules")
	rules, _ := body["pqlRules"].([]any)
	if status != http.StatusOK || len(rules) != 1 {
		t.Fatalf("GET pql-rules: %d %v", status, body)
	}
	if r, _ := rules[0].(map[string]any); r["name"] != "Activated" || r["score"] != float64(40) {
		t.Errorf("listed rule %v", r)
	}

	preview := "/v1/products/" + product.ID.String() + "/pql-rules/preview?conditions="
	status, body = sc.query(preview + url.QueryEscape(`[{"kind":"property_at_least","type":"usage","property":"seats","value":"3"}]`))
	if status != http.StatusOK || body["leads"] != float64(0) || body["matching"] != float64(0) {
		t.Errorf("GET preview: %d %v", status, body)
	}
	for _, conds := range []string{
		`{"kind":"event"}`, `[{"kind":"event","type":"signup","extra":1}]`, `[]`, `[{"kind":"event","type":"Signup"}]`,
		`[{"kind":"property_at_least","type":"usage","property":"seats","value":3}]`,
		// Refused as pql_rule.create's schema refuses them: keys only as written, and its bounds.
		`[{"kind":"event","type":"signup","count":0}]`,
		`[{"kind":"event","type":"signup","property":""}]`, `[{"kind":"count_at_least","type":"usage","count":2,"withinDays":0}]`, `[{"kind":"event","type":"signup"}] x`,
	} {
		status, body = sc.query(preview + url.QueryEscape(conds))
		errs, _ := body["errors"].([]any)
		first, _ := firstOf(errs).(map[string]any)
		if status != http.StatusUnprocessableEntity || body["code"] != command.CodeInvalidInput || first["location"] != "query.conditions" {
			t.Errorf("preview of %s: %d %v", conds, status, body)
		}
	}
}

// The API's requests carry the PQL metrics in their context, so the evaluations they run are timed.
func TestRequestsCarryPQLMetrics(t *testing.T) {
	m := pql.NewMetrics(nil)
	var got *pql.Metrics
	h := withPQLMetrics(m)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = pql.MetricsFrom(r.Context()) }))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody))
	if got != m {
		t.Errorf("the request's metrics: %p, want %p", got, m)
	}
	if pql.MetricsFrom(t.Context()) != nil {
		t.Error("a context without them has metrics")
	}
}

// The preview takes the conditions pql_rule.create takes, and refuses those it refuses: both check
// them against the conditions' schema, then decode them alike (docs/SPEC.md R-3.10.10).
func TestPQLPreviewTakesWhatCreateTakes(t *testing.T) {
	sc := newSessionClient(t)
	product := sc.newProduct(t)
	for _, conds := range []string{
		`[{"kind":"event","type":"signup"}]`, `[{"kind":"event","type":"signup","count":0}]`, `[{"kind":"event","type":"signup","property":""}]`,
		`[{"kind":"count_at_least","type":"usage","count":2,"withinDays":0}]`, `[{"kind":"count_at_least","type":"usage","count":2,"withinDays":7}]`,
		`[{"kind":"event","type":"signup","extra":1}]`, `[{"KIND":"event","Type":"signup"}]`, `[{"kind":"event","kind":"bogus","type":"signup"}]`,
		`[{"kind":"property_at_least","type":"usage","property":"seats","value":"3"}]`, `[{"kind":"property_at_least","type":"usage","property":"seats","value":3}]`,
		`[{"kind":"property_at_least","type":"usage","property":"seats"}]`, `[]`, `{"kind":"event"}`,
	} {
		var parsed any
		if err := json.Unmarshal([]byte(conds), &parsed); err != nil {
			t.Fatal(err)
		}
		created, body := sc.post("pql_rule.create", map[string]any{"productId": product, "name": "Rule", "score": 10, "conditions": parsed})
		previewed, pb := sc.query("/v1/products/" + product + "/pql-rules/preview?conditions=" + url.QueryEscape(conds))
		if (created == http.StatusOK) != (previewed == http.StatusOK) || (created != http.StatusOK && previewed != http.StatusUnprocessableEntity) {
			t.Errorf("%s: pql_rule.create %d %v, preview %d %v", conds, created, body, previewed, pb)
		}
	}
}

// newProduct is a product of a new line of the workspace, by id.
func (sc *sessionClient) newProduct(t *testing.T) string {
	t.Helper()
	status, body := sc.post("business_line.create", map[string]any{"name": "Product-led"})
	if status != http.StatusOK {
		t.Fatalf("business_line.create: %d %v", status, body)
	}
	status, body = sc.post("product.create", map[string]any{"businessLineId": body["id"], "name": "App"})
	if status != http.StatusOK {
		t.Fatalf("product.create: %d %v", status, body)
	}
	id, _ := body["id"].(string)
	return id
}

// The preview's conditions take as many conditions as a rule may have, and say so (pql.MaxConditions).
func TestPQLPreviewSaysHowManyConditions(t *testing.T) {
	f, _ := reflect.TypeFor[PQLPreviewInput]().FieldByName("Conditions")
	if want := fmt.Sprintf("1 to %d conditions", pql.MaxConditions); !strings.Contains(f.Tag.Get("doc"), want) {
		t.Errorf("the conditions' doc %q does not say %q", f.Tag.Get("doc"), want)
	}
}

// The API's requests time the PQL evaluations they run on the app's meter provider: a rule change
// and a preview over REST each export crm_pql_evaluation_seconds (docs/SPEC.md R-3.10.9).
func TestAPIExportsPQLEvaluationMetrics(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	sc := newSessionClient(t, func(f *fixture) { f.app.tel.MeterProvider = sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)) })
	product := sc.newProduct(t)
	status, body := sc.post("pql_rule.create", map[string]any{
		"productId": product, "name": "Activated", "score": 40, "conditions": []map[string]any{{"kind": "event", "type": "activated"}},
	})
	if status != http.StatusOK {
		t.Fatalf("pql_rule.create: %d %v", status, body)
	}
	if status, body = sc.query("/v1/products/" + product + "/pql-rules/preview?conditions=" + url.QueryEscape(`[{"kind":"event","type":"activated"}]`)); status != http.StatusOK {
		t.Fatalf("preview: %d %v", status, body)
	}
	if got := pqlEvaluations(t, reader); got["rule_change"] != 1 || got["preview"] != 1 {
		t.Errorf("evaluations timed %v", got)
	}
}

// pqlEvaluations is how many evaluations crm_pql_evaluation_seconds timed, by trigger.
func pqlEvaluations(t *testing.T, reader *sdkmetric.ManualReader) map[string]uint64 {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(t.Context(), &rm); err != nil {
		t.Fatal(err)
	}
	out := map[string]uint64{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			h, ok := m.Data.(metricdata.Histogram[float64])
			if m.Name != "crm_pql_evaluation_seconds" || !ok {
				continue
			}
			for _, p := range h.DataPoints {
				v, _ := p.Attributes.Value("trigger")
				out[v.AsString()] += p.Count
			}
		}
	}
	return out
}
