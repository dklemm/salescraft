package customfield_test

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

// Every custom field command over REST (E11: each command has a test per adapter): its route, its
// output, If-Match (update and archive take the field's version; reorder takes none), and its expected
// outcomes as problems.
func TestCustomFieldCommandsOverREST(t *testing.T) {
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

	_, tier := post("owner", "custom_field.create", map[string]any{
		"entityType": "deal", "key": "tier", "label": "Tier", "type": "single_select",
		"options": []map[string]any{{"key": "gold", "label": "Gold"}, {"key": "silver", "label": "Silver"}},
	}, 0)
	_, notes := post("owner", "custom_field.create", map[string]any{"entityType": "deal", "key": "notes", "label": "Notes", "type": "text"}, 0)
	tierID, _ := tier["id"].(string)
	notesID, _ := notes["id"].(string)
	if tierID == "" || notesID == "" {
		t.Fatalf("setup: %v %v", tier, notes)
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
		{"owner", "custom_field.create", map[string]any{"entityType": "deal", "key": "tier", "label": "Level", "type": "text"}, 0, 409, "custom_field_key_taken"},
		{"owner", "custom_field.create", map[string]any{"entityType": "deal", "key": "level", "label": "tier", "type": "text"}, 0, 409, "custom_field_label_taken"},
		{"owner", "custom_field.create", map[string]any{"entityType": "person", "businessLineId": none, "key": "x", "label": "X", "type": "text"}, 0, 422, "invalid_input"},
		{"member", "custom_field.create", map[string]any{"entityType": "deal", "key": "y", "label": "Y", "type": "text"}, 0, 403, "forbidden"},
		{"owner", "custom_field.update", map[string]any{"customFieldId": tierID, "label": "Level"}, 1, 200, "changes"},
		{"owner", "custom_field.update", map[string]any{"customFieldId": tierID, "label": "Rank"}, 1, 409, "version_conflict"},
		{"owner", "custom_field.update", map[string]any{"customFieldId": notesID, "label": "level"}, 0, 409, "custom_field_label_taken"},
		{"owner", "custom_field.update", map[string]any{"customFieldId": notesID, "options": []map[string]any{{"key": "a", "label": "A"}}}, 0, 422, "invalid_input"},
		{"owner", "custom_field.update", map[string]any{"customFieldId": none, "label": "X"}, 0, 404, "custom_field_not_found"},
		{"owner", "custom_field.reorder", map[string]any{"entityType": "deal", "customFieldIds": []string{notesID, tierID}}, 0, 200, "customFields"},
		{"owner", "custom_field.reorder", map[string]any{"entityType": "deal", "customFieldIds": []string{notesID}}, 0, 422, "invalid_input"},
		{"owner", "custom_field.reorder", map[string]any{"entityType": "deal", "customFieldIds": []string{notesID, notesID}}, 0, 422, "invalid_input"},
		{"owner", "custom_field.archive", map[string]any{"customFieldId": notesID}, 2, 409, "version_conflict"},
		{"owner", "custom_field.archive", map[string]any{"customFieldId": notesID}, 1, 200, "archivedAt"},
		{"owner", "custom_field.archive", map[string]any{"customFieldId": none}, 0, 404, "custom_field_not_found"},
		{"owner", "custom_field.update", map[string]any{"customFieldId": notesID, "label": "Remarks"}, 0, 409, "custom_field_archived"},
		{"owner", "custom_field.reorder", map[string]any{"entityType": "deal", "customFieldIds": []string{tierID}}, 0, 200, "customFields"},
	}
	for _, s := range steps {
		status, out := post(s.who, s.name, s.in, s.version)
		_, hasField := out[s.check]
		if status != s.status || (status == 200 && !hasField) || (status != 200 && out["code"] != s.check) {
			t.Errorf("%s by %s = %d %v; want %d with %s", s.name, s.who, status, out, s.status, s.check)
		}
	}
}
