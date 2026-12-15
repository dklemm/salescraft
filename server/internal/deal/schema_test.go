package deal_test

import (
	"fmt"
	"regexp"
	"strconv"
	"testing"

	"go.yaml.in/yaml/v3"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/httpapi"
	"github.com/chaordic-io/crm/server/internal/money"
	"github.com/chaordic-io/crm/server/internal/pipeline"
)

// motionSchema is the Motion schema the API publishes, by field.
func motionSchema(t *testing.T) map[string]map[string]any {
	t.Helper()
	data, err := httpapi.Spec(command.MustRegistry(deal.Commands()...))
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
	m, ok := doc.Components.Schemas["Motion"]
	if !ok {
		t.Fatal("no Motion schema")
	}
	return m.Properties
}

// The published Motion schema bounds every amount at MaxAmountMinor (R-3.4.1), as Check does.
func TestMotionSchemaBoundsAmounts(t *testing.T) {
	props := motionSchema(t)
	for _, f := range []string{"fixedFeeMinor", "rateMinor", "monthlyFeeMinor", "mrrMinor", "amountMinor"} {
		if fmt.Sprint(props[f]["minimum"]) != "0" || fmt.Sprint(props[f]["maximum"]) != strconv.FormatInt(deal.MaxAmountMinor, 10) {
			t.Errorf("%s: minimum %v, maximum %v", f, props[f]["minimum"], props[f]["maximum"])
		}
	}
}

// Property: the published pattern of estimatedUnits accepts exactly the units Check accepts (0 to
// under 10^10, at most two places), so a client validating against the schema is refused nothing it
// let through.
func TestEstimatedUnitsSchemaIsCheck(t *testing.T) {
	pattern, _ := motionSchema(t)["estimatedUnits"]["pattern"].(string)
	re, err := regexp.Compile(pattern)
	if err != nil {
		t.Fatalf("pattern %q: %v", pattern, err)
	}
	rapid.Check(t, func(rt *rapid.T) {
		whole := rapid.Int64Range(-1_000, 100_000_000_000).Draw(rt, "whole")
		s := strconv.FormatInt(whole, 10)
		if places := rapid.IntRange(0, 4).Draw(rt, "places"); places > 0 {
			s += "." + rapid.StringMatching(`[0-9]{`+strconv.Itoa(places)+`}`).Draw(rt, "fraction")
		}
		u, err := money.ParseDecimal(s)
		if err != nil {
			rt.Fatalf("%q: %v", s, err)
		}
		m := deal.Motion{FeeType: deal.FeeTimeAndMaterials, EstimatedUnits: &u}
		if accepted := m.Check(pipeline.MotionConsulting) == nil; accepted != re.MatchString(s) {
			rt.Fatalf("%q: Check accepts it %v, the schema %v", s, accepted, !accepted)
		}
	})
}
