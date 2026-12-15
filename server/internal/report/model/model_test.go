package model_test

import (
	"reflect"
	"testing"

	"github.com/google/uuid"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/report/model"
)

var (
	lineA, lineB = uuid.New(), uuid.New()
	pipeA, pipeB = uuid.New(), uuid.New()
	s1, s2, s3   = uuid.New(), uuid.New(), uuid.New()
	olive        = uuid.New()
)

func workspace() model.Workspace {
	return model.Workspace{
		Stages: []model.Stage{
			{ID: s1, Pipeline: pipeA, Position: 1, WinProbability: 10},
			{ID: s2, Pipeline: pipeA, Position: 2, WinProbability: 50},
			{ID: s3, Pipeline: pipeB, Position: 1, WinProbability: 100},
		},
		Deals: []model.Deal{
			{ID: uuid.New(), Line: lineA, Pipeline: pipeA, Stage: s1, Owner: olive, Motion: "generic", Currency: "EUR", Value: 85, Status: "open"},
			{ID: uuid.New(), Line: lineA, Pipeline: pipeA, Stage: s2, Motion: "consulting", Currency: "EUR", Value: 0, Unpriced: true, Status: "open"},
			{ID: uuid.New(), Line: lineA, Pipeline: pipeA, Stage: s2, Motion: "consulting", Currency: "EUR", Value: 1000, Status: "won"},
			{ID: uuid.New(), Line: lineA, Pipeline: pipeA, Stage: s2, Motion: "consulting", Currency: "EUR", Value: 1000, Status: "open", Deleted: true},
			{ID: uuid.New(), Line: lineB, Pipeline: pipeB, Stage: s3, Owner: olive, Motion: "saas_sales", Currency: "CHF", Value: 1200, Status: "open"},
		},
	}
}

// The model's pipeline report, by hand: open deals not deleted, in scope and kept by the filter;
// weighted per deal, half to even (85 × 10 % = 8.5 → 8); ARR apart from contract values.
func TestPipelineReport(t *testing.T) {
	ws := workspace()
	contract := model.Key{Currency: "EUR", Kind: "contract"}
	arr := model.Key{Currency: "CHF", Kind: "arr"}
	all := model.PipelineReport(&ws, model.Scope{All: true}, model.Filter{}, "businessLine")
	want := model.Pipeline{
		Rows: map[uuid.UUID]model.Figures{
			lineA: {Count: 2, Unpriced: 1, Money: map[model.Key]model.Amounts{contract: {Total: 85, Weighted: 8}}},
			lineB: {Count: 1, Money: map[model.Key]model.Amounts{arr: {Total: 1200, Weighted: 1200}}},
		},
		Total: model.Figures{Count: 3, Unpriced: 1, Money: map[model.Key]model.Amounts{contract: {Total: 85, Weighted: 8}, arr: {Total: 1200, Weighted: 1200}}},
	}
	if !reflect.DeepEqual(all, want) {
		t.Errorf("by line:\n got  %+v\n want %+v", all, want)
	}
	stages := model.PipelineReport(&ws, model.Scope{Lines: []uuid.UUID{lineA}}, model.Filter{Pipeline: pipeA}, "stage")
	if len(stages.Rows) != 2 || stages.Rows[s1].Count != 1 || stages.Rows[s2].Unpriced != 1 || stages.Total.Count != 2 {
		t.Errorf("by stage: %+v", stages)
	}
	owners := model.PipelineReport(&ws, model.Scope{All: true}, model.Filter{Owner: olive}, "owner")
	if len(owners.Rows) != 1 || owners.Rows[olive].Count != 2 {
		t.Errorf("Olive's: %+v", owners)
	}
	unowned := model.PipelineReport(&ws, model.Scope{All: true}, model.Filter{BusinessLine: lineA}, "owner")
	if unowned.Rows[uuid.Nil].Count != 1 || unowned.Rows[olive].Count != 1 {
		t.Errorf("by owner in line A: %+v", unowned)
	}
	byPipeline := model.PipelineReport(&ws, model.Scope{Lines: []uuid.UUID{lineB}}, model.Filter{}, "pipeline")
	if len(byPipeline.Rows) != 1 || byPipeline.Rows[pipeB].Count != 1 {
		t.Errorf("line B by pipeline: %+v", byPipeline)
	}
	if none := model.PipelineReport(&ws, model.Scope{All: true}, model.Filter{}, "none"); len(none.Rows) != 0 || none.Total.Count != 3 {
		t.Errorf("none: %+v", none)
	}
}

// Property: the weighted value is between 0 and the value, the value at 100 % and 0 at 0 %; the kind
// is arr for saas_sales only.
func TestWeightedAndKind(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		v := rapid.Int64Range(0, 1<<53).Draw(t, "value")
		p := rapid.IntRange(0, 100).Draw(t, "pct")
		if w := model.Weighted(v, p); w < 0 || w > v || (p == 100 && w != v) || (p == 0 && w != 0) {
			t.Fatalf("%d × %d %% = %d", v, p, w)
		}
	})
	if model.Kind("saas_sales") != "arr" || model.Kind("consulting") != "contract" || model.Kind("generic") != "contract" {
		t.Error("kinds")
	}
}
