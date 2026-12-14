package pipeline_test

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
	"github.com/chaordic-io/crm/server/internal/testutil"
)

// Every catalogue and business-line command over REST (E11: each command has a test per adapter): its
// route, its output, If-Match, and its expected outcomes as problems.
func TestCatalogueCommandsOverREST(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	actors := map[string]*command.Actor{"owner": c.owner, "member": c.member}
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
	idOf := func(out map[string]any, keys ...string) string {
		t.Helper()
		for _, k := range keys[:len(keys)-1] {
			out, _ = out[k].(map[string]any)
		}
		id, _ := out[keys[len(keys)-1]].(string)
		return id
	}

	_, line := post("owner", "business_line.create", map[string]any{"name": "Consulting", "colour": "teal", "defaultCurrency": "CHF", "pipelineTemplate": "generic"}, 0)
	lineID := idOf(line, "id")
	_, p := post("owner", "pipeline.create", map[string]any{"businessLineId": lineID, "name": "Projects", "template": "empty", "motionType": "consulting"}, 0)
	pipelineID := idOf(p, "id")
	_, product := post("owner", "product.create", map[string]any{"businessLineId": lineID, "name": "Audit"}, 0)
	_, stage := post("owner", "stage.create", map[string]any{"pipelineId": pipelineID, "name": "Lead in", "winProbability": 10}, 1)
	stageID := idOf(stage, "stage", "id")
	_, second := post("owner", "stage.create", map[string]any{"pipelineId": pipelineID, "name": "Won soon", "winProbability": 90, "rottingDays": 7}, 0)
	secondID := idOf(second, "stage", "id")
	_, reason := post("owner", "lost_reason.create", map[string]any{"label": "Scope"}, 0)
	reasonID := idOf(reason, "id")
	if lineID == "" || pipelineID == "" || idOf(product, "id") == "" || stageID == "" || secondID == "" || reasonID == "" {
		t.Fatalf("setup: %v %v %v %v %v %v", line, p, product, stage, second, reason)
	}
	none := uuid.Must(uuid.NewV7()).String()

	steps := []struct {
		who     string
		name    string
		in      any
		version int64
		status  int
		check   string // a field of the output, or the problem's code
	}{
		{"owner", "business_line.update", map[string]any{"businessLineId": lineID, "colour": "pink"}, 1, 200, "changes"},
		{"owner", "business_line.update", map[string]any{"businessLineId": lineID, "colour": "pink"}, 1, 409, "version_conflict"},
		{"owner", "business_line.update", map[string]any{"businessLineId": lineID, "defaultCurrency": "ABC"}, 0, 422, "unknown_currency"},
		{"owner", "business_line.update", map[string]any{"businessLineId": lineID, "colour": "purple"}, 0, 422, "invalid_input"},
		{"owner", "business_line.create", map[string]any{"name": "Empty", "pipelineTemplate": "empty"}, 0, 422, "invalid_input"},
		{"member", "business_line.archive", map[string]any{"businessLineId": lineID}, 0, 403, "forbidden"},
		{"owner", "product.update", map[string]any{"productId": idOf(product, "id"), "name": "Review"}, 1, 200, "changes"},
		{"owner", "product.update", map[string]any{"productId": none, "name": "Review"}, 0, 404, "product_not_found"},
		{"owner", "product.archive", map[string]any{"productId": idOf(product, "id")}, 0, 200, "archivedAt"},
		{"owner", "pipeline.create", map[string]any{"businessLineId": lineID, "name": "projects", "template": "generic"}, 0, 409, "pipeline_name_taken"},
		{"owner", "pipeline.create", map[string]any{"businessLineId": lineID, "name": "X", "template": "kanban"}, 0, 422, "invalid_input"},
		{"owner", "pipeline.update", map[string]any{"pipelineId": pipelineID, "name": "Engagements"}, 0, 200, "changes"},
		{"owner", "stage.update", map[string]any{"stageId": stageID, "winProbability": 101}, 0, 422, "invalid_input"},
		{"owner", "stage.update", map[string]any{"stageId": stageID, "rottingDays": 30}, 1, 200, "changes"},
		{"owner", "stage.update", map[string]any{"stageId": none, "name": "X"}, 0, 404, "stage_not_found"},
		{"owner", "stage.reorder", map[string]any{"pipelineId": pipelineID, "stageIds": []string{secondID, stageID}}, 0, 200, "stages"},
		{"owner", "stage.reorder", map[string]any{"pipelineId": pipelineID, "stageIds": []string{secondID}}, 0, 422, "invalid_input"},
		{"owner", "stage.delete", map[string]any{"stageId": stageID, "moveDealsTo": secondID}, 0, 200, "stages"},
		{"owner", "lost_reason.update", map[string]any{"lostReasonId": reasonID, "label": "Out of scope"}, 1, 200, "changes"},
		{"owner", "lost_reason.reorder", map[string]any{"lostReasonIds": []string{reasonID}}, 0, 422, "invalid_input"},
		{"owner", "lost_reason.archive", map[string]any{"lostReasonId": reasonID}, 0, 200, "archivedAt"},
		{"owner", "lost_reason.update", map[string]any{"lostReasonId": reasonID, "label": "Back"}, 0, 409, "lost_reason_archived"},
		{"owner", "pipeline.archive", map[string]any{"pipelineId": pipelineID}, 0, 200, "archivedAt"},
		{"owner", "stage.create", map[string]any{"pipelineId": pipelineID, "name": "Late", "winProbability": 5}, 0, 409, "pipeline_archived"},
		{"owner", "business_line.archive", map[string]any{"businessLineId": lineID}, 0, 200, "archivedAt"},
		{"owner", "product.create", map[string]any{"businessLineId": lineID, "name": "Late"}, 0, 409, "business_line_archived"},
		{"owner", "business_line.restore", map[string]any{"businessLineId": lineID}, 0, 200, "changes"},
	}
	for _, s := range steps {
		status, out := post(s.who, s.name, s.in, s.version)
		_, hasField := out[s.check]
		if status != s.status || (status == 200 && !hasField) || (status != 200 && out["code"] != s.check) {
			t.Errorf("%s by %s = %d %v; want %d with %s", s.name, s.who, status, out, s.status, s.check)
		}
	}
	// The first pipeline of business_line.create, and the lost reasons it seeded.
	if n := e.count(t, c.ws, "pipelines"); n != 2 {
		t.Errorf("%d pipelines, want the line's first and Projects", n)
	}
	if n := e.count(t, c.ws, "lost_reasons"); n != 7 {
		t.Errorf("%d lost reasons, want 6 seeded and Scope", n)
	}
}
