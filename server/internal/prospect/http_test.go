package prospect_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"go.yaml.in/yaml/v3"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/httpapi"
	"github.com/chaordic-io/crm/server/internal/prospect"
	"github.com/chaordic-io/crm/server/internal/testutil"
)

// Over REST, an outreach override's reason that is blank or longer than 1000 characters answers the
// codes docs/SPEC.md §3.14 promises, outreach_override_reason_required and
// outreach_override_reason_too_long, not the schema's invalid_input (review finding api-contract
// contracts, 2026-12-15).
func TestOutreachOverrideCodesOverREST(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	anna := e.newPerson(t, c.owner, "Anna")
	l := e.newList(t, c.owner, c.line, "Prospects", command.ChannelEmail)
	logger, _ := testutil.CaptureLogs(t)
	r := chi.NewRouter()
	httpapi.Mount(r, e.layer, func(*http.Request) (command.Actor, error) { return *c.owner, nil }, logger)
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	post := func(name string, body map[string]any) (int, string) {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+httpapi.CommandPathPrefix+name, strings.NewReader(string(data)))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		var p struct {
			Code string `json:"code"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&p) // a problem's code; empty otherwise
		return resp.StatusCode, p.Code
	}
	for reason, want := range map[string]string{
		"":                        "outreach_override_reason_required",
		"   ":                     "outreach_override_reason_required",
		strings.Repeat("r", 1001): "outreach_override_reason_too_long",
	} {
		override := map[string]any{"reason": reason}
		for name, body := range map[string]map[string]any{
			"touch.log": {"businessLineId": c.line, "channel": "email", "personId": anna, "summary": "Hi", "outreachOverride": override},
			"prospect_list.add_members": {
				"listId": l.ID, "businessLineId": c.line, "channel": "email", "personIds": []any{anna}, "outreachOverride": override,
			},
		} {
			if status, code := post(name, body); status != http.StatusUnprocessableEntity || code != want {
				t.Errorf("%s, a reason of %d characters: %d %s, want 422 %s", name, len(reason), status, code, want)
			}
		}
	}
	if status, code := post("touch.log", map[string]any{
		"businessLineId": c.line, "channel": "email", "personId": anna, "summary": "Hi", "outreachOverride": map[string]any{"reason": strings.Repeat("r", 1000)},
	}); status != http.StatusOK {
		t.Errorf("a reason of 1000 characters: %d %s", status, code)
	}
}

// The contract states what the commands enforce: the member ids of remove_members and
// set_member_status are an array, never null (Validate refuses null with 422); add_members states
// that people and organisations count together; an outreach override says it is for people only and
// leaves its limits to the command, which answers the codes of docs/SPEC.md §3.14.
func TestContract(t *testing.T) {
	data, err := httpapi.Spec(command.MustRegistry(prospect.Commands()...))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Components struct {
			Schemas map[string]struct {
				Properties map[string]map[string]any `yaml:"properties"`
			} `yaml:"schemas"`
		} `yaml:"components"`
	}
	if err = yaml.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	schemas := doc.Components.Schemas
	for _, name := range []string{"ProspectListMemberIDsInput", "SetMemberStatusInput"} {
		if typ := schemas[name].Properties["memberIds"]["type"]; typ != "array" {
			t.Errorf("%s.memberIds type %v, want array (not nullable)", name, typ)
		}
	}
	for _, field := range []string{"personIds", "organisationIds"} {
		if d, _ := schemas["AddMembersInput"].Properties[field]["description"].(string); !strings.Contains(d, "1 to 500 people and organisations together") {
			t.Errorf("AddMembersInput.%s description %q does not state the shared limit", field, d)
		}
	}
	reason := schemas["OutreachOverride"].Properties["reason"]
	if _, ok := reason["minLength"]; ok {
		t.Errorf("OutreachOverride.reason has a minLength: the schema would answer invalid_input before the command's codes")
	}
	if _, ok := reason["maxLength"]; ok {
		t.Errorf("OutreachOverride.reason has a maxLength: the schema would answer invalid_input before the command's codes")
	}
	if d, _ := reason["description"].(string); !strings.Contains(d, "people only") || !strings.Contains(d, "outreach_override_reason_too_long") {
		t.Errorf("OutreachOverride.reason description %q", d)
	}
	for _, name := range []string{"AddMembersInput", "LogTouchInput"} {
		if d, _ := schemas[name].Properties["outreachOverride"]["description"].(string); !strings.HasPrefix(d, "People only") {
			t.Errorf("%s.outreachOverride description %q does not say it is for people only", name, d)
		}
	}
}
