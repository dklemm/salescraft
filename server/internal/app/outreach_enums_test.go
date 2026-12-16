package app

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/outreach"
)

// The contract's enums of a draft's status and of the drafts list's status filter are exactly
// outreach.DraftStatuses, in order, and an outreach refusal's channel is command.Channels: a new
// status or channel reaches the API contract and the generated clients (make gen) or fails here.
func TestDraftStatusEnumsAreTheGoSet(t *testing.T) {
	data, err := OpenAPI()
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]struct {
			Parameters []struct {
				Name   string `yaml:"name"`
				Schema struct {
					Enum []string `yaml:"enum"`
				} `yaml:"schema"`
			} `yaml:"parameters"`
		} `yaml:"paths"`
		Components struct {
			Schemas map[string]struct {
				Properties map[string]struct {
					Enum []string `yaml:"enum"`
				} `yaml:"properties"`
			} `yaml:"schemas"`
		} `yaml:"components"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	statuses := make([]string, len(outreach.DraftStatuses))
	for i, s := range outreach.DraftStatuses {
		statuses[i] = string(s)
	}
	channels := make([]string, len(command.Channels))
	for i, c := range command.Channels {
		channels[i] = string(c)
	}
	var filter []string
	for _, p := range doc.Paths["/v1/outreach/drafts"]["get"].Parameters {
		if p.Name == "status" {
			filter = p.Schema.Enum
		}
	}
	draft := doc.Components.Schemas["OutreachDraft"].Properties
	for name, enum := range map[string][2][]string{ // the contract's, then the Go set
		"outreach_drafts.list status":  {filter, statuses},
		"OutreachDraft.status":         {draft["status"].Enum, statuses},
		"DraftsInput.Status (tag)":     {tagValues[DraftsInput]("Status"), statuses},
		"OutreachDraft.channel":        {draft["channel"].Enum, channels},
		"OutreachProblem.channel":      {doc.Components.Schemas["OutreachProblem"].Properties["channel"].Enum, channels},
		"OutreachDenied.Channel (tag)": {tagValues[command.OutreachDenied]("Channel"), channels},
	} {
		if !slices.Equal(enum[0], enum[1]) {
			t.Errorf("%s enum %v, want %v", name, enum[0], enum[1])
		}
	}
}

// tagValues is the values of the struct field's enum tag.
func tagValues[T any](field string) []string {
	f, ok := reflect.TypeFor[T]().FieldByName(field)
	if !ok {
		panic("no field " + field)
	}
	return strings.Split(f.Tag.Get("enum"), ",")
}

// A person's and an organisation's outreach is an array or absent, never null: the contract says so,
// so generated clients need not handle a null the server never sends.
func TestDetailOutreachIsNeverNull(t *testing.T) {
	data, err := OpenAPI()
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Components struct {
			Schemas map[string]struct {
				Properties map[string]struct {
					Type any `yaml:"type"`
				} `yaml:"properties"`
			} `yaml:"schemas"`
		} `yaml:"components"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	for _, schema := range []string{"PersonDetail", "OrganisationDetail"} {
		if typ := doc.Components.Schemas[schema].Properties["outreach"].Type; typ != "array" {
			t.Errorf("%s.outreach is %v, want array", schema, typ)
		}
	}
}
