package ingest_test

import (
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/httpapi"
	"github.com/chaordic-io/crm/server/internal/ingest"
)

// The published contract states what the endpoint enforces (docs/SPEC.md R-3.10.3, R-3.10.4): events is
// an array, never null; an organisation gives its name or its domain; 429 declares Retry-After; 503
// names why ingest is unavailable: CRM_INGEST_KEY unset, the only reason once ingest.record is built
// (R-3.10.2, §4.6 changed with inbound/07; it named "does not record product events yet" before).
func TestContract(t *testing.T) {
	data, err := httpapi.SpecWith(command.MustRegistry(), nil, ingest.Describe)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]struct {
			Responses map[string]struct {
				Description string                    `yaml:"description"`
				Headers     map[string]map[string]any `yaml:"headers"`
			} `yaml:"responses"`
		} `yaml:"paths"`
		Components struct {
			Schemas map[string]map[string]any `yaml:"schemas"`
		} `yaml:"components"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	props, _ := doc.Components.Schemas["EventBatch"]["properties"].(map[string]any)
	events, _ := props["events"].(map[string]any)
	if events["type"] != "array" {
		t.Errorf("EventBatch.events type %v, want array (not nullable)", events["type"])
	}
	// The name-or-domain rule is stated in words, not as an anyOf: generated clients made the type
	// unknown from one (review finding server-inbound contracts/lossy-generated-type, 2026-12-15).
	org := doc.Components.Schemas["ProductOrganisation"]
	if _, ok := org["anyOf"]; ok {
		t.Errorf("ProductOrganisation has an anyOf; generated clients lose its type")
	}
	if d, _ := org["description"].(string); !strings.Contains(d, "name or its domain") {
		t.Errorf("ProductOrganisation description %q does not state the name-or-domain rule", d)
	}
	op := doc.Paths[ingest.Path]["post"]
	if h := op.Responses["429"].Headers["Retry-After"]; h == nil {
		t.Errorf("429 declares no Retry-After header: %v", op.Responses["429"])
	}
	if d := op.Responses["503"].Description; !strings.Contains(d, "CRM_INGEST_KEY") || strings.Contains(d, "does not record product events yet") {
		t.Errorf("503 description %q", d)
	}
}
