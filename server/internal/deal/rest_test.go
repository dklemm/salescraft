package deal_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/httpapi"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/testutil"
)

// Every deal command over REST (E11: each command has a test per adapter): its route, its output,
// If-Match, and its expected outcomes as problems.
func TestDealCommandsOverREST(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	line, p := e.newLine(t, c.owner, "Advisory", "EUR", pipeline.TemplateConsulting)
	_, hidden := e.newLine(t, c.owner, "Product", "USD", pipeline.TemplateSaaSSales)
	pia := e.member(t, c.ws, command.RoleMember, line)
	actors := map[string]*command.Actor{"owner": c.owner, "pia": pia}
	logger, _ := testutil.CaptureLogs(t)
	router := chi.NewRouter()
	httpapi.Mount(router, e.layer, func(r *http.Request) (command.Actor, error) {
		a, ok := actors[r.Header.Get("X-Test-Actor")]
		if !ok {
			return command.Actor{}, command.ErrUnauthenticated
		}
		return *a, nil
	}, logger)
	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)

	post := func(who, name string, in any, version int64) (int, map[string]any) {
		t.Helper()
		body, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+httpapi.CommandPathPrefix+name, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Test-Actor", who)
		if version > 0 {
			req.Header.Set("If-Match", `"`+strconv.FormatInt(version, 10)+`"`)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		var out map[string]any
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatalf("%s: decode: %v", name, err)
		}
		return resp.StatusCode, out
	}
	_, anna := post("pia", "person.create", map[string]any{"name": "Anna"}, 0)
	annaID, _ := anna["id"].(string)
	status, d := post("pia", "deal.create", map[string]any{
		"pipelineId": p.ID, "title": "Audit",
		"motion": map[string]any{"feeType": "time_and_materials", "rateMinor": 100_000, "estimatedUnits": "2.5"},
	}, 0)
	dealID, _ := d["id"].(string)
	if status != 200 || d["valueMinor"] != float64(250_000) || d["weightedValueMinor"] != float64(25_000) || dealID == "" {
		t.Fatalf("deal.create = %d %v", status, d)
	}
	if m, _ := d["motion"].(map[string]any); m["estimatedUnits"] != "2.5" {
		t.Errorf("estimated units answered as %v", m["estimatedUnits"])
	}
	_, hiddenDeal := post("owner", "deal.create", map[string]any{"pipelineId": hidden.ID, "title": "Hidden"}, 0)
	hiddenID, _ := hiddenDeal["id"].(string)
	none := uuid.Must(uuid.NewV7()).String()

	steps := []struct {
		who     string
		name    string
		in      any
		version int64
		status  int
		check   string // a field of the output, or the problem's code
	}{
		{"pia", "deal.create", map[string]any{"pipelineId": hidden.ID, "title": "X"}, 0, 404, "pipeline_not_found"},
		{"pia", "deal.create", map[string]any{"pipelineId": p.ID, "title": "X", "motion": map[string]any{"mrrMinor": 1}}, 0, 422, "invalid_input"},
		{"pia", "deal.create", map[string]any{"pipelineId": p.ID, "title": "X", "motion": map[string]any{"feeType": "time_and_materials", "estimatedUnits": 2.5}}, 0, 422, "invalid_input"},
		{"pia", "deal.create", map[string]any{"pipelineId": p.ID, "title": "X", "currency": "XYZ"}, 0, 422, "unknown_currency"},
		// A NUL, which Postgres refuses in text, is invalid input (422, no error logged), not a failure.
		{"pia", "deal.create", map[string]any{"pipelineId": p.ID, "title": "X", "tags": []string{"a\x00b"}}, 0, 422, "invalid_input"},
		{"pia", "deal.create", map[string]any{"pipelineId": p.ID, "title": "X\x00"}, 0, 422, "invalid_input"},
		{"pia", "deal.create", map[string]any{"pipelineId": p.ID, "title": "X", "motion": map[string]any{"feeType": "time_and_materials", "estimatedUnits": "1.125"}}, 0, 422, "invalid_input"},
		{"pia", "deal.update", map[string]any{"dealId": dealID, "title": "Audit 2027"}, 1, 200, "changes"},
		{"pia", "deal.update", map[string]any{"dealId": dealID, "title": "Late"}, 1, 409, "version_conflict"},
		{"pia", "deal.update", map[string]any{"dealId": hiddenID, "title": "X"}, 0, 404, "deal_not_found"},
		{"pia", "deal.move", map[string]any{"dealId": dealID, "stageId": p.Stages[1].ID}, 2, 200, "stageEnteredAt"},
		{"pia", "deal.move", map[string]any{"dealId": dealID, "stageId": hidden.Stages[0].ID}, 0, 404, "stage_not_found"},
		{"pia", "deal.add_person", map[string]any{"dealId": dealID, "personId": annaID, "role": "champion"}, 3, 200, "people"},
		{"pia", "deal.add_person", map[string]any{"dealId": dealID, "personId": annaID, "role": "sponsor"}, 0, 422, "invalid_input"},
		{"pia", "deal.remove_person", map[string]any{"dealId": dealID, "personId": annaID}, 4, 200, "changes"},
		{"pia", "deal.lose", map[string]any{"dealId": dealID, "lostReasonId": none}, 0, 404, "lost_reason_not_found"},
		{"pia", "deal.win", map[string]any{"dealId": dealID}, 5, 200, "wonAt"},
		{"pia", "deal.win", map[string]any{"dealId": dealID}, 0, 409, "deal_closed"},
		{"pia", "deal.move", map[string]any{"dealId": dealID, "stageId": p.Stages[0].ID}, 0, 409, "deal_closed"},
		{"pia", "deal.reopen", map[string]any{"dealId": dealID}, 6, 200, "changes"},
		{"pia", "deal.delete", map[string]any{"dealId": dealID}, 7, 200, "deletedAt"},
		{"pia", "deal.update", map[string]any{"dealId": dealID, "title": "X"}, 0, 409, "deal_deleted"},
		{"pia", "deal.restore", map[string]any{"dealId": dealID}, 8, 200, "changes"},
		{"pia", "deal.delete", map[string]any{"dealId": hiddenID}, 0, 404, "deal_not_found"},
	}
	for _, s := range steps {
		status, out := post(s.who, s.name, s.in, s.version)
		_, hasField := out[s.check]
		if status != s.status || (status == 200 && !hasField) || (status != 200 && out["code"] != s.check) {
			t.Errorf("%s by %s = %d %v; want %d with %s", s.name, s.who, status, out, s.status, s.check)
		}
	}
}
